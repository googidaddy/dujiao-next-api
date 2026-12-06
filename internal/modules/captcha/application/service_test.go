package application

import (
	"testing"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/captcha/contract"
	settingssecurity "github.com/dujiao-next/internal/modules/settings/schema/security"
)

type settingReaderStub struct {
	setting settingssecurity.CaptchaSetting
}

func (s settingReaderStub) GetCaptchaSetting(config.CaptchaConfig) (settingssecurity.CaptchaSetting, error) {
	return s.setting, nil
}

type turnstileStub struct {
	cfg      settingssecurity.CaptchaTurnstileSetting
	token    string
	clientIP string
}

func (s *turnstileStub) Verify(cfg settingssecurity.CaptchaTurnstileSetting, token, clientIP string) error {
	s.cfg = cfg
	s.token = token
	s.clientIP = clientIP
	return nil
}

func TestVerifyTurnstileDelegatesToVerifier(t *testing.T) {
	setting := settingssecurity.CaptchaSetting{
		Provider: constants.CaptchaProviderTurnstile,
		Scenes: settingssecurity.CaptchaSceneSetting{
			Login: true,
		},
		Turnstile: settingssecurity.CaptchaTurnstileSetting{
			SecretKey: "secret",
			VerifyURL: "https://captcha.example/verify",
			TimeoutMS: 2000,
		},
	}
	verifier := &turnstileStub{}
	service := NewService(settingReaderStub{setting: setting}, config.CaptchaConfig{}, verifier)

	err := service.Verify(constants.CaptchaSceneLogin, contract.VerifyPayload{TurnstileToken: " token-1 "}, " 127.0.0.1 ")
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if verifier.token != "token-1" || verifier.clientIP != "127.0.0.1" || verifier.cfg.SecretKey != "secret" {
		t.Fatalf("turnstile input mismatch: token=%q ip=%q cfg=%#v", verifier.token, verifier.clientIP, verifier.cfg)
	}
}

func TestVerifyImageRequiresChallengePayload(t *testing.T) {
	setting := settingssecurity.CaptchaSetting{
		Provider: constants.CaptchaProviderImage,
		Scenes: settingssecurity.CaptchaSceneSetting{
			Login: true,
		},
	}
	service := NewService(settingReaderStub{setting: setting}, config.CaptchaConfig{}, &turnstileStub{})
	if err := service.Verify(constants.CaptchaSceneLogin, contract.VerifyPayload{}, ""); err != contract.ErrRequired {
		t.Fatalf("empty image captcha error got %v want ErrRequired", err)
	}
}

func TestVerifySkipsDisabledScene(t *testing.T) {
	setting := settingssecurity.CaptchaSetting{Provider: constants.CaptchaProviderTurnstile}
	service := NewService(settingReaderStub{setting: setting}, config.CaptchaConfig{}, nil)
	if err := service.Verify(constants.CaptchaSceneLogin, contract.VerifyPayload{}, ""); err != nil {
		t.Fatalf("disabled scene must skip captcha, got %v", err)
	}
}

func TestAdminTrustedIPBypassesOnlyAdminLoginScene(t *testing.T) {
	setting := settingssecurity.CaptchaSetting{
		Provider: constants.CaptchaProviderTurnstile,
		Scenes: settingssecurity.CaptchaSceneSetting{
			Login:            true,
			RegisterSendCode: true,
			ResetSendCode:    true,
			GuestCreateOrder: true,
			GiftCardRedeem:   true,
		},
		Turnstile: settingssecurity.CaptchaTurnstileSetting{
			SiteKey:   "site-key",
			SecretKey: "secret-key",
			VerifyURL: "https://captcha.example/verify",
			TimeoutMS: 2000,
		},
	}
	verifier := &turnstileStub{}
	service := NewService(settingReaderStub{setting: setting}, config.CaptchaConfig{}, verifier)
	if err := service.SetAdminTrustedIPs([]string{"104.224.158.58, 107.172.16.13", "198.51.100.0/24"}); err != nil {
		t.Fatalf("SetAdminTrustedIPs failed: %v", err)
	}

	// 1. 白名单 IP 访问后台登录：跳过 Turnstile 校验且不触发上游请求
	for _, ip := range []string{"104.224.158.58", "107.172.16.13", "::ffff:104.224.158.58", "198.51.100.42"} {
		if err := service.Verify(constants.CaptchaSceneAdminLogin, contract.VerifyPayload{}, ip); err != nil {
			t.Fatalf("trusted IP %s should bypass admin_login, got %v", ip, err)
		}
	}
	if verifier.token != "" {
		t.Fatalf("expected turnstile verifier not called on bypass, got token=%q", verifier.token)
	}

	// 2. 同一白名单 IP 访问前台顾客所有场景：绝不豁免，必须校验验证码
	customerScenes := []string{
		constants.CaptchaSceneLogin,
		constants.CaptchaSceneRegisterSendCode,
		constants.CaptchaSceneResetSendCode,
		constants.CaptchaSceneGuestCreateOrder,
		constants.CaptchaSceneGiftCardRedeem,
	}
	for _, scene := range customerScenes {
		if err := service.Verify(scene, contract.VerifyPayload{}, "104.224.158.58"); err != contract.ErrRequired {
			t.Fatalf("trusted IP must NOT bypass customer scene %q, got %v want ErrRequired", scene, err)
		}
	}

	// 3. 非白名单 IP 访问后台登录：必须校验验证码
	if err := service.Verify(constants.CaptchaSceneAdminLogin, contract.VerifyPayload{}, "203.0.113.99"); err != contract.ErrRequired {
		t.Fatalf("untrusted IP on admin_login got %v want ErrRequired", err)
	}
}

func TestSetAdminTrustedIPsRejectsWildcardAndMalformedEntries(t *testing.T) {
	service := NewService(nil, config.CaptchaConfig{}, nil)
	invalidInputs := [][]string{
		{"0.0.0.0/0"},
		{"::/0"},
		{"not-an-ip"},
		{"104.224.158.58/33"},
	}
	for _, raw := range invalidInputs {
		if err := service.SetAdminTrustedIPs(raw); err == nil {
			t.Fatalf("expected error for invalid trusted IP config %v, got nil", raw)
		}
	}
}
