package adapters

import (
	"errors"

	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
)

// QuickFulfillOrderReader 读取订单（含 Items/Children/Fulfillment 预加载）。
type QuickFulfillOrderReader interface {
	GetByID(id uint) (*orderdomain.Order, error)
}

// QuickFulfillCreator 复用标准人工交付服务完成交付写入与后续通知/回调链路。
type QuickFulfillCreator interface {
	CreateManual(input fulfillmentapp.CreateManualInput) (*fulfillmentdomain.Fulfillment, error)
}

// QuickFulfillAdapter 为人工快捷发货提供订单快照读取与人工交付写入端口。
type QuickFulfillAdapter struct {
	orders  QuickFulfillOrderReader
	creator QuickFulfillCreator
}

var _ supplypoolcontract.ManualQuickFulfillBridge = (*QuickFulfillAdapter)(nil)

func NewQuickFulfillAdapter(orders QuickFulfillOrderReader, creator QuickFulfillCreator) *QuickFulfillAdapter {
	return &QuickFulfillAdapter{orders: orders, creator: creator}
}

func (a *QuickFulfillAdapter) GetManualQuickFulfillOrder(orderID uint) (*supplypoolcontract.ManualQuickFulfillOrder, error) {
	if a == nil || a.orders == nil || orderID == 0 {
		return nil, nil
	}
	order, err := a.orders.GetByID(orderID)
	if err != nil {
		return nil, err
	}
	if order == nil {
		return nil, nil
	}
	target := order
	multiChild := false
	if len(order.Children) > 0 {
		if len(order.Children) != 1 {
			multiChild = true
		} else {
			target = &order.Children[0]
		}
	}
	snapshot := &supplypoolcontract.ManualQuickFulfillOrder{
		OrderID:        target.ID,
		OrderNo:        target.OrderNo,
		ParentID:       target.ParentID,
		Status:         target.Status,
		HasFulfillment: target.Fulfillment != nil,
		MultiChild:     multiChild,
		Items:          make([]supplypoolcontract.ManualQuickFulfillItem, 0, len(target.Items)),
	}
	if multiChild {
		snapshot.OrderID = order.ID
		snapshot.OrderNo = order.OrderNo
		snapshot.Status = order.Status
		return snapshot, nil
	}
	for _, item := range target.Items {
		snapshot.Items = append(snapshot.Items, supplypoolcontract.ManualQuickFulfillItem{
			ProductID:       item.ProductID,
			SKUID:           item.SKUID,
			Quantity:        item.Quantity,
			FulfillmentType: item.FulfillmentType,
		})
	}
	return snapshot, nil
}

func (a *QuickFulfillAdapter) CreateManualQuickFulfillment(orderID, adminID uint, payload string) error {
	if a == nil || a.creator == nil || orderID == 0 || adminID == 0 {
		return supplypoolcontract.ErrInvalidInput
	}
	_, err := a.creator.CreateManual(fulfillmentapp.CreateManualInput{
		OrderID: orderID,
		AdminID: adminID,
		Payload: payload,
	})
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, fulfillmentapp.ErrOrderNotFound):
		return supplypoolcontract.ErrManualQuickFulfillNotFound
	case errors.Is(err, fulfillmentapp.ErrFulfillmentExists):
		return supplypoolcontract.ErrManualQuickFulfillAlreadyDone
	case errors.Is(err, fulfillmentapp.ErrOrderStatusInvalid):
		return supplypoolcontract.ErrManualQuickFulfillStatusInvalid
	case errors.Is(err, fulfillmentapp.ErrFulfillmentInvalid):
		return supplypoolcontract.ErrManualQuickFulfillInvalid
	default:
		return err
	}
}
