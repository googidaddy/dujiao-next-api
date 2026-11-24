package domain

import (
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var (
	hundred  = decimal.NewFromInt(100)
	pointOne = decimal.NewFromFloat(0.1)
)

// LegAllocation 表示水桶贪心拆单算出的单个候选源分配结果。
type LegAllocation struct {
	Source            PoolSource
	Quantity          int
	ExpectedUnitCost  decimal.Decimal
	ExpectedTotalCost decimal.Decimal
}

// NormalizeTier 归一化候选货源优先级档位（最小为 1，越小优先级越高）。
func NormalizeTier(tier int) int {
	if tier <= 0 {
		return 1
	}
	if tier > 10 {
		return 10
	}
	return tier
}

// NormalizeRoundingMode 归一化取整模式。
func NormalizeRoundingMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case RoundingModeCeilInt:
		return RoundingModeCeilInt
	case RoundingModeCeilTenth:
		return RoundingModeCeilTenth
	default:
		return RoundingModeNone
	}
}

// ConvertUpstreamCost 计算折算到本地币种的单位成本（汇率 <= 0 视为 1）。
func ConvertUpstreamCost(upstreamPrice, exchangeRate decimal.Decimal) decimal.Decimal {
	if exchangeRate.LessThanOrEqual(decimal.Zero) {
		exchangeRate = decimal.NewFromInt(1)
	}
	if upstreamPrice.IsNegative() {
		return decimal.Zero
	}
	return upstreamPrice.Mul(exchangeRate).Round(2)
}

// CalculateFormulaPrice 按单 SKU 自定义公式计算本地挂牌零售价。
// 公式：max(minPrice, Round(anchorCost * (1 + markupPercent/100) + markupFixed, roundingMode))
func CalculateFormulaPrice(anchorCost, markupPercent, markupFixed, minPrice decimal.Decimal, roundingMode string) decimal.Decimal {
	if anchorCost.IsNegative() {
		anchorCost = decimal.Zero
	}
	multiplier := decimal.NewFromInt(1).Add(markupPercent.Div(hundred))
	if multiplier.IsNegative() {
		multiplier = decimal.Zero
	}
	raw := anchorCost.Mul(multiplier).Add(markupFixed)
	if raw.IsNegative() {
		raw = decimal.Zero
	}

	var rounded decimal.Decimal
	switch NormalizeRoundingMode(roundingMode) {
	case RoundingModeCeilInt:
		if raw.Equal(raw.Floor()) {
			rounded = raw
		} else {
			rounded = raw.Ceil()
		}
	case RoundingModeCeilTenth:
		scaled := raw.Div(pointOne)
		if scaled.Equal(scaled.Floor()) {
			rounded = raw.Round(1)
		} else {
			rounded = scaled.Ceil().Mul(pointOne).Round(2)
		}
	default:
		rounded = raw.Round(2)
	}

	if minPrice.IsPositive() && rounded.LessThan(minPrice) {
		return minPrice.Round(2)
	}
	return rounded.Round(2)
}

// IsSourceHealthy 判断候选货源当前是否处于启用、上架且未熔断状态。
func IsSourceHealthy(source PoolSource, now time.Time) bool {
	if !source.Enabled {
		return false
	}
	if strings.TrimSpace(source.UpstreamStatus) != SourceStatusActive {
		return false
	}
	if source.CircuitUntil != nil && source.CircuitUntil.After(now) {
		return false
	}
	return true
}

// SortCandidateSources 过滤当前有货的健康候选源，并严格按 (Tier ASC, EffectiveCost ASC, 库存深度 DESC, ID ASC) 排序。
// 之所以先排 Tier 再排价格，是为了杜绝低价劣质源在优质源有货时抢单。
func SortCandidateSources(sources []PoolSource, now time.Time) []PoolSource {
	candidates := make([]PoolSource, 0, len(sources))
	for _, s := range sources {
		if !IsSourceHealthy(s, now) || s.UpstreamStock == 0 {
			continue
		}
		s.Tier = NormalizeTier(s.Tier)
		candidates = append(candidates, s)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.Tier != b.Tier {
			return a.Tier < b.Tier
		}
		if !a.EffectiveCost.Decimal.Equal(b.EffectiveCost.Decimal) {
			return a.EffectiveCost.Decimal.LessThan(b.EffectiveCost.Decimal)
		}
		aUnlimited := a.UpstreamStock < 0
		bUnlimited := b.UpstreamStock < 0
		if aUnlimited != bUnlimited {
			return aUnlimited
		}
		if a.UpstreamStock != b.UpstreamStock {
			return a.UpstreamStock > b.UpstreamStock
		}
		return a.ID < b.ID
	})
	return candidates
}

// SelectAnchorSource 选出用于计算本地挂牌价的锚定货源（当前有货的最高优最低成本源）。
func SelectAnchorSource(sources []PoolSource, now time.Time) *PoolSource {
	sorted := SortCandidateSources(sources, now)
	if len(sorted) == 0 {
		return nil
	}
	anchor := sorted[0]
	return &anchor
}

// ComputeVisibleStock 根据买方实际结算单价动态计算可盈利展示库存。
// 对下游 VIP 低价代理，自动剔除成本高于其拿货价（扣除单件保底毛利后）的高价上游仓，防止大单打穿亏损。
func ComputeVisibleStock(
	policy PoolSKU,
	sources []PoolSource,
	localAutoCount int64,
	buyerUnitPrice decimal.Decimal,
	forAgent bool,
	now time.Time,
) (unlimited bool, stock int64) {
	if !policy.Enabled {
		return false, 0
	}
	var base int64
	if policy.PreferLocalAutoStock && localAutoCount > 0 {
		base = localAutoCount
	}

	var upstreamSum int64
	enforceProfit := buyerUnitPrice.IsPositive()
	minProfit := policy.MinUnitProfit.Decimal
	if minProfit.IsNegative() {
		minProfit = decimal.Zero
	}

	for _, s := range sources {
		if !IsSourceHealthy(s, now) || s.UpstreamStock == 0 {
			continue
		}
		if enforceProfit && s.EffectiveCost.Decimal.Add(minProfit).GreaterThan(buyerUnitPrice) {
			continue
		}
		if s.UpstreamStock < 0 {
			return true, -1
		}
		upstreamSum += int64(s.UpstreamStock)
	}

	if forAgent && upstreamSum > 0 {
		ratio := policy.AgentStockRatio
		if ratio.LessThanOrEqual(decimal.Zero) || ratio.GreaterThan(decimal.NewFromInt(1)) {
			ratio = decimal.NewFromInt(1)
		}
		scaled := decimal.NewFromInt(upstreamSum).Mul(ratio).Floor().IntPart()
		if scaled <= 0 {
			scaled = 1
		}
		upstreamSum = scaled
	}

	return false, base + upstreamSum
}

// AllocateWaterFillingLegs 执行水桶贪心注水拆单与整单毛利守卫预算裁剪。
// remainingBudget = 订单实收总额 - 整单保底毛利 - 已发生分片成本。
func AllocateWaterFillingLegs(
	needQty int,
	remainingBudget decimal.Decimal,
	sources []PoolSource,
	excludeSourceIDs map[uint]bool,
	now time.Time,
) (allocations []LegAllocation, allocatedQty int, allocatedCost decimal.Decimal) {
	if needQty <= 0 {
		return nil, 0, decimal.Zero
	}
	sorted := SortCandidateSources(sources, now)
	rem := needQty
	budget := remainingBudget

	for _, s := range sorted {
		if rem <= 0 {
			break
		}
		if excludeSourceIDs != nil && excludeSourceIDs[s.ID] {
			continue
		}
		avail := s.UpstreamStock
		if avail < 0 || avail > rem {
			avail = rem
		}
		if avail <= 0 {
			continue
		}

		unitCost := s.EffectiveCost.Decimal
		if unitCost.IsNegative() {
			unitCost = decimal.Zero
		}

		take := avail
		if unitCost.IsPositive() {
			if budget.LessThan(unitCost) {
				// 当前源单价高于剩余可承受预算，跳过继续看后续候选源（例如次级兜底源单价可能更低）
				continue
			}
			maxAffordable := int(budget.Div(unitCost).Floor().IntPart())
			if maxAffordable < take {
				take = maxAffordable
			}
		}
		if take <= 0 {
			continue
		}

		legCost := unitCost.Mul(decimal.NewFromInt(int64(take))).Round(2)
		allocations = append(allocations, LegAllocation{
			Source:            s,
			Quantity:          take,
			ExpectedUnitCost:  unitCost,
			ExpectedTotalCost: legCost,
		})
		rem -= take
		budget = budget.Sub(legCost)
		allocatedQty += take
		allocatedCost = allocatedCost.Add(legCost)
	}

	return allocations, allocatedQty, allocatedCost
}
