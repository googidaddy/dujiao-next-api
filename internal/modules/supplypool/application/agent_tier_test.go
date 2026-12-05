package application_test

import (
	"context"
	"testing"

	"github.com/dujiao-next/internal/constants"
	apicredentialapp "github.com/dujiao-next/internal/modules/apicredential/application"
	apicredentialcontract "github.com/dujiao-next/internal/modules/apicredential/contract"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	apicredentialgorm "github.com/dujiao-next/internal/modules/apicredential/infrastructure/gormstore"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsgorm "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	supplypoolapp "github.com/dujiao-next/internal/modules/supplypool/application"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	supplypoolgorm "github.com/dujiao-next/internal/modules/supplypool/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type stubPriceConnGateway struct {
	unitPrice string
}

func (g *stubPriceConnGateway) ListActiveConnections() ([]supplypoolcontract.ConnectionInfo, error) {
	return []supplypoolcontract.ConnectionInfo{
		{ID: 1, Name: "飞机号主源", Status: "active", ExchangeRate: decimal.NewFromInt(1)},
	}, nil
}

func (g *stubPriceConnGateway) GetConnection(id uint) (*supplypoolcontract.ConnectionInfo, upstream.Adapter, error) {
	info := &supplypoolcontract.ConnectionInfo{ID: id, Name: "飞机号主源", Status: "active", ExchangeRate: decimal.NewFromInt(1)}
	return info, &stubPriceUpstreamAdapter{unitPrice: g.unitPrice}, nil
}

type stubPriceUpstreamAdapter struct {
	upstream.Adapter
	unitPrice string
}

func (a *stubPriceUpstreamAdapter) GetProduct(_ context.Context, productID uint) (*upstream.UpstreamProduct, error) {
	return &upstream.UpstreamProduct{
		ID:              productID,
		Title:           jsonmap.JSON{"zh-CN": "TG美国"},
		FulfillmentType: "auto",
		IsActive:        true,
		SKUs: []upstream.UpstreamSKU{
			{ID: 901, SKUCode: "US", PriceAmount: a.unitPrice, StockQuantity: 80, IsActive: true},
		},
	}, nil
}

func (a *stubPriceUpstreamAdapter) CreateOrder(_ context.Context, _ upstream.CreateUpstreamOrderReq) (*upstream.CreateUpstreamOrderResp, error) {
	return &upstream.CreateUpstreamOrderResp{
		OK:       true,
		OrderID:  5001,
		OrderNo:  "UP-5001",
		Status:   "delivered",
		Amount:   "40.00",
		Currency: "CNY",
	}, nil
}

func (a *stubPriceUpstreamAdapter) GetOrder(_ context.Context, _ uint) (*upstream.UpstreamOrderDetail, error) {
	return &upstream.UpstreamOrderDetail{
		OrderID: 5001,
		OrderNo: "UP-5001",
		Status:  "delivered",
		Fulfillment: &upstream.UpstreamFulfillment{
			Type:    "auto",
			Status:  "delivered",
			Payload: "card-1\ncard-2",
		},
	}, nil
}

func openPhase2TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared&_pragma=busy_timeout(5000)"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&userdomain.User{},
		&settingsgorm.SettingRecord{},
		&apicredentialdomain.ApiCredential{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&downstreamcallbackdomain.OrderRef{},
		&supplypooldomain.PoolSKU{},
		&supplypooldomain.PoolSource{},
		&supplypooldomain.PoolPlan{},
		&supplypooldomain.PoolLeg{},
		&supplypooldomain.AgentTier{},
		&supplypooldomain.AgentTierPrice{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	return db
}

func TestAgentTiersDynamicPricingThresholdAndOrderTrace(t *testing.T) {
	db := openPhase2TestDB(t)
	settingSvc := settingsapp.NewService(settingsgorm.New(db))
	bridge := supplypoolgorm.NewBridge(supplypoolgorm.BridgeOptions{
		DB:       db,
		Settings: settingSvc,
	})
	repo := supplypoolgorm.New(db)
	connGW := &stubPriceConnGateway{unitPrice: "5.00"}
	poolSvc := supplypoolapp.NewService(supplypoolapp.Options{
		Repository:  repo,
		Connections: connGW,
		Catalog:     bridge,
		Delivery:    bridge,
		Trace:       bridge,
		Settings:    settingSvc,
	})
	credRepo := apicredentialgorm.New(db)
	credSvc := apicredentialapp.NewService(credRepo)
	credSvc.SetPolicyProvider(bridge)

	// 1. 验证满 1000 申请门槛 + 获批后退款跌破 1000 保持有效
	_, _ = poolSvc.SaveApiCredentialPolicy(decimal.NewFromInt(1000), "https://apidoc.185101.xyz")

	u1 := &userdomain.User{
		Email:          "agent@test.com",
		PasswordHash:   "x",
		TotalSpent:     money.FromDecimal(decimal.NewFromInt(600)),
		TotalRecharged: money.FromDecimal(decimal.NewFromInt(200)),
	}
	if err := db.Create(u1).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}

	eligBefore, _ := credSvc.GetEligibility(u1.ID, false)
	if eligBefore.Eligible || eligBefore.ApiDocURL != "" {
		t.Fatalf("expected ineligible and hidden doc url, got %+v", eligBefore)
	}
	if _, err := credSvc.Apply(u1.ID); err != apicredentialcontract.ErrThresholdNotMet {
		t.Fatalf("expected ErrThresholdNotMet, got %v", err)
	}

	// 累计充值达 1000 -> 允许申请并展示 apidoc 外链
	db.Model(u1).Update("total_recharged", money.FromDecimal(decimal.NewFromInt(1000)))
	eligAfter, _ := credSvc.GetEligibility(u1.ID, false)
	if !eligAfter.Eligible || eligAfter.ApiDocURL != "https://apidoc.185101.xyz" {
		t.Fatalf("expected eligible with doc url, got %+v", eligAfter)
	}
	approved, err := credSvc.Apply(u1.ID)
	if err != nil {
		t.Fatalf("apply after reaching 1000 failed: %v", err)
	}
	if approved.Status != constants.ApiCredentialStatusApproved || !approved.IsActive || approved.ApiKey == "" || approved.ApiSecret == "" {
		t.Fatalf("expected self-service Apply to auto-approve with api_key/api_secret, got %+v", approved)
	}

	// 即使后续退款跌回 500，已获批凭证保持 active 且仍可见 apidoc
	db.Model(u1).Update("total_recharged", money.FromDecimal(decimal.NewFromInt(500)))
	checkCred, _ := credSvc.GetByID(approved.ID)
	if !checkCred.IsActive || checkCred.Status != constants.ApiCredentialStatusApproved {
		t.Fatalf("approved credential must stay active after refund, got %+v", checkCred)
	}
	eligKeep, _ := credSvc.GetEligibility(u1.ID, true)
	if eligKeep.ApiDocURL != "https://apidoc.185101.xyz" {
		t.Fatalf("approved agent should keep seeing doc url, got %+v", eligKeep)
	}

	// 2. 配置三级独立代理阶梯 (1k / 1w / 5w) + 动态成本加成矩阵
	t1, err := poolSvc.SaveAgentTier(supplypoolapp.SaveAgentTierInput{
		NameJSON: jsonmap.JSON{"zh-CN": "入门代理"}, Slug: "t-1k", SortOrder: 10,
		SpendThreshold: decimal.NewFromInt(1000), RechargeThreshold: decimal.NewFromInt(1000),
		DefaultDiscountRate: decimal.NewFromInt(100), IsActive: true,
	})
	if err != nil {
		t.Fatalf("save tier 1k: %v", err)
	}
	t2, err := poolSvc.SaveAgentTier(supplypoolapp.SaveAgentTierInput{
		NameJSON: jsonmap.JSON{"zh-CN": "满1万代理"}, Slug: "t-10k", SortOrder: 20,
		SpendThreshold: decimal.NewFromInt(10000), RechargeThreshold: decimal.NewFromInt(10000),
		DefaultDiscountRate: decimal.NewFromInt(100), IsActive: true,
	})
	if err != nil {
		t.Fatalf("save tier 10k: %v", err)
	}
	t3, err := poolSvc.SaveAgentTier(supplypoolapp.SaveAgentTierInput{
		NameJSON: jsonmap.JSON{"zh-CN": "满5万总代"}, Slug: "t-50k", SortOrder: 30,
		SpendThreshold: decimal.NewFromInt(50000), RechargeThreshold: decimal.NewFromInt(50000),
		DefaultDiscountRate: decimal.NewFromInt(100), IsActive: true,
	})
	if err != nil {
		t.Fatalf("save tier 50k: %v", err)
	}

	prod := &productdomain.Product{
		CategoryID: 1, Slug: "tg-us", TitleJSON: jsonmap.JSON{"zh-CN": "Telegram成品号"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(12)), FulfillmentType: "auto", IsActive: true,
	}
	db.Create(prod)
	if prod.UpstreamEnabled {
		t.Fatal("product UpstreamEnabled must default to false")
	}
	sku := &productdomain.ProductSKU{
		ProductID: prod.ID, SKUCode: "US-1", SpecValuesJSON: jsonmap.JSON{"zh-CN": "美国(+1)"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(12)), CostPriceAmount: money.FromDecimal(decimal.NewFromInt(5)),
		IsActive: true, UpstreamEnabled: true,
	}
	db.Create(sku)

	// 开启商品 API 暴露白名单
	enable := true
	if err := poolSvc.SetProductUpstreamExposure(prod.ID, &enable, map[uint]bool{sku.ID: true}); err != nil {
		t.Fatalf("set exposure: %v", err)
	}

	// 接入供货池候选源（初始成本 5.00）
	if _, err := poolSvc.AddSource(context.Background(), supplypoolapp.AddSourceInput{
		LocalSKUID: sku.ID, ConnectionID: 1, UpstreamProductID: 88, UpstreamSKUID: 901, Tier: 1, Enabled: true,
	}); err != nil {
		t.Fatalf("add source: %v", err)
	}

	// 为三个代理阶梯设置「随成本动态浮动加价」：入门 = 成本+2.0，满1万 = 成本+1.2，满5万 = 成本+0.6
	savedCnt, err := poolSvc.BatchSaveAgentTierPrices(prod.ID, []supplypoolapp.SaveAgentTierPriceItem{
		{AgentTierID: t1.ID, SKUID: sku.ID, PricingMode: "cost_markup", MarkupFixed: decimal.RequireFromString("2.00")},
		{AgentTierID: t2.ID, SKUID: sku.ID, PricingMode: "cost_markup", MarkupFixed: decimal.RequireFromString("1.20")},
		{AgentTierID: t3.ID, SKUID: sku.ID, PricingMode: "cost_markup", MarkupFixed: decimal.RequireFromString("0.60")},
	}, nil)
	if err != nil || savedCnt != 3 {
		t.Fatalf("batch save agent tier prices: cnt=%d err=%v", savedCnt, err)
	}

	// 累计消费 1,500 -> 自动命中入门代理 (5.00 + 2.00 = 7.00)
	db.Model(u1).Updates(map[string]interface{}{
		"total_spent":     money.FromDecimal(decimal.NewFromInt(1500)),
		"total_recharged": money.FromDecimal(decimal.NewFromInt(1500)),
	})
	p1, _, name1, _ := poolSvc.ResolveAgentOrderPrice(u1.ID, approved.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if p1.StringFixed(2) != "7.00" || name1 != "入门代理" {
		t.Fatalf("1.5k agent want 7.00/入门代理, got %s/%s", p1.StringFixed(2), name1)
	}

	// 累计消费升至 12,000 -> 自动晋升满1万代理 (5.00 + 1.20 = 6.20)
	db.Model(u1).Update("total_spent", money.FromDecimal(decimal.NewFromInt(12000)))
	p2, _, name2, _ := poolSvc.ResolveAgentOrderPrice(u1.ID, approved.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if p2.StringFixed(2) != "6.20" || name2 != "满1万代理" {
		t.Fatalf("12k agent want 6.20/满1万代理, got %s/%s", p2.StringFixed(2), name2)
	}

	// 上游涨价到 6.50，触发供货池同步 -> 各档代理价自动跟随重算（满1万代理自动变为 6.50 + 1.20 = 7.70）
	connGW.unitPrice = "6.50"
	if err := poolSvc.SyncPoolSKU(context.Background(), sku.ID); err != nil {
		t.Fatalf("sync pool sku: %v", err)
	}
	p2AfterSync, _, _, _ := poolSvc.ResolveAgentOrderPrice(u1.ID, approved.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if p2AfterSync.StringFixed(2) != "7.70" {
		t.Fatalf("expected dynamic agent price auto-updated to 7.70 after upstream cost rose to 6.50, got %s", p2AfterSync.StringFixed(2))
	}

	// 验证 0 余额测试号（如 z1599137080@gmail.com）由后台按邮箱直接指定开通并锁定满5万总代等级
	uZero := &userdomain.User{
		Email:          "z1599137080@gmail.com",
		PasswordHash:   "x",
		TotalSpent:     money.FromDecimal(decimal.Zero),
		TotalRecharged: money.FromDecimal(decimal.Zero),
	}
	if err := db.Create(uZero).Error; err != nil {
		t.Fatalf("create zero-balance user: %v", err)
	}
	grantedVIP, err := credSvc.GrantByAdmin(0, "z1599137080@gmail.com", &t3.ID, []string{"198.51.100.88"})
	if err != nil {
		t.Fatalf("grant by admin email failed: %v", err)
	}
	if grantedVIP.Status != constants.ApiCredentialStatusApproved || !grantedVIP.IsActive {
		t.Fatalf("expected granted credential approved and active, got %+v", grantedVIP)
	}
	pVIP, _, nameVIP, _ := poolSvc.ResolveAgentOrderPrice(uZero.ID, grantedVIP.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if pVIP.StringFixed(2) != "7.10" || nameVIP != "满5万总代" { // 6.50 + 0.60 = 7.10
		t.Fatalf("zero-balance locked VIP agent want 7.10/满5万总代, got %s/%s", pVIP.StringFixed(2), nameVIP)
	}

	// 3. 验证「上游 -> 我 -> 下游代理」全链路拓扑与竞标决策快照
	ord := &orderdomain.Order{
		OrderNo:     "DJ-TRACE-001",
		UserID:      u1.ID,
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("15.40")),
	}
	db.Create(ord)
	db.Create(&orderdomain.OrderItem{
		OrderID:         ord.ID,
		ProductID:       prod.ID,
		SKUID:           sku.ID,
		TitleJSON:       prod.TitleJSON,
		SKUSnapshotJSON: jsonmap.JSON{"sku_id": sku.ID, "agent_tier_name": "满1万代理", "agent_price_source": "agent_tier_sku"},
		UnitPrice:       money.FromDecimal(decimal.RequireFromString("7.70")),
		TotalPrice:      money.FromDecimal(decimal.RequireFromString("15.40")),
		Quantity:        2,
		FulfillmentType: constants.FulfillmentTypeUpstream,
	})
	db.Create(&downstreamcallbackdomain.OrderRef{
		OrderID:           ord.ID,
		ApiCredentialID:   approved.ID,
		DownstreamOrderNo: "DS-AGENT-888",
		CallbackURL:       "https://agent.example.com/cb",
		CallbackStatus:    downstreamcallbackdomain.StatusSent,
	})

	handled, err := poolSvc.DispatchOrder(ord.ID)
	if err != nil || !handled {
		t.Fatalf("dispatch order failed: handled=%v err=%v", handled, err)
	}

	traceView, err := poolSvc.GetOrderTrace(ord.ID)
	if err != nil || traceView == nil {
		t.Fatalf("get order trace failed: %v", err)
	}
	if traceView.SupplyMode != "supply_pool" || traceView.Downstream.SourceType != "agent_api" {
		t.Fatalf("unexpected trace modes: supply=%s downstream=%s", traceView.SupplyMode, traceView.Downstream.SourceType)
	}
	if traceView.Downstream.DownstreamOrderNo != "DS-AGENT-888" || traceView.Downstream.AgentTierName != "满1万代理" {
		t.Fatalf("unexpected downstream trace: %+v", traceView.Downstream)
	}
	if len(traceView.Plans) != 1 || traceView.Plans[0].DecisionSnapshot == nil || len(traceView.Plans[0].DecisionSnapshot.Candidates) != 1 {
		t.Fatalf("expected decision snapshot with 1 candidate, got %+v", traceView.Plans)
	}
	if traceView.NetProfit != "2.40" { // 15.40 - (6.50 * 2) = 2.40
		t.Fatalf("expected net profit 2.40, got %s", traceView.NetProfit)
	}
}
