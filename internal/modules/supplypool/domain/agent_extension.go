package domain

import (
	"net/url"
	"strings"
	"time"

	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	AgentStockPolicyHideAllowBackorder = "hide_allow_backorder"
	AgentStockPolicyShowStrictCap      = "show_strict_cap"

	OrderSourceRetail   = "retail"
	OrderSourceAgentWeb = "agent_web"
	OrderSourceAgentAPI = "agent_api"

	DefaultNeutralRedemptionURL = "https://plus.185101.xyz"
	NoRedemptionURLSentinel     = "none"
)

// AgentSKUPolicy 外挂本地 SKU 的代理工作台专属展示与库存策略（零侵入源头 product_skus 表）。
type AgentSKUPolicy struct {
	ID                    uint      `gorm:"primarykey" json:"id"`
	ProductID             uint      `gorm:"not null;index" json:"product_id"`
	SKUID                 uint      `gorm:"column:sku_id;not null;uniqueIndex" json:"sku_id"`
	AgentDisplayName      string    `gorm:"type:varchar(120);not null;default:''" json:"agent_display_name"`
	StockPolicy           string    `gorm:"type:varchar(32);not null;default:'hide_allow_backorder'" json:"stock_policy"`
	RedemptionURLOverride string    `gorm:"type:varchar(255);not null;default:''" json:"redemption_url_override"`
	CreatedAt             time.Time `gorm:"index" json:"created_at"`
	UpdatedAt             time.Time `gorm:"index" json:"updated_at"`
}

func (AgentSKUPolicy) TableName() string {
	return "agent_sku_policies"
}

// CardBatchCost 外挂卡密批次进货单卡成本（零侵入源头 card_secret_batches / card_secrets 表）。
type CardBatchCost struct {
	ID            uint         `gorm:"primarykey" json:"id"`
	BatchID       uint         `gorm:"not null;uniqueIndex" json:"batch_id"`
	ProductID     uint         `gorm:"not null;index" json:"product_id"`
	SKUID         uint         `gorm:"column:sku_id;not null;index" json:"sku_id"`
	UnitCost      money.Amount `gorm:"type:decimal(20,4);not null;default:0" json:"unit_cost"`
	CostConfirmed bool         `gorm:"not null;default:false" json:"cost_confirmed"`
	CreatedAt     time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt     time.Time    `gorm:"index" json:"updated_at"`
}

func (CardBatchCost) TableName() string {
	return "card_batch_costs"
}

// OrderCostSnapshot 外挂叶子订单的渠道归属、代理等级快照、MTO 待采标记与真实总成本（零侵入源头 orders / order_items 表）。
type OrderCostSnapshot struct {
	ID               uint         `gorm:"primarykey" json:"id"`
	OrderID          uint         `gorm:"not null;uniqueIndex" json:"order_id"`
	ParentOrderID    uint         `gorm:"not null;default:0;index" json:"parent_order_id"`
	UserID           uint         `gorm:"not null;default:0;index" json:"user_id"`
	ProductID        uint         `gorm:"not null;default:0;index" json:"product_id"`
	SKUID            uint         `gorm:"column:sku_id;not null;default:0;index" json:"sku_id"`
	OrderSource      string       `gorm:"type:varchar(24);not null;default:'retail';index" json:"order_source"`
	AgentTierID      uint         `gorm:"not null;default:0" json:"agent_tier_id"`
	AgentTierName    string       `gorm:"type:varchar(64);not null;default:''" json:"agent_tier_name"`
	Quantity         int          `gorm:"not null;default:0" json:"quantity"`
	TotalSellAmount  money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"total_sell_amount"`
	TotalCostAmount  money.Amount `gorm:"type:decimal(20,4);not null;default:0" json:"total_cost_amount"`
	CostConfirmed    bool         `gorm:"not null;default:false;index" json:"cost_confirmed"`
	BackorderPending bool         `gorm:"not null;default:false;index" json:"backorder_pending"`
	ManualOverride   bool         `gorm:"not null;default:false;index" json:"manual_override"`
	OverrideNote     string       `gorm:"type:varchar(255);not null;default:''" json:"override_note"`
	CreatedAt        time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt        time.Time    `gorm:"index" json:"updated_at"`
}

func (OrderCostSnapshot) TableName() string {
	return "order_cost_snapshots"
}

func NormalizeAgentStockPolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case AgentStockPolicyShowStrictCap:
		return AgentStockPolicyShowStrictCap
	default:
		return AgentStockPolicyHideAllowBackorder
	}
}

func NormalizeOrderSource(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case OrderSourceAgentWeb:
		return OrderSourceAgentWeb
	case OrderSourceAgentAPI:
		return OrderSourceAgentAPI
	default:
		return OrderSourceRetail
	}
}

func IsNoRedemptionURLSentinel(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return strings.EqualFold(trimmed, NoRedemptionURLSentinel) || trimmed == "-"
}

func NormalizeRedemptionURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if IsNoRedemptionURLSentinel(trimmed) {
		return NoRedemptionURLSentinel
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return ""
	}
	return strings.TrimRight(trimmed, "/")
}

func ResolveNeutralRedemptionURL(overrideURL, siteDefaultURL string) string {
	if IsNoRedemptionURLSentinel(overrideURL) {
		return ""
	}
	if u := NormalizeRedemptionURL(overrideURL); u != "" {
		return u
	}
	if u := NormalizeRedemptionURL(siteDefaultURL); u != "" {
		return u
	}
	return DefaultNeutralRedemptionURL
}

// IsBelowCostFloor 检查代理单价是否跌破有效基准成本线（防止后台误填低价或成本突涨造成毛利倒挂）。
func IsBelowCostFloor(unitPrice, effectiveCost decimal.Decimal) bool {
	if effectiveCost.LessThanOrEqual(decimal.Zero) {
		return false
	}
	return unitPrice.Round(2).LessThan(effectiveCost.Round(2))
}

// ExtractPureCardCodes 从交付 payload 中剥离中文标签（如「卡密：」）与尾随网址/说明，提取纯卡密列表，方便代理一键导卡网、本地指纹查态或拼装中性激活网址。
func ExtractPureCardCodes(payload string) []string {
	if strings.TrimSpace(payload) == "" {
		return []string{}
	}
	normalized := strings.ReplaceAll(payload, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	codes := make([]string, 0, len(lines))
	labelPrefixes := []string{"卡密：", "卡密:", "卡号：", "卡号:", "兑换码：", "兑换码:", "激活码：", "激活码:", "cdk：", "cdk:", "code：", "code:"}
	stopLabels := []string{"充值网站", "充值网址", "兑换网站", "兑换网址", "激活网站", "激活网址"}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		for {
			changed := false
			lower := strings.ToLower(trimmed)
			for _, lp := range labelPrefixes {
				if strings.HasPrefix(lower, lp) {
					trimmed = strings.TrimSpace(trimmed[len(lp):])
					changed = true
					break
				}
			}
			if !changed {
				break
			}
		}
		for _, sl := range stopLabels {
			if idx := strings.Index(trimmed, sl); idx > 0 {
				trimmed = strings.TrimSpace(trimmed[:idx])
			}
		}
		// 若单行末尾附带裸 URL（如 "CODE | https://..." 或 "CODE https://..."），仅剥离尾部 URL 与连接符，完整保留成品号密保中的内部空格
		trimmed = stripTrailingHTTPURLs(trimmed)
		if trimmed == "" || isHTTPURLToken(trimmed) {
			continue
		}
		codes = append(codes, trimmed)
	}
	return codes
}

func isHTTPURLToken(token string) bool {
	lower := strings.ToLower(strings.TrimSpace(token))
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

func stripTrailingHTTPURLs(s string) string {
	cur := strings.TrimSpace(s)
	for cur != "" {
		cur = strings.TrimRight(cur, " \t|，,;；")
		lastSep := strings.LastIndexAny(cur, " \t|，,;；")
		if lastSep < 0 {
			break
		}
		tail := strings.TrimSpace(cur[lastSep+1:])
		if !isHTTPURLToken(tail) {
			break
		}
		cur = strings.TrimRight(cur[:lastSep], " \t|，,;；")
	}
	return strings.TrimSpace(cur)
}
