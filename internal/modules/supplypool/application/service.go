package application

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/constants"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

type SettingsReader interface {
	GetUpstreamSyncConfig(defaultInterval string) (settingsintegration.UpstreamSyncConfig, error)
	GetApiCredentialConfig() (settingsintegration.ApiCredentialConfig, error)
	Update(key string, value map[string]interface{}) (jsonmap.JSON, error)
}

type Options struct {
	Repository   supplypoolcontract.Repository
	Connections  supplypoolcontract.ConnectionGateway
	Catalog      supplypoolcontract.CatalogBridge
	Delivery     supplypoolcontract.OrderDeliveryBridge
	Trace        supplypoolcontract.TraceBridge
	Queue        supplypoolcontract.TaskQueue
	Alerts       supplypoolcontract.AlertNotifier
	Settings     SettingsReader
	QuickFulfill supplypoolcontract.ManualQuickFulfillBridge
}

// Service 编排智能供货池的配置、增量同步、按买方结算价库存覆盖、独立代理阶梯定价、贪心拆单采购与异常收尾。
type Service struct {
	repo         supplypoolcontract.Repository
	connections  supplypoolcontract.ConnectionGateway
	catalog      supplypoolcontract.CatalogBridge
	delivery     supplypoolcontract.OrderDeliveryBridge
	trace        supplypoolcontract.TraceBridge
	queue        supplypoolcontract.TaskQueue
	alerts       supplypoolcontract.AlertNotifier
	settings     SettingsReader
	quickFulfill supplypoolcontract.ManualQuickFulfillBridge
}

var (
	_ supplypoolcontract.StockOverlayProvider = (*Service)(nil)
	_ supplypoolcontract.PoolCallbackHandler  = (*Service)(nil)
)

func NewService(opts Options) *Service {
	traceBridge := opts.Trace
	if traceBridge == nil {
		if tb, ok := opts.Catalog.(supplypoolcontract.TraceBridge); ok {
			traceBridge = tb
		}
	}
	return &Service{
		repo:         opts.Repository,
		connections:  opts.Connections,
		catalog:      opts.Catalog,
		delivery:     opts.Delivery,
		trace:        traceBridge,
		queue:        opts.Queue,
		alerts:       opts.Alerts,
		settings:     opts.Settings,
		quickFulfill: opts.QuickFulfill,
	}
}

// ProductPoolSKUItem 后台查看单个聚合商品时，旗下每个本地 SKU 的完整池化状态与毛利预览。
type ProductPoolSKUItem struct {
	LocalSKU        supplypoolcontract.LocalSKUView `json:"local_sku"`
	Policy          *supplypooldomain.PoolSKU       `json:"policy,omitempty"`
	Sources         []supplypooldomain.PoolSource   `json:"sources"`
	AnchorCost      string                          `json:"anchor_cost"`
	PreviewPrice    string                          `json:"preview_price"`
	ProfitMarginPct string                          `json:"profit_margin_pct"`
	VisibleStock    int64                           `json:"visible_stock"`
	UnlimitedStock  bool                            `json:"unlimited_stock"`
}

type ProductPoolOverview struct {
	Product     supplypoolcontract.LocalProductView  `json:"product"`
	Items       []ProductPoolSKUItem                 `json:"items"`
	PayloadRule *supplypooldomain.ProductPayloadRule `json:"payload_rule,omitempty"`
}

type SaveSKUPolicyInput struct {
	LocalSKUID           uint
	Enabled              bool
	PreferLocalAutoStock bool
	PricingEnabled       bool
	MarkupPercent        decimal.Decimal
	MarkupFixed          decimal.Decimal
	RoundingMode         string
	MinPrice             decimal.Decimal
	MinUnitProfit        decimal.Decimal
	AgentStockRatio      decimal.Decimal
	ApplyPriceNow        bool
}

type BatchSaveSKUPolicyInput struct {
	LocalSKUIDs          []uint
	Enabled              *bool
	PreferLocalAutoStock *bool
	PricingEnabled       *bool
	MarkupPercent        *decimal.Decimal
	MarkupFixed          *decimal.Decimal
	RoundingMode         *string
	MinPrice             *decimal.Decimal
	MinUnitProfit        *decimal.Decimal
	AgentStockRatio      *decimal.Decimal
	ApplyPriceNow        bool
}

type AddSourceInput struct {
	LocalSKUID        uint
	ConnectionID      uint
	UpstreamProductID uint
	UpstreamSKUID     uint
	Tier              int
	Enabled           bool
}

// GetProductPoolOverview 返回指定本地商品下全部 SKU 的供货池配置、候选源及实时毛利预览。
func (s *Service) GetProductPoolOverview(productID uint) (*ProductPoolOverview, error) {
	if s == nil || s.catalog == nil || s.repo == nil {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	prod, err := s.catalog.GetProductWithSKUs(productID)
	if err != nil {
		return nil, err
	}
	if prod == nil {
		return nil, supplypoolcontract.ErrPoolSKUNotFound
	}

	policies, err := s.repo.ListPoolSKUsByProductID(productID)
	if err != nil {
		return nil, err
	}
	policyBySKU := make(map[uint]*supplypooldomain.PoolSKU, len(policies))
	for i := range policies {
		policyBySKU[policies[i].LocalSKUID] = &policies[i]
	}

	now := time.Now()
	items := make([]ProductPoolSKUItem, 0, len(prod.SKUs))
	for _, localSKU := range prod.SKUs {
		item := ProductPoolSKUItem{
			LocalSKU: localSKU,
			Sources:  []supplypooldomain.PoolSource{},
		}
		if pol, ok := policyBySKU[localSKU.ID]; ok {
			item.Policy = pol
			if len(pol.Sources) > 0 {
				item.Sources = pol.Sources
			}
			anchor := supplypooldomain.SelectAnchorSource(pol.Sources, now)
			if anchor != nil {
				item.AnchorCost = anchor.EffectiveCost.StringFixed(2)
				calcPrice := supplypooldomain.CalculateFormulaPrice(
					anchor.EffectiveCost.Decimal,
					pol.MarkupPercent,
					pol.MarkupFixed.Decimal,
					pol.MinPrice.Decimal,
					pol.RoundingMode,
				)
				if !pol.PricingEnabled {
					calcPrice = localSKU.PriceAmount.Decimal
				}
				item.PreviewPrice = calcPrice.StringFixed(2)
				if calcPrice.IsPositive() {
					margin := calcPrice.Sub(anchor.EffectiveCost.Decimal).Div(calcPrice).Mul(decimal.NewFromInt(100))
					item.ProfitMarginPct = margin.StringFixed(1)
				}
			}
			unlim, stk := supplypooldomain.ComputeVisibleStock(*pol, pol.Sources, localSKU.AutoStockAvailable, localSKU.PriceAmount.Decimal, false, now)
			item.UnlimitedStock = unlim
			item.VisibleStock = stk
		}
		items = append(items, item)
	}

	payloadRule, _ := s.repo.GetProductPayloadRule(productID)

	return &ProductPoolOverview{
		Product:     *prod,
		Items:       items,
		PayloadRule: payloadRule,
	}, nil
}

// SaveProductPayloadRule 保存商品级前台零售卡密展示规范化模板规则。
func (s *Service) SaveProductPayloadRule(productID uint, enabled bool, rulesJSON string) (*supplypooldomain.ProductPayloadRule, error) {
	if s == nil || s.catalog == nil || s.repo == nil || productID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	prod, err := s.catalog.GetProductWithSKUs(productID)
	if err != nil {
		return nil, err
	}
	if prod == nil {
		return nil, supplypoolcontract.ErrPoolSKUNotFound
	}
	_, normalizedJSON, valErr := supplypooldomain.ValidateAndNormalizePayloadBranches(rulesJSON, enabled)
	if valErr != nil {
		return nil, fmt.Errorf("%w: %v", supplypoolcontract.ErrInvalidInput, valErr)
	}
	rule := &supplypooldomain.ProductPayloadRule{
		ProductID: productID,
		Enabled:   enabled,
		RulesJSON: normalizedJSON,
	}
	if err := s.repo.UpsertProductPayloadRule(rule); err != nil {
		return nil, err
	}
	return rule, nil
}

// SaveSKUPolicy 保存单个本地 SKU 的供货池策略与加价公式，并按需重算挂牌售价。
func (s *Service) SaveSKUPolicy(input SaveSKUPolicyInput) (*supplypooldomain.PoolSKU, error) {
	localSKU, err := s.catalog.GetSKUByID(input.LocalSKUID)
	if err != nil {
		return nil, err
	}
	if localSKU == nil {
		return nil, supplypoolcontract.ErrPoolSKUNotFound
	}

	ratio := input.AgentStockRatio
	if ratio.LessThanOrEqual(decimal.Zero) || ratio.GreaterThan(decimal.NewFromInt(1)) {
		ratio = decimal.NewFromInt(1)
	}
	minPrice := input.MinPrice
	if minPrice.IsNegative() {
		minPrice = decimal.Zero
	}
	minProfit := input.MinUnitProfit
	if minProfit.IsNegative() {
		minProfit = decimal.Zero
	}

	existing, err := s.repo.GetPoolSKUByLocalSKUID(input.LocalSKUID)
	if err != nil {
		return nil, err
	}
	var anchorID uint
	if existing != nil {
		anchorID = existing.AnchorSourceID
	}

	row := &supplypooldomain.PoolSKU{
		LocalProductID:       localSKU.ProductID,
		LocalSKUID:           localSKU.ID,
		Enabled:              input.Enabled,
		PreferLocalAutoStock: input.PreferLocalAutoStock,
		PricingEnabled:       input.PricingEnabled,
		MarkupPercent:        input.MarkupPercent,
		MarkupFixed:          money.FromDecimal(input.MarkupFixed.Round(2)),
		RoundingMode:         supplypooldomain.NormalizeRoundingMode(input.RoundingMode),
		MinPrice:             money.FromDecimal(minPrice.Round(2)),
		MinUnitProfit:        money.FromDecimal(minProfit.Round(2)),
		AgentStockRatio:      ratio.Round(2),
		AnchorSourceID:       anchorID,
	}
	if err := s.repo.UpsertPoolSKU(row); err != nil {
		return nil, err
	}

	if input.ApplyPriceNow {
		_ = s.recalculateSKUAndProductPrice(localSKU.ID, localSKU.ProductID)
	}
	return s.repo.GetPoolSKUByLocalSKUID(localSKU.ID)
}

// BatchSaveSKUPolicy 批量更新多个本地 SKU 的供货池策略与加价公式。
func (s *Service) BatchSaveSKUPolicy(input BatchSaveSKUPolicyInput) (int, error) {
	if len(input.LocalSKUIDs) == 0 {
		return 0, supplypoolcontract.ErrInvalidInput
	}
	productIDs := make(map[uint]bool)
	updated := 0

	for _, skuID := range input.LocalSKUIDs {
		localSKU, err := s.catalog.GetSKUByID(skuID)
		if err != nil || localSKU == nil {
			continue
		}
		existing, _ := s.repo.GetPoolSKUByLocalSKUID(skuID)
		cur := supplypooldomain.PoolSKU{
			LocalProductID:       localSKU.ProductID,
			LocalSKUID:           localSKU.ID,
			Enabled:              true,
			PreferLocalAutoStock: true,
			PricingEnabled:       true,
			MarkupPercent:        decimal.Zero,
			MarkupFixed:          money.FromDecimal(decimal.Zero),
			RoundingMode:         supplypooldomain.RoundingModeNone,
			MinPrice:             money.FromDecimal(decimal.Zero),
			MinUnitProfit:        money.FromDecimal(decimal.Zero),
			AgentStockRatio:      decimal.NewFromInt(1),
		}
		if existing != nil {
			cur = *existing
			cur.LocalProductID = localSKU.ProductID
		}
		if input.Enabled != nil {
			cur.Enabled = *input.Enabled
		}
		if input.PreferLocalAutoStock != nil {
			cur.PreferLocalAutoStock = *input.PreferLocalAutoStock
		}
		if input.PricingEnabled != nil {
			cur.PricingEnabled = *input.PricingEnabled
		}
		if input.MarkupPercent != nil {
			cur.MarkupPercent = *input.MarkupPercent
		}
		if input.MarkupFixed != nil {
			cur.MarkupFixed = money.FromDecimal(input.MarkupFixed.Round(2))
		}
		if input.RoundingMode != nil {
			cur.RoundingMode = supplypooldomain.NormalizeRoundingMode(*input.RoundingMode)
		}
		if input.MinPrice != nil {
			v := *input.MinPrice
			if v.IsNegative() {
				v = decimal.Zero
			}
			cur.MinPrice = money.FromDecimal(v.Round(2))
		}
		if input.MinUnitProfit != nil {
			v := *input.MinUnitProfit
			if v.IsNegative() {
				v = decimal.Zero
			}
			cur.MinUnitProfit = money.FromDecimal(v.Round(2))
		}
		if input.AgentStockRatio != nil {
			v := *input.AgentStockRatio
			if v.LessThanOrEqual(decimal.Zero) || v.GreaterThan(decimal.NewFromInt(1)) {
				v = decimal.NewFromInt(1)
			}
			cur.AgentStockRatio = v.Round(2)
		}

		if err := s.repo.UpsertPoolSKU(&cur); err != nil {
			continue
		}
		if input.ApplyPriceNow {
			_ = s.recalculateSingleSKUPrice(localSKU.ID)
			productIDs[localSKU.ProductID] = true
		}
		updated++
	}

	for pid := range productIDs {
		_ = s.catalog.RecalcProductMinPrice(pid)
	}
	return updated, nil
}

// AddSource 人工勾选合格上游 SKU 加入指定本地 SKU 的供货池，并立即抓取最新价格库存与重算锚定价。
func (s *Service) AddSource(ctx context.Context, input AddSourceInput) (*supplypooldomain.PoolSource, error) {
	if input.LocalSKUID == 0 || input.ConnectionID == 0 || input.UpstreamProductID == 0 || input.UpstreamSKUID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	localSKU, err := s.catalog.GetSKUByID(input.LocalSKUID)
	if err != nil {
		return nil, err
	}
	if localSKU == nil {
		return nil, supplypoolcontract.ErrPoolSKUNotFound
	}

	// 确保父级 PoolSKU 策略存在
	poolSKU, err := s.repo.GetPoolSKUByLocalSKUID(localSKU.ID)
	if err != nil {
		return nil, err
	}
	if poolSKU == nil {
		poolSKU = &supplypooldomain.PoolSKU{
			LocalProductID:       localSKU.ProductID,
			LocalSKUID:           localSKU.ID,
			Enabled:              true,
			PreferLocalAutoStock: true,
			PricingEnabled:       false, // 首次仅绑源未设公式时默认先不改原零售价，防止 0% 把售价改成成本价！
			RoundingMode:         supplypooldomain.RoundingModeNone,
			AgentStockRatio:      decimal.NewFromInt(1),
		}
		if err := s.repo.UpsertPoolSKU(poolSKU); err != nil {
			return nil, err
		}
		poolSKU, err = s.repo.GetPoolSKUByLocalSKUID(localSKU.ID)
		if err != nil || poolSKU == nil {
			return nil, fmt.Errorf("reload pool sku: %w", err)
		}
	}

	connInfo, adapter, err := s.connections.GetConnection(input.ConnectionID)
	if err != nil || connInfo == nil || adapter == nil {
		return nil, supplypoolcontract.ErrConnectionUnavailable
	}

	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	upProd, err := adapter.GetProduct(reqCtx, input.UpstreamProductID)
	if err != nil || upProd == nil {
		return nil, fmt.Errorf("fetch upstream product %d: %w", input.UpstreamProductID, err)
	}

	var matchedSKU *upstream.UpstreamSKU
	for i := range upProd.SKUs {
		if upProd.SKUs[i].ID == input.UpstreamSKUID {
			matchedSKU = &upProd.SKUs[i]
			break
		}
	}
	if matchedSKU == nil {
		return nil, supplypoolcontract.ErrSourceNotFound
	}

	upPrice, _ := decimal.NewFromString(matchedSKU.PriceAmount)
	effCost := supplypooldomain.ConvertUpstreamCost(upPrice, connInfo.ExchangeRate)
	status := supplypooldomain.SourceStatusActive
	if !upProd.IsActive || !matchedSKU.IsActive {
		status = supplypooldomain.SourceStatusInactive
	}
	ft := strings.ToLower(strings.TrimSpace(upProd.FulfillmentType))
	if ft != constants.FulfillmentTypeAuto {
		ft = constants.FulfillmentTypeManual
	}
	now := time.Now()
	snapshot := buildUpstreamTitleSnapshot(upProd.Title, matchedSKU.SpecValues, matchedSKU.SKUCode)

	src := &supplypooldomain.PoolSource{
		PoolSKUID:               poolSKU.ID,
		LocalSKUID:              localSKU.ID,
		ConnectionID:            connInfo.ID,
		UpstreamProductID:       upProd.ID,
		UpstreamSKUID:           matchedSKU.ID,
		UpstreamTitleSnapshot:   snapshot,
		UpstreamFulfillmentType: ft,
		Tier:                    supplypooldomain.NormalizeTier(input.Tier),
		Enabled:                 input.Enabled,
		UpstreamPrice:           money.FromDecimal(upPrice.Round(2)),
		EffectiveCost:           money.FromDecimal(effCost),
		UpstreamStock:           matchedSKU.StockQuantity,
		UpstreamStatus:          status,
		StockSyncedAt:           &now,
	}
	if err := s.repo.CreateSource(src); err != nil {
		return nil, err
	}

	_ = s.recalculateSKUAndProductPrice(localSKU.ID, localSKU.ProductID)
	return src, nil
}

func (s *Service) UpdateSource(sourceID uint, tier int, enabled bool) (*supplypooldomain.PoolSource, error) {
	src, err := s.repo.GetSourceByID(sourceID)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return nil, supplypoolcontract.ErrSourceNotFound
	}
	src.Tier = supplypooldomain.NormalizeTier(tier)
	src.Enabled = enabled
	if enabled {
		src.CircuitUntil = nil
		src.LastError = ""
	}
	if err := s.repo.UpdateSource(src); err != nil {
		return nil, err
	}
	if skuView, _ := s.catalog.GetSKUByID(src.LocalSKUID); skuView != nil {
		_ = s.recalculateSKUAndProductPrice(skuView.ID, skuView.ProductID)
	}
	return src, nil
}

func (s *Service) RemoveSource(sourceID uint) error {
	src, err := s.repo.GetSourceByID(sourceID)
	if err != nil {
		return err
	}
	if src == nil {
		return supplypoolcontract.ErrSourceNotFound
	}
	if err := s.repo.DeleteSource(sourceID); err != nil {
		return err
	}
	if skuView, _ := s.catalog.GetSKUByID(src.LocalSKUID); skuView != nil {
		_ = s.recalculateSKUAndProductPrice(skuView.ID, skuView.ProductID)
	}
	return nil
}

// SearchUpstreamCandidates 跨所有已启用上游连接按关键词搜索匹配的候选 SKU，按折算成本从低到高排序展示。
func (s *Service) SearchUpstreamCandidates(ctx context.Context, localSKUID uint, connectionID uint, keyword string) ([]supplypoolcontract.UpstreamSearchCandidate, error) {
	conns, err := s.connections.ListActiveConnections()
	if err != nil {
		return nil, err
	}
	var targets []supplypoolcontract.ConnectionInfo
	for _, c := range conns {
		if connectionID > 0 && c.ID != connectionID {
			continue
		}
		targets = append(targets, c)
	}
	if len(targets) == 0 {
		return []supplypoolcontract.UpstreamSearchCandidate{}, nil
	}

	existingSources, _ := s.repo.ListSourcesByLocalSKUID(localSKUID)
	inPool := make(map[string]bool, len(existingSources))
	for _, ex := range existingSources {
		inPool[fmt.Sprintf("%d:%d", ex.ConnectionID, ex.UpstreamSKUID)] = true
	}

	kw := strings.ToLower(strings.TrimSpace(keyword))
	var mu sync.Mutex
	var results []supplypoolcontract.UpstreamSearchCandidate
	var wg sync.WaitGroup

	for _, c := range targets {
		wg.Add(1)
		go func(conn supplypoolcontract.ConnectionInfo) {
			defer wg.Done()
			_, adapter, err := s.connections.GetConnection(conn.ID)
			if err != nil || adapter == nil {
				return
			}
			products, err := fetchConnectionProductsBounded(ctx, adapter, 6)
			if err != nil {
				return
			}
			var localMatches []supplypoolcontract.UpstreamSearchCandidate
			for _, p := range products {
				if !p.IsActive {
					continue
				}
				prodText := strings.ToLower(flattenJSONText(p.Title) + " " + p.Slug)
				hasForm := hasRequiredFields(p.ManualFormSchema)
				ft := strings.ToLower(strings.TrimSpace(p.FulfillmentType))
				if ft != constants.FulfillmentTypeAuto {
					ft = constants.FulfillmentTypeManual
				}
				for _, uSKU := range p.SKUs {
					if !uSKU.IsActive {
						continue
					}
					skuText := strings.ToLower(flattenJSONText(uSKU.SpecValues) + " " + uSKU.SKUCode)
					if kw != "" && !strings.Contains(prodText, kw) && !strings.Contains(skuText, kw) {
						continue
					}
					upPrice, _ := decimal.NewFromString(uSKU.PriceAmount)
					effCost := supplypooldomain.ConvertUpstreamCost(upPrice, conn.ExchangeRate)
					localMatches = append(localMatches, supplypoolcontract.UpstreamSearchCandidate{
						ConnectionID:            conn.ID,
						ConnectionName:          conn.Name,
						ExchangeRate:            conn.ExchangeRate.StringFixed(4),
						UpstreamProductID:       p.ID,
						UpstreamProductTitle:    p.Title,
						UpstreamFulfillmentType: ft,
						HasManualForm:           hasForm,
						UpstreamSKUID:           uSKU.ID,
						UpstreamSKUCode:         uSKU.SKUCode,
						UpstreamSpecValues:      uSKU.SpecValues,
						UpstreamPrice:           upPrice.StringFixed(2),
						EffectiveCost:           effCost.StringFixed(2),
						UpstreamStock:           uSKU.StockQuantity,
						AlreadyInPool:           inPool[fmt.Sprintf("%d:%d", conn.ID, uSKU.ID)],
					})
				}
			}
			mu.Lock()
			results = append(results, localMatches...)
			mu.Unlock()
		}(c)
	}
	wg.Wait()

	sort.SliceStable(results, func(i, j int) bool {
		ci, _ := decimal.NewFromString(results[i].EffectiveCost)
		cj, _ := decimal.NewFromString(results[j].EffectiveCost)
		if !ci.Equal(cj) {
			return ci.LessThan(cj)
		}
		return results[i].UpstreamStock > results[j].UpstreamStock
	})
	if len(results) > 200 {
		results = results[:200]
	}
	return results, nil
}

func (s *Service) ListPlans(filter supplypoolcontract.PlanListFilter) ([]supplypooldomain.PoolPlan, int64, error) {
	return s.repo.ListPlans(filter)
}

func (s *Service) GetPlan(planID uint) (*supplypooldomain.PoolPlan, error) {
	plan, err := s.repo.GetPlanByID(planID)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, supplypoolcontract.ErrPlanNotFound
	}
	return plan, nil
}

func buildUpstreamTitleSnapshot(title map[string]interface{}, spec map[string]interface{}, code string) string {
	t := pickPrimaryLangText(title)
	sp := pickPrimaryLangText(spec)
	if sp == "" && strings.TrimSpace(code) != "" && !strings.EqualFold(strings.TrimSpace(code), "DEFAULT") {
		sp = strings.TrimSpace(code)
	}
	combined := t
	if sp != "" {
		combined = fmt.Sprintf("%s [%s]", t, sp)
	}
	runes := []rune(strings.TrimSpace(combined))
	if len(runes) > 240 {
		return string(runes[:240])
	}
	return string(runes)
}

func pickPrimaryLangText(m map[string]interface{}) string {
	if len(m) == 0 {
		return ""
	}
	for _, key := range []string{"zh-CN", "zh-TW", "en-US", "en"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	var parts []string
	for _, v := range m {
		if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
			parts = append(parts, strings.TrimSpace(str))
		}
	}
	return strings.Join(parts, " / ")
}

func flattenJSONText(m map[string]interface{}) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

func hasRequiredFields(schema map[string]interface{}) bool {
	if len(schema) == 0 {
		return false
	}
	if fields, ok := schema["fields"].([]interface{}); ok && len(fields) > 0 {
		return true
	}
	return false
}
