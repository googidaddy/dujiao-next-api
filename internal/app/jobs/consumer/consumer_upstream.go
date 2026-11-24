package consumer

import (
	"context"
	"encoding/json"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/queue"

	"github.com/hibiken/asynq"
)

// handleUpstreamSyncStock 处理上游库存同步任务。
func (c *Consumer) handleUpstreamSyncStock(_ context.Context, _ *asynq.Task) error {
	if c == nil || (c.ProductMappingService == nil && c.SupplyPoolService == nil) {
		logger.Debugw("worker_upstream_sync_stock_skip_nil", "consumer_nil", c == nil)
		return nil
	}
	cfg, _ := c.SettingService.GetUpstreamSyncConfig("5m")
	var firstErr error
	if c.ProductMappingService != nil {
		if err := c.ProductMappingService.SyncAllStock(cfg); err != nil {
			logger.Warnw("worker_upstream_sync_stock_failed", "error", err)
			firstErr = err
		}
	}
	if c.SupplyPoolService != nil {
		if err := c.SupplyPoolService.SyncAll(cfg); err != nil {
			logger.Warnw("worker_supply_pool_sync_failed", "error", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// handleProcurementSubmit 处理采购单提交上游任务。
func (c *Consumer) handleProcurementSubmit(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.ProcurementOrderService == nil {
		logger.Debugw("worker_procurement_submit_skip_nil")
		return nil
	}
	var payload queue.ProcurementSubmitPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_procurement_submit_unmarshal_failed", "error", err)
		return err
	}
	if payload.ProcurementOrderID == 0 {
		return nil
	}
	if err := c.ProcurementOrderService.SubmitToUpstream(payload.ProcurementOrderID); err != nil {
		logger.Warnw("worker_procurement_submit_failed",
			"procurement_order_id", payload.ProcurementOrderID,
			"error", err,
		)
		return err
	}
	return nil
}

// handleProcurementPollStatus 处理采购单轮询上游状态任务。
func (c *Consumer) handleProcurementPollStatus(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.ProcurementOrderService == nil {
		logger.Debugw("worker_procurement_poll_skip_nil")
		return nil
	}
	var payload queue.ProcurementPollStatusPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_procurement_poll_unmarshal_failed", "error", err)
		return err
	}
	if payload.ProcurementOrderID == 0 {
		return nil
	}
	if err := c.ProcurementOrderService.PollUpstreamStatus(payload.ProcurementOrderID); err != nil {
		logger.Warnw("worker_procurement_poll_failed",
			"procurement_order_id", payload.ProcurementOrderID,
			"error", err,
		)
		return err
	}
	return nil
}

// handleProcurementSyncAccepted 处理 accepted 采购单及供货池分片的定时巡检任务。
func (c *Consumer) handleProcurementSyncAccepted(_ context.Context, _ *asynq.Task) error {
	if c == nil {
		logger.Debugw("worker_procurement_sync_accepted_skip_nil")
		return nil
	}
	if c.ProcurementOrderService != nil {
		c.ProcurementOrderService.SyncAcceptedOrders()
	}
	if c.SupplyPoolService != nil {
		c.SupplyPoolService.SyncStalledLegs()
	}
	return nil
}

// handleSupplyPoolLegSubmit 处理智能供货池分片提交任务。
func (c *Consumer) handleSupplyPoolLegSubmit(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.SupplyPoolService == nil {
		return nil
	}
	var payload queue.SupplyPoolLegPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_supply_pool_leg_submit_unmarshal_failed", "error", err)
		return err
	}
	if payload.LegID == 0 {
		return nil
	}
	if err := c.SupplyPoolService.SubmitLeg(payload.LegID); err != nil {
		logger.Warnw("worker_supply_pool_leg_submit_failed", "leg_id", payload.LegID, "error", err)
		return err
	}
	return nil
}

// handleSupplyPoolLegPoll 处理智能供货池分片状态轮询任务。
func (c *Consumer) handleSupplyPoolLegPoll(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.SupplyPoolService == nil {
		return nil
	}
	var payload queue.SupplyPoolLegPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_supply_pool_leg_poll_unmarshal_failed", "error", err)
		return err
	}
	if payload.LegID == 0 {
		return nil
	}
	if err := c.SupplyPoolService.PollLeg(payload.LegID); err != nil {
		logger.Warnw("worker_supply_pool_leg_poll_failed", "leg_id", payload.LegID, "error", err)
		return err
	}
	return nil
}

// handleDownstreamCallback 处理下游回调发送任务。
func (c *Consumer) handleDownstreamCallback(ctx context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.DownstreamCallbackService == nil {
		logger.Debugw("worker_downstream_callback_skip_nil")
		return nil
	}
	var payload queue.DownstreamCallbackPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_downstream_callback_unmarshal_failed", "error", err)
		return err
	}
	if payload.DownstreamOrderRefID == 0 {
		return nil
	}
	if err := c.DownstreamCallbackService.SendCallback(ctx, payload.DownstreamOrderRefID); err != nil {
		logger.Warnw("worker_downstream_callback_failed",
			"ref_id", payload.DownstreamOrderRefID,
			"error", err,
		)
		return err
	}
	return nil
}
