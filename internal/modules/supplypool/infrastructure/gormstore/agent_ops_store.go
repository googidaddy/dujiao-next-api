package gormstore

import (
	"sort"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	apicredentialdomain "github.com/dujiao-next/internal/modules/apicredential/domain"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

var cstZone = time.FixedZone("CST", 8*3600)

func normalizeOpsWindow(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "today", "7d", "30d", "all":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "7d"
	}
}

func resolveOpsWindowStart(window string, now time.Time) *time.Time {
	nowCST := now.In(cstZone)
	switch window {
	case "today":
		t := time.Date(nowCST.Year(), nowCST.Month(), nowCST.Day(), 0, 0, 0, 0, cstZone)
		return &t
	case "7d":
		t := now.Add(-7 * 24 * time.Hour)
		return &t
	case "30d":
		t := now.Add(-30 * 24 * time.Hour)
		return &t
	default:
		return nil
	}
}

type opsOrderBundle struct {
	Order        orderdomain.Order
	Ref          downstreamcallbackdomain.OrderRef
	EffectiveAt  time.Time
	PaidAmount   decimal.Decimal
	RefundAmount decimal.Decimal
	NetGMV       decimal.Decimal
	NetCost      decimal.Decimal
	NetProfit    decimal.Decimal
	LeafItems    []orderdomain.OrderItem
}

type skuMetaSnapshot struct {
	ID           uint
	ProductID    uint
	SKUCode      string
	ProductTitle jsonmap.JSON
	SpecValues   jsonmap.JSON
	CostPrice    decimal.Decimal
}

func (b *Bridge) loadSKUMetaSnapshots(skuIDs []uint) map[uint]skuMetaSnapshot {
	out := make(map[uint]skuMetaSnapshot, len(skuIDs))
	if b == nil || b.db == nil || len(skuIDs) == 0 {
		return out
	}
	type skuRow struct {
		ID              uint                   `gorm:"column:id"`
		ProductID       uint                   `gorm:"column:product_id"`
		SKUCode         string                 `gorm:"column:sku_code"`
		SpecValuesJSON  map[string]interface{} `gorm:"column:spec_values_json;serializer:json"`
		CostPriceAmount money.Amount           `gorm:"column:cost_price_amount"`
	}
	type prodRow struct {
		ID        uint                   `gorm:"column:id"`
		TitleJSON map[string]interface{} `gorm:"column:title_json;serializer:json"`
	}
	var sRows []skuRow
	if err := b.db.Table("product_skus").Where("id IN ?", skuIDs).Find(&sRows).Error; err != nil {
		logger.Warnw("agent_ops_load_skus_failed", "error", err)
		return out
	}
	prodIDSet := make(map[uint]struct{}, len(sRows))
	for _, sr := range sRows {
		prodIDSet[sr.ProductID] = struct{}{}
	}
	prodIDs := make([]uint, 0, len(prodIDSet))
	for pid := range prodIDSet {
		prodIDs = append(prodIDs, pid)
	}
	prodTitles := make(map[uint]jsonmap.JSON, len(prodIDs))
	if len(prodIDs) > 0 {
		var pRows []prodRow
		if err := b.db.Table("products").Where("id IN ?", prodIDs).Find(&pRows).Error; err == nil {
			for _, pr := range pRows {
				prodTitles[pr.ID] = pr.TitleJSON
			}
		}
	}
	for _, sr := range sRows {
		out[sr.ID] = skuMetaSnapshot{
			ID:           sr.ID,
			ProductID:    sr.ProductID,
			SKUCode:      sr.SKUCode,
			ProductTitle: prodTitles[sr.ProductID],
			SpecValues:   sr.SpecValuesJSON,
			CostPrice:    sr.CostPriceAmount.Decimal,
		}
	}
	return out
}

func collectOrderLeafItems(ord orderdomain.Order) []orderdomain.OrderItem {
	if len(ord.Children) > 0 {
		var items []orderdomain.OrderItem
		for _, ch := range ord.Children {
			items = append(items, ch.Items...)
		}
		if len(items) > 0 {
			return items
		}
	}
	return ord.Items
}

func (b *Bridge) loadPaidAPIOrderBundles(credentialID uint) ([]opsOrderBundle, map[uint]skuMetaSnapshot, error) {
	if b == nil || b.db == nil {
		return nil, map[uint]skuMetaSnapshot{}, nil
	}
	if !b.db.Migrator().HasTable(&downstreamcallbackdomain.OrderRef{}) || !b.db.Migrator().HasTable(&orderdomain.Order{}) {
		return nil, map[uint]skuMetaSnapshot{}, nil
	}

	var refs []downstreamcallbackdomain.OrderRef
	refQuery := b.db.Model(&downstreamcallbackdomain.OrderRef{})
	if credentialID > 0 {
		refQuery = refQuery.Where("api_credential_id = ?", credentialID)
	}
	if err := refQuery.Find(&refs).Error; err != nil {
		logger.Errorw("agent_ops_load_refs_failed", "error", err)
		return nil, nil, err
	}
	if len(refs) == 0 {
		return nil, map[uint]skuMetaSnapshot{}, nil
	}

	refByOrderID := make(map[uint]downstreamcallbackdomain.OrderRef, len(refs))
	orderIDs := make([]uint, 0, len(refs))
	for _, r := range refs {
		refByOrderID[r.OrderID] = r
		orderIDs = append(orderIDs, r.OrderID)
	}

	var orders []orderdomain.Order
	if err := b.db.Where("id IN ? AND parent_id IS NULL AND paid_at IS NOT NULL AND deleted_at IS NULL", orderIDs).
		Preload("Items").
		Preload("Children.Items").
		Order("paid_at DESC, id DESC").
		Find(&orders).Error; err != nil {
		logger.Errorw("agent_ops_load_orders_failed", "error", err)
		return nil, nil, err
	}
	if len(orders) == 0 {
		return nil, map[uint]skuMetaSnapshot{}, nil
	}

	allLookupIDs := make([]uint, 0, len(orders)*2)
	skuIDSet := make(map[uint]struct{})
	for _, ord := range orders {
		allLookupIDs = append(allLookupIDs, ord.ID)
		for _, ch := range ord.Children {
			allLookupIDs = append(allLookupIDs, ch.ID)
		}
		for _, it := range collectOrderLeafItems(ord) {
			if it.SKUID > 0 {
				skuIDSet[it.SKUID] = struct{}{}
			}
		}
	}

	skuIDs := make([]uint, 0, len(skuIDSet))
	for sid := range skuIDSet {
		skuIDs = append(skuIDs, sid)
	}
	skuMeta := b.loadSKUMetaSnapshots(skuIDs)

	planCostByOrderID := make(map[uint]decimal.Decimal)
	if b.db.Migrator().HasTable(&supplypooldomain.PoolPlan{}) {
		var plans []supplypooldomain.PoolPlan
		if err := b.db.Select("local_order_id", "actual_cost_total").
			Where("local_order_id IN ?", allLookupIDs).
			Find(&plans).Error; err == nil {
			for _, pl := range plans {
				if pl.ActualCostTotal.Decimal.IsPositive() {
					planCostByOrderID[pl.LocalOrderID] = planCostByOrderID[pl.LocalOrderID].Add(pl.ActualCostTotal.Decimal)
				}
			}
		}
	}

	snapCostByOrderID := make(map[uint]decimal.Decimal)
	if b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		var snaps []supplypooldomain.OrderCostSnapshot
		if err := b.db.Select("order_id", "total_cost_amount", "cost_confirmed").
			Where("order_id IN ? AND cost_confirmed = ?", allLookupIDs, true).
			Find(&snaps).Error; err == nil {
			for _, sn := range snaps {
				if sn.TotalCostAmount.Decimal.IsPositive() {
					snapCostByOrderID[sn.OrderID] = snapCostByOrderID[sn.OrderID].Add(sn.TotalCostAmount.Decimal)
				}
			}
		}
	}

	bundles := make([]opsOrderBundle, 0, len(orders))
	for _, ord := range orders {
		ref, ok := refByOrderID[ord.ID]
		if !ok {
			continue
		}
		effAt := ord.CreatedAt
		if ord.PaidAt != nil && !ord.PaidAt.IsZero() {
			effAt = *ord.PaidAt
		}
		paid := ord.TotalAmount.Decimal.Round(2)
		refunded := ord.RefundedAmount.Decimal.Round(2)
		netGMV := paid.Sub(refunded)
		if netGMV.IsNegative() {
			netGMV = decimal.Zero
		}

		leafItems := collectOrderLeafItems(ord)
		rawCost := planCostByOrderID[ord.ID]
		if len(ord.Children) > 0 && rawCost.IsZero() {
			for _, ch := range ord.Children {
				rawCost = rawCost.Add(planCostByOrderID[ch.ID])
			}
		}
		if rawCost.IsZero() {
			rawCost = snapCostByOrderID[ord.ID]
			if len(ord.Children) > 0 && rawCost.IsZero() {
				for _, ch := range ord.Children {
					rawCost = rawCost.Add(snapCostByOrderID[ch.ID])
				}
			}
		}
		if rawCost.IsZero() {
			for _, it := range leafItems {
				unitCost := it.CostPrice.Decimal
				if unitCost.LessThanOrEqual(decimal.Zero) {
					if sm, hasSM := skuMeta[it.SKUID]; hasSM {
						unitCost = sm.CostPrice
					}
				}
				if unitCost.IsPositive() && it.Quantity > 0 {
					rawCost = rawCost.Add(unitCost.Mul(decimal.NewFromInt(int64(it.Quantity))))
				}
			}
		}

		netCost := rawCost
		if paid.IsPositive() && refunded.IsPositive() {
			if netGMV.IsZero() {
				netCost = decimal.Zero
			} else {
				netCost = rawCost.Mul(netGMV).Div(paid).Round(2)
			}
		}
		netProfit := netGMV.Sub(netCost).Round(2)

		bundles = append(bundles, opsOrderBundle{
			Order:        ord,
			Ref:          ref,
			EffectiveAt:  effAt,
			PaidAmount:   paid,
			RefundAmount: refunded,
			NetGMV:       netGMV,
			NetCost:      netCost.Round(2),
			NetProfit:    netProfit,
			LeafItems:    leafItems,
		})
	}
	return bundles, skuMeta, nil
}

func (b *Bridge) loadSiteTotalNetRevenue(windowStart *time.Time) decimal.Decimal {
	if b == nil || b.db == nil || !b.db.Migrator().HasTable(&orderdomain.Order{}) {
		return decimal.Zero
	}
	type sumRow struct {
		TotalPaid     decimal.Decimal `gorm:"column:total_paid"`
		TotalRefunded decimal.Decimal `gorm:"column:total_refunded"`
	}
	var sr sumRow
	q := b.db.Table("orders").
		Select("COALESCE(SUM(total_amount), 0) AS total_paid, COALESCE(SUM(refunded_amount), 0) AS total_refunded").
		Where("parent_id IS NULL AND paid_at IS NOT NULL AND deleted_at IS NULL")
	if windowStart != nil {
		q = q.Where("paid_at >= ?", *windowStart)
	}
	if err := q.Scan(&sr).Error; err != nil {
		logger.Warnw("agent_ops_site_revenue_query_failed", "error", err)
		return decimal.Zero
	}
	net := sr.TotalPaid.Sub(sr.TotalRefunded)
	if net.IsNegative() {
		return decimal.Zero
	}
	return net.Round(2)
}

func buildActiveSortedTiers(tiers []supplypooldomain.AgentTier) []supplypooldomain.AgentTier {
	active := make([]supplypooldomain.AgentTier, 0, len(tiers))
	for _, t := range tiers {
		if t.IsActive {
			active = append(active, t)
		}
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].SortOrder != active[j].SortOrder {
			return active[i].SortOrder < active[j].SortOrder
		}
		return active[i].ID < active[j].ID
	})
	return active
}

func tierMinThreshold(t supplypooldomain.AgentTier) decimal.Decimal {
	sp := t.SpendThreshold.Decimal
	rc := t.RechargeThreshold.Decimal
	if sp.IsPositive() && rc.IsPositive() {
		if sp.LessThan(rc) {
			return sp
		}
		return rc
	}
	if sp.IsPositive() {
		return sp
	}
	return rc
}

func extractItemSpecValues(it orderdomain.OrderItem, meta map[uint]skuMetaSnapshot) jsonmap.JSON {
	if sm, ok := meta[it.SKUID]; ok && len(sm.SpecValues) > 0 {
		return sm.SpecValues
	}
	if raw, ok := it.SKUSnapshotJSON["spec_values"].(map[string]interface{}); ok && len(raw) > 0 {
		return raw
	}
	return nil
}

func extractItemTitle(it orderdomain.OrderItem, meta map[uint]skuMetaSnapshot) jsonmap.JSON {
	if len(it.TitleJSON) > 0 {
		return it.TitleJSON
	}
	if sm, ok := meta[it.SKUID]; ok && len(sm.ProductTitle) > 0 {
		return sm.ProductTitle
	}
	return nil
}

// GetAgentOperationsOverview 聚合代理汇总经营视图（KPI、热销 SKU 排行、经营关注信号及代理总账表）。
func (b *Bridge) GetAgentOperationsOverview(window string, tiers []supplypooldomain.AgentTier) (*supplypoolcontract.AgentOperationsOverview, error) {
	normWin := normalizeOpsWindow(window)
	now := time.Now()
	winStart := resolveOpsWindowStart(normWin, now)
	sevenDaysAgo := now.Add(-7 * 24 * time.Hour)
	lowBalThreshold := decimal.NewFromInt(200)

	activeTiers := buildActiveSortedTiers(tiers)
	tierDistMap := make(map[uint]int, len(activeTiers))

	emptyOverview := &supplypoolcontract.AgentOperationsOverview{
		KPI: supplypoolcontract.AgentOpsKPI{
			Window:             normWin,
			NetGMV:             "0.00",
			SiteSharePct:       "0.0",
			NetProfit:          "0.00",
			ProfitMarginPct:    "0.0",
			TotalWalletFloat:   "0.00",
			CallbackSuccessPct: "100.0",
			TierDistribution:   make([]supplypoolcontract.AgentTierCountItem, 0, len(activeTiers)),
		},
		TopSKUs: []supplypoolcontract.AgentOpsTopSKU{},
		Signals: supplypoolcontract.AgentOpsSignals{
			LowBalanceAgents:    []supplypoolcontract.AgentOpsLowBalanceSignal{},
			PendingManualOrders: []supplypoolcontract.AgentOpsPendingManualSignal{},
			NearUpgradeAgents:   []supplypoolcontract.AgentOpsNearUpgradeSignal{},
		},
		Agents: []supplypoolcontract.AgentOpsLedgerRow{},
	}
	if b == nil || b.db == nil || !b.db.Migrator().HasTable(&apicredentialdomain.ApiCredential{}) {
		for _, t := range activeTiers {
			emptyOverview.KPI.TierDistribution = append(emptyOverview.KPI.TierDistribution, supplypoolcontract.AgentTierCountItem{
				TierID: t.ID, Slug: t.Slug, NameJSON: t.NameJSON, Count: 0,
			})
		}
		return emptyOverview, nil
	}

	var creds []apicredentialdomain.ApiCredential
	if err := b.db.Where("deleted_at IS NULL").Order("id DESC").Find(&creds).Error; err != nil {
		logger.Errorw("agent_ops_list_credentials_failed", "error", err)
		return nil, err
	}

	userIDs := make([]uint, 0, len(creds))
	for _, c := range creds {
		if c.UserID > 0 {
			userIDs = append(userIDs, c.UserID)
		}
	}

	userMap := make(map[uint]userdomain.User, len(userIDs))
	if len(userIDs) > 0 && b.db.Migrator().HasTable(&userdomain.User{}) {
		var users []userdomain.User
		if err := b.db.Select("id", "email", "display_name", "total_spent", "total_recharged").
			Where("id IN ? AND deleted_at IS NULL", userIDs).
			Find(&users).Error; err == nil {
			for _, u := range users {
				userMap[u.ID] = u
			}
		}
	}

	walletMap := make(map[uint]decimal.Decimal, len(userIDs))
	if len(userIDs) > 0 && b.db.Migrator().HasTable("wallet_accounts") {
		type walletRow struct {
			UserID  uint         `gorm:"column:user_id"`
			Balance money.Amount `gorm:"column:balance"`
		}
		var wRows []walletRow
		if err := b.db.Table("wallet_accounts").
			Select("user_id, balance").
			Where("user_id IN ? AND deleted_at IS NULL", userIDs).
			Find(&wRows).Error; err == nil {
			for _, wr := range wRows {
				walletMap[wr.UserID] = wr.Balance.Decimal.Round(2)
			}
		}
	}

	bundles, skuMeta, err := b.loadPaidAPIOrderBundles(0)
	if err != nil {
		return nil, err
	}

	type credAgg struct {
		winOrders     int
		winRefunds    int
		winNetGMV     decimal.Decimal
		winNetProfit  decimal.Decimal
		allOrders     int
		allNetGMV     decimal.Decimal
		orders7d      int
		netGMV7d      decimal.Decimal
		lastOrderAt   *time.Time
		winUnitsBySKU map[uint]int
		allUnitsBySKU map[uint]int
		sampleBySKU   map[uint]orderdomain.OrderItem
	}
	aggByCred := make(map[uint]*credAgg, len(creds))
	getAgg := func(cid uint) *credAgg {
		a, ok := aggByCred[cid]
		if !ok {
			a = &credAgg{
				winUnitsBySKU: make(map[uint]int),
				allUnitsBySKU: make(map[uint]int),
				sampleBySKU:   make(map[uint]orderdomain.OrderItem),
			}
			aggByCred[cid] = a
		}
		return a
	}

	type skuAgg struct {
		ProductID    uint
		SKUID        uint
		SKUCode      string
		ProductTitle jsonmap.JSON
		SpecValues   jsonmap.JSON
		Orders       int
		Units        int
		NetGMV       decimal.Decimal
		NetProfit    decimal.Decimal
	}
	winSKUAgg := make(map[uint]*skuAgg)

	var (
		kpiNetGMV      = decimal.Zero
		kpiNetProfit   = decimal.Zero
		kpiValidOrders = 0
		kpiRefunds     = 0
		cbSentOrPend   = 0
		cbTotal        = 0
		pendingManual  = make([]supplypoolcontract.AgentOpsPendingManualSignal, 0)
	)

	credUserLookup := make(map[uint]userdomain.User, len(creds))
	for _, c := range creds {
		if u, ok := userMap[c.UserID]; ok {
			credUserLookup[c.ID] = u
		}
	}

	for _, bd := range bundles {
		ca := getAgg(bd.Ref.ApiCredentialID)
		if ca.lastOrderAt == nil || bd.EffectiveAt.After(*ca.lastOrderAt) {
			ts := bd.EffectiveAt
			ca.lastOrderAt = &ts
		}
		if bd.NetGMV.IsPositive() {
			ca.allOrders++
			ca.allNetGMV = ca.allNetGMV.Add(bd.NetGMV)
		}
		for _, it := range bd.LeafItems {
			if it.SKUID > 0 && bd.NetGMV.IsPositive() {
				ca.allUnitsBySKU[it.SKUID] += it.Quantity
				if _, exists := ca.sampleBySKU[it.SKUID]; !exists {
					ca.sampleBySKU[it.SKUID] = it
				}
			}
		}

		if !bd.EffectiveAt.Before(sevenDaysAgo) && bd.NetGMV.IsPositive() {
			ca.orders7d++
			ca.netGMV7d = ca.netGMV7d.Add(bd.NetGMV)
		}

		if (bd.Order.Status == constants.OrderStatusPaid || bd.Order.Status == constants.OrderStatusFulfilling) && bd.NetGMV.IsPositive() {
			isManual := false
			isMTO := false
			manualQty := 0
			var firstItem orderdomain.OrderItem
			for _, it := range bd.LeafItems {
				if it.FulfillmentType == constants.FulfillmentTypeManual {
					if !isManual {
						firstItem = it
					}
					isManual = true
					manualQty += it.Quantity
					if v, ok := it.SKUSnapshotJSON["agent_mto_backorder"].(bool); ok && v {
						isMTO = true
					}
				}
			}
			if isManual {
				u := credUserLookup[bd.Ref.ApiCredentialID]
				pendingManual = append(pendingManual, supplypoolcontract.AgentOpsPendingManualSignal{
					OrderID:        bd.Order.ID,
					OrderNo:        bd.Order.OrderNo,
					CredentialID:   bd.Ref.ApiCredentialID,
					UserID:         bd.Order.UserID,
					AgentEmail:     u.Email,
					ProductTitle:   extractItemTitle(firstItem, skuMeta),
					SpecValues:     extractItemSpecValues(firstItem, skuMeta),
					Quantity:       manualQty,
					IsMTOBackorder: isMTO,
					Amount:         bd.NetGMV.StringFixed(2),
					PaidAt:         bd.Order.PaidAt,
				})
			}
		}

		inWin := winStart == nil || !bd.EffectiveAt.Before(*winStart)
		if !inWin {
			continue
		}

		cbTotal++
		if bd.Ref.CallbackStatus != downstreamcallbackdomain.StatusFailed {
			cbSentOrPend++
		}

		if bd.RefundAmount.IsPositive() {
			ca.winRefunds++
			kpiRefunds++
		}
		if !bd.NetGMV.IsPositive() {
			continue
		}

		ca.winOrders++
		ca.winNetGMV = ca.winNetGMV.Add(bd.NetGMV)
		ca.winNetProfit = ca.winNetProfit.Add(bd.NetProfit)

		kpiValidOrders++
		kpiNetGMV = kpiNetGMV.Add(bd.NetGMV)
		kpiNetProfit = kpiNetProfit.Add(bd.NetProfit)

		orderGrossItems := decimal.Zero
		for _, it := range bd.LeafItems {
			orderGrossItems = orderGrossItems.Add(it.TotalPrice.Decimal)
		}

		seenSKUInOrder := make(map[uint]bool)
		for _, it := range bd.LeafItems {
			if it.SKUID == 0 {
				continue
			}
			ca.winUnitsBySKU[it.SKUID] += it.Quantity
			sa, ok := winSKUAgg[it.SKUID]
			if !ok {
				sm := skuMeta[it.SKUID]
				sa = &skuAgg{
					ProductID:    it.ProductID,
					SKUID:        it.SKUID,
					SKUCode:      sm.SKUCode,
					ProductTitle: extractItemTitle(it, skuMeta),
					SpecValues:   extractItemSpecValues(it, skuMeta),
				}
				winSKUAgg[it.SKUID] = sa
			}
			if !seenSKUInOrder[it.SKUID] {
				sa.Orders++
				seenSKUInOrder[it.SKUID] = true
			}
			sa.Units += it.Quantity

			itemNetGMV := it.TotalPrice.Decimal
			itemProfit := decimal.Zero
			if len(bd.LeafItems) == 1 {
				itemNetGMV = bd.NetGMV
				itemProfit = bd.NetProfit
			} else if orderGrossItems.IsPositive() {
				ratio := it.TotalPrice.Decimal.Div(orderGrossItems)
				itemNetGMV = bd.NetGMV.Mul(ratio).Round(2)
				itemProfit = bd.NetProfit.Mul(ratio).Round(2)
			}
			sa.NetGMV = sa.NetGMV.Add(itemNetGMV)
			sa.NetProfit = sa.NetProfit.Add(itemProfit)
		}
	}

	var (
		totalWalletFloat = decimal.Zero
		lowBalCount      = 0
		activeBuyerCount = 0
		approvedCount    = 0
		dormantCount     = 0
		lowBalSignals    = make([]supplypoolcontract.AgentOpsLowBalanceSignal, 0)
		upgradeSignals   = make([]supplypoolcontract.AgentOpsNearUpgradeSignal, 0)
		ledgerRows       = make([]supplypoolcontract.AgentOpsLedgerRow, 0, len(creds))
	)

	for _, cred := range creds {
		u := userMap[cred.UserID]
		bal := walletMap[cred.UserID]
		spent := u.TotalSpent.Decimal.Round(2)
		recharged := u.TotalRecharged.Decimal.Round(2)
		basis := spent
		if recharged.GreaterThan(basis) {
			basis = recharged
		}

		ca := getAgg(cred.ID)
		matchedTier := supplypooldomain.MatchHighestAgentTier(activeTiers, spent, recharged, cred.OverrideAgentTierID)
		var (
			effTierID   uint
			effTierName jsonmap.JSON
			isLocked    = cred.OverrideAgentTierID != nil && *cred.OverrideAgentTierID > 0
			nextName    jsonmap.JSON
			nextThresh  string
			remToNext   string
			progPct     = 100
		)
		if matchedTier != nil {
			effTierID = matchedTier.ID
			effTierName = matchedTier.NameJSON
		}

		if !isLocked && len(activeTiers) > 0 {
			var nextTier *supplypooldomain.AgentTier
			for i := range activeTiers {
				cand := &activeTiers[i]
				if matchedTier == nil || cand.SortOrder > matchedTier.SortOrder {
					th := tierMinThreshold(*cand)
					if th.GreaterThan(basis) {
						nextTier = cand
						break
					}
				}
			}
			if nextTier != nil {
				th := tierMinThreshold(*nextTier).Round(2)
				rem := th.Sub(basis).Round(2)
				if rem.IsNegative() {
					rem = decimal.Zero
				}
				nextName = nextTier.NameJSON
				nextThresh = th.StringFixed(2)
				remToNext = rem.StringFixed(2)
				if th.IsPositive() {
					pct := int(basis.Mul(decimal.NewFromInt(100)).Div(th).IntPart())
					if pct < 0 {
						pct = 0
					}
					if pct > 99 {
						pct = 99
					}
					progPct = pct
				} else {
					progPct = 0
				}
			}
		}

		isApproved := cred.Status == constants.ApiCredentialStatusApproved
		isLowBal := isApproved && cred.IsActive && ca.orders7d > 0 && bal.LessThan(lowBalThreshold)
		isDormant := isApproved && cred.IsActive && ca.allOrders > 0 && ca.lastOrderAt != nil && ca.lastOrderAt.Before(sevenDaysAgo)

		if isApproved {
			approvedCount++
			totalWalletFloat = totalWalletFloat.Add(bal)
			if effTierID > 0 {
				tierDistMap[effTierID]++
			}
			if ca.winOrders > 0 {
				activeBuyerCount++
			}
			if isLowBal {
				lowBalCount++
				dailyAvg := ca.netGMV7d.Div(decimal.NewFromInt(7)).Round(2)
				lowBalSignals = append(lowBalSignals, supplypoolcontract.AgentOpsLowBalanceSignal{
					CredentialID:  cred.ID,
					UserID:        cred.UserID,
					DisplayName:   u.DisplayName,
					Email:         u.Email,
					WalletBalance: bal.StringFixed(2),
					DailyAvg7d:    dailyAvg.StringFixed(2),
					Orders7d:      ca.orders7d,
				})
			}
			if isDormant {
				dormantCount++
			}
			if !isLocked && nextThresh != "" && progPct >= 75 && cred.IsActive {
				upgradeSignals = append(upgradeSignals, supplypoolcontract.AgentOpsNearUpgradeSignal{
					CredentialID:      cred.ID,
					UserID:            cred.UserID,
					DisplayName:       u.DisplayName,
					Email:             u.Email,
					ProgressBasis:     basis.StringFixed(2),
					NextTierName:      nextName,
					NextTierThreshold: nextThresh,
					RemainingAmount:   remToNext,
					ProgressPct:       progPct,
				})
			}
		}

		unitSrc := ca.winUnitsBySKU
		if len(unitSrc) == 0 {
			unitSrc = ca.allUnitsBySKU
		}
		type kv struct {
			skuID uint
			units int
		}
		kvList := make([]kv, 0, len(unitSrc))
		for sid, uCnt := range unitSrc {
			kvList = append(kvList, kv{skuID: sid, units: uCnt})
		}
		sort.Slice(kvList, func(i, j int) bool {
			if kvList[i].units != kvList[j].units {
				return kvList[i].units > kvList[j].units
			}
			return kvList[i].skuID < kvList[j].skuID
		})
		if len(kvList) > 3 {
			kvList = kvList[:3]
		}
		topTags := make([]supplypoolcontract.AgentOpsSKUTag, 0, len(kvList))
		for _, pair := range kvList {
			sm := skuMeta[pair.skuID]
			sampleIt := ca.sampleBySKU[pair.skuID]
			topTags = append(topTags, supplypoolcontract.AgentOpsSKUTag{
				SKUID:        pair.skuID,
				ProductTitle: extractItemTitle(sampleIt, skuMeta),
				SpecValues:   extractItemSpecValues(sampleIt, skuMeta),
				SKUCode:      sm.SKUCode,
				Units:        pair.units,
			})
		}

		winMargin := "0.0"
		if ca.winNetGMV.IsPositive() {
			winMargin = ca.winNetProfit.Div(ca.winNetGMV).Mul(decimal.NewFromInt(100)).StringFixed(1)
		}
		ips := cred.IPWhitelist
		if ips == nil {
			ips = []string{}
		}

		ledgerRows = append(ledgerRows, supplypoolcontract.AgentOpsLedgerRow{
			ID:                  cred.ID,
			UserID:              cred.UserID,
			DisplayName:         u.DisplayName,
			Email:               u.Email,
			ApiKey:              cred.ApiKey,
			Status:              cred.Status,
			IsActive:            cred.IsActive,
			IPWhitelist:         ips,
			OverrideAgentTierID: cred.OverrideAgentTierID,
			ApprovedAt:          cred.ApprovedAt,
			CreatedAt:           cred.CreatedAt,
			LastUsedAt:          cred.LastUsedAt,
			EffectiveTierID:     effTierID,
			EffectiveTierName:   effTierName,
			IsTierLocked:        isLocked,
			NextTierName:        nextName,
			NextTierThreshold:   nextThresh,
			ProgressBasis:       basis.StringFixed(2),
			RemainingToNext:     remToNext,
			ProgressPct:         progPct,
			WalletBalance:       bal.StringFixed(2),
			TotalSpent:          spent.StringFixed(2),
			TotalRecharged:      recharged.StringFixed(2),
			IsLowBalance:        isLowBal,
			IsDormant:           isDormant,
			WindowOrders:        ca.winOrders,
			WindowRefundOrders:  ca.winRefunds,
			WindowNetGMV:        ca.winNetGMV.Round(2).StringFixed(2),
			WindowNetProfit:     ca.winNetProfit.Round(2).StringFixed(2),
			WindowMarginPct:     winMargin,
			AllTimeOrders:       ca.allOrders,
			AllTimeNetGMV:       ca.allNetGMV.Round(2).StringFixed(2),
			Orders7d:            ca.orders7d,
			LastOrderAt:         ca.lastOrderAt,
			TopSKUTags:          topTags,
		})
	}

	topSKUs := make([]supplypoolcontract.AgentOpsTopSKU, 0, len(winSKUAgg))
	type sortableSKU struct {
		dto    supplypoolcontract.AgentOpsTopSKU
		rawGMV decimal.Decimal
	}
	sortableList := make([]sortableSKU, 0, len(winSKUAgg))
	for _, sa := range winSKUAgg {
		sortableList = append(sortableList, sortableSKU{
			rawGMV: sa.NetGMV,
			dto: supplypoolcontract.AgentOpsTopSKU{
				ProductID:    sa.ProductID,
				SKUID:        sa.SKUID,
				SKUCode:      sa.SKUCode,
				ProductTitle: sa.ProductTitle,
				SpecValues:   sa.SpecValues,
				OrderCount:   sa.Orders,
				Units:        sa.Units,
				NetGMV:       sa.NetGMV.Round(2).StringFixed(2),
				NetProfit:    sa.NetProfit.Round(2).StringFixed(2),
			},
		})
	}
	sort.Slice(sortableList, func(i, j int) bool {
		if !sortableList[i].rawGMV.Equal(sortableList[j].rawGMV) {
			return sortableList[i].rawGMV.GreaterThan(sortableList[j].rawGMV)
		}
		return sortableList[i].dto.Units > sortableList[j].dto.Units
	})
	if len(sortableList) > 8 {
		sortableList = sortableList[:8]
	}
	for _, item := range sortableList {
		topSKUs = append(topSKUs, item.dto)
	}

	sort.Slice(lowBalSignals, func(i, j int) bool {
		return lowBalSignals[i].Orders7d > lowBalSignals[j].Orders7d
	})
	if len(lowBalSignals) > 5 {
		lowBalSignals = lowBalSignals[:5]
	}
	sort.Slice(upgradeSignals, func(i, j int) bool {
		return upgradeSignals[i].ProgressPct > upgradeSignals[j].ProgressPct
	})
	if len(upgradeSignals) > 5 {
		upgradeSignals = upgradeSignals[:5]
	}
	pendingManualTotal := len(pendingManual)
	if len(pendingManual) > 5 {
		pendingManual = pendingManual[:5]
	}

	siteNetRev := b.loadSiteTotalNetRevenue(winStart)
	siteShare := "0.0"
	if siteNetRev.IsPositive() && kpiNetGMV.IsPositive() {
		pct := kpiNetGMV.Div(siteNetRev).Mul(decimal.NewFromInt(100))
		if pct.GreaterThan(decimal.NewFromInt(100)) {
			pct = decimal.NewFromInt(100)
		}
		siteShare = pct.StringFixed(1)
	}

	kpiMargin := "0.0"
	if kpiNetGMV.IsPositive() {
		kpiMargin = kpiNetProfit.Div(kpiNetGMV).Mul(decimal.NewFromInt(100)).StringFixed(1)
	}

	cbSuccess := "100.0"
	if cbTotal > 0 {
		cbSuccess = decimal.NewFromInt(int64(cbSentOrPend)).Div(decimal.NewFromInt(int64(cbTotal))).Mul(decimal.NewFromInt(100)).StringFixed(1)
	}

	tierDist := make([]supplypoolcontract.AgentTierCountItem, 0, len(activeTiers))
	for _, t := range activeTiers {
		tierDist = append(tierDist, supplypoolcontract.AgentTierCountItem{
			TierID:   t.ID,
			Slug:     t.Slug,
			NameJSON: t.NameJSON,
			Count:    tierDistMap[t.ID],
		})
	}

	return &supplypoolcontract.AgentOperationsOverview{
		KPI: supplypoolcontract.AgentOpsKPI{
			Window:               normWin,
			NetGMV:               kpiNetGMV.Round(2).StringFixed(2),
			SiteSharePct:         siteShare,
			ValidOrderCount:      kpiValidOrders,
			RefundOrderCount:     kpiRefunds,
			NetProfit:            kpiNetProfit.Round(2).StringFixed(2),
			ProfitMarginPct:      kpiMargin,
			TotalWalletFloat:     totalWalletFloat.Round(2).StringFixed(2),
			LowBalanceAgentCount: lowBalCount,
			ActiveBuyerCount:     activeBuyerCount,
			ApprovedAgentCount:   approvedCount,
			DormantAgentCount:    dormantCount,
			CallbackSuccessPct:   cbSuccess,
			TierDistribution:     tierDist,
		},
		TopSKUs: topSKUs,
		Signals: supplypoolcontract.AgentOpsSignals{
			LowBalanceAgents:    lowBalSignals,
			PendingManualOrders: pendingManual,
			PendingManualTotal:  pendingManualTotal,
			NearUpgradeAgents:   upgradeSignals,
		},
		Agents: ledgerRows,
	}, nil
}

// GetAgentOperationDetail 获取单个代理的深度经营画像（近 14 天日趋势、近 30 天 SKU 构成、最近 10 笔 API 订单）。
func (b *Bridge) GetAgentOperationDetail(credentialID uint, tiers []supplypooldomain.AgentTier) (*supplypoolcontract.AgentOperationDetail, error) {
	if b == nil || b.db == nil || credentialID == 0 {
		return nil, nil
	}
	overview, err := b.GetAgentOperationsOverview("30d", tiers)
	if err != nil {
		return nil, err
	}
	var targetRow *supplypoolcontract.AgentOpsLedgerRow
	for i := range overview.Agents {
		if overview.Agents[i].ID == credentialID {
			cp := overview.Agents[i]
			targetRow = &cp
			break
		}
	}
	if targetRow == nil {
		return nil, nil
	}

	bundles, skuMeta, err := b.loadPaidAPIOrderBundles(credentialID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	nowCST := now.In(cstZone)
	todayStart := time.Date(nowCST.Year(), nowCST.Month(), nowCST.Day(), 0, 0, 0, 0, cstZone)
	start14d := todayStart.AddDate(0, 0, -13)
	thirtyDaysAgo := now.Add(-30 * 24 * time.Hour)

	type dayBucket struct {
		orders int
		gmv    decimal.Decimal
	}
	dayBuckets := make(map[string]*dayBucket, 14)
	dateKeys := make([]string, 0, 14)
	for d := 0; d < 14; d++ {
		dt := start14d.AddDate(0, 0, d)
		key := dt.Format("01-02")
		dateKeys = append(dateKeys, key)
		dayBuckets[key] = &dayBucket{}
	}

	type skuBreak struct {
		ProductID    uint
		SKUID        uint
		SKUCode      string
		ProductTitle jsonmap.JSON
		SpecValues   jsonmap.JSON
		Orders       int
		Units        int
		NetGMV       decimal.Decimal
		NetProfit    decimal.Decimal
	}
	skuBreakMap := make(map[uint]*skuBreak)
	recentOrders := make([]supplypoolcontract.AgentOpsRecentOrder, 0, 10)

	for idx, bd := range bundles {
		effCST := bd.EffectiveAt.In(cstZone)
		if !effCST.Before(start14d) && bd.NetGMV.IsPositive() {
			key := effCST.Format("01-02")
			if bk, ok := dayBuckets[key]; ok {
				bk.orders++
				bk.gmv = bk.gmv.Add(bd.NetGMV)
			}
		}

		if idx < 10 {
			var firstIt orderdomain.OrderItem
			totalQty := 0
			for i, it := range bd.LeafItems {
				if i == 0 {
					firstIt = it
				}
				totalQty += it.Quantity
			}
			recentOrders = append(recentOrders, supplypoolcontract.AgentOpsRecentOrder{
				OrderID:           bd.Order.ID,
				OrderNo:           bd.Order.OrderNo,
				DownstreamOrderNo: bd.Ref.DownstreamOrderNo,
				ProductTitle:      extractItemTitle(firstIt, skuMeta),
				SpecValues:        extractItemSpecValues(firstIt, skuMeta),
				Quantity:          totalQty,
				NetAmount:         bd.NetGMV.StringFixed(2),
				Status:            bd.Order.Status,
				CallbackStatus:    bd.Ref.CallbackStatus,
				PaidAt:            bd.Order.PaidAt,
				CreatedAt:         bd.Order.CreatedAt,
			})
		}

		if bd.EffectiveAt.Before(thirtyDaysAgo) || !bd.NetGMV.IsPositive() {
			continue
		}

		orderGrossItems := decimal.Zero
		for _, it := range bd.LeafItems {
			orderGrossItems = orderGrossItems.Add(it.TotalPrice.Decimal)
		}
		seenSKU := make(map[uint]bool)
		for _, it := range bd.LeafItems {
			if it.SKUID == 0 {
				continue
			}
			sb, ok := skuBreakMap[it.SKUID]
			if !ok {
				sm := skuMeta[it.SKUID]
				sb = &skuBreak{
					ProductID:    it.ProductID,
					SKUID:        it.SKUID,
					SKUCode:      sm.SKUCode,
					ProductTitle: extractItemTitle(it, skuMeta),
					SpecValues:   extractItemSpecValues(it, skuMeta),
				}
				skuBreakMap[it.SKUID] = sb
			}
			if !seenSKU[it.SKUID] {
				sb.Orders++
				seenSKU[it.SKUID] = true
			}
			sb.Units += it.Quantity

			itemNetGMV := it.TotalPrice.Decimal
			itemProfit := decimal.Zero
			if len(bd.LeafItems) == 1 {
				itemNetGMV = bd.NetGMV
				itemProfit = bd.NetProfit
			} else if orderGrossItems.IsPositive() {
				ratio := it.TotalPrice.Decimal.Div(orderGrossItems)
				itemNetGMV = bd.NetGMV.Mul(ratio).Round(2)
				itemProfit = bd.NetProfit.Mul(ratio).Round(2)
			}
			sb.NetGMV = sb.NetGMV.Add(itemNetGMV)
			sb.NetProfit = sb.NetProfit.Add(itemProfit)
		}
	}

	trend14d := make([]supplypoolcontract.AgentOpsDailyPoint, 0, 14)
	for _, key := range dateKeys {
		bk := dayBuckets[key]
		trend14d = append(trend14d, supplypoolcontract.AgentOpsDailyPoint{
			Date:   key,
			Orders: bk.orders,
			NetGMV: bk.gmv.Round(2).StringFixed(2),
		})
	}

	type sortBreak struct {
		rawGMV decimal.Decimal
		dto    supplypoolcontract.AgentOpsSKUBreakdown
	}
	sBreaks := make([]sortBreak, 0, len(skuBreakMap))
	for _, sb := range skuBreakMap {
		avgUnit := "0.00"
		if sb.Units > 0 {
			avgUnit = sb.NetGMV.Div(decimal.NewFromInt(int64(sb.Units))).Round(2).StringFixed(2)
		}
		sBreaks = append(sBreaks, sortBreak{
			rawGMV: sb.NetGMV,
			dto: supplypoolcontract.AgentOpsSKUBreakdown{
				ProductID:    sb.ProductID,
				SKUID:        sb.SKUID,
				SKUCode:      sb.SKUCode,
				ProductTitle: sb.ProductTitle,
				SpecValues:   sb.SpecValues,
				Orders:       sb.Orders,
				Units:        sb.Units,
				AvgUnitPrice: avgUnit,
				NetGMV:       sb.NetGMV.Round(2).StringFixed(2),
				NetProfit:    sb.NetProfit.Round(2).StringFixed(2),
			},
		})
	}
	sort.Slice(sBreaks, func(i, j int) bool {
		return sBreaks[i].rawGMV.GreaterThan(sBreaks[j].rawGMV)
	})
	skuBreakdown := make([]supplypoolcontract.AgentOpsSKUBreakdown, 0, len(sBreaks))
	for _, item := range sBreaks {
		skuBreakdown = append(skuBreakdown, item.dto)
	}

	return &supplypoolcontract.AgentOperationDetail{
		Agent:        *targetRow,
		Orders30d:    targetRow.WindowOrders,
		NetGMV30d:    targetRow.WindowNetGMV,
		NetProfit30d: targetRow.WindowNetProfit,
		Trend14d:     trend14d,
		SKUBreakdown: skuBreakdown,
		RecentOrders: recentOrders,
	}, nil
}
