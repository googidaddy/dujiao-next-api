package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAgentExtensionNormalizersAndCostFloor(t *testing.T) {
	if NormalizeAgentStockPolicy("show_strict_cap") != AgentStockPolicyShowStrictCap {
		t.Fatal("expected show_strict_cap")
	}
	if NormalizeAgentStockPolicy("unknown") != AgentStockPolicyHideAllowBackorder {
		t.Fatal("expected default hide_allow_backorder")
	}

	if url := NormalizeRedemptionURL("https://plus.185101.xyz/redeem/"); url != "https://plus.185101.xyz/redeem" {
		t.Fatalf("unexpected normalized url: %s", url)
	}
	if url := NormalizeRedemptionURL("none"); url != NoRedemptionURLSentinel {
		t.Fatalf("expected none sentinel preserved, got %s", url)
	}
	if url := ResolveNeutralRedemptionURL("none", "https://plus.185101.xyz/"); url != "" {
		t.Fatalf("expected none sentinel to suppress redemption url, got %s", url)
	}
	if url := ResolveNeutralRedemptionURL("javascript:alert(1)", "https://plus.185101.xyz/"); url != "https://plus.185101.xyz" {
		t.Fatalf("expected unsafe scheme rejected to fallback, got %s", url)
	}

	if !IsBelowCostFloor(decimal.RequireFromString("115.00"), decimal.RequireFromString("118.50")) {
		t.Fatal("expected 115.00 < 118.50 to trigger cost floor")
	}
	if IsBelowCostFloor(decimal.RequireFromString("118.50"), decimal.RequireFromString("118.50")) {
		t.Fatal("expected equal to cost not to trigger cost floor")
	}

	codes := ExtractPureCardCodes(
		"ZS111111  激活网址: https://plus.185101.xyz\n" +
			"卡密：MM-123456 充值网站：https://gptplus.185101.xyz\n" +
			"卡密: OB-998877 充值网站: https://plus.185101.xyz\n" +
			"GMPLUS-7788 | https://gptpro.185101.xyz\n" +
			"apple@icloud.com---Pass123---New York---Software Engineer---John Doe---1995-05-01\n\n" +
			"ZS222222\n",
	)
	if len(codes) != 6 ||
		codes[0] != "ZS111111" ||
		codes[1] != "MM-123456" ||
		codes[2] != "OB-998877" ||
		codes[3] != "GMPLUS-7788" ||
		codes[4] != "apple@icloud.com---Pass123---New York---Software Engineer---John Doe---1995-05-01" ||
		codes[5] != "ZS222222" {
		t.Fatalf("unexpected extracted pure card codes: %#v", codes)
	}
}
