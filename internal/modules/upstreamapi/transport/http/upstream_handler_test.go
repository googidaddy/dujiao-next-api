package upstreamhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	memberlevelapp "github.com/dujiao-next/internal/modules/memberlevel/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	upstreamadapter "github.com/dujiao-next/internal/upstream"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type catalogFilterProducts struct {
	ProductService
	categoryID uint
	pageSize   int
}

func (s *catalogFilterProducts) ListForUpstreamSync(_ *time.Time, _ bool, _ int, pageSize int, categoryID uint) ([]productdomain.Product, int64, error) {
	s.categoryID = categoryID
	s.pageSize = pageSize
	return nil, 0, nil
}

func (s *catalogFilterProducts) ApplyAutoStockCounts([]productdomain.Product) error { return nil }

func TestListProductsCategoryFilter(t *testing.T) {
	products := &catalogFilterProducts{}
	handler := &Handler{Dependencies: Dependencies{Products: products}}
	for _, test := range []struct {
		query      string
		status     int
		categoryID uint
	}{
		{"?page_size=200&category_id=9", http.StatusOK, 9},
		{"?page_size=200", http.StatusOK, 0},
		{"?category_id=0", http.StatusBadRequest, 0},
		{"?category_id=abc", http.StatusBadRequest, 0},
	} {
		t.Run(test.query, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/upstream/products"+test.query, nil)
			handler.ListProducts(ctx)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d", recorder.Code, test.status)
			}
			if recorder.Code == http.StatusOK && (products.categoryID != test.categoryID || products.pageSize != 200) {
				t.Fatalf("category = %d, page size = %d", products.categoryID, products.pageSize)
			}
		})
	}
}

func TestMapCallbackStatus(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		expect string
	}{
		{name: "delivered keep delivered", input: "delivered", expect: "delivered"},
		{name: "completed map delivered", input: "completed", expect: "delivered"},
		{name: "fulfilled map delivered", input: "fulfilled", expect: "delivered"},
		{name: "canceled keep canceled", input: "canceled", expect: "canceled"},
		{name: "cancelled map canceled", input: "cancelled", expect: "canceled"},
		{name: "refunded keep refunded", input: "refunded", expect: "refunded"},
		{name: "partially refunded keep value", input: "partially_refunded", expect: "partially_refunded"},
		{name: "trim and lower", input: "  ReFuNdEd  ", expect: "refunded"},
		{name: "fallback normalized raw", input: "PROCESSING", expect: "processing"},
	}

	for _, tc := range tests {
		got := mapCallbackStatus(tc.input)
		if got != tc.expect {
			t.Fatalf("%s: want %q got %q", tc.name, tc.expect, got)
		}
	}
}

type stubConnections struct {
	conn *siteconnectiondomain.Connection
}

func (s stubConnections) GetByApiKey(string) (*siteconnectiondomain.Connection, error) {
	return s.conn, nil
}

type stubSecrets struct{}

func (stubSecrets) DecryptSecret(encrypted string) (string, error) { return encrypted, nil }

type stubProcurements struct {
	order   *procurementdomain.Order
	handled bool
}

func (s *stubProcurements) GetByLocalOrderNo(string) (*procurementdomain.Order, error) {
	return s.order, nil
}

func (s *stubProcurements) HandleUpstreamCallback(uint, string, *procurementcontract.Fulfillment) error {
	s.handled = true
	return nil
}

// TestHandleCallbackOwnership 保证回调只能由采购单所属连接、且上游订单号一致时才被受理。
func TestHandleCallbackOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name         string
		connectionID uint
		upstreamID   uint
		payloadID    uint
		wantHandled  bool
	}{
		{name: "同连接同上游单号放行", connectionID: 1, upstreamID: 88, payloadID: 88, wantHandled: true},
		{name: "上游单号未落库时只校验连接", connectionID: 1, upstreamID: 0, payloadID: 88, wantHandled: true},
		{name: "其它连接冒用本地订单号", connectionID: 2, upstreamID: 88, payloadID: 88, wantHandled: false},
		{name: "上游订单号不匹配", connectionID: 1, upstreamID: 88, payloadID: 99, wantHandled: false},
	}

	for _, tc := range cases {
		procurements := &stubProcurements{order: &procurementdomain.Order{
			ID:              7,
			ConnectionID:    tc.connectionID,
			LocalOrderNo:    "LOCAL-1",
			UpstreamOrderID: tc.upstreamID,
		}}
		handler := &Handler{Dependencies: Dependencies{
			Connections: stubConnections{conn: &siteconnectiondomain.Connection{
				ID: 1, ApiKey: "key-1", ApiSecret: "secret-1", Status: "active",
			}},
			ConnectionSecrets: stubSecrets{},
			Procurements:      procurements,
		}}

		timestamp := time.Now().Unix()
		body, _ := json.Marshal(callbackPayload{
			Event:             "order.fulfilled",
			OrderID:           tc.payloadID,
			DownstreamOrderNo: "LOCAL-1",
			Status:            "delivered",
			Timestamp:         timestamp,
		})

		request := httptest.NewRequest(http.MethodPost, "/api/v1/upstream/callback", bytes.NewReader(body))
		request.Header.Set(upstreamadapter.HeaderApiKey, "key-1")
		request.Header.Set(upstreamadapter.HeaderTimestamp, fmt.Sprintf("%d", timestamp))
		request.Header.Set(upstreamadapter.HeaderSignature,
			upstreamadapter.Sign("secret-1", http.MethodPost, "/api/v1/upstream/callback", timestamp, body))

		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = request
		handler.HandleCallback(c)

		if procurements.handled != tc.wantHandled {
			t.Fatalf("%s: handled=%v want %v (body %s)", tc.name, procurements.handled, tc.wantHandled, recorder.Body.String())
		}
	}
}

type formTestProducts struct{ product productdomain.Product }

func (s formTestProducts) GetByID(string) (*productdomain.Product, error) {
	p := s.product
	return &p, nil
}

type formTestSKUs struct{}

func (formTestSKUs) GetByID(uint) (*productdomain.ProductSKU, error) {
	return &productdomain.ProductSKU{ID: 19, ProductID: 18, IsActive: true, UpstreamEnabled: true}, nil
}

type formTestOrders struct {
	Orders
	received CreateOrderInput
}

func (s *formTestOrders) CreateOrder(input CreateOrderInput) (*orderdomain.Order, error) {
	s.received = input
	return &orderdomain.Order{ID: 100, OrderNo: "FORM-TEST", Status: constants.OrderStatusPendingPayment}, nil
}

type formTestPayments struct{}

func (formTestPayments) CreatePayment(CreatePaymentInput) (*CreatePaymentResult, error) {
	return &CreatePaymentResult{OrderPaid: true}, nil
}

type formTestRefs struct{}

func (formTestRefs) Create(*downstreamcallbackdomain.OrderRef) error { return nil }
func (formTestRefs) GetByCredentialAndDownstreamNo(uint, string) (*downstreamcallbackdomain.OrderRef, error) {
	return nil, nil
}

type formTestSettings struct{ Settings }

func (formTestSettings) GetSiteCurrency(string) (string, error) { return "CNY", nil }

// 接收端不得按交付类型丢弃 manual_form_data：对接商品（upstream）同样可能带必填表单。
func TestCreateOrderPassesManualFormDataForAllFulfillmentTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, kind := range []string{constants.FulfillmentTypeManual, constants.FulfillmentTypeAuto, constants.FulfillmentTypeUpstream} {
		t.Run(kind, func(t *testing.T) {
			orders := &formTestOrders{}
			handler := &Handler{Dependencies: Dependencies{
				ProductRepository: formTestProducts{productdomain.Product{ID: 18, IsActive: true, UpstreamEnabled: true, FulfillmentType: kind}},
				SKUs:              formTestSKUs{}, Orders: orders, Payments: formTestPayments{},
				DownstreamRefs: formTestRefs{}, Settings: formTestSettings{},
			}}
			body, _ := json.Marshal(map[string]interface{}{
				"sku_id": 19, "quantity": 1, "manual_form_data": map[string]interface{}{"x_handle": "fixture_user"},
			})
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/upstream/orders", bytes.NewReader(body))
			ctx.Request.Header.Set("Content-Type", "application/json")
			ctx.Set(upstreamUserIDKey, uint(1))
			ctx.Set(upstreamCredentialIDKey, uint(1))
			handler.CreateOrder(ctx)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			if got := orders.received.ManualFormData["18"]["x_handle"]; got != "fixture_user" {
				t.Fatalf("manual form data dropped for %s: %#v", kind, orders.received.ManualFormData)
			}
		})
	}
}

type canceledRefOrders struct{ formTestOrders }

func (s *canceledRefOrders) GetOrderByUser(uint, uint) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 50, OrderNo: "OLD", Status: constants.OrderStatusCanceled}, nil
}

type existingRefs struct{ formTestRefs }

func (existingRefs) GetByCredentialAndDownstreamNo(uint, string) (*downstreamcallbackdomain.OrderRef, error) {
	return &downstreamcallbackdomain.OrderRef{OrderID: 50}, nil
}

// 余额不足导致旧单被取消后，下游用同一单号重试必须真正重新下单，而不是拿回已取消的旧单。
func TestCreateOrderRecreatesWhenSameDownstreamNoWasCanceled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orders := &canceledRefOrders{}
	handler := &Handler{Dependencies: Dependencies{
		ProductRepository: formTestProducts{productdomain.Product{ID: 18, IsActive: true, UpstreamEnabled: true, FulfillmentType: constants.FulfillmentTypeAuto}},
		SKUs:              formTestSKUs{}, Orders: orders, Payments: formTestPayments{},
		DownstreamRefs: existingRefs{}, Settings: formTestSettings{},
	}}
	body, _ := json.Marshal(map[string]interface{}{"sku_id": 19, "quantity": 1, "downstream_order_no": "LOCAL-1"})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/upstream/orders", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set(upstreamUserIDKey, uint(1))
	ctx.Set(upstreamCredentialIDKey, uint(1))
	handler.CreateOrder(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if orders.received.Items == nil {
		t.Fatalf("expected a new order to be created, body=%s", recorder.Body.String())
	}
}

type catalogPriceLevels struct {
	MemberLevelService
	userPrice  decimal.Decimal
	levelPrice decimal.Decimal
}

func (l catalogPriceLevels) ResolveMemberPrice(levelID, _, _ uint, base decimal.Decimal) (decimal.Decimal, decimal.Decimal) {
	if levelID == 3 && l.levelPrice.LessThan(base) {
		return l.levelPrice, base.Sub(l.levelPrice)
	}
	return base, decimal.Zero
}

func (l catalogPriceLevels) LoadUserPriceBook(userID uint) (memberlevelapp.UserPriceBook, error) {
	book := memberlevelapp.UserPriceBook{}
	if userID == 7 {
		book.SetFixed(18, 0, l.userPrice)
		book.SetFixed(18, 19, l.userPrice)
	}
	return book, nil
}

// ResolveCatalogPrice 复刻生产规则：专属价与等级价取更低者，专属价必须严格更低。
func (l catalogPriceLevels) ResolveCatalogPrice(book memberlevelapp.UserPriceBook, levelID, productID, skuID uint, base decimal.Decimal) (decimal.Decimal, bool, bool) {
	best, hit, exclusive := base, false, false
	if levelID == 3 && l.levelPrice.LessThan(best) {
		best, hit = l.levelPrice, true
	}
	if price, ok := book.Resolve(productID, skuID, base); ok && price.LessThan(best) {
		best, hit, exclusive = price, true, true
	}
	return best, hit, exclusive
}

type stubAgentPool struct {
	supplypoolcontract.StockOverlayProvider
	agentTierPrice decimal.Decimal
	hasTier        bool
}

func (s stubAgentPool) ResolveStockForAgent([]uint, map[uint]decimal.Decimal) (map[uint]supplypoolcontract.StockSnapshot, error) {
	return nil, nil
}

func (s stubAgentPool) ResolveAgentCatalogPrice(_, _, _, _ uint, base decimal.Decimal, userExclusive decimal.Decimal, hasUserExclusive bool) (decimal.Decimal, bool) {
	best := base
	hit := false
	if s.hasTier && s.agentTierPrice.IsPositive() && s.agentTierPrice.LessThan(best) {
		best = s.agentTierPrice
		hit = true
	}
	if hasUserExclusive && userExclusive.IsPositive() && userExclusive.LessThan(best) {
		best = userExclusive
		hit = true
	}
	return best, hit
}

// 上游目录价口径必须与下单一致：专属价与独立代理阶梯价取更低者，且与站内零售会员等级完全隔离。
func TestUpstreamCatalogPriceTakesLowerOfUserPriceAndLevelPrice(t *testing.T) {
	product := productdomain.Product{
		ID:              18,
		IsActive:        true,
		UpstreamEnabled: true,
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(100)),
		SKUs: []productdomain.ProductSKU{{
			ID: 19, ProductID: 18, IsActive: true, UpstreamEnabled: true,
			PriceAmount: money.FromDecimal(decimal.NewFromInt(100)),
		}},
	}

	t.Run("user price below agent tier price wins", func(t *testing.T) {
		handler := &Handler{Dependencies: Dependencies{
			MemberLevels: catalogPriceLevels{
				userPrice:  decimal.RequireFromString("85"),
				levelPrice: decimal.RequireFromString("70"), // 站内零售会员价不得渗入代理 API
			},
			SupplyPool: stubAgentPool{agentTierPrice: decimal.RequireFromString("90"), hasTier: true},
		}}
		book, _ := handler.MemberLevels.LoadUserPriceBook(7)
		hit := handler.toUpstreamProductWithMemberPrice(product, book, 7, 1, nil)
		if hit.PriceAmount != "85.00" || hit.MemberPrice != "85.00" || hit.OriginalPrice != "100.00" {
			t.Fatalf("product price = %s/%s/%s, want 85.00/85.00/100.00", hit.PriceAmount, hit.MemberPrice, hit.OriginalPrice)
		}
		if got := hit.SKUs[0]; got.PriceAmount != "85.00" || got.MemberPrice != "85.00" || got.OriginalPrice != "100.00" {
			t.Fatalf("sku price = %s/%s/%s, want 85.00/85.00/100.00", got.PriceAmount, got.MemberPrice, got.OriginalPrice)
		}
	})

	t.Run("user price above agent tier price loses to the agent tier price", func(t *testing.T) {
		handler := &Handler{Dependencies: Dependencies{
			MemberLevels: catalogPriceLevels{
				userPrice:  decimal.RequireFromString("95"),
				levelPrice: decimal.RequireFromString("70"),
			},
			SupplyPool: stubAgentPool{agentTierPrice: decimal.RequireFromString("90"), hasTier: true},
		}}
		book, _ := handler.MemberLevels.LoadUserPriceBook(7)
		got := handler.toUpstreamProductWithMemberPrice(product, book, 7, 1, nil)
		if got.PriceAmount != "90.00" || got.SKUs[0].PriceAmount != "90.00" {
			t.Fatalf("price = %s/%s, want the cheaper agent tier price 90.00", got.PriceAmount, got.SKUs[0].PriceAmount)
		}
	})

	t.Run("user price alone applies when there is no agent tier", func(t *testing.T) {
		handler := &Handler{Dependencies: Dependencies{
			MemberLevels: catalogPriceLevels{userPrice: decimal.RequireFromString("95")},
			SupplyPool:   stubAgentPool{hasTier: false},
		}}
		book, _ := handler.MemberLevels.LoadUserPriceBook(7)
		got := handler.toUpstreamProductWithMemberPrice(product, book, 7, 1, nil)
		if got.PriceAmount != "95.00" || got.SKUs[0].PriceAmount != "95.00" {
			t.Fatalf("price = %s/%s, want user price 95.00", got.PriceAmount, got.SKUs[0].PriceAmount)
		}
	})

	t.Run("agent tier price applies to an agent without a user price", func(t *testing.T) {
		handler := &Handler{Dependencies: Dependencies{
			MemberLevels: catalogPriceLevels{userPrice: decimal.RequireFromString("95")},
			SupplyPool:   stubAgentPool{agentTierPrice: decimal.RequireFromString("90"), hasTier: true},
		}}
		book, _ := handler.MemberLevels.LoadUserPriceBook(8)
		got := handler.toUpstreamProductWithMemberPrice(product, book, 8, 1, nil)
		if got.PriceAmount != "90.00" || got.SKUs[0].PriceAmount != "90.00" {
			t.Fatalf("agent tier fallback price = %s/%s, want 90.00", got.PriceAmount, got.SKUs[0].PriceAmount)
		}
	})

	t.Run("no discount at all ignores storefront member level", func(t *testing.T) {
		handler := &Handler{Dependencies: Dependencies{
			MemberLevels: catalogPriceLevels{levelPrice: decimal.RequireFromString("70")},
			SupplyPool:   stubAgentPool{hasTier: false},
		}}
		book, _ := handler.MemberLevels.LoadUserPriceBook(8)
		none := handler.toUpstreamProductWithMemberPrice(product, book, 8, 1, nil)
		if none.PriceAmount != "100.00" || none.MemberPrice != "" || none.SKUs[0].PriceAmount != "100.00" {
			t.Fatalf("no discount price = %s member=%q, want 100.00 and empty", none.PriceAmount, none.MemberPrice)
		}
	})

	t.Run("unexposed product is rejected on CreateOrder", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		handler := &Handler{Dependencies: Dependencies{
			ProductRepository: formTestProducts{productdomain.Product{ID: 18, IsActive: true, UpstreamEnabled: false, FulfillmentType: constants.FulfillmentTypeAuto}},
			SKUs:              formTestSKUs{}, Orders: &formTestOrders{}, Payments: formTestPayments{},
			DownstreamRefs: formTestRefs{}, Settings: formTestSettings{},
		}}
		rec := postDownstreamOrder(handler, "UNEXPOSED-1")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for unexposed product, got %d body=%s", rec.Code, rec.Body.String())
		}
	})
}

// idempotencyOrders / idempotencyRefs / countingPayments 用内存状态模拟订单、引用表和支付，
// 用来验证同一幂等键只会下一单、扣一次款。
type idempotencyOrders struct {
	Orders
	mu       sync.Mutex
	created  int
	canceled int
}

func (s *idempotencyOrders) CreateOrder(CreateOrderInput) (*orderdomain.Order, error) {
	time.Sleep(10 * time.Millisecond) // 放大「先查后建」的窗口
	s.mu.Lock()
	defer s.mu.Unlock()
	s.created++
	return &orderdomain.Order{ID: uint(100 + s.created), OrderNo: "IDEM", Status: constants.OrderStatusPendingPayment}, nil
}

func (s *idempotencyOrders) GetOrderByUser(orderID, _ uint) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: orderID, OrderNo: "IDEM", Status: constants.OrderStatusPaid}, nil
}

func (s *idempotencyOrders) CancelOrder(orderID, _ uint) (*orderdomain.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.canceled++
	return &orderdomain.Order{ID: orderID, Status: constants.OrderStatusCanceled}, nil
}

type idempotencyRefs struct {
	mu        sync.Mutex
	refs      map[string]*downstreamcallbackdomain.OrderRef
	createErr error
}

func (s *idempotencyRefs) Create(ref *downstreamcallbackdomain.OrderRef) error {
	if s.createErr != nil {
		return s.createErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refs[ref.DownstreamOrderNo] = ref
	return nil
}

func (s *idempotencyRefs) GetByCredentialAndDownstreamNo(_ uint, no string) (*downstreamcallbackdomain.OrderRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refs[no], nil
}

type countingPayments struct{ calls atomic.Int32 }

func (s *countingPayments) CreatePayment(CreatePaymentInput) (*CreatePaymentResult, error) {
	s.calls.Add(1)
	return &CreatePaymentResult{OrderPaid: true}, nil
}

func postDownstreamOrder(handler *Handler, downstreamOrderNo string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]interface{}{"sku_id": 19, "quantity": 1, "downstream_order_no": downstreamOrderNo})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/upstream/orders", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set(upstreamUserIDKey, uint(1))
	ctx.Set(upstreamCredentialIDKey, uint(1))
	handler.CreateOrder(ctx)
	return recorder
}

// 同一凭证、同一下游单号的并发请求只能创建一笔订单、执行一次支付。
func TestCreateOrderConcurrentSameDownstreamNoCreatesOnce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orders := &idempotencyOrders{}
	payments := &countingPayments{}
	handler := &Handler{Dependencies: Dependencies{
		ProductRepository: formTestProducts{productdomain.Product{ID: 18, IsActive: true, UpstreamEnabled: true, FulfillmentType: constants.FulfillmentTypeAuto}},
		SKUs:              formTestSKUs{}, Orders: orders, Payments: payments,
		DownstreamRefs: &idempotencyRefs{refs: map[string]*downstreamcallbackdomain.OrderRef{}}, Settings: formTestSettings{},
	}}

	// 测试环境没有 Redis：用内存互斥锁顶替，验证的是「拿到锁之后再做幂等检查」这条流程。
	var mu sync.Mutex
	original := acquireDownstreamOrderLock
	acquireDownstreamOrderLock = func(context.Context, string, time.Duration) (func(), error) {
		mu.Lock()
		return mu.Unlock, nil
	}
	t.Cleanup(func() { acquireDownstreamOrderLock = original })

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if recorder := postDownstreamOrder(handler, "DUP-1"); recorder.Code != http.StatusOK {
				t.Errorf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		}()
	}
	wg.Wait()

	if orders.created != 1 || payments.calls.Load() != 1 {
		t.Fatalf("want 1 order and 1 payment, got %d orders and %d payments", orders.created, payments.calls.Load())
	}
}

// 引用写入失败时必须停在扣款之前，并取消刚创建的订单。
func TestCreateOrderStopsBeforePaymentWhenRefCreateFails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orders := &idempotencyOrders{}
	payments := &countingPayments{}
	handler := &Handler{Dependencies: Dependencies{
		ProductRepository: formTestProducts{productdomain.Product{ID: 18, IsActive: true, UpstreamEnabled: true, FulfillmentType: constants.FulfillmentTypeAuto}},
		SKUs:              formTestSKUs{}, Orders: orders, Payments: payments,
		DownstreamRefs: &idempotencyRefs{createErr: errors.New("db down")}, Settings: formTestSettings{},
	}}

	recorder := postDownstreamOrder(handler, "REF-FAIL-1")
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if payments.calls.Load() != 0 || orders.canceled != 1 {
		t.Fatalf("want 0 payments and 1 canceled order, got %d payments and %d canceled", payments.calls.Load(), orders.canceled)
	}
}

type privacyStubOrders struct {
	Orders
	ord *orderdomain.Order
}

func (s privacyStubOrders) GetOrderByUser(uint, uint) (*orderdomain.Order, error) {
	return s.ord, nil
}

func (s privacyStubOrders) BuildLocalRefundRecordsForOrder(*orderdomain.Order) ([]jsonmap.JSON, error) {
	return nil, nil
}

// 确保代理调用的目录与查单接口永远不会泄漏后台设置的成本价 (cost_price / cost_price_amount) 或毛利信息。
func TestUpstreamCatalogAndOrderNeverExposeCostOrProfit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prod := productdomain.Product{
		ID:              18,
		Slug:            "chatgpt-plus",
		IsActive:        true,
		UpstreamEnabled: true,
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(125)),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("104.97")),
		SKUs: []productdomain.ProductSKU{{
			ID:              19,
			ProductID:       18,
			SKUCode:         "PLUS-CARD",
			IsActive:        true,
			UpstreamEnabled: true,
			PriceAmount:     money.FromDecimal(decimal.NewFromInt(125)),
			CostPriceAmount: money.FromDecimal(decimal.RequireFromString("104.97")),
		}},
	}
	handler := &Handler{Dependencies: Dependencies{
		SupplyPool: stubAgentPool{agentTierPrice: decimal.RequireFromString("116"), hasTier: true},
		Orders: privacyStubOrders{
			ord: &orderdomain.Order{
				ID:          99,
				OrderNo:     "DJ-PRIVACY-99",
				UserID:      7,
				Status:      constants.OrderStatusCompleted,
				Currency:    "CNY",
				TotalAmount: money.FromDecimal(decimal.NewFromInt(116)),
				Items: []orderdomain.OrderItem{{
					OrderID:    99,
					ProductID:  18,
					SKUID:      19,
					Quantity:   1,
					UnitPrice:  money.FromDecimal(decimal.NewFromInt(116)),
					CostPrice:  money.FromDecimal(decimal.RequireFromString("104.97")),
					TotalPrice: money.FromDecimal(decimal.NewFromInt(116)),
				}},
			},
		},
	}}

	dto := handler.toUpstreamProductWithMemberPrice(prod, memberlevelapp.UserPriceBook{}, 7, 1, nil)
	catBytes, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal catalog dto: %v", err)
	}
	catJSON := strings.ToLower(string(catBytes))
	for _, forbidden := range []string{"cost_price", "effective_cost", "104.97", "profit"} {
		if strings.Contains(catJSON, forbidden) {
			t.Fatalf("upstream catalog leaked private field %q in %s", forbidden, catJSON)
		}
	}

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Params = gin.Params{{Key: "id", Value: "99"}}
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/upstream/orders/99", nil)
	ctx.Set(upstreamUserIDKey, uint(7))
	ctx.Set(upstreamCredentialIDKey, uint(1))
	handler.GetOrder(ctx)
	if rec.Code != http.StatusOK {
		t.Fatalf("GetOrder status=%d body=%s", rec.Code, rec.Body.String())
	}
	ordJSON := strings.ToLower(rec.Body.String())
	for _, forbidden := range []string{"cost_price", "effective_cost", "104.97", "profit"} {
		if strings.Contains(ordJSON, forbidden) {
			t.Fatalf("upstream order detail leaked private field %q in %s", forbidden, ordJSON)
		}
	}
}

type zeroWalletStub struct{}

func (zeroWalletStub) GetAccount(userID uint) (*walletdomain.Account, error) {
	return &walletdomain.Account{UserID: userID, Balance: money.FromDecimal(decimal.Zero)}, nil
}

func TestUpstreamSecurityHiddenSKUPriceZeroWalletAndCallbackSSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 1. 隐藏的零售专供低价 SKU (upstream_enabled=false, ¥9.90) 不得污染开放商品父级价格
	prod := productdomain.Product{
		ID:              18,
		Slug:            "claude-pro",
		IsActive:        true,
		UpstreamEnabled: true,
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("9.90")),
		SKUs: []productdomain.ProductSKU{
			{
				ID:              101,
				ProductID:       18,
				SKUCode:         "HIDDEN-TRIAL",
				IsActive:        true,
				UpstreamEnabled: false,
				PriceAmount:     money.FromDecimal(decimal.RequireFromString("9.90")),
			},
			{
				ID:              102,
				ProductID:       18,
				SKUCode:         "CLAUDE-PRO-1M",
				IsActive:        true,
				UpstreamEnabled: true,
				PriceAmount:     money.FromDecimal(decimal.NewFromInt(138)),
			},
		},
	}
	h := &Handler{Dependencies: Dependencies{
		SupplyPool: stubAgentPool{agentTierPrice: decimal.NewFromInt(135), hasTier: true},
	}}
	dto := h.toUpstreamProductWithMemberPrice(prod, memberlevelapp.UserPriceBook{}, 7, 1, nil)
	if len(dto.SKUs) != 1 || dto.OriginalPrice != "138.00" || dto.PriceAmount != "135.00" {
		t.Fatalf("hidden SKU leaked onto parent product pricing: original=%s price=%s skus=%d", dto.OriginalPrice, dto.PriceAmount, len(dto.SKUs))
	}

	// 2. 0 余额账户前置拦截：不落库创建订单、不锁定任何库存
	orders := &idempotencyOrders{}
	payments := &countingPayments{}
	orderHandler := &Handler{Dependencies: Dependencies{
		ProductRepository: formTestProducts{productdomain.Product{ID: 18, IsActive: true, UpstreamEnabled: true, FulfillmentType: constants.FulfillmentTypeAuto}},
		SKUs:              formTestSKUs{},
		Wallet:            zeroWalletStub{},
		Orders:            orders,
		Payments:          payments,
		DownstreamRefs:    &idempotencyRefs{refs: map[string]*downstreamcallbackdomain.OrderRef{}},
		Settings:          formTestSettings{},
	}}
	rec := postDownstreamOrder(orderHandler, "ZERO-BAL-1")
	if rec.Code != http.StatusPaymentRequired {
		t.Fatalf("expected 402 for zero wallet balance, got %d body=%s", rec.Code, rec.Body.String())
	}
	if orders.created != 0 || payments.calls.Load() != 0 {
		t.Fatalf("zero balance account must not create order or touch stock, got orders=%d payments=%d", orders.created, payments.calls.Load())
	}

	// 3. callback_url 输入层 SSRF 防御覆盖 IPv4-mapped IPv6、CGNAT、内网后缀及嵌入凭据
	badCallbacks := []string{
		"http://[::ffff:127.0.0.1]:18081/status",
		"http://100.64.1.2/callback",
		"http://0.0.0.1/callback",
		"http://redis.internal:6379/cb",
		"http://host.local/cb",
		"https://user:secret@agent.example.com/cb",
		"ftp://agent.example.com/cb",
	}
	for _, bad := range badCallbacks {
		if err := validateCallbackURL(bad); err == nil {
			t.Fatalf("validateCallbackURL must reject %q", bad)
		}
	}
	if err := validateCallbackURL("https://shop.agent-example.com/api/v1/upstream/callback"); err != nil {
		t.Fatalf("validateCallbackURL rejected valid public https url: %v", err)
	}
}
