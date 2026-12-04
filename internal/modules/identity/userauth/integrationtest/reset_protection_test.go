package integrationtest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	emailverificationdomain "github.com/dujiao-next/internal/modules/identity/emailverification/domain"
	emailverificationstore "github.com/dujiao-next/internal/modules/identity/emailverification/infrastructure/gormstore"
	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	externalidentitystore "github.com/dujiao-next/internal/modules/identity/externalidentity/infrastructure/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	userauthcachestore "github.com/dujiao-next/internal/modules/identity/userauth/infrastructure/cachestore"
	userauthgormstore "github.com/dujiao-next/internal/modules/identity/userauth/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/mailbrand"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type countingEmailSender struct {
	sent    atomic.Int32
	failErr error
	mu      sync.Mutex
}

func (s *countingEmailSender) setFail(err error) {
	s.mu.Lock()
	s.failErr = err
	s.mu.Unlock()
}

func (s *countingEmailSender) SendVerifyCode(_, _, _, _ string, _ mailbrand.Brand) error {
	s.mu.Lock()
	err := s.failErr
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.sent.Add(1)
	return nil
}

type recordingResetAlertNotifier struct {
	mu      sync.Mutex
	windows []string
	limits  []int
}

func (n *recordingResetAlertNotifier) NotifyResetCircuitTripped(_ context.Context, window string, limit int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.windows = append(n.windows, window)
	n.limits = append(n.limits, limit)
}

func newResetProtectionEnv(
	t *testing.T,
	verifyCfg config.VerifyCodeConfig,
	nowFn func() time.Time,
) (*userauthapp.Service, *gorm.DB, *countingEmailSender, *recordingResetAlertNotifier) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db failed: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&userdomain.User{},
		&externalidentitydomain.Identity{},
		&emailverificationdomain.Code{},
		&settingsstore.SettingRecord{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	cfg := &config.Config{}
	cfg.Email.VerifyCode = verifyCfg
	cfg.UserJWT.SecretKey = "test-reset-secret-key"

	settings := settingsapp.NewService(settingsstore.New(db))
	sender := &countingEmailSender{}
	notifier := &recordingResetAlertNotifier{}
	svc := userauthapp.NewService(
		cfg,
		userstore.New(db),
		externalidentitystore.New(db),
		emailverificationstore.New(db),
		settings,
		sender,
		nil,
	)
	svc.SetAuthUnitOfWork(userauthgormstore.New(db))
	svc.SetResetSendQuotaGuard(userauthcachestore.NewResetSendGuard("test_prefix").WithClock(nowFn))
	svc.SetResetAlertNotifier(notifier)
	return svc, db, sender, notifier
}

func seedActiveUser(t *testing.T, db *gorm.DB, email string) {
	t.Helper()
	now := time.Now()
	u := &userdomain.User{
		Email:           email,
		PasswordHash:    "$2a$10$dummyhashtopreventtimingattacksxxxxxxxxxxxxxxxxxx",
		Status:          constants.UserStatusActive,
		EmailVerifiedAt: &now,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(u).Error; err != nil {
		t.Fatalf("seed user %s failed: %v", email, err)
	}
}

func TestResetSilentAntiEnumerationAndUniformCooldown(t *testing.T) {
	cur := time.Now()
	svc, db, sender, _ := newResetProtectionEnv(t, config.VerifyCodeConfig{
		SendIntervalSeconds:     60,
		ResetPerEmailDailyLimit: 3,
		ResetGlobal10MinLimit:   8,
		ResetGlobalHourlyLimit:  20,
		ResetGlobalDailyLimit:   50,
	}, func() time.Time { return cur })

	seedActiveUser(t, db, "buyer@gmail.com")

	// Unregistered email: silent nil return, 0 SMTP sent, but 60s cooldown is still armed.
	if err := svc.SendVerifyCode(context.Background(), "stranger@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); err != nil {
		t.Fatalf("unregistered email first request should return nil silently, got %v", err)
	}
	if sender.sent.Load() != 0 {
		t.Fatalf("unregistered email must not trigger SMTP, got sent=%d", sender.sent.Load())
	}
	if err := svc.SendVerifyCode(context.Background(), "stranger@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); !errors.Is(err, userauthapp.ErrVerifyCodeTooFrequent) {
		t.Fatalf("unregistered email rapid repeat should return ErrVerifyCodeTooFrequent, got %v", err)
	}

	// ResetPassword submission on unregistered email also returns ErrVerifyCodeInvalid instead of ErrNotFound.
	if err := svc.ResetPassword("stranger@gmail.com", "123456", "ValidPass123"); !errors.Is(err, userauthapp.ErrVerifyCodeInvalid) {
		t.Fatalf("unregistered ResetPassword should return ErrVerifyCodeInvalid, got %v", err)
	}
}

func TestResetPerEmailCapAndGlobalCircuitBreakerIsolation(t *testing.T) {
	cur := time.Now()
	var mu sync.Mutex
	advance := func(d time.Duration) {
		mu.Lock()
		cur = cur.Add(d)
		mu.Unlock()
	}
	nowFn := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}

	svc, db, sender, notifier := newResetProtectionEnv(t, config.VerifyCodeConfig{
		SendIntervalSeconds:     1,
		ResetPerEmailDailyLimit: 2,
		ResetGlobal10MinLimit:   3,
		ResetGlobalHourlyLimit:  10,
		ResetGlobalDailyLimit:   20,
	}, nowFn)

	seedActiveUser(t, db, "u1@gmail.com")
	seedActiveUser(t, db, "u2@gmail.com")
	seedActiveUser(t, db, "u3@gmail.com")

	// u1 sends twice (reaches per-email daily cap = 2).
	for i := 0; i < 2; i++ {
		if err := svc.SendVerifyCode(context.Background(), "u1@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); err != nil {
			t.Fatalf("u1 send #%d failed: %v", i+1, err)
		}
		time.Sleep(1100 * time.Millisecond)
		advance(2 * time.Second)
	}
	if sender.sent.Load() != 2 {
		t.Fatalf("expected 2 emails sent to u1, got %d", sender.sent.Load())
	}

	// u1 3rd attempt: silently dropped by per-email cap, MUST NOT consume the 3rd global slot!
	if err := svc.SendVerifyCode(context.Background(), "u1@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); err != nil {
		t.Fatalf("u1 3rd send should silently succeed, got %v", err)
	}
	if sender.sent.Load() != 2 {
		t.Fatalf("u1 3rd send should not invoke SMTP, got %d", sender.sent.Load())
	}

	// Because u1's rejected 3rd attempt did not burn global quota, u2 can still use the 3rd global slot!
	if err := svc.SendVerifyCode(context.Background(), "u2@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); err != nil {
		t.Fatalf("u2 should get the 3rd global slot, got %v", err)
	}
	if sender.sent.Load() != 3 {
		t.Fatalf("expected 3 total reset emails sent, got %d", sender.sent.Load())
	}

	// Now global 10m limit (3) is full: u3 triggers global circuit breaker + alert, while register still works!
	err := svc.SendVerifyCode(context.Background(), "u3@gmail.com", constants.VerifyPurposeReset, "zh-CN", "")
	if !errors.Is(err, userauthapp.ErrResetTemporarilyUnavailable) {
		t.Fatalf("u3 should hit global circuit breaker, got %v", err)
	}
	if len(notifier.windows) != 1 || notifier.windows[0] != "10m" {
		t.Fatalf("expected 1 alert for 10m window, got %v", notifier.windows)
	}

	// Registration verification emails remain completely unaffected!
	if err := svc.SendVerifyCode(context.Background(), "newbuyer@gmail.com", constants.VerifyPurposeRegister, "zh-CN", ""); err != nil {
		t.Fatalf("registration email must remain unaffected during reset circuit open, got %v", err)
	}
	if sender.sent.Load() != 4 {
		t.Fatalf("expected registration email to be sent (total=4), got %d", sender.sent.Load())
	}
}

func TestResetFailureRollsBackQuotaAndConcurrentBurstSendsOnce(t *testing.T) {
	svc, db, sender, _ := newResetProtectionEnv(t, config.VerifyCodeConfig{
		SendIntervalSeconds:     60,
		ResetPerEmailDailyLimit: 1,
		ResetGlobal10MinLimit:   5,
		ResetGlobalHourlyLimit:  10,
		ResetGlobalDailyLimit:   20,
	}, time.Now)

	seedActiveUser(t, db, "retry@gmail.com")
	seedActiveUser(t, db, "burst@gmail.com")

	// 1) Transient SMTP error rolls back both cooldown and daily cap=1 so immediate retry succeeds.
	sender.setFail(fmt.Errorf("smtp temporary error"))
	if err := svc.SendVerifyCode(context.Background(), "retry@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); err == nil {
		t.Fatal("expected smtp failure")
	}
	sender.setFail(nil)
	if err := svc.SendVerifyCode(context.Background(), "retry@gmail.com", constants.VerifyPurposeReset, "zh-CN", ""); err != nil {
		t.Fatalf("retry after SMTP error should succeed, got %v", err)
	}

	// 2) Concurrent 10 goroutines targeting burst@gmail.com must send exactly 1 email.
	before := sender.sent.Load()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = svc.SendVerifyCode(context.Background(), "burst@gmail.com", constants.VerifyPurposeReset, "zh-CN", "")
		}()
	}
	wg.Wait()
	if delta := sender.sent.Load() - before; delta != 1 {
		t.Fatalf("concurrent burst must send exactly 1 email, got %d", delta)
	}
}
