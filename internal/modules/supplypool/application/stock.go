package application

import (
	"context"
	"time"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/shopspring/decimal"
)

// ResolveStockForRetail 批量计算前台零售视角的池化 SKU 库存。
func (s *Service) ResolveStockForRetail(localSKUIDs []uint) (map[uint]supplypoolcontract.StockSnapshot, error) {
	return s.resolveBatchStock(localSKUIDs, nil, false)
}

// ResolveStockForAgent 批量计算下游代理视角的池化 SKU 库存（按每个代理的实际拿货单价过滤亏本源）。
func (s *Service) ResolveStockForAgent(localSKUIDs []uint, agentUnitPrices map[uint]decimal.Decimal) (map[uint]supplypoolcontract.StockSnapshot, error) {
	return s.resolveBatchStock(localSKUIDs, agentUnitPrices, true)
}

func (s *Service) resolveBatchStock(
	localSKUIDs []uint,
	overrideUnitPrices map[uint]decimal.Decimal,
	forAgent bool,
) (map[uint]supplypoolcontract.StockSnapshot, error) {
	result := make(map[uint]supplypoolcontract.StockSnapshot, len(localSKUIDs))
	if s == nil || s.repo == nil || len(localSKUIDs) == 0 {
		return result, nil
	}

	policies, err := s.repo.ListPoolSKUsByLocalSKUIDs(localSKUIDs)
	if err != nil || len(policies) == 0 {
		return result, err
	}

	pooledIDs := make([]uint, 0, len(policies))
	for _, pol := range policies {
		if pol.Enabled && len(pol.Sources) > 0 {
			pooledIDs = append(pooledIDs, pol.LocalSKUID)
		}
	}
	if len(pooledIDs) == 0 {
		return result, nil
	}

	var autoCounts map[uint]int64
	if s.catalog != nil {
		autoCounts, _ = s.catalog.CountAvailableCardSecretsBatch(pooledIDs)
	}

	now := time.Now()
	for _, pol := range policies {
		if !pol.Enabled || len(pol.Sources) == 0 {
			continue
		}
		unitPrice := decimal.Zero
		if overrideUnitPrices != nil {
			unitPrice = overrideUnitPrices[pol.LocalSKUID]
		} else if s.catalog != nil {
			if skuView, _ := s.catalog.GetSKUByID(pol.LocalSKUID); skuView != nil {
				unitPrice = skuView.PriceAmount.Decimal
			}
		}
		unlimited, avail := supplypooldomain.ComputeVisibleStock(
			pol,
			pol.Sources,
			autoCounts[pol.LocalSKUID],
			unitPrice,
			forAgent,
			now,
		)
		result[pol.LocalSKUID] = supplypoolcontract.StockSnapshot{
			Pooled:    true,
			Unlimited: unlimited,
			Available: avail,
		}
	}
	return result, nil
}

// HasActivePooledSKU 判断指定本地商品是否包含已启用且配置了候选货源的池化 SKU。
func (s *Service) HasActivePooledSKU(productID uint) (bool, error) {
	if s == nil || s.repo == nil || productID == 0 {
		return false, nil
	}
	policies, err := s.repo.ListPoolSKUsByProductID(productID)
	if err != nil {
		return false, err
	}
	for _, pol := range policies {
		if !pol.Enabled {
			continue
		}
		for _, src := range pol.Sources {
			if src.Enabled && src.UpstreamStatus != supplypooldomain.SourceStatusDeleted {
				return true, nil
			}
		}
	}
	return false, nil
}

// IsSKUPooled 判断单个本地 SKU 是否启用了有效供货池候选源。
func (s *Service) IsSKUPooled(localSKUID uint) (bool, error) {
	if s == nil || s.repo == nil || localSKUID == 0 {
		return false, nil
	}
	pol, err := s.repo.GetPoolSKUByLocalSKUID(localSKUID)
	if err != nil || pol == nil || !pol.Enabled {
		return false, err
	}
	for _, src := range pol.Sources {
		if src.Enabled && src.UpstreamStatus != supplypooldomain.SourceStatusDeleted {
			return true, nil
		}
	}
	return false, nil
}

// ListActivePooledSKUsByProductIDs 批量获取指定商品集合下所有已启用供货池的本地 SKU 及其当前有效锚定成本（单次查询防 N+1）。
// 若 productIDs 为空则返回全站所有已启用池化商品的映射。
func (s *Service) ListActivePooledSKUsByProductIDs(productIDs []uint) (map[uint]map[uint]decimal.Decimal, error) {
	out := make(map[uint]map[uint]decimal.Decimal)
	if s == nil || s.repo == nil {
		return out, nil
	}
	var filterSet map[uint]struct{}
	if len(productIDs) > 0 {
		filterSet = make(map[uint]struct{}, len(productIDs))
		for _, pid := range productIDs {
			if pid > 0 {
				filterSet[pid] = struct{}{}
			}
		}
	}
	policies, err := s.repo.ListAllEnabledPoolSKUs()
	if err != nil {
		return out, err
	}
	now := time.Now()
	for _, pol := range policies {
		if !pol.Enabled || pol.LocalProductID == 0 || pol.LocalSKUID == 0 {
			continue
		}
		if filterSet != nil {
			if _, ok := filterSet[pol.LocalProductID]; !ok {
				continue
			}
		}
		hasValidSource := false
		minEnabledCost := decimal.Zero
		for _, src := range pol.Sources {
			if !src.Enabled || src.UpstreamStatus == supplypooldomain.SourceStatusDeleted {
				continue
			}
			hasValidSource = true
			if src.EffectiveCost.Decimal.IsPositive() && (minEnabledCost.IsZero() || src.EffectiveCost.Decimal.LessThan(minEnabledCost)) {
				minEnabledCost = src.EffectiveCost.Decimal
			}
		}
		if !hasValidSource {
			continue
		}
		effCost := minEnabledCost
		if anchor := supplypooldomain.SelectAnchorSource(pol.Sources, now); anchor != nil && anchor.EffectiveCost.Decimal.IsPositive() {
			effCost = anchor.EffectiveCost.Decimal
		}
		if out[pol.LocalProductID] == nil {
			out[pol.LocalProductID] = make(map[uint]decimal.Decimal)
		}
		out[pol.LocalProductID][pol.LocalSKUID] = effCost
	}
	return out, nil
}

// ResolveInternalTransferPrice 计算内部共享主仓划拨单价：优先采用供货池实时锚定成本，否则回退本地 SKU 基准成本（0 成本按 0.01 名义凭证价）。
func (s *Service) ResolveInternalTransferPrice(localSKUID uint, fallbackCost decimal.Decimal) decimal.Decimal {
	cost := fallbackCost
	if s != nil && localSKUID > 0 {
		if poolCost := s.resolveSKUEffectiveCost(localSKUID); poolCost.IsPositive() {
			cost = poolCost
		}
	}
	return supplypooldomain.ResolveInternalWarehouseTransferPrice(cost)
}

// CheckOrderEligibility 下单前对池化 SKU 执行库存与整单毛利守卫预检。
// 返回 pooled=false 表示该 SKU 未启用供货池，调用方应走商品原有的本地 auto / manual 校验。
func (s *Service) CheckOrderEligibility(ctx context.Context, localSKUID uint, quantity int, buyerUnitPrice decimal.Decimal) (bool, error) {
	if s == nil || s.repo == nil || localSKUID == 0 || quantity <= 0 {
		return false, nil
	}
	pol, err := s.repo.GetPoolSKUByLocalSKUID(localSKUID)
	if err != nil {
		return false, nil
	}
	if pol == nil || !pol.Enabled || len(pol.Sources) == 0 {
		return false, nil
	}

	if ok := s.canFulfillProfitably(pol, quantity, buyerUnitPrice); ok {
		return true, nil
	}

	// 本地缓存显示可盈利库存不足时，实时拉一次该 SKU 候选源最新库存（防止上游刚补货被缓存误拦）
	preCheckEnabled := true
	if s.settings != nil {
		if cfg, cfgErr := s.settings.GetUpstreamSyncConfig("5m"); cfgErr == nil {
			preCheckEnabled = cfg.PreOrderStockCheckEnabled
		}
	}
	if !preCheckEnabled {
		return true, nil
	}

	_ = s.SyncPoolSKU(ctx, localSKUID)
	refreshed, err := s.repo.GetPoolSKUByLocalSKUID(localSKUID)
	if err != nil || refreshed == nil {
		return true, nil
	}
	if s.canFulfillProfitably(refreshed, quantity, buyerUnitPrice) {
		return true, nil
	}
	return true, supplypoolcontract.ErrStockInsufficient
}

func (s *Service) canFulfillProfitably(pol *supplypooldomain.PoolSKU, quantity int, buyerUnitPrice decimal.Decimal) bool {
	var localCards int64
	if pol.PreferLocalAutoStock && s.catalog != nil {
		localCards, _ = s.catalog.CountAvailableCardSecrets(pol.LocalProductID, pol.LocalSKUID)
	}
	if localCards >= int64(quantity) {
		return true
	}

	remNeed := quantity - int(localCards)
	totalRevenue := buyerUnitPrice.Mul(decimal.NewFromInt(int64(quantity))).Round(2)
	minProfit := pol.MinUnitProfit.Decimal
	if minProfit.IsNegative() {
		minProfit = decimal.Zero
	}
	minProfitTotal := minProfit.Mul(decimal.NewFromInt(int64(quantity))).Round(2)
	budget := totalRevenue.Sub(minProfitTotal)
	// 本地卡密已占用部分无需再付上游采购款，全部实收预算可用于覆盖剩余待采分片
	_, allocQty, _ := supplypooldomain.AllocateWaterFillingLegs(remNeed, budget, pol.Sources, nil, time.Now())
	return allocQty >= remNeed
}
