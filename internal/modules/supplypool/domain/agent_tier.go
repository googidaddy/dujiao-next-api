package domain

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	AgentPricingModeFixed      = "fixed"
	AgentPricingModeCostMarkup = "cost_markup"

	AgentPriceSourceUserExclusive = "user_exclusive"
	AgentPriceSourceTierSKU       = "agent_tier_sku"
	AgentPriceSourceTierDiscount  = "agent_tier_discount"
	AgentPriceSourceRetail        = "retail"
)

// AgentTier 定义与站内零售会员等级完全物理隔离的 API 代理阶梯等级。
type AgentTier struct {
	ID                  uint            `gorm:"primarykey" json:"id"`
	NameJSON            jsonmap.JSON    `gorm:"column:name_json;type:json;not null" json:"name"`
	Slug                string          `gorm:"type:varchar(64);uniqueIndex;not null" json:"slug"`
	SortOrder           int             `gorm:"not null;default:10;index" json:"sort_order"`
	SpendThreshold      money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"spend_threshold"`
	RechargeThreshold   money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"recharge_threshold"`
	DefaultDiscountRate decimal.Decimal `gorm:"type:decimal(6,2);not null;default:100" json:"default_discount_rate"`
	IsActive            bool            `gorm:"not null;default:true;index" json:"is_active"`
	CreatedAt           time.Time       `gorm:"index" json:"created_at"`
	UpdatedAt           time.Time       `gorm:"index" json:"updated_at"`
	DeletedAt           *time.Time      `gorm:"index" json:"-"`
}

func (AgentTier) TableName() string {
	return "agent_tiers"
}

// AgentTierPrice 定义某代理阶梯在特定本地 SKU 上的专属拿货价规则（固定价或随成本动态浮动）。
type AgentTierPrice struct {
	ID            uint            `gorm:"primarykey" json:"id"`
	AgentTierID   uint            `gorm:"not null;uniqueIndex:idx_agent_tier_sku,priority:1;index" json:"agent_tier_id"`
	ProductID     uint            `gorm:"not null;index" json:"product_id"`
	SKUID         uint            `gorm:"column:sku_id;not null;uniqueIndex:idx_agent_tier_sku,priority:2;index" json:"sku_id"`
	PricingMode   string          `gorm:"type:varchar(24);not null;default:'fixed'" json:"pricing_mode"`
	FixedPrice    money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"fixed_price"`
	MarkupPercent decimal.Decimal `gorm:"type:decimal(10,4);not null;default:0" json:"markup_percent"`
	MarkupFixed   money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"markup_fixed"`
	RoundingMode  string          `gorm:"type:varchar(20);not null;default:'none'" json:"rounding_mode"`
	MinPrice      money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"min_price"`
	ComputedPrice money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"computed_price"`
	CreatedAt     time.Time       `gorm:"index" json:"created_at"`
	UpdatedAt     time.Time       `gorm:"index" json:"updated_at"`
}

func (AgentTierPrice) TableName() string {
	return "agent_tier_prices"
}

func DefaultNoDiscountRate() decimal.Decimal {
	return decimal.NewFromInt(100)
}

func MustTierThresholds(spend, recharge string) (money.Amount, money.Amount) {
	s, _ := decimal.NewFromString(spend)
	r, _ := decimal.NewFromString(recharge)
	return money.FromDecimal(s.Round(2)), money.FromDecimal(r.Round(2))
}

func NormalizeAgentPricingMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case AgentPricingModeCostMarkup:
		return AgentPricingModeCostMarkup
	default:
		return AgentPricingModeFixed
	}
}

// CalculateAgentTierComputedPrice 根据定价模式与当前基准成本（供货池最优锚定成本优先，否则本地 SKU 成本）计算实时拿货价。
func CalculateAgentTierComputedPrice(
	mode string,
	fixedPrice decimal.Decimal,
	baseCost decimal.Decimal,
	markupPct decimal.Decimal,
	markupFixed decimal.Decimal,
	minPrice decimal.Decimal,
	roundingMode string,
) decimal.Decimal {
	if NormalizeAgentPricingMode(mode) == AgentPricingModeCostMarkup {
		if baseCost.LessThanOrEqual(decimal.Zero) {
			if minPrice.IsPositive() {
				return minPrice.Round(2)
			}
			return decimal.Zero
		}
		return CalculateFormulaPrice(baseCost, markupPct, markupFixed, minPrice, roundingMode)
	}
	if fixedPrice.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	return fixedPrice.Round(2)
}

// MatchHighestAgentTier 为认证代理匹配当前生效的代理阶梯：
// 1. 若管理员设置了 overrideTierID 且该等级存在并启用，直接命中；
// 2. 否则在所有启用等级中，筛选满足（累计消费 >= SpendThreshold 或 累计充值 >= RechargeThreshold）的等级，取 SortOrder 最大者。
func MatchHighestAgentTier(
	tiers []AgentTier,
	totalSpent decimal.Decimal,
	totalRecharged decimal.Decimal,
	overrideTierID *uint,
) *AgentTier {
	if len(tiers) == 0 {
		return nil
	}
	if overrideTierID != nil && *overrideTierID > 0 {
		for i := range tiers {
			if tiers[i].ID == *overrideTierID && tiers[i].IsActive {
				matched := tiers[i]
				return &matched
			}
		}
	}

	sorted := make([]AgentTier, 0, len(tiers))
	for _, t := range tiers {
		if t.IsActive {
			sorted = append(sorted, t)
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].SortOrder != sorted[j].SortOrder {
			return sorted[i].SortOrder > sorted[j].SortOrder
		}
		return sorted[i].ID > sorted[j].ID
	})

	for i := range sorted {
		t := &sorted[i]
		spendReq := t.SpendThreshold.Decimal
		rechargeReq := t.RechargeThreshold.Decimal
		// 双 0 表示无门槛兜底入门代理档
		if spendReq.LessThanOrEqual(decimal.Zero) && rechargeReq.LessThanOrEqual(decimal.Zero) {
			matched := *t
			return &matched
		}
		if spendReq.IsPositive() && totalSpent.GreaterThanOrEqual(spendReq) {
			matched := *t
			return &matched
		}
		if rechargeReq.IsPositive() && totalRecharged.GreaterThanOrEqual(rechargeReq) {
			matched := *t
			return &matched
		}
	}
	return nil
}

// ResolveAgentUnitPrice 计算 API 代理最终结算单价（严格与站内零售会员体系隔离）：
// 优先级：用户专属一口价（若更低） > 代理等级 SKU 矩阵价 > 代理等级默认折扣率 > 零售基准价。
// 注意：若代理等级 SKU 矩阵配置了高于原零售价的动态成本加成价（例如上游突涨而零售价尚未调），不高于原零售价时采用代理价，避免代理买得比零售还贵。
func ResolveAgentUnitPrice(
	baseRetailPrice decimal.Decimal,
	tier *AgentTier,
	tierPrice *AgentTierPrice,
	userExclusivePrice decimal.Decimal,
	hasUserExclusive bool,
) (unitPrice decimal.Decimal, hit bool, source string) {
	best := baseRetailPrice.Round(2)
	source = AgentPriceSourceRetail

	if tier != nil && tier.IsActive {
		if tierPrice != nil && tierPrice.ComputedPrice.Decimal.IsPositive() {
			tp := tierPrice.ComputedPrice.Decimal.Round(2)
			if tp.LessThan(best) {
				best = tp
				hit = true
				source = AgentPriceSourceTierSKU
			}
		} else {
			rate := tier.DefaultDiscountRate
			if rate.IsPositive() && rate.LessThan(decimal.NewFromInt(100)) {
				dp := baseRetailPrice.Mul(rate).Div(decimal.NewFromInt(100)).Round(2)
				if dp.IsPositive() && dp.LessThan(best) {
					best = dp
					hit = true
					source = AgentPriceSourceTierDiscount
				}
			}
		}
	}

	if hasUserExclusive && userExclusivePrice.IsPositive() && userExclusivePrice.Round(2).LessThan(best) {
		best = userExclusivePrice.Round(2)
		hit = true
		source = AgentPriceSourceUserExclusive
	}

	return best, hit, source
}

// DecisionCandidateLog 记录派单竞标瞬间单个候选源的评估结果。
type DecisionCandidateLog struct {
	SourceID       uint   `json:"source_id"`
	ConnectionID   uint   `json:"connection_id"`
	ConnectionName string `json:"connection_name,omitempty"`
	Title          string `json:"title"`
	Tier           int    `json:"tier"`
	EffectiveCost  string `json:"effective_cost"`
	UpstreamStock  int    `json:"upstream_stock"`
	SelectedQty    int    `json:"selected_qty"`
	Decision       string `json:"decision"`
}

// DecisionSnapshot 记录供货池派单选源与拆单的完整决策快照，便于后台订单详情审计回溯。
type DecisionSnapshot struct {
	DecidedAt         string                 `json:"decided_at"`
	TotalQuantity     int                    `json:"total_quantity"`
	LocalAutoConsumed int                    `json:"local_auto_consumed"`
	RemainingNeeded   int                    `json:"remaining_needed"`
	SellTotal         string                 `json:"sell_total"`
	MinProfitTotal    string                 `json:"min_profit_total"`
	CostBudget        string                 `json:"cost_budget"`
	AllocatedQty      int                    `json:"allocated_qty"`
	AllocatedCost     string                 `json:"allocated_cost"`
	Candidates        []DecisionCandidateLog `json:"candidates"`
}

// BuildDecisionSnapshotJSON 构建供货池竞标选源快照 JSON 字符串。
func BuildDecisionSnapshotJSON(
	totalQty int,
	localConsumed int,
	sellTotal decimal.Decimal,
	minProfitTotal decimal.Decimal,
	sources []PoolSource,
	allocs []LegAllocation,
	allocQty int,
	allocCost decimal.Decimal,
	connNames map[uint]string,
	now time.Time,
) string {
	remNeed := totalQty - localConsumed
	if remNeed < 0 {
		remNeed = 0
	}
	budget := sellTotal.Sub(minProfitTotal)
	selectedBySource := make(map[uint]int, len(allocs))
	for _, a := range allocs {
		selectedBySource[a.Source.ID] += a.Quantity
	}

	ordered := make([]PoolSource, len(sources))
	copy(ordered, sources)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Tier != ordered[j].Tier {
			return ordered[i].Tier < ordered[j].Tier
		}
		if !ordered[i].EffectiveCost.Decimal.Equal(ordered[j].EffectiveCost.Decimal) {
			return ordered[i].EffectiveCost.Decimal.LessThan(ordered[j].EffectiveCost.Decimal)
		}
		return ordered[i].ID < ordered[j].ID
	})

	entries := make([]DecisionCandidateLog, 0, len(ordered))
	for _, s := range ordered {
		picked := selectedBySource[s.ID]
		decision := "selected"
		if picked == 0 {
			switch {
			case remNeed == 0:
				decision = "local_stock_covered"
			case !s.Enabled || s.UpstreamStatus != SourceStatusActive:
				decision = "disabled_or_inactive"
			case s.UpstreamFulfillmentType != "auto":
				decision = "non_auto_skipped"
			case s.CircuitUntil != nil && s.CircuitUntil.After(now):
				decision = "circuit_open"
			case s.UpstreamStock == 0:
				decision = "out_of_stock"
			case allocQty >= remNeed:
				decision = "lower_priority_standby"
			default:
				decision = "cost_exceeds_budget"
			}
		}
		entries = append(entries, DecisionCandidateLog{
			SourceID:       s.ID,
			ConnectionID:   s.ConnectionID,
			ConnectionName: connNames[s.ConnectionID],
			Title:          s.UpstreamTitleSnapshot,
			Tier:           s.Tier,
			EffectiveCost:  s.EffectiveCost.StringFixed(2),
			UpstreamStock:  s.UpstreamStock,
			SelectedQty:    picked,
			Decision:       decision,
		})
	}

	snap := DecisionSnapshot{
		DecidedAt:         now.UTC().Format(time.RFC3339),
		TotalQuantity:     totalQty,
		LocalAutoConsumed: localConsumed,
		RemainingNeeded:   remNeed,
		SellTotal:         sellTotal.StringFixed(2),
		MinProfitTotal:    minProfitTotal.StringFixed(2),
		CostBudget:        budget.StringFixed(2),
		AllocatedQty:      allocQty,
		AllocatedCost:     allocCost.StringFixed(2),
		Candidates:        entries,
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return ""
	}
	return string(raw)
}
