package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	SourceStatusActive   = "active"
	SourceStatusInactive = "inactive"
	SourceStatusDeleted  = "deleted"

	PlanStatusPending            = "pending"
	PlanStatusAwaitingLegs       = "awaiting_legs"
	PlanStatusFulfilled          = "fulfilled"
	PlanStatusShortage           = "shortage"
	PlanStatusPartiallyFulfilled = "partially_fulfilled"
	PlanStatusCanceled           = "canceled"

	LegStatusPending           = "pending"
	LegStatusAccepted          = "accepted"
	LegStatusFulfilled         = "fulfilled"
	LegStatusFailedReallocated = "failed_reallocated"
	LegStatusRejected          = "rejected"
	LegStatusCanceled          = "canceled"
	LegStatusRefunded          = "refunded"

	LegDownstreamOrderPrefix = "SP-"

	RoundingModeNone      = "none"
	RoundingModeCeilTenth = "ceil_tenth"
	RoundingModeCeilInt   = "ceil_int"
)

// PoolSKU 定义本地 SKU 的智能供货池与自定义浮动加价策略。
type PoolSKU struct {
	ID                   uint            `gorm:"primarykey" json:"id"`
	LocalProductID       uint            `gorm:"index;not null" json:"local_product_id"`
	LocalSKUID           uint            `gorm:"column:local_sku_id;uniqueIndex;not null" json:"local_sku_id"`
	Enabled              bool            `gorm:"not null;default:true;index" json:"enabled"`
	PreferLocalAutoStock bool            `gorm:"not null;default:true" json:"prefer_local_auto_stock"`
	PricingEnabled       bool            `gorm:"not null;default:true" json:"pricing_enabled"`
	MarkupPercent        decimal.Decimal `gorm:"type:decimal(10,4);not null;default:0" json:"markup_percent"`
	MarkupFixed          money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"markup_fixed"`
	RoundingMode         string          `gorm:"type:varchar(20);not null;default:'none'" json:"rounding_mode"`
	MinPrice             money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"min_price"`
	MinUnitProfit        money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"min_unit_profit"`
	AgentStockRatio      decimal.Decimal `gorm:"type:decimal(5,2);not null;default:1" json:"agent_stock_ratio"`
	AnchorSourceID       uint            `gorm:"not null;default:0" json:"anchor_source_id"`
	CreatedAt            time.Time       `gorm:"index" json:"created_at"`
	UpdatedAt            time.Time       `gorm:"index" json:"updated_at"`
	DeletedAt            *time.Time      `gorm:"index" json:"-"`

	Sources []PoolSource `gorm:"foreignKey:PoolSKUID" json:"sources,omitempty"`
}

func (PoolSKU) TableName() string {
	return "supply_pool_skus"
}

// PoolSource 表示挂在某个本地 SKU 供货池下的一个候选上游货源。
type PoolSource struct {
	ID                      uint         `gorm:"primarykey" json:"id"`
	PoolSKUID               uint         `gorm:"column:pool_sku_id;index;not null" json:"pool_sku_id"`
	LocalSKUID              uint         `gorm:"column:local_sku_id;index;not null" json:"local_sku_id"`
	ConnectionID            uint         `gorm:"index;not null" json:"connection_id"`
	UpstreamProductID       uint         `gorm:"not null" json:"upstream_product_id"`
	UpstreamSKUID           uint         `gorm:"column:upstream_sku_id;not null" json:"upstream_sku_id"`
	UpstreamTitleSnapshot   string       `gorm:"type:varchar(255);not null;default:''" json:"upstream_title_snapshot"`
	UpstreamFulfillmentType string       `gorm:"type:varchar(20);not null;default:'auto'" json:"upstream_fulfillment_type"`
	Tier                    int          `gorm:"not null;default:1" json:"tier"`
	Enabled                 bool         `gorm:"not null;default:true" json:"enabled"`
	UpstreamPrice           money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"upstream_price"`
	EffectiveCost           money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"effective_cost"`
	UpstreamStock           int          `gorm:"not null;default:0" json:"upstream_stock"`
	UpstreamStatus          string       `gorm:"type:varchar(20);not null;default:'active'" json:"upstream_status"`
	CircuitUntil            *time.Time   `json:"circuit_until,omitempty"`
	LastError               string       `gorm:"type:varchar(500);default:''" json:"last_error,omitempty"`
	StockSyncedAt           *time.Time   `json:"stock_synced_at,omitempty"`
	CreatedAt               time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt               time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt               *time.Time   `gorm:"index" json:"-"`
}

func (PoolSource) TableName() string {
	return "supply_pool_sources"
}

// PoolPlan 表示一笔本地叶子订单的跨源寻源与拼装总计划。
type PoolPlan struct {
	ID                   uint         `gorm:"primarykey" json:"id"`
	LocalOrderID         uint         `gorm:"uniqueIndex;not null" json:"local_order_id"`
	LocalOrderNo         string       `gorm:"type:varchar(64);index;not null" json:"local_order_no"`
	LocalProductID       uint         `gorm:"index;not null" json:"local_product_id"`
	LocalSKUID           uint         `gorm:"column:local_sku_id;index;not null" json:"local_sku_id"`
	TotalQuantity        int          `gorm:"not null" json:"total_quantity"`
	FulfilledQuantity    int          `gorm:"not null;default:0" json:"fulfilled_quantity"`
	LocalSellTotal       money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"local_sell_total"`
	MinProfitTotal       money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"min_profit_total"`
	ActualCostTotal      money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"actual_cost_total"`
	LocalAutoPayload     string       `gorm:"type:text" json:"local_auto_payload,omitempty"`
	LocalAutoQuantity    int          `gorm:"not null;default:0" json:"local_auto_quantity"`
	ManualAppendPayload  string       `gorm:"type:text" json:"manual_append_payload,omitempty"`
	ManualAppendQuantity int          `gorm:"not null;default:0" json:"manual_append_quantity"`
	Status               string       `gorm:"type:varchar(24);index;not null;default:'pending'" json:"status"`
	ShortageReason       string       `gorm:"type:text" json:"shortage_reason,omitempty"`
	DecisionSnapshotJSON string       `gorm:"type:text" json:"decision_snapshot_json,omitempty"`
	NextLegSeq           int          `gorm:"not null;default:0" json:"next_leg_seq"`
	CreatedAt            time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt            time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt            *time.Time   `gorm:"index" json:"-"`

	Legs []PoolLeg `gorm:"foreignKey:PlanID" json:"legs,omitempty"`
}

func (PoolPlan) TableName() string {
	return "supply_pool_plans"
}

// PoolLeg 表示向单一上游发起的一个采购分片。
type PoolLeg struct {
	ID                uint         `gorm:"primarykey" json:"id"`
	PlanID            uint         `gorm:"index;not null" json:"plan_id"`
	SourceID          uint         `gorm:"index;not null" json:"source_id"`
	ConnectionID      uint         `gorm:"index;not null" json:"connection_id"`
	UpstreamProductID uint         `gorm:"not null;default:0" json:"upstream_product_id"`
	UpstreamSKUID     uint         `gorm:"column:upstream_sku_id;not null" json:"upstream_sku_id"`
	Quantity          int          `gorm:"not null" json:"quantity"`
	ExpectedUnitCost  money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"expected_unit_cost"`
	DownstreamOrderNo string       `gorm:"type:varchar(64);uniqueIndex;not null" json:"downstream_order_no"`
	TraceID           string       `gorm:"type:varchar(64);index" json:"trace_id"`
	UpstreamOrderID   uint         `gorm:"not null;default:0" json:"upstream_order_id"`
	UpstreamOrderNo   string       `gorm:"type:varchar(64);index" json:"upstream_order_no,omitempty"`
	UpstreamAmount    money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"upstream_amount"`
	UpstreamCurrency  string       `gorm:"type:varchar(10);default:''" json:"upstream_currency,omitempty"`
	Status            string       `gorm:"type:varchar(24);index;not null;default:'pending'" json:"status"`
	Payload           string       `gorm:"type:text" json:"payload,omitempty"`
	ErrorMessage      string       `gorm:"type:text" json:"error_message,omitempty"`
	RetryCount        int          `gorm:"not null;default:0" json:"retry_count"`
	NextRetryAt       *time.Time   `gorm:"index" json:"next_retry_at,omitempty"`
	CreatedAt         time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt         time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt         *time.Time   `gorm:"index" json:"-"`
}

func (PoolLeg) TableName() string {
	return "supply_pool_legs"
}

// BuildLegDownstreamOrderNo 生成传递给上游的唯一幂等单号。
func BuildLegDownstreamOrderNo(localOrderNo string, seq int) string {
	base := strings.TrimSpace(localOrderNo)
	if len(base) > 48 {
		base = base[:48]
	}
	return fmt.Sprintf("%s%s-L%d", LegDownstreamOrderPrefix, base, seq)
}

// IsSupplyPoolDownstreamOrderNo 判断回调中的下游订单号是否归属供货池分片。
func IsSupplyPoolDownstreamOrderNo(downstreamOrderNo string) bool {
	return strings.HasPrefix(strings.TrimSpace(downstreamOrderNo), LegDownstreamOrderPrefix)
}

// IsInternalWarehouseBridgeEmail 识别同宿主机双商城共享主仓的内部桥接服务账号（internal-sync-*@system.local）。
// 该保留域账号仅允许超级管理员在内网创建并绑定容器内网连接，不计入外部代理流水，并允许跨站拉取未向外部代理开放的 auto 规格（如含普票规格）。
func IsInternalWarehouseBridgeEmail(email string) bool {
	norm := strings.ToLower(strings.TrimSpace(email))
	return strings.HasPrefix(norm, "internal-sync-") && strings.HasSuffix(norm, "@system.local")
}

// ResolveInternalWarehouseTransferPrice 计算内部共享主仓划拨单价：优先按主仓规格基准成本平价划拨，零成本规格使用 0.01 名义凭证价。
func ResolveInternalWarehouseTransferPrice(costPrice decimal.Decimal) decimal.Decimal {
	if costPrice.IsPositive() {
		return costPrice.Round(2)
	}
	return decimal.RequireFromString("0.01")
}

// MergePayloads 将本地尾货、多个上游分片及人工补录的卡密按行清洗并合并为单一交付载荷。
func MergePayloads(segments ...string) (merged string, lineCount int) {
	var lines []string
	for _, seg := range segments {
		normalized := strings.ReplaceAll(seg, "\r\n", "\n")
		for _, line := range strings.Split(normalized, "\n") {
			trimmed := strings.TrimRight(line, " \t\r")
			if strings.TrimSpace(trimmed) == "" {
				continue
			}
			lines = append(lines, trimmed)
		}
	}
	return strings.Join(lines, "\n"), len(lines)
}
