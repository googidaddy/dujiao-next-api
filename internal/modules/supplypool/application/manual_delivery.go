package application

import (
	"errors"
	"sort"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
)

// ManualQuickFulfillConfigView 快捷发货弹窗展示的 SKU 固定配置（只读）。
type ManualQuickFulfillConfigView struct {
	SKUID           uint   `json:"sku_id"`
	ProductID       uint   `json:"product_id"`
	Prefix          string `json:"prefix"`
	RechargeURL     string `json:"recharge_url"`
	PayloadTemplate string `json:"payload_template"`
}

// ManualQuickFulfillOrderView 订单详情快捷发货入口配置与资格视图。
type ManualQuickFulfillOrderView struct {
	OrderID       uint                          `json:"order_id"`
	OrderNo       string                        `json:"order_no"`
	Eligible      bool                          `json:"eligible"`
	Reason        string                        `json:"reason,omitempty"`
	ProductID     uint                          `json:"product_id,omitempty"`
	SKUID         uint                          `json:"sku_id,omitempty"`
	Quantity      int                           `json:"quantity,omitempty"`
	Config        *ManualQuickFulfillConfigView `json:"config,omitempty"`
	KnownPrefixes []string                      `json:"known_prefixes,omitempty"`
}

// ManualQuickFulfillResult 快捷发货成功结果（不包含完整卡密，避免敏感信息回显到日志/前端额外位置）。
type ManualQuickFulfillResult struct {
	OrderID   uint   `json:"order_id"`
	OrderNo   string `json:"order_no"`
	SKUID     uint   `json:"sku_id"`
	Quantity  int    `json:"quantity"`
	Prefix    string `json:"prefix"`
	Delivered bool   `json:"delivered"`
}

type manualQuickFulfillEvaluation struct {
	item  *supplypoolcontract.ManualQuickFulfillItem
	cfg   *supplypooldomain.ManualDeliverySKUConfig
	known []string
}

// GetManualQuickFulfillConfig 返回订单详情「快捷发货」按钮所需的资格与固定 SKU 配置。
func (s *Service) GetManualQuickFulfillConfig(orderID uint) (*ManualQuickFulfillOrderView, error) {
	if s == nil || s.repo == nil || s.quickFulfill == nil || orderID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	snapshot, err := s.quickFulfill.GetManualQuickFulfillOrder(orderID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, supplypoolcontract.ErrManualQuickFulfillNotFound
	}
	view := &ManualQuickFulfillOrderView{
		OrderID: snapshot.OrderID,
		OrderNo: snapshot.OrderNo,
	}
	eval, reason, err := s.evaluateManualQuickFulfill(snapshot)
	if err != nil {
		return nil, err
	}
	if reason != "" || eval == nil || eval.item == nil || eval.cfg == nil {
		view.Reason = reason
		return view, nil
	}
	view.Eligible = true
	view.ProductID = eval.item.ProductID
	view.SKUID = eval.item.SKUID
	view.Quantity = eval.item.Quantity
	view.Config = &ManualQuickFulfillConfigView{
		SKUID:           eval.cfg.SKUID,
		ProductID:       eval.cfg.ProductID,
		Prefix:          eval.cfg.Prefix,
		RechargeURL:     eval.cfg.RechargeURL,
		PayloadTemplate: eval.cfg.PayloadTemplate,
	}
	view.KnownPrefixes = eval.known
	return view, nil
}

// QuickDeliverManualOrder 按订单锁定 SKU 与固定前缀渲染交付内容，并复用人工交付服务完成发货。
func (s *Service) QuickDeliverManualOrder(orderID, adminID, skuID uint, rawSecret string) (*ManualQuickFulfillResult, error) {
	if s == nil || s.repo == nil || s.quickFulfill == nil || orderID == 0 || adminID == 0 || skuID == 0 {
		return nil, supplypoolcontract.ErrInvalidInput
	}
	snapshot, err := s.quickFulfill.GetManualQuickFulfillOrder(orderID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, supplypoolcontract.ErrManualQuickFulfillNotFound
	}
	eval, reason, err := s.evaluateManualQuickFulfill(snapshot)
	if err != nil {
		return nil, err
	}
	if reason != "" || eval == nil || eval.item == nil || eval.cfg == nil {
		switch reason {
		case "already_delivered":
			return nil, supplypoolcontract.ErrManualQuickFulfillAlreadyDone
		case "status_invalid":
			return nil, supplypoolcontract.ErrManualQuickFulfillStatusInvalid
		default:
			return nil, supplypoolcontract.ErrManualQuickFulfillNotEligible
		}
	}
	if eval.item.SKUID != skuID {
		return nil, supplypoolcontract.ErrManualQuickFulfillSKUMismatch
	}
	cfgCopy := *eval.cfg
	payload, _, err := supplypooldomain.RenderManualDeliveryPayload(&cfgCopy, rawSecret, eval.item.Quantity, eval.known)
	if err != nil {
		switch {
		case errors.Is(err, supplypooldomain.ErrManualDeliveryPrefixMismatch):
			return nil, supplypoolcontract.ErrManualQuickFulfillPrefixMismatch
		case errors.Is(err, supplypooldomain.ErrManualDeliveryQuantityMismatch):
			return nil, supplypoolcontract.ErrManualQuickFulfillQtyMismatch
		default:
			return nil, supplypoolcontract.ErrManualQuickFulfillInvalid
		}
	}
	if err := s.quickFulfill.CreateManualQuickFulfillment(snapshot.OrderID, adminID, payload); err != nil {
		return nil, err
	}
	return &ManualQuickFulfillResult{
		OrderID:   snapshot.OrderID,
		OrderNo:   snapshot.OrderNo,
		SKUID:     eval.item.SKUID,
		Quantity:  eval.item.Quantity,
		Prefix:    cfgCopy.Prefix,
		Delivered: true,
	}, nil
}

func (s *Service) evaluateManualQuickFulfill(snapshot *supplypoolcontract.ManualQuickFulfillOrder) (*manualQuickFulfillEvaluation, string, error) {
	if snapshot == nil {
		return nil, "order_not_found", nil
	}
	if snapshot.MultiChild {
		return nil, "multi_child", nil
	}
	if snapshot.HasFulfillment {
		return nil, "already_delivered", nil
	}
	if snapshot.Status != "paid" && snapshot.Status != "fulfilling" {
		return nil, "status_invalid", nil
	}
	if len(snapshot.Items) != 1 {
		return nil, "multi_item", nil
	}
	item := snapshot.Items[0]
	if item.FulfillmentType != "manual" || item.ProductID == 0 || item.SKUID == 0 || item.Quantity <= 0 {
		return nil, "not_manual", nil
	}
	cfg, err := s.repo.GetManualDeliverySKUConfig(item.SKUID)
	if err != nil {
		return nil, "", err
	}
	if cfg == nil || !cfg.Enabled {
		return nil, "sku_not_configured", nil
	}
	normalized := *cfg
	if err := supplypooldomain.NormalizeManualDeliveryConfig(&normalized); err != nil {
		return nil, "config_invalid", nil
	}
	known, err := s.listKnownManualDeliveryPrefixes()
	if err != nil {
		return nil, "", err
	}
	return &manualQuickFulfillEvaluation{item: &item, cfg: &normalized, known: known}, "", nil
}

func (s *Service) listKnownManualDeliveryPrefixes() ([]string, error) {
	rows, err := s.repo.ListManualDeliverySKUConfigs()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(rows))
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		prefix, err := supplypooldomain.NormalizeManualDeliveryPrefix(row.Prefix)
		if err != nil {
			continue
		}
		if _, ok := seen[prefix]; ok {
			continue
		}
		seen[prefix] = struct{}{}
		out = append(out, prefix)
	}
	sort.Strings(out)
	return out, nil
}
