package domain

import (
	"errors"
	"testing"
)

func TestNormalizeManualDeliveryPrefix(t *testing.T) {
	cases := map[string]string{
		" mmc ":  "MMC",
		"mmc5x-": "MMC5X",
		"ob50x":  "OB50X",
		"obg20x": "OBG20X",
		"MMC20X": "MMC20X",
	}
	for raw, want := range cases {
		got, err := NormalizeManualDeliveryPrefix(raw)
		if err != nil {
			t.Fatalf("NormalizeManualDeliveryPrefix(%q): %v", raw, err)
		}
		if got != want {
			t.Fatalf("NormalizeManualDeliveryPrefix(%q) = %q, want %q", raw, got, want)
		}
	}
	for _, bad := range []string{"", "---", "MM C", "TOO-LONG-PREFIX-X"} {
		if _, err := NormalizeManualDeliveryPrefix(bad); err == nil {
			t.Fatalf("expected invalid prefix for %q", bad)
		}
	}
}

func TestRenderManualDeliveryPayload(t *testing.T) {
	known := []string{"MMC", "MMC5X", "MMC20X", "MM5X", "MM20X", "OB50X", "OBG", "OBG5X", "OBG20X"}
	cfg := &ManualDeliverySKUConfig{
		ProductID:       28,
		SKUID:           115,
		Enabled:         true,
		Prefix:          "mmc",
		RechargeURL:     "https://gptplus.185101.xyz/",
		PayloadTemplate: "",
	}

	// 裸卡密自动补前缀
	payload, codes, err := RenderManualDeliveryPayload(cfg, "ABCD-EFGH-IJKL-MNOP", 1, known)
	if err != nil {
		t.Fatalf("render raw code: %v", err)
	}
	if payload != "卡密：MMC-ABCD-EFGH-IJKL-MNOP\n充值网站：https://gptplus.185101.xyz" {
		t.Fatalf("unexpected payload: %q", payload)
	}
	if len(codes) != 1 || codes[0] != "MMC-ABCD-EFGH-IJKL-MNOP" {
		t.Fatalf("unexpected codes: %#v", codes)
	}

	// 已带当前前缀的完整卡密不重复拼接
	payload, _, err = RenderManualDeliveryPayload(cfg, "mmc-3BIO-N3JK-4X1D-2LDP", 1, known)
	if err != nil {
		t.Fatalf("render full code: %v", err)
	}
	if payload != "卡密：MMC-3BIO-N3JK-4X1D-2LDP\n充值网站：https://gptplus.185101.xyz" {
		t.Fatalf("unexpected full-code payload: %q", payload)
	}

	// 多张卡密：组间空行
	payload, _, err = RenderManualDeliveryPayload(cfg, "AAAA-1111\nBBBB-2222\n", 2, known)
	if err != nil {
		t.Fatalf("render multi codes: %v", err)
	}
	want := "卡密：MMC-AAAA-1111\n充值网站：https://gptplus.185101.xyz\n\n卡密：MMC-BBBB-2222\n充值网站：https://gptplus.185101.xyz"
	if payload != want {
		t.Fatalf("unexpected multi payload: %q", payload)
	}

	// 已配置的其他前缀错配拒绝
	if _, _, err = RenderManualDeliveryPayload(cfg, "MM5X-AAAA-1111", 1, known); !errors.Is(err, ErrManualDeliveryPrefixMismatch) {
		t.Fatalf("expected prefix mismatch, got %v", err)
	}

	// 卡密张数与订单数量不一致拒绝
	if _, _, err = RenderManualDeliveryPayload(cfg, "AAAA-1111", 2, known); !errors.Is(err, ErrManualDeliveryQuantityMismatch) {
		t.Fatalf("expected quantity mismatch, got %v", err)
	}
	if _, _, err = RenderManualDeliveryPayload(cfg, "AAAA-1111\nBBBB-2222", 1, known); !errors.Is(err, ErrManualDeliveryQuantityMismatch) {
		t.Fatalf("expected too-many mismatch, got %v", err)
	}
}
