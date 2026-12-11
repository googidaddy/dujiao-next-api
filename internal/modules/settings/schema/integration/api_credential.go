package settingsintegration

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

const (
	maxAgentAnnouncementTitleRunes    = 160
	maxAgentAnnouncementMarkdownRunes = 16000
)

// ApiCredentialConfig 定义 API 凭证与代理工作台准入门槛、中性激活域名及平台 Markdown 公告配置。
type ApiCredentialConfig struct {
	MinSpendOrRecharge    decimal.Decimal `json:"min_spend_or_recharge_amount"`
	ApiDocURL             string          `json:"api_doc_url"`
	AgentWorkspaceEnabled bool            `json:"agent_workspace_enabled"`
	DefaultRedemptionURL  string          `json:"default_redemption_url"`
	AnnouncementEnabled   bool            `json:"announcement_enabled"`
	AnnouncementTitle     string          `json:"announcement_title"`
	AnnouncementMarkdown  string          `json:"announcement_markdown"`
	AnnouncementVersion   int64           `json:"announcement_version"`
}

func DefaultApiCredentialConfig() ApiCredentialConfig {
	def, _ := decimal.NewFromString(constants.DefaultApiCredentialMinThreshold)
	return ApiCredentialConfig{
		MinSpendOrRecharge:    def.Round(2),
		ApiDocURL:             "",
		AgentWorkspaceEnabled: true,
		DefaultRedemptionURL:  constants.DefaultAgentNeutralRedemptionURL,
		AnnouncementEnabled:   false,
		AnnouncementTitle:     "",
		AnnouncementMarkdown:  "",
		AnnouncementVersion:   0,
	}
}

func sanitizeHTTPURL(raw string, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fallback
	}
	return strings.TrimRight(trimmed, "/")
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) > max {
		return string(runes[:max])
	}
	return s
}

func NormalizeApiCredentialConfig(cfg ApiCredentialConfig) ApiCredentialConfig {
	if cfg.MinSpendOrRecharge.IsNegative() {
		cfg.MinSpendOrRecharge = decimal.Zero
	} else {
		cfg.MinSpendOrRecharge = cfg.MinSpendOrRecharge.Round(2)
	}
	cfg.ApiDocURL = sanitizeHTTPURL(cfg.ApiDocURL, "")
	cfg.DefaultRedemptionURL = sanitizeHTTPURL(cfg.DefaultRedemptionURL, constants.DefaultAgentNeutralRedemptionURL)
	cfg.AnnouncementTitle = truncateRunes(strings.TrimSpace(cfg.AnnouncementTitle), maxAgentAnnouncementTitleRunes)
	cfg.AnnouncementMarkdown = truncateRunes(strings.TrimSpace(cfg.AnnouncementMarkdown), maxAgentAnnouncementMarkdownRunes)
	if cfg.AnnouncementVersion < 0 {
		cfg.AnnouncementVersion = 0
	}
	return cfg
}

func decodeBoolField(v interface{}, fallback bool) bool {
	switch tv := v.(type) {
	case bool:
		return tv
	case string:
		s := strings.ToLower(strings.TrimSpace(tv))
		if s == "true" || s == "1" || s == "yes" {
			return true
		}
		if s == "false" || s == "0" || s == "no" {
			return false
		}
	case float64:
		return tv != 0
	case int:
		return tv != 0
	case int64:
		return tv != 0
	}
	return fallback
}

func decodeInt64Field(v interface{}, fallback int64) int64 {
	switch tv := v.(type) {
	case int64:
		return tv
	case int:
		return int64(tv)
	case float64:
		return int64(tv)
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(tv), 10, 64); err == nil {
			return parsed
		}
	}
	return fallback
}

func DecodeApiCredentialConfig(raw jsonmap.JSON, fallback ApiCredentialConfig) ApiCredentialConfig {
	res := NormalizeApiCredentialConfig(fallback)
	if raw == nil {
		return res
	}
	if v, exists := raw[constants.SettingFieldApiMinSpendOrRecharge]; exists && v != nil {
		switch tv := v.(type) {
		case string:
			if d, err := decimal.NewFromString(strings.TrimSpace(tv)); err == nil {
				res.MinSpendOrRecharge = d
			}
		case float64:
			res.MinSpendOrRecharge = decimal.NewFromFloat(tv)
		case int:
			res.MinSpendOrRecharge = decimal.NewFromInt(int64(tv))
		case int64:
			res.MinSpendOrRecharge = decimal.NewFromInt(tv)
		}
	}
	if v, exists := raw[constants.SettingFieldApiCredentialDocURL]; exists {
		if s, ok := v.(string); ok {
			res.ApiDocURL = strings.TrimSpace(s)
		} else if v == nil {
			res.ApiDocURL = ""
		}
	}
	if v, exists := raw[constants.SettingFieldAgentWorkspaceEnabled]; exists && v != nil {
		res.AgentWorkspaceEnabled = decodeBoolField(v, res.AgentWorkspaceEnabled)
	}
	if v, exists := raw[constants.SettingFieldAgentDefaultRedemptionURL]; exists {
		if s, ok := v.(string); ok {
			res.DefaultRedemptionURL = strings.TrimSpace(s)
		}
	}
	if v, exists := raw[constants.SettingFieldAgentAnnouncementEnabled]; exists && v != nil {
		res.AnnouncementEnabled = decodeBoolField(v, res.AnnouncementEnabled)
	}
	if v, exists := raw[constants.SettingFieldAgentAnnouncementTitle]; exists {
		if s, ok := v.(string); ok {
			res.AnnouncementTitle = strings.TrimSpace(s)
		} else if v == nil {
			res.AnnouncementTitle = ""
		}
	}
	if v, exists := raw[constants.SettingFieldAgentAnnouncementMarkdown]; exists {
		if s, ok := v.(string); ok {
			res.AnnouncementMarkdown = strings.TrimSpace(s)
		} else if v == nil {
			res.AnnouncementMarkdown = ""
		}
	}
	if v, exists := raw[constants.SettingFieldAgentAnnouncementVersion]; exists && v != nil {
		res.AnnouncementVersion = decodeInt64Field(v, res.AnnouncementVersion)
	}
	return NormalizeApiCredentialConfig(res)
}

func EncodeApiCredentialConfig(cfg ApiCredentialConfig) jsonmap.JSON {
	norm := NormalizeApiCredentialConfig(cfg)
	return jsonmap.JSON{
		constants.SettingFieldApiMinSpendOrRecharge:     norm.MinSpendOrRecharge.StringFixed(2),
		constants.SettingFieldApiCredentialDocURL:       norm.ApiDocURL,
		constants.SettingFieldAgentWorkspaceEnabled:     norm.AgentWorkspaceEnabled,
		constants.SettingFieldAgentDefaultRedemptionURL: norm.DefaultRedemptionURL,
		constants.SettingFieldAgentAnnouncementEnabled:  norm.AnnouncementEnabled,
		constants.SettingFieldAgentAnnouncementTitle:    norm.AnnouncementTitle,
		constants.SettingFieldAgentAnnouncementMarkdown: norm.AnnouncementMarkdown,
		constants.SettingFieldAgentAnnouncementVersion:  norm.AnnouncementVersion,
	}
}

func NormalizeApiCredentialConfigJSON(raw jsonmap.JSON) jsonmap.JSON {
	return EncodeApiCredentialConfig(DecodeApiCredentialConfig(raw, DefaultApiCredentialConfig()))
}
