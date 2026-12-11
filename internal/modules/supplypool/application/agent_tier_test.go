package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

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
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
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
		&supplypooldomain.AgentSKUPolicy{},
		&supplypooldomain.CardBatchCost{},
		&supplypooldomain.OrderCostSnapshot{},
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
	_, _ = poolSvc.SaveApiCredentialPolicy(settingsintegration.ApiCredentialConfig{
		MinSpendOrRecharge:    decimal.NewFromInt(1000),
		ApiDocURL:             "https://apidoc.185101.xyz",
		AgentWorkspaceEnabled: true,
		DefaultRedemptionURL:  "https://plus.185101.xyz",
	})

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

	// 开启商品 API 暴露白名单 + 写入外挂规格简称与双轨库存策略
	enable := true
	if err := poolSvc.SetProductUpstreamExposure(prod.ID, &enable, map[uint]bool{sku.ID: true}, []supplypoolcontract.SKUAgentExposureItem{
		{
			SKUID:            sku.ID,
			AgentDisplayName: "ChatGPT Plus · iOS",
			StockPolicy:      supplypooldomain.AgentStockPolicyHideAllowBackorder,
		},
	}); err != nil {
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
	if len(grantedVIP.ApiSecret) != 128 {
		t.Fatalf("expected GrantByAdmin to initialize 128-hex-char CSPRNG secret (never empty), got len=%d", len(grantedVIP.ApiSecret))
	}
	pVIP, _, nameVIP, _ := poolSvc.ResolveAgentOrderPrice(uZero.ID, grantedVIP.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if pVIP.StringFixed(2) != "7.10" || nameVIP != "满5万总代" { // 6.50 + 0.60 = 7.10
		t.Fatalf("zero-balance locked VIP agent want 7.10/满5万总代, got %s/%s", pVIP.StringFixed(2), nameVIP)
	}
	// 跨用户凭证防越权：u1 不能传入 uZero 的 grantedVIP.ID 借用总代锁定价
	pCross, _, nameCross, _ := poolSvc.ResolveAgentOrderPrice(u1.ID, grantedVIP.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if pCross.StringFixed(2) != "12.00" || nameCross != "" {
		t.Fatalf("mismatched user/credential must fall back to retail 12.00, got %s/%s", pCross.StringFixed(2), nameCross)
	}
	// 停用凭证后立即收回代理阶梯折扣
	if err := credSvc.SetActive(grantedVIP.ID, false); err != nil {
		t.Fatalf("disable granted credential: %v", err)
	}
	pDisabled, _, _, _ := poolSvc.ResolveAgentOrderPrice(uZero.ID, grantedVIP.ID, prod.ID, sku.ID, decimal.NewFromInt(12), decimal.Zero, false)
	if pDisabled.StringFixed(2) != "12.00" {
		t.Fatalf("disabled credential must fall back to retail 12.00, got %s", pDisabled.StringFixed(2))
	}
	_ = credSvc.SetActive(grantedVIP.ID, true)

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

	// 4. 验证人工发货商品在定价矩阵中的可见库存读取 ManualStockTotal (修复显示 0 的问题)
	manualProd := &productdomain.Product{
		CategoryID: 1, Slug: "claude-pro-max", TitleJSON: jsonmap.JSON{"zh-CN": "Claude Pro 订阅"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(138)), FulfillmentType: constants.FulfillmentTypeManual,
		UpstreamEnabled: true, IsActive: true,
	}
	db.Create(manualProd)
	manualSKU := &productdomain.ProductSKU{
		ProductID: manualProd.ID, SKUCode: "CLAUDE-PRO-1M", SpecValuesJSON: jsonmap.JSON{"zh-CN": "Claude Pro 1个月"},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(138)), CostPriceAmount: money.FromDecimal(decimal.NewFromInt(125)),
		ManualStockTotal: 977, UpstreamEnabled: true, IsActive: true,
	}
	db.Create(manualSKU)

	matrixView, err := poolSvc.GetProductAgentMatrix(manualProd.ID)
	if err != nil || matrixView == nil || len(matrixView.Items) != 1 {
		t.Fatalf("get manual product matrix failed: view=%+v err=%v", matrixView, err)
	}
	if matrixView.Items[0].VisibleStock != 977 || matrixView.Items[0].Unlimited {
		t.Fatalf("expected manual product matrix visible_stock=977 unlimited=false, got stock=%d unlimited=%v",
			matrixView.Items[0].VisibleStock, matrixView.Items[0].Unlimited)
	}

	// 5. 验证代理汇总经营看板 (GetAgentOperationsOverview) 与单代理深度画像 (GetAgentOperationDetail)
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS wallet_accounts (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, balance DECIMAL(20,2) NOT NULL DEFAULT 0, deleted_at DATETIME)`).Error; err != nil {
		t.Fatalf("create wallet_accounts table: %v", err)
	}
	// u1 余额 86.00 (< 200 且近 7 日有拿货 -> 触发余额偏低信号)，uZero 余额 0.00 但 0 单 -> 不误报余额偏低
	db.Exec(`INSERT INTO wallet_accounts (user_id, balance) VALUES (?, ?), (?, ?)`, u1.ID, "86.00", uZero.ID, "0.00")

	nowPaid := time.Now()
	db.Model(ord).Update("paid_at", &nowPaid)

	// 再加一笔待人工发货的 Claude Pro 代理单 (售价 133.00，硬成本 125.00，毛利 8.00)
	manualOrd := &orderdomain.Order{
		OrderNo:     "DJ-MANUAL-002",
		UserID:      u1.ID,
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("133.00")),
		PaidAt:      &nowPaid,
	}
	db.Create(manualOrd)
	db.Create(&orderdomain.OrderItem{
		OrderID:         manualOrd.ID,
		ProductID:       manualProd.ID,
		SKUID:           manualSKU.ID,
		TitleJSON:       manualProd.TitleJSON,
		UnitPrice:       money.FromDecimal(decimal.RequireFromString("133.00")),
		CostPrice:       money.FromDecimal(decimal.Zero), // 模拟历史未快照成本，自动回退读取 SKU CostPriceAmount (125.00)
		TotalPrice:      money.FromDecimal(decimal.RequireFromString("133.00")),
		Quantity:        1,
		FulfillmentType: constants.FulfillmentTypeManual,
	})
	db.Create(&downstreamcallbackdomain.OrderRef{
		OrderID:           manualOrd.ID,
		ApiCredentialID:   approved.ID,
		DownstreamOrderNo: "DS-CLAUDE-001",
		CallbackStatus:    downstreamcallbackdomain.StatusPending,
	})

	opsOverview, err := poolSvc.GetAgentOperationsOverview("7d")
	if err != nil || opsOverview == nil {
		t.Fatalf("get agent operations overview failed: %v", err)
	}
	// 总净拿货 = 15.40 + 133.00 = 148.40；总毛利 = 2.40 + (133.00 - 125.00) = 10.40
	if opsOverview.KPI.NetGMV != "148.40" || opsOverview.KPI.NetProfit != "10.40" || opsOverview.KPI.ValidOrderCount != 2 {
		t.Fatalf("unexpected ops KPI: %+v", opsOverview.KPI)
	}
	if opsOverview.KPI.ActiveBuyerCount != 1 || opsOverview.KPI.ApprovedAgentCount != 2 || opsOverview.KPI.LowBalanceAgentCount != 1 {
		t.Fatalf("expected active=1 approved=2 lowBal=1 (zero-order test account excluded), got %+v", opsOverview.KPI)
	}
	if opsOverview.Signals.PendingManualTotal != 1 || len(opsOverview.Signals.LowBalanceAgents) != 1 {
		t.Fatalf("expected 1 pending manual order and 1 low balance signal, got %+v", opsOverview.Signals)
	}
	if len(opsOverview.TopSKUs) != 2 {
		t.Fatalf("expected 2 top SKUs, got %+v", opsOverview.TopSKUs)
	}

	opsDetail, err := poolSvc.GetAgentOperationDetail(approved.ID)
	if err != nil || opsDetail == nil {
		t.Fatalf("get agent operation detail failed: %v", err)
	}
	if len(opsDetail.Trend14d) != 14 || len(opsDetail.SKUBreakdown) != 2 || len(opsDetail.RecentOrders) != 2 {
		t.Fatalf("unexpected agent operation detail structure: trend=%d skus=%d orders=%d",
			len(opsDetail.Trend14d), len(opsDetail.SKUBreakdown), len(opsDetail.RecentOrders))
	}

	// 6. 验证成本红线防倒挂守卫 (Cost Floor Guard) 与未激活用户工作台零泄漏
	if _, err := poolSvc.BatchSaveAgentTierPrices(prod.ID, []supplypoolapp.SaveAgentTierPriceItem{
		{AgentTierID: t1.ID, SKUID: sku.ID, PricingMode: "fixed", FixedPrice: decimal.RequireFromString("1.00")},
	}, nil); !errors.Is(err, supplypoolcontract.ErrAgentPriceBelowCost) {
		t.Fatalf("expected ErrAgentPriceBelowCost when saving fixed price below cost, got %v", err)
	}

	lockedOverview, err := poolSvc.BuildAgentWorkspaceOverview(999999, decimal.Zero, "CNY", nil)
	if err != nil || lockedOverview.Unlocked || len(lockedOverview.Products) != 0 {
		t.Fatalf("expected locked user overview to expose 0 products, got %+v err=%v", lockedOverview, err)
	}
	if len(lockedOverview.TierSteps) != 0 || lockedOverview.CurrentTier != nil || lockedOverview.NextTierName != nil || lockedOverview.StatusLookupEnabled {
		t.Fatalf("expected locked user overview to hide all wholesale tier steps and lookup flags, got %+v", lockedOverview)
	}

	unlockedOverview, err := poolSvc.BuildAgentWorkspaceOverview(u1.ID, decimal.NewFromInt(300), "CNY", nil)
	if err != nil || !unlockedOverview.Unlocked || len(unlockedOverview.Products) == 0 {
		t.Fatalf("expected unlocked agent overview to expose open products, got %+v err=%v", unlockedOverview, err)
	}
	if unlockedOverview.Products[0].DisplayName != "ChatGPT Plus · iOS" || unlockedOverview.Products[0].VisibleStock != nil {
		t.Fatalf("expected standardized display name and hidden stock under MTO policy, got %+v", unlockedOverview.Products[0])
	}
}
