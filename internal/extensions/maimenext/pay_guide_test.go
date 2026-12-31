package maimenext

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

var errGuideFakeNotFound = errors.New("not found")

type fakeGuidePayments struct {
	payments map[uint]*paymentdomain.Payment
	channels map[uint]*paymentdomain.PaymentChannel
}

func (f *fakeGuidePayments) GetPayment(id uint) (*paymentdomain.Payment, error) {
	return f.payments[id], nil
}

func (f *fakeGuidePayments) GetChannel(id uint) (*paymentdomain.PaymentChannel, error) {
	return f.channels[id], nil
}

type fakeGuideOrders struct {
	userOrders  map[string]*orderdomain.Order
	guestOrders map[string]*orderdomain.Order
}

func (f *fakeGuideOrders) GetOrderByUserOrderNoForTenant(_ resellercontract.TenantContext, orderNo string, userID uint) (*orderdomain.Order, error) {
	order := f.userOrders[orderNo]
	if order == nil || order.UserID != userID {
		return nil, errGuideFakeNotFound
	}
	return order, nil
}

func (f *fakeGuideOrders) GetOrderByGuestOrderNoForTenant(_ resellercontract.TenantContext, orderNo, email, password string) (*orderdomain.Order, error) {
	order := f.guestOrders[orderNo]
	if order == nil || email != "guest@example.com" || password != "secret" {
		return nil, errGuideFakeNotFound
	}
	return order, nil
}

type fakeGuideRecharges struct {
	byPayment map[uint]*walletdomain.RechargeOrder
}

func (f *fakeGuideRecharges) GetRechargeOrderByPaymentIDAndUser(paymentID, userID uint) (*walletdomain.RechargeOrder, error) {
	recharge := f.byPayment[paymentID]
	if recharge == nil || recharge.UserID != userID {
		return nil, nil
	}
	return recharge, nil
}

func newGuideTestPayment() *paymentdomain.Payment {
	expiresAt := time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC)
	return &paymentdomain.Payment{
		ID:              42,
		OrderID:         100,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeAlipay,
		InteractionMode: constants.PaymentInteractionPage,
		Amount:          money.FromDecimal(decimal.RequireFromString("12.80")),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		PayURL:          "https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay&out_trade_no=ORDER1",
		ExpiredAt:       &expiresAt,
	}
}

func newGuideTestHandler(payment *paymentdomain.Payment, orders *fakeGuideOrders, recharges *fakeGuideRecharges, now time.Time) *PayGuideHandler {
	payments := &fakeGuidePayments{
		payments: map[uint]*paymentdomain.Payment{},
		channels: map[uint]*paymentdomain.PaymentChannel{
			1: {ID: 1, ConfigJSON: map[string]interface{}{"gateway_url": "https://openapi.alipay.com/gateway.do"}},
		},
	}
	if payment != nil {
		payments.payments[payment.ID] = payment
	}
	if orders == nil {
		orders = &fakeGuideOrders{}
	}
	if recharges == nil {
		recharges = &fakeGuideRecharges{}
	}
	return newPayGuideHandlerWithDeps(payments, orders, recharges, "test-secret", func() time.Time { return now })
}

func TestPayGuideTokenRejectsTamperAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	payment := newGuideTestPayment()
	handler := newGuideTestHandler(payment, nil, nil, now)

	token, ok := handler.signToken(payment, "ORDER1", now)
	if !ok {
		t.Fatal("signToken failed")
	}
	payload, ok := handler.verifyToken(token, now)
	if !ok || payload.PaymentID != 42 || payload.OrderNo != "ORDER1" {
		t.Fatalf("unexpected payload: %+v ok=%v", payload, ok)
	}
	if _, ok := handler.verifyToken(token+"x", now); ok {
		t.Fatal("tampered token must be rejected")
	}
	if _, ok := handler.verifyToken(token, now.Add(2*time.Hour)); ok {
		t.Fatal("expired token must be rejected")
	}
}

func TestPayGuidePageRendersChineseWarningAndTarget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	payment := newGuideTestPayment()
	handler := newGuideTestHandler(payment, nil, nil, now)
	token, _ := handler.signToken(payment, "ORDER1", now)

	router := gin.New()
	router.GET("/pay-guide/:token", handler.RenderGuidePage)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/pay-guide/"+token, nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, want := range []string{
		"这是麦门商店的订单",
		"（如不清楚请立即关闭拒绝支付）",
		"截图二维码让你扫码支付一定是诈骗！",
		"如果您不认识这笔订单，或有人以刷单、解冻、退款、代付等理由引导您付款，请立即关闭本页面拒绝付款。",
		"￥12.80",
		"ORDER1",
		"window.location.replace(target)",
		"openapi.alipay.com",
		"alipay.trade.page.pay",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Contains(body, "❌") {
		t.Error("page should not contain red cross emoji")
	}
	if got := recorder.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Errorf("unexpected cache control: %q", got)
	}
	if got := recorder.Header().Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Errorf("unexpected robots header: %q", got)
	}
}

func TestPayGuidePageEscapesOrderNo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	payment := newGuideTestPayment()
	handler := newGuideTestHandler(payment, nil, nil, now)
	token, _ := handler.signToken(payment, `<script>alert(1)</script>`, now)

	router := gin.New()
	router.GET("/pay-guide/:token", handler.RenderGuidePage)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/pay-guide/"+token, nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "<script>alert(1)</script>") {
		t.Fatal("order number must be HTML-escaped")
	}
}

func TestPayGuidePageRejectsInvalidStates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)

	cases := []struct {
		name   string
		mutate func(*paymentdomain.Payment)
		token  string
	}{
		{name: "bad token", token: "not-a-token"},
		{name: "expired payment", mutate: func(p *paymentdomain.Payment) {
			expired := now.Add(-time.Minute)
			p.ExpiredAt = &expired
		}},
		{name: "non alipay target", mutate: func(p *paymentdomain.Payment) {
			p.PayURL = "https://evil.example/pay"
		}},
		{name: "http target", mutate: func(p *paymentdomain.Payment) {
			p.PayURL = "http://openapi.alipay.com/gateway.do"
		}},
		{name: "not official", mutate: func(p *paymentdomain.Payment) {
			p.ProviderType = "epay"
		}},
		{name: "not pending", mutate: func(p *paymentdomain.Payment) {
			p.Status = constants.PaymentStatusSuccess
		}},
		{name: "qr mode", mutate: func(p *paymentdomain.Payment) {
			p.InteractionMode = constants.PaymentInteractionQR
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payment := newGuideTestPayment()
			handler := newGuideTestHandler(payment, nil, nil, now)
			token := tc.token
			if token == "" {
				if tc.mutate != nil {
					tc.mutate(payment)
				}
				// 用变更后的支付单重新生成 token，确保校验发生在页面渲染阶段。
				var ok bool
				token, ok = handler.signToken(payment, "ORDER1", now)
				if !ok {
					t.Fatal("signToken failed")
				}
			}
			router := gin.New()
			router.GET("/pay-guide/:token", handler.RenderGuidePage)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/pay-guide/"+token, nil))
			if recorder.Code != http.StatusNotFound {
				t.Fatalf("expected 404, got %d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func decodeGuideResponse(t *testing.T, recorder *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	var payload struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			GuideURL string `json:"guide_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v body=%s", err, recorder.Body.String())
	}
	return payload.StatusCode, payload.Data.GuideURL
}

func TestPayGuideUserGuideURLVerifiesOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	payment := newGuideTestPayment()
	orders := &fakeGuideOrders{userOrders: map[string]*orderdomain.Order{
		"ORDER1": {ID: 100, OrderNo: "ORDER1", UserID: 7, Status: constants.OrderStatusPendingPayment},
	}}
	handler := newGuideTestHandler(payment, orders, nil, now)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		if uid := c.GetHeader("X-Test-User"); uid != "" {
			c.Set("user_id", uint(7))
		}
		c.Next()
	})
	router.GET("/payments/guide", handler.UserGuideURL)

	request := httptest.NewRequest(http.MethodGet, "https://shop.example/payments/guide?order_no=ORDER1&payment_id=42", nil)
	request.Host = "shop.example"
	request.Header.Set("X-Forwarded-Proto", "https")
	request.Header.Set("X-Test-User", "1")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	statusCode, guideURL := decodeGuideResponse(t, recorder)
	if statusCode != 0 || !strings.HasPrefix(guideURL, "https://shop.example/pay-guide/") {
		t.Fatalf("expected guide url, got status=%d url=%q", statusCode, guideURL)
	}

	// 未登录（无 user_id）应返回未授权，不签发链接。
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/payments/guide?order_no=ORDER1&payment_id=42", nil))
	if statusCode, _ := decodeGuideResponse(t, recorder); statusCode == 0 {
		t.Fatal("anonymous request must not get guide url")
	}
}

func TestPayGuideUserGuideURLSupportsWalletRecharge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	payment := newGuideTestPayment()
	payment.OrderID = 0
	recharges := &fakeGuideRecharges{byPayment: map[uint]*walletdomain.RechargeOrder{
		42: {RechargeNo: "WR20261231", UserID: 7, PaymentID: 42, Status: constants.WalletRechargeStatusPending},
	}}
	handler := newGuideTestHandler(payment, nil, recharges, now)

	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Next() })
	router.GET("/payments/guide", handler.UserGuideURL)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/payments/guide?order_no=WR20261231&payment_id=42", nil))
	if statusCode, guideURL := decodeGuideResponse(t, recorder); statusCode != 0 || !strings.Contains(guideURL, "/pay-guide/") {
		t.Fatalf("expected recharge guide url, got status=%d url=%q", statusCode, guideURL)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/payments/guide?order_no=WR-OTHER&payment_id=42", nil))
	if statusCode, _ := decodeGuideResponse(t, recorder); statusCode == 0 {
		t.Fatal("mismatched recharge number must not get guide url")
	}
}

func TestPayGuideGuestGuideURLRequiresGuestCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 31, 13, 0, 0, 0, time.UTC)
	payment := newGuideTestPayment()
	orders := &fakeGuideOrders{guestOrders: map[string]*orderdomain.Order{
		"ORDER1": {ID: 100, OrderNo: "ORDER1", UserID: 0, Status: constants.OrderStatusPendingPayment},
	}}
	handler := newGuideTestHandler(payment, orders, nil, now)

	router := gin.New()
	router.GET("/payments/guide", handler.GuestGuideURL)

	token := base64.RawURLEncoding.EncodeToString([]byte("guest@example.com\nsecret"))
	request := httptest.NewRequest(http.MethodGet, "/payments/guide?order_no=ORDER1&payment_id=42", nil)
	request.Header.Set("Authorization", "Guest "+token)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if statusCode, guideURL := decodeGuideResponse(t, recorder); statusCode != 0 || !strings.Contains(guideURL, "/pay-guide/") {
		t.Fatalf("expected guest guide url, got status=%d url=%q", statusCode, guideURL)
	}

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/payments/guide?order_no=ORDER1&payment_id=42", nil))
	if statusCode, _ := decodeGuideResponse(t, recorder); statusCode == 0 {
		t.Fatal("missing guest credentials must not get guide url")
	}
}
