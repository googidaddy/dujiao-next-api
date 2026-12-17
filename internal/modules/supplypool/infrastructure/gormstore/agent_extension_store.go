package gormstore

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	downstreamcallbackdomain "github.com/dujiao-next/internal/modules/downstreamcallback/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ==================== Store: 三张零侵入外挂表 CRUD ====================

func (s *Store) GetAgentSKUPolicy(skuID uint) (*supplypooldomain.AgentSKUPolicy, error) {
	if skuID == 0 || !s.db.Migrator().HasTable(&supplypooldomain.AgentSKUPolicy{}) {
		return nil, nil
	}
	var row supplypooldomain.AgentSKUPolicy
	err := s.db.Where("sku_id = ?", skuID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListAgentSKUPoliciesByProduct(productID uint) (map[uint]supplypooldomain.AgentSKUPolicy, error) {
	out := make(map[uint]supplypooldomain.AgentSKUPolicy)
	if productID == 0 || !s.db.Migrator().HasTable(&supplypooldomain.AgentSKUPolicy{}) {
		return out, nil
	}
	var rows []supplypooldomain.AgentSKUPolicy
	if err := s.db.Where("product_id = ?", productID).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out[r.SKUID] = r
	}
	return out, nil
}

func (s *Store) ListAgentSKUPoliciesBySKUIDs(skuIDs []uint) (map[uint]supplypooldomain.AgentSKUPolicy, error) {
	out := make(map[uint]supplypooldomain.AgentSKUPolicy, len(skuIDs))
	if len(skuIDs) == 0 || !s.db.Migrator().HasTable(&supplypooldomain.AgentSKUPolicy{}) {
		return out, nil
	}
	var rows []supplypooldomain.AgentSKUPolicy
	if err := s.db.Where("sku_id IN ?", skuIDs).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out[r.SKUID] = r
	}
	return out, nil
}

func (s *Store) BatchUpsertAgentSKUPolicies(productID uint, items []supplypooldomain.AgentSKUPolicy) error {
	if productID == 0 || len(items) == 0 {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		for i := range items {
			in := items[i]
			if in.SKUID == 0 {
				continue
			}
			in.ProductID = productID
			in.AgentDisplayName = strings.TrimSpace(in.AgentDisplayName)
			if len([]rune(in.AgentDisplayName)) > 120 {
				in.AgentDisplayName = string([]rune(in.AgentDisplayName)[:120])
			}
			in.StockPolicy = supplypooldomain.NormalizeAgentStockPolicy(in.StockPolicy)
			in.RedemptionURLOverride = supplypooldomain.NormalizeRedemptionURL(in.RedemptionURLOverride)
			in.UpdatedAt = now

			var existing supplypooldomain.AgentSKUPolicy
			err := tx.Where("sku_id = ?", in.SKUID).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				in.CreatedAt = now
				if cErr := tx.Create(&in).Error; cErr != nil {
					return cErr
				}
				continue
			}
			if err != nil {
				return err
			}
			if uErr := tx.Model(&existing).Select(
				"product_id",
				"agent_display_name",
				"stock_policy",
				"redemption_url_override",
				"updated_at",
			).Updates(&in).Error; uErr != nil {
				return uErr
			}
		}
		return nil
	})
}

func (s *Store) UpsertCardBatchCost(item *supplypooldomain.CardBatchCost) error {
	if item == nil || item.BatchID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		var existing supplypooldomain.CardBatchCost
		err := tx.Where("batch_id = ?", item.BatchID).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			item.CreatedAt = now
			item.UpdatedAt = now
			return tx.Create(item).Error
		}
		if err != nil {
			return err
		}
		item.ID = existing.ID
		item.UpdatedAt = now
		return tx.Model(&existing).Select(
			"product_id",
			"sku_id",
			"unit_cost",
			"cost_confirmed",
			"updated_at",
		).Updates(item).Error
	})
}

func (s *Store) GetCardBatchCost(batchID uint) (*supplypooldomain.CardBatchCost, error) {
	if batchID == 0 || !s.db.Migrator().HasTable(&supplypooldomain.CardBatchCost{}) {
		return nil, nil
	}
	var row supplypooldomain.CardBatchCost
	err := s.db.Where("batch_id = ?", batchID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListCardBatchCosts(batchIDs []uint) (map[uint]supplypooldomain.CardBatchCost, error) {
	out := make(map[uint]supplypooldomain.CardBatchCost, len(batchIDs))
	if len(batchIDs) == 0 || !s.db.Migrator().HasTable(&supplypooldomain.CardBatchCost{}) {
		return out, nil
	}
	var rows []supplypooldomain.CardBatchCost
	if err := s.db.Where("batch_id IN ?", batchIDs).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out[r.BatchID] = r
	}
	return out, nil
}

func (s *Store) GetProductPayloadRule(productID uint) (*supplypooldomain.ProductPayloadRule, error) {
	if productID == 0 || !s.db.Migrator().HasTable(&supplypooldomain.ProductPayloadRule{}) {
		return nil, nil
	}
	var row supplypooldomain.ProductPayloadRule
	err := s.db.Where("product_id = ?", productID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) UpsertProductPayloadRule(rule *supplypooldomain.ProductPayloadRule) error {
	if rule == nil || rule.ProductID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		var existing supplypooldomain.ProductPayloadRule
		err := tx.Where("product_id = ?", rule.ProductID).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			rule.CreatedAt = now
			rule.UpdatedAt = now
			return tx.Create(rule).Error
		}
		if err != nil {
			return err
		}
		rule.ID = existing.ID
		rule.CreatedAt = existing.CreatedAt
		rule.UpdatedAt = now
		return tx.Model(&existing).Select("enabled", "rules_json", "updated_at").Updates(rule).Error
	})
}

func (s *Store) UpsertOrderCostSnapshot(snap *supplypooldomain.OrderCostSnapshot) error {
	if snap == nil || snap.OrderID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	return upsertOrderCostSnapshotInTx(s.db, snap)
}

func upsertOrderCostSnapshotInTx(tx *gorm.DB, snap *supplypooldomain.OrderCostSnapshot) error {
	now := time.Now()
	snap.OrderSource = supplypooldomain.NormalizeOrderSource(snap.OrderSource)
	var existing supplypooldomain.OrderCostSnapshot
	err := tx.Where("order_id = ?", snap.OrderID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		snap.CreatedAt = now
		snap.UpdatedAt = now
		return tx.Create(snap).Error
	}
	if err != nil {
		return err
	}
	snap.ID = existing.ID
	snap.UpdatedAt = now
	if snap.OrderSource == supplypooldomain.OrderSourceRetail && existing.OrderSource != supplypooldomain.OrderSourceRetail {
		snap.OrderSource = existing.OrderSource
	}
	if snap.AgentTierID == 0 && existing.AgentTierID > 0 {
		snap.AgentTierID = existing.AgentTierID
	}
	if snap.AgentTierName == "" && existing.AgentTierName != "" {
		snap.AgentTierName = existing.AgentTierName
	}
	if existing.ManualOverride && !snap.ManualOverride {
		snap.TotalCostAmount = existing.TotalCostAmount
		snap.CostConfirmed = existing.CostConfirmed
		snap.ManualOverride = true
		snap.OverrideNote = existing.OverrideNote
	}
	return tx.Model(&existing).Select(
		"parent_order_id",
		"user_id",
		"product_id",
		"sku_id",
		"order_source",
		"agent_tier_id",
		"agent_tier_name",
		"quantity",
		"total_sell_amount",
		"total_cost_amount",
		"cost_confirmed",
		"backorder_pending",
		"manual_override",
		"override_note",
		"updated_at",
	).Updates(snap).Error
}

func (s *Store) GetOrderCostSnapshot(orderID uint) (*supplypooldomain.OrderCostSnapshot, error) {
	if orderID == 0 || !s.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		return nil, nil
	}
	var row supplypooldomain.OrderCostSnapshot
	err := s.db.Where("order_id = ?", orderID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Store) ListOrderCostSnapshots(orderIDs []uint) (map[uint]supplypooldomain.OrderCostSnapshot, error) {
	out := make(map[uint]supplypooldomain.OrderCostSnapshot, len(orderIDs))
	if len(orderIDs) == 0 || !s.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		return out, nil
	}
	var rows []supplypooldomain.OrderCostSnapshot
	if err := s.db.Where("order_id IN ?", orderIDs).Find(&rows).Error; err != nil {
		return out, err
	}
	for _, r := range rows {
		out[r.OrderID] = r
	}
	return out, nil
}

// ==================== Bridge: 代理工作台只读目录、批次、账本与 FIFO/MTO 成本闭环 ====================

func (b *Bridge) enrichSKUsWithAgentPolicies(skus []supplypoolcontract.LocalSKUView) {
	if b == nil || b.db == nil || len(skus) == 0 {
		return
	}
	for i := range skus {
		skus[i].AgentStockPolicy = supplypooldomain.AgentStockPolicyHideAllowBackorder
	}
	if !b.db.Migrator().HasTable(&supplypooldomain.AgentSKUPolicy{}) {
		return
	}
	ids := make([]uint, 0, len(skus))
	for _, s := range skus {
		ids = append(ids, s.ID)
	}
	var policies []supplypooldomain.AgentSKUPolicy
	if err := b.db.Where("sku_id IN ?", ids).Find(&policies).Error; err != nil {
		return
	}
	bySKU := make(map[uint]supplypooldomain.AgentSKUPolicy, len(policies))
	for _, p := range policies {
		bySKU[p.SKUID] = p
	}
	for i := range skus {
		if pol, ok := bySKU[skus[i].ID]; ok {
			skus[i].AgentDisplayName = pol.AgentDisplayName
			skus[i].AgentStockPolicy = supplypooldomain.NormalizeAgentStockPolicy(pol.StockPolicy)
			skus[i].RedemptionURLOverride = pol.RedemptionURLOverride
		}
	}
}

// ListOpenProductsForAgentWorkspace 返回所有已上架且开启了 API 代理白名单的本地商品、SKU 及分类名称映射。
func (b *Bridge) ListOpenProductsForAgentWorkspace() ([]supplypoolcontract.LocalProductView, map[uint]string, error) {
	catNames := make(map[uint]string)
	if b == nil || b.db == nil {
		return nil, catNames, nil
	}

	type prodRow struct {
		ID                   uint                   `gorm:"column:id"`
		CategoryID           uint                   `gorm:"column:category_id"`
		Slug                 string                 `gorm:"column:slug"`
		TitleJSON            map[string]interface{} `gorm:"column:title_json;serializer:json"`
		FulfillmentType      string                 `gorm:"column:fulfillment_type"`
		ManualFormSchemaJSON map[string]interface{} `gorm:"column:manual_form_schema_json;serializer:json"`
		UpstreamEnabled      bool                   `gorm:"column:upstream_enabled"`
		IsActive             bool                   `gorm:"column:is_active"`
		PriceAmount          money.Amount           `gorm:"column:price_amount"`
		CostPriceAmount      money.Amount           `gorm:"column:cost_price_amount"`
		SortOrder            int                    `gorm:"column:sort_order"`
	}
	type skuRow struct {
		ID               uint                   `gorm:"column:id"`
		ProductID        uint                   `gorm:"column:product_id"`
		SKUCode          string                 `gorm:"column:sku_code"`
		SpecValuesJSON   map[string]interface{} `gorm:"column:spec_values_json;serializer:json"`
		PriceAmount      money.Amount           `gorm:"column:price_amount"`
		CostPriceAmount  money.Amount           `gorm:"column:cost_price_amount"`
		UpstreamEnabled  bool                   `gorm:"column:upstream_enabled"`
		IsActive         bool                   `gorm:"column:is_active"`
		ManualStockTotal int                    `gorm:"column:manual_stock_total"`
		SortOrder        int                    `gorm:"column:sort_order"`
	}

	var prods []prodRow
	if err := b.db.Table("products").
		Where("is_active = ? AND upstream_enabled = ? AND deleted_at IS NULL", true, true).
		Order("sort_order DESC, id ASC").
		Find(&prods).Error; err != nil {
		return nil, catNames, err
	}
	if len(prods) == 0 {
		return []supplypoolcontract.LocalProductView{}, catNames, nil
	}

	prodIDs := make([]uint, 0, len(prods))
	catIDSet := make(map[uint]struct{}, len(prods))
	for _, p := range prods {
		prodIDs = append(prodIDs, p.ID)
		if p.CategoryID > 0 {
			catIDSet[p.CategoryID] = struct{}{}
		}
	}
	if len(catIDSet) > 0 && b.db.Migrator().HasTable(&categorydomain.Category{}) {
		catIDs := make([]uint, 0, len(catIDSet))
		for cid := range catIDSet {
			catIDs = append(catIDs, cid)
		}
		var cats []categorydomain.Category
		if err := b.db.Where("id IN ? AND deleted_at IS NULL", catIDs).Find(&cats).Error; err == nil {
			for _, c := range cats {
				catNames[c.ID] = pickTierPrimaryName(c.NameJSON)
			}
		}
	}

	prodCatName := make(map[uint]string, len(prods))
	for _, p := range prods {
		prodCatName[p.ID] = catNames[p.CategoryID]
	}

	var skus []skuRow
	if err := b.db.Table("product_skus").
		Where("product_id IN ? AND is_active = ? AND upstream_enabled = ? AND deleted_at IS NULL", prodIDs, true, true).
		Order("sort_order DESC, id ASC").
		Find(&skus).Error; err != nil {
		return nil, prodCatName, err
	}

	allSKUIDs := make([]uint, 0, len(skus))
	for _, s := range skus {
		allSKUIDs = append(allSKUIDs, s.ID)
	}
	autoCounts, _ := b.CountAvailableCardSecretsBatch(allSKUIDs)

	skusByProd := make(map[uint][]supplypoolcontract.LocalSKUView, len(prods))
	for _, s := range skus {
		skusByProd[s.ProductID] = append(skusByProd[s.ProductID], supplypoolcontract.LocalSKUView{
			ID:                 s.ID,
			ProductID:          s.ProductID,
			SKUCode:            s.SKUCode,
			SpecValuesJSON:     s.SpecValuesJSON,
			PriceAmount:        s.PriceAmount,
			CostPriceAmount:    s.CostPriceAmount,
			UpstreamEnabled:    s.UpstreamEnabled,
			IsActive:           s.IsActive,
			AutoStockAvailable: autoCounts[s.ID],
			ManualStockTotal:   s.ManualStockTotal,
		})
	}

	views := make([]supplypoolcontract.LocalProductView, 0, len(prods))
	for _, p := range prods {
		prodSKUs := skusByProd[p.ID]
		if len(prodSKUs) == 0 {
			continue
		}
		b.enrichSKUsWithAgentPolicies(prodSKUs)
		hasForm := false
		if fields, ok := p.ManualFormSchemaJSON["fields"].([]interface{}); ok && len(fields) > 0 {
			hasForm = true
		}
		views = append(views, supplypoolcontract.LocalProductView{
			ID:                  p.ID,
			Slug:                p.Slug,
			TitleJSON:           p.TitleJSON,
			FulfillmentType:     p.FulfillmentType,
			HasManualFormSchema: hasForm,
			UpstreamEnabled:     p.UpstreamEnabled,
			IsActive:            p.IsActive,
			PriceAmount:         p.PriceAmount,
			CostPriceAmount:     p.CostPriceAmount,
			SKUs:                prodSKUs,
		})
	}
	return views, prodCatName, nil
}

func (b *Bridge) resolveSiteDefaultRedemptionURL() string {
	if b != nil && b.settings != nil {
		if cfg, err := b.settings.GetApiCredentialConfig(); err == nil {
			if u := supplypooldomain.NormalizeRedemptionURL(cfg.DefaultRedemptionURL); u != "" {
				return u
			}
		}
	}
	return settingsintegration.DefaultApiCredentialConfig().DefaultRedemptionURL
}

func resolveSKUAgentDisplayName(prodTitle jsonmap.JSON, spec jsonmap.JSON, skuCode string, customName string) string {
	if strings.TrimSpace(customName) != "" {
		return strings.TrimSpace(customName)
	}
	pName := pickTierPrimaryName(prodTitle)
	sName := pickTierPrimaryName(spec)
	if sName == "" && strings.TrimSpace(skuCode) != "" && !strings.EqualFold(strings.TrimSpace(skuCode), "DEFAULT") {
		sName = strings.TrimSpace(skuCode)
	}
	if sName != "" && sName != pName {
		return pName + " · " + sName
	}
	return pName
}

// ListAgentWorkspaceBatches 查询指定代理的采购批次列表（仅返回代理订单，屏蔽零售单与任何内部成本/上游字段，支持按 status 服务端跨页精准筛选）。
// 返回值：items, total, processingCount（正在处理发货的订单笔数，用于左侧导航角标）, err
func (b *Bridge) ListAgentWorkspaceBatches(userID uint, page, pageSize int, statusFilter string, includeCodes bool) ([]supplypoolcontract.AgentWorkspaceBatchSummary, int64, int, error) {
	if b == nil || b.db == nil || userID == 0 {
		return []supplypoolcontract.AgentWorkspaceBatchSummary{}, 0, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	// 代理采购单集合：包含写入了 downstream_order_refs（API & /agent 工作台）或 order_cost_snapshots 为 agent_* 的父订单
	agentRootIDs := b.findAgentRootOrderIDs(userID)
	if len(agentRootIDs) == 0 {
		return []supplypoolcontract.AgentWorkspaceBatchSummary{}, 0, 0, nil
	}

	processingStatuses := []string{constants.OrderStatusPaid, constants.OrderStatusFulfilling, constants.OrderStatusPartiallyDelivered}
	var processingCnt int64
	_ = b.db.Model(&orderdomain.Order{}).
		Where("id IN ? AND user_id = ? AND status IN ? AND deleted_at IS NULL",
			agentRootIDs, userID, processingStatuses).
		Count(&processingCnt).Error

	baseQ := b.db.Model(&orderdomain.Order{}).
		Where("id IN ? AND user_id = ? AND status <> ? AND deleted_at IS NULL",
			agentRootIDs, userID, constants.OrderStatusPendingPayment)

	switch strings.ToLower(strings.TrimSpace(statusFilter)) {
	case "processing":
		baseQ = baseQ.Where("status IN ?", processingStatuses)
	case "delivered":
		baseQ = baseQ.Where("status IN ?", []string{constants.OrderStatusDelivered, constants.OrderStatusCompleted, constants.OrderStatusPartiallyRefunded})
	}

	var total int64
	if err := baseQ.Count(&total).Error; err != nil {
		return nil, 0, int(processingCnt), err
	}

	var roots []orderdomain.Order
	if err := baseQ.Preload("Items").
		Preload("Fulfillment").
		Preload("Children", "deleted_at IS NULL").
		Preload("Children.Items").
		Preload("Children.Fulfillment").
		Order("id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&roots).Error; err != nil {
		return nil, 0, int(processingCnt), err
	}

	items := b.buildAgentBatchSummaries(roots, includeCodes)
	return items, total, int(processingCnt), nil
}

func (b *Bridge) GetAgentWorkspaceBatchDetail(userID uint, orderNo string) (*supplypoolcontract.AgentWorkspaceBatchSummary, error) {
	if b == nil || b.db == nil || userID == 0 || strings.TrimSpace(orderNo) == "" {
		return nil, nil
	}
	agentRootIDs := b.findAgentRootOrderIDs(userID)
	if len(agentRootIDs) == 0 {
		return nil, nil
	}
	var root orderdomain.Order
	err := b.db.Preload("Items").
		Preload("Fulfillment").
		Preload("Children", "deleted_at IS NULL").
		Preload("Children.Items").
		Preload("Children.Fulfillment").
		Where("id IN ? AND order_no = ? AND user_id = ? AND parent_id IS NULL AND deleted_at IS NULL", agentRootIDs, strings.TrimSpace(orderNo), userID).
		First(&root).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	list := b.buildAgentBatchSummaries([]orderdomain.Order{root}, true)
	if len(list) == 0 {
		return nil, nil
	}
	return &list[0], nil
}

func (b *Bridge) findAgentRootOrderIDs(userID uint) []uint {
	idSet := make(map[uint]struct{})
	if b.db.Migrator().HasTable(&downstreamcallbackdomain.OrderRef{}) {
		var refOrderIDs []uint
		if err := b.db.Table("downstream_order_refs AS r").
			Joins("JOIN orders AS o ON o.id = r.order_id").
			Where("o.user_id = ? AND o.parent_id IS NULL AND o.deleted_at IS NULL", userID).
			Pluck("o.id", &refOrderIDs).Error; err == nil {
			for _, id := range refOrderIDs {
				idSet[id] = struct{}{}
			}
		}
	}
	if b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		var snaps []struct {
			OrderID       uint
			ParentOrderID uint
		}
		if err := b.db.Model(&supplypooldomain.OrderCostSnapshot{}).
			Select("order_id, parent_order_id").
			Where("user_id = ? AND order_source IN ?", userID, []string{supplypooldomain.OrderSourceAgentWeb, supplypooldomain.OrderSourceAgentAPI}).
			Scan(&snaps).Error; err == nil {
			for _, sn := range snaps {
				if sn.ParentOrderID > 0 {
					idSet[sn.ParentOrderID] = struct{}{}
				} else if sn.OrderID > 0 {
					idSet[sn.OrderID] = struct{}{}
				}
			}
		}
	}
	out := make([]uint, 0, len(idSet))
	for id := range idSet {
		out = append(out, id)
	}
	return out
}

func (b *Bridge) buildAgentBatchSummaries(roots []orderdomain.Order, includeCodes bool) []supplypoolcontract.AgentWorkspaceBatchSummary {
	if len(roots) == 0 {
		return []supplypoolcontract.AgentWorkspaceBatchSummary{}
	}
	skuIDSet := make(map[uint]struct{})
	for _, r := range roots {
		for _, it := range r.Items {
			if it.SKUID > 0 {
				skuIDSet[it.SKUID] = struct{}{}
			}
		}
		for _, ch := range r.Children {
			for _, it := range ch.Items {
				if it.SKUID > 0 {
					skuIDSet[it.SKUID] = struct{}{}
				}
			}
		}
	}
	polBySKU := make(map[uint]supplypooldomain.AgentSKUPolicy)
	if len(skuIDSet) > 0 && b.db.Migrator().HasTable(&supplypooldomain.AgentSKUPolicy{}) {
		skuIDs := make([]uint, 0, len(skuIDSet))
		for sid := range skuIDSet {
			skuIDs = append(skuIDs, sid)
		}
		var pols []supplypooldomain.AgentSKUPolicy
		if err := b.db.Where("sku_id IN ?", skuIDs).Find(&pols).Error; err == nil {
			for _, p := range pols {
				polBySKU[p.SKUID] = p
			}
		}
	}

	defaultRedeemURL := b.resolveSiteDefaultRedemptionURL()
	out := make([]supplypoolcontract.AgentWorkspaceBatchSummary, 0, len(roots))
	for _, r := range roots {
		leaves := r.Children
		if len(leaves) == 0 {
			leaves = []orderdomain.Order{r}
		}
		var firstItem orderdomain.OrderItem
		if len(leaves[0].Items) > 0 {
			firstItem = leaves[0].Items[0]
		} else if len(r.Items) > 0 {
			firstItem = r.Items[0]
		}

		pol := polBySKU[firstItem.SKUID]
		var specMap jsonmap.JSON
		skuCode := ""
		if firstItem.SKUSnapshotJSON != nil {
			if sc, ok := firstItem.SKUSnapshotJSON["sku_code"].(string); ok {
				skuCode = sc
			}
			if sv, ok := firstItem.SKUSnapshotJSON["spec_values"].(map[string]interface{}); ok {
				specMap = sv
			}
		}
		displayName := resolveSKUAgentDisplayName(firstItem.TitleJSON, specMap, skuCode, pol.AgentDisplayName)
		redeemURL := supplypooldomain.ResolveNeutralRedemptionURL(pol.RedemptionURLOverride, defaultRedeemURL)

		var allCodes []string
		for _, lf := range leaves {
			if lf.Fulfillment != nil && strings.TrimSpace(lf.Fulfillment.Payload) != "" {
				allCodes = append(allCodes, supplypooldomain.ExtractPureCardCodes(lf.Fulfillment.Payload)...)
			}
		}

		normStatus := "processing"
		statusText := "正在处理发货..."
		switch r.Status {
		case constants.OrderStatusDelivered, constants.OrderStatusCompleted:
			normStatus = "delivered"
			statusText = "已发货"
		case constants.OrderStatusRefunded, constants.OrderStatusPartiallyRefunded:
			if len(allCodes) > 0 {
				normStatus = "delivered"
				statusText = "部分退款"
			} else {
				normStatus = "refunded"
				statusText = "已退款"
			}
		case constants.OrderStatusCanceled:
			normStatus = "canceled"
			statusText = "已取消"
		default:
			normStatus = "processing"
			statusText = "正在处理发货..."
		}

		qty := firstItem.Quantity
		if qty <= 0 {
			qty = 1
		}
		row := supplypoolcontract.AgentWorkspaceBatchSummary{
			OrderID:        r.ID,
			OrderNo:        r.OrderNo,
			ProductID:      firstItem.ProductID,
			SKUID:          firstItem.SKUID,
			DisplayName:    displayName,
			Quantity:       qty,
			UnitPrice:      firstItem.UnitPrice.StringFixed(2),
			TotalAmount:    r.TotalAmount.StringFixed(2),
			RefundedAmount: r.RefundedAmount.StringFixed(2),
			Currency:       r.Currency,
			Status:         normStatus,
			StatusText:     statusText,
			RedemptionURL:  redeemURL,
			DeliveredCount: len(allCodes),
			CreatedAt:      r.CreatedAt,
			PaidAt:         r.PaidAt,
		}
		if includeCodes && len(allCodes) > 0 {
			row.PureCodes = allCodes
		}
		out = append(out, row)
	}
	return out
}

func (b *Bridge) ListAgentWorkspaceRecharges(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceRechargeRow, int64, error) {
	if b == nil || b.db == nil || userID == 0 || !b.db.Migrator().HasTable(&walletdomain.RechargeOrder{}) {
		return []supplypoolcontract.AgentWorkspaceRechargeRow{}, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := b.db.Model(&walletdomain.RechargeOrder{}).Where("user_id = ? AND deleted_at IS NULL", userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []walletdomain.RechargeOrder
	if err := q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]supplypoolcontract.AgentWorkspaceRechargeRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, supplypoolcontract.AgentWorkspaceRechargeRow{
			RechargeNo:     r.RechargeNo,
			Amount:         r.Amount.StringFixed(2),
			PayableAmount:  r.PayableAmount.StringFixed(2),
			FeeAmount:      r.FeeAmount.StringFixed(2),
			RefundedAmount: r.RefundedAmount.StringFixed(2),
			Currency:       r.Currency,
			Status:         r.Status,
			CreatedAt:      r.CreatedAt,
			PaidAt:         r.PaidAt,
		})
	}
	return out, total, nil
}

func (b *Bridge) ListAgentWorkspaceTransactions(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceTxnRow, int64, error) {
	if b == nil || b.db == nil || userID == 0 || !b.db.Migrator().HasTable(&walletdomain.Transaction{}) {
		return []supplypoolcontract.AgentWorkspaceTxnRow{}, 0, nil
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 30
	}
	q := b.db.Model(&walletdomain.Transaction{}).Where("user_id = ? AND deleted_at IS NULL", userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []walletdomain.Transaction
	if err := q.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]supplypoolcontract.AgentWorkspaceTxnRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, supplypoolcontract.AgentWorkspaceTxnRow{
			ID:            r.ID,
			Type:          r.Type,
			Direction:     r.Direction,
			Amount:        r.Amount.StringFixed(2),
			BalanceBefore: r.BalanceBefore.StringFixed(2),
			BalanceAfter:  r.BalanceAfter.StringFixed(2),
			Currency:      r.Currency,
			Reference:     r.Reference,
			Remark:        r.Remark,
			CreatedAt:     r.CreatedAt,
		})
	}
	return out, total, nil
}

// RecordOrderCostFromFulfillment 按叶子订单实际核销的 card_secrets 关联的 card_batch_costs (FIFO) + PoolPlan 上游采购额计算真实总成本快照并写入 order_cost_snapshots。
func (b *Bridge) RecordOrderCostFromFulfillment(rootOrLeafOrderID uint, orderSource string, tierID uint, tierName string, backorderPending bool) error {
	if b == nil || b.db == nil || rootOrLeafOrderID == 0 || !b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		return nil
	}
	var ord orderdomain.Order
	if err := b.db.Preload("Items").Preload("Children.Items").Where("deleted_at IS NULL").First(&ord, rootOrLeafOrderID).Error; err != nil {
		return err
	}
	leaves := ord.Children
	parentID := ord.ID
	if len(leaves) == 0 {
		leaves = []orderdomain.Order{ord}
		parentID = 0
		if ord.ParentID != nil {
			parentID = *ord.ParentID
		}
	}

	for _, lf := range leaves {
		if err := b.recordSingleLeafCostSnapshot(lf, parentID, orderSource, tierID, tierName, backorderPending); err != nil {
			return err
		}
	}
	return nil
}

func (b *Bridge) recordSingleLeafCostSnapshot(leaf orderdomain.Order, parentID uint, orderSource string, tierID uint, tierName string, backorderPending bool) error {
	var prodID, skuID uint
	var qty int
	fallbackUnitCost := decimal.Zero
	if len(leaf.Items) > 0 {
		it := leaf.Items[0]
		prodID = it.ProductID
		skuID = it.SKUID
		qty = it.Quantity
		fallbackUnitCost = it.CostPrice.Decimal
		if tierID == 0 && it.SKUSnapshotJSON != nil {
			if rawID, ok := it.SKUSnapshotJSON["agent_tier_id"].(float64); ok && rawID > 0 {
				tierID = uint(rawID)
			}
			if rawName, ok := it.SKUSnapshotJSON["agent_tier_name"].(string); ok && rawName != "" && tierName == "" {
				tierName = rawName
			}
		}
	}

	totalCost := decimal.Zero
	costConfirmed := false

	if !backorderPending {
		// 1. 累加该子订单已核销本地卡密的 FIFO 批次成本
		var secrets []cardsecretdomain.Secret
		_ = b.db.Where("order_id = ? AND status = ? AND deleted_at IS NULL", leaf.ID, cardsecretdomain.StatusUsed).Find(&secrets).Error

		batchIDSet := make(map[uint]struct{})
		for _, sec := range secrets {
			if sec.BatchID != nil && *sec.BatchID > 0 {
				batchIDSet[*sec.BatchID] = struct{}{}
			}
		}
		batchCostMap := make(map[uint]supplypooldomain.CardBatchCost)
		if len(batchIDSet) > 0 && b.db.Migrator().HasTable(&supplypooldomain.CardBatchCost{}) {
			bIDs := make([]uint, 0, len(batchIDSet))
			for bid := range batchIDSet {
				bIDs = append(bIDs, bid)
			}
			var bcRows []supplypooldomain.CardBatchCost
			if err := b.db.Where("batch_id IN ?", bIDs).Find(&bcRows).Error; err == nil {
				for _, bc := range bcRows {
					batchCostMap[bc.BatchID] = bc
				}
			}
		}

		allLocalConfirmed := len(secrets) > 0
		for _, sec := range secrets {
			if sec.BatchID != nil {
				if bc, ok := batchCostMap[*sec.BatchID]; ok && bc.CostConfirmed && bc.UnitCost.Decimal.IsPositive() {
					totalCost = totalCost.Add(bc.UnitCost.Decimal)
					continue
				}
			}
			if fallbackUnitCost.IsPositive() {
				totalCost = totalCost.Add(fallbackUnitCost)
			} else {
				allLocalConfirmed = false
			}
		}

		// 2. 若存在供货池拼单计划，加上上游分片实际采购额
		hasPoolPlan := false
		poolAllConfirmed := false
		if b.db.Migrator().HasTable(&supplypooldomain.PoolPlan{}) {
			var plan supplypooldomain.PoolPlan
			if err := b.db.Where("local_order_id = ? AND deleted_at IS NULL", leaf.ID).First(&plan).Error; err == nil {
				hasPoolPlan = true
				totalCost = totalCost.Add(plan.ActualCostTotal.Decimal)
				if plan.Status == supplypooldomain.PlanStatusFulfilled || plan.Status == supplypooldomain.PlanStatusPartiallyFulfilled {
					poolAllConfirmed = (len(secrets) == 0 || allLocalConfirmed)
				}
			}
		}

		if hasPoolPlan {
			costConfirmed = poolAllConfirmed
		} else if len(secrets) > 0 {
			costConfirmed = allLocalConfirmed
		} else if (leaf.Status == constants.OrderStatusDelivered || leaf.Status == constants.OrderStatusCompleted) && fallbackUnitCost.IsPositive() && qty > 0 {
			totalCost = fallbackUnitCost.Mul(decimal.NewFromInt(int64(qty)))
			costConfirmed = true
		}
	}

	snap := &supplypooldomain.OrderCostSnapshot{
		OrderID:          leaf.ID,
		ParentOrderID:    parentID,
		UserID:           leaf.UserID,
		ProductID:        prodID,
		SKUID:            skuID,
		OrderSource:      orderSource,
		AgentTierID:      tierID,
		AgentTierName:    tierName,
		Quantity:         qty,
		TotalSellAmount:  leaf.TotalAmount,
		TotalCostAmount:  money.FromDecimal(totalCost.Round(4)),
		CostConfirmed:    costConfirmed,
		BackorderPending: backorderPending,
	}
	return upsertOrderCostSnapshotInTx(b.db, snap)
}

// DeliverMTOOrderWithCost 站长在后台对 MTO 超额待配货单（或人工交付单）一次性粘贴 N 张卡密直发，并同步记录当次采购单卡成本。
func (b *Bridge) DeliverMTOOrderWithCost(orderID uint, adminID uint, rawPayload string, unitCost *decimal.Decimal) error {
	if b == nil || b.db == nil || orderID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	cleaned, lineCount := supplypooldomain.MergePayloads(rawPayload)
	if lineCount == 0 {
		return supplypoolcontract.ErrInvalidInput
	}

	var ord orderdomain.Order
	if err := b.db.Preload("Items").Preload("Children.Items").Where("deleted_at IS NULL").First(&ord, orderID).Error; err != nil {
		return err
	}
	// 若传入的是父订单 ID 且只有一个子订单，自动定位到叶子子订单执行交付
	targetLeaf := ord
	var parentID *uint = ord.ParentID
	if ord.ParentID == nil && len(ord.Children) == 1 {
		targetLeaf = ord.Children[0]
		pid := ord.ID
		parentID = &pid
	} else if ord.ParentID == nil && len(ord.Children) > 1 {
		return fmt.Errorf("%w: 请针对具体子订单执行交付", supplypoolcontract.ErrInvalidInput)
	}

	expectedQty := 1
	var prodID, skuID uint
	fallbackCost := decimal.Zero
	if len(targetLeaf.Items) > 0 {
		expectedQty = targetLeaf.Items[0].Quantity
		prodID = targetLeaf.Items[0].ProductID
		skuID = targetLeaf.Items[0].SKUID
		fallbackCost = targetLeaf.Items[0].CostPrice.Decimal
	}
	if lineCount < expectedQty {
		return fmt.Errorf("%w: 订单需交付 %d 张卡密，当前仅粘贴 %d 行", supplypoolcontract.ErrInvalidInput, expectedQty, lineCount)
	}

	effectiveUnitCost := fallbackCost
	costConfirmed := fallbackCost.IsPositive()
	if unitCost != nil {
		if unitCost.IsNegative() {
			return supplypoolcontract.ErrInvalidInput
		}
		effectiveUnitCost = *unitCost
		costConfirmed = true
	}
	totalCost := effectiveUnitCost.Mul(decimal.NewFromInt(int64(lineCount))).Round(4)

	sendEmail := false
	if b.queue != nil {
		if b.settings == nil {
			sendEmail = true
		} else if smtpSetting, err := b.settings.GetSMTPSetting(b.defaultEmailConfig); err == nil && smtpSetting.Enabled && smtpSetting.OrderNotificationEnabled {
			sendEmail = true
		}
	}

	now := time.Now()
	notifyRootID := targetLeaf.ID
	if parentID != nil && *parentID > 0 {
		notifyRootID = *parentID
	}
	durablePayment := false
	delivered := false

	err := b.db.Transaction(func(tx *gorm.DB) error {
		durable, guardErr := lockFixedPaymentDeliveryInTx(tx, notifyRootID)
		if guardErr != nil {
			return guardErr
		}
		durablePayment = durable

		var locked orderdomain.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, targetLeaf.ID).Error; err != nil {
			return err
		}
		if locked.Status != constants.OrderStatusPaid && locked.Status != constants.OrderStatusFulfilling {
			return supplypoolcontract.ErrPlanStatusInvalid
		}

		var existing fulfillmentdomain.Fulfillment
		fErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("order_id = ?", locked.ID).First(&existing).Error
		if fErr == nil {
			return errors.New("order already fulfilled")
		}
		if !errors.Is(fErr, gorm.ErrRecordNotFound) {
			return fErr
		}

		var deliveredBy *uint
		if adminID > 0 {
			deliveredBy = &adminID
		}
		rec := fulfillmentdomain.Fulfillment{
			OrderID:     locked.ID,
			Type:        constants.FulfillmentTypeManual,
			Status:      constants.FulfillmentStatusDelivered,
			Payload:     cleaned,
			DeliveredBy: deliveredBy,
			DeliveredAt: &now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		if err := tx.Model(&orderdomain.Order{}).Where("id = ?", locked.ID).Updates(map[string]interface{}{
			"status":     constants.OrderStatusDelivered,
			"updated_at": now,
		}).Error; err != nil {
			return err
		}

		pIDVal := uint(0)
		if parentID != nil {
			pIDVal = *parentID
		}
		snap := &supplypooldomain.OrderCostSnapshot{
			OrderID:          locked.ID,
			ParentOrderID:    pIDVal,
			UserID:           locked.UserID,
			ProductID:        prodID,
			SKUID:            skuID,
			OrderSource:      supplypooldomain.OrderSourceAgentWeb,
			Quantity:         lineCount,
			TotalSellAmount:  locked.TotalAmount,
			TotalCostAmount:  money.FromDecimal(totalCost),
			CostConfirmed:    costConfirmed,
			BackorderPending: false,
		}
		if err := upsertOrderCostSnapshotInTx(tx, snap); err != nil {
			return err
		}
		delivered = true
		return nil
	})
	if err != nil {
		return err
	}

	if delivered && parentID != nil && *parentID > 0 {
		_ = b.syncParentOrderStatus(*parentID, now)
	}
	if delivered && !durablePayment {
		if sendEmail {
			b.enqueueOrderDeliveredEmail(notifyRootID)
		}
		b.TriggerPostDeliveryNotifications(supplypoolcontract.DeliveryOutcome{
			Delivered:      true,
			DurablePayment: false,
			NotifyOrderID:  notifyRootID,
			UserID:         targetLeaf.UserID,
		})
	}
	return nil
}

// RecalculateSnapshotsForBatch 在管理员为某卡密批次录入/修正单卡进货价后，持久化 CardBatchCost 并回刷所有消费过该批次卡密的订单真实成本快照。
func (b *Bridge) RecalculateSnapshotsForBatch(batchID uint, unitCost decimal.Decimal, confirmed bool) (int, error) {
	if b == nil || b.db == nil || batchID == 0 || unitCost.IsNegative() {
		return 0, supplypoolcontract.ErrInvalidInput
	}
	var batch cardsecretdomain.Batch
	if err := b.db.Where("id = ? AND deleted_at IS NULL", batchID).First(&batch).Error; err != nil {
		return 0, err
	}

	now := time.Now()
	rec := supplypooldomain.CardBatchCost{
		BatchID:       batch.ID,
		ProductID:     batch.ProductID,
		SKUID:         batch.SKUID,
		UnitCost:      money.FromDecimal(unitCost.Round(4)),
		CostConfirmed: confirmed && !unitCost.IsNegative(),
		UpdatedAt:     now,
	}
	var existing supplypooldomain.CardBatchCost
	err := b.db.Where("batch_id = ?", batch.ID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		rec.CreatedAt = now
		if err := b.db.Create(&rec).Error; err != nil {
			return 0, err
		}
	} else if err != nil {
		return 0, err
	} else {
		if err := b.db.Model(&existing).Select("product_id", "sku_id", "unit_cost", "cost_confirmed", "updated_at").Updates(&rec).Error; err != nil {
			return 0, err
		}
	}

	// 查找所有已核销该批次卡密的子订单并重算其真实成本快照
	var orderIDs []uint
	if err := b.db.Model(&cardsecretdomain.Secret{}).
		Where("batch_id = ? AND status = ? AND order_id IS NOT NULL AND deleted_at IS NULL", batch.ID, cardsecretdomain.StatusUsed).
		Distinct("order_id").
		Pluck("order_id", &orderIDs).Error; err != nil || len(orderIDs) == 0 {
		return 0, err
	}

	updated := 0
	for _, oid := range orderIDs {
		if oid == 0 {
			continue
		}
		if err := b.RecordOrderCostFromFulfillment(oid, supplypooldomain.OrderSourceRetail, 0, "", false); err == nil {
			updated++
		}
	}
	return updated, nil
}

// GetOrderCostOverrideView 读取父订单或叶子订单当前的成本快照视图（供后台「换卡 / 改成本」弹窗回显）。
func (b *Bridge) GetOrderCostOverrideView(rootOrLeafOrderID uint) (*supplypoolcontract.OrderCostOverrideView, error) {
	if b == nil || b.db == nil || rootOrLeafOrderID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	var ord orderdomain.Order
	if err := b.db.Preload("Items").Preload("Children.Items").Where("deleted_at IS NULL").First(&ord, rootOrLeafOrderID).Error; err != nil {
		return nil, err
	}
	leaves := ord.Children
	if len(leaves) == 0 {
		leaves = []orderdomain.Order{ord}
	}
	qty := 0
	itemCostSum := decimal.Zero
	leafIDs := make([]uint, 0, len(leaves))
	for _, lf := range leaves {
		leafIDs = append(leafIDs, lf.ID)
		for _, it := range lf.Items {
			qty += it.Quantity
			itemCostSum = itemCostSum.Add(it.CostPrice.Decimal.Mul(decimal.NewFromInt(int64(it.Quantity))))
		}
	}
	if qty <= 0 {
		qty = 1
	}

	view := &supplypoolcontract.OrderCostOverrideView{
		OrderID:         ord.ID,
		LeafOrderID:     leaves[0].ID,
		OrderNo:         ord.OrderNo,
		Quantity:        qty,
		TotalSellAmount: ord.TotalAmount.StringFixed(2),
		TotalCostAmount: itemCostSum.Round(2).StringFixed(2),
		CostConfirmed:   itemCostSum.IsPositive(),
		ManualOverride:  false,
		OverrideNote:    "",
	}

	if b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		var snaps []supplypooldomain.OrderCostSnapshot
		if err := b.db.Where("order_id IN ?", leafIDs).Order("id ASC").Find(&snaps).Error; err == nil && len(snaps) > 0 {
			snapSum := decimal.Zero
			allConf := true
			anyManual := false
			note := ""
			for _, sn := range snaps {
				snapSum = snapSum.Add(sn.TotalCostAmount.Decimal)
				if !sn.CostConfirmed {
					allConf = false
				}
				if sn.ManualOverride {
					anyManual = true
					if note == "" && sn.OverrideNote != "" {
						note = sn.OverrideNote
					}
				}
			}
			view.TotalCostAmount = snapSum.Round(2).StringFixed(2)
			view.CostConfirmed = allConf
			view.ManualOverride = anyManual
			view.OverrideNote = note
		}
	}
	return view, nil
}

// OverrideOrderCost 人工换卡或补差价后直接覆盖该订单总成本（置 manual_override=true 防止被批次重算或中心卡密指纹覆盖；clearOverride=true 时清除人工锁并重算）。
func (b *Bridge) OverrideOrderCost(rootOrLeafOrderID uint, totalCost decimal.Decimal, note string, clearOverride bool) (*supplypoolcontract.OrderCostOverrideView, error) {
	if b == nil || b.db == nil || rootOrLeafOrderID == 0 || (!clearOverride && totalCost.IsNegative()) {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	var ord orderdomain.Order
	if err := b.db.Preload("Items").Preload("Children.Items").Where("deleted_at IS NULL").First(&ord, rootOrLeafOrderID).Error; err != nil {
		return nil, err
	}
	leaves := ord.Children
	parentID := ord.ID
	if len(leaves) == 0 {
		leaves = []orderdomain.Order{ord}
		parentID = 0
		if ord.ParentID != nil {
			parentID = *ord.ParentID
		}
	}

	trimmedNote := strings.TrimSpace(note)
	if len([]rune(trimmedNote)) > 200 {
		trimmedNote = string([]rune(trimmedNote)[:200])
	}

	if clearOverride {
		leafIDs := make([]uint, 0, len(leaves))
		for _, lf := range leaves {
			leafIDs = append(leafIDs, lf.ID)
		}
		if b.db.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
			if err := b.db.Model(&supplypooldomain.OrderCostSnapshot{}).
				Where("order_id IN ?", leafIDs).
				Updates(map[string]interface{}{
					"manual_override": false,
					"override_note":   "",
					"updated_at":      time.Now(),
				}).Error; err != nil {
				return nil, err
			}
		}
		_ = b.RecordOrderCostFromFulfillment(ord.ID, supplypooldomain.OrderSourceRetail, 0, "", false)
		return b.GetOrderCostOverrideView(ord.ID)
	}

	err := b.db.Transaction(func(tx *gorm.DB) error {
		remaining := totalCost.Round(4)
		for idx, lf := range leaves {
			leafCost := remaining
			if len(leaves) > 1 && idx < len(leaves)-1 {
				if ord.TotalAmount.Decimal.IsPositive() {
					ratio := lf.TotalAmount.Decimal.Div(ord.TotalAmount.Decimal)
					leafCost = totalCost.Mul(ratio).Round(4)
				} else {
					leafCost = totalCost.Div(decimal.NewFromInt(int64(len(leaves)))).Round(4)
				}
				remaining = remaining.Sub(leafCost)
			}

			var prodID, skuID uint
			qty := 1
			if len(lf.Items) > 0 {
				prodID = lf.Items[0].ProductID
				skuID = lf.Items[0].SKUID
				if lf.Items[0].Quantity > 0 {
					qty = lf.Items[0].Quantity
				}
				unitItemCost := leafCost.Div(decimal.NewFromInt(int64(qty))).Round(2)
				_ = tx.Model(&orderdomain.OrderItem{}).
					Where("id = ?", lf.Items[0].ID).
					Update("cost_price", money.FromDecimal(unitItemCost)).Error
			}

			snap := &supplypooldomain.OrderCostSnapshot{
				OrderID:          lf.ID,
				ParentOrderID:    parentID,
				UserID:           lf.UserID,
				ProductID:        prodID,
				SKUID:            skuID,
				OrderSource:      supplypooldomain.OrderSourceRetail,
				Quantity:         qty,
				TotalSellAmount:  lf.TotalAmount,
				TotalCostAmount:  money.FromDecimal(leafCost),
				CostConfirmed:    true,
				BackorderPending: false,
				ManualOverride:   true,
				OverrideNote:     trimmedNote,
			}
			if err := upsertOrderCostSnapshotInTx(tx, snap); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b.GetOrderCostOverrideView(ord.ID)
}
