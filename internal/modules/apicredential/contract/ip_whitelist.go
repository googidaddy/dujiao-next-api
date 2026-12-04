package contract

import (
	"net/netip"
	"strings"
)

const (
	MaxPublicIPWhitelistEntries = 20
	minIPv4PrefixBits           = 24
	minIPv6PrefixBits           = 48
)

var (
	cgnatPrefix     = netip.MustParsePrefix("100.64.0.0/10")
	thisNetPrefix   = netip.MustParsePrefix("0.0.0.0/8")
	broadcastV4Addr = netip.MustParseAddr("255.255.255.255")
)

// IsPublicUnicastAddr 判定地址是否为允许绑定白名单的公网单播地址（拒绝通配、回环、内网、链路本地与 CGNAT）。
func IsPublicUnicastAddr(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	if addr.Is4() {
		if addr == broadcastV4Addr || cgnatPrefix.Contains(addr) || thisNetPrefix.Contains(addr) {
			return false
		}
	}
	return true
}

func parsePublicIPRule(raw string) (netip.Prefix, error) {
	entry := strings.TrimSpace(raw)
	if entry == "" {
		return netip.Prefix{}, ErrInvalidIPWhitelist
	}
	if addr, err := netip.ParseAddr(entry); err == nil {
		if addr.Zone() != "" {
			return netip.Prefix{}, ErrInvalidIPWhitelist
		}
		addr = addr.Unmap()
		if !IsPublicUnicastAddr(addr) {
			return netip.Prefix{}, ErrInvalidIPWhitelist
		}
		return netip.PrefixFrom(addr, addr.BitLen()), nil
	}

	prefix, err := netip.ParsePrefix(entry)
	if err != nil || prefix.Addr().Zone() != "" {
		return netip.Prefix{}, ErrInvalidIPWhitelist
	}
	if prefix.Addr().Is4In6() {
		if prefix.Bits() < 96+minIPv4PrefixBits {
			return netip.Prefix{}, ErrInvalidIPWhitelist
		}
		prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
	}
	masked := prefix.Masked()
	addr := masked.Addr()
	if addr.Is4() {
		if masked.Bits() < minIPv4PrefixBits {
			return netip.Prefix{}, ErrInvalidIPWhitelist
		}
	} else {
		if masked.Bits() < minIPv6PrefixBits {
			return netip.Prefix{}, ErrInvalidIPWhitelist
		}
	}
	if !IsPublicUnicastAddr(addr) {
		return netip.Prefix{}, ErrInvalidIPWhitelist
	}
	return masked, nil
}

// NormalizePublicIPWhitelist 归一化并严格校验代理服务器出口 IP 白名单（支持逗号或换行拆分，去重保序，最多 20 项）。
func NormalizePublicIPWhitelist(entries []string) ([]string, error) {
	tokens := make([]string, 0, len(entries))
	for _, item := range entries {
		for _, part := range strings.FieldsFunc(item, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r' || r == ';'
		}) {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				tokens = append(tokens, trimmed)
			}
		}
	}
	if len(tokens) > MaxPublicIPWhitelistEntries {
		return nil, ErrInvalidIPWhitelist
	}
	result := make([]string, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		prefix, err := parsePublicIPRule(token)
		if err != nil {
			return nil, ErrInvalidIPWhitelist
		}
		canonical := prefix.String()
		if prefix.IsSingleIP() {
			canonical = prefix.Addr().String()
		}
		if _, exists := seen[canonical]; !exists {
			seen[canonical] = struct{}{}
			result = append(result, canonical)
		}
	}
	return result, nil
}

// AllowsPublicIP 强制白名单匹配：空列表或存在损坏规则时一律拒绝（fail-closed）。
func AllowsPublicIP(entries []string, clientIP string) bool {
	if len(entries) == 0 || len(entries) > MaxPublicIPWhitelistEntries {
		return false
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	matched := false
	for _, entry := range entries {
		prefix, err := parsePublicIPRule(entry)
		if err != nil {
			return false
		}
		if prefix.Contains(addr) {
			matched = true
		}
	}
	return matched
}
