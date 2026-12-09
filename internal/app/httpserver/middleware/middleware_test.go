package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
)

func TestResolveAllowedOrigin(t *testing.T) {
	got := resolveAllowedOrigin("https://example.com", []string{"*"}, false)
	if got != "*" {
		t.Fatalf("wildcard without credentials should return *, got %s", got)
	}

	got = resolveAllowedOrigin("https://example.com", []string{"*"}, true)
	if got != "https://example.com" {
		t.Fatalf("wildcard with credentials should echo origin, got %s", got)
	}

	got = resolveAllowedOrigin("https://a.example.com", []string{"https://a.example.com", "https://b.example.com"}, false)
	if got != "https://a.example.com" {
		t.Fatalf("allow-list should return matched origin, got %s", got)
	}

	got = resolveAllowedOrigin("https://x.example.com", []string{"https://a.example.com"}, false)
	if got != "" {
		t.Fatalf("unmatched origin should be empty, got %s", got)
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(RequestIDMiddleware())
	r.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"request_id": getRequestID(c)})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(requestIDHeader, "req-123")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	if w.Header().Get(requestIDHeader) != "req-123" {
		t.Fatalf("response request id want req-123 got %s", w.Header().Get(requestIDHeader))
	}
	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp["request_id"] != "req-123" {
		t.Fatalf("context request id want req-123 got %s", resp["request_id"])
	}

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	r.ServeHTTP(w2, req2)
	generated := w2.Header().Get(requestIDHeader)
	if generated == "" {
		t.Fatalf("generated request id should not be empty")
	}
	if resp := strings.TrimSpace(generated); resp == "" {
		t.Fatalf("generated request id should not be blank")
	}
}

func TestJWTAuthMiddlewareMissingSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(JWTAuthMiddleware("", nil))
	r.GET("/admin/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/ping", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	var resp struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.StatusCode != 401 {
		t.Fatalf("status_code want 401 got %d", resp.StatusCode)
	}
}

type stubUpstreamCredStore struct {
	cred *apicredentialdomain.ApiCredential
}

func (s stubUpstreamCredStore) GetByApiKey(apiKey string) (*apicredentialdomain.ApiCredential, error) {
	if s.cred != nil && s.cred.ApiKey == apiKey {
		return s.cred, nil
	}
	return nil, nil
}

func (s stubUpstreamCredStore) TouchLastUsedAt(uint, time.Time) error {
	return nil
}

func signedUpstreamRequest(t *testing.T, key, secret, remoteAddr string) *http.Request {
	t.Helper()
	body := []byte(`{"sku_id":1}`)
	ts := time.Now().Unix()
	sig := upstream.Sign(secret, http.MethodPost, "/api/v1/upstream/orders", ts, body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/upstream/orders", bytes.NewReader(body))
	req.RemoteAddr = remoteAddr
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(upstream.HeaderApiKey, key)
	req.Header.Set(upstream.HeaderTimestamp, strconv.FormatInt(ts, 10))
	req.Header.Set(upstream.HeaderSignature, sig)
	return req
}

func TestUpstreamAPIAuthMiddlewareEnforcesMandatoryIPWhitelist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	makeRouter := func(whitelist []string) *gin.Engine {
		r := gin.New()
		_ = r.SetTrustedProxies(nil)
		cred := &apicredentialdomain.ApiCredential{
			ID:          7,
			UserID:      99,
			ApiKey:      "dk_test_key",
			ApiSecret:   "dk_test_secret_1234567890",
			Status:      constants.ApiCredentialStatusApproved,
			IsActive:    true,
			IPWhitelist: whitelist,
			User: &userdomain.User{
				ID:     99,
				Status: constants.UserStatusActive,
			},
		}
		r.Use(UpstreamAPIAuthMiddleware(stubUpstreamCredStore{cred: cred}))
		r.POST("/api/v1/upstream/orders", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		return r
	}

	t.Run("rejects empty ip whitelist", func(t *testing.T) {
		r := makeRouter(nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, signedUpstreamRequest(t, "dk_test_key", "dk_test_secret_1234567890", "198.51.100.42:54321"))
		if w.Code != http.StatusForbidden {
			t.Fatalf("status=%d want 403 body=%s", w.Code, w.Body.String())
		}
		var resp map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["error_code"] != "ip_whitelist_required" {
			t.Fatalf("error_code=%v want ip_whitelist_required", resp["error_code"])
		}
	})

	t.Run("rejects non-whitelisted ip and ignores forged X-Forwarded-For", func(t *testing.T) {
		r := makeRouter([]string{"198.51.100.42"})
		req := signedUpstreamRequest(t, "dk_test_key", "dk_test_secret_1234567890", "203.0.113.77:54321")
		req.Header.Set("X-Forwarded-For", "198.51.100.42")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("status=%d want 403 body=%s", w.Code, w.Body.String())
		}
		var resp map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp["error_code"] != "ip_not_whitelisted" {
			t.Fatalf("error_code=%v want ip_not_whitelisted", resp["error_code"])
		}
	})

	t.Run("allows whitelisted ip and cidr", func(t *testing.T) {
		r := makeRouter([]string{"198.51.100.42", "203.0.113.0/24"})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, signedUpstreamRequest(t, "dk_test_key", "dk_test_secret_1234567890", "203.0.113.88:54321"))
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d want 200 body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("rejects empty secret even when ip is whitelisted", func(t *testing.T) {
		r := gin.New()
		_ = r.SetTrustedProxies(nil)
		cred := &apicredentialdomain.ApiCredential{
			ID:          8,
			UserID:      99,
			ApiKey:      "dk_uninit_key",
			ApiSecret:   "",
			Status:      constants.ApiCredentialStatusApproved,
			IsActive:    true,
			IPWhitelist: []string{"198.51.100.42"},
			User: &userdomain.User{
				ID:     99,
				Status: constants.UserStatusActive,
			},
		}
		r.Use(UpstreamAPIAuthMiddleware(stubUpstreamCredStore{cred: cred}))
		r.POST("/api/v1/upstream/orders", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, signedUpstreamRequest(t, "dk_uninit_key", "", "198.51.100.42:54321"))
		if w.Code != http.StatusForbidden {
			t.Fatalf("status=%d want 403 body=%s", w.Code, w.Body.String())
		}
	})
}
