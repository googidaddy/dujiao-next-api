package domain

import (
	"strings"
	"testing"
)

const testAppleIDRulesJSON = `[
  {
    "segment_count": 6,
    "first_anchor": "email",
    "last_anchor": "date",
    "template": "账号：$1\n密码：$2\n密保（朋友/工作/家人）：$3 / $4 / $5\n出生日期：$6"
  },
  {
    "segment_count": 4,
    "first_anchor": "email",
    "last_anchor": "date",
    "forbid_url_in": [3],
    "template": "账号：$1\n密码：$2\n密保（朋友/工作/家人）：$3\n出生日期：$4"
  }
]`

func TestFormatRetailPayload_StandardAndFallbackCases(t *testing.T) {
	_, normJSON, err := ValidateAndNormalizePayloadBranches(testAppleIDRulesJSON, true)
	if err != nil {
		t.Fatalf("ValidateAndNormalizePayloadBranches failed: %v", err)
	}
	rule := &ProductPayloadRule{
		ProductID: 2,
		Enabled:   true,
		RulesJSON: normJSON,
	}

	t.Run("4-hyphen standard upstream format", func(t *testing.T) {
		in := "Earthy@email.com----abcd1234----1dhkuj----s5o8yf----flfv6d----1992/8/2"
		got := FormatRetailPayload(in, rule)
		want := "账号：Earthy@email.com\n密码：abcd1234\n密保（朋友/工作/家人）：1dhkuj / s5o8yf / flfv6d\n出生日期：1992/8/2"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("space and tab separated upstream format with dollar sign in password", func(t *testing.T) {
		// 密码含 "$3" 时绝不能被二次展开成第一个密保答案
		in := "Earthy@email.com   Pass$3Word\t1dhkuj   s5o8yf   flfv6d   1992-08-02"
		got := FormatRetailPayload(in, rule)
		want := "账号：Earthy@email.com\n密码：Pass$3Word\n密保（朋友/工作/家人）：1dhkuj / s5o8yf / flfv6d\n出生日期：1992-08-02"
		if got != want {
			t.Fatalf("single-pass safety failed, got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("4-segment combined security answers", func(t *testing.T) {
		in := "Earthy@email.com---abcd1234---1dhkuj-s5o8yf-flfv6d---1992/8/2"
		got := FormatRetailPayload(in, rule)
		want := "账号：Earthy@email.com\n密码：abcd1234\n密保（朋友/工作/家人）：1dhkuj-s5o8yf-flfv6d\n出生日期：1992/8/2"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("multiple cards separated by blank line", func(t *testing.T) {
		in := strings.Join([]string{
			"u1@email.com----p1----a1----a2----a3----1990/1/1",
			"u2@email.com----p2----b1----b2----b3----1995/12/31",
		}, "\n")
		got := FormatRetailPayload(in, rule)
		if strings.Count(got, "\n\n") != 1 || !strings.Contains(got, "账号：u1@email.com") || !strings.Contains(got, "账号：u2@email.com") {
			t.Fatalf("unexpected multi-card output:\n%s", got)
		}
	})

	t.Run("non-standard or URL verification line passes through 100% untouched", func(t *testing.T) {
		abnormalCases := []string{
			"Earthy@email.com----abcd1234----https://code.example.com/123----1992/8/2",
			"Earthy@email.com----abcd1234----特殊说明无生日",
			"账号：Earthy@email.com\n密码：abcd1234\n密保（朋友/工作/家人）：a / b / c\n出生日期：1992/8/2",
			"plain-redeem-code-XYZ-999",
		}
		for _, raw := range abnormalCases {
			if got := FormatRetailPayload(raw, rule); got != raw {
				t.Fatalf("expected lossless pass-through for %q, got %q", raw, got)
			}
		}
	})

	t.Run("mixed batch formats matched lines and keeps abnormal line intact", func(t *testing.T) {
		in := "u1@email.com----p1----a1----a2----a3----1990/1/1\nspecial-manual-note-card"
		got := FormatRetailPayload(in, rule)
		want := "账号：u1@email.com\n密码：p1\n密保（朋友/工作/家人）：a1 / a2 / a3\n出生日期：1990/1/1\n\nspecial-manual-note-card"
		if got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
	})
}

func TestValidateAndNormalizePayloadBranches_RejectsInvalidInput(t *testing.T) {
	if _, _, err := ValidateAndNormalizePayloadBranches("", true); err == nil {
		t.Fatal("expected error when enabled with empty rules_json")
	}
	if _, _, err := ValidateAndNormalizePayloadBranches(`[{"segment_count":0,"template":"$1"}]`, true); err == nil {
		t.Fatal("expected error for segment_count=0")
	}
	if _, _, err := ValidateAndNormalizePayloadBranches(`[{"segment_count":3,"first_anchor":"unknown","template":"$1"}]`, true); err == nil {
		t.Fatal("expected error for unknown anchor")
	}
}
