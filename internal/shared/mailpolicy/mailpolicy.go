package mailpolicy

import (
	"net/mail"
	"strings"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	// SnapshotKeyUpstreamAPIOrder 标记经 POST /api/v1/upstream/orders 创建的纯机器 API 对接单。
	SnapshotKeyUpstreamAPIOrder = "upstream_api_order"
	// SnapshotKeyAgentWorkspaceOrder 标记经隐身 /agent 网页工作台创建的代理自购单。
	SnapshotKeyAgentWorkspaceOrder = "agent_workspace_order"
	// SnapshotKeyAgentPriceSource 标记代理结算价格来源（internal_warehouse 为双站共享主仓内部划拨）。
	SnapshotKeyAgentPriceSource = "agent_price_source"
	// PriceSourceInternalWarehouse 共享主仓内部桥接划拨来源值。
	PriceSourceInternalWarehouse = "internal_warehouse"

	internalSyncEmailPrefix = "internal-sync-"
)

// nonRoutableTLDs 为永不在公网 DNS 解析 MX 记录的保留顶级域（RFC 2606 / RFC 6761 / RFC 6762）。
// 注意：刻意不包含 .test 与 example.com，以免影响本地/CI 套件使用 mock SMTP 的回环投递单测。
var nonRoutableTLDs = []string{
	"local",
	"internal",
	"invalid",
	"localhost",
}

// IsNonDeliverableEmail 判断收件地址是否属于系统内部服务账号或不可公网路由的保留域邮箱。
// 命中后在入队、异步消费与底层 SMTP 发信三层均静默跳过，避免向公网 MTA（如 Gmail SMTP）投递产生硬退信损害发信信誉。
func IsNonDeliverableEmail(raw string) bool {
	localPart, domain, ok := splitEmailAddress(raw)
	if !ok {
		return false
	}
	if strings.HasPrefix(localPart, internalSyncEmailPrefix) {
		return true
	}
	return isNonRoutableDomain(domain)
}

// IsReservedSystemEmail 判断邮箱是否属于禁止终端用户自行注册、换绑或触发公开找回密码的系统保留命名空间。
func IsReservedSystemEmail(raw string) bool {
	return IsNonDeliverableEmail(raw)
}

// SnapshotMarksUpstreamAPIOrder 判断订单项快照是否显式标记为纯机器 API 对接单（或共享主仓划拨单）。
func SnapshotMarksUpstreamAPIOrder(snapshot jsonmap.JSON) bool {
	if len(snapshot) == 0 {
		return false
	}
	if truthyJSONFlag(snapshot[SnapshotKeyUpstreamAPIOrder]) {
		return true
	}
	if src, ok := snapshot[SnapshotKeyAgentPriceSource].(string); ok && strings.TrimSpace(src) == PriceSourceInternalWarehouse {
		return true
	}
	return false
}

// SnapshotMarksAgentWorkspaceOrder 判断订单项快照是否显式标记为 /agent 网页工作台订单。
func SnapshotMarksAgentWorkspaceOrder(snapshot jsonmap.JSON) bool {
	if len(snapshot) == 0 {
		return false
	}
	return truthyJSONFlag(snapshot[SnapshotKeyAgentWorkspaceOrder])
}

// IsAgentWorkspaceDownstreamRef 识别存量 /agent 网页工作台写入 downstream_order_refs 的幂等记录（WEB- 前缀且无外部回调 URL）。
func IsAgentWorkspaceDownstreamRef(downstreamOrderNo, callbackURL string) bool {
	return strings.TrimSpace(callbackURL) == "" &&
		strings.HasPrefix(strings.TrimSpace(downstreamOrderNo), "WEB-")
}

func truthyJSONFlag(v interface{}) bool {
	switch val := v.(type) {
	case bool:
		return val
	case string:
		norm := strings.ToLower(strings.TrimSpace(val))
		return norm == "true" || norm == "1"
	default:
		return false
	}
}

func splitEmailAddress(raw string) (localPart string, domain string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	addrStr := trimmed
	if parsed, err := mail.ParseAddress(trimmed); err == nil && parsed != nil && parsed.Address != "" {
		addrStr = parsed.Address
	} else if lt, gt := strings.LastIndexByte(trimmed, '<'), strings.LastIndexByte(trimmed, '>'); lt >= 0 && gt > lt+1 {
		addrStr = strings.TrimSpace(trimmed[lt+1 : gt])
	}
	at := strings.LastIndexByte(addrStr, '@')
	if at <= 0 || at >= len(addrStr)-1 {
		return "", "", false
	}
	local := strings.ToLower(strings.TrimSpace(addrStr[:at]))
	dom := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(addrStr[at+1:])), ".")
	if local == "" || dom == "" {
		return "", "", false
	}
	return local, dom, true
}

func isNonRoutableDomain(domain string) bool {
	for _, tld := range nonRoutableTLDs {
		if domain == tld || strings.HasSuffix(domain, "."+tld) {
			return true
		}
	}
	return false
}
