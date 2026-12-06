package publicconfighttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/gin-gonic/gin"
)

type googleAuthPublicStub map[string]interface{}

func (s googleAuthPublicStub) PublicConfig() map[string]interface{} {
	return map[string]interface{}(s)
}

func TestResolveGoogleAuthPublicConfig(t *testing.T) {
	tests := []struct {
		name     string
		source   GoogleAuthPublic
		fallback GoogleAuthFallback
		want     map[string]interface{}
	}{
		{
			name:     "fallback enabled",
			fallback: GoogleAuthFallback{Enabled: true, ClientID: " fallback-client "},
			want:     map[string]interface{}{"enabled": true, "client_id": "fallback-client"},
		},
		{
			name:     "service overrides fallback",
			source:   googleAuthPublicStub{"enabled": true, "client_id": " runtime-client ", "unexpected": "private"},
			fallback: GoogleAuthFallback{Enabled: false, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": true, "client_id": "runtime-client"},
		},
		{
			name:     "missing client id fails closed",
			source:   googleAuthPublicStub{"enabled": true, "client_id": ""},
			fallback: GoogleAuthFallback{Enabled: true, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": false, "client_id": ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveGoogleAuthPublicConfig(test.source, test.fallback); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("public config = %#v, want %#v", got, test.want)
			}
		})
	}
}

type memConfigCache struct {
	raw map[string][]byte
}

func (m *memConfigCache) CacheKey(_ *uint) string { return "public:config:main" }

func (m *memConfigCache) GetJSON(_ context.Context, key string, dest *map[string]interface{}) (bool, error) {
	b, ok := m.raw[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(b, dest)
}

func (m *memConfigCache) SetJSON(_ context.Context, key string, value interface{}, _ time.Duration) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if m.raw == nil {
		m.raw = make(map[string][]byte)
	}
	m.raw[key] = b
	return nil
}

type stubPublicSettings struct{}

func (stubPublicSettings) GetConfig(defaults map[string]interface{}) (map[string]interface{}, error) {
	out := make(map[string]interface{}, len(defaults))
	for k, v := range defaults {
		out[k] = v
	}
	return out, nil
}
func (stubPublicSettings) GetWalletRechargeChannelIDs() []uint { return nil }
func (stubPublicSettings) GetWalletOnlyPayment() bool          { return false }
func (stubPublicSettings) GetAffiliateSettingMap() (map[string]interface{}, error) {
	return map[string]interface{}{"enabled": false}, nil
}
func (stubPublicSettings) GetSMTPEnabled() bool                               { return false }
func (stubPublicSettings) GetRegistrationEnabled(def bool) (bool, error)      { return def, nil }
func (stubPublicSettings) GetEmailVerificationEnabled(def bool) (bool, error) { return def, nil }
func (stubPublicSettings) GetRegistrationInviteOnly() (bool, error)           { return false, nil }
func (stubPublicSettings) GetRegistrationEmailDomainPolicy() (bool, []string, error) {
	return false, nil, nil
}
func (stubPublicSettings) GetByKey(_ string) (interface{}, error)          { return nil, nil }
func (stubPublicSettings) GetActiveHomeAnnouncement() (jsonmap.JSON, bool) { return nil, false }

type stubPublicPayments struct{}

func (stubPublicPayments) GetOrderPaymentChannels() ([]map[string]interface{}, error) {
	return []map[string]interface{}{}, nil
}

type stubCaptchaPublic struct {
	trustedIP string
}

func (s stubCaptchaPublic) GetPublicSetting() (jsonmap.JSON, error) {
	return jsonmap.JSON{
		"provider": "turnstile",
		"scenes":   map[string]interface{}{"login": true},
	}, nil
}

func (s stubCaptchaPublic) IsAdminTrustedIP(clientIP string) bool {
	return clientIP == s.trustedIP
}

func TestGetConfigAdminCaptchaBypassNeverPollutesSharedCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cacheStore := &memConfigCache{}
	handler := NewHandler(
		cacheStore,
		stubPublicSettings{},
		stubPublicPayments{},
		stubCaptchaPublic{trustedIP: "104.224.158.58"},
		nil, TelegramAuthFallback{},
		nil, GoogleAuthFallback{},
		nil,
	)

	engine := gin.New()
	_ = engine.SetTrustedProxies([]string{"127.0.0.1/32"})
	engine.GET("/api/v1/public/config", handler.GetConfig)

	callWithIP := func(ip string) map[string]interface{} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/config", nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Forwarded-For", ip)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Data map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		return body.Data
	}

	first := callWithIP("104.224.158.58")
	if first["admin_captcha_bypass"] != true {
		t.Fatalf("expected admin_captcha_bypass=true for trusted IP on cold cache, got %#v", first["admin_captcha_bypass"])
	}
	var rawCached map[string]interface{}
	if err := json.Unmarshal(cacheStore.raw["public:config:main"], &rawCached); err != nil {
		t.Fatalf("unmarshal cached json: %v", err)
	}
	if _, exists := rawCached["admin_captcha_bypass"]; exists {
		t.Fatalf("shared public config cache must not persist admin_captcha_bypass: %#v", rawCached)
	}

	second := callWithIP("203.0.113.77")
	if _, exists := second["admin_captcha_bypass"]; exists {
		t.Fatalf("untrusted visitor must not receive admin_captcha_bypass, got %#v", second["admin_captcha_bypass"])
	}

	third := callWithIP("104.224.158.58")
	if third["admin_captcha_bypass"] != true {
		t.Fatalf("expected admin_captcha_bypass=true for trusted IP on warm cache, got %#v", third["admin_captcha_bypass"])
	}
}
