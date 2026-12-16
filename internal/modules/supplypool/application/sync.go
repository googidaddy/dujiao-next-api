package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

const (
	fullSyncWindow                     = 24 * time.Hour
	DefaultUpstreamLowBalanceThreshold = "30.00"
	upstreamBalanceProbeInterval       = 15 * time.Minute
	upstreamLowBalanceAlertCooldown    = 6 * time.Hour
)

// SyncAll 按连接批量同步供货池全部候选源库存与成本，并自动按锚定源重算本地 SKU 售价。
func (s *Service) SyncAll(cfg settingsintegration.UpstreamSyncConfig) error {
	if s == nil || s.repo == nil || s.connections == nil {
		return nil
	}
	ctx := context.Background()
	const lockKey = "supplypool:sync_stock_running"
	if locked, err := cache.SetNX(ctx, lockKey, "1", 20*time.Minute); err == nil && !locked {
		return nil
	}
	defer cache.Del(ctx, lockKey)

	sources, err := s.repo.ListAllActiveSources()
	if err != nil || len(sources) == 0 {
		return err
	}

	byConn := make(map[uint][]supplypooldomain.PoolSource)
	for _, src := range sources {
		byConn[src.ConnectionID] = append(byConn[src.ConnectionID], src)
	}

	concurrency := cfg.SyncConnConcurrency
	if concurrency <= 0 {
		concurrency = 3
	}
	pageSize := cfg.SyncPageSize
	if pageSize <= 0 || pageSize > 50 {
		pageSize = 50
	}
	maxPages := cfg.SyncMaxPages
	if maxPages <= 0 {
		maxPages = 200
	}

	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	affectedSKUs := make(map[uint]bool)

	for connID, connSources := range byConn {
		wg.Add(1)
		sem <- struct{}{}
		go func(cID uint, srcList []supplypooldomain.PoolSource) {
			defer wg.Done()
			defer func() { <-sem }()
			touched, syncErr := s.syncConnectionSources(ctx, cID, srcList, pageSize, maxPages)
			mu.Lock()
			for skuID := range touched {
				affectedSKUs[skuID] = true
			}
			if syncErr != nil {
				errs = append(errs, syncErr)
			}
			mu.Unlock()
		}(connID, connSources)
	}
	wg.Wait()

	productIDs := make(map[uint]bool)
	for skuID := range affectedSKUs {
		if pid := s.recalculateSingleSKUPriceReturnProduct(skuID); pid > 0 {
			productIDs[pid] = true
		}
	}
	for pid := range productIDs {
		_ = s.catalog.RecalcProductMinPrice(pid)
	}

	return errors.Join(errs...)
}

func (s *Service) syncConnectionSources(
	ctx context.Context,
	connectionID uint,
	sources []supplypooldomain.PoolSource,
	pageSize, maxPages int,
) (map[uint]bool, error) {
	touchedSKUs := make(map[uint]bool)
	connInfo, adapter, err := s.connections.GetConnection(connectionID)
	if err != nil || connInfo == nil || adapter == nil {
		return touchedSKUs, fmt.Errorf("open connection %d: %w", connectionID, err)
	}

	lastSyncKey := fmt.Sprintf("supplypool:last_sync:%d", connectionID)
	lastFullKey := fmt.Sprintf("supplypool:last_full_sync:%d", connectionID)
	var updatedAfter *time.Time
	if raw, err := cache.GetString(ctx, lastSyncKey); err == nil && raw != "" {
		if parsed, pErr := time.Parse(time.RFC3339, raw); pErr == nil {
			safe := parsed.Add(-1 * time.Minute)
			updatedAfter = &safe
		}
	}
	if updatedAfter != nil {
		if fullRaw, err := cache.GetString(ctx, lastFullKey); err == nil && fullRaw != "" {
			if parsed, pErr := time.Parse(time.RFC3339, fullRaw); pErr == nil && time.Since(parsed) >= fullSyncWindow {
				updatedAfter = nil
			}
		} else {
			updatedAfter = nil
		}
	}

	startAt := time.Now()
	upstreamMap := make(map[uint]upstream.UpstreamProduct)
	includesInactive := false
	fetchComplete := false
	page := 1

	for {
		reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		res, reqErr := adapter.ListProducts(reqCtx, upstream.ListProductsOpts{
			Page:            page,
			PageSize:        pageSize,
			UpdatedAfter:    updatedAfter,
			IncludeInactive: true,
		})
		cancel()
		if reqErr != nil {
			if updatedAfter != nil {
				updatedAfter = nil
				page = 1
				upstreamMap = make(map[uint]upstream.UpstreamProduct)
				continue
			}
			return touchedSKUs, reqErr
		}
		if page == 1 {
			includesInactive = res.IncludesInactive
		}
		for _, item := range res.Items {
			upstreamMap[item.ID] = item
		}
		if len(upstreamMap) >= res.Total {
			fetchComplete = true
			break
		}
		if len(res.Items) == 0 || page >= maxPages {
			break
		}
		page++
	}

	isFull := updatedAfter == nil
	if !isFull && len(upstreamMap) == 0 {
		_ = cache.SetString(ctx, lastSyncKey, startAt.Format(time.RFC3339), 48*time.Hour)
		return touchedSKUs, nil
	}

	now := time.Now()
	for i := range sources {
		src := sources[i]
		upProd, found := upstreamMap[src.UpstreamProductID]
		if !found {
			if !isFull {
				continue
			}
			if includesInactive && fetchComplete {
				src.UpstreamStatus = supplypooldomain.SourceStatusDeleted
				src.UpstreamStock = 0
				src.StockSyncedAt = &now
				_ = s.repo.UpdateSource(&src)
				touchedSKUs[src.LocalSKUID] = true
			}
			continue
		}
		applyUpstreamProductToSource(&src, &upProd, connInfo.ExchangeRate, now)
		if err := s.repo.UpdateSource(&src); err != nil {
			logger.Warnw("supplypool_update_source_failed", "source_id", src.ID, "error", err)
			continue
		}
		touchedSKUs[src.LocalSKUID] = true
	}

	_ = cache.SetString(ctx, lastSyncKey, startAt.Format(time.RFC3339), 48*time.Hour)
	if isFull {
		_ = cache.SetString(ctx, lastFullKey, startAt.Format(time.RFC3339), 7*24*time.Hour)
	}
	s.probeConnectionLowBalance(ctx, connInfo, adapter)
	return touchedSKUs, nil
}

// probeConnectionLowBalance 在供货池同步周期内每 15 分钟顺带静默核验一次上游连接可用余额；
// 当余额低于预警线（默认 30.00）时触发 6 小时去重的通知中心告警，充值恢复 >= 30.00 后自动解除冷却锁。
func (s *Service) probeConnectionLowBalance(ctx context.Context, connInfo *supplypoolcontract.ConnectionInfo, adapter upstream.Adapter) {
	if s == nil || s.alerts == nil || connInfo == nil || adapter == nil || connInfo.ID == 0 {
		return
	}
	probeKey := fmt.Sprintf("supplypool:balance_probe:%d", connInfo.ID)
	if ok, err := cache.SetNX(ctx, probeKey, "1", upstreamBalanceProbeInterval); err == nil && !ok {
		return
	}
	pingCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	pingRes, err := adapter.Ping(pingCtx)
	cancel()
	if err != nil || pingRes == nil {
		return
	}
	balStr := strings.TrimSpace(pingRes.Balance)
	if balStr == "" {
		return
	}
	bal, parseErr := decimal.NewFromString(balStr)
	if parseErr != nil {
		return
	}
	threshold := decimal.RequireFromString(DefaultUpstreamLowBalanceThreshold)
	alertKey := fmt.Sprintf("supplypool:low_balance_alert:%d", connInfo.ID)
	if bal.GreaterThanOrEqual(threshold) {
		_ = cache.Del(ctx, alertKey)
		return
	}
	if sent, aErr := cache.SetNX(ctx, alertKey, "1", upstreamLowBalanceAlertCooldown); aErr != nil || sent {
		cur := strings.TrimSpace(pingRes.Currency)
		if cur == "" {
			cur = constants.SiteCurrencyDefault
		}
		s.alerts.NotifyLowBalance(
			connInfo.ID,
			connInfo.Name,
			bal.StringFixed(2),
			threshold.StringFixed(2),
			cur,
		)
	}
}

// SyncPoolSKU 实时同步单个本地 SKU 名下所有候选源的最新价格与库存，并重算挂牌售价。
func (s *Service) SyncPoolSKU(ctx context.Context, localSKUID uint) error {
	sources, err := s.repo.ListSourcesByLocalSKUID(localSKUID)
	if err != nil || len(sources) == 0 {
		return err
	}
	now := time.Now()
	for i := range sources {
		src := &sources[i]
		connInfo, adapter, connErr := s.connections.GetConnection(src.ConnectionID)
		if connErr != nil || connInfo == nil || adapter == nil {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		upProd, getErr := adapter.GetProduct(reqCtx, src.UpstreamProductID)
		cancel()
		if getErr != nil {
			if errors.Is(getErr, upstream.ErrUpstreamProductDeleted) {
				src.UpstreamStatus = supplypooldomain.SourceStatusDeleted
				src.UpstreamStock = 0
				src.StockSyncedAt = &now
				_ = s.repo.UpdateSource(src)
			} else if errors.Is(getErr, upstream.ErrUpstreamProductUnavailable) {
				src.UpstreamStatus = supplypooldomain.SourceStatusInactive
				src.UpstreamStock = 0
				src.StockSyncedAt = &now
				_ = s.repo.UpdateSource(src)
			}
			continue
		}
		if upProd == nil {
			continue
		}
		applyUpstreamProductToSource(src, upProd, connInfo.ExchangeRate, now)
		_ = s.repo.UpdateSource(src)
	}

	if pid := s.recalculateSingleSKUPriceReturnProduct(localSKUID); pid > 0 {
		_ = s.catalog.RecalcProductMinPrice(pid)
	}
	return nil
}

// RefreshSingleSource 针对下单瞬时缺货的单条候选源做快速单品刷新。
func (s *Service) RefreshSingleSource(ctx context.Context, sourceID uint) (*supplypooldomain.PoolSource, error) {
	src, err := s.repo.GetSourceByID(sourceID)
	if err != nil || src == nil {
		return src, err
	}
	connInfo, adapter, err := s.connections.GetConnection(src.ConnectionID)
	if err != nil || connInfo == nil || adapter == nil {
		return src, supplypoolcontract.ErrConnectionUnavailable
	}
	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	upProd, getErr := adapter.GetProduct(reqCtx, src.UpstreamProductID)
	now := time.Now()
	if getErr != nil {
		if errors.Is(getErr, upstream.ErrUpstreamProductDeleted) {
			src.UpstreamStatus = supplypooldomain.SourceStatusDeleted
			src.UpstreamStock = 0
		} else if errors.Is(getErr, upstream.ErrUpstreamProductUnavailable) {
			src.UpstreamStatus = supplypooldomain.SourceStatusInactive
			src.UpstreamStock = 0
		} else {
			return src, getErr
		}
		src.StockSyncedAt = &now
		_ = s.repo.UpdateSource(src)
		return src, nil
	}
	if upProd != nil {
		applyUpstreamProductToSource(src, upProd, connInfo.ExchangeRate, now)
		_ = s.repo.UpdateSource(src)
	}
	if pid := s.recalculateSingleSKUPriceReturnProduct(src.LocalSKUID); pid > 0 {
		_ = s.catalog.RecalcProductMinPrice(pid)
	}
	return src, nil
}

func applyUpstreamProductToSource(src *supplypooldomain.PoolSource, upProd *upstream.UpstreamProduct, exchangeRate decimal.Decimal, now time.Time) {
	src.StockSyncedAt = &now
	if !upProd.IsActive {
		src.UpstreamStatus = supplypooldomain.SourceStatusInactive
		src.UpstreamStock = 0
		return
	}
	var matched *upstream.UpstreamSKU
	for i := range upProd.SKUs {
		if upProd.SKUs[i].ID == src.UpstreamSKUID {
			matched = &upProd.SKUs[i]
			break
		}
	}
	if matched == nil {
		src.UpstreamStatus = supplypooldomain.SourceStatusDeleted
		src.UpstreamStock = 0
		return
	}
	upPrice, pErr := decimal.NewFromString(matched.PriceAmount)
	if pErr == nil {
		src.UpstreamPrice = money.FromDecimal(upPrice.Round(2))
		src.EffectiveCost = money.FromDecimal(supplypooldomain.ConvertUpstreamCost(upPrice, exchangeRate))
	}
	src.UpstreamStock = matched.StockQuantity
	if matched.IsActive {
		src.UpstreamStatus = supplypooldomain.SourceStatusActive
	} else {
		src.UpstreamStatus = supplypooldomain.SourceStatusInactive
		src.UpstreamStock = 0
	}
	ft := upProd.FulfillmentType
	if ft != constants.FulfillmentTypeAuto {
		ft = constants.FulfillmentTypeManual
	}
	src.UpstreamFulfillmentType = ft
	if snap := buildUpstreamTitleSnapshot(upProd.Title, matched.SpecValues, matched.SKUCode); snap != "" {
		src.UpstreamTitleSnapshot = snap
	}
}

func (s *Service) recalculateSKUAndProductPrice(localSKUID, productID uint) error {
	if err := s.recalculateSingleSKUPrice(localSKUID); err != nil {
		return err
	}
	if productID > 0 {
		return s.catalog.RecalcProductMinPrice(productID)
	}
	return nil
}

func (s *Service) recalculateSingleSKUPrice(localSKUID uint) error {
	_ = s.recalculateSingleSKUPriceReturnProduct(localSKUID)
	return nil
}

func (s *Service) recalculateSingleSKUPriceReturnProduct(localSKUID uint) uint {
	pol, err := s.repo.GetPoolSKUByLocalSKUID(localSKUID)
	if err != nil || pol == nil || !pol.Enabled {
		s.recalculateAgentTierPricesForSKU(localSKUID, decimal.Zero)
		return 0
	}
	anchor := supplypooldomain.SelectAnchorSource(pol.Sources, time.Now())
	if anchor == nil {
		s.recalculateAgentTierPricesForSKU(localSKUID, decimal.Zero)
		return 0
	}
	if pol.AnchorSourceID != anchor.ID {
		pol.AnchorSourceID = anchor.ID
		_ = s.repo.UpsertPoolSKU(pol)
	}
	// 即使零售侧未开启自动改价，随成本动态浮动的代理阶梯价仍需跟随最优锚定成本实时更新！
	s.recalculateAgentTierPricesForSKU(localSKUID, anchor.EffectiveCost.Decimal)

	if !pol.PricingEnabled {
		return pol.LocalProductID
	}
	newPrice := supplypooldomain.CalculateFormulaPrice(
		anchor.EffectiveCost.Decimal,
		pol.MarkupPercent,
		pol.MarkupFixed.Decimal,
		pol.MinPrice.Decimal,
		pol.RoundingMode,
	)
	if newPrice.LessThanOrEqual(decimal.Zero) {
		return 0
	}
	_ = s.catalog.UpdateSKUPriceAndCost(
		localSKUID,
		money.FromDecimal(newPrice),
		anchor.EffectiveCost,
	)
	return pol.LocalProductID
}

func fetchConnectionProductsBounded(ctx context.Context, adapter upstream.Adapter, maxPages int) ([]upstream.UpstreamProduct, error) {
	const pageSize = 50
	var all []upstream.UpstreamProduct
	for page := 1; page <= maxPages; page++ {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		res, err := adapter.ListProducts(reqCtx, upstream.ListProductsOpts{
			Page:     page,
			PageSize: pageSize,
		})
		cancel()
		if err != nil {
			return nil, err
		}
		all = append(all, res.Items...)
		if len(res.Items) < pageSize || len(all) >= res.Total {
			break
		}
	}
	return all, nil
}
