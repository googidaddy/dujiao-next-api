package settingsintegration

import (
	"net/url"
	"strings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

// ApiCredentialConfig 定义 API 凭证申请门槛与接入文档外链配置。
type ApiCredentialConfig struct {
	MinSpendOrRecharge decimal.Decimal `json:"min_spend_or_recharge_amount"`
	ApiDocURL          string          `json:"api_doc_url"`
}

func DefaultApiCredentialConfig() ApiCredentialConfig {
	def, _ := decimal.NewFromString(constants.DefaultApiCredentialMinThreshold)
	return ApiCredentialConfig{
		MinSpendOrRecharge: def.Round(2),
		ApiDocURL:          "",
	}
}

func NormalizeApiCredentialConfig(cfg ApiCredentialConfig) ApiCredentialConfig {
	if cfg.MinSpendOrRecharge.IsNegative() {
		cfg.MinSpendOrRecharge = decimal.Zero
	} else {
		cfg.MinSpendOrRecharge = cfg.MinSpendOrRecharge.Round(2)
	}
	rawURL := strings.TrimSpace(cfg.ApiDocURL)
	if rawURL != "" {
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			rawURL = ""
		}
	}
	cfg.ApiDocURL = rawURL
	return cfg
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
	return NormalizeApiCredentialConfig(res)
}

func EncodeApiCredentialConfig(cfg ApiCredentialConfig) jsonmap.JSON {
	norm := NormalizeApiCredentialConfig(cfg)
	return jsonmap.JSON{
		constants.SettingFieldApiMinSpendOrRecharge: norm.MinSpendOrRecharge.StringFixed(2),
		constants.SettingFieldApiCredentialDocURL:   norm.ApiDocURL,
	}
}

func NormalizeApiCredentialConfigJSON(raw jsonmap.JSON) jsonmap.JSON {
	return EncodeApiCredentialConfig(DecodeApiCredentialConfig(raw, DefaultApiCredentialConfig()))
}
