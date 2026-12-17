package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	PayloadAnchorNone   = ""
	PayloadAnchorEmail  = "email"
	PayloadAnchorDate   = "date"
	PayloadAnchorNonURL = "non_url"

	maxPayloadRuleBranches = 16
	maxPayloadSegmentCount = 32
	maxPayloadTemplateLen  = 4000
)

var (
	ErrInvalidPayloadRule = errors.New("invalid product payload rule")

	rePayloadMultiDash = regexp.MustCompile(`\s*-{2,}\s*`)
	rePayloadPipe      = regexp.MustCompile(`\s*\|\s*`)
	rePayloadDate      = regexp.MustCompile(`^(?:\d{4}[/.\-]\d{1,2}[/.\-]\d{1,2}|\d{1,2}[/.\-]\d{1,2}[/.\-]\d{4})$`)
	rePayloadToken     = regexp.MustCompile(`\$([0-9]{1,2})`)
)

// ProductPayloadRule 外挂商品级前台零售卡密展示规范化规则（零侵入源头 products / fulfillments 表结构）。
// 仅对纯前台散客零售单生效；机器 API 对接单、/agent 工作台批发单及跨站共享主仓划拨单均跳过渲染并保持原单行。
// 任何不满足段数或首尾锚点校验的异常卡密行，均 100% 无损原样透传，绝不报错阻断发货或错贴标签。
type ProductPayloadRule struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	ProductID uint      `gorm:"not null;uniqueIndex" json:"product_id"`
	Enabled   bool      `gorm:"not null;default:false" json:"enabled"`
	RulesJSON string    `gorm:"type:text;not null" json:"rules_json"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
	UpdatedAt time.Time `gorm:"index" json:"updated_at"`
}

func (ProductPayloadRule) TableName() string {
	return "product_payload_rules"
}

// PayloadFormatBranch 定义单条声明式切分与多行模板渲染分支，支持同一商品兼容多种上游段数。
type PayloadFormatBranch struct {
	SegmentCount int    `json:"segment_count"`
	FirstAnchor  string `json:"first_anchor,omitempty"`
	LastAnchor   string `json:"last_anchor,omitempty"`
	ForbidURLIn  []int  `json:"forbid_url_in,omitempty"`
	Template     string `json:"template"`
}

// ValidateAndNormalizePayloadBranches 校验后台提交的规则 JSON 并返回归一化后的分支列表与紧凑 JSON。
func ValidateAndNormalizePayloadBranches(rawJSON string, enabled bool) ([]PayloadFormatBranch, string, error) {
	trimmed := strings.TrimSpace(rawJSON)
	if trimmed == "" || trimmed == "null" {
		if enabled {
			return nil, "", fmt.Errorf("%w: rules_json required when enabled", ErrInvalidPayloadRule)
		}
		return []PayloadFormatBranch{}, "[]", nil
	}

	var branches []PayloadFormatBranch
	if err := json.Unmarshal([]byte(trimmed), &branches); err != nil {
		return nil, "", fmt.Errorf("%w: invalid json: %v", ErrInvalidPayloadRule, err)
	}
	if len(branches) > maxPayloadRuleBranches {
		return nil, "", fmt.Errorf("%w: too many branches", ErrInvalidPayloadRule)
	}
	if enabled && len(branches) == 0 {
		return nil, "", fmt.Errorf("%w: at least one branch required when enabled", ErrInvalidPayloadRule)
	}

	normalized := make([]PayloadFormatBranch, 0, len(branches))
	for i := range branches {
		b := branches[i]
		if b.SegmentCount < 1 || b.SegmentCount > maxPayloadSegmentCount {
			return nil, "", fmt.Errorf("%w: branch #%d segment_count must be 1..%d", ErrInvalidPayloadRule, i+1, maxPayloadSegmentCount)
		}
		first, ok1 := normalizePayloadAnchor(b.FirstAnchor)
		last, ok2 := normalizePayloadAnchor(b.LastAnchor)
		if !ok1 || !ok2 {
			return nil, "", fmt.Errorf("%w: branch #%d unsupported anchor", ErrInvalidPayloadRule, i+1)
		}
		tmpl := strings.TrimSpace(strings.ReplaceAll(b.Template, "\r\n", "\n"))
		if tmpl == "" || utf8.RuneCountInString(tmpl) > maxPayloadTemplateLen {
			return nil, "", fmt.Errorf("%w: branch #%d invalid template length", ErrInvalidPayloadRule, i+1)
		}
		var forbid []int
		for _, idx := range b.ForbidURLIn {
			if idx < 1 || idx > b.SegmentCount {
				return nil, "", fmt.Errorf("%w: branch #%d forbid_url_in index out of range", ErrInvalidPayloadRule, i+1)
			}
			forbid = append(forbid, idx)
		}
		normalized = append(normalized, PayloadFormatBranch{
			SegmentCount: b.SegmentCount,
			FirstAnchor:  first,
			LastAnchor:   last,
			ForbidURLIn:  forbid,
			Template:     tmpl,
		})
	}

	outBytes, err := json.Marshal(normalized)
	if err != nil {
		return nil, "", err
	}
	return normalized, string(outBytes), nil
}

// FormatRetailPayload 按商品级配置规则对零售卡密载荷执行无损容错转换（纯函数，永不报错阻断发货）。
func FormatRetailPayload(rawPayload string, rule *ProductPayloadRule) string {
	if rule == nil || !rule.Enabled || strings.TrimSpace(rawPayload) == "" {
		return rawPayload
	}
	var branches []PayloadFormatBranch
	if err := json.Unmarshal([]byte(strings.TrimSpace(rule.RulesJSON)), &branches); err != nil || len(branches) == 0 {
		return rawPayload
	}

	normalized := strings.ReplaceAll(rawPayload, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")

	blocks := make([]string, 0, len(rawLines))
	anyMatched := false
	hasMultilineBlock := false

	for _, rawLine := range rawLines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		parts := splitPayloadSegments(trimmed)
		rendered, matched := matchAndRenderPayloadBranch(parts, branches)
		if matched {
			anyMatched = true
			if strings.Contains(rendered, "\n") {
				hasMultilineBlock = true
			}
			blocks = append(blocks, rendered)
		} else {
			blocks = append(blocks, strings.TrimRight(rawLine, " \t\r"))
		}
	}

	// 若整单无任何一行命中规则（例如已是手工转换的多行文本或特殊说明格式），100% 原样无损返回
	if !anyMatched {
		return rawPayload
	}
	sep := "\n"
	if hasMultilineBlock {
		sep = "\n\n"
	}
	return strings.Join(blocks, sep)
}

func splitPayloadSegments(trimmedLine string) []string {
	var rawParts []string
	switch {
	case strings.Contains(trimmedLine, "--"):
		rawParts = rePayloadMultiDash.Split(trimmedLine, -1)
	case strings.Contains(trimmedLine, "|"):
		rawParts = rePayloadPipe.Split(trimmedLine, -1)
	default:
		rawParts = strings.Fields(trimmedLine)
	}
	out := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

func matchAndRenderPayloadBranch(parts []string, branches []PayloadFormatBranch) (string, bool) {
	if len(parts) == 0 {
		return "", false
	}
	for i := range branches {
		b := branches[i]
		if len(parts) != b.SegmentCount {
			continue
		}
		for _, p := range parts {
			if p == "" {
				goto nextBranch
			}
		}
		if !matchesPayloadAnchor(parts[0], b.FirstAnchor) {
			continue
		}
		if !matchesPayloadAnchor(parts[len(parts)-1], b.LastAnchor) {
			continue
		}
		for _, idx := range b.ForbidURLIn {
			if idx >= 1 && idx <= len(parts) && looksLikeHTTPURL(parts[idx-1]) {
				goto nextBranch
			}
		}
		return renderSinglePassPayloadTemplate(b.Template, parts), true
	nextBranch:
	}
	return "", false
}

// renderSinglePassPayloadTemplate 单趟正则替换 $1..$N，彻底防止密码等字段内含 "$2" 时被二次展开篡改。
func renderSinglePassPayloadTemplate(tmpl string, parts []string) string {
	return rePayloadToken.ReplaceAllStringFunc(tmpl, func(tok string) string {
		numStr := strings.TrimPrefix(tok, "$")
		idx, err := strconv.Atoi(numStr)
		if err != nil || idx < 1 || idx > len(parts) {
			return tok
		}
		return parts[idx-1]
	})
}

func normalizePayloadAnchor(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PayloadAnchorNone:
		return PayloadAnchorNone, true
	case PayloadAnchorEmail:
		return PayloadAnchorEmail, true
	case PayloadAnchorDate:
		return PayloadAnchorDate, true
	case PayloadAnchorNonURL:
		return PayloadAnchorNonURL, true
	default:
		return "", false
	}
}

func matchesPayloadAnchor(val, anchor string) bool {
	switch anchor {
	case PayloadAnchorNone:
		return true
	case PayloadAnchorEmail:
		return looksLikeEmailToken(val)
	case PayloadAnchorDate:
		return rePayloadDate.MatchString(val)
	case PayloadAnchorNonURL:
		return !looksLikeHTTPURL(val)
	default:
		return false
	}
}

func looksLikeEmailToken(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	at := strings.IndexByte(s, '@')
	if at <= 0 || at != strings.LastIndexByte(s, '@') {
		return false
	}
	domain := s[at+1:]
	dot := strings.LastIndexByte(domain, '.')
	return dot > 0 && dot < len(domain)-1
}

func looksLikeHTTPURL(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}
