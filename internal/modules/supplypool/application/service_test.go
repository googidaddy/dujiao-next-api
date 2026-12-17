package application

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/modules/supplypool/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type fakeUpstreamAdapter struct {
	mu          sync.Mutex
	products    map[uint]upstream.UpstreamProduct
	failCode    string
	pingBalance string
	calls       []upstream.CreateUpstreamOrderReq
}

func (f *fakeUpstreamAdapter) Ping(_ context.Context) (*upstream.PingResult, error) {
	f.mu.Lock()
	bal := f.pingBalance
	f.mu.Unlock()
	return &upstream.PingResult{SiteName: "fake", Balance: bal, Currency: "CNY"}, nil
}
func (f *fakeUpstreamAdapter) ListCategories(_ context.Context) (*upstream.CategoryListResult, error) {
	return &upstream.CategoryListResult{Supported: false}, nil
}
func (f *fakeUpstreamAdapter) ListProducts(_ context.Context, _ upstream.ListProductsOpts) (*upstream.ProductListResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]upstream.UpstreamProduct, 0, len(f.products))
	for _, p := range f.products {
		items = append(items, p)
	}
	return &upstream.ProductListResult{Total: len(items), Items: items, IncludesInactive: true}, nil
}
func (f *fakeUpstreamAdapter) GetProduct(_ context.Context, productID uint) (*upstream.UpstreamProduct, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.products[productID]
	if !ok {
		return nil, upstream.ErrUpstreamProductDeleted
	}
	cp := p
	return &cp, nil
}
func (f *fakeUpstreamAdapter) CreateOrder(_ context.Context, req upstream.CreateUpstreamOrderReq) (*upstream.CreateUpstreamOrderResp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	if f.failCode != "" {
		return &upstream.CreateUpstreamOrderResp{OK: false, ErrorCode: f.failCode, ErrorMessage: f.failCode}, nil
	}
	orderID := uint(1000 + len(f.calls))
	return &upstream.CreateUpstreamOrderResp{
		OK:       true,
		OrderID:  orderID,
		OrderNo:  fmt.Sprintf("UP-%d", orderID),
		Status:   "paid",
		Amount:   "0.00",
		Currency: "CNY",
	}, nil
}
func (f *fakeUpstreamAdapter) GetOrder(_ context.Context, orderID uint) (*upstream.UpstreamOrderDetail, error) {
	return &upstream.UpstreamOrderDetail{OrderID: orderID, Status: "paid"}, nil
}
func (f *fakeUpstreamAdapter) CancelOrder(_ context.Context, _ uint) error { return nil }
func (f *fakeUpstreamAdapter) DownloadImage(_ context.Context, u string) (string, error) {
	return u, nil
}

type fakeConnGateway struct {
	conns    map[uint]supplypoolcontract.ConnectionInfo
	adapters map[uint]*fakeUpstreamAdapter
}

func (g *fakeConnGateway) ListActiveConnections() ([]supplypoolcontract.ConnectionInfo, error) {
	out := make([]supplypoolcontract.ConnectionInfo, 0, len(g.conns))
	for _, c := range g.conns {
		out = append(out, c)
	}
	return out, nil
}
func (g *fakeConnGateway) GetConnection(id uint) (*supplypoolcontract.ConnectionInfo, upstream.Adapter, error) {
	c, ok := g.conns[id]
	if !ok {
		return nil, nil, supplypoolcontract.ErrConnectionUnavailable
	}
	return &c, g.adapters[id], nil
}

type fakeRefunder struct {
	refundedOrderID uint
	refundedAmount  decimal.Decimal
}

func (r *fakeRefunder) ManualRefundPortion(orderID uint, amount decimal.Decimal, _ string) error {
	r.refundedOrderID = orderID
	r.refundedAmount = amount
	return nil
}

func setupSupplyPoolTestEnv(t *testing.T) (*Service, *gorm.DB, *fakeConnGateway, *fakeRefunder) {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "supplypool.db")
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	// 模拟线上 SQLite MaxOpenConns=1 检验无自锁死锁
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&cardsecretdomain.Secret{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&paymentdomain.Payment{},
		&paymentdomain.EventConsumption{},
		&paymentdomain.Allocation{},
		&paymentdomain.AutomationControl{},
		&supplypooldomain.PoolSKU{},
		&supplypooldomain.PoolSource{},
		&supplypooldomain.PoolPlan{},
		&supplypooldomain.PoolLeg{},
		&supplypooldomain.OrderCostSnapshot{},
		&supplypooldomain.ProductPayloadRule{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	gw := &fakeConnGateway{
		conns:    make(map[uint]supplypoolcontract.ConnectionInfo),
		adapters: make(map[uint]*fakeUpstreamAdapter),
	}
	refunder := &fakeRefunder{}
	repo := gormstore.New(db)
	bridge := gormstore.NewBridge(gormstore.BridgeOptions{
		DB:       db,
		Refunder: refunder,
	})
	svc := NewService(Options{
		Repository:  repo,
		Connections: gw,
		Catalog:     bridge,
		Delivery:    bridge,
	})
	return svc, db, gw, refunder
}

func TestEndToEnd_100UnitsSplitAcrossUpstreamsAndMergedIntoOneFulfillment(t *testing.T) {
	svc, db, gw, _ := setupSupplyPoolTestEnv(t)

	// 创建本地聚合商品「Telegram各区成品号」与「美国(+1)」三语 SKU
	prod := productdomain.Product{
		CategoryID:      1,
		Slug:            "telegram-account",
		TitleJSON:       jsonmap.JSON{"zh-CN": "Telegram各区成品号", "en-US": "Telegram Accounts"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(13)),
		FulfillmentType: constants.FulfillmentTypeManual,
		IsActive:        true,
	}
	if err := db.Create(&prod).Error; err != nil {
		t.Fatal(err)
	}
	sku := productdomain.ProductSKU{
		ProductID:      prod.ID,
		SKUCode:        "TG-US",
		SpecValuesJSON: jsonmap.JSON{"zh-CN": "美国(+1)", "zh-TW": "美國(+1)", "en-US": "USA (+1)"},
		PriceAmount:    money.FromDecimal(decimal.NewFromInt(13)),
		IsActive:       true,
	}
	if err := db.Create(&sku).Error; err != nil {
		t.Fatal(err)
	}

	// 配置 A(¥4, 库存50)、B(¥5, 库存70)、C(¥8, 库存150) 三个上游
	for idx, spec := range []struct {
		connID uint
		price  string
		stock  int
	}{
		{1, "4.00", 50},
		{2, "5.00", 70},
		{3, "8.00", 150},
	} {
		gw.conns[spec.connID] = supplypoolcontract.ConnectionInfo{
			ID: spec.connID, Name: fmt.Sprintf("Upstream-%d", idx+1), Status: "active", ExchangeRate: decimal.NewFromInt(1), CallbackURL: "https://ouvg.top/api/v1/upstream/callback",
		}
		gw.adapters[spec.connID] = &fakeUpstreamAdapter{
			products: map[uint]upstream.UpstreamProduct{
				100: {
					ID: 100, Title: jsonmap.JSON{"zh-CN": "【美国+1】"}, FulfillmentType: "auto", IsActive: true,
					SKUs: []upstream.UpstreamSKU{{ID: 200, SKUCode: "DEFAULT", PriceAmount: spec.price, StockQuantity: spec.stock, IsActive: true}},
				},
			},
		}
		if _, err := svc.AddSource(context.Background(), AddSourceInput{
			LocalSKUID: sku.ID, ConnectionID: spec.connID, UpstreamProductID: 100, UpstreamSKUID: 200, Tier: 1, Enabled: true,
		}); err != nil {
			t.Fatalf("add source %d: %v", spec.connID, err)
		}
	}

	// 配置单 SKU 公式：成本 * (1 + 100%) + 5.00 = 4 * 2 + 5 = ¥13.00，立即生效
	if _, err := svc.SaveSKUPolicy(SaveSKUPolicyInput{
		LocalSKUID: sku.ID, Enabled: true, PreferLocalAutoStock: false, PricingEnabled: true,
		MarkupPercent: decimal.NewFromInt(100), MarkupFixed: decimal.NewFromInt(5), RoundingMode: "none",
		AgentStockRatio: decimal.NewFromInt(1), ApplyPriceNow: true,
	}); err != nil {
		t.Fatal(err)
	}

	// 验证本地三语文案丝毫未被上游空的 DEFAULT 覆盖！
	var checkSKU productdomain.ProductSKU
	if err := db.First(&checkSKU, sku.ID).Error; err != nil {
		t.Fatal(err)
	}
	if checkSKU.SpecValuesJSON["en-US"] != "USA (+1)" || checkSKU.PriceAmount.StringFixed(2) != "13.00" {
		t.Fatalf("sku spec or price corrupted: spec=%v price=%s", checkSKU.SpecValuesJSON, checkSKU.PriceAmount.StringFixed(2))
	}

	// 代理商下单批发 100 个（实付单价 ¥6.50，总额 ¥650）：VIP 代理视角库存应仅暴露 A(50)+B(70)=120（自动剔除 ¥8 的 C）
	agentStocks, err := svc.ResolveStockForAgent([]uint{sku.ID}, map[uint]decimal.Decimal{sku.ID: decimal.RequireFromString("6.50")})
	if err != nil || agentStocks[sku.ID].Available != 120 {
		t.Fatalf("expected VIP agent visible stock 120, got %+v err=%v", agentStocks[sku.ID], err)
	}

	// 创建已支付订单（买 100 个，总价 ¥650）
	now := time.Now()
	parent := orderdomain.Order{OrderNo: "DJ202611240001", UserID: 88, Status: constants.OrderStatusPaid, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(650)), PaidAt: &now}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	child := orderdomain.Order{OrderNo: "DJ202611240001-1", ParentID: &parent.ID, UserID: 88, Status: constants.OrderStatusPaid, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(650)), PaidAt: &now}
	if err := db.Create(&child).Error; err != nil {
		t.Fatal(err)
	}
	item := orderdomain.OrderItem{OrderID: child.ID, ProductID: prod.ID, SKUID: sku.ID, TitleJSON: prod.TitleJSON, Quantity: 100, UnitPrice: money.FromDecimal(decimal.RequireFromString("6.50")), TotalPrice: money.FromDecimal(decimal.NewFromInt(650)), FulfillmentType: constants.FulfillmentTypeUpstream}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}

	handled, err := svc.DispatchOrder(parent.ID)
	if err != nil || !handled {
		t.Fatalf("dispatch failed: handled=%v err=%v", handled, err)
	}

	// 断言：A 收到 50 个采购，B 收到 50 个采购，最贵的 C 收到 0 个请求！
	if len(gw.adapters[1].calls) != 1 || gw.adapters[1].calls[0].Quantity != 50 {
		t.Fatalf("expected Upstream A 50, got %+v", gw.adapters[1].calls)
	}
	if len(gw.adapters[2].calls) != 1 || gw.adapters[2].calls[0].Quantity != 50 {
		t.Fatalf("expected Upstream B 50, got %+v", gw.adapters[2].calls)
	}
	if len(gw.adapters[3].calls) != 0 {
		t.Fatalf("expected Upstream C untouched, got %+v", gw.adapters[3].calls)
	}

	// 模拟 A 回调 50 行卡密（此时尚未凑齐 100 行，订单仍保持 fulfilling）
	var linesA, linesB []string
	for i := 1; i <= 50; i++ {
		linesA = append(linesA, fmt.Sprintf("TG-A-%03d", i))
		linesB = append(linesB, fmt.Sprintf("TG-B-%03d", i))
	}
	if err := svc.HandleUpstreamCallback(1, "SP-DJ202611240001-1-L1", 1001, "delivered", &supplypoolcontract.CallbackFulfillment{Payload: strings.Join(linesA, "\n")}); err != nil {
		t.Fatal(err)
	}
	var midFulCount int64
	db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", child.ID).Count(&midFulCount)
	if midFulCount != 0 {
		t.Fatalf("should not write fulfillment before all legs arrive")
	}

	// 模拟 B 回调剩余 50 行卡密 -> 自动合并 100 行写入唯一 fulfillment 并推进父子订单至 delivered！
	if err := svc.HandleUpstreamCallback(2, "SP-DJ202611240001-1-L2", 1001, "delivered", &supplypoolcontract.CallbackFulfillment{Payload: strings.Join(linesB, "\n")}); err != nil {
		t.Fatal(err)
	}

	var ful fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", child.ID).First(&ful).Error; err != nil {
		t.Fatalf("fulfillment not created: %v", err)
	}
	gotLines := strings.Split(ful.Payload, "\n")
	if len(gotLines) != 100 || gotLines[0] != "TG-A-001" || gotLines[99] != "TG-B-050" {
		t.Fatalf("merged payload mismatch: count=%d first=%s last=%s", len(gotLines), gotLines[0], gotLines[len(gotLines)-1])
	}

	var updatedParent orderdomain.Order
	if err := db.First(&updatedParent, parent.ID).Error; err != nil || updatedParent.Status != constants.OrderStatusDelivered {
		t.Fatalf("expected parent order delivered, got %s", updatedParent.Status)
	}
}

func TestWaterfallFailoverAndShortagePartialRefund(t *testing.T) {
	svc, db, gw, refunder := setupSupplyPoolTestEnv(t)

	prod := productdomain.Product{CategoryID: 1, Slug: "apple-id", TitleJSON: jsonmap.JSON{"zh-CN": "Apple ID"}, PriceAmount: money.FromDecimal(decimal.NewFromInt(15)), FulfillmentType: constants.FulfillmentTypeManual, IsActive: true}
	db.Create(&prod)
	sku := productdomain.ProductSKU{ProductID: prod.ID, SKUCode: "US-ID", SpecValuesJSON: jsonmap.JSON{"zh-CN": "美区"}, PriceAmount: money.FromDecimal(decimal.NewFromInt(15)), IsActive: true}
	db.Create(&sku)

	// 上游 1（¥4.50，但预存款余额不足会报 insufficient_balance）；上游 2（¥5.00，只有 6 个库存）
	gw.conns[1] = supplypoolcontract.ConnectionInfo{ID: 1, Name: "U1", Status: "active", ExchangeRate: decimal.NewFromInt(1)}
	gw.adapters[1] = &fakeUpstreamAdapter{
		failCode: "insufficient_balance",
		products: map[uint]upstream.UpstreamProduct{
			1: {ID: 1, Title: jsonmap.JSON{"zh-CN": "美区"}, FulfillmentType: "auto", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 11, SKUCode: "D", PriceAmount: "4.50", StockQuantity: 20, IsActive: true}}},
		},
	}
	gw.conns[2] = supplypoolcontract.ConnectionInfo{ID: 2, Name: "U2", Status: "active", ExchangeRate: decimal.NewFromInt(1)}
	gw.adapters[2] = &fakeUpstreamAdapter{
		products: map[uint]upstream.UpstreamProduct{
			2: {ID: 2, Title: jsonmap.JSON{"zh-CN": "美区备选"}, FulfillmentType: "auto", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 22, SKUCode: "D", PriceAmount: "5.00", StockQuantity: 6, IsActive: true}}},
		},
	}

	_, _ = svc.AddSource(context.Background(), AddSourceInput{LocalSKUID: sku.ID, ConnectionID: 1, UpstreamProductID: 1, UpstreamSKUID: 11, Tier: 1, Enabled: true})
	_, _ = svc.AddSource(context.Background(), AddSourceInput{LocalSKUID: sku.ID, ConnectionID: 2, UpstreamProductID: 2, UpstreamSKUID: 22, Tier: 1, Enabled: true})

	// 客户买 10 个（实付 ¥150）：起初派给 U1(10个) -> U1 报余额不足自动熔断 -> 瀑布顺延给 U2(拿到 6 个) -> 剩余 4 个缺货进入 shortage！
	now := time.Now()
	ord := orderdomain.Order{OrderNo: "DJ202611240002", UserID: 99, Status: constants.OrderStatusPaid, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(150)), PaidAt: &now}
	db.Create(&ord)
	if err := db.Create(&orderdomain.OrderItem{OrderID: ord.ID, ProductID: prod.ID, SKUID: sku.ID, TitleJSON: prod.TitleJSON, Quantity: 10, UnitPrice: money.FromDecimal(decimal.NewFromInt(15)), TotalPrice: money.FromDecimal(decimal.NewFromInt(150)), FulfillmentType: constants.FulfillmentTypeUpstream}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.DispatchOrder(ord.ID); err != nil {
		t.Fatal(err)
	}
	// U2 回调已拿到的 6 个卡密
	sixLines := "ID1\nID2\nID3\nID4\nID5\nID6"
	if err := svc.HandleUpstreamCallback(2, "SP-DJ202611240002-L2", 1001, "delivered", &supplypoolcontract.CallbackFulfillment{Payload: sixLines}); err != nil {
		t.Fatal(err)
	}

	plan, err := svc.repo.GetPlanByLocalOrderID(ord.ID)
	if err != nil || plan == nil || plan.Status != supplypooldomain.PlanStatusShortage || plan.FulfilledQuantity != 6 {
		t.Fatalf("expected plan in shortage with 6 fulfilled, got %+v err=%v", plan, err)
	}

	// 管理员执行收尾动作 ③：先行交付 6 个卡密 + 退回 4 个的差额（150 * 4 / 10 = ¥60.00）
	finalPlan, err := svc.DeliverPartialAndRefund(plan.ID, "退回缺货4件差额")
	if err != nil || finalPlan.Status != supplypooldomain.PlanStatusPartiallyFulfilled {
		t.Fatalf("partial deliver & refund failed: plan=%+v err=%v", finalPlan, err)
	}
	if !refunder.refundedAmount.Equal(decimal.NewFromInt(60)) || refunder.refundedOrderID != ord.ID {
		t.Fatalf("expected refund 60.00 on order %d, got %s on %d", ord.ID, refunder.refundedAmount.String(), refunder.refundedOrderID)
	}
	var ful fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", ord.ID).First(&ful).Error; err != nil || ful.Payload != sixLines {
		t.Fatalf("expected 6 lines delivered, got %+v err=%v", ful, err)
	}
}

type recordingPoolAlerts struct {
	shortages []string
	lowBals   []string
	circuits  []string
}

func (r *recordingPoolAlerts) NotifyShortage(_ *supplypooldomain.PoolPlan, reason string) {
	r.shortages = append(r.shortages, reason)
}
func (r *recordingPoolAlerts) NotifyLowBalance(connID uint, name, bal, thresh, cur string) {
	r.lowBals = append(r.lowBals, fmt.Sprintf("%d:%s:%s<%s %s", connID, name, bal, thresh, cur))
}
func (r *recordingPoolAlerts) NotifyBalanceExhaustedCircuit(connID uint, name, orderNo, reason string) {
	r.circuits = append(r.circuits, fmt.Sprintf("%d:%s:%s:%s", connID, name, orderNo, reason))
}

func TestInternalWarehouseTransferWaterfallAndLowBalanceAlerts(t *testing.T) {
	svc, db, gw, _ := setupSupplyPoolTestEnv(t)
	recAlerts := &recordingPoolAlerts{}
	svc.alerts = recAlerts

	prod := productdomain.Product{
		CategoryID:      1,
		Slug:            "apple-id-pool-bridge",
		TitleJSON:       jsonmap.JSON{"zh-CN": "独享AppleID"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("13.90")),
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        true,
	}
	db.Create(&prod)
	sku := productdomain.ProductSKU{
		ProductID:       prod.ID,
		SKUCode:         "US-STD",
		SpecValuesJSON:  jsonmap.JSON{"zh-CN": "美区id"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("13.90")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("4.08")),
		IsActive:        true,
	}
	db.Create(&sku)

	// Tier 1 成本 4.08（下单时缺货），Tier 2 成本 4.59（有货，余额仅剩 18.50 < 30.00）
	gw.conns[10] = supplypoolcontract.ConnectionInfo{ID: 10, Name: "huidiao-t1", Status: "active", ExchangeRate: decimal.NewFromInt(1)}
	gw.adapters[10] = &fakeUpstreamAdapter{
		failCode:    "insufficient_balance",
		pingBalance: "0.00",
		products: map[uint]upstream.UpstreamProduct{
			28: {ID: 28, Title: jsonmap.JSON{"zh-CN": "美区微软未开"}, FulfillmentType: "auto", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 24, SKUCode: "SKU-1", PriceAmount: "4.08", StockQuantity: 5, IsActive: true}}},
		},
	}
	gw.conns[11] = supplypoolcontract.ConnectionInfo{ID: 11, Name: "huidiao-t2", Status: "active", ExchangeRate: decimal.NewFromInt(1)}
	gw.adapters[11] = &fakeUpstreamAdapter{
		pingBalance: "18.50",
		products: map[uint]upstream.UpstreamProduct{
			29: {ID: 29, Title: jsonmap.JSON{"zh-CN": "美区微软已开"}, FulfillmentType: "auto", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 25, SKUCode: "SKU-2", PriceAmount: "4.59", StockQuantity: 20, IsActive: true}}},
		},
	}

	_, _ = svc.AddSource(context.Background(), AddSourceInput{LocalSKUID: sku.ID, ConnectionID: 10, UpstreamProductID: 28, UpstreamSKUID: 24, Tier: 1, Enabled: true})
	_, _ = svc.AddSource(context.Background(), AddSourceInput{LocalSKUID: sku.ID, ConnectionID: 11, UpstreamProductID: 29, UpstreamSKUID: 25, Tier: 2, Enabled: true})
	_, _ = svc.SaveSKUPolicy(SaveSKUPolicyInput{
		LocalSKUID:      sku.ID,
		Enabled:         true,
		PricingEnabled:  false,
		MinUnitProfit:   decimal.RequireFromString("1.50"),
		AgentStockRatio: decimal.RequireFromString("0.90"),
	})

	// 验证低余额探测告警（18.50 < 30.00）
	cInfo := gw.conns[11]
	svc.probeConnectionLowBalance(context.Background(), &cInfo, gw.adapters[11])
	if len(recAlerts.lowBals) != 1 || !strings.Contains(recAlerts.lowBals[0], "18.50<30.00 CNY") {
		t.Fatalf("expected 1 low balance warning, got %#v", recAlerts.lowBals)
	}

	// 验证副站 185101 通过 internal_warehouse 以平价 4.08 下单（原零售价 13.90）时：
	// 即使池子设了 MinUnitProfit=1.50 且 Tier 1(4.08) 余额不足熔断，也能告警并无缝瀑布切到 Tier 2(4.59) 成功交付！
	now := time.Now()
	ord := orderdomain.Order{
		OrderNo:     "DJ202612169999",
		UserID:      1260,
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("4.08")),
		PaidAt:      &now,
	}
	db.Create(&ord)
	if err := db.Create(&orderdomain.OrderItem{
		OrderID:            ord.ID,
		ProductID:          prod.ID,
		SKUID:              sku.ID,
		TitleJSON:          prod.TitleJSON,
		SKUSnapshotJSON:    jsonmap.JSON{"agent_price_source": "internal_warehouse"},
		Quantity:           1,
		OriginalUnitPrice:  money.FromDecimal(decimal.RequireFromString("13.90")),
		UnitPrice:          money.FromDecimal(decimal.RequireFromString("4.08")),
		OriginalTotalPrice: money.FromDecimal(decimal.RequireFromString("13.90")),
		TotalPrice:         money.FromDecimal(decimal.RequireFromString("4.08")),
		FulfillmentType:    constants.FulfillmentTypeUpstream,
	}).Error; err != nil {
		t.Fatal(err)
	}

	if _, err := svc.DispatchOrder(ord.ID); err != nil {
		t.Fatalf("dispatch internal warehouse order: %v", err)
	}
	if len(recAlerts.circuits) != 1 {
		t.Fatalf("expected 1 balance exhausted circuit alert on T1, got %#v", recAlerts.circuits)
	}
	if err := svc.HandleUpstreamCallback(11, "SP-DJ202612169999-L2", 1001, "delivered", &supplypoolcontract.CallbackFulfillment{
		Payload: "us@outlook.com---Pass123---New York---Teacher---John---1996-01-01",
	}); err != nil {
		t.Fatalf("callback T2: %v", err)
	}

	plan, err := svc.repo.GetPlanByLocalOrderID(ord.ID)
	if err != nil || plan == nil || plan.Status != supplypooldomain.PlanStatusFulfilled {
		t.Fatalf("expected internal warehouse plan fulfilled via Tier 2 waterfall, got %+v err=%v", plan, err)
	}
}

func TestRetailPayloadFormatting_RetailVsAgentIsolation(t *testing.T) {
	svc, db, gw, _ := setupSupplyPoolTestEnv(t)

	prod := productdomain.Product{
		Slug:            "apple-id-retail-fmt",
		TitleJSON:       jsonmap.JSON{"zh-CN": "独享AppleID"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("13.90")),
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        true,
	}
	db.Create(&prod)
	sku := productdomain.ProductSKU{
		ProductID:       prod.ID,
		SKUCode:         "US",
		SpecValuesJSON:  jsonmap.JSON{"zh-CN": "美国"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("13.90")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("4.08")),
		IsActive:        true,
	}
	db.Create(&sku)

	gw.conns[1] = supplypoolcontract.ConnectionInfo{ID: 1, Name: "huidiao", Status: "active", ExchangeRate: decimal.NewFromInt(1)}
	gw.adapters[1] = &fakeUpstreamAdapter{
		pingBalance: "80.00",
		products: map[uint]upstream.UpstreamProduct{
			10: {ID: 10, Title: jsonmap.JSON{"zh-CN": "美区"}, FulfillmentType: "auto", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 20, SKUCode: "S20", PriceAmount: "4.08", StockQuantity: 99, IsActive: true}}},
		},
	}
	_, _ = svc.AddSource(context.Background(), AddSourceInput{LocalSKUID: sku.ID, ConnectionID: 1, UpstreamProductID: 10, UpstreamSKUID: 20, Tier: 1, Enabled: true})
	_, _ = svc.SaveSKUPolicy(SaveSKUPolicyInput{LocalSKUID: sku.ID, Enabled: true, MinUnitProfit: decimal.NewFromInt(1), AgentStockRatio: decimal.NewFromInt(1)})

	rulesJSON := `[{"segment_count":6,"first_anchor":"email","last_anchor":"date","template":"账号：$1\n密码：$2\n密保（朋友/工作/家人）：$3 / $4 / $5\n出生日期：$6"}]`
	if _, err := svc.SaveProductPayloadRule(prod.ID, true, rulesJSON); err != nil {
		t.Fatalf("SaveProductPayloadRule: %v", err)
	}

	deliverCase := func(orderNo string, snapshot jsonmap.JSON, rawUpstream string) string {
		now := time.Now()
		ord := orderdomain.Order{
			OrderNo:     orderNo,
			UserID:      101,
			Status:      constants.OrderStatusPaid,
			Currency:    "CNY",
			TotalAmount: money.FromDecimal(decimal.RequireFromString("13.90")),
			PaidAt:      &now,
		}
		db.Create(&ord)
		db.Create(&orderdomain.OrderItem{
			OrderID:            ord.ID,
			ProductID:          prod.ID,
			SKUID:              sku.ID,
			TitleJSON:          prod.TitleJSON,
			SKUSnapshotJSON:    snapshot,
			Quantity:           1,
			OriginalUnitPrice:  money.FromDecimal(decimal.RequireFromString("13.90")),
			UnitPrice:          money.FromDecimal(decimal.RequireFromString("13.90")),
			OriginalTotalPrice: money.FromDecimal(decimal.RequireFromString("13.90")),
			TotalPrice:         money.FromDecimal(decimal.RequireFromString("13.90")),
			FulfillmentType:    constants.FulfillmentTypeUpstream,
		})
		if _, err := svc.DispatchOrder(ord.ID); err != nil {
			t.Fatalf("DispatchOrder(%s): %v", orderNo, err)
		}
		plan, pErr := svc.repo.GetPlanByLocalOrderID(ord.ID)
		if pErr != nil || plan == nil || len(plan.Legs) != 1 {
			t.Fatalf("load plan(%s): %+v err=%v", orderNo, plan, pErr)
		}
		leg := plan.Legs[0]
		if err := svc.HandleUpstreamCallback(1, leg.DownstreamOrderNo, leg.UpstreamOrderID, "delivered", &supplypoolcontract.CallbackFulfillment{
			Payload: rawUpstream,
		}); err != nil {
			t.Fatalf("HandleUpstreamCallback(%s): %v", orderNo, err)
		}
		var ful fulfillmentdomain.Fulfillment
		if err := db.Where("order_id = ?", ord.ID).First(&ful).Error; err != nil {
			t.Fatalf("load fulfillment(%s): %v", orderNo, err)
		}
		return ful.Payload
	}

	rawStandard := "Earthy@email.com----abcd1234----1dhkuj----s5o8yf----flfv6d----1992/8/2"
	wantFormatted := "账号：Earthy@email.com\n密码：abcd1234\n密保（朋友/工作/家人）：1dhkuj / s5o8yf / flfv6d\n出生日期：1992/8/2"

	// 1. 纯前台散客零售单 → 自动转为 4 行带标签格式
	if got := deliverCase("DJ-RETAIL-1", jsonmap.JSON{}, rawStandard); got != wantFormatted {
		t.Fatalf("retail order expected formatted payload:\n%s\ngot:\n%s", wantFormatted, got)
	}

	// 2. 纯前台散客遇到非标特殊格式 → 零报错 100% 原封不动透传
	rawAbnormal := "Earthy@email.com----abcd1234----特殊备注无生日"
	if got := deliverCase("DJ-RETAIL-ABNORMAL", jsonmap.JSON{}, rawAbnormal); got != rawAbnormal {
		t.Fatalf("abnormal retail payload expected lossless pass-through %q, got %q", rawAbnormal, got)
	}

	// 3. 机器 API 单 / 内部共享仓桥接单 / /agent 工作台单 → 一律保留单行原串不变
	for idx, snap := range []jsonmap.JSON{
		{"upstream_api_order": true},
		{"agent_workspace_order": true},
		{"agent_price_source": "internal_warehouse"},
	} {
		orderNo := fmt.Sprintf("DJ-NONRETAIL-%d", idx+1)
		if got := deliverCase(orderNo, snap, rawStandard); got != rawStandard {
			t.Fatalf("non-retail order %s must keep raw 1-line payload, got:\n%s", orderNo, got)
		}
	}
}
