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
	ListPlans(filter PlanListFilter) ([]supplypooldomain.PoolPlan, int64, error)
	CreatePlanWithInitialLegs(plan *supplypooldomain.PoolPlan, legs []supplypooldomain.PoolLeg) error
	UpdatePlanFields(planID uint, expectedStatus string, updates map[string]interface{}) (bool, error)
	AppendPlanLegs(planID uint, legs []supplypooldomain.PoolLeg, nextSeq int, newCostTotal money.Amount) error

	GetLegByID(id uint) (*supplypooldomain.PoolLeg, error)
	GetLegByDownstreamOrderNo(downstreamOrderNo string) (*supplypooldomain.PoolLeg, error)
	ListLegsByPlanID(planID uint) ([]supplypooldomain.PoolLeg, error)
	ListStalledLegs(status string, updatedBefore time.Time, limit int) ([]supplypooldomain.PoolLeg, error)
	UpdateLegStatus(legID uint, fromStatus, toStatus string, updates map[string]interface{}) (bool, error)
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
	ID                  uint
	TitleJSON           jsonmap.JSON
	FulfillmentType     string
	HasManualFormSchema bool
	IsActive            bool
	PriceAmount         money.Amount
	CostPriceAmount     money.Amount
	SKUs                []LocalSKUView
}

type LocalSKUView struct {
	ID                 uint
	ProductID          uint
	SKUCode            string
	SpecValuesJSON     jsonmap.JSON
	PriceAmount        money.Amount
	CostPriceAmount    money.Amount
	IsActive           bool
	AutoStockAvailable int64
}

// CatalogBridge 提供对本地商品/SKU 价格读取与写回能力（绝不触碰规格名与上下架）。
type CatalogBridge interface {
	GetProductWithSKUs(productID uint) (*LocalProductView, error)
	GetSKUByID(skuID uint) (*LocalSKUView, error)
	CountAvailableCardSecrets(productID, skuID uint) (int64, error)
	CountAvailableCardSecretsBatch(skuIDs []uint) (map[uint]int64, error)
	UpdateSKUPriceAndCost(skuID uint, price, cost money.Amount) error
	RecalcProductMinPrice(productID uint) error
}

// LocalOrderSnapshot 供货池派单所需的本地叶子订单快照。
type LocalOrderSnapshot struct {
	ID                 uint
	ParentID           *uint
	OrderNo            string
	UserID             uint
	Status             string
	Currency           string
	TotalAmount        money.Amount
	RefundedAmount     money.Amount
	ProductID          uint
	SKUID              uint
	Quantity           int
	UnitPrice          money.Amount
	FulfillmentType    string
	ManualFormDataJSON jsonmap.JSON
}

// DeliveryOutcome 表示事务内写入交付单后的通知策略信息。
type DeliveryOutcome struct {
	Delivered      bool
	DurablePayment bool
	NotifyOrderID  uint
	UserID         uint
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

// AlertNotifier 发送缺口挂起或连接异常告警。
type AlertNotifier interface {
	NotifyShortage(plan *supplypooldomain.PoolPlan, reason string)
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

// StockOverlayProvider 为前台/代理端目录提供库存覆盖与下单前预检的窄契约。
type StockOverlayProvider interface {
	ResolveStockForRetail(localSKUIDs []uint) (map[uint]StockSnapshot, error)
	ResolveStockForAgent(localSKUIDs []uint, agentUnitPrices map[uint]decimal.Decimal) (map[uint]StockSnapshot, error)
	HasActivePooledSKU(productID uint) (bool, error)
	CheckOrderEligibility(ctx context.Context, localSKUID uint, quantity int, buyerUnitPrice decimal.Decimal) (pooled bool, err error)
}
