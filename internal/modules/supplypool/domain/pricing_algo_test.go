package domain

import (
	"testing"
	"time"

	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

func TestCalculateFormulaPrice(t *testing.T) {
	tests := []struct {
		name     string
		cost     string
		pct      string
		fixed    string
		minPrice string
		round    string
		want     string
	}{
		{"percent_only_none", "4.50", "208.89", "0", "0", RoundingModeNone, "13.90"},
		{"fixed_only_high_ticket", "42.50", "0", "15.00", "0", RoundingModeNone, "57.50"},
		{"combined_ceil_int", "3.58", "150", "1.20", "0", RoundingModeCeilInt, "11.00"},
		{"combined_ceil_tenth", "3.58", "100", "0.05", "0", RoundingModeCeilTenth, "7.30"},
		{"min_price_guard", "0.01", "100", "0", "9.90", RoundingModeNone, "9.90"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateFormulaPrice(
				decimal.RequireFromString(tc.cost),
				decimal.RequireFromString(tc.pct),
				decimal.RequireFromString(tc.fixed),
				decimal.RequireFromString(tc.minPrice),
				tc.round,
			)
			if got.StringFixed(2) != tc.want {
				t.Fatalf("got %s, want %s", got.StringFixed(2), tc.want)
			}
		})
	}
}

func TestTierPriorityPreventsLowQualitySourceHijack(t *testing.T) {
	now := time.Now()
	sources := []PoolSource{
		// Tier 2 低价劣质源（¥2.50）
		{ID: 1, Tier: 2, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.RequireFromString("2.50")), UpstreamStock: 500},
		// Tier 1 优质源 B（¥4.80）
		{ID: 2, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.RequireFromString("4.80")), UpstreamStock: 70},
		// Tier 1 优质源 A（¥4.20）
		{ID: 3, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.RequireFromString("4.20")), UpstreamStock: 50},
	}

	anchor := SelectAnchorSource(sources, now)
	if anchor == nil || anchor.ID != 3 {
		t.Fatalf("expected Tier 1 cheapest source #3, got %+v", anchor)
	}

	// Tier 1 全部缺货后才降级到 Tier 2 兜底源
	sources[1].UpstreamStock = 0
	sources[2].UpstreamStock = 0
	fallback := SelectAnchorSource(sources, now)
	if fallback == nil || fallback.ID != 1 {
		t.Fatalf("expected Tier 2 fallback source #1 when Tier 1 empty, got %+v", fallback)
	}
}

func TestAllocateWaterFillingLegs_100UnitsPicksA50AndB50NotExpensiveC(t *testing.T) {
	now := time.Now()
	sources := []PoolSource{
		{ID: 10, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.NewFromInt(8)), UpstreamStock: 150}, // C: 最贵 150 个
		{ID: 11, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.NewFromInt(4)), UpstreamStock: 50},  // A: 最便宜 50 个
		{ID: 12, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.NewFromInt(5)), UpstreamStock: 70},  // B: 次便宜 70 个
	}

	// 代理实付 ¥600 买 100 个，A(50*4=200) + B(50*5=250) = 总成本 ¥450 <= ¥600，绝不碰 C
	legs, totalQty, totalCost := AllocateWaterFillingLegs(100, decimal.NewFromInt(600), sources, nil, now)
	if totalQty != 100 {
		t.Fatalf("expected allocated 100, got %d", totalQty)
	}
	if !totalCost.Equal(decimal.NewFromInt(450)) {
		t.Fatalf("expected total cost 450, got %s", totalCost.String())
	}
	if len(legs) != 2 || legs[0].Source.ID != 11 || legs[0].Quantity != 50 || legs[1].Source.ID != 12 || legs[1].Quantity != 50 {
		t.Fatalf("unexpected split legs: %+v", legs)
	}
}

func TestComputeVisibleStock_FiltersUnprofitableSourcesForVIPAgent(t *testing.T) {
	now := time.Now()
	policy := PoolSKU{
		Enabled:              true,
		PreferLocalAutoStock: true,
		MinUnitProfit:        money.FromDecimal(decimal.Zero),
		AgentStockRatio:      decimal.NewFromInt(1),
	}
	sources := []PoolSource{
		{ID: 1, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.NewFromInt(4)), UpstreamStock: 50},
		{ID: 2, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.NewFromInt(5)), UpstreamStock: 70},
		{ID: 3, Tier: 1, Enabled: true, UpstreamStatus: SourceStatusActive, EffectiveCost: money.FromDecimal(decimal.NewFromInt(8)), UpstreamStock: 150},
	}

	// 普通代理拿货价 ¥9.00：三家全部盈利 -> 50 + 70 + 150 = 270
	unlimited, normalStock := ComputeVisibleStock(policy, sources, 0, decimal.NewFromInt(9), true, now)
	if unlimited || normalStock != 270 {
		t.Fatalf("normal agent want 270, got unlimited=%v stock=%d", unlimited, normalStock)
	}

	// VIP 代理专属拿货价 ¥6.50：C(¥8) 亏损被自动剔除 -> 仅暴露 50 + 70 = 120
	unlimited, vipStock := ComputeVisibleStock(policy, sources, 0, decimal.RequireFromString("6.50"), true, now)
	if unlimited || vipStock != 120 {
		t.Fatalf("vip agent want 120, got unlimited=%v stock=%d", unlimited, vipStock)
	}
}
