package cachestore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"

	"github.com/redis/go-redis/v9"
)

const (
	resetLockTTL       = 5 * time.Second
	resetLockWaitLimit = 3 * time.Second
	resetAlertDedupTTL = 15 * time.Minute
)

// reserveResetQuotaScript atomically enforces:
// 1) per-email 24h cap (without consuming global circuit-breaker slots on rejection);
// 2) global 10m / 1h / 24h circuit-breaker caps;
// 3) atomic increment + window TTL initialization when all checks pass.
var reserveResetQuotaScript = redis.NewScript(`
local emailVal = tonumber(redis.call("GET", KEYS[1]) or "0")
if emailVal >= tonumber(ARGV[1]) then
	return {1, ""}
end
if tonumber(redis.call("GET", KEYS[2]) or "0") >= tonumber(ARGV[2]) then
	return {0, "10m"}
end
if tonumber(redis.call("GET", KEYS[3]) or "0") >= tonumber(ARGV[3]) then
	return {0, "1h"}
end
if tonumber(redis.call("GET", KEYS[4]) or "0") >= tonumber(ARGV[4]) then
	return {0, "24h"}
end

local e = redis.call("INCR", KEYS[1])
if e == 1 then redis.call("EXPIRE", KEYS[1], 86400) end
local g10 = redis.call("INCR", KEYS[2])
if g10 == 1 then redis.call("EXPIRE", KEYS[2], 600) end
local g1h = redis.call("INCR", KEYS[3])
if g1h == 1 then redis.call("EXPIRE", KEYS[3], 3600) end
local g24 = redis.call("INCR", KEYS[4])
if g24 == 1 then redis.call("EXPIRE", KEYS[4], 86400) end

return {0, ""}
`)

var rollbackResetQuotaScript = redis.NewScript(`
for i = 1, #KEYS do
	local cur = tonumber(redis.call("GET", KEYS[i]) or "0")
	if cur > 0 then
		redis.call("DECR", KEYS[i])
	end
end
return 1
`)

type memCounter struct {
	count     int
	expiresAt time.Time
}

// ResetSendGuard implements userauthapp.ResetSendQuotaGuard backed by Redis
// (with a thread-safe in-memory fallback when Redis is disabled in tests/dev).
type ResetSendGuard struct {
	prefix string
	nowFn  func() time.Time

	mu        sync.Mutex
	locks     map[string]chan struct{}
	cooldowns map[string]time.Time
	counters  map[string]memCounter
}

func NewResetSendGuard(redisPrefix string) *ResetSendGuard {
	trimmed := strings.TrimSpace(redisPrefix)
	if trimmed == "" {
		trimmed = constants.RedisPrefixDefault
	}
	return &ResetSendGuard{
		prefix:    trimmed,
		nowFn:     time.Now,
		locks:     make(map[string]chan struct{}),
		cooldowns: make(map[string]time.Time),
		counters:  make(map[string]memCounter),
	}
}

// WithClock overrides the clock used by the in-memory fallback (for unit tests).
func (g *ResetSendGuard) WithClock(nowFn func() time.Time) *ResetSendGuard {
	if nowFn != nil {
		g.nowFn = nowFn
	}
	return g
}

func hashResetEmail(normalizedEmail string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(normalizedEmail))))
	return hex.EncodeToString(sum[:])
}

func (g *ResetSendGuard) AcquireShortLock(ctx context.Context, normalizedEmail string) (func(), error) {
	emailHash := hashResetEmail(normalizedEmail)
	if cache.Enabled() {
		waitCtx, cancel := context.WithTimeout(ctx, resetLockWaitLimit)
		defer cancel()
		unlock, err := cache.AcquireLock(waitCtx, "user_auth:reset:lock:"+emailHash, resetLockTTL)
		if err != nil {
			logger.Warnw("user_auth_reset_lock_timeout", "error", err)
			return nil, userauthapp.ErrVerifyCodeTooFrequent
		}
		return unlock, nil
	}

	g.mu.Lock()
	ch, ok := g.locks[emailHash]
	if !ok {
		ch = make(chan struct{}, 1)
		ch <- struct{}{}
		g.locks[emailHash] = ch
	}
	g.mu.Unlock()

	waitCtx, cancel := context.WithTimeout(ctx, resetLockWaitLimit)
	defer cancel()
	select {
	case <-ch:
		return func() { ch <- struct{}{} }, nil
	case <-waitCtx.Done():
		return nil, userauthapp.ErrVerifyCodeTooFrequent
	}
}

func (g *ResetSendGuard) ReserveCooldown(ctx context.Context, normalizedEmail string, ttl time.Duration) (bool, func(context.Context), error) {
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	emailHash := hashResetEmail(normalizedEmail)
	cdKey := "user_auth:reset:cd:" + emailHash

	if cache.Enabled() {
		ok, err := cache.SetNX(ctx, cdKey, "1", ttl)
		if err != nil {
			logger.Errorw("user_auth_reset_cooldown_redis_failed", "error", err)
			return false, nil, err
		}
		if !ok {
			return false, nil, nil
		}
		return true, func(releaseCtx context.Context) {
			if delErr := cache.Del(releaseCtx, cdKey); delErr != nil {
				logger.Warnw("user_auth_reset_cooldown_release_failed", "error", delErr)
			}
		}, nil
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.nowFn()
	if exp, exists := g.cooldowns[emailHash]; exists && now.Before(exp) {
		return false, nil, nil
	}
	g.cooldowns[emailHash] = now.Add(ttl)
	return true, func(context.Context) {
		g.mu.Lock()
		delete(g.cooldowns, emailHash)
		g.mu.Unlock()
	}, nil
}

func (g *ResetSendGuard) ReserveQuota(
	ctx context.Context,
	normalizedEmail string,
	limits userauthapp.ResetQuotaLimits,
) (bool, string, func(context.Context), error) {
	emailHash := hashResetEmail(normalizedEmail)
	keys := []string{
		fmt.Sprintf("%s:user_auth:reset:email24h:%s", g.prefix, emailHash),
		fmt.Sprintf("%s:user_auth:reset:global10m", g.prefix),
		fmt.Sprintf("%s:user_auth:reset:global1h", g.prefix),
		fmt.Sprintf("%s:user_auth:reset:global24h", g.prefix),
	}

	if rdb := cache.Client(); rdb != nil {
		res, err := reserveResetQuotaScript.Run(
			ctx,
			rdb,
			keys,
			limits.PerEmailDaily,
			limits.Global10Min,
			limits.GlobalHourly,
			limits.GlobalDaily,
		).Slice()
		if err != nil {
			logger.Errorw("user_auth_reset_quota_redis_failed", "error", err)
			return false, "", nil, err
		}
		if len(res) == 2 {
			if perEmailFlag, _ := res[0].(int64); perEmailFlag == 1 {
				logger.Infow("user_auth_reset_per_email_quota_exceeded", "email_hash", emailHash[:12], "limit", limits.PerEmailDaily)
				return true, "", nil, nil
			}
			if window, _ := res[1].(string); window != "" {
				logger.Warnw("user_auth_reset_global_circuit_tripped", "window", window, "limit", limits.LimitForWindow(window))
				return false, window, nil, nil
			}
		}
		rollback := func(rbCtx context.Context) {
			if rbErr := rollbackResetQuotaScript.Run(rbCtx, rdb, keys).Err(); rbErr != nil {
				logger.Warnw("user_auth_reset_quota_rollback_failed", "error", rbErr)
			}
		}
		return false, "", rollback, nil
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.nowFn()
	getCount := func(k string) int {
		c, ok := g.counters[k]
		if !ok || !now.Before(c.expiresAt) {
			return 0
		}
		return c.count
	}
	if getCount(keys[0]) >= limits.PerEmailDaily {
		return true, "", nil, nil
	}
	if getCount(keys[1]) >= limits.Global10Min {
		return false, "10m", nil, nil
	}
	if getCount(keys[2]) >= limits.GlobalHourly {
		return false, "1h", nil, nil
	}
	if getCount(keys[3]) >= limits.GlobalDaily {
		return false, "24h", nil, nil
	}
	incCounter := func(k string, ttl time.Duration) {
		c, ok := g.counters[k]
		if !ok || !now.Before(c.expiresAt) {
			g.counters[k] = memCounter{count: 1, expiresAt: now.Add(ttl)}
			return
		}
		c.count++
		g.counters[k] = c
	}
	incCounter(keys[0], 24*time.Hour)
	incCounter(keys[1], 10*time.Minute)
	incCounter(keys[2], time.Hour)
	incCounter(keys[3], 24*time.Hour)

	rollback := func(context.Context) {
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, k := range keys {
			if c, ok := g.counters[k]; ok && c.count > 0 {
				c.count--
				g.counters[k] = c
			}
		}
	}
	return false, "", rollback, nil
}

var (
	tgBotTokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]{20,}$`)
	tgChatIDPattern   = regexp.MustCompile(`^-?[1-9][0-9]{0,18}$`)
)

// ResetTelegramAlertNotifier sends deduplicated Telegram operator alerts when
// the global password-reset circuit breaker trips, reusing the site's hardened
// outbound security Telegram bot without cross-module coupling.
type ResetTelegramAlertNotifier struct {
	siteURL  string
	botToken string
	chatID   string
	client   *http.Client

	mu        sync.Mutex
	dedupSeen map[string]time.Time
}

func NewResetTelegramAlertNotifier(siteURL, botToken, chatID string) *ResetTelegramAlertNotifier {
	token := strings.TrimSpace(botToken)
	chat := strings.TrimSpace(chatID)
	if !tgBotTokenPattern.MatchString(token) || !tgChatIDPattern.MatchString(chat) {
		return nil
	}
	transport := &http.Transport{
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		ResponseHeaderTimeout: 7 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || host != "api.telegram.org" || port != "443" {
			return nil, errors.New("disallowed telegram alert target")
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				return nil, errors.New("non-public telegram alert target ip")
			}
		}
		for _, ip := range ips {
			conn, dialErr := (&net.Dialer{Timeout: 7 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
		}
		return nil, errors.New("telegram alert dial failed")
	}
	return &ResetTelegramAlertNotifier{
		siteURL:  strings.TrimSpace(siteURL),
		botToken: token,
		chatID:   chat,
		client: &http.Client{
			Transport: transport,
			Timeout:   10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		dedupSeen: make(map[string]time.Time),
	}
}

func (n *ResetTelegramAlertNotifier) shouldSend(ctx context.Context, window string) bool {
	dedupKey := "user_auth:reset:alert_dedup:" + window
	if cache.Enabled() {
		ok, err := cache.SetNX(ctx, dedupKey, "1", resetAlertDedupTTL)
		if err != nil {
			logger.Warnw("user_auth_reset_alert_dedup_failed", "error", err)
			return false
		}
		return ok
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	if exp, ok := n.dedupSeen[window]; ok && now.Before(exp) {
		return false
	}
	n.dedupSeen[window] = now.Add(resetAlertDedupTTL)
	return true
}

func (n *ResetTelegramAlertNotifier) NotifyResetCircuitTripped(ctx context.Context, window string, limit int) {
	if n == nil {
		return
	}
	if !n.shouldSend(ctx, window) {
		return
	}
	site := n.siteURL
	if site == "" {
		site = "商城实例"
	}
	text := fmt.Sprintf(
		"[商城安全告警] 找回密码发信触发全局熔断\n站点：%s\n触发窗口：%s（上限 %d 封）\n影响范围：仅临时暂停找回密码发信以保护 Gmail SMTP 配额，新用户注册发码与订单通知不受影响。",
		site, window, limit,
	)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.Errorw("user_auth_reset_alert_panic", "recover", r)
			}
		}()
		sendCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := n.sendTelegramMessage(sendCtx, text); err != nil {
			logger.Warnw("user_auth_reset_alert_send_failed", "window", window, "error", err)
		}
	}()
}

func (n *ResetTelegramAlertNotifier) sendTelegramMessage(ctx context.Context, message string) error {
	body, err := json.Marshal(map[string]interface{}{
		"chat_id":                  n.chatID,
		"text":                     message,
		"disable_web_page_preview": true,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://api.telegram.org/bot"+n.botToken+"/sendMessage",
		bytes.NewReader(body),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return errors.New("telegram request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram send status %d", resp.StatusCode)
	}
	return nil
}
