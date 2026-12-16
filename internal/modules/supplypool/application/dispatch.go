package application

import (
	"errors"
	"fmt"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// DispatchOrder 为已支付订单（父订单或叶子子订单）创建供货池拆单计划并异步提交分片。
// 返回 handled=true 表示订单中至少有一个子订单由供货池接管；非池化子订单返回 handled=false 交由原链路处理。
func (s *Service) DispatchOrder(orderID uint) (bool, error) {
	if s == nil || s.repo == nil || s.delivery == nil || orderID == 0 {
		return false, nil
	}
	children, err := s.delivery.ListChildOrderIDs(orderID)
	if err != nil {
		return false, err
	}
	if len(children) > 0 {
		anyHandled := false
		var errs []error
		for _, childID := range children {
			handled, childErr := s.dispatchLeafOrder(childID)
			if handled {
				anyHandled = true
			}
			if childErr != nil {
				errs = append(errs, childErr)
			}
		}
		return anyHandled, errors.Join(errs...)
	}
	return s.dispatchLeafOrder(orderID)
}

// IsOrderPooled 判断单个叶子订单是否归属供货池履约（供支付回调/USDT Outbox 分流使用）。
func (s *Service) IsOrderPooled(leafOrderID uint) (bool, error) {
	if s == nil || s.repo == nil || s.delivery == nil || leafOrderID == 0 {
		return false, nil
	}
	existing, err := s.repo.GetPlanByLocalOrderID(leafOrderID)
	if err != nil {
		return false, err
	}
	if existing != nil {
		return true, nil
	}
	snap, err := s.delivery.GetOrderSnapshot(leafOrderID)
	if err != nil || snap == nil || snap.SKUID == 0 {
		return false, err
	}
	pol, err := s.repo.GetPoolSKUByLocalSKUID(snap.SKUID)
	if err != nil || pol == nil {
		return false, err
	}
	return pol.Enabled && len(pol.Sources) > 0, nil
}

func (s *Service) dispatchLeafOrder(leafOrderID uint) (bool, error) {
	// 1. 幂等重入检查：若计划已存在，补投仍在 pending 的分片后直接返回
	existing, err := s.repo.GetPlanByLocalOrderID(leafOrderID)
	if err != nil {
		return false, err
	}
	if existing != nil {
		for _, leg := range existing.Legs {
			if leg.Status == supplypooldomain.LegStatusPending && s.queue != nil {
				_ = s.queue.EnqueueLegSubmit(leg.ID, 0)
			}
		}
		return true, nil
	}

	snap, err := s.delivery.GetOrderSnapshot(leafOrderID)
	if err != nil {
		return false, err
	}
	if snap == nil || snap.SKUID == 0 || snap.Quantity <= 0 {
		return false, nil
	}

	pol, err := s.repo.GetPoolSKUByLocalSKUID(snap.SKUID)
	if err != nil {
		return false, err
	}
	if pol == nil || !pol.Enabled || len(pol.Sources) == 0 {
		return false, nil
	}

	// 已取消或已退款的订单不再派发上游采购
	if snap.Status != constants.OrderStatusPaid && snap.Status != constants.OrderStatusFulfilling {
		return true, nil
	}
	if !snap.RefundedAmount.Decimal.IsZero() {
		return true, nil
	}

	now := time.Now()

	// 2. Tier 0：若开启本地囤卡优先，先核销本地可用卡密清尾货
	var localPayload string
	var localConsumed int
	if pol.PreferLocalAutoStock {
		p, cnt, consumeErr := s.delivery.ConsumeLocalAutoSecrets(snap.ID, snap.ProductID, snap.SKUID, snap.Quantity, now)
		if consumeErr != nil {
			logger.Warnw("supplypool_consume_local_secrets_failed", "order_id", snap.ID, "error", consumeErr)
		} else {
			localPayload = p
			localConsumed = cnt
		}
	}

	minProfit := pol.MinUnitProfit.Decimal
	if minProfit.IsNegative() || snap.IsInternalWarehouse {
		minProfit = decimal.Zero
	}
	minProfitTotal := minProfit.Mul(decimal.NewFromInt(int64(snap.Quantity))).Round(2)
	budgetCeiling := snap.TotalAmount.Decimal
	if snap.IsInternalWarehouse && snap.OriginalTotalAmount.Decimal.GreaterThan(budgetCeiling) {
		budgetCeiling = snap.OriginalTotalAmount.Decimal
	}

	// 若本地尾货已完全满足整单数量，无需请求任何外部上游，直接秒发闭环！
	if localConsumed >= snap.Quantity {
		merged, _ := supplypooldomain.MergePayloads(localPayload)
		decisionJSON := supplypooldomain.BuildDecisionSnapshotJSON(
			snap.Quantity,
			localConsumed,
			snap.TotalAmount.Decimal,
			minProfitTotal,
			pol.Sources,
			nil,
			0,
			decimal.Zero,
			s.connectionNameMap(),
			now,
		)
		plan := &supplypooldomain.PoolPlan{
			LocalOrderID:         snap.ID,
			LocalOrderNo:         snap.OrderNo,
			LocalProductID:       snap.ProductID,
			LocalSKUID:           snap.SKUID,
			TotalQuantity:        snap.Quantity,
			FulfilledQuantity:    localConsumed,
			LocalSellTotal:       snap.TotalAmount,
			MinProfitTotal:       money.FromDecimal(minProfitTotal),
			ActualCostTotal:      money.FromDecimal(decimal.Zero),
			LocalAutoPayload:     merged,
			LocalAutoQuantity:    localConsumed,
			Status:               supplypooldomain.PlanStatusFulfilled,
			DecisionSnapshotJSON: decisionJSON,
		}
		if err := s.repo.CreatePlanWithInitialLegs(plan, nil); err != nil && !errors.Is(err, supplypoolcontract.ErrPlanAlreadyExists) {
			return true, err
		}
		outcome, delivErr := s.delivery.DeliverMergedOrder(snap.ID, merged, now)
		if delivErr != nil {
			return true, delivErr
		}
		if outcome != nil {
			s.delivery.TriggerPostDeliveryNotifications(*outcome)
		}
		return true, nil
	}

	// 3. 水桶贪心注水拆单（Greedy Water-Filling）
	remNeed := snap.Quantity - localConsumed
	budget := budgetCeiling.Sub(minProfitTotal)
	allocs, allocQty, allocCost := supplypooldomain.AllocateWaterFillingLegs(remNeed, budget, pol.Sources, nil, now)

	legs := make([]supplypooldomain.PoolLeg, 0, len(allocs))
	for idx, a := range allocs {
		seq := idx + 1
		legs = append(legs, supplypooldomain.PoolLeg{
			SourceID:          a.Source.ID,
			ConnectionID:      a.Source.ConnectionID,
			UpstreamProductID: a.Source.UpstreamProductID,
			UpstreamSKUID:     a.Source.UpstreamSKUID,
			Quantity:          a.Quantity,
			ExpectedUnitCost:  money.FromDecimal(a.ExpectedUnitCost.Round(2)),
			DownstreamOrderNo: supplypooldomain.BuildLegDownstreamOrderNo(snap.OrderNo, seq),
			TraceID:           uuid.NewString(),
			Status:            supplypooldomain.LegStatusPending,
		})
	}

	initialStatus := supplypooldomain.PlanStatusAwaitingLegs
	shortageReason := ""
	if len(legs) == 0 {
		initialStatus = supplypooldomain.PlanStatusShortage
		shortageReason = fmt.Sprintf("无满足毛利守卫的可用候选上游（待采 %d 件，实收预算 %s）", remNeed, budget.StringFixed(2))
	} else if allocQty < remNeed {
		shortageReason = fmt.Sprintf("候选库存仅够分配 %d/%d 件，剩余 %d 件待已发分片完成后转入补齐", allocQty, remNeed, remNeed-allocQty)
	}

	decisionJSON := supplypooldomain.BuildDecisionSnapshotJSON(
		snap.Quantity,
		localConsumed,
		snap.TotalAmount.Decimal,
		minProfitTotal,
		pol.Sources,
		allocs,
		allocQty,
		allocCost,
		s.connectionNameMap(),
		now,
	)

	plan := &supplypooldomain.PoolPlan{
		LocalOrderID:         snap.ID,
		LocalOrderNo:         snap.OrderNo,
		LocalProductID:       snap.ProductID,
		LocalSKUID:           snap.SKUID,
		TotalQuantity:        snap.Quantity,
		FulfilledQuantity:    localConsumed,
		LocalSellTotal:       snap.TotalAmount,
		MinProfitTotal:       money.FromDecimal(minProfitTotal),
		ActualCostTotal:      money.FromDecimal(allocCost),
		LocalAutoPayload:     localPayload,
		LocalAutoQuantity:    localConsumed,
		Status:               initialStatus,
		ShortageReason:       shortageReason,
		DecisionSnapshotJSON: decisionJSON,
		NextLegSeq:           len(legs),
	}

	if err := s.repo.CreatePlanWithInitialLegs(plan, legs); err != nil {
		if errors.Is(err, supplypoolcontract.ErrPlanAlreadyExists) {
			return true, nil
		}
		return true, err
	}

	_ = s.delivery.MarkOrderFulfilling(snap.ID, now)

	if initialStatus == supplypooldomain.PlanStatusShortage {
		if s.alerts != nil {
			s.alerts.NotifyShortage(plan, shortageReason)
		}
		return true, nil
	}

	for _, leg := range plan.Legs {
		if s.queue != nil {
			if qErr := s.queue.EnqueueLegSubmit(leg.ID, 0); qErr != nil {
				logger.Warnw("supplypool_enqueue_leg_submit_failed", "leg_id", leg.ID, "error", qErr)
			}
		} else {
			// 无异步队列环境（如单测直调）同步执行
			_ = s.SubmitLeg(leg.ID)
		}
	}

	return true, nil
}
