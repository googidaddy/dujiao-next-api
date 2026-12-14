package application

import (
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type SaveAgentTierInput struct {
	ID                  uint
	NameJSON            jsonmap.JSON
	Slug                string
	SortOrder           int
	SpendThreshold      decimal.Decimal
	RechargeThreshold   decimal.Decimal
	DefaultDiscountRate decimal.Decimal
	IsActive            bool
}

type SaveAgentTierPriceItem struct {
	AgentTierID   uint
	SKUID         uint
	PricingMode   string
	FixedPrice    decimal.Decimal
	MarkupPercent decimal.Decimal
	MarkupFixed   decimal.Decimal
	RoundingMode  string
	MinPrice      decimal.Decimal
}

type ClearAgentTierPriceItem struct {
	AgentTierID uint
	SKUID       uint
}

type ProductAgentSKUMatrixRow struct {
	LocalSKU      supplypoolcontract.LocalSKUView   `json:"local_sku"`
	Pooled        bool                              `json:"pooled"`
	EffectiveCost string                            `json:"effective_cost"`
	VisibleStock  int64                             `json:"visible_stock"`
	Unlimited     bool                              `json:"unlimited_stock"`
	TierPrices    []supplypooldomain.AgentTierPrice `json:"tier_prices"`
}

type ProductAgentMatrixView struct {
	Product supplypoolcontract.LocalProductView `json:"product"`
	Tiers   []supplypooldomain.AgentTier        `json:"tiers"`
	Items   []ProductAgentSKUMatrixRow          `json:"items"`
}

type PooledProductBadge struct {
	ProductID      uint `json:"product_id"`
	PooledSKUCount int  `json:"pooled_sku_count"`
}

func (s *Service) ListAgentTiers(onlyActive bool) ([]supplypooldomain.AgentTier, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	return s.repo.ListAgentTiers(onlyActive)
}

func (s *Service) SaveAgentTier(input SaveAgentTierInput) (*supplypooldomain.AgentTier, error) {
	if s == nil || s.repo == nil {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	slug := strings.TrimSpace(input.Slug)
	if slug == "" || len(input.NameJSON) == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	existingSlug, err := s.repo.GetAgentTierBySlug(slug)
	if err != nil {
		return nil, err
	}
	if existingSlug != nil && existingSlug.ID != input.ID {
		return nil, supplypoolcontract.ErrAgentTierSlugExists
	}

	spend := input.SpendThreshold
	if spend.IsNegative() {
		spend = decimal.Zero
	}
	recharge := input.RechargeThreshold
	if recharge.IsNegative() {
		recharge = decimal.Zero
	}
	rate := input.DefaultDiscountRate
	if rate.LessThanOrEqual(decimal.Zero) || rate.GreaterThan(decimal.NewFromInt(100)) {
		rate = decimal.NewFromInt(100)
	}

	if input.ID > 0 {
		cur, err := s.repo.GetAgentTierByID(input.ID)
		if err != nil {
			return nil, err
		}
		if cur == nil {
			return nil, supplypoolcontract.ErrAgentTierNotFound
		}
		cur.NameJSON = input.NameJSON
		cur.Slug = slug
		cur.SortOrder = input.SortOrder
		cur.SpendThreshold = money.FromDecimal(spend.Round(2))
		cur.RechargeThreshold = money.FromDecimal(recharge.Round(2))
		cur.DefaultDiscountRate = rate.Round(2)
		cur.IsActive = input.IsActive
		if err := s.repo.UpdateAgentTier(cur); err != nil {
			return nil, err
		}
		return s.repo.GetAgentTierByID(cur.ID)
	}

	row := &supplypooldomain.AgentTier{
		NameJSON:            input.NameJSON,
		Slug:                slug,
		SortOrder:           input.SortOrder,
		SpendThreshold:      money.FromDecimal(spend.Round(2)),
		RechargeThreshold:   money.FromDecimal(recharge.Round(2)),
		DefaultDiscountRate: rate.Round(2),
		IsActive:            input.IsActive,
	}
	if err := s.repo.CreateAgentTier(row); err != nil {
		return nil, err
	}
	return row, nil
}

func (s *Service) DeleteAgentTier(id uint) error {
	if s == nil || s.repo == nil || id == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	existing, err := s.repo.GetAgentTierByID(id)
	if err != nil {
		return err
	}
	if existing == nil {
		return supplypoolcontract.ErrAgentTierNotFound
	}
	return s.repo.DeleteAgentTier(id)
}

// GetProductAgentMatrix 获取单个商品的 API 暴露状态、全部代理阶梯及每个 SKU 的阶梯拿货价矩阵。
func (s *Service) GetProductAgentMatrix(productID uint) (*ProductAgentMatrixView, error) {
	if s == nil || s.repo == nil || s.catalog == nil || productID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	prod, err := s.catalog.GetProductWithSKUs(productID)
	if err != nil {
		return nil, err
	}
	if prod == nil {
		return nil, supplypoolcontract.ErrPoolSKUNotFound
	}

	tiers, err := s.repo.ListAgentTiers(false)
	if err != nil {
		return nil, err
	}
	tierPrices, err := s.repo.ListAgentTierPricesByProduct(productID)
	if err != nil {
		return nil, err
	}
	pricesBySKU := make(map[uint][]supplypooldomain.AgentTierPrice)
	for _, tp := range tierPrices {
		pricesBySKU[tp.SKUID] = append(pricesBySKU[tp.SKUID], tp)
	}

	policies, _ := s.repo.ListPoolSKUsByProductID(productID)
	polBySKU := make(map[uint]*supplypooldomain.PoolSKU, len(policies))
	for i := range policies {
		polBySKU[policies[i].LocalSKUID] = &policies[i]
	}

	now := time.Now()
	rows := make([]ProductAgentSKUMatrixRow, 0, len(prod.SKUs))
	for _, sku := range prod.SKUs {
		effCost := sku.CostPriceAmount.Decimal
		pooled := false
		var visStock int64 = sku.AutoStockAvailable
		unlim := false
		if prod.FulfillmentType == constants.FulfillmentTypeManual {
			if sku.ManualStockTotal < 0 {
				unlim = true
				visStock = -1
			} else {
				visStock = int64(sku.ManualStockTotal)
			}
		}
		if pol, ok := polBySKU[sku.ID]; ok && pol.Enabled && len(pol.Sources) > 0 {
			pooled = true
			if anchor := supplypooldomain.SelectAnchorSource(pol.Sources, now); anchor != nil {
				effCost = anchor.EffectiveCost.Decimal
			}
			unlim, visStock = supplypooldomain.ComputeVisibleStock(*pol, pol.Sources, sku.AutoStockAvailable, sku.PriceAmount.Decimal, false, now)
		}
		tpList := pricesBySKU[sku.ID]
		if tpList == nil {
			tpList = []supplypooldomain.AgentTierPrice{}
		}
		rows = append(rows, ProductAgentSKUMatrixRow{
			LocalSKU:      sku,
			Pooled:        pooled,
			EffectiveCost: effCost.StringFixed(2),
			VisibleStock:  visStock,
			Unlimited:     unlim,
			TierPrices:    tpList,
		})
	}

	return &ProductAgentMatrixView{
		Product: *prod,
		Tiers:   tiers,
		Items:   rows,
	}, nil
}

// BatchSaveAgentTierPrices 批量保存某商品下各 SKU × 代理等级的固定价或动态成本加价规则，并即时计算生效单价。
func (s *Service) BatchSaveAgentTierPrices(
	productID uint,
	items []SaveAgentTierPriceItem,
	clears []ClearAgentTierPriceItem,
) (int, error) {
	if s == nil || s.repo == nil || s.catalog == nil || productID == 0 {
		return 0, supplypoolcontract.ErrInvalidInput
	}
	prod, err := s.catalog.GetProductWithSKUs(productID)
	if err != nil {
		return 0, err
	}
	if prod == nil {
		return 0, supplypoolcontract.ErrPoolSKUNotFound
	}
	skuMap := make(map[uint]supplypoolcontract.LocalSKUView, len(prod.SKUs))
	for _, sku := range prod.SKUs {
		skuMap[sku.ID] = sku
	}

	policies, _ := s.repo.ListPoolSKUsByProductID(productID)
	anchorCostBySKU := make(map[uint]decimal.Decimal)
	now := time.Now()
	for _, pol := range policies {
		if pol.Enabled {
			if anchor := supplypooldomain.SelectAnchorSource(pol.Sources, now); anchor != nil {
				anchorCostBySKU[pol.LocalSKUID] = anchor.EffectiveCost.Decimal
			}
		}
	}

	for _, clr := range clears {
		if clr.AgentTierID > 0 && clr.SKUID > 0 {
			_ = s.repo.DeleteAgentTierPrice(clr.AgentTierID, clr.SKUID)
		}
	}

	toUpsert := make([]supplypooldomain.AgentTierPrice, 0, len(items))
	for _, in := range items {
		sku, ok := skuMap[in.SKUID]
		if !ok || in.AgentTierID == 0 {
			continue
		}
		baseCost := sku.CostPriceAmount.Decimal
		if ac, hasAC := anchorCostBySKU[sku.ID]; hasAC && ac.IsPositive() {
			baseCost = ac
		}
		mode := supplypooldomain.NormalizeAgentPricingMode(in.PricingMode)
		minPrice := in.MinPrice
		if minPrice.IsNegative() {
			minPrice = decimal.Zero
		}
		fixedPrice := in.FixedPrice
		if fixedPrice.IsNegative() {
			fixedPrice = decimal.Zero
		}
		rounding := supplypooldomain.NormalizeRoundingMode(in.RoundingMode)
		computed := supplypooldomain.CalculateAgentTierComputedPrice(
			mode,
			fixedPrice,
			baseCost,
			in.MarkupPercent,
			in.MarkupFixed,
			minPrice,
			rounding,
		)
		if computed.LessThanOrEqual(decimal.Zero) {
			continue
		}
		// 成本底线防倒挂守卫：若基准成本 > 0 且后台配置的代理结算单价低于成本，直接拦截防误填低价被刷穿
		if supplypooldomain.IsBelowCostFloor(computed, baseCost) {
			return 0, fmt.Errorf("%w: SKU #%d 代理价 %s 低于有效成本 %s", supplypoolcontract.ErrAgentPriceBelowCost, sku.ID, computed.StringFixed(2), baseCost.StringFixed(2))
		}
		toUpsert = append(toUpsert, supplypooldomain.AgentTierPrice{
			AgentTierID:   in.AgentTierID,
			ProductID:     productID,
			SKUID:         sku.ID,
			PricingMode:   mode,
			FixedPrice:    money.FromDecimal(fixedPrice.Round(2)),
			MarkupPercent: in.MarkupPercent.Round(4),
			MarkupFixed:   money.FromDecimal(in.MarkupFixed.Round(2)),
			RoundingMode:  rounding,
			MinPrice:      money.FromDecimal(minPrice.Round(2)),
			ComputedPrice: money.FromDecimal(computed),
		})
	}

	if len(toUpsert) > 0 {
		if err := s.repo.BatchUpsertAgentTierPrices(toUpsert); err != nil {
			return 0, err
		}
	}
	return len(toUpsert), nil
}

func (s *Service) SetProductUpstreamExposure(productID uint, productEnabled *bool, skuEnabled map[uint]bool, skuPolicies []supplypoolcontract.SKUAgentExposureItem) error {
	if s == nil || s.catalog == nil {
		return supplypoolcontract.ErrInvalidInput
	}
	if len(skuPolicies) > 0 {
		if skuEnabled == nil {
			skuEnabled = make(map[uint]bool, len(skuPolicies))
		}
		extItems := make([]supplypooldomain.AgentSKUPolicy, 0, len(skuPolicies))
		for _, it := range skuPolicies {
			if it.SKUID == 0 {
				continue
			}
			if it.UpstreamEnabled != nil {
				skuEnabled[it.SKUID] = *it.UpstreamEnabled
			}
			extItems = append(extItems, supplypooldomain.AgentSKUPolicy{
				ProductID:             productID,
				SKUID:                 it.SKUID,
				AgentDisplayName:      it.AgentDisplayName,
				StockPolicy:           it.StockPolicy,
				RedemptionURLOverride: it.RedemptionURLOverride,
			})
		}
		if s.repo != nil && len(extItems) > 0 {
			if err := s.repo.BatchUpsertAgentSKUPolicies(productID, extItems); err != nil {
				return err
			}
		}
	}
	return s.catalog.SetProductUpstreamExposure(productID, productEnabled, skuEnabled)
}

func (s *Service) BatchSetProductsUpstreamEnabled(productIDs []uint, enabled bool) (int64, error) {
	if s == nil || s.catalog == nil {
		return 0, supplypoolcontract.ErrInvalidInput
	}
	return s.catalog.BatchSetProductsUpstreamEnabled(productIDs, enabled)
}

// ListPooledProductBadges 返回所有包含已启用池化 SKU 的本地商品及其池化 SKU 数量，供远程搜索选择器快速筛选与标记。
func (s *Service) ListPooledProductBadges() ([]PooledProductBadge, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	rows, err := s.repo.ListAllEnabledPoolSKUs()
	if err != nil {
		return nil, err
	}
	counts := make(map[uint]int)
	for _, r := range rows {
		if len(r.Sources) > 0 {
			counts[r.LocalProductID]++
		}
	}
	out := make([]PooledProductBadge, 0, len(counts))
	for pid, cnt := range counts {
		out = append(out, PooledProductBadge{ProductID: pid, PooledSKUCount: cnt})
	}
	return out, nil
}

// recalculateAgentTierPricesForSKU 在供货池同步或本地成本变更后自动联动刷新该 SKU 下所有 cost_markup 模式的代理阶梯拿货价。
func (s *Service) recalculateAgentTierPricesForSKU(localSKUID uint, anchorCost decimal.Decimal) {
	if s == nil || s.repo == nil || s.catalog == nil || localSKUID == 0 {
		return
	}
	rows, err := s.repo.ListAgentTierPricesBySKUIDs([]uint{localSKUID})
	if err != nil || len(rows) == 0 {
		return
	}
	baseCost := anchorCost
	if baseCost.LessThanOrEqual(decimal.RequireFromString("0.05")) {
		if sku, sErr := s.catalog.GetSKUByID(localSKUID); sErr == nil && sku != nil && sku.CostPriceAmount.Decimal.GreaterThan(baseCost) {
			baseCost = sku.CostPriceAmount.Decimal
		}
	}
	if baseCost.LessThanOrEqual(decimal.Zero) {
		return
	}

	var updates []supplypooldomain.AgentTierPrice
	for _, r := range rows {
		if r.PricingMode != supplypooldomain.AgentPricingModeCostMarkup {
			continue
		}
		nextPrice := supplypooldomain.CalculateAgentTierComputedPrice(
			r.PricingMode,
			r.FixedPrice.Decimal,
			baseCost,
			r.MarkupPercent,
			r.MarkupFixed.Decimal,
			r.MinPrice.Decimal,
			r.RoundingMode,
		)
		if nextPrice.IsPositive() && !nextPrice.Equal(r.ComputedPrice.Decimal) {
			r.ComputedPrice = money.FromDecimal(nextPrice)
			updates = append(updates, r)
		}
	}
	if len(updates) > 0 {
		_ = s.repo.BatchUpsertAgentTierPrices(updates)
	}
}

// ResolveAgentCatalogPrice 计算下游代理在 /api/v1/upstream/* 目录中看到的单价（与站内零售会员体系完全隔离）。
func (s *Service) ResolveAgentCatalogPrice(
	userID, credentialID, productID, skuID uint,
	basePrice decimal.Decimal,
	userExclusivePrice decimal.Decimal,
	hasUserExclusive bool,
) (decimal.Decimal, bool) {
	price, _, _, src := s.ResolveAgentOrderPrice(userID, credentialID, productID, skuID, basePrice, userExclusivePrice, hasUserExclusive)
	return price, src != supplypooldomain.AgentPriceSourceRetail && price.LessThan(basePrice.Round(2))
}

// ResolveAgentOrderPrice 计算下游代理通过 API 下单时的真实结算单价，并返回命中的代理等级快照。
func (s *Service) ResolveAgentOrderPrice(
	userID, credentialID, _ /* productID */, skuID uint,
	basePrice decimal.Decimal,
	userExclusivePrice decimal.Decimal,
	hasUserExclusive bool,
) (price decimal.Decimal, tierID uint, tierName string, source string) {
	if s == nil || s.repo == nil || userID == 0 {
		p, _, src := supplypooldomain.ResolveAgentUnitPrice(basePrice, nil, nil, userExclusivePrice, hasUserExclusive)
		return p, 0, "", src
	}

	var matchedTier *supplypooldomain.AgentTier
	if s.trace != nil {
		if buyerCtx, err := s.trace.GetAgentBuyerContext(userID, credentialID); err == nil && buyerCtx != nil && buyerCtx.CredentialActive {
			tiers, tErr := s.repo.ListAgentTiers(true)
			if tErr == nil && len(tiers) > 0 {
				matchedTier = supplypooldomain.MatchHighestAgentTier(tiers, buyerCtx.TotalSpent, buyerCtx.TotalRecharged, buyerCtx.OverrideAgentTierID)
			}
		}
	}

	var tierPrice *supplypooldomain.AgentTierPrice
	if matchedTier != nil && skuID > 0 {
		tp, _ := s.repo.GetAgentTierPrice(matchedTier.ID, skuID)
		tierPrice = tp
	}

	unitPrice, _, hitSource := supplypooldomain.ResolveAgentUnitPrice(basePrice, matchedTier, tierPrice, userExclusivePrice, hasUserExclusive)
	// 线上实时成本底线防倒挂守卫：若上游或本地基准成本突涨超过代理价，抬升至有效成本底线（不超过原零售价时按成本保底）
	if skuID > 0 {
		effCost := s.resolveSKUEffectiveCost(skuID)
		if supplypooldomain.IsBelowCostFloor(unitPrice, effCost) {
			floor := effCost.Round(2)
			if floor.GreaterThan(basePrice.Round(2)) && basePrice.IsPositive() {
				floor = basePrice.Round(2)
			}
			unitPrice = floor
			hitSource = "cost_floor_guard"
		}
	}
	if matchedTier != nil {
		return unitPrice, matchedTier.ID, pickPrimaryLangText(matchedTier.NameJSON), hitSource
	}
	return unitPrice, 0, "", hitSource
}

func (s *Service) resolveSKUEffectiveCost(skuID uint) decimal.Decimal {
	if s == nil || skuID == 0 {
		return decimal.Zero
	}
	if s.repo != nil {
		if pol, err := s.repo.GetPoolSKUByLocalSKUID(skuID); err == nil && pol != nil && pol.Enabled && len(pol.Sources) > 0 {
			if anchor := supplypooldomain.SelectAnchorSource(pol.Sources, time.Now()); anchor != nil && anchor.EffectiveCost.Decimal.IsPositive() {
				return anchor.EffectiveCost.Decimal
			}
		}
	}
	if s.catalog != nil {
		if sku, err := s.catalog.GetSKUByID(skuID); err == nil && sku != nil && sku.CostPriceAmount.Decimal.IsPositive() {
			return sku.CostPriceAmount.Decimal
		}
	}
	return decimal.Zero
}

func (s *Service) ListOrderTraceSummaries(orderIDs []uint) (map[uint]supplypoolcontract.OrderTraceSummary, error) {
	if s == nil || s.trace == nil || len(orderIDs) == 0 {
		return map[uint]supplypoolcontract.OrderTraceSummary{}, nil
	}
	tiers, _ := s.repo.ListAgentTiers(false)
	return s.trace.ListOrderTraceSummaries(orderIDs, s.connectionNameMap(), tiers)
}

func (s *Service) GetOrderTrace(orderID uint) (*supplypoolcontract.OrderTraceView, error) {
	if s == nil || s.trace == nil || orderID == 0 {
		return nil, nil
	}
	tiers, _ := s.repo.ListAgentTiers(false)
	return s.trace.GetOrderTraceBundle(orderID, s.connectionNameMap(), tiers)
}

func (s *Service) GetAgentOperationsOverview(window string) (*supplypoolcontract.AgentOperationsOverview, error) {
	if s == nil || s.trace == nil {
		return &supplypoolcontract.AgentOperationsOverview{}, nil
	}
	tiers, _ := s.repo.ListAgentTiers(false)
	return s.trace.GetAgentOperationsOverview(window, tiers)
}

func (s *Service) GetAgentOperationDetail(credentialID uint) (*supplypoolcontract.AgentOperationDetail, error) {
	if s == nil || s.trace == nil || credentialID == 0 {
		return nil, nil
	}
	tiers, _ := s.repo.ListAgentTiers(false)
	return s.trace.GetAgentOperationDetail(credentialID, tiers)
}

func (s *Service) connectionNameMap() map[uint]string {
	out := make(map[uint]string)
	if s == nil || s.connections == nil {
		return out
	}
	conns, err := s.connections.ListActiveConnections()
	if err != nil {
		return out
	}
	for _, c := range conns {
		out[c.ID] = c.Name
	}
	return out
}

func (s *Service) GetApiCredentialPolicy() (settingsintegration.ApiCredentialConfig, error) {
	if s == nil || s.settings == nil {
		return settingsintegration.DefaultApiCredentialConfig(), nil
	}
	return s.settings.GetApiCredentialConfig()
}

func (s *Service) SaveApiCredentialPolicy(input settingsintegration.ApiCredentialConfig) (settingsintegration.ApiCredentialConfig, error) {
	if s == nil || s.settings == nil {
		return settingsintegration.DefaultApiCredentialConfig(), supplypoolcontract.ErrInvalidInput
	}
	prev, _ := s.settings.GetApiCredentialConfig()
	norm := settingsintegration.NormalizeApiCredentialConfig(input)
	// 当启用公告且标题/正文变更（或此前版本号为 0）时，自动推进秒级版本号以便客户端重新弹窗触达
	if norm.AnnouncementEnabled && (norm.AnnouncementTitle != prev.AnnouncementTitle || norm.AnnouncementMarkdown != prev.AnnouncementMarkdown || prev.AnnouncementVersion == 0) {
		nextVer := time.Now().Unix()
		if nextVer <= prev.AnnouncementVersion {
			nextVer = prev.AnnouncementVersion + 1
		}
		norm.AnnouncementVersion = nextVer
	} else if norm.AnnouncementVersion == 0 {
		norm.AnnouncementVersion = prev.AnnouncementVersion
	}
	encoded := settingsintegration.EncodeApiCredentialConfig(norm)
	_, err := s.settings.Update(constants.SettingKeyApiCredentialConfig, map[string]interface{}(encoded))
	return norm, err
}
