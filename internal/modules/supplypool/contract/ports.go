package contract

import (
	"context"
	"errors"
	"time"

	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

var (
	ErrPoolSKUNotFound       = errors.New("supply pool sku not found")
	ErrSourceNotFound        = errors.New("supply pool source not found")
	ErrSourceDuplicate       = errors.New("supply pool source already exists")
	ErrPlanNotFound          = errors.New("supply pool plan not found")
	ErrPlanAlreadyExists     = errors.New("supply pool plan already exists")
	ErrPlanStatusInvalid     = errors.New("supply pool plan status invalid")
	ErrLegNotFound           = errors.New("supply pool leg not found")
	ErrConnectionUnavailable = errors.New("upstream connection unavailable")
	ErrStockInsufficient     = errors.New("supply pool profitable stock insufficient")
	ErrInvalidInput          = errors.New("invalid supply pool input")
	ErrAgentTierNotFound     = errors.New("agent tier not found")
	ErrAgentTierSlugExists   = errors.New("agent tier slug already exists")
	ErrAgentPriceBelowCost   = errors.New("agent tier price is below effective cost floor")

	ErrManualQuickFulfillNotFound       = errors.New("manual quick fulfill order not found")
	ErrManualQuickFulfillNotEligible    = errors.New("manual quick fulfill order not eligible")
	ErrManualQuickFulfillAlreadyDone    = errors.New("manual quick fulfill order already fulfilled")
	ErrManualQuickFulfillStatusInvalid  = errors.New("manual quick fulfill order status invalid")
	ErrManualQuickFulfillSKUMismatch    = errors.New("manual quick fulfill sku mismatch")
	ErrManualQuickFulfillPrefixMismatch = errors.New("manual quick fulfill prefix mismatch")
	ErrManualQuickFulfillQtyMismatch    = errors.New("manual quick fulfill quantity mismatch")
	ErrManualQuickFulfillInvalid        = errors.New("manual quick fulfill invalid input")
)

// StockSnapshot 单个本地 SKU 的池化库存视图。
type StockSnapshot struct {
	Pooled    bool
	Unlimited bool
	Available int64
}

// PlanListFilter 拆单计划查询过滤条件。
type PlanListFilter struct {
	Status     string
	LocalSKUID uint
	Search     string
	Page       int
	PageSize   int
}

// Repository 定义供货池模块自有的 4 张表持久化契约。
type Repository interface {
	GetPoolSKUByID(id uint) (*supplypooldomain.PoolSKU, error)
	GetPoolSKUByLocalSKUID(localSKUID uint) (*supplypooldomain.PoolSKU, error)
	ListPoolSKUsByProductID(productID uint) ([]supplypooldomain.PoolSKU, error)
	ListPoolSKUsByLocalSKUIDs(localSKUIDs []uint) ([]supplypooldomain.PoolSKU, error)
	ListAllEnabledPoolSKUs() ([]supplypooldomain.PoolSKU, error)
	UpsertPoolSKU(sku *supplypooldomain.PoolSKU) error

	GetSourceByID(id uint) (*supplypooldomain.PoolSource, error)
	ListSourcesByPoolSKUID(poolSKUID uint) ([]supplypooldomain.PoolSource, error)
	ListSourcesByLocalSKUID(localSKUID uint) ([]supplypooldomain.PoolSource, error)
	ListSourcesByLocalSKUIDs(localSKUIDs []uint) ([]supplypooldomain.PoolSource, error)
	ListAllActiveSources() ([]supplypooldomain.PoolSource, error)
	CreateSource(source *supplypooldomain.PoolSource) error
	UpdateSource(source *supplypooldomain.PoolSource) error
	DeleteSource(id uint) error
	SetConnectionCircuit(connectionID uint, until time.Time, errMsg string) error

	GetPlanByID(id uint) (*supplypooldomain.PoolPlan, error)
	GetPlanByLocalOrderID(localOrderID uint) (*supplypooldomain.PoolPlan, error)
	ListPlansByLocalOrderIDs(orderIDs []uint) ([]supplypooldomain.PoolPlan, error)
	ListPlans(filter PlanListFilter) ([]supplypooldomain.PoolPlan, int64, error)
	CreatePlanWithInitialLegs(plan *supplypooldomain.PoolPlan, legs []supplypooldomain.PoolLeg) error
	UpdatePlanFields(planID uint, expectedStatus string, updates map[string]interface{}) (bool, error)
	AppendPlanLegs(planID uint, legs []supplypooldomain.PoolLeg, nextSeq int, newCostTotal money.Amount) error

	GetLegByID(id uint) (*supplypooldomain.PoolLeg, error)
	GetLegByDownstreamOrderNo(downstreamOrderNo string) (*supplypooldomain.PoolLeg, error)
	ListLegsByPlanID(planID uint) ([]supplypooldomain.PoolLeg, error)
	ListStalledLegs(status string, updatedBefore time.Time, limit int) ([]supplypooldomain.PoolLeg, error)
	UpdateLegStatus(legID uint, fromStatus, toStatus string, updates map[string]interface{}) (bool, error)

	ListAgentTiers(onlyActive bool) ([]supplypooldomain.AgentTier, error)
	GetAgentTierByID(id uint) (*supplypooldomain.AgentTier, error)
	GetAgentTierBySlug(slug string) (*supplypooldomain.AgentTier, error)
	CreateAgentTier(tier *supplypooldomain.AgentTier) error
	UpdateAgentTier(tier *supplypooldomain.AgentTier) error
	DeleteAgentTier(id uint) error

	ListAgentTierPricesByProduct(productID uint) ([]supplypooldomain.AgentTierPrice, error)
	ListAgentTierPricesBySKUIDs(skuIDs []uint) ([]supplypooldomain.AgentTierPrice, error)
	GetAgentTierPrice(tierID, skuID uint) (*supplypooldomain.AgentTierPrice, error)
	BatchUpsertAgentTierPrices(items []supplypooldomain.AgentTierPrice) error
	DeleteAgentTierPrice(tierID, skuID uint) error
	DeleteAgentTierPricesByTier(tierID uint) error

	GetAgentSKUPolicy(skuID uint) (*supplypooldomain.AgentSKUPolicy, error)
	ListAgentSKUPoliciesByProduct(productID uint) (map[uint]supplypooldomain.AgentSKUPolicy, error)
	ListAgentSKUPoliciesBySKUIDs(skuIDs []uint) (map[uint]supplypooldomain.AgentSKUPolicy, error)
	BatchUpsertAgentSKUPolicies(productID uint, items []supplypooldomain.AgentSKUPolicy) error

	UpsertCardBatchCost(item *supplypooldomain.CardBatchCost) error
	GetCardBatchCost(batchID uint) (*supplypooldomain.CardBatchCost, error)
	ListCardBatchCosts(batchIDs []uint) (map[uint]supplypooldomain.CardBatchCost, error)

	UpsertOrderCostSnapshot(snap *supplypooldomain.OrderCostSnapshot) error
	GetOrderCostSnapshot(orderID uint) (*supplypooldomain.OrderCostSnapshot, error)
	ListOrderCostSnapshots(orderIDs []uint) (map[uint]supplypooldomain.OrderCostSnapshot, error)

	GetProductPayloadRule(productID uint) (*supplypooldomain.ProductPayloadRule, error)
	UpsertProductPayloadRule(rule *supplypooldomain.ProductPayloadRule) error

	GetManualDeliverySKUConfig(skuID uint) (*supplypooldomain.ManualDeliverySKUConfig, error)
	ListManualDeliverySKUConfigs() ([]supplypooldomain.ManualDeliverySKUConfig, error)
	UpsertManualDeliverySKUConfig(cfg *supplypooldomain.ManualDeliverySKUConfig) error
}

// ConnectionInfo 上游连接轻量信息。
type ConnectionInfo struct {
	ID           uint
	Name         string
	Status       string
	ExchangeRate decimal.Decimal
	CallbackURL  string
	RetryMax     int
}

// ConnectionGateway 封装与上游站点的通信能力（复用 siteconnection）。
type ConnectionGateway interface {
	ListActiveConnections() ([]ConnectionInfo, error)
	GetConnection(connectionID uint) (*ConnectionInfo, upstream.Adapter, error)
}

// LocalProductView 本地商品与 SKU 快照。
type LocalProductView struct {
	ID                  uint           `json:"id"`
	Slug                string         `json:"slug"`
	TitleJSON           jsonmap.JSON   `json:"title"`
	FulfillmentType     string         `json:"fulfillment_type"`
	HasManualFormSchema bool           `json:"has_manual_form_schema"`
	UpstreamEnabled     bool           `json:"upstream_enabled"`
	IsActive            bool           `json:"is_active"`
	PriceAmount         money.Amount   `json:"price_amount"`
	CostPriceAmount     money.Amount   `json:"cost_price_amount"`
	SKUs                []LocalSKUView `json:"skus"`
}

type LocalSKUView struct {
	ID                    uint         `json:"id"`
	ProductID             uint         `json:"product_id"`
	SKUCode               string       `json:"sku_code"`
	SpecValuesJSON        jsonmap.JSON `json:"spec_values"`
	PriceAmount           money.Amount `json:"price_amount"`
	CostPriceAmount       money.Amount `json:"cost_price_amount"`
	UpstreamEnabled       bool         `json:"upstream_enabled"`
	IsActive              bool         `json:"is_active"`
	AutoStockAvailable    int64        `json:"auto_stock_available"`
	ManualStockTotal      int          `json:"manual_stock_total"`
	AgentDisplayName      string       `json:"agent_display_name"`
	AgentStockPolicy      string       `json:"agent_stock_policy"`
	RedemptionURLOverride string       `json:"redemption_url_override"`
}

// SKUAgentExposureItem 单个 SKU 的代理暴露开关、简称与库存策略输入。
type SKUAgentExposureItem struct {
	SKUID                 uint   `json:"sku_id"`
	UpstreamEnabled       *bool  `json:"upstream_enabled,omitempty"`
	AgentDisplayName      string `json:"agent_display_name"`
	StockPolicy           string `json:"stock_policy"`
	RedemptionURLOverride string `json:"redemption_url_override"`
}

// AgentWorkspaceSKUItem 暴露给已解锁代理工作台的商品/SKU 只读条目（零成本字段、隐藏库存款零库存字段）。
type AgentWorkspaceSKUItem struct {
	ProductID       uint         `json:"product_id"`
	SKUID           uint         `json:"sku_id"`
	SKUCode         string       `json:"sku_code"`
	CategoryName    string       `json:"category_name"`
	DisplayName     string       `json:"display_name"`
	RetailTitle     jsonmap.JSON `json:"retail_title"`
	SpecValues      jsonmap.JSON `json:"spec_values"`
	RetailPrice     string       `json:"retail_price"`
	AgentUnitPrice  string       `json:"agent_unit_price"`
	Currency        string       `json:"currency"`
	StockPolicy     string       `json:"stock_policy"`
	VisibleStock    *int64       `json:"visible_stock,omitempty"`
	InStock         bool         `json:"in_stock"`
	FulfillmentType string       `json:"fulfillment_type"`
	HasManualForm   bool         `json:"has_manual_form"`
	RedemptionURL   string       `json:"redemption_url"`
	SortOrder       int          `json:"sort_order"`
}

// AgentWorkspaceBatchSummary 代理工作台「我的卡密 / 批次」与最近购买记录行。
type AgentWorkspaceBatchSummary struct {
	OrderID        uint       `json:"order_id"`
	OrderNo        string     `json:"order_no"`
	ProductID      uint       `json:"product_id"`
	SKUID          uint       `json:"sku_id"`
	DisplayName    string     `json:"display_name"`
	Quantity       int        `json:"quantity"`
	UnitPrice      string     `json:"unit_price"`
	TotalAmount    string     `json:"total_amount"`
	RefundedAmount string     `json:"refunded_amount"`
	Currency       string     `json:"currency"`
	Status         string     `json:"status"`      // delivered | processing | refunded | canceled
	StatusText     string     `json:"status_text"` // "已出卡" | "正在处理发货..." | "已退款" | "已取消"
	RedemptionURL  string     `json:"redemption_url"`
	DeliveredCount int        `json:"delivered_count"`
	PureCodes      []string   `json:"pure_codes,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
}

// AgentWorkspaceRechargeRow 代理工作台「钱包余额充值 -> 充值记录」行。
type AgentWorkspaceRechargeRow struct {
	RechargeNo     string     `json:"recharge_no"`
	Amount         string     `json:"amount"`
	PayableAmount  string     `json:"payable_amount"`
	FeeAmount      string     `json:"fee_amount"`
	RefundedAmount string     `json:"refunded_amount"`
	Currency       string     `json:"currency"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
}

// AgentWorkspaceTxnRow 代理工作台「代理账本」钱包流水行。
type AgentWorkspaceTxnRow struct {
	ID            uint      `json:"id"`
	Type          string    `json:"type"`
	Direction     string    `json:"direction"`
	Amount        string    `json:"amount"`
	BalanceBefore string    `json:"balance_before"`
	BalanceAfter  string    `json:"balance_after"`
	Currency      string    `json:"currency"`
	Reference     string    `json:"reference"`
	Remark        string    `json:"remark"`
	CreatedAt     time.Time `json:"created_at"`
}

// CatalogBridge 提供对本地商品/SKU 价格读取与写回能力（绝不触碰规格名与上下架）。
type CatalogBridge interface {
	GetProductWithSKUs(productID uint) (*LocalProductView, error)
	GetSKUByID(skuID uint) (*LocalSKUView, error)
	CountAvailableCardSecrets(productID, skuID uint) (int64, error)
	CountAvailableCardSecretsBatch(skuIDs []uint) (map[uint]int64, error)
	UpdateSKUPriceAndCost(skuID uint, price, cost money.Amount) error
	RecalcProductMinPrice(productID uint) error
	SetProductUpstreamExposure(productID uint, productEnabled *bool, skuEnabled map[uint]bool) error
	BatchSetProductsUpstreamEnabled(productIDs []uint, enabled bool) (int64, error)
	ListOpenProductsForAgentWorkspace() ([]LocalProductView, map[uint]string, error)
	ListAgentWorkspaceBatches(userID uint, page, pageSize int, statusFilter string, includeCodes bool) ([]AgentWorkspaceBatchSummary, int64, int, error)
	GetAgentWorkspaceBatchDetail(userID uint, orderNo string) (*AgentWorkspaceBatchSummary, error)
	ListAgentWorkspaceRecharges(userID uint, page, pageSize int) ([]AgentWorkspaceRechargeRow, int64, error)
	ListAgentWorkspaceTransactions(userID uint, page, pageSize int) ([]AgentWorkspaceTxnRow, int64, error)
	RecordOrderCostFromFulfillment(rootOrLeafOrderID uint, orderSource string, tierID uint, tierName string, backorderPending bool) error
	DeliverMTOOrderWithCost(orderID uint, adminID uint, rawPayload string, unitCost *decimal.Decimal) error
	RecalculateSnapshotsForBatch(batchID uint, unitCost decimal.Decimal, confirmed bool) (int, error)
	GetOrderCostOverrideView(rootOrLeafOrderID uint) (*OrderCostOverrideView, error)
	OverrideOrderCost(rootOrLeafOrderID uint, totalCost decimal.Decimal, note string, clearOverride bool) (*OrderCostOverrideView, error)
}

// OrderCostOverrideView 订单实际成本覆盖快照视图（供客服换卡/补差价改成本使用）。
type OrderCostOverrideView struct {
	OrderID         uint   `json:"order_id"`
	LeafOrderID     uint   `json:"leaf_order_id"`
	OrderNo         string `json:"order_no"`
	Quantity        int    `json:"quantity"`
	TotalSellAmount string `json:"total_sell_amount"`
	TotalCostAmount string `json:"total_cost_amount"`
	CostConfirmed   bool   `json:"cost_confirmed"`
	ManualOverride  bool   `json:"manual_override"`
	OverrideNote    string `json:"override_note"`
}

// LocalOrderSnapshot 供货池派单所需的本地叶子订单快照。
type LocalOrderSnapshot struct {
	ID                  uint
	ParentID            *uint
	OrderNo             string
	UserID              uint
	Status              string
	Currency            string
	TotalAmount         money.Amount
	OriginalTotalAmount money.Amount
	RefundedAmount      money.Amount
	ProductID           uint
	SKUID               uint
	Quantity            int
	UnitPrice           money.Amount
	FulfillmentType     string
	ManualFormDataJSON  jsonmap.JSON
	IsInternalWarehouse bool
}

// DeliveryOutcome 表示事务内写入交付单后的通知策略信息。
type DeliveryOutcome struct {
	Delivered      bool
	DurablePayment bool
	NotifyOrderID  uint
	UserID         uint
}

// ManualQuickFulfillItem 快捷发货目标叶子订单的商品项快照。
type ManualQuickFulfillItem struct {
	ProductID       uint
	SKUID           uint
	Quantity        int
	FulfillmentType string
}

// ManualQuickFulfillOrder 快捷发货订单快照：父订单会自动解析为唯一叶子子订单，多子订单标记为不可用。
type ManualQuickFulfillOrder struct {
	OrderID        uint
	OrderNo        string
	ParentID       *uint
	Status         string
	HasFulfillment bool
	MultiChild     bool
	Items          []ManualQuickFulfillItem
}

// ManualQuickFulfillBridge 为人工快捷发货提供订单读取与人工交付写入端口（复用 fulfillment.CreateManual 语义）。
type ManualQuickFulfillBridge interface {
	GetManualQuickFulfillOrder(orderID uint) (*ManualQuickFulfillOrder, error)
	CreateManualQuickFulfillment(orderID, adminID uint, payload string) error
}

// OrderDeliveryBridge 负责读取订单、消费 Tier 0 本地卡密及事务安全写入最终合并交付单。
type OrderDeliveryBridge interface {
	GetOrderSnapshot(orderID uint) (*LocalOrderSnapshot, error)
	ListChildOrderIDs(parentOrderID uint) ([]uint, error)
	ConsumeLocalAutoSecrets(orderID, productID, skuID uint, maxQty int, now time.Time) (payload string, consumed int, err error)
	MarkOrderFulfilling(orderID uint, now time.Time) error
	DeliverMergedOrder(orderID uint, mergedPayload string, now time.Time) (*DeliveryOutcome, error)
	RefundShortagePortion(orderID uint, refundAmount decimal.Decimal, remark string) error
	TriggerPostDeliveryNotifications(outcome DeliveryOutcome)
}

// TaskQueue 定义分片异步提交与状态轮询队列端口。
type TaskQueue interface {
	EnqueueLegSubmit(legID uint, delay time.Duration) error
	EnqueueLegPoll(legID uint, delay time.Duration) error
}

// AlertNotifier 发送缺口挂起、上游低余额预警或余额耗尽熔断告警。
type AlertNotifier interface {
	NotifyShortage(plan *supplypooldomain.PoolPlan, reason string)
	NotifyLowBalance(connectionID uint, connectionName, balance, threshold, currency string)
	NotifyBalanceExhaustedCircuit(connectionID uint, connectionName, orderNo, reason string)
}

// CallbackFulfillment 回调传入的交付载荷。
type CallbackFulfillment struct {
	Type         string
	Status       string
	Payload      string
	DeliveryData jsonmap.JSON
	DeliveredAt  *time.Time
}

// UpstreamSearchCandidate 跨连接搜索返回给后台的候选源视图。
type UpstreamSearchCandidate struct {
	ConnectionID            uint         `json:"connection_id"`
	ConnectionName          string       `json:"connection_name"`
	ExchangeRate            string       `json:"exchange_rate"`
	UpstreamProductID       uint         `json:"upstream_product_id"`
	UpstreamProductTitle    jsonmap.JSON `json:"upstream_product_title"`
	UpstreamFulfillmentType string       `json:"upstream_fulfillment_type"`
	HasManualForm           bool         `json:"has_manual_form"`
	UpstreamSKUID           uint         `json:"upstream_sku_id"`
	UpstreamSKUCode         string       `json:"upstream_sku_code"`
	UpstreamSpecValues      jsonmap.JSON `json:"upstream_spec_values"`
	UpstreamPrice           string       `json:"upstream_price"`
	EffectiveCost           string       `json:"effective_cost"`
	UpstreamStock           int          `json:"upstream_stock"`
	AlreadyInPool           bool         `json:"already_in_pool"`
}

// PoolCallbackVerifier 为 upstreamapi 提供按连接校验并消费供货池回调的窄契约。
type PoolCallbackHandler interface {
	HandleUpstreamCallback(connectionID uint, downstreamOrderNo string, upstreamOrderID uint, upstreamStatus string, fulfillment *CallbackFulfillment) error
}

// StockOverlayProvider 为前台/代理端目录提供库存覆盖、独立代理阶梯结算价与下单前预检的窄契约。
type StockOverlayProvider interface {
	ResolveStockForRetail(localSKUIDs []uint) (map[uint]StockSnapshot, error)
	ResolveStockForAgent(localSKUIDs []uint, agentUnitPrices map[uint]decimal.Decimal) (map[uint]StockSnapshot, error)
	HasActivePooledSKU(productID uint) (bool, error)
	IsSKUPooled(localSKUID uint) (bool, error)
	ListActivePooledSKUsByProductIDs(productIDs []uint) (map[uint]map[uint]decimal.Decimal, error)
	ResolveInternalTransferPrice(localSKUID uint, fallbackCost decimal.Decimal) decimal.Decimal
	CheckOrderEligibility(ctx context.Context, localSKUID uint, quantity int, buyerUnitPrice decimal.Decimal) (pooled bool, err error)
	ResolveAgentCatalogPrice(userID, credentialID, productID, skuID uint, basePrice decimal.Decimal, userExclusivePrice decimal.Decimal, hasUserExclusive bool) (price decimal.Decimal, hit bool)
	ResolveAgentOrderPrice(userID, credentialID, productID, skuID uint, basePrice decimal.Decimal, userExclusivePrice decimal.Decimal, hasUserExclusive bool) (price decimal.Decimal, tierID uint, tierName string, source string)
}

// AgentBuyerContext 封装认证代理商的消费/充值进度与特批锁定等级信息。
type AgentBuyerContext struct {
	UserID              uint
	Email               string
	TotalSpent          decimal.Decimal
	TotalRecharged      decimal.Decimal
	CredentialID        uint
	CredentialActive    bool
	OverrideAgentTierID *uint
}

// OrderTraceSummary 用于管理后台订单列表单页批量渲染上下游代理与供货池胶囊标签。
type OrderTraceSummary struct {
	OrderID            uint     `json:"order_id"`
	SourceType         string   `json:"source_type"` // retail | agent_api | reseller
	ApiCredentialID    uint     `json:"api_credential_id,omitempty"`
	DownstreamOrderNo  string   `json:"downstream_order_no,omitempty"`
	CallbackStatus     string   `json:"callback_status,omitempty"`
	AgentTierName      string   `json:"agent_tier_name,omitempty"`
	ResellerDomain     string   `json:"reseller_domain,omitempty"`
	SupplyMode         string   `json:"supply_mode"` // local | supply_pool | mapping
	SupplyPlanStatus   string   `json:"supply_plan_status,omitempty"`
	SupplyLegCount     int      `json:"supply_leg_count,omitempty"`
	SupplyConnections  []string `json:"supply_connections,omitempty"`
	ActualSupplyCost   string   `json:"actual_supply_cost,omitempty"`
	EstimatedNetProfit string   `json:"estimated_net_profit,omitempty"`
}

// OrderTraceLegView 详情弹窗展示的单条上游采购分片。
type OrderTraceLegView struct {
	ID                uint   `json:"id"`
	ConnectionID      uint   `json:"connection_id"`
	ConnectionName    string `json:"connection_name"`
	SourceTitle       string `json:"source_title"`
	Tier              int    `json:"tier"`
	Quantity          int    `json:"quantity"`
	ExpectedUnitCost  string `json:"expected_unit_cost"`
	DownstreamOrderNo string `json:"downstream_order_no"`
	UpstreamOrderNo   string `json:"upstream_order_no,omitempty"`
	UpstreamAmount    string `json:"upstream_amount"`
	UpstreamCurrency  string `json:"upstream_currency,omitempty"`
	Status            string `json:"status"`
	ErrorMessage      string `json:"error_message,omitempty"`
	UpdatedAt         string `json:"updated_at"`
}

// OrderTracePlanView 详情弹窗展示的单个叶子订单供货池计划与竞标快照。
type OrderTracePlanView struct {
	PlanID            uint                               `json:"plan_id"`
	LocalOrderID      uint                               `json:"local_order_id"`
	LocalOrderNo      string                             `json:"local_order_no"`
	LocalSKUID        uint                               `json:"local_sku_id"`
	Status            string                             `json:"status"`
	TotalQuantity     int                                `json:"total_quantity"`
	FulfilledQuantity int                                `json:"fulfilled_quantity"`
	LocalAutoQuantity int                                `json:"local_auto_quantity"`
	ManualQuantity    int                                `json:"manual_quantity"`
	LocalSellTotal    string                             `json:"local_sell_total"`
	ActualCostTotal   string                             `json:"actual_cost_total"`
	ShortageReason    string                             `json:"shortage_reason,omitempty"`
	DecisionSnapshot  *supplypooldomain.DecisionSnapshot `json:"decision_snapshot,omitempty"`
	Legs              []OrderTraceLegView                `json:"legs"`
}

// OrderTraceMappingView 兼容旧版 1:1 映射采购单的穿透视图。
type OrderTraceMappingView struct {
	ProcurementID    uint   `json:"procurement_id"`
	ConnectionID     uint   `json:"connection_id"`
	ConnectionName   string `json:"connection_name"`
	UpstreamOrderNo  string `json:"upstream_order_no"`
	UpstreamAmount   string `json:"upstream_amount"`
	UpstreamCurrency string `json:"upstream_currency"`
	LocalSellAmount  string `json:"local_sell_amount"`
	Status           string `json:"status"`
	ErrorMessage     string `json:"error_message,omitempty"`
}

// OrderTraceDownstreamView 详情弹窗展示的下游买方/代理商节点视图。
type OrderTraceDownstreamView struct {
	SourceType         string     `json:"source_type"` // retail | agent_api | reseller
	UserID             uint       `json:"user_id,omitempty"`
	BuyerEmail         string     `json:"buyer_email,omitempty"`
	ApiCredentialID    uint       `json:"api_credential_id,omitempty"`
	ApiKeyPrefix       string     `json:"api_key_prefix,omitempty"`
	AgentTierName      string     `json:"agent_tier_name,omitempty"`
	PricingHitSource   string     `json:"pricing_hit_source,omitempty"`
	DownstreamOrderNo  string     `json:"downstream_order_no,omitempty"`
	TraceID            string     `json:"trace_id,omitempty"`
	CallbackURL        string     `json:"callback_url,omitempty"`
	CallbackStatus     string     `json:"callback_status,omitempty"`
	CallbackRetryCount int        `json:"callback_retry_count,omitempty"`
	LastCallbackAt     *time.Time `json:"last_callback_at,omitempty"`
	ResellerID         *uint      `json:"reseller_id,omitempty"`
	ResellerDomain     string     `json:"reseller_domain,omitempty"`
}

// OrderTraceView 详情弹窗完整的「上游供货 -> 本站结算 -> 下游买方」三方穿透拓扑数据。
type OrderTraceView struct {
	OrderID          uint                     `json:"order_id"`
	OrderNo          string                   `json:"order_no"`
	Currency         string                   `json:"currency"`
	SupplyMode       string                   `json:"supply_mode"` // local | supply_pool | mapping
	PaidAmount       string                   `json:"paid_amount"`
	RefundedAmount   string                   `json:"refunded_amount"`
	PaymentFeeAmount string                   `json:"payment_fee_amount"`
	ActualSupplyCost string                   `json:"actual_supply_cost"`
	NetProfit        string                   `json:"net_profit"`
	ProfitMarginPct  string                   `json:"profit_margin_pct"`
	Plans            []OrderTracePlanView     `json:"plans,omitempty"`
	Mappings         []OrderTraceMappingView  `json:"mappings,omitempty"`
	Downstream       OrderTraceDownstreamView `json:"downstream"`
}

// AgentOpsKPI 代理经营看板顶部全局汇总指标。
type AgentOpsKPI struct {
	Window               string               `json:"window"`
	NetGMV               string               `json:"net_gmv"`
	SiteSharePct         string               `json:"site_share_pct"`
	ValidOrderCount      int                  `json:"valid_order_count"`
	RefundOrderCount     int                  `json:"refund_order_count"`
	NetProfit            string               `json:"net_profit"`
	ProfitMarginPct      string               `json:"profit_margin_pct"`
	TotalWalletFloat     string               `json:"total_wallet_float"`
	LowBalanceAgentCount int                  `json:"low_balance_agent_count"`
	ActiveBuyerCount     int                  `json:"active_buyer_count"`
	ApprovedAgentCount   int                  `json:"approved_agent_count"`
	DormantAgentCount    int                  `json:"dormant_agent_count"`
	CallbackSuccessPct   string               `json:"callback_success_pct"`
	TierDistribution     []AgentTierCountItem `json:"tier_distribution"`
}

type AgentTierCountItem struct {
	TierID   uint         `json:"tier_id"`
	Slug     string       `json:"slug"`
	NameJSON jsonmap.JSON `json:"name"`
	Count    int          `json:"count"`
}

// AgentOpsTopSKU 窗口内热销开放 SKU 排行条目。
type AgentOpsTopSKU struct {
	ProductID    uint         `json:"product_id"`
	SKUID        uint         `json:"sku_id"`
	SKUCode      string       `json:"sku_code"`
	ProductTitle jsonmap.JSON `json:"product_title"`
	SpecValues   jsonmap.JSON `json:"spec_values"`
	OrderCount   int          `json:"order_count"`
	Units        int          `json:"units"`
	NetGMV       string       `json:"net_gmv"`
	NetProfit    string       `json:"net_profit"`
}

type AgentOpsLowBalanceSignal struct {
	CredentialID  uint   `json:"credential_id"`
	UserID        uint   `json:"user_id"`
	DisplayName   string `json:"display_name"`
	Email         string `json:"email"`
	WalletBalance string `json:"wallet_balance"`
	DailyAvg7d    string `json:"daily_avg_7d"`
	Orders7d      int    `json:"orders_7d"`
}

type AgentOpsPendingManualSignal struct {
	OrderID        uint         `json:"order_id"`
	OrderNo        string       `json:"order_no"`
	CredentialID   uint         `json:"credential_id"`
	UserID         uint         `json:"user_id"`
	AgentEmail     string       `json:"agent_email"`
	ProductTitle   jsonmap.JSON `json:"product_title"`
	SpecValues     jsonmap.JSON `json:"spec_values"`
	Quantity       int          `json:"quantity"`
	IsMTOBackorder bool         `json:"is_mto_backorder"`
	Amount         string       `json:"amount"`
	PaidAt         *time.Time   `json:"paid_at,omitempty"`
}

type AgentOpsNearUpgradeSignal struct {
	CredentialID      uint         `json:"credential_id"`
	UserID            uint         `json:"user_id"`
	DisplayName       string       `json:"display_name"`
	Email             string       `json:"email"`
	ProgressBasis     string       `json:"progress_basis"`
	NextTierName      jsonmap.JSON `json:"next_tier_name"`
	NextTierThreshold string       `json:"next_tier_threshold"`
	RemainingAmount   string       `json:"remaining_amount"`
	ProgressPct       int          `json:"progress_pct"`
}

type AgentOpsSignals struct {
	LowBalanceAgents    []AgentOpsLowBalanceSignal    `json:"low_balance_agents"`
	PendingManualOrders []AgentOpsPendingManualSignal `json:"pending_manual_orders"`
	PendingManualTotal  int                           `json:"pending_manual_total"`
	NearUpgradeAgents   []AgentOpsNearUpgradeSignal   `json:"near_upgrade_agents"`
}

type AgentOpsSKUTag struct {
	SKUID        uint         `json:"sku_id"`
	ProductTitle jsonmap.JSON `json:"product_title"`
	SpecValues   jsonmap.JSON `json:"spec_values"`
	SKUCode      string       `json:"sku_code"`
	Units        int          `json:"units"`
}

// AgentOpsLedgerRow 代理经营总表行数据（同时保留凭证启停/等级锁定/IP白名单管控所需字段）。
type AgentOpsLedgerRow struct {
	ID                  uint             `json:"id"`
	UserID              uint             `json:"user_id"`
	DisplayName         string           `json:"display_name"`
	Email               string           `json:"email"`
	ApiKey              string           `json:"api_key"`
	Status              string           `json:"status"`
	IsActive            bool             `json:"is_active"`
	IPWhitelist         []string         `json:"ip_whitelist"`
	OverrideAgentTierID *uint            `json:"override_agent_tier_id"`
	ApprovedAt          *time.Time       `json:"approved_at,omitempty"`
	CreatedAt           time.Time        `json:"created_at"`
	LastUsedAt          *time.Time       `json:"last_used_at,omitempty"`
	EffectiveTierID     uint             `json:"effective_tier_id"`
	EffectiveTierName   jsonmap.JSON     `json:"effective_tier_name"`
	IsTierLocked        bool             `json:"is_tier_locked"`
	NextTierName        jsonmap.JSON     `json:"next_tier_name,omitempty"`
	NextTierThreshold   string           `json:"next_tier_threshold,omitempty"`
	ProgressBasis       string           `json:"progress_basis"`
	RemainingToNext     string           `json:"remaining_to_next,omitempty"`
	ProgressPct         int              `json:"progress_pct"`
	WalletBalance       string           `json:"wallet_balance"`
	TotalSpent          string           `json:"total_spent"`
	TotalRecharged      string           `json:"total_recharged"`
	IsLowBalance        bool             `json:"is_low_balance"`
	IsDormant           bool             `json:"is_dormant"`
	WindowOrders        int              `json:"window_orders"`
	WindowRefundOrders  int              `json:"window_refund_orders"`
	WindowNetGMV        string           `json:"window_net_gmv"`
	WindowNetProfit     string           `json:"window_net_profit"`
	WindowMarginPct     string           `json:"window_margin_pct"`
	AllTimeOrders       int              `json:"all_time_orders"`
	AllTimeNetGMV       string           `json:"all_time_net_gmv"`
	Orders7d            int              `json:"orders_7d"`
	LastOrderAt         *time.Time       `json:"last_order_at,omitempty"`
	TopSKUTags          []AgentOpsSKUTag `json:"top_sku_tags"`
}

type AgentOperationsOverview struct {
	KPI     AgentOpsKPI         `json:"kpi"`
	TopSKUs []AgentOpsTopSKU    `json:"top_skus"`
	Signals AgentOpsSignals     `json:"signals"`
	Agents  []AgentOpsLedgerRow `json:"agents"`
}

type AgentOpsDailyPoint struct {
	Date   string `json:"date"`
	Orders int    `json:"orders"`
	NetGMV string `json:"net_gmv"`
}

type AgentOpsSKUBreakdown struct {
	ProductID    uint         `json:"product_id"`
	SKUID        uint         `json:"sku_id"`
	SKUCode      string       `json:"sku_code"`
	ProductTitle jsonmap.JSON `json:"product_title"`
	SpecValues   jsonmap.JSON `json:"spec_values"`
	Orders       int          `json:"orders"`
	Units        int          `json:"units"`
	AvgUnitPrice string       `json:"avg_unit_price"`
	NetGMV       string       `json:"net_gmv"`
	NetProfit    string       `json:"net_profit"`
}

type AgentOpsRecentOrder struct {
	OrderID           uint         `json:"order_id"`
	OrderNo           string       `json:"order_no"`
	DownstreamOrderNo string       `json:"downstream_order_no,omitempty"`
	ProductTitle      jsonmap.JSON `json:"product_title"`
	SpecValues        jsonmap.JSON `json:"spec_values"`
	Quantity          int          `json:"quantity"`
	NetAmount         string       `json:"net_amount"`
	Status            string       `json:"status"`
	CallbackStatus    string       `json:"callback_status"`
	PaidAt            *time.Time   `json:"paid_at,omitempty"`
	CreatedAt         time.Time    `json:"created_at"`
}

type AgentOperationDetail struct {
	Agent        AgentOpsLedgerRow      `json:"agent"`
	Orders30d    int                    `json:"orders_30d"`
	NetGMV30d    string                 `json:"net_gmv_30d"`
	NetProfit30d string                 `json:"net_profit_30d"`
	Trend14d     []AgentOpsDailyPoint   `json:"trend_14d"`
	SKUBreakdown []AgentOpsSKUBreakdown `json:"sku_breakdown"`
	RecentOrders []AgentOpsRecentOrder  `json:"recent_orders"`
}

// TraceBridge 为供货池与订单模块提供代理身份读取与订单全链路穿透聚合能力。
type TraceBridge interface {
	GetAgentBuyerContext(userID, credentialID uint) (*AgentBuyerContext, error)
	ListOrderTraceSummaries(orderIDs []uint, connNames map[uint]string, tiers []supplypooldomain.AgentTier) (map[uint]OrderTraceSummary, error)
	GetOrderTraceBundle(orderID uint, connNames map[uint]string, tiers []supplypooldomain.AgentTier) (*OrderTraceView, error)
	GetAgentOperationsOverview(window string, tiers []supplypooldomain.AgentTier) (*AgentOperationsOverview, error)
	GetAgentOperationDetail(credentialID uint, tiers []supplypooldomain.AgentTier) (*AgentOperationDetail, error)
}
