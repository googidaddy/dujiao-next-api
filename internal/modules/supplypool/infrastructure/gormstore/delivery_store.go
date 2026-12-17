package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore/automation"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/mailpolicy"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/telegramidentity"
	"github.com/hibiken/asynq"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type StatusEmailEnqueuer interface {
	EnqueueOrderStatusEmail(payload queue.OrderStatusEmailPayload, opts ...asynq.Option) error
}

type DownstreamEnqueuer interface {
	EnqueueCallback(orderID uint)
}

type BotFulfillNotifier interface {
	NotifyBotOrderFulfilled(userID uint, orderID uint)
}

type PartialRefunder interface {
	ManualRefundPortion(orderID uint, amount decimal.Decimal, remark string) error
}

// BridgeOptions 声明供货池与本地商品、卡密、订单交付及支付守卫之间的持久化桥接参数。
type BridgeOptions struct {
	DB                 *gorm.DB
	Queue              StatusEmailEnqueuer
	Settings           *settingsapp.Service
	DefaultEmailConfig config.EmailConfig
	Downstream         DownstreamEnqueuer
	BotNotifier        BotFulfillNotifier
	Refunder           PartialRefunder
}

// Bridge 在 gormstore 层安全实现 CatalogBridge 与 OrderDeliveryBridge，严格遵守 SQLite 单连接事务与链核验交付守卫。
type Bridge struct {
	db                 *gorm.DB
	queue              StatusEmailEnqueuer
	settings           *settingsapp.Service
	defaultEmailConfig config.EmailConfig
	downstream         DownstreamEnqueuer
	botNotifier        BotFulfillNotifier
	refunder           PartialRefunder
}

var (
	_ supplypoolcontract.CatalogBridge       = (*Bridge)(nil)
	_ supplypoolcontract.OrderDeliveryBridge = (*Bridge)(nil)
)

func NewBridge(opts BridgeOptions) *Bridge {
	return &Bridge{
		db:                 opts.DB,
		queue:              opts.Queue,
		settings:           opts.Settings,
		defaultEmailConfig: opts.DefaultEmailConfig,
		downstream:         opts.Downstream,
		botNotifier:        opts.BotNotifier,
		refunder:           opts.Refunder,
	}
}

func (b *Bridge) SetSettings(s *settingsapp.Service)  { b.settings = s }
func (b *Bridge) SetDownstream(d DownstreamEnqueuer)  { b.downstream = d }
func (b *Bridge) SetBotNotifier(n BotFulfillNotifier) { b.botNotifier = n }
func (b *Bridge) SetRefunder(r PartialRefunder)       { b.refunder = r }

type bridgeProductRow struct {
	ID                   uint         `gorm:"primarykey"`
	TitleJSON            string       `gorm:"column:title_json"`
	FulfillmentType      string       `gorm:"column:fulfillment_type"`
	ManualFormSchemaJSON string       `gorm:"column:manual_form_schema_json"`
	IsActive             bool         `gorm:"column:is_active"`
	PriceAmount          money.Amount `gorm:"column:price_amount"`
	CostPriceAmount      money.Amount `gorm:"column:cost_price_amount"`
}

func (bridgeProductRow) TableName() string { return "products" }

func (b *Bridge) GetProductWithSKUs(productID uint) (*supplypoolcontract.LocalProductView, error) {
	var p orderdomain.OrderItem // unused type check anchor avoided; use direct catalog models via SQL/GORM
	_ = p

	type productRecord struct {
		ID                   uint                   `gorm:"primarykey"`
		Slug                 string                 `gorm:"column:slug"`
		TitleJSON            map[string]interface{} `gorm:"column:title_json;serializer:json"`
		FulfillmentType      string                 `gorm:"column:fulfillment_type"`
		ManualFormSchemaJSON map[string]interface{} `gorm:"column:manual_form_schema_json;serializer:json"`
		UpstreamEnabled      bool                   `gorm:"column:upstream_enabled"`
		IsActive             bool                   `gorm:"column:is_active"`
		PriceAmount          money.Amount           `gorm:"column:price_amount"`
		CostPriceAmount      money.Amount           `gorm:"column:cost_price_amount"`
		DeletedAt            gorm.DeletedAt         `gorm:"index"`
	}
	type skuRecord struct {
		ID               uint                   `gorm:"primarykey"`
		ProductID        uint                   `gorm:"column:product_id"`
		SKUCode          string                 `gorm:"column:sku_code"`
		SpecValuesJSON   map[string]interface{} `gorm:"column:spec_values_json;serializer:json"`
		PriceAmount      money.Amount           `gorm:"column:price_amount"`
		CostPriceAmount  money.Amount           `gorm:"column:cost_price_amount"`
		UpstreamEnabled  bool                   `gorm:"column:upstream_enabled"`
		IsActive         bool                   `gorm:"column:is_active"`
		ManualStockTotal int                    `gorm:"column:manual_stock_total"`
		SortOrder        int                    `gorm:"column:sort_order"`
		DeletedAt        gorm.DeletedAt         `gorm:"index"`
	}

	var prod productRecord
	if err := b.db.Table("products").Where("id = ? AND deleted_at IS NULL", productID).First(&prod).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	var skus []skuRecord
	if err := b.db.Table("product_skus").Where("product_id = ? AND deleted_at IS NULL", productID).Order("sort_order DESC, id ASC").Find(&skus).Error; err != nil {
		return nil, err
	}

	skuIDs := make([]uint, 0, len(skus))
	for _, sku := range skus {
		skuIDs = append(skuIDs, sku.ID)
	}
	autoCounts, _ := b.CountAvailableCardSecretsBatch(skuIDs)

	hasForm := false
	if fields, ok := prod.ManualFormSchemaJSON["fields"].([]interface{}); ok && len(fields) > 0 {
		hasForm = true
	}

	view := &supplypoolcontract.LocalProductView{
		ID:                  prod.ID,
		Slug:                prod.Slug,
		TitleJSON:           prod.TitleJSON,
		FulfillmentType:     prod.FulfillmentType,
		HasManualFormSchema: hasForm,
		UpstreamEnabled:     prod.UpstreamEnabled,
		IsActive:            prod.IsActive,
		PriceAmount:         prod.PriceAmount,
		CostPriceAmount:     prod.CostPriceAmount,
		SKUs:                make([]supplypoolcontract.LocalSKUView, 0, len(skus)),
	}
	for _, s := range skus {
		view.SKUs = append(view.SKUs, supplypoolcontract.LocalSKUView{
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
	b.enrichSKUsWithAgentPolicies(view.SKUs)
	return view, nil
}

func (b *Bridge) GetSKUByID(skuID uint) (*supplypoolcontract.LocalSKUView, error) {
	type skuRecord struct {
		ID               uint                   `gorm:"primarykey"`
		ProductID        uint                   `gorm:"column:product_id"`
		SKUCode          string                 `gorm:"column:sku_code"`
		SpecValuesJSON   map[string]interface{} `gorm:"column:spec_values_json;serializer:json"`
		PriceAmount      money.Amount           `gorm:"column:price_amount"`
		CostPriceAmount  money.Amount           `gorm:"column:cost_price_amount"`
		UpstreamEnabled  bool                   `gorm:"column:upstream_enabled"`
		IsActive         bool                   `gorm:"column:is_active"`
		ManualStockTotal int                    `gorm:"column:manual_stock_total"`
	}
	var s skuRecord
	if err := b.db.Table("product_skus").Where("id = ? AND deleted_at IS NULL", skuID).First(&s).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	autoCnt, _ := b.CountAvailableCardSecrets(s.ProductID, s.ID)
	skuSlice := []supplypoolcontract.LocalSKUView{{
		ID:                 s.ID,
		ProductID:          s.ProductID,
		SKUCode:            s.SKUCode,
		SpecValuesJSON:     s.SpecValuesJSON,
		PriceAmount:        s.PriceAmount,
		CostPriceAmount:    s.CostPriceAmount,
		UpstreamEnabled:    s.UpstreamEnabled,
		IsActive:           s.IsActive,
		AutoStockAvailable: autoCnt,
		ManualStockTotal:   s.ManualStockTotal,
	}}
	b.enrichSKUsWithAgentPolicies(skuSlice)
	return &skuSlice[0], nil
}

func (b *Bridge) CountAvailableCardSecrets(productID, skuID uint) (int64, error) {
	var total int64
	q := b.db.Model(&cardsecretdomain.Secret{}).
		Where("sku_id = ? AND status = ? AND deleted_at IS NULL", skuID, cardsecretdomain.StatusAvailable)
	if productID > 0 {
		q = q.Where("product_id = ?", productID)
	}
	err := q.Count(&total).Error
	return total, err
}

func (b *Bridge) CountAvailableCardSecretsBatch(skuIDs []uint) (map[uint]int64, error) {
	result := make(map[uint]int64, len(skuIDs))
	if len(skuIDs) == 0 {
		return result, nil
	}
	type countRow struct {
		SKUID uint `gorm:"column:sku_id"`
		Total int64
	}
	var rows []countRow
	if err := b.db.Model(&cardsecretdomain.Secret{}).
		Select("sku_id, COUNT(*) AS total").
		Where("sku_id IN ? AND status = ? AND deleted_at IS NULL", skuIDs, cardsecretdomain.StatusAvailable).
		Group("sku_id").
		Scan(&rows).Error; err != nil {
		return result, err
	}
	for _, r := range rows {
		result[r.SKUID] = r.Total
	}
	return result, nil
}

// UpdateSKUPriceAndCost 只更新单列价格和成本，绝不覆盖 spec_values_json 或上下架状态。
func (b *Bridge) UpdateSKUPriceAndCost(skuID uint, price, cost money.Amount) error {
	return b.db.Table("product_skus").
		Where("id = ? AND deleted_at IS NULL", skuID).
		Updates(map[string]interface{}{
			"price_amount":      price,
			"cost_price_amount": cost,
			"updated_at":        time.Now(),
		}).Error
}

// SetProductUpstreamExposure 按商品与 SKU 粒度更新 API 代理暴露开关（updated_at 一并刷新以通知下游增量同步感知）。
func (b *Bridge) SetProductUpstreamExposure(productID uint, productEnabled *bool, skuEnabled map[uint]bool) error {
	if productID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	now := time.Now()
	return b.db.Transaction(func(tx *gorm.DB) error {
		if productEnabled != nil {
			if err := tx.Table("products").
				Where("id = ? AND deleted_at IS NULL", productID).
				Updates(map[string]interface{}{
					"upstream_enabled": *productEnabled,
					"updated_at":       now,
				}).Error; err != nil {
				return err
			}
		} else if len(skuEnabled) > 0 {
			if err := tx.Table("products").
				Where("id = ? AND deleted_at IS NULL", productID).
				Update("updated_at", now).Error; err != nil {
				return err
			}
		}
		for skuID, enabled := range skuEnabled {
			if skuID == 0 {
				continue
			}
			if err := tx.Table("product_skus").
				Where("id = ? AND product_id = ? AND deleted_at IS NULL", skuID, productID).
				Updates(map[string]interface{}{
					"upstream_enabled": enabled,
					"updated_at":       now,
				}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// BatchSetProductsUpstreamEnabled 批量开启或关闭多个商品的 API 代理暴露白名单。
func (b *Bridge) BatchSetProductsUpstreamEnabled(productIDs []uint, enabled bool) (int64, error) {
	if len(productIDs) == 0 {
		return 0, nil
	}
	res := b.db.Table("products").
		Where("id IN ? AND deleted_at IS NULL", productIDs).
		Updates(map[string]interface{}{
			"upstream_enabled": enabled,
			"updated_at":       time.Now(),
		})
	return res.RowsAffected, res.Error
}

func (b *Bridge) RecalcProductMinPrice(productID uint) error {
	type minRow struct {
		Price money.Amount `gorm:"column:price_amount"`
		Cost  money.Amount `gorm:"column:cost_price_amount"`
	}
	var skus []minRow
	if err := b.db.Table("product_skus").
		Select("price_amount, cost_price_amount").
		Where("product_id = ? AND is_active = ? AND deleted_at IS NULL", productID, true).
		Find(&skus).Error; err != nil {
		return err
	}
	if len(skus) == 0 {
		return nil
	}
	minPrice := skus[0].Price.Decimal
	minCost := skus[0].Cost.Decimal
	for _, s := range skus[1:] {
		if s.Price.Decimal.LessThan(minPrice) {
			minPrice = s.Price.Decimal
		}
		if s.Cost.Decimal.LessThan(minCost) {
			minCost = s.Cost.Decimal
		}
	}
	return b.db.Table("products").
		Where("id = ? AND deleted_at IS NULL", productID).
		Updates(map[string]interface{}{
			"price_amount":      money.FromDecimal(minPrice.Round(2)),
			"cost_price_amount": money.FromDecimal(minCost.Round(2)),
			"updated_at":        time.Now(),
		}).Error
}

func (b *Bridge) GetOrderSnapshot(orderID uint) (*supplypoolcontract.LocalOrderSnapshot, error) {
	var order orderdomain.Order
	if err := b.db.Preload("Items").Where("deleted_at IS NULL").First(&order, orderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	snap := &supplypoolcontract.LocalOrderSnapshot{
		ID:             order.ID,
		ParentID:       order.ParentID,
		OrderNo:        order.OrderNo,
		UserID:         order.UserID,
		Status:         order.Status,
		Currency:       order.Currency,
		TotalAmount:    order.TotalAmount,
		RefundedAmount: order.RefundedAmount,
	}
	if len(order.Items) > 0 {
		it := order.Items[0]
		snap.ProductID = it.ProductID
		snap.SKUID = it.SKUID
		snap.Quantity = it.Quantity
		snap.UnitPrice = it.UnitPrice
		snap.OriginalTotalAmount = it.OriginalTotalPrice
		snap.FulfillmentType = it.FulfillmentType
		snap.ManualFormDataJSON = it.ManualFormSubmissionJSON
		if it.SKUSnapshotJSON != nil {
			if src, ok := it.SKUSnapshotJSON["agent_price_source"].(string); ok && src == "internal_warehouse" {
				snap.IsInternalWarehouse = true
			}
		}
	}
	return snap, nil
}

func (b *Bridge) ListChildOrderIDs(parentOrderID uint) ([]uint, error) {
	var ids []uint
	err := b.db.Model(&orderdomain.Order{}).
		Where("parent_id = ? AND deleted_at IS NULL", parentOrderID).
		Order("id ASC").
		Pluck("id", &ids).Error
	return ids, err
}

// ConsumeLocalAutoSecrets 在单事务内锁定并直接核销最多 maxQty 张本地可用卡密（Tier 0 尾货优先）。
func (b *Bridge) ConsumeLocalAutoSecrets(orderID, productID, skuID uint, maxQty int, now time.Time) (string, int, error) {
	if maxQty <= 0 {
		return "", 0, nil
	}
	var payloadLines []string
	err := b.db.Transaction(func(tx *gorm.DB) error {
		var secrets []cardsecretdomain.Secret
		q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("sku_id = ? AND status = ? AND deleted_at IS NULL", skuID, cardsecretdomain.StatusAvailable)
		if productID > 0 {
			q = q.Where("product_id = ?", productID)
		}
		if err := q.Order("id ASC").Limit(maxQty).Find(&secrets).Error; err != nil {
			return err
		}
		if len(secrets) == 0 {
			return nil
		}
		ids := make([]uint, 0, len(secrets))
		for _, sec := range secrets {
			ids = append(ids, sec.ID)
			payloadLines = append(payloadLines, strings.TrimSpace(sec.Secret))
		}
		res := tx.Model(&cardsecretdomain.Secret{}).
			Where("id IN ? AND status = ?", ids, cardsecretdomain.StatusAvailable).
			Updates(map[string]interface{}{
				"status":     cardsecretdomain.StatusUsed,
				"order_id":   orderID,
				"used_at":    now,
				"updated_at": now,
			})
		if res.Error != nil {
			return res.Error
		}
		if int(res.RowsAffected) != len(ids) {
			payloadLines = nil
			return errors.New("concurrent card secret contention")
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return strings.Join(payloadLines, "\n"), len(payloadLines), nil
}

func (b *Bridge) MarkOrderFulfilling(orderID uint, now time.Time) error {
	return b.db.Model(&orderdomain.Order{}).
		Where("id = ? AND status = ? AND deleted_at IS NULL", orderID, constants.OrderStatusPaid).
		Updates(map[string]interface{}{
			"status":     constants.OrderStatusFulfilling,
			"updated_at": now,
		}).Error
}

// DeliverMergedOrder 在事务内先执行链核验固定意图交付守卫（与 fulfillment 模块完全同序加锁），再写入合并后的交付单并同步父订单状态。
func (b *Bridge) DeliverMergedOrder(orderID uint, mergedPayload string, now time.Time) (*supplypoolcontract.DeliveryOutcome, error) {
	outcome := &supplypoolcontract.DeliveryOutcome{}
	var parentID *uint
	// 事务外预读邮箱通知配置，避免在 SQLite 单连接事务内读全局设置表死锁
	sendEmail := false
	if b.queue != nil {
		if b.settings == nil {
			sendEmail = true
		} else if smtpSetting, err := b.settings.GetSMTPSetting(b.defaultEmailConfig); err == nil && smtpSetting.Enabled && smtpSetting.OrderNotificationEnabled {
			sendEmail = true
		}
	}

	err := b.db.Transaction(func(tx *gorm.DB) error {
		var leaf orderdomain.Order
		if err := tx.Where("deleted_at IS NULL").First(&leaf, orderID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		rootID := leaf.ID
		if leaf.ParentID != nil {
			rootID = *leaf.ParentID
		}

		// 1. 严格执行固定意图支付交付守卫（先锁 AutomationControl → 父订单 → 子订单 → Payment）
		durable, guardErr := lockFixedPaymentDeliveryInTx(tx, rootID)
		if guardErr != nil {
			return guardErr
		}
		outcome.DurablePayment = durable

		// 2. 再次加锁复核目标叶子订单状态
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&leaf, orderID).Error; err != nil {
			return err
		}
		if leaf.Status == constants.OrderStatusRefunded || leaf.Status == constants.OrderStatusCanceled {
			return nil
		}
		parentID = leaf.ParentID
		outcome.UserID = leaf.UserID
		outcome.NotifyOrderID = rootID

		// 3. 幂等创建唯一 Fulfillment 记录
		var existing fulfillmentdomain.Fulfillment
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("order_id = ?", orderID).First(&existing).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			deliveredAt := now
			finalPayload := formatRetailOrderPayloadInTx(tx, orderID, rootID, mergedPayload)
			rec := fulfillmentdomain.Fulfillment{
				OrderID:     orderID,
				Type:        constants.FulfillmentTypeUpstream,
				Status:      constants.FulfillmentStatusDelivered,
				Payload:     finalPayload,
				DeliveredAt: &deliveredAt,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
			if err := tx.Create(&rec).Error; err != nil {
				return err
			}
		}

		outcome.Delivered = true
		return tx.Model(&orderdomain.Order{}).Where("id = ?", orderID).Updates(map[string]interface{}{
			"status":     constants.OrderStatusDelivered,
			"updated_at": now,
		}).Error
	})
	if err != nil {
		return nil, err
	}

	// 同步父订单状态并持久化供货池合并交付后的真实成本快照
	if outcome.Delivered {
		if parentID != nil {
			_ = b.syncParentOrderStatus(*parentID, now)
		}
		_ = b.RecordOrderCostFromFulfillment(orderID, supplypooldomain.OrderSourceRetail, 0, "", false)
	}

	// 固定意图（USDT）订单的通知与下游回调由 payment_effects Outbox 独占驱动，此处不再额外入队 Redis
	if !outcome.Delivered || outcome.DurablePayment {
		return outcome, nil
	}

	if sendEmail {
		b.enqueueOrderDeliveredEmail(outcome.NotifyOrderID)
	}
	return outcome, nil
}

func (b *Bridge) TriggerPostDeliveryNotifications(outcome supplypoolcontract.DeliveryOutcome) {
	if !outcome.Delivered || outcome.DurablePayment {
		return
	}
	if b.downstream != nil {
		b.downstream.EnqueueCallback(outcome.NotifyOrderID)
	}
	if b.botNotifier != nil && outcome.UserID > 0 {
		go b.botNotifier.NotifyBotOrderFulfilled(outcome.UserID, outcome.NotifyOrderID)
	}
}

func (b *Bridge) RefundShortagePortion(orderID uint, refundAmount decimal.Decimal, remark string) error {
	if b.refunder == nil {
		return errors.New("partial refunder unavailable")
	}
	return b.refunder.ManualRefundPortion(orderID, refundAmount, remark)
}

func (b *Bridge) syncParentOrderStatus(parentID uint, now time.Time) error {
	var children []orderdomain.Order
	if err := b.db.Where("parent_id = ? AND deleted_at IS NULL", parentID).Find(&children).Error; err != nil || len(children) == 0 {
		return err
	}
	counts := make(map[string]int, 8)
	for _, c := range children {
		counts[strings.ToLower(strings.TrimSpace(c.Status))]++
	}
	n := len(children)
	var target string
	switch {
	case counts[constants.OrderStatusCanceled] == n:
		target = constants.OrderStatusCanceled
	case counts[constants.OrderStatusRefunded] == n:
		target = constants.OrderStatusRefunded
	case counts[constants.OrderStatusRefunded] > 0 || counts[constants.OrderStatusPartiallyRefunded] > 0:
		target = constants.OrderStatusPartiallyRefunded
	case counts[constants.OrderStatusCompleted] == n:
		target = constants.OrderStatusCompleted
	case counts[constants.OrderStatusDelivered]+counts[constants.OrderStatusCompleted] == n:
		target = constants.OrderStatusDelivered
	case counts[constants.OrderStatusDelivered]+counts[constants.OrderStatusCompleted] > 0:
		target = constants.OrderStatusPartiallyDelivered
	case counts[constants.OrderStatusFulfilling] > 0:
		target = constants.OrderStatusFulfilling
	}
	if target == "" {
		return nil
	}
	return b.db.Model(&orderdomain.Order{}).
		Where("id = ? AND status <> ? AND deleted_at IS NULL", parentID, constants.OrderStatusCanceled).
		Updates(map[string]interface{}{"status": target, "updated_at": now}).Error
}

func (b *Bridge) enqueueOrderDeliveredEmail(orderID uint) {
	if b.queue == nil || orderID == 0 {
		return
	}
	var ord orderdomain.Order
	if err := b.db.Select("parent_id", "user_id", "guest_email").First(&ord, orderID).Error; err != nil {
		return
	}
	if b.isMachineUpstreamAPIOrder(orderID, ord.ParentID) {
		return
	}
	email := strings.TrimSpace(ord.GuestEmail)
	if ord.UserID > 0 {
		var userEmail string
		if err := b.db.Table("users").Select("email").Where("id = ? AND deleted_at IS NULL", ord.UserID).Scan(&userEmail).Error; err == nil {
			email = strings.TrimSpace(userEmail)
		}
	}
	if email == "" || telegramidentity.IsPlaceholderEmail(email) || mailpolicy.IsNonDeliverableEmail(email) {
		return
	}
	if err := b.queue.EnqueueOrderStatusEmail(queue.OrderStatusEmailPayload{
		OrderID: orderID,
		Status:  constants.OrderStatusDelivered,
	}); err != nil {
		logger.Warnw("supplypool_enqueue_delivered_email_failed", "order_id", orderID, "error", err)
	}
}

func (b *Bridge) isMachineUpstreamAPIOrder(orderID uint, parentID *uint) bool {
	if b == nil || b.db == nil || orderID == 0 {
		return false
	}
	rootID := orderID
	if parentID != nil && *parentID > 0 {
		rootID = *parentID
	}
	var items []orderdomain.OrderItem
	if err := b.db.Model(&orderdomain.OrderItem{}).
		Select("sku_snapshot_json").
		Where("deleted_at IS NULL AND (order_id = ? OR order_id IN (?))",
			rootID,
			b.db.Model(&orderdomain.Order{}).Select("id").Where("parent_id = ? AND deleted_at IS NULL", rootID),
		).
		Find(&items).Error; err == nil {
		for i := range items {
			if mailpolicy.SnapshotMarksUpstreamAPIOrder(items[i].SKUSnapshotJSON) {
				return true
			}
			if mailpolicy.SnapshotMarksAgentWorkspaceOrder(items[i].SKUSnapshotJSON) {
				return false
			}
		}
	}
	if !b.db.Migrator().HasTable("downstream_order_refs") {
		return false
	}
	var ref struct {
		DownstreamOrderNo string `gorm:"column:downstream_order_no"`
		CallbackURL       string `gorm:"column:callback_url"`
	}
	if err := b.db.Table("downstream_order_refs").
		Select("downstream_order_no", "callback_url").
		Where("order_id = ?", rootID).
		Take(&ref).Error; err != nil {
		return false
	}
	if mailpolicy.IsAgentWorkspaceDownstreamRef(ref.DownstreamOrderNo, ref.CallbackURL) {
		return false
	}
	if b.db.Migrator().HasTable("order_cost_snapshots") {
		var webCount int64
		if err := b.db.Table("order_cost_snapshots").
			Where("(order_id = ? OR parent_order_id = ?) AND order_source = ?", rootID, rootID, supplypooldomain.OrderSourceAgentWeb).
			Count(&webCount).Error; err == nil && webCount > 0 {
			return false
		}
	}
	return true
}

// lockFixedPaymentDeliveryInTx 与 fulfillment/infrastructure/gormstore/payment_guard.go 保持完全一致的加锁序与链上消费核验。
func lockFixedPaymentDeliveryInTx(tx *gorm.DB, rootID uint) (bool, error) {
	if !tx.Migrator().HasTable(&paymentdomain.Payment{}) || !tx.Migrator().HasTable(&paymentdomain.EventConsumption{}) {
		return false, nil
	}
	var fixed, consumed int64
	if err := tx.Model(&paymentdomain.Payment{}).
		Where("order_id = ? AND requires_chain_verification = ? AND status = ?", rootID, true, constants.PaymentStatusSuccess).
		Count(&fixed).Error; err != nil {
		return false, err
	}
	if err := tx.Model(&paymentdomain.EventConsumption{}).Where("order_id = ?", rootID).Count(&consumed).Error; err != nil {
		return false, err
	}
	if fixed == 0 && consumed == 0 {
		return false, nil
	}
	if err := automation.LockOpen(tx, 0); err != nil {
		return true, err
	}
	invalid := errors.New("fixed payment delivery authorization invalid")
	if fixed != 1 || consumed != 1 {
		return true, invalid
	}
	var root orderdomain.Order
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Items").Preload("Children.Items").First(&root, rootID).Error; err != nil {
		return true, err
	}
	if root.ParentID != nil || root.PaidAt == nil || root.DeletedAt != nil || root.CanceledAt != nil || !root.RefundedAmount.Decimal.IsZero() || root.Status == constants.OrderStatusCanceled {
		return true, invalid
	}
	for i := range root.Children {
		var child orderdomain.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Items").First(&child, root.Children[i].ID).Error; err != nil {
			return true, err
		}
		if child.DeletedAt != nil || child.CanceledAt != nil || !child.RefundedAmount.Decimal.IsZero() {
			return true, invalid
		}
		root.Children[i] = child
	}
	var event paymentdomain.EventConsumption
	if err := tx.Where("order_id = ?", rootID).First(&event).Error; err != nil {
		return true, err
	}
	var payment paymentdomain.Payment
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&payment, event.PaymentID).Error; err != nil {
		return true, err
	}
	if payment.OrderID != root.ID || !payment.RequiresChainVerification || payment.Status != constants.PaymentStatusSuccess || payment.PaidAt == nil || payment.DeletedAt != nil || payment.SupersededAt != nil || payment.SettlementBasis != paymentdomain.OrderBasis(payment, root) {
		return true, invalid
	}
	var allocation paymentdomain.Allocation
	if err := tx.First(&allocation, event.AllocationID).Error; err != nil {
		return true, err
	}
	if allocation.PaymentID != payment.ID || allocation.OrderID != root.ID || allocation.Snapshot != paymentdomain.SettlementSnapshot(payment, root) {
		return true, invalid
	}
	return true, nil
}

// formatRetailOrderPayloadInTx 仅对纯前台散客零售单按商品级外挂规则转换卡密格式；
// 机器 API 单、共享主仓内部划拨单与 /agent 工作台批发单一律原样返回单行载荷，确保下游系统解析不受影响。
func formatRetailOrderPayloadInTx(tx *gorm.DB, leafOrderID, rootOrderID uint, rawPayload string) string {
	if tx == nil || leafOrderID == 0 || strings.TrimSpace(rawPayload) == "" {
		return rawPayload
	}
	if !tx.Migrator().HasTable(&supplypooldomain.ProductPayloadRule{}) {
		return rawPayload
	}

	var items []orderdomain.OrderItem
	if err := tx.Model(&orderdomain.OrderItem{}).
		Select("order_id", "product_id", "sku_snapshot_json").
		Where("deleted_at IS NULL AND order_id IN ?", []uint{leafOrderID, rootOrderID}).
		Find(&items).Error; err != nil || len(items) == 0 {
		return rawPayload
	}

	var productID uint
	for i := range items {
		if items[i].OrderID == leafOrderID && items[i].ProductID > 0 {
			productID = items[i].ProductID
		}
		if mailpolicy.SnapshotMarksUpstreamAPIOrder(items[i].SKUSnapshotJSON) ||
			mailpolicy.SnapshotMarksAgentWorkspaceOrder(items[i].SKUSnapshotJSON) {
			return rawPayload
		}
		if items[i].SKUSnapshotJSON != nil {
			if src, ok := items[i].SKUSnapshotJSON["agent_price_source"].(string); ok && strings.TrimSpace(src) != "" {
				return rawPayload
			}
		}
	}
	if productID == 0 && len(items) > 0 {
		productID = items[0].ProductID
	}
	if productID == 0 {
		return rawPayload
	}

	if tx.Migrator().HasTable("downstream_order_refs") {
		var refCount int64
		if err := tx.Table("downstream_order_refs").Where("order_id = ?", rootOrderID).Count(&refCount).Error; err == nil && refCount > 0 {
			return rawPayload
		}
	}

	if tx.Migrator().HasTable(&supplypooldomain.OrderCostSnapshot{}) {
		var nonRetailCount int64
		if err := tx.Model(&supplypooldomain.OrderCostSnapshot{}).
			Where("(order_id = ? OR parent_order_id = ?) AND order_source <> ?", leafOrderID, rootOrderID, supplypooldomain.OrderSourceRetail).
			Count(&nonRetailCount).Error; err == nil && nonRetailCount > 0 {
			return rawPayload
		}
	}

	var rule supplypooldomain.ProductPayloadRule
	if err := tx.Where("product_id = ? AND enabled = ?", productID, true).First(&rule).Error; err != nil {
		return rawPayload
	}
	return supplypooldomain.FormatRetailPayload(rawPayload, &rule)
}
