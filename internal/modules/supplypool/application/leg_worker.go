package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var legPollSchedule = []time.Duration{
	2 * time.Second, 5 * time.Second,
	15 * time.Second, 30 * time.Second,
	1 * time.Minute, 2 * time.Minute,
	5 * time.Minute, 10 * time.Minute,
}

// SubmitLeg 向对应上游发起单个分片的采购下单请求，并在失败时自动触发瀑布重分配。
func (s *Service) SubmitLeg(legID uint) error {
	leg, err := s.repo.GetLegByID(legID)
	if err != nil || leg == nil {
		return err
	}
	if leg.Status != supplypooldomain.LegStatusPending {
		return nil
	}

	plan, err := s.repo.GetPlanByID(leg.PlanID)
	if err != nil || plan == nil {
		return err
	}
	snap, err := s.delivery.GetOrderSnapshot(plan.LocalOrderID)
	if err != nil || snap == nil {
		return err
	}
	if snap.Status == constants.OrderStatusCanceled || snap.Status == constants.OrderStatusRefunded || !snap.RefundedAmount.Decimal.IsZero() {
		_, _ = s.repo.UpdateLegStatus(leg.ID, leg.Status, supplypooldomain.LegStatusCanceled, map[string]interface{}{
			"error_message": "local order canceled or refunded before submission",
			"updated_at":    time.Now(),
		})
		return nil
	}

	connInfo, adapter, connErr := s.connections.GetConnection(leg.ConnectionID)
	if connErr != nil || connInfo == nil || adapter == nil {
		return s.failLegAndReallocate(plan, leg, leg.SourceID, fmt.Sprintf("connection %d unavailable", leg.ConnectionID))
	}

	req := upstream.CreateUpstreamOrderReq{
		SKUID:             leg.UpstreamSKUID,
		Quantity:          leg.Quantity,
		DownstreamOrderNo: leg.DownstreamOrderNo,
		TraceID:           leg.TraceID,
		CallbackURL:       connInfo.CallbackURL,
	}
	if len(snap.ManualFormDataJSON) > 0 {
		req.ManualFormData = snap.ManualFormDataJSON
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	resp, reqErr := adapter.CreateOrder(ctx, req)
	cancel()

	now := time.Now()
	if reqErr != nil {
		// 网络超时或瞬态异常：先按连接重试上限退避重试（防上游已收单并发重发，由于带 SP- 幂等单号，重试也绝对安全）
		retryMax := connInfo.RetryMax
		if retryMax <= 0 {
			retryMax = 3
		}
		if leg.RetryCount < retryMax {
			delay := time.Duration(leg.RetryCount+1) * 20 * time.Second
			nextAt := now.Add(delay)
			_, _ = s.repo.UpdateLegStatus(leg.ID, supplypooldomain.LegStatusPending, supplypooldomain.LegStatusPending, map[string]interface{}{
				"retry_count":   leg.RetryCount + 1,
				"next_retry_at": &nextAt,
				"error_message": reqErr.Error(),
				"updated_at":    now,
			})
			if s.queue != nil {
				_ = s.queue.EnqueueLegSubmit(leg.ID, delay)
			}
			return nil
		}
		return s.failLegAndReallocate(plan, leg, leg.SourceID, fmt.Sprintf("upstream network error after retries: %v", reqErr))
	}

	if !resp.OK {
		code := strings.ToLower(strings.TrimSpace(resp.ErrorCode))
		errMsg := strings.TrimSpace(resp.ErrorMessage)
		if errMsg == "" {
			errMsg = code
		}
		switch code {
		case "insufficient_balance", "payment_failed", "unauthorized", "forbidden":
			// 该上游账户预存款不足或凭证失效：自动对该连接熔断 10 分钟，避免后续单继续撞墙，立刻切备选上游
			_ = s.repo.SetConnectionCircuit(leg.ConnectionID, now.Add(10*time.Minute), fmt.Sprintf("%s: %s", code, errMsg))
			if (code == "insufficient_balance" || code == "payment_failed") && s.alerts != nil {
				alertKey := fmt.Sprintf("supplypool:exhausted_alert:%d", leg.ConnectionID)
				if ok, aErr := cache.SetNX(context.Background(), alertKey, "1", 10*time.Minute); aErr != nil || ok {
					s.alerts.NotifyBalanceExhaustedCircuit(leg.ConnectionID, connInfo.Name, plan.LocalOrderNo, fmt.Sprintf("%s: %s", code, errMsg))
				}
			}
			return s.failLegAndReallocate(plan, leg, leg.SourceID, fmt.Sprintf("upstream %s (%s)", code, errMsg))
		case "insufficient_stock", "product_out_of_stock", "product_unavailable", "sku_unavailable":
			// 库存并发不足（如缓存记 50 实际剩 20）：实时刷新该源最新真实库存！若仍有余量则不拉黑该源，让重分配按真实余量重切
			refreshed, _ := s.RefreshSingleSource(context.Background(), leg.SourceID)
			excludeID := leg.SourceID
			if refreshed != nil && refreshed.UpstreamStatus == supplypooldomain.SourceStatusActive && refreshed.UpstreamStock > 0 && refreshed.UpstreamStock < leg.Quantity {
				excludeID = 0
			}
			return s.failLegAndReallocate(plan, leg, excludeID, fmt.Sprintf("upstream stock changed (%s)", errMsg))
		default:
			return s.failLegAndReallocate(plan, leg, leg.SourceID, fmt.Sprintf("upstream rejected (%s: %s)", code, errMsg))
		}
	}

	upAmt, _ := decimal.NewFromString(resp.Amount)
	updates := map[string]interface{}{
		"upstream_order_id": resp.OrderID,
		"upstream_order_no": resp.OrderNo,
		"upstream_amount":   money.FromDecimal(upAmt.Round(2)),
		"upstream_currency": resp.Currency,
		"error_message":     "",
		"retry_count":       0,
		"updated_at":        now,
	}
	accepted, err := s.repo.UpdateLegStatus(leg.ID, supplypooldomain.LegStatusPending, supplypooldomain.LegStatusAccepted, updates)
	if err != nil {
		return err
	}
	if !accepted {
		// 极快秒发场景下回调可能抢先一步把状态推进到了 fulfilled，只补记上游订单号供对账
		cur, _ := s.repo.GetLegByID(leg.ID)
		if cur != nil {
			_, _ = s.repo.UpdateLegStatus(cur.ID, cur.Status, cur.Status, map[string]interface{}{
				"upstream_order_id": resp.OrderID,
				"upstream_order_no": resp.OrderNo,
				"upstream_amount":   money.FromDecimal(upAmt.Round(2)),
				"upstream_currency": resp.Currency,
				"updated_at":        now,
			})
		}
		return nil
	}

	if s.queue != nil {
		initialPollDelay := 3 * time.Second
		if strings.TrimSpace(connInfo.CallbackURL) == "" {
			initialPollDelay = 350 * time.Millisecond
		}
		_ = s.queue.EnqueueLegPoll(leg.ID, initialPollDelay)
	}
	return nil
}

// HandleUpstreamCallback 处理上游推送的 SP- 前缀分片回调，集齐全部数量后统一拼装交付。
func (s *Service) HandleUpstreamCallback(
	connectionID uint,
	downstreamOrderNo string,
	upstreamOrderID uint,
	upstreamStatus string,
	fulfillment *supplypoolcontract.CallbackFulfillment,
) error {
	leg, err := s.repo.GetLegByDownstreamOrderNo(downstreamOrderNo)
	if err != nil {
		return err
	}
	if leg == nil {
		return supplypoolcontract.ErrLegNotFound
	}
	if leg.ConnectionID != connectionID || (leg.UpstreamOrderID != 0 && upstreamOrderID != 0 && leg.UpstreamOrderID != upstreamOrderID) {
		logger.Warnw("supplypool_callback_ownership_mismatch",
			"leg_id", leg.ID,
			"expected_conn", leg.ConnectionID,
			"got_conn", connectionID,
		)
		return supplypoolcontract.ErrLegNotFound
	}

	status := strings.ToLower(strings.TrimSpace(upstreamStatus))
	now := time.Now()

	switch status {
	case "delivered", "completed", "fulfilled":
		if leg.Status == supplypooldomain.LegStatusFulfilled {
			return nil
		}
		payload := ""
		if fulfillment != nil {
			payload = fulfillment.Payload
		}
		updates := map[string]interface{}{
			"payload":    payload,
			"updated_at": now,
		}
		if leg.UpstreamOrderID == 0 && upstreamOrderID > 0 {
			updates["upstream_order_id"] = upstreamOrderID
		}
		// 允许从 pending（回调抢跑）或 accepted 跃迁至 fulfilled
		updated, uErr := s.repo.UpdateLegStatus(leg.ID, leg.Status, supplypooldomain.LegStatusFulfilled, updates)
		if uErr != nil || !updated {
			return uErr
		}
		return s.tryAssembleAndDeliver(leg.PlanID)

	case "canceled", "cancelled", "refunded":
		if leg.Status == supplypooldomain.LegStatusFulfilled || leg.Status == supplypooldomain.LegStatusFailedReallocated {
			return nil
		}
		plan, _ := s.repo.GetPlanByID(leg.PlanID)
		if plan == nil {
			return nil
		}
		return s.failLegAndReallocate(plan, leg, leg.SourceID, "upstream order "+status)
	}
	return nil
}

// PollLeg 主动查询 accepted 状态的分片，作为回调丢失或网络抖动的兜底。
func (s *Service) PollLeg(legID uint) error {
	leg, err := s.repo.GetLegByID(legID)
	if err != nil || leg == nil || leg.Status != supplypooldomain.LegStatusAccepted || leg.UpstreamOrderID == 0 {
		return err
	}
	_, adapter, connErr := s.connections.GetConnection(leg.ConnectionID)
	if connErr != nil || adapter == nil {
		return s.requeueLegPoll(leg)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	detail, getErr := adapter.GetOrder(ctx, leg.UpstreamOrderID)
	cancel()
	if getErr != nil || detail == nil {
		return s.requeueLegPoll(leg)
	}

	norm := strings.ToLower(strings.TrimSpace(detail.Status))
	switch norm {
	case "delivered", "completed", "fulfilled":
		var cb *supplypoolcontract.CallbackFulfillment
		if detail.Fulfillment != nil {
			cb = &supplypoolcontract.CallbackFulfillment{
				Type:         detail.Fulfillment.Type,
				Status:       detail.Fulfillment.Status,
				Payload:      detail.Fulfillment.Payload,
				DeliveryData: detail.Fulfillment.DeliveryData,
				DeliveredAt:  detail.Fulfillment.DeliveredAt,
			}
		}
		return s.HandleUpstreamCallback(leg.ConnectionID, leg.DownstreamOrderNo, detail.OrderID, "delivered", cb)
	case "canceled", "cancelled", "refunded":
		return s.HandleUpstreamCallback(leg.ConnectionID, leg.DownstreamOrderNo, detail.OrderID, norm, nil)
	default:
		return s.requeueLegPoll(leg)
	}
}

func (s *Service) requeueLegPoll(leg *supplypooldomain.PoolLeg) error {
	if s.queue == nil || leg.RetryCount >= len(legPollSchedule) {
		return nil
	}
	delay := legPollSchedule[leg.RetryCount]
	ok, err := s.repo.UpdateLegStatus(leg.ID, supplypooldomain.LegStatusAccepted, supplypooldomain.LegStatusAccepted, map[string]interface{}{
		"retry_count": leg.RetryCount + 1,
		"updated_at":  time.Now(),
	})
	if err != nil || !ok {
		return err
	}
	return s.queue.EnqueueLegPoll(leg.ID, delay)
}

// SyncStalledLegs 定时巡检停滞的 pending / accepted 分片，防止 Redis 重启丢任务。
func (s *Service) SyncStalledLegs() {
	if s == nil || s.repo == nil {
		return
	}
	ctx := context.Background()
	if claimed, err := cache.SetNX(ctx, "supplypool:sync_stalled_period", "1", 10*time.Minute); err == nil && !claimed {
		return
	}
	cutoff := time.Now().Add(-10 * time.Minute)
	if pendingLegs, err := s.repo.ListStalledLegs(supplypooldomain.LegStatusPending, cutoff, 100); err == nil {
		for _, l := range pendingLegs {
			if l.NextRetryAt != nil && l.NextRetryAt.After(time.Now()) {
				continue
			}
			if s.queue != nil {
				_ = s.queue.EnqueueLegSubmit(l.ID, 0)
			}
		}
	}
	if acceptedLegs, err := s.repo.ListStalledLegs(supplypooldomain.LegStatusAccepted, cutoff, 100); err == nil {
		for _, l := range acceptedLegs {
			_ = s.PollLeg(l.ID)
		}
	}
}

// failLegAndReallocate 将失败分片置为 failed_reallocated，并尝试从剩余候选源瀑布补采缺口。
func (s *Service) failLegAndReallocate(
	plan *supplypooldomain.PoolPlan,
	leg *supplypooldomain.PoolLeg,
	excludeSourceID uint,
	reason string,
) error {
	now := time.Now()
	changed, err := s.repo.UpdateLegStatus(leg.ID, leg.Status, supplypooldomain.LegStatusFailedReallocated, map[string]interface{}{
		"error_message": reason,
		"updated_at":    now,
	})
	if err != nil || !changed {
		return err
	}
	return s.reallocateShortfall(plan.ID, excludeSourceID, reason)
}

func (s *Service) reallocateShortfall(planID uint, extraExcludeSourceID uint, lastReason string) error {
	plan, err := s.repo.GetPlanByID(planID)
	if err != nil || plan == nil {
		return err
	}
	if plan.Status == supplypooldomain.PlanStatusFulfilled || plan.Status == supplypooldomain.PlanStatusPartiallyFulfilled || plan.Status == supplypooldomain.PlanStatusCanceled {
		return nil
	}

	pol, err := s.repo.GetPoolSKUByLocalSKUID(plan.LocalSKUID)
	if err != nil || pol == nil {
		return s.markPlanShortage(plan, lastReason)
	}

	// 统计当前已成功 + 仍在途的分片数量与已锁定成本，并排除曾在该计划失败过的源
	committedQty := plan.LocalAutoQuantity + plan.ManualAppendQuantity
	committedCost := decimal.Zero
	excluded := make(map[uint]bool)
	if extraExcludeSourceID > 0 {
		excluded[extraExcludeSourceID] = true
	}
	inFlightCount := 0

	for _, l := range plan.Legs {
		switch l.Status {
		case supplypooldomain.LegStatusFulfilled:
			committedQty += l.Quantity
			if l.UpstreamAmount.Decimal.IsPositive() {
				committedCost = committedCost.Add(l.UpstreamAmount.Decimal)
			} else {
				committedCost = committedCost.Add(l.ExpectedUnitCost.Decimal.Mul(decimal.NewFromInt(int64(l.Quantity))))
			}
		case supplypooldomain.LegStatusPending, supplypooldomain.LegStatusAccepted:
			inFlightCount++
			committedQty += l.Quantity
			committedCost = committedCost.Add(l.ExpectedUnitCost.Decimal.Mul(decimal.NewFromInt(int64(l.Quantity))))
			// 已在途的源避免重复再派同一源，防止超卖它的库存缓存
			excluded[l.SourceID] = true
		case supplypooldomain.LegStatusFailedReallocated, supplypooldomain.LegStatusRejected:
			if extraExcludeSourceID == 0 && l.SourceID > 0 {
				// 除非调用方刚刚刷新确认仍有部分余量，否则默认跳过已失败的源
			} else if l.SourceID > 0 {
				excluded[l.SourceID] = true
			}
		}
	}

	remNeed := plan.TotalQuantity - committedQty
	if remNeed <= 0 {
		return s.tryAssembleAndDeliver(plan.ID)
	}

	budgetCeiling := plan.LocalSellTotal.Decimal
	minProfitTotal := plan.MinProfitTotal.Decimal
	if s.delivery != nil {
		if snap, snapErr := s.delivery.GetOrderSnapshot(plan.LocalOrderID); snapErr == nil && snap != nil && snap.IsInternalWarehouse {
			minProfitTotal = decimal.Zero
			if snap.OriginalTotalAmount.Decimal.GreaterThan(budgetCeiling) {
				budgetCeiling = snap.OriginalTotalAmount.Decimal
			}
		}
	}
	remainingBudget := budgetCeiling.Sub(minProfitTotal).Sub(committedCost)
	allocs, _, newAllocCost := supplypooldomain.AllocateWaterFillingLegs(remNeed, remainingBudget, pol.Sources, excluded, time.Now())

	if len(allocs) == 0 {
		if inFlightCount > 0 {
			// 还有在途分片尚未返回，等在途分片结束后统一判定缺口
			return nil
		}
		msg := lastReason
		if msg == "" {
			msg = fmt.Sprintf("剩余 %d 件无合规货源可补采", remNeed)
		} else {
			msg = fmt.Sprintf("缺口 %d 件无法自动补齐（最后原因：%s）", remNeed, msg)
		}
		return s.markPlanShortage(plan, msg)
	}

	newLegs := make([]supplypooldomain.PoolLeg, 0, len(allocs))
	seq := plan.NextLegSeq
	for _, a := range allocs {
		seq++
		newLegs = append(newLegs, supplypooldomain.PoolLeg{
			SourceID:          a.Source.ID,
			ConnectionID:      a.Source.ConnectionID,
			UpstreamProductID: a.Source.UpstreamProductID,
			UpstreamSKUID:     a.Source.UpstreamSKUID,
			Quantity:          a.Quantity,
			ExpectedUnitCost:  money.FromDecimal(a.ExpectedUnitCost.Round(2)),
			DownstreamOrderNo: supplypooldomain.BuildLegDownstreamOrderNo(plan.LocalOrderNo, seq),
			TraceID:           uuid.NewString(),
			Status:            supplypooldomain.LegStatusPending,
		})
	}

	totalCost := committedCost.Add(newAllocCost).Round(2)
	if err := s.repo.AppendPlanLegs(plan.ID, newLegs, seq, money.FromDecimal(totalCost)); err != nil {
		return err
	}

	// 重新加载拿到新建 Leg 的主键 ID 并投递执行
	reloaded, err := s.repo.GetPlanByID(plan.ID)
	if err != nil || reloaded == nil {
		return err
	}
	for _, l := range reloaded.Legs {
		if l.Status == supplypooldomain.LegStatusPending {
			if s.queue != nil {
				_ = s.queue.EnqueueLegSubmit(l.ID, 0)
			} else {
				_ = s.SubmitLeg(l.ID)
			}
		}
	}
	return nil
}

func (s *Service) tryAssembleAndDeliver(planID uint) error {
	plan, err := s.repo.GetPlanByID(planID)
	if err != nil || plan == nil {
		return err
	}
	if plan.Status == supplypooldomain.PlanStatusFulfilled || plan.Status == supplypooldomain.PlanStatusPartiallyFulfilled || plan.Status == supplypooldomain.PlanStatusCanceled {
		return nil
	}

	fulfilledQty := plan.LocalAutoQuantity + plan.ManualAppendQuantity
	inFlight := 0
	segments := make([]string, 0, len(plan.Legs)+2)
	if strings.TrimSpace(plan.LocalAutoPayload) != "" {
		segments = append(segments, plan.LocalAutoPayload)
	}

	actualCost := decimal.Zero
	for _, l := range plan.Legs {
		switch l.Status {
		case supplypooldomain.LegStatusFulfilled:
			fulfilledQty += l.Quantity
			segments = append(segments, l.Payload)
			if l.UpstreamAmount.Decimal.IsPositive() {
				actualCost = actualCost.Add(l.UpstreamAmount.Decimal)
			} else {
				actualCost = actualCost.Add(l.ExpectedUnitCost.Decimal.Mul(decimal.NewFromInt(int64(l.Quantity))))
			}
		case supplypooldomain.LegStatusPending, supplypooldomain.LegStatusAccepted:
			inFlight++
		}
	}
	if strings.TrimSpace(plan.ManualAppendPayload) != "" {
		segments = append(segments, plan.ManualAppendPayload)
	}

	now := time.Now()
	if fulfilledQty < plan.TotalQuantity {
		_, _ = s.repo.UpdatePlanFields(plan.ID, "", map[string]interface{}{
			"fulfilled_quantity": fulfilledQty,
			"actual_cost_total":  money.FromDecimal(actualCost.Round(2)),
			"updated_at":         now,
		})
		if inFlight == 0 {
			reason := plan.ShortageReason
			if reason == "" {
				reason = fmt.Sprintf("已拿回 %d/%d 件，剩余 %d 件候选上游均无法满足", fulfilledQty, plan.TotalQuantity, plan.TotalQuantity-fulfilledQty)
			}
			return s.markPlanShortage(plan, reason)
		}
		return nil
	}

	mergedPayload, _ := supplypooldomain.MergePayloads(segments...)
	claimed, err := s.repo.UpdatePlanFields(plan.ID, plan.Status, map[string]interface{}{
		"status":             supplypooldomain.PlanStatusFulfilled,
		"fulfilled_quantity": fulfilledQty,
		"actual_cost_total":  money.FromDecimal(actualCost.Round(2)),
		"shortage_reason":    "",
		"updated_at":         now,
	})
	if err != nil || !claimed {
		return err
	}

	outcome, delivErr := s.delivery.DeliverMergedOrder(plan.LocalOrderID, mergedPayload, now)
	if delivErr != nil {
		logger.Errorw("supplypool_deliver_merged_order_failed", "plan_id", plan.ID, "order_id", plan.LocalOrderID, "error", delivErr)
		return delivErr
	}
	if outcome != nil {
		s.delivery.TriggerPostDeliveryNotifications(*outcome)
	}
	return nil
}

func (s *Service) markPlanShortage(plan *supplypooldomain.PoolPlan, reason string) error {
	now := time.Now()
	changed, err := s.repo.UpdatePlanFields(plan.ID, plan.Status, map[string]interface{}{
		"status":          supplypooldomain.PlanStatusShortage,
		"shortage_reason": reason,
		"updated_at":      now,
	})
	if err != nil {
		return err
	}
	if changed && s.alerts != nil {
		plan.Status = supplypooldomain.PlanStatusShortage
		plan.ShortageReason = reason
		s.alerts.NotifyShortage(plan, reason)
	}
	return nil
}
