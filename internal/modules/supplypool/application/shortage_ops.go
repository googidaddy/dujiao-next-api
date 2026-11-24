package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/shopspring/decimal"
)

// RetryShortage 处置方式 ①：管理员为上游充值或恢复库存后，一键重新同步并自动补采剩余缺口。
func (s *Service) RetryShortage(ctx context.Context, planID uint) (*supplypooldomain.PoolPlan, error) {
	plan, err := s.repo.GetPlanByID(planID)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, supplypoolcontract.ErrPlanNotFound
	}
	if plan.Status != supplypooldomain.PlanStatusShortage {
		return nil, supplypoolcontract.ErrPlanStatusInvalid
	}

	// 清除此前短期熔断并实时拉取最新库存
	sources, _ := s.repo.ListSourcesByLocalSKUID(plan.LocalSKUID)
	for i := range sources {
		if sources[i].CircuitUntil != nil {
			sources[i].CircuitUntil = nil
			sources[i].LastError = ""
			_ = s.repo.UpdateSource(&sources[i])
		}
	}
	_ = s.SyncPoolSKU(ctx, plan.LocalSKUID)

	if err := s.reallocateShortfall(plan.ID, 0, "管理员手动触发重试补采"); err != nil {
		return nil, err
	}
	return s.repo.GetPlanByID(plan.ID)
}

// ManualFillShortage 处置方式 ②：管理员手工粘贴差额卡密，与已拿回的上游分片卡密合并一次性交付并回调下游。
func (s *Service) ManualFillShortage(planID uint, rawPayload string) (*supplypooldomain.PoolPlan, error) {
	plan, err := s.repo.GetPlanByID(planID)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, supplypoolcontract.ErrPlanNotFound
	}
	if plan.Status != supplypooldomain.PlanStatusShortage {
		return nil, supplypoolcontract.ErrPlanStatusInvalid
	}

	cleaned, lineCount := supplypooldomain.MergePayloads(rawPayload)
	if lineCount == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}

	currentFulfilled := plan.LocalAutoQuantity + plan.ManualAppendQuantity
	for _, l := range plan.Legs {
		if l.Status == supplypooldomain.LegStatusFulfilled {
			currentFulfilled += l.Quantity
		}
	}
	missing := plan.TotalQuantity - currentFulfilled
	if missing <= 0 {
		_ = s.tryAssembleAndDeliver(plan.ID)
		return s.repo.GetPlanByID(plan.ID)
	}
	if lineCount < missing {
		return nil, fmt.Errorf("%w: 需要补齐 %d 行卡密，实际输入 %d 行", supplypoolcontract.ErrInvalidInput, missing, lineCount)
	}

	mergedManual := cleaned
	if strings.TrimSpace(plan.ManualAppendPayload) != "" {
		mergedManual, _ = supplypooldomain.MergePayloads(plan.ManualAppendPayload, cleaned)
	}
	newManualQty := plan.ManualAppendQuantity + lineCount

	if _, err := s.repo.UpdatePlanFields(plan.ID, supplypooldomain.PlanStatusShortage, map[string]interface{}{
		"manual_append_payload":  mergedManual,
		"manual_append_quantity": newManualQty,
		"updated_at":             time.Now(),
	}); err != nil {
		return nil, err
	}

	if err := s.tryAssembleAndDeliver(plan.ID); err != nil {
		return nil, err
	}
	return s.repo.GetPlanByID(plan.ID)
}

// DeliverPartialAndRefund 处置方式 ③：将已拿到的分片卡密先行交付给买方/代理，并按未满足数量比例执行部分退款退回余额。
func (s *Service) DeliverPartialAndRefund(planID uint, remark string) (*supplypooldomain.PoolPlan, error) {
	plan, err := s.repo.GetPlanByID(planID)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, supplypoolcontract.ErrPlanNotFound
	}
	if plan.Status != supplypooldomain.PlanStatusShortage {
		return nil, supplypoolcontract.ErrPlanStatusInvalid
	}

	fulfilledQty := plan.LocalAutoQuantity + plan.ManualAppendQuantity
	segments := make([]string, 0, len(plan.Legs)+2)
	if strings.TrimSpace(plan.LocalAutoPayload) != "" {
		segments = append(segments, plan.LocalAutoPayload)
	}
	for _, l := range plan.Legs {
		if l.Status == supplypooldomain.LegStatusFulfilled {
			fulfilledQty += l.Quantity
			segments = append(segments, l.Payload)
		}
	}
	if strings.TrimSpace(plan.ManualAppendPayload) != "" {
		segments = append(segments, plan.ManualAppendPayload)
	}

	missingQty := plan.TotalQuantity - fulfilledQty
	if missingQty <= 0 {
		_ = s.tryAssembleAndDeliver(plan.ID)
		return s.repo.GetPlanByID(plan.ID)
	}

	now := time.Now()
	var outcome *supplypoolcontract.DeliveryOutcome
	if fulfilledQty > 0 {
		mergedPayload, _ := supplypooldomain.MergePayloads(segments...)
		outcome, err = s.delivery.DeliverMergedOrder(plan.LocalOrderID, mergedPayload, now)
		if err != nil {
			return nil, err
		}
	}

	// 按缺货比例计算应退金额：TotalSell * missingQty / TotalQuantity
	refundAmt := plan.LocalSellTotal.Decimal.
		Mul(decimal.NewFromInt(int64(missingQty))).
		Div(decimal.NewFromInt(int64(plan.TotalQuantity))).
		Round(2)

	if strings.TrimSpace(remark) == "" {
		remark = fmt.Sprintf("供货池部分缺货自动退差额（已发 %d / 退回 %d）", fulfilledQty, missingQty)
	}
	if refundAmt.IsPositive() {
		if err := s.delivery.RefundShortagePortion(plan.LocalOrderID, refundAmt, remark); err != nil {
			return nil, err
		}
	}

	_, _ = s.repo.UpdatePlanFields(plan.ID, supplypooldomain.PlanStatusShortage, map[string]interface{}{
		"status":             supplypooldomain.PlanStatusPartiallyFulfilled,
		"fulfilled_quantity": fulfilledQty,
		"shortage_reason":    remark,
		"updated_at":         now,
	})

	if outcome != nil {
		s.delivery.TriggerPostDeliveryNotifications(*outcome)
	}
	return s.repo.GetPlanByID(plan.ID)
}
