package container

import (
	"errors"

	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	supplypoolapp "github.com/dujiao-next/internal/modules/supplypool/application"
)

// wireServiceDependencies 收口构造后才能建立的双向或延迟依赖。
func (c *Container) wireServiceDependencies() {
	c.UserAuthService.SetMemberLevelService(c.MemberLevelService)
	c.OrderRefundService.SetResellerAccounting(c.ResellerAccountingLedger)
	c.PaymentService.SetMemberLevelService(c.MemberLevelService)
	c.PaymentService.SetProcurementService(&compositeProcurementDispatcher{
		orders:     c.OrderStore,
		supplyPool: c.SupplyPoolService,
		legacy:     c.ProcurementOrderService,
	})
	c.PaymentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
	c.FulfillmentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
	if c.SupplyPoolBridge != nil {
		c.FulfillmentService.SetCostSnapshotRecorder(c.SupplyPoolBridge)
	}
}

// compositeProcurementDispatcher 统一承接支付回调与 USDT Outbox 的采购派发：
// 池化子订单走 SupplyPoolService 贪心拆单，非池化映射子订单走原有 ProcurementOrderService。
type compositeProcurementDispatcher struct {
	orders     ordercontract.Store
	supplyPool *supplypoolapp.Service
	legacy     *procurementapp.Service
}

func (d *compositeProcurementDispatcher) CreateForOrder(orderID uint) error {
	if d == nil || orderID == 0 {
		return nil
	}
	if d.supplyPool == nil || d.orders == nil {
		if d.legacy != nil {
			return d.legacy.CreateForOrder(orderID)
		}
		return nil
	}
	ord, err := d.orders.GetByID(orderID)
	if err != nil || ord == nil {
		if d.legacy != nil {
			return d.legacy.CreateForOrder(orderID)
		}
		return err
	}
	if ord.ParentID == nil && len(ord.Children) > 0 {
		var errs []error
		for i := range ord.Children {
			childID := ord.Children[i].ID
			if err := d.dispatchSingleOrder(childID); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	return d.dispatchSingleOrder(ord.ID)
}

func (d *compositeProcurementDispatcher) dispatchSingleOrder(leafOrderID uint) error {
	pooled, err := d.supplyPool.IsOrderPooled(leafOrderID)
	if err != nil {
		return err
	}
	if pooled {
		_, dispatchErr := d.supplyPool.DispatchOrder(leafOrderID)
		return dispatchErr
	}
	if d.legacy == nil {
		return nil
	}
	if legacyErr := d.legacy.CreateForOrder(leafOrderID); legacyErr != nil && !errors.Is(legacyErr, procurementcontract.ErrExists) {
		return legacyErr
	}
	return nil
}
