package adapters

import (
	"fmt"
	"time"

	"github.com/dujiao-next/internal/constants"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

type SiteConnectionProvider interface {
	GetByID(id uint) (*siteconnectiondomain.Connection, error)
	List(filter siteconnectioncontract.ListFilter) ([]siteconnectiondomain.Connection, int64, error)
	GetAdapter(conn *siteconnectiondomain.Connection) (upstream.Adapter, error)
}

type ConnectionGateway struct {
	provider SiteConnectionProvider
}

var _ supplypoolcontract.ConnectionGateway = (*ConnectionGateway)(nil)

func NewConnectionGateway(provider SiteConnectionProvider) *ConnectionGateway {
	return &ConnectionGateway{provider: provider}
}

func (g *ConnectionGateway) ListActiveConnections() ([]supplypoolcontract.ConnectionInfo, error) {
	if g == nil || g.provider == nil {
		return nil, nil
	}
	rows, _, err := g.provider.List(siteconnectioncontract.ListFilter{
		Status:   constants.ConnectionStatusActive,
		Page:     1,
		PageSize: 200,
	})
	if err != nil {
		return nil, err
	}
	out := make([]supplypoolcontract.ConnectionInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, toConnInfo(&r))
	}
	return out, nil
}

func (g *ConnectionGateway) GetConnection(connectionID uint) (*supplypoolcontract.ConnectionInfo, upstream.Adapter, error) {
	if g == nil || g.provider == nil {
		return nil, nil, supplypoolcontract.ErrConnectionUnavailable
	}
	conn, err := g.provider.GetByID(connectionID)
	if err != nil || conn == nil {
		return nil, nil, err
	}
	adapter, err := g.provider.GetAdapter(conn)
	if err != nil {
		return nil, nil, err
	}
	info := toConnInfo(conn)
	return &info, adapter, nil
}

func toConnInfo(c *siteconnectiondomain.Connection) supplypoolcontract.ConnectionInfo {
	rate := c.ExchangeRate
	if rate.LessThanOrEqual(decimal.Zero) {
		rate = decimal.NewFromInt(1)
	}
	return supplypoolcontract.ConnectionInfo{
		ID:           c.ID,
		Name:         c.Name,
		Status:       c.Status,
		ExchangeRate: rate,
		CallbackURL:  c.CallbackURL,
		RetryMax:     c.RetryMax,
	}
}

type QueueClient interface {
	Enabled() bool
	EnqueueSupplyPoolLegSubmit(legID uint, delay time.Duration) error
	EnqueueSupplyPoolLegPoll(legID uint, delay time.Duration) error
}

type TaskQueueAdapter struct {
	client QueueClient
}

var _ supplypoolcontract.TaskQueue = (*TaskQueueAdapter)(nil)

func NewTaskQueue(client QueueClient) supplypoolcontract.TaskQueue {
	if client == nil || !client.Enabled() {
		return nil
	}
	return &TaskQueueAdapter{client: client}
}

func (q *TaskQueueAdapter) EnqueueLegSubmit(legID uint, delay time.Duration) error {
	return q.client.EnqueueSupplyPoolLegSubmit(legID, delay)
}

func (q *TaskQueueAdapter) EnqueueLegPoll(legID uint, delay time.Duration) error {
	return q.client.EnqueueSupplyPoolLegPoll(legID, delay)
}

type AlertAdapter struct {
	enqueuer notificationcontract.NotificationEnqueuer
}

var _ supplypoolcontract.AlertNotifier = (*AlertAdapter)(nil)

func NewAlertNotifier(enqueuer notificationcontract.NotificationEnqueuer) supplypoolcontract.AlertNotifier {
	if enqueuer == nil {
		return nil
	}
	return &AlertAdapter{enqueuer: enqueuer}
}

func (a *AlertAdapter) NotifyShortage(plan *supplypooldomain.PoolPlan, reason string) {
	if a == nil || a.enqueuer == nil || plan == nil {
		return
	}
	msg := fmt.Sprintf("[智能供货池缺口挂起] 本地单号 %s | 已交付 %d/%d | %s", plan.LocalOrderNo, plan.FulfilledQuantity, plan.TotalQuantity, reason)
	_ = a.enqueuer.Enqueue(notificationcontract.EnqueueInput{
		EventType: constants.NotificationEventExceptionAlert,
		BizType:   constants.NotificationBizTypeProcurement,
		BizID:     plan.ID,
		Data: jsonmap.JSON{
			"alert_type":           "智能供货池缺口挂起",
			"alert_type_label":     "智能供货池缺口挂起",
			"alert_level":          "error",
			"alert_value":          fmt.Sprintf("%d/%d 件", plan.FulfilledQuantity, plan.TotalQuantity),
			"alert_threshold":      fmt.Sprintf("%d 件", plan.TotalQuantity),
			"procurement_order_id": plan.ID,
			"local_order_no":       plan.LocalOrderNo,
			"error":                msg,
			"message":              msg,
		},
	})
}

func (a *AlertAdapter) NotifyLowBalance(connectionID uint, connectionName, balance, threshold, currency string) {
	if a == nil || a.enqueuer == nil || connectionID == 0 {
		return
	}
	msg := fmt.Sprintf("[%s] 上游预存款余额偏低（剩余 %s %s < 预警线 %s %s），请及时充值防断供；同连接每 6 小时最多提醒 1 次。", connectionName, balance, currency, threshold, currency)
	_ = a.enqueuer.Enqueue(notificationcontract.EnqueueInput{
		EventType: constants.NotificationEventExceptionAlert,
		BizType:   constants.NotificationBizTypeProcurement,
		BizID:     connectionID,
		Data: jsonmap.JSON{
			"alert_type":       "上游预存款余额偏低",
			"alert_type_label": "上游预存款余额偏低",
			"alert_level":      "warning",
			"alert_value":      fmt.Sprintf("%s %s", balance, currency),
			"alert_threshold":  fmt.Sprintf("%s %s", threshold, currency),
			"connection_id":    connectionID,
			"connection_name":  connectionName,
			"error":            msg,
			"message":          msg,
		},
	})
}

func (a *AlertAdapter) NotifyBalanceExhaustedCircuit(connectionID uint, connectionName, orderNo, reason string) {
	if a == nil || a.enqueuer == nil || connectionID == 0 {
		return
	}
	msg := fmt.Sprintf("[%s] 采购扣款余额不足已自动熔断 10 分钟（触发单号 %s | %s），请立即充值预存款！", connectionName, orderNo, reason)
	_ = a.enqueuer.Enqueue(notificationcontract.EnqueueInput{
		EventType: constants.NotificationEventExceptionAlert,
		BizType:   constants.NotificationBizTypeProcurement,
		BizID:     connectionID,
		Data: jsonmap.JSON{
			"alert_type":       "上游余额不足熔断",
			"alert_type_label": "上游余额不足熔断",
			"alert_level":      "error",
			"alert_value":      orderNo,
			"alert_threshold":  "熔断 10 分钟",
			"connection_id":    connectionID,
			"connection_name":  connectionName,
			"local_order_no":   orderNo,
			"error":            msg,
			"message":          msg,
		},
	})
}

type OrderReader interface {
	GetByID(id uint) (*orderdomain.Order, error)
}

type RefundAdapter struct {
	orders  OrderReader
	refunds *orderrefund.Service
}

func NewRefundAdapter(orders OrderReader, refunds *orderrefund.Service) *RefundAdapter {
	return &RefundAdapter{orders: orders, refunds: refunds}
}

func (r *RefundAdapter) ManualRefundPortion(orderID uint, amount decimal.Decimal, remark string) error {
	if r == nil || r.refunds == nil || r.orders == nil {
		return supplypoolcontract.ErrInvalidInput
	}
	ord, err := r.orders.GetByID(orderID)
	if err != nil || ord == nil {
		return err
	}
	// 注册用户（含下游代理商与会员）优先退回钱包余额；游客单走手动部分退款记账
	if ord.UserID > 0 {
		_, _, _, wErr := r.refunds.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
			OrderID: orderID,
			Amount:  money.FromDecimal(amount),
			Remark:  remark,
		})
		if wErr == nil {
			return nil
		}
	}
	_, _, mErr := r.refunds.AdminManualRefund(orderrefund.AdminManualRefundInput{
		OrderID: orderID,
		Amount:  money.FromDecimal(amount),
		Remark:  remark,
	})
	return mErr
}
