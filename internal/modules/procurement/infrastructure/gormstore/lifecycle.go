package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore/automation"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/mailpolicy"
	"github.com/dujiao-next/internal/telegramidentity"

	"github.com/hibiken/asynq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Lifecycle owns the procurement-side persistence operations that span
// fulfillments and parent/child order status. It deliberately uses private
// records through the procurement-owned store.
type Lifecycle struct {
	db                 *gorm.DB
	queue              StatusEmailQueue
	settings           *settingsapp.Service
	defaultEmailConfig config.EmailConfig
}

var _ procurementcontract.OrderLifecycle = (*Lifecycle)(nil)

type StatusEmailQueue interface {
	EnqueueOrderStatusEmail(payload queue.OrderStatusEmailPayload, opts ...asynq.Option) error
}

type lifecycleOrderRecord struct {
	ID         uint                   `gorm:"primarykey"`
	ParentID   *uint                  `gorm:"index"`
	UserID     uint                   `gorm:"index;not null"`
	GuestEmail string                 `gorm:"index"`
	Status     string                 `gorm:"index;not null"`
	DeletedAt  gorm.DeletedAt         `gorm:"index"`
	Children   []lifecycleOrderRecord `gorm:"foreignKey:ParentID"`
}

func (lifecycleOrderRecord) TableName() string { return "orders" }

type lifecycleUserRecord struct {
	ID        uint `gorm:"primarykey"`
	Email     string
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

func (lifecycleUserRecord) TableName() string { return "users" }

type lifecycleFulfillmentRecord struct {
	ID            uint           `gorm:"primarykey"`
	OrderID       uint           `gorm:"uniqueIndex;not null"`
	Type          string         `gorm:"not null"`
	Status        string         `gorm:"not null"`
	Payload       string         `gorm:"type:text"`
	LogisticsJSON jsonmap.JSON   `gorm:"type:json"`
	DeliveredAt   *time.Time     `gorm:"index"`
	CreatedAt     time.Time      `gorm:"index"`
	UpdatedAt     time.Time      `gorm:"index"`
	DeletedAt     gorm.DeletedAt `gorm:"index"`
}

func (lifecycleFulfillmentRecord) TableName() string { return "fulfillments" }

func NewLifecycle(
	db *gorm.DB,
	queueClient StatusEmailQueue,
	settings *settingsapp.Service,
	defaultEmailConfig config.EmailConfig,
) *Lifecycle {
	return &Lifecycle{
		db: db, queue: queueClient, settings: settings, defaultEmailConfig: defaultEmailConfig,
	}
}

func (s *Store) NewLifecycle(
	queueClient StatusEmailQueue,
	settings *settingsapp.Service,
	defaultEmailConfig config.EmailConfig,
) *Lifecycle {
	return NewLifecycle(s.db, queueClient, settings, defaultEmailConfig)
}

func (l *Lifecycle) DeliverUpstreamOrder(orderID uint, fulfillment *procurementcontract.Fulfillment, now time.Time) (bool, error) {
	delivered := false
	err := l.db.Transaction(func(tx *gorm.DB) error {
		var probe lifecycleOrderRecord
		if err := tx.Select("id", "parent_id").First(&probe, orderID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		rootID := probe.ID
		if probe.ParentID != nil && *probe.ParentID > 0 {
			rootID = *probe.ParentID
		}
		if _, err := lockFixedPaymentDeliveryInProcurementTx(tx, rootID); err != nil {
			return err
		}
		// 先锁订单再复核状态（与退款的加锁顺序一致）：退款先提交时不能再交付，也不能覆盖退款状态。
		var order lifecycleOrderRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, orderID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if order.Status == constants.OrderStatusRefunded || order.Status == constants.OrderStatusCanceled {
			return nil
		}
		if fulfillment != nil {
			var existing lifecycleFulfillmentRecord
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("order_id = ?", orderID).
				First(&existing).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err != nil {
				deliveredAt := fulfillment.DeliveredAt
				if deliveredAt == nil {
					deliveredAt = &now
				}
				if err := tx.Create(&lifecycleFulfillmentRecord{
					OrderID: orderID, Type: constants.FulfillmentTypeUpstream,
					Status: constants.FulfillmentStatusDelivered, Payload: fulfillment.Payload,
					LogisticsJSON: fulfillment.DeliveryData, DeliveredAt: deliveredAt,
					CreatedAt: now, UpdatedAt: now,
				}).Error; err != nil {
					return err
				}
			}
		}
		delivered = true
		return tx.Table(order.TableName()).Where("id = ?", orderID).Updates(map[string]interface{}{
			"status": constants.OrderStatusDelivered, "updated_at": now,
		}).Error
	})
	return delivered, err
}

func (l *Lifecycle) SyncParentStatus(parentID uint, now time.Time) (string, error) {
	if parentID == 0 {
		return "", nil
	}
	var parent lifecycleOrderRecord
	if err := l.db.Preload("Children").First(&parent, parentID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	if parent.ParentID != nil {
		return "", nil
	}
	if parent.Status == constants.OrderStatusCanceled {
		return parent.Status, nil
	}
	newStatus := calculateParentStatus(parent.Children, parent.Status)
	if newStatus == "" || newStatus == parent.Status {
		return parent.Status, nil
	}
	if err := l.db.Table(parent.TableName()).Where("id = ? AND deleted_at IS NULL", parent.ID).Updates(map[string]interface{}{
		"status": newStatus, "updated_at": now,
	}).Error; err != nil {
		return "", err
	}
	return newStatus, nil
}

func (l *Lifecycle) EnqueueStatusEmail(orderID uint, status string) (bool, error) {
	if l.queue == nil || orderID == 0 {
		return true, nil
	}
	if l.isDurablePaymentOrder(orderID) {
		return true, nil
	}
	if l.settings != nil {
		smtpSetting, err := l.settings.GetSMTPSetting(l.defaultEmailConfig)
		if err != nil {
			return false, err
		}
		if !smtpSetting.Enabled || !smtpSetting.OrderNotificationEnabled {
			return true, nil
		}
	}
	receiverEmail, err := l.resolveReceiverEmail(orderID)
	if err == nil {
		receiverEmail = strings.TrimSpace(receiverEmail)
		if receiverEmail == "" || telegramidentity.IsPlaceholderEmail(receiverEmail) || mailpolicy.IsNonDeliverableEmail(receiverEmail) {
			return true, nil
		}
	}
	if err := l.queue.EnqueueOrderStatusEmail(queue.OrderStatusEmailPayload{
		OrderID: orderID, Status: strings.TrimSpace(status),
	}); err != nil {
		return false, err
	}
	return false, nil
}

func (l *Lifecycle) resolveReceiverEmail(orderID uint) (string, error) {
	var order lifecycleOrderRecord
	if err := l.db.Select("parent_id", "user_id", "guest_email").First(&order, orderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	if l.isMachineUpstreamAPIOrder(orderID, order.ParentID) {
		return "", nil
	}
	if order.UserID == 0 {
		return strings.TrimSpace(order.GuestEmail), nil
	}
	var user lifecycleUserRecord
	if err := l.db.Select("email").First(&user, order.UserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(user.Email), nil
}

func (l *Lifecycle) isMachineUpstreamAPIOrder(orderID uint, parentID *uint) bool {
	if l == nil || l.db == nil || orderID == 0 {
		return false
	}
	rootID := orderID
	if parentID != nil && *parentID > 0 {
		rootID = *parentID
	}
	var items []orderdomain.OrderItem
	if err := l.db.Model(&orderdomain.OrderItem{}).
		Select("sku_snapshot_json").
		Where("deleted_at IS NULL AND (order_id = ? OR order_id IN (?))",
			rootID,
			l.db.Model(&orderdomain.Order{}).Select("id").Where("parent_id = ? AND deleted_at IS NULL", rootID),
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
	if !l.db.Migrator().HasTable("downstream_order_refs") {
		return false
	}
	var ref struct {
		DownstreamOrderNo string `gorm:"column:downstream_order_no"`
		CallbackURL       string `gorm:"column:callback_url"`
	}
	if err := l.db.Table("downstream_order_refs").
		Select("downstream_order_no", "callback_url").
		Where("order_id = ?", rootID).
		Take(&ref).Error; err != nil {
		return false
	}
	if mailpolicy.IsAgentWorkspaceDownstreamRef(ref.DownstreamOrderNo, ref.CallbackURL) {
		return false
	}
	if l.db.Migrator().HasTable("order_cost_snapshots") {
		var webCount int64
		if err := l.db.Table("order_cost_snapshots").
			Where("(order_id = ? OR parent_order_id = ?) AND order_source = ?", rootID, rootID, "agent_web").
			Count(&webCount).Error; err == nil && webCount > 0 {
			return false
		}
	}
	return true
}

func calculateParentStatus(children []lifecycleOrderRecord, currentStatus string) string {
	if len(children) == 0 {
		return currentStatus
	}
	counts := make(map[string]int, 8)
	for _, child := range children {
		counts[strings.ToLower(strings.TrimSpace(child.Status))]++
	}
	size := len(children)
	if counts[constants.OrderStatusCanceled] == size {
		return constants.OrderStatusCanceled
	}
	if counts[constants.OrderStatusRefunded] == size {
		return constants.OrderStatusRefunded
	}
	if counts[constants.OrderStatusRefunded] > 0 || counts[constants.OrderStatusPartiallyRefunded] > 0 {
		return constants.OrderStatusPartiallyRefunded
	}
	if counts[constants.OrderStatusCompleted] == size {
		return constants.OrderStatusCompleted
	}
	delivered := counts[constants.OrderStatusDelivered] + counts[constants.OrderStatusCompleted]
	if delivered == size {
		return constants.OrderStatusDelivered
	}
	if delivered > 0 {
		return constants.OrderStatusPartiallyDelivered
	}
	if counts[constants.OrderStatusFulfilling] > 0 {
		return constants.OrderStatusFulfilling
	}
	if counts[constants.OrderStatusPaid] > 0 {
		return constants.OrderStatusPaid
	}
	if counts[constants.OrderStatusPendingPayment] > 0 {
		return constants.OrderStatusPendingPayment
	}
	return currentStatus
}

func (l *Lifecycle) isDurablePaymentOrder(orderID uint) bool {
	if l == nil || l.db == nil || !l.db.Migrator().HasTable(&paymentdomain.Payment{}) {
		return false
	}
	var ord lifecycleOrderRecord
	if err := l.db.Select("id", "parent_id").First(&ord, orderID).Error; err != nil {
		return false
	}
	rootID := ord.ID
	if ord.ParentID != nil && *ord.ParentID > 0 {
		rootID = *ord.ParentID
	}
	var cnt int64
	if err := l.db.Model(&paymentdomain.Payment{}).
		Where("order_id = ? AND requires_chain_verification = ? AND status = ?", rootID, true, constants.PaymentStatusSuccess).
		Count(&cnt).Error; err != nil {
		return false
	}
	return cnt > 0
}

func lockFixedPaymentDeliveryInProcurementTx(tx *gorm.DB, rootID uint) (bool, error) {
	if !tx.Migrator().HasTable(&paymentdomain.Payment{}) || !tx.Migrator().HasTable(&paymentdomain.EventConsumption{}) {
		return false, nil
	}
	var fixed, consumed int64
	if err := tx.Model(&paymentdomain.Payment{}).
		Where("order_id = ? AND requires_chain_verification = ? AND status = ?", rootID, true, constants.PaymentStatusSuccess).
		Count(&fixed).Error; err != nil {
		return false, err
	}
	if err := tx.Model(&paymentdomain.EventConsumption{}).
		Where("order_id = ?", rootID).Count(&consumed).Error; err != nil {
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
