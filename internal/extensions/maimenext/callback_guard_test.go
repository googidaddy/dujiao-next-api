package maimenext

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/constants"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"github.com/gin-gonic/gin"
)

type fakeChannelReader struct {
	channels []paymentdomain.PaymentChannel
}

func (f *fakeChannelReader) GetByID(id uint) (*paymentdomain.PaymentChannel, error) {
	for i := range f.channels {
		if f.channels[i].ID == id {
			ch := f.channels[i]
			return &ch, nil
		}
	}
	return nil, nil
}

func (f *fakeChannelReader) List(_ paymentcontract.ChannelListFilter) ([]paymentdomain.PaymentChannel, int64, error) {
	return f.channels, int64(len(f.channels)), nil
}

type fakePaymentReader struct {
	byGateway map[string]*paymentdomain.Payment
	byRef     map[string]*paymentdomain.Payment
}

func (f *fakePaymentReader) GetByGatewayOrderNo(gatewayOrderNo string) (*paymentdomain.Payment, error) {
	return f.byGateway[gatewayOrderNo], nil
}

func (f *fakePaymentReader) GetLatestByProviderRef(providerRef string) (*paymentdomain.Payment, error) {
	return f.byRef[providerRef], nil
}

type recordedAlert struct {
	input notificationcontract.EnqueueInput
}

type fakeAlertEnqueuer struct {
	alerts []recordedAlert
}

func (f *fakeAlertEnqueuer) Enqueue(input notificationcontract.EnqueueInput) error {
	f.alerts = append(f.alerts, recordedAlert{input: input})
	return nil
}

type fakeCallbackExceptionAlerter struct {
	calls []jsonmap.JSON
}

func (f *fakeCallbackExceptionAlerter) EnqueuePaymentExceptionAlert(_, _, _ string, data jsonmap.JSON) error {
	f.calls = append(f.calls, data)
	return nil
}

func newProductionLikeGuardEngine() (*gin.Engine, *fakeAlertEnqueuer, *int) {
	gin.SetMode(gin.TestMode)
	channels := &fakeChannelReader{
		channels: []paymentdomain.PaymentChannel{
			{
				ID:           1,
				Name:         "支付宝",
				ProviderType: constants.PaymentProviderOfficial,
				ChannelType:  constants.PaymentChannelTypeAlipay,
				IsActive:     true,
			},
			{
				ID:           2,
				Name:         "USDT-TRC20",
				ProviderType: constants.PaymentProviderEpusdt,
				ChannelType:  "usdt-trc20",
				IsActive:     true,
				ConfigJSON:   jsonmap.JSON{"fixed_payment_intent": true},
			},
		},
	}
	payments := &fakePaymentReader{
		byGateway: map[string]*paymentdomain.Payment{
			"DJP20261215REAL0001": {
				ID:                        101,
				ChannelID:                 1,
				GatewayOrderNo:            "DJP20261215REAL0001",
				ProviderType:              constants.PaymentProviderOfficial,
				ChannelType:               constants.PaymentChannelTypeAlipay,
				RequiresChainVerification: false,
			},
			"DJP20261215USDT0002": {
				ID:                        102,
				ChannelID:                 2,
				GatewayOrderNo:            "DJP20261215USDT0002",
				ProviderType:              constants.PaymentProviderEpusdt,
				ChannelType:               "usdt-trc20",
				RequiresChainVerification: true,
			},
		},
	}
	alerter := &fakeAlertEnqueuer{}
	upstreamHits := 0

	guard := NewPaymentCallbackGuardWithDeps(channels, payments, alerter, nil, "test")
	r := gin.New()
	r.POST("/api/v1/payments/callback", guard, func(c *gin.Context) {
		upstreamHits++
		rawBody, _ := io.ReadAll(c.Request.Body)
		if !strings.Contains(string(rawBody), "out_trade_no=DJP20261215REAL0001") {
			c.String(http.StatusInternalServerError, "corrupted_body")
			return
		}
		c.String(http.StatusOK, constants.AlipayCallbackSuccess)
	})
	r.GET("/api/v1/payments/callback", guard, func(c *gin.Context) {
		upstreamHits++
		c.String(http.StatusOK, "unexpected_get")
	})
	return r, alerter, &upstreamHits
}

func TestNormalizeClientSubnet(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"142.202.242.194", "142.202.242.194"},
		{"::ffff:142.202.242.194", "142.202.242.194"},
		{"2605:8340:0:58::3", "2605:8340:0:58::/64"},
		{"2605:8340:0:58:abcd:1234:5678:9999", "2605:8340:0:58::/64"},
		{"", "unknown"},
		{"not-an-ip", "unknown"},
	}
	for _, tc := range cases {
		if got := NormalizeClientSubnet(tc.in); got != tc.want {
			t.Errorf("NormalizeClientSubnet(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPaymentCallbackGuard_AdmitsRealAlipayOrderWithIntactBody(t *testing.T) {
	r, alerter, upstreamHits := newProductionLikeGuardEngine()

	body := "notify_id=n1&out_trade_no=DJP20261215REAL0001&trade_status=TRADE_SUCCESS&sign=REAL_RSA2_SIGN"
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payments/callback", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	req.RemoteAddr = "203.209.242.111:44321"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK || w.Body.String() != constants.AlipayCallbackSuccess {
		t.Fatalf("status=%d body=%q, want 200 %q", w.Code, w.Body.String(), constants.AlipayCallbackSuccess)
	}
	if *upstreamHits != 1 {
		t.Fatalf("upstreamHits = %d, want 1", *upstreamHits)
	}
	if len(alerter.alerts) != 0 {
		t.Fatalf("unexpected alerts emitted for valid Alipay order: %d", len(alerter.alerts))
	}
}

func TestPaymentCallbackGuard_ZeroOracleUniformResponseAcrossAllInvalidProbes(t *testing.T) {
	r, alerter, upstreamHits := newProductionLikeGuardEngine()

	probes := []struct {
		name        string
		ip          string
		contentType string
		headers     map[string]string
		body        string
	}{
		{
			name:        "garbage plain text",
			ip:          "198.51.100.10:1001",
			contentType: "text/plain",
			body:        "hello",
		},
		{
			name:        "unconfigured epay with SQLi out_trade_no",
			ip:          "198.51.100.11:1002",
			contentType: "application/x-www-form-urlencoded",
			body:        "pid=1&out_trade_no=' OR 1=1--&trade_status=TRADE_SUCCESS&sign=fake",
		},
		{
			name:        "unconfigured wechat v3 headers",
			ip:          "198.51.100.12:1003",
			contentType: "application/json",
			headers: map[string]string{
				"Wechatpay-Signature": "s",
				"Wechatpay-Timestamp": "1797333900",
				"Wechatpay-Nonce":     "n",
				"Wechatpay-Serial":    "SERIAL1",
			},
			body: `{"resource":{"ciphertext":"abc"}}`,
		},
		{
			name:        "chain-only epusdt callback blocked",
			ip:          "198.51.100.13:1004",
			contentType: "application/json",
			body:        `{"pid":"1000","trade_id":"T1","order_id":"DJP20261215USDT0002"}`,
		},
		{
			name:        "alipay format with non-existent order",
			ip:          "198.51.100.14:1005",
			contentType: "application/x-www-form-urlencoded; charset=UTF-8",
			body:        "notify_id=n1&out_trade_no=DJP20261215NONEXIST&trade_status=TRADE_SUCCESS&sign=fake",
		},
		{
			name:        "alipay format targeting chain-verified USDT order",
			ip:          "198.51.100.15:1006",
			contentType: "application/x-www-form-urlencoded",
			body:        "notify_id=n1&out_trade_no=DJP20261215USDT0002&trade_status=TRADE_SUCCESS&sign=fake",
		},
	}

	for _, tc := range probes {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/payments/callback", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			for hk, hv := range tc.headers {
				req.Header.Set(hk, hv)
			}
			req.RemoteAddr = tc.ip
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)

			if w.Code != http.StatusOK || w.Body.String() != constants.AlipayCallbackFail {
				t.Fatalf("%s: got status=%d body=%q, want uniform 200 %q", tc.name, w.Code, w.Body.String(), constants.AlipayCallbackFail)
			}
		})
	}

	if *upstreamHits != 0 {
		t.Fatalf("upstream handler should never be reached by invalid probes, got %d hits", *upstreamHits)
	}
	if len(alerter.alerts) != len(probes) {
		t.Fatalf("expected 1 first-touch alert per distinct attacking IP (%d), got %d", len(probes), len(alerter.alerts))
	}
}

func TestPaymentCallbackGuard_BlocksGETWhenEpayNotConfigured(t *testing.T) {
	r, alerter, upstreamHits := newProductionLikeGuardEngine()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/payments/callback", nil)
	req.RemoteAddr = "142.202.242.170:12345"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("GET status = %d, want 404", w.Code)
	}
	if *upstreamHits != 0 {
		t.Fatalf("upstreamHits = %d, want 0", *upstreamHits)
	}
	if len(alerter.alerts) != 1 {
		t.Fatalf("alerts = %d, want 1", len(alerter.alerts))
	}
}

func TestPaymentCallbackGuard_IPv6SubnetAggregationAndRateLimit(t *testing.T) {
	r, alerter, _ := newProductionLikeGuardEngine()

	// Simulate an attacker rotating 31 distinct /128 hosts inside 2605:8340:0:58::/64.
	for i := 1; i <= 31; i++ {
		body := fmt.Sprintf("pid=1&out_trade_no=PROBE_%d&trade_status=TRADE_SUCCESS", i)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/payments/callback", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = fmt.Sprintf("[2605:8340:0:58::%x]:40000", i)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		if i <= callbackSubnetMaxRequests {
			if w.Code != http.StatusOK || w.Body.String() != constants.AlipayCallbackFail {
				t.Fatalf("req #%d: got %d %q, want 200 %q", i, w.Code, w.Body.String(), constants.AlipayCallbackFail)
			}
		} else {
			if w.Code != http.StatusTooManyRequests {
				t.Fatalf("req #%d: expected 429 rate limit across /64 subnet, got %d", i, w.Code)
			}
		}
	}

	// Across 31 probes in the same 15m window, only 2 alerts must fire: #1 (first touch) and #25 (burst escalation).
	if len(alerter.alerts) != 2 {
		t.Fatalf("expected exactly 2 aggregated alerts (count=1 and count=25), got %d", len(alerter.alerts))
	}
}

func TestWrapPaymentCallbackAlerter_ThrottlesRealOrderSignatureFlood(t *testing.T) {
	inner := &fakeCallbackExceptionAlerter{}
	wrapped := WrapPaymentCallbackAlerter(inner, nil, "test")

	for i := 1; i <= 15; i++ {
		ip := fmt.Sprintf("2605:8340:0:5a::%x", i)
		if err := wrapped.EnqueuePaymentExceptionAlert("POST", "/api/v1/payments/callback", ip, jsonmap.JSON{
			"alert_type": "alipay_callback_handle_failed",
			"message":    "signature invalid",
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	if len(inner.calls) != 2 {
		t.Fatalf("expected 2 alerts (1st + 10th burst summary), got %d", len(inner.calls))
	}
}
