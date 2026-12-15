package maimenext

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/i18n"
	"github.com/dujiao-next/internal/logger"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentcallbacktransport "github.com/dujiao-next/internal/modules/payment/transport/http/callback"
	ginutil "github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const (
	maxGuardedCallbackBodyBytes = 1 << 20

	callbackCapabilitiesTTL      = 30 * time.Second
	callbackSubnetWindowSeconds  = 60
	callbackSubnetMaxRequests    = 30
	callbackSubnetBlockSeconds   = 300
	callbackAlertWindowSeconds   = 900
	callbackProbeBurstThreshold  = 25
	callbackVerifyBurstThreshold = 10
	localGuardCacheMaxEntries    = 4096
)

var subnetWindowScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
	redis.call("EXPIRE", KEYS[1], ARGV[1])
end
if tonumber(ARGV[2]) > 0 and tonumber(ARGV[3]) > 0 and current == tonumber(ARGV[2]) + 1 then
	redis.call("EXPIRE", KEYS[1], ARGV[3])
end
local ttl = redis.call("TTL", KEYS[1])
return {current, ttl}
`)

// CallbackChannelReader abstracts non-mutating channel capability reads.
type CallbackChannelReader interface {
	GetByID(id uint) (*paymentdomain.PaymentChannel, error)
	List(filter paymentcontract.ChannelListFilter) ([]paymentdomain.PaymentChannel, int64, error)
}

// CallbackPaymentReader abstracts non-mutating payment lookups for callback ownership checks.
type CallbackPaymentReader interface {
	GetByGatewayOrderNo(gatewayOrderNo string) (*paymentdomain.Payment, error)
	GetLatestByProviderRef(providerRef string) (*paymentdomain.Payment, error)
}

type callbackCapabilities struct {
	alipay       bool
	wechat       bool
	epay         bool
	okpay        bool
	tokenpay     bool
	bepusdt      bool
	legacyEpusdt bool
}

type localCounterEntry struct {
	count     int64
	expiresAt time.Time
}

type boundedCounterStore struct {
	mu      sync.Mutex
	entries map[string]localCounterEntry
}

func (s *boundedCounterStore) increment(key string, windowSeconds, maxRequests, blockSeconds int, now time.Time) (int64, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]localCounterEntry)
	}
	entry, ok := s.entries[key]
	if ok && !now.Before(entry.expiresAt) {
		delete(s.entries, key)
		ok = false
	}
	if !ok {
		if len(s.entries) >= localGuardCacheMaxEntries {
			for k, v := range s.entries {
				if !now.Before(v.expiresAt) {
					delete(s.entries, k)
				}
			}
		}
		if len(s.entries) >= localGuardCacheMaxEntries {
			return int64(maxRequests) + 1, int64(windowSeconds)
		}
		entry = localCounterEntry{expiresAt: now.Add(time.Duration(windowSeconds) * time.Second)}
	}
	entry.count++
	if maxRequests > 0 && blockSeconds > 0 && entry.count == int64(maxRequests)+1 {
		entry.expiresAt = now.Add(time.Duration(blockSeconds) * time.Second)
	}
	s.entries[key] = entry
	ttl := int64(entry.expiresAt.Sub(now).Seconds())
	if ttl < 1 {
		ttl = 1
	}
	return entry.count, ttl
}

type counterClient struct {
	redis *redis.Client
	local boundedCounterStore
}

func (c *counterClient) increment(ctx context.Context, key string, windowSeconds, maxRequests, blockSeconds int) (int64, int64) {
	now := time.Now()
	if c.redis != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		res, err := subnetWindowScript.Run(ctx, c.redis, []string{key}, windowSeconds, maxRequests, blockSeconds).Result()
		if err == nil {
			if vals, ok := res.([]interface{}); ok && len(vals) >= 2 {
				if cnt, ok1 := anyToInt64(vals[0]); ok1 {
					ttl, _ := anyToInt64(vals[1])
					if ttl < 1 {
						ttl = int64(windowSeconds)
					}
					return cnt, ttl
				}
			}
		} else {
			logger.Warnw("maimen_callback_guard_redis_fallback", "key", key, "error", err)
		}
	}
	return c.local.increment(key, windowSeconds, maxRequests, blockSeconds, now)
}

func anyToInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case uint64:
		return int64(n), true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}

// NormalizeClientSubnet normalizes IPv4 to /32 and IPv6 to /64 so an attacker
// rotating addresses inside the same /64 subnet shares one rate-limit & alert bucket.
func NormalizeClientSubnet(rawIP string) string {
	trimmed := strings.TrimSpace(rawIP)
	if trimmed == "" {
		return "unknown"
	}
	addr, err := netip.ParseAddr(trimmed)
	if err != nil {
		return "unknown"
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String()
	}
	prefix, err := addr.Prefix(64)
	if err != nil {
		return addr.String()
	}
	return prefix.Masked().String()
}

func sanitizeProbeRef(raw string) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(raw))
	runes := []rune(cleaned)
	if len(runes) == 0 {
		return "-"
	}
	if len(runes) > 48 {
		return string(runes[:48]) + "..."
	}
	return string(runes)
}

// MountPaymentCallbackRoutes mounts the guarded synchronous payment callback routes
// through the maimenext extension seam without touching upstream callback handlers.
func MountPaymentCallbackRoutes(
	callbacks *gin.RouterGroup,
	callbackHandler *paymentcallbacktransport.Handler,
	guard gin.HandlerFunc,
) {
	if guard == nil {
		paymentcallbacktransport.RegisterRoutes(callbacks, callbackHandler)
		return
	}
	guarded := callbacks.Group("", guard)
	paymentcallbacktransport.RegisterRoutes(guarded, callbackHandler)
}

// NewPaymentCallbackGuard builds the zero-oracle callback admission guard from Container.
func NewPaymentCallbackGuard(c *container.Container, redisClient *redis.Client, redisPrefix string) gin.HandlerFunc {
	if c == nil || c.PaymentChannelStore == nil || c.PaymentStore == nil {
		return func(ctx *gin.Context) {
			ctx.Next()
		}
	}
	return NewPaymentCallbackGuardWithDeps(
		c.PaymentChannelStore,
		c.PaymentStore,
		c.NotificationService,
		redisClient,
		redisPrefix,
	)
}

// NewPaymentCallbackGuardWithDeps constructs the zero-oracle payment callback guard.
//
// Architectural guarantees:
//  1. Subnet-aware rate limiting (IPv4 /32, IPv6 /64, 30 req/60s, 300s block).
//  2. Dynamic capability gating: only callback protocols backed by an existing
//     non-chain-verified PaymentChannel in DB are admitted to upstream handlers.
//  3. Zero-oracle POST rejection: every rejected POST (garbage, unconfigured
//     provider, SQLi/fake order number, or chain-verified USDT order) returns the
//     exact same 4-byte HTTP 200 "fail" as an RSA2 signature rejection.
//  4. 15-minute sliding-window TG alert aggregation: immediate alert on first probe
//     per subnet + single escalation alert at 25 probes/15m, eliminating both silent
//     background probing blind spots and TG alert floods.
func NewPaymentCallbackGuardWithDeps(
	channels CallbackChannelReader,
	payments CallbackPaymentReader,
	alerts notificationcontract.NotificationEnqueuer,
	redisClient *redis.Client,
	redisPrefix string,
) gin.HandlerFunc {
	if channels == nil || payments == nil {
		return func(c *gin.Context) {
			c.Next()
		}
	}
	prefix := strings.TrimSpace(redisPrefix)
	if prefix == "" {
		prefix = constants.RedisPrefixDefault
	}
	counters := &counterClient{redis: redisClient}

	var capMu sync.RWMutex
	var cachedCap callbackCapabilities
	var capLoaded bool
	var capExpires time.Time

	loadCapabilities := func() (callbackCapabilities, error) {
		now := time.Now()
		capMu.RLock()
		if capLoaded && now.Before(capExpires) {
			snap := cachedCap
			capMu.RUnlock()
			return snap, nil
		}
		capMu.RUnlock()

		capMu.Lock()
		defer capMu.Unlock()
		if capLoaded && now.Before(capExpires) {
			return cachedCap, nil
		}

		list, _, err := channels.List(paymentcontract.ChannelListFilter{
			Page:       1,
			PageSize:   200,
			ActiveOnly: false,
		})
		if err != nil {
			if capLoaded {
				logger.Warnw("maimen_callback_guard_channel_list_stale_fallback", "error", err)
				return cachedCap, nil
			}
			return callbackCapabilities{}, err
		}

		var next callbackCapabilities
		for i := range list {
			ch := &list[i]
			prov := strings.ToLower(strings.TrimSpace(ch.ProviderType))
			chType := strings.ToLower(strings.TrimSpace(ch.ChannelType))
			switch prov {
			case constants.PaymentProviderOfficial:
				switch chType {
				case constants.PaymentChannelTypeAlipay:
					next.alipay = true
				case constants.PaymentChannelTypeWechat:
					next.wechat = true
				}
			case constants.PaymentProviderEpay:
				next.epay = true
			case constants.PaymentProviderOkpay:
				next.okpay = true
			case constants.PaymentProviderTokenpay:
				next.tokenpay = true
			case constants.PaymentProviderBepusdt:
				next.bepusdt = true
			case constants.PaymentProviderEpusdt:
				fixedIntent, _ := ch.ConfigJSON["fixed_payment_intent"].(bool)
				if !fixedIntent {
					next.legacyEpusdt = true
				}
			}
		}
		cachedCap = next
		capLoaded = true
		capExpires = now.Add(callbackCapabilitiesTTL)
		return next, nil
	}

	emitAggregatedProbeAlert := func(c *gin.Context, clientIP, subnet, reason, sampleRef string) {
		if alerts == nil {
			return
		}
		reqCtx := context.Background()
		if c != nil && c.Request != nil {
			reqCtx = c.Request.Context()
		}
		alertKey := fmt.Sprintf("%s:security:cb_probe:%s", prefix, subnet)
		count, _ := counters.increment(reqCtx, alertKey, callbackAlertWindowSeconds, 0, 0)
		if count != 1 && count != callbackProbeBurstThreshold {
			return
		}

		alertType := "callback_probe_blocked"
		alertLevel := "warning"
		msg := fmt.Sprintf(
			"拦截异常支付回调试探（来源网段 %s，原因：%s，抽样单号：%s）；同网段 15 分钟内后续试探将自动聚合防刷屏。",
			subnet, reason, sampleRef,
		)
		if count == callbackProbeBurstThreshold {
			alertType = "callback_probe_burst"
			alertLevel = "error"
			msg = fmt.Sprintf(
				"来源网段 %s 在 15 分钟内已累计发起 %d 次异常支付回调攻击（最新原因：%s，抽样单号：%s），已持续零预言机拦截。",
				subnet, count, reason, sampleRef,
			)
		}

		path := constants.DefaultPaymentCallbackPath
		method := http.MethodPost
		if c != nil && c.Request != nil {
			method = strings.TrimSpace(c.Request.Method)
			if c.Request.URL != nil && strings.TrimSpace(c.Request.URL.Path) != "" {
				path = strings.TrimSpace(c.Request.URL.Path)
			}
		}

		if err := alerts.Enqueue(notificationcontract.EnqueueInput{
			EventType: constants.NotificationEventExceptionAlert,
			BizType:   constants.NotificationBizTypePaymentCallback,
			BizID:     0,
			Data: jsonmap.JSON{
				"source":      constants.NotificationBizTypePaymentCallback,
				"method":      method,
				"path":        path,
				"client_ip":   clientIP,
				"subnet":      subnet,
				"occurred_at": time.Now().Format("2006-01-02 15:04:05"),
				"alert_type":  alertType,
				"alert_level": alertLevel,
				"probe_count": strconv.FormatInt(count, 10),
				"reason":      reason,
				"sample_ref":  sampleRef,
				"message":     msg,
			},
		}); err != nil {
			ginutil.RequestLog(c).Warnw("maimen_callback_probe_alert_enqueue_failed", "error", err)
		}
	}

	rejectZeroOraclePost := func(c *gin.Context, clientIP, subnet, reason, rawRef string) {
		sampleRef := sanitizeProbeRef(rawRef)
		ginutil.RequestLog(c).Warnw("payment_callback_guard_blocked",
			"method", c.Request.Method,
			"client_ip", clientIP,
			"subnet", subnet,
			"reason", reason,
			"sample_ref", sampleRef,
		)
		emitAggregatedProbeAlert(c, clientIP, subnet, reason, sampleRef)
		c.String(http.StatusOK, constants.AlipayCallbackFail)
		c.Abort()
	}

	verifyPaymentOwnership := func(orderNo, providerRef, expectedProvider, expectedChannelType string) (bool, string, error) {
		var p *paymentdomain.Payment
		var err error
		if trimmedOrder := strings.TrimSpace(orderNo); trimmedOrder != "" {
			p, err = payments.GetByGatewayOrderNo(trimmedOrder)
			if err != nil {
				return false, "", err
			}
		}
		if p == nil && strings.TrimSpace(providerRef) != "" {
			p, err = payments.GetLatestByProviderRef(strings.TrimSpace(providerRef))
			if err != nil {
				return false, "", err
			}
		}
		if p == nil {
			return false, expectedProvider + "_order_not_found", nil
		}
		if p.RequiresChainVerification {
			return false, "chain_verified_order_callback_blocked", nil
		}
		ch, err := channels.GetByID(p.ChannelID)
		if err != nil {
			return false, "", err
		}
		if ch == nil || !strings.EqualFold(strings.TrimSpace(ch.ProviderType), expectedProvider) {
			return false, "channel_provider_mismatch", nil
		}
		if expectedChannelType != "" && !strings.EqualFold(strings.TrimSpace(ch.ChannelType), expectedChannelType) {
			return false, "channel_type_mismatch", nil
		}
		return true, "", nil
	}

	return func(c *gin.Context) {
		clientIP := strings.TrimSpace(c.ClientIP())
		subnet := NormalizeClientSubnet(clientIP)

		// 1. Subnet-level rate limit (IPv4 /32, IPv6 /64).
		rateKey := fmt.Sprintf("%s:rate:callback_subnet:%s", prefix, subnet)
		reqCount, ttlSeconds := counters.increment(
			c.Request.Context(),
			rateKey,
			callbackSubnetWindowSeconds,
			callbackSubnetMaxRequests,
			callbackSubnetBlockSeconds,
		)
		if reqCount > callbackSubnetMaxRequests {
			waitSec := int(ttlSeconds)
			if waitSec < 1 {
				waitSec = 1
			}
			emitAggregatedProbeAlert(c, clientIP, subnet, "callback_rate_limited", "-")
			c.Header("Retry-After", strconv.Itoa(waitSec))
			msg := i18n.Sprintf(i18n.ResolveLocale(c), "error.rate_limited", waitSec)
			response.ErrorWithHTTPStatus(c, http.StatusTooManyRequests, response.CodeTooManyRequests, msg)
			c.Abort()
			return
		}

		// 2. Load configured non-chain-verified callback capabilities.
		capSnap, err := loadCapabilities()
		if err != nil {
			ginutil.RequestLog(c).Errorw("maimen_callback_guard_load_channels_failed", "error", err)
			c.Next()
			return
		}

		// 3. HTTP Method gate: only legacy Epay ever uses synchronous GET callbacks.
		method := c.Request.Method
		if method != http.MethodPost && !(method == http.MethodGet && capSnap.epay) {
			ginutil.RequestLog(c).Warnw("payment_callback_guard_method_blocked",
				"method", method,
				"client_ip", clientIP,
				"subnet", subnet,
			)
			emitAggregatedProbeAlert(c, clientIP, subnet, "non_post_method:"+method, "-")
			c.AbortWithStatus(http.StatusNotFound)
			return
		}

		// 4. Non-mutating body read & restore.
		var body []byte
		if c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxGuardedCallbackBodyBytes)
			readBytes, readErr := io.ReadAll(c.Request.Body)
			if readErr != nil {
				rejectZeroOraclePost(c, clientIP, subnet, "body_read_error", "-")
				return
			}
			body = readBytes
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
		}

		// 4a. Check WeChat V3 headers + JSON resource envelope.
		if hasWechatCallbackHeaders(c) && hasWechatResourceJSON(body) {
			if !capSnap.wechat {
				rejectZeroOraclePost(c, clientIP, subnet, "unconfigured_provider:wechat", "-")
				return
			}
			c.Next()
			return
		}

		// 4b. Check JSON-based callback protocols without mutating request state.
		trimmedBody := strings.TrimSpace(string(body))
		if strings.HasPrefix(trimmedBody, "{") {
			if ok, reason, ref, dbErr := evaluateJSONCallback(trimmedBody, capSnap, verifyPaymentOwnership); dbErr != nil {
				ginutil.RequestLog(c).Errorw("maimen_callback_guard_payment_lookup_failed", "error", dbErr)
				c.Next()
				return
			} else if ok {
				c.Next()
				return
			} else if reason != "" {
				rejectZeroOraclePost(c, clientIP, subnet, reason, ref)
				return
			}
		}

		// 4c. Check form/query-based callback protocols (Alipay, Epay).
		form := parseNonMutatingForm(c.Request, body)
		if isAlipayFormEnvelope(form) {
			outTradeNo := firstFormVal(form, "out_trade_no")
			tradeNo := firstFormVal(form, "trade_no")
			ref := outTradeNo
			if ref == "" {
				ref = tradeNo
			}
			if !capSnap.alipay {
				rejectZeroOraclePost(c, clientIP, subnet, "unconfigured_provider:alipay", ref)
				return
			}
			ok, reason, dbErr := verifyPaymentOwnership(outTradeNo, tradeNo, constants.PaymentProviderOfficial, constants.PaymentChannelTypeAlipay)
			if dbErr != nil {
				ginutil.RequestLog(c).Errorw("maimen_callback_guard_alipay_lookup_failed", "error", dbErr)
				c.Next()
				return
			}
			if !ok {
				rejectZeroOraclePost(c, clientIP, subnet, reason, ref)
				return
			}
			c.Next()
			return
		}

		if isEpayFormEnvelope(form) {
			outTradeNo := firstFormVal(form, "out_trade_no")
			if !capSnap.epay {
				rejectZeroOraclePost(c, clientIP, subnet, "unconfigured_provider:epay", outTradeNo)
				return
			}
			ok, reason, dbErr := verifyPaymentOwnership(outTradeNo, "", constants.PaymentProviderEpay, "")
			if dbErr != nil {
				ginutil.RequestLog(c).Errorw("maimen_callback_guard_epay_lookup_failed", "error", dbErr)
				c.Next()
				return
			}
			if !ok {
				rejectZeroOraclePost(c, clientIP, subnet, reason, outTradeNo)
				return
			}
			c.Next()
			return
		}

		if method == http.MethodGet {
			emitAggregatedProbeAlert(c, clientIP, subnet, "malformed_get_callback", "-")
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		rejectZeroOraclePost(c, clientIP, subnet, "malformed_or_unknown_payload", "-")
	}
}

// ThrottledCallbackExceptionAlerter wraps payment callback signature-failure alerts
// with a 15-minute subnet sliding window so an attacker creating multiple unpaid
// orders and forging signatures triggers immediate visibility without TG flood.
type ThrottledCallbackExceptionAlerter struct {
	inner    paymentcallbacktransport.ExceptionAlerter
	counters *counterClient
	prefix   string
}

// WrapPaymentCallbackAlerter decorates an ExceptionAlerter with 15-minute subnet burst protection.
func WrapPaymentCallbackAlerter(
	inner paymentcallbacktransport.ExceptionAlerter,
	redisClient *redis.Client,
	redisPrefix string,
) paymentcallbacktransport.ExceptionAlerter {
	if inner == nil {
		return nil
	}
	prefix := strings.TrimSpace(redisPrefix)
	if prefix == "" {
		prefix = constants.RedisPrefixDefault
	}
	return &ThrottledCallbackExceptionAlerter{
		inner:    inner,
		counters: &counterClient{redis: redisClient},
		prefix:   prefix,
	}
}

func (a *ThrottledCallbackExceptionAlerter) EnqueuePaymentExceptionAlert(method, path, clientIP string, data jsonmap.JSON) error {
	if a == nil || a.inner == nil {
		return nil
	}
	subnet := NormalizeClientSubnet(clientIP)
	key := fmt.Sprintf("%s:security:cb_verify_fail:%s", a.prefix, subnet)
	count, _ := a.counters.increment(context.Background(), key, callbackAlertWindowSeconds, 0, 0)
	if count != 1 && count != callbackVerifyBurstThreshold {
		return nil
	}
	cloned := make(jsonmap.JSON, len(data)+2)
	for k, v := range data {
		cloned[k] = v
	}
	cloned["subnet"] = subnet
	if count == callbackVerifyBurstThreshold {
		origMsg, _ := cloned["message"].(string)
		cloned["message"] = fmt.Sprintf("来源网段 %s 15 分钟内已累计 %d 次真实订单验签失败（最新：%s）", subnet, count, origMsg)
	}
	return a.inner.EnqueuePaymentExceptionAlert(method, path, clientIP, cloned)
}

func hasWechatCallbackHeaders(c *gin.Context) bool {
	for _, h := range []string{"Wechatpay-Signature", "Wechatpay-Timestamp", "Wechatpay-Nonce", "Wechatpay-Serial"} {
		if strings.TrimSpace(c.GetHeader(h)) == "" {
			return false
		}
	}
	return true
}

func hasWechatResourceJSON(body []byte) bool {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return false
	}
	res, ok := payload["resource"].(map[string]interface{})
	return ok && res != nil
}

func evaluateJSONCallback(
	raw string,
	capSnap callbackCapabilities,
	verify func(orderNo, providerRef, expectedProvider, expectedChannelType string) (bool, string, error),
) (bool, string, string, error) {
	// 1. Okpay shape
	var okpay struct {
		Sign string `json:"sign"`
		Data struct {
			OrderID  string `json:"order_id"`
			UniqueID string `json:"unique_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &okpay); err == nil {
		uid := strings.TrimSpace(okpay.Data.UniqueID)
		oid := strings.TrimSpace(okpay.Data.OrderID)
		if strings.TrimSpace(okpay.Sign) != "" && (uid != "" || oid != "") {
			ref := uid
			if ref == "" {
				ref = oid
			}
			if !capSnap.okpay {
				return false, "unconfigured_provider:okpay", ref, nil
			}
			ok, reason, dbErr := verify(uid, oid, constants.PaymentProviderOkpay, "")
			return ok, reason, ref, dbErr
		}
	}

	// 2. TokenPay shape
	var tokenpay struct {
		Signature string `json:"Signature"`
		OrderID   string `json:"OutOrderId"`
		TokenID   string `json:"Id"`
	}
	if err := json.Unmarshal([]byte(raw), &tokenpay); err == nil {
		if strings.TrimSpace(tokenpay.Signature) != "" && strings.TrimSpace(tokenpay.OrderID) != "" && strings.TrimSpace(tokenpay.TokenID) != "" {
			ref := strings.TrimSpace(tokenpay.OrderID)
			if !capSnap.tokenpay {
				return false, "unconfigured_provider:tokenpay", ref, nil
			}
			ok, reason, dbErr := verify(ref, strings.TrimSpace(tokenpay.TokenID), constants.PaymentProviderTokenpay, "")
			return ok, reason, ref, dbErr
		}
	}

	// 3. Epusdt / Bepusdt shape
	var usdtProbe struct {
		PID     string `json:"pid"`
		TradeID string `json:"trade_id"`
		OrderID string `json:"order_id"`
	}
	if err := json.Unmarshal([]byte(raw), &usdtProbe); err == nil {
		oid := strings.TrimSpace(usdtProbe.OrderID)
		tid := strings.TrimSpace(usdtProbe.TradeID)
		if strings.TrimSpace(usdtProbe.PID) != "" && tid != "" && oid != "" {
			if !capSnap.legacyEpusdt {
				return false, "unconfigured_or_chain_only_provider:epusdt", oid, nil
			}
			ok, reason, dbErr := verify(oid, tid, constants.PaymentProviderEpusdt, "")
			return ok, reason, oid, dbErr
		}
		if tid != "" && oid != "" {
			if !capSnap.bepusdt {
				return false, "unconfigured_provider:bepusdt", oid, nil
			}
			ok, reason, dbErr := verify(oid, tid, constants.PaymentProviderBepusdt, "")
			return ok, reason, oid, dbErr
		}
	}

	return false, "malformed_or_unknown_json", "-", nil
}

func parseNonMutatingForm(r *http.Request, body []byte) url.Values {
	out := url.Values{}
	if r != nil && r.URL != nil && r.URL.RawQuery != "" {
		normalizedQuery := strings.ReplaceAll(strings.ReplaceAll(r.URL.RawQuery, "&amp;", "&"), ";", "&")
		if qv, err := url.ParseQuery(normalizedQuery); err == nil {
			for k, vals := range qv {
				out[k] = append(out[k], vals...)
			}
		}
	}
	ct := ""
	if r != nil {
		ct = strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	}
	// Match net/http ParseForm semantics (application/x-www-form-urlencoded*) plus lenient form POST fallback.
	if len(body) > 0 && (ct == "" || strings.HasPrefix(ct, "application/x-www-form-urlencoded")) {
		if bv, err := url.ParseQuery(string(body)); err == nil && len(bv) > 0 {
			// PostForm takes precedence over URL query parameters, matching parseCallbackForm in form_callbacks.go.
			merged := url.Values{}
			for k, vals := range bv {
				merged[k] = append(merged[k], vals...)
			}
			for k, vals := range out {
				if _, exists := merged[k]; !exists {
					merged[k] = append(merged[k], vals...)
				}
			}
			return merged
		}
	}
	return out
}

func firstFormVal(form url.Values, key string) string {
	if vals, ok := form[key]; ok && len(vals) > 0 {
		return strings.TrimSpace(vals[0])
	}
	return ""
}

func isAlipayFormEnvelope(form url.Values) bool {
	if firstFormVal(form, "sign") == "" {
		return false
	}
	hasNotify := firstFormVal(form, "notify_id") != "" ||
		firstFormVal(form, "notify_type") != "" ||
		firstFormVal(form, "buyer_id") != ""
	hasOrder := firstFormVal(form, "out_trade_no") != "" ||
		firstFormVal(form, "trade_no") != ""
	return hasNotify && hasOrder
}

func isEpayFormEnvelope(form url.Values) bool {
	return firstFormVal(form, "pid") != "" &&
		firstFormVal(form, "out_trade_no") != "" &&
		firstFormVal(form, "trade_status") != ""
}
