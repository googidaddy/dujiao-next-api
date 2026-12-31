package maimenext

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	ginutil "github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

const (
	payGuideCountdownSeconds = 5
	payGuideDefaultTTL       = 30 * time.Minute
	payGuideTokenSeparator   = "."
)

// payGuidePaymentReader 抽象中转页所需的最小支付/渠道只读能力。
type payGuidePaymentReader interface {
	GetPayment(id uint) (*paymentdomain.Payment, error)
	GetChannel(id uint) (*paymentdomain.PaymentChannel, error)
}

// payGuideOrderReader 抽象订单归属校验能力（用户订单与游客订单）。
type payGuideOrderReader interface {
	GetOrderByUserOrderNoForTenant(tenant resellercontract.TenantContext, orderNo string, userID uint) (*orderdomain.Order, error)
	GetOrderByGuestOrderNoForTenant(tenant resellercontract.TenantContext, orderNo, email, password string) (*orderdomain.Order, error)
}

// payGuideRechargeReader 抽象钱包充值单归属校验能力。
type payGuideRechargeReader interface {
	GetRechargeOrderByPaymentIDAndUser(paymentID, userID uint) (*walletdomain.RechargeOrder, error)
}

// PayGuideHandler 负责支付宝跳转前的中转提示页与签名链接签发。
type PayGuideHandler struct {
	payments  payGuidePaymentReader
	orders    payGuideOrderReader
	recharges payGuideRechargeReader
	secret    []byte
	now       func() time.Time
}

type payGuideTokenPayload struct {
	PaymentID uint   `json:"p"`
	ExpiresAt int64  `json:"e"`
	OrderNo   string `json:"n"`
}

type payGuidePageData struct {
	Amount    string
	OrderNo   string
	Countdown int
	TargetURL string
}

var payGuidePageTemplate = template.Must(template.New("pay_guide").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="robots" content="noindex,nofollow">
<title>付款前请确认</title>
<style>
*{box-sizing:border-box}
html,body{margin:0;padding:0;background:#f5f5f5;color:#1a1a1a;font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Helvetica Neue",Arial,sans-serif}
.page{max-width:420px;margin:0 auto;padding:16px 12px 32px}
.top{text-align:center;font-size:13px;color:#8a8a8a;letter-spacing:.04em;padding:6px 0 14px}
.card{background:#fff;border:1px solid #e8e8e8;border-radius:16px;padding:22px 16px 20px}
.amount{font-size:34px;font-weight:600;text-align:center;line-height:1.15}
.order{font-size:12px;color:#8a8a8a;text-align:center;margin-top:8px;word-break:break-all}
.divider{height:1px;background:#eee;margin:18px 0}
.warn{background:#fff1f0;border-left:3px solid #d93025;border-radius:8px;padding:14px 12px}
.warn-title{font-size:15px;font-weight:600;line-height:1.5;color:#1a1a1a}
.warn-sub{font-size:13px;line-height:1.5;color:#d93025;margin-top:4px}
.warn-scam{font-size:16px;font-weight:600;line-height:1.55;color:#d93025;margin-top:10px;padding-top:10px;border-top:1px solid #f3d1ce}
.warn-desc{font-size:13px;line-height:1.75;color:#1a1a1a;margin-top:6px}
.count{margin-top:18px;text-align:center;font-size:13px;color:#8a8a8a;line-height:1.5}
.count b{font-size:24px;font-weight:600;color:#1a1a1a;vertical-align:-3px;margin-right:2px}
.bar{margin-top:8px;height:3px;border-radius:2px;background:#e8e8e8;overflow:hidden}
.bar i{display:block;height:100%;width:100%;background:#1677ff;border-radius:2px;transition:width 1s linear}
.hint{margin-top:10px;font-size:12px;color:#8a8a8a;text-align:center;line-height:1.5}
</style>
</head>
<body>
<div class="page">
  <div class="top">付款前请确认</div>
  <div class="card">
    <div class="amount">{{.Amount}}</div>
    <div class="order">订单号 {{.OrderNo}}</div>
    <div class="divider"></div>
    <div class="warn">
      <div class="warn-title">这是麦门商店的订单</div>
      <div class="warn-sub">（如不清楚请立即关闭拒绝支付）</div>
      <div class="warn-scam">截图二维码让你扫码支付一定是诈骗！</div>
      <div class="warn-desc">如果您不认识这笔订单，或有人以刷单、解冻、退款、代付等理由引导您付款，请立即关闭本页面拒绝付款。</div>
    </div>
    <div class="count" id="guide-count"><b id="guide-num">{{.Countdown}}</b>秒后自动前往支付宝…</div>
    <div class="bar"><i id="guide-bar"></i></div>
    <div class="hint">关闭本页面即不会跳转、不会付款</div>
  </div>
</div>
<script>
(function(){
  var target = {{.TargetURL}};
  var total = {{.Countdown}};
  var left = total;
  var num = document.getElementById('guide-num');
  var text = document.getElementById('guide-count');
  var bar = document.getElementById('guide-bar');
  function render(){
    if (left <= 0) {
      text.textContent = '正在前往支付宝…';
      bar.style.width = '0%';
      window.location.replace(target);
      return;
    }
    num.textContent = String(left);
    bar.style.width = String(Math.round(left / total * 100)) + '%';
    left--;
    window.setTimeout(render, 1000);
  }
  render();
})();
</script>
</body>
</html>`))

// NewPayGuideHandler 从容器装配中转页处理器。
func NewPayGuideHandler(c *container.Container) *PayGuideHandler {
	if c == nil || c.PaymentService == nil || c.OrderService == nil || c.WalletRepo == nil {
		panic("pay guide handler: required dependency is nil")
	}
	return &PayGuideHandler{
		payments:  c.PaymentService,
		orders:    c.OrderService,
		recharges: c.WalletRepo,
		secret:    payGuideSecret(c),
		now:       time.Now,
	}
}

func newPayGuideHandlerWithDeps(
	payments payGuidePaymentReader,
	orders payGuideOrderReader,
	recharges payGuideRechargeReader,
	secret string,
	now func() time.Time,
) *PayGuideHandler {
	if now == nil {
		now = time.Now
	}
	return &PayGuideHandler{
		payments:  payments,
		orders:    orders,
		recharges: recharges,
		secret:    derivePayGuideKey(secret),
		now:       now,
	}
}

func payGuideSecret(c *container.Container) []byte {
	raw := ""
	if c != nil && c.Config != nil {
		raw = strings.TrimSpace(c.Config.App.SecretKey)
		if raw == "" {
			raw = strings.TrimSpace(c.Config.UserJWT.SecretKey)
		}
	}
	return derivePayGuideKey(raw)
}

func derivePayGuideKey(secret string) []byte {
	sum := sha256.Sum256([]byte("maimen-pay-guide:v1:" + secret))
	return sum[:]
}

// MountPayGuidePageRoutes 挂载手机扫码后打开的中转提示页（根路径 GET，不走 SPA 兜底）。
func MountPayGuidePageRoutes(r *gin.Engine, c *container.Container) {
	if r == nil || c == nil {
		panic("pay guide page routes: required dependency is nil")
	}
	h := NewPayGuideHandler(c)
	r.GET("/pay-guide/:token", h.RenderGuidePage)
}

// RegisterPayGuideRoutes 注册换取中转页链接的接口（用户态与游客态各自鉴权）。
func RegisterPayGuideRoutes(user gin.IRoutes, guest gin.IRoutes, c *container.Container) {
	if user == nil || guest == nil || c == nil {
		panic("pay guide routes: required dependency is nil")
	}
	h := NewPayGuideHandler(c)
	user.GET("/payments/guide", h.UserGuideURL)
	guest.GET("/payments/guide", h.GuestGuideURL)
}

type payGuideQuery struct {
	OrderNo   string `form:"order_no" binding:"required"`
	PaymentID uint   `form:"payment_id" binding:"required"`
}

// UserGuideURL 为登录用户的待付支付宝订单/充值单签发中转页链接。
func (h *PayGuideHandler) UserGuideURL(c *gin.Context) {
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	var query payGuideQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	now := h.now()
	payment, ok := h.loadGuidePayment(query.PaymentID, now)
	if !ok {
		ginutil.RespondError(c, response.CodeNotFound, "error.payment_not_found", nil)
		return
	}
	tenant := resellercontract.TenantOrMain(c.Request.Context())
	orderNo, ok := h.resolveUserOwnership(c, tenant, uid, payment, strings.TrimSpace(query.OrderNo))
	if !ok {
		ginutil.RespondError(c, response.CodeNotFound, "error.payment_not_found", nil)
		return
	}
	h.respondGuideURL(c, payment, orderNo, now)
}

// GuestGuideURL 为游客待付支付宝订单签发中转页链接。
func (h *PayGuideHandler) GuestGuideURL(c *gin.Context) {
	email, password, ok := ginutil.GetGuestCredentials(c)
	if !ok {
		ginutil.RespondError(c, response.CodeBadRequest, "error.guest_email_required", nil)
		return
	}
	var query payGuideQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	now := h.now()
	payment, ok := h.loadGuidePayment(query.PaymentID, now)
	if !ok || payment.OrderID == 0 {
		ginutil.RespondError(c, response.CodeNotFound, "error.payment_not_found", nil)
		return
	}
	tenant := resellercontract.TenantOrMain(c.Request.Context())
	order, err := h.orders.GetOrderByGuestOrderNoForTenant(tenant, strings.TrimSpace(query.OrderNo), email, password)
	if err != nil || order == nil || order.ID != payment.OrderID || order.UserID != 0 || order.Status != constants.OrderStatusPendingPayment {
		ginutil.RespondError(c, response.CodeNotFound, "error.payment_not_found", nil)
		return
	}
	h.respondGuideURL(c, payment, order.OrderNo, now)
}

func (h *PayGuideHandler) resolveUserOwnership(
	c *gin.Context,
	tenant resellercontract.TenantContext,
	uid uint,
	payment *paymentdomain.Payment,
	orderNo string,
) (string, bool) {
	if payment.OrderID != 0 {
		order, err := h.orders.GetOrderByUserOrderNoForTenant(tenant, orderNo, uid)
		if err != nil || order == nil || order.ID != payment.OrderID || order.UserID != uid || order.Status != constants.OrderStatusPendingPayment {
			return "", false
		}
		return order.OrderNo, true
	}
	recharge, err := h.recharges.GetRechargeOrderByPaymentIDAndUser(payment.ID, uid)
	if err != nil || recharge == nil || recharge.RechargeNo != orderNo || recharge.PaymentID != payment.ID || recharge.Status != constants.WalletRechargeStatusPending {
		return "", false
	}
	return recharge.RechargeNo, true
}

// loadGuidePayment 只接受官方支付宝、跳转类交互模式、待支付且未过期的支付单。
func (h *PayGuideHandler) loadGuidePayment(paymentID uint, now time.Time) (*paymentdomain.Payment, bool) {
	if paymentID == 0 {
		return nil, false
	}
	payment, err := h.payments.GetPayment(paymentID)
	if err != nil || payment == nil {
		return nil, false
	}
	if payment.ProviderType != constants.PaymentProviderOfficial || payment.ChannelType != constants.PaymentChannelTypeAlipay {
		return nil, false
	}
	switch strings.ToLower(strings.TrimSpace(payment.InteractionMode)) {
	case constants.PaymentInteractionPage, constants.PaymentInteractionWAP, constants.PaymentInteractionRedirect:
	default:
		return nil, false
	}
	if payment.Status != constants.PaymentStatusPending && payment.Status != constants.PaymentStatusInitiated {
		return nil, false
	}
	if payment.SupersededAt != nil {
		return nil, false
	}
	if payment.ExpiredAt != nil && !payment.ExpiredAt.After(now) {
		return nil, false
	}
	if strings.TrimSpace(payment.PayURL) == "" {
		return nil, false
	}
	return payment, true
}

func (h *PayGuideHandler) respondGuideURL(c *gin.Context, payment *paymentdomain.Payment, orderNo string, now time.Time) {
	token, ok := h.signToken(payment, orderNo, now)
	if !ok {
		ginutil.RespondError(c, response.CodeNotFound, "error.payment_not_found", nil)
		return
	}
	c.Header("Cache-Control", "no-store, private, max-age=0")
	response.Success(c, gin.H{"guide_url": payGuideBaseURL(c) + token})
}

func (h *PayGuideHandler) signToken(payment *paymentdomain.Payment, orderNo string, now time.Time) (string, bool) {
	expiresAt := now.Add(payGuideDefaultTTL)
	if payment.ExpiredAt != nil && payment.ExpiredAt.After(now) && payment.ExpiredAt.Before(expiresAt) {
		expiresAt = *payment.ExpiredAt
	}
	payload := payGuideTokenPayload{
		PaymentID: payment.ID,
		ExpiresAt: expiresAt.Unix(),
		OrderNo:   orderNo,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", false
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	return encoded + payGuideTokenSeparator + h.signPayload(encoded), true
}

func (h *PayGuideHandler) signPayload(encoded string) string {
	mac := hmac.New(sha256.New, h.secret)
	mac.Write([]byte(encoded))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *PayGuideHandler) verifyToken(token string, now time.Time) (payGuideTokenPayload, bool) {
	var payload payGuideTokenPayload
	parts := strings.Split(strings.TrimSpace(token), payGuideTokenSeparator)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return payload, false
	}
	expected := h.signPayload(parts[0])
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return payload, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return payload, false
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, false
	}
	if payload.PaymentID == 0 || payload.ExpiresAt <= now.Unix() || strings.TrimSpace(payload.OrderNo) == "" {
		return payload, false
	}
	return payload, true
}

// RenderGuidePage 渲染手机扫码后看到的 5 秒倒计时提示页。
func (h *PayGuideHandler) RenderGuidePage(c *gin.Context) {
	c.Header("Cache-Control", "no-store, private, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")

	now := h.now()
	payload, ok := h.verifyToken(c.Param("token"), now)
	if !ok {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	payment, ok := h.loadGuidePayment(payload.PaymentID, now)
	if !ok {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	targetURL, ok := h.allowedPayURL(payment)
	if !ok {
		c.String(http.StatusNotFound, "404 page not found")
		return
	}
	data := payGuidePageData{
		Amount:    formatPayGuideAmount(payment),
		OrderNo:   payload.OrderNo,
		Countdown: payGuideCountdownSeconds,
		TargetURL: targetURL,
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := payGuidePageTemplate.Execute(c.Writer, data); err != nil {
		c.String(http.StatusInternalServerError, "500 internal server error")
		return
	}
}

// allowedPayURL 只允许跳转 https 的支付宝官方网关（或渠道配置的网关域名），避免开放重定向。
func (h *PayGuideHandler) allowedPayURL(payment *paymentdomain.Payment) (string, bool) {
	raw := strings.TrimSpace(payment.PayURL)
	parsed, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Hostname() == "" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "alipay.com" || strings.HasSuffix(host, ".alipay.com") {
		return raw, true
	}
	channel, err := h.payments.GetChannel(payment.ChannelID)
	if err != nil || channel == nil {
		return "", false
	}
	gatewayRaw, _ := channel.ConfigJSON["gateway_url"].(string)
	gateway, err := url.Parse(strings.TrimSpace(gatewayRaw))
	if err != nil || gateway.Hostname() == "" {
		return "", false
	}
	if strings.EqualFold(gateway.Hostname(), host) {
		return raw, true
	}
	return "", false
}

func formatPayGuideAmount(payment *paymentdomain.Payment) string {
	amount := payment.Amount.Decimal.StringFixed(2)
	currency := strings.ToUpper(strings.TrimSpace(payment.Currency))
	switch currency {
	case "", "CNY", "RMB":
		return "￥" + amount
	default:
		return currency + " " + amount
	}
}

func payGuideBaseURL(c *gin.Context) string {
	scheme := "https"
	if proto := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0]); proto != "" {
		if strings.EqualFold(proto, "http") {
			scheme = "http"
		}
	} else if c.Request.TLS == nil {
		scheme = "http"
	}
	host := strings.TrimSpace(c.Request.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + "/pay-guide/"
}
