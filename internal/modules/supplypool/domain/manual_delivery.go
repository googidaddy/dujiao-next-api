package domain

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const (
	// DefaultManualDeliveryRechargeURL 人工快捷发货默认充值网站（两站统一固定）。
	DefaultManualDeliveryRechargeURL = "https://gptplus.185101.xyz"
	// DefaultManualDeliveryTemplate 单张卡密默认交付模板；多张卡密按组间空行分隔。
	DefaultManualDeliveryTemplate = "卡密：{code}\n充值网站：{recharge_url}"
)

var (
	ErrInvalidManualDeliveryConfig    = errors.New("invalid manual delivery config")
	ErrInvalidManualDeliveryCode      = errors.New("invalid manual delivery card code")
	ErrManualDeliveryPrefixMismatch   = errors.New("manual delivery prefix mismatch")
	ErrManualDeliveryQuantityMismatch = errors.New("manual delivery card quantity mismatch")

	reManualDeliveryPrefix = regexp.MustCompile(`^[A-Z0-9]{1,16}$`)
	reManualDeliveryCode   = regexp.MustCompile(`^[A-Za-z0-9-]{1,128}$`)
	reManualPrefixHead     = regexp.MustCompile(`^([A-Za-z0-9]{1,16})-`)
)

// ManualDeliverySKUConfig 外挂人工交付 SKU 级快捷发货配置（零侵入源头 product_skus 表）。
// SKU 来自订单项并自动锁定；前缀、充值网站与模板统一配置在此表，供订单详情「快捷发货」与未来上游 API 自动发货共用。
type ManualDeliverySKUConfig struct {
	ID              uint      `gorm:"primarykey" json:"id"`
	ProductID       uint      `gorm:"not null;index" json:"product_id"`
	SKUID           uint      `gorm:"column:sku_id;not null;uniqueIndex" json:"sku_id"`
	Enabled         bool      `gorm:"not null;default:false" json:"enabled"`
	Prefix          string    `gorm:"type:varchar(32);not null;default:''" json:"prefix"`
	RechargeURL     string    `gorm:"type:varchar(255);not null;default:''" json:"recharge_url"`
	PayloadTemplate string    `gorm:"type:varchar(255);not null;default:''" json:"payload_template"`
	CreatedAt       time.Time `gorm:"index" json:"created_at"`
	UpdatedAt       time.Time `gorm:"index" json:"updated_at"`
}

func (ManualDeliverySKUConfig) TableName() string {
	return "manual_delivery_sku_configs"
}

// NormalizeManualDeliveryPrefix 归一化固定前缀（大写、去尾部 -），仅允许 1-16 位字母数字。
func NormalizeManualDeliveryPrefix(raw string) (string, error) {
	prefix := strings.ToUpper(strings.TrimSpace(raw))
	prefix = strings.TrimRight(prefix, "-")
	if !reManualDeliveryPrefix.MatchString(prefix) {
		return "", fmt.Errorf("%w: prefix must be 1-16 alphanumeric chars", ErrInvalidManualDeliveryConfig)
	}
	return prefix, nil
}

// NormalizeManualDeliveryRechargeURL 归一化充值网站，空值回落默认主站地址。
func NormalizeManualDeliveryRechargeURL(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		text = DefaultManualDeliveryRechargeURL
	}
	parsed, err := url.Parse(text)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", fmt.Errorf("%w: invalid recharge url", ErrInvalidManualDeliveryConfig)
	}
	return strings.TrimRight(text, "/"), nil
}

// NormalizeManualDeliveryTemplate 归一化交付模板，必须包含 {code} 占位符。
func NormalizeManualDeliveryTemplate(raw string) (string, error) {
	tmpl := strings.TrimSpace(strings.ReplaceAll(raw, "\r\n", "\n"))
	if tmpl == "" {
		tmpl = DefaultManualDeliveryTemplate
	}
	if !strings.Contains(tmpl, "{code}") || len([]rune(tmpl)) > 400 {
		return "", fmt.Errorf("%w: invalid payload template", ErrInvalidManualDeliveryConfig)
	}
	return tmpl, nil
}

// NormalizeManualDeliveryConfig 校验并归一化 SKU 配置字段。
func NormalizeManualDeliveryConfig(cfg *ManualDeliverySKUConfig) error {
	if cfg == nil || cfg.SKUID == 0 || cfg.ProductID == 0 {
		return ErrInvalidManualDeliveryConfig
	}
	prefix, err := NormalizeManualDeliveryPrefix(cfg.Prefix)
	if err != nil {
		return err
	}
	rechargeURL, err := NormalizeManualDeliveryRechargeURL(cfg.RechargeURL)
	if err != nil {
		return err
	}
	template, err := NormalizeManualDeliveryTemplate(cfg.PayloadTemplate)
	if err != nil {
		return err
	}
	cfg.Prefix = prefix
	cfg.RechargeURL = rechargeURL
	cfg.PayloadTemplate = template
	return nil
}

func cleanManualDeliveryCode(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// NormalizeManualCardCode 将单张上游卡密归一化为「前缀-裸卡密」完整卡密。
// 兼容三种输入：已带当前前缀的完整卡密（自动去重）、裸卡密（自动补前缀）、
// 以及带其他已配置前缀的错配卡密（拒绝并返回 ErrManualDeliveryPrefixMismatch）。
func NormalizeManualCardCode(rawSecret, prefix string, knownPrefixes []string) (string, error) {
	normalizedPrefix, err := NormalizeManualDeliveryPrefix(prefix)
	if err != nil {
		return "", err
	}
	code := cleanManualDeliveryCode(rawSecret)
	if code == "" {
		return "", ErrInvalidManualDeliveryCode
	}
	upper := strings.ToUpper(code)
	head := normalizedPrefix + "-"
	if strings.HasPrefix(upper, head) {
		code = code[len(head):]
		if code == "" {
			return "", ErrInvalidManualDeliveryCode
		}
	} else if m := reManualPrefixHead.FindStringSubmatch(upper); len(m) == 2 {
		candidate := strings.ToUpper(m[1])
		if candidate != normalizedPrefix {
			for _, known := range knownPrefixes {
				if strings.EqualFold(strings.TrimSpace(known), candidate) {
					return "", fmt.Errorf("%w: got %s want %s", ErrManualDeliveryPrefixMismatch, candidate, normalizedPrefix)
				}
			}
		}
	}
	if !reManualDeliveryCode.MatchString(code) {
		return "", ErrInvalidManualDeliveryCode
	}
	return normalizedPrefix + "-" + code, nil
}

// RenderManualDeliveryPayload 按 SKU 配置渲染最终人工交付文本；卡密张数必须与订单数量严格一致。
func RenderManualDeliveryPayload(cfg *ManualDeliverySKUConfig, rawSecret string, expectedQty int, knownPrefixes []string) (string, []string, error) {
	if cfg == nil || expectedQty <= 0 {
		return "", nil, ErrInvalidManualDeliveryConfig
	}
	if err := NormalizeManualDeliveryConfig(cfg); err != nil {
		return "", nil, err
	}
	rawLines := strings.Split(strings.ReplaceAll(rawSecret, "\r\n", "\n"), "\n")
	lines := make([]string, 0, expectedQty)
	for _, line := range rawLines {
		if cleanManualDeliveryCode(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) != expectedQty {
		return "", nil, fmt.Errorf("%w: got %d want %d", ErrManualDeliveryQuantityMismatch, len(lines), expectedQty)
	}
	codes := make([]string, 0, expectedQty)
	blocks := make([]string, 0, expectedQty)
	for _, line := range lines {
		fullCode, err := NormalizeManualCardCode(line, cfg.Prefix, knownPrefixes)
		if err != nil {
			return "", nil, err
		}
		codes = append(codes, fullCode)
		block := strings.ReplaceAll(cfg.PayloadTemplate, "{code}", fullCode)
		block = strings.ReplaceAll(block, "{recharge_url}", cfg.RechargeURL)
		blocks = append(blocks, block)
	}
	return strings.Join(blocks, "\n\n"), codes, nil
}
