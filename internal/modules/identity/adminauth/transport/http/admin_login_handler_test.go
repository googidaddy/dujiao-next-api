package adminauthhttp

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	captchahttp "github.com/dujiao-next/internal/modules/captcha/transport/http"
	admindomain "github.com/dujiao-next/internal/modules/identity/admin/domain"
	"github.com/gin-gonic/gin"
)

type spyCaptchaVerifier struct {
	scene    string
	clientIP string
}

func (s *spyCaptchaVerifier) Verify(scene string, _ captchahttp.CaptchaPayloadRequest, clientIP string) error {
	s.scene = scene
	s.clientIP = clientIP
	return nil
}

type stubLoginAuthService struct{}

func (stubLoginAuthService) Login(username, _ string) (*AuthLoginResult, error) {
	return &AuthLoginResult{
		RequiresTOTP: false,
		Admin:        &admindomain.Admin{ID: 1, Username: username},
		Token:        "jwt-token",
		ExpiresAt:    time.Now().Add(720 * time.Hour),
	}, nil
}

func (stubLoginAuthService) ChangePassword(_ uint, _, _ string) error { return nil }

func TestAdminLoginUsesDedicatedAdminLoginCaptchaScene(t *testing.T) {
	gin.SetMode(gin.TestMode)
	spy := &spyCaptchaVerifier{}
	h := NewAdminLoginHandler(stubLoginAuthService{}, spy, nil)

	engine := gin.New()
	_ = engine.SetTrustedProxies([]string{"127.0.0.1/32"})
	engine.POST("/api/v1/admin/login", h.AdminLogin)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/login", bytes.NewBufferString(`{"username":"admin","password":"secret"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:23456"
	req.Header.Set("X-Forwarded-For", "104.224.158.58")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	if spy.scene != constants.CaptchaSceneAdminLogin {
		t.Fatalf("captcha scene = %q, want %q", spy.scene, constants.CaptchaSceneAdminLogin)
	}
	if spy.clientIP != "104.224.158.58" {
		t.Fatalf("clientIP = %q, want 104.224.158.58", spy.clientIP)
	}
}
