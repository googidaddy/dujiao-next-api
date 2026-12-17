package application

import (
	"errors"
	"testing"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/modules/supplypool/infrastructure/gormstore"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type fakeQuickFulfillBridge struct {
	order       *supplypoolcontract.ManualQuickFulfillOrder
	getErr      error
	createErr   error
	calls       int
	lastOrderID uint
	lastAdminID uint
	lastPayload string
}

func (f *fakeQuickFulfillBridge) GetManualQuickFulfillOrder(orderID uint) (*supplypoolcontract.ManualQuickFulfillOrder, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.order == nil || (orderID != 0 && f.order.OrderID != orderID) {
		return nil, nil
	}
	return f.order, nil
}

func (f *fakeQuickFulfillBridge) CreateManualQuickFulfillment(orderID, adminID uint, payload string) error {
	f.calls++
	f.lastOrderID = orderID
	f.lastAdminID = adminID
	f.lastPayload = payload
	return f.createErr
}

func setupQuickFulfillTest(t *testing.T) (*Service, *fakeQuickFulfillBridge) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:quickfulfill?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&supplypooldomain.ManualDeliverySKUConfig{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	repo := gormstore.New(db)
	if err := repo.UpsertManualDeliverySKUConfig(&supplypooldomain.ManualDeliverySKUConfig{
		ProductID:   28,
		SKUID:       115,
		Enabled:     true,
		Prefix:      "MMC",
		RechargeURL: supplypooldomain.DefaultManualDeliveryRechargeURL,
	}); err != nil {
		t.Fatalf("seed sku 115: %v", err)
	}
	if err := repo.UpsertManualDeliverySKUConfig(&supplypooldomain.ManualDeliverySKUConfig{
		ProductID:   61,
		SKUID:       364,
		Enabled:     true,
		Prefix:      "MM5X",
		RechargeURL: supplypooldomain.DefaultManualDeliveryRechargeURL,
	}); err != nil {
		t.Fatalf("seed sku 364: %v", err)
	}
	bridge := &fakeQuickFulfillBridge{}
	svc := NewService(Options{Repository: repo, QuickFulfill: bridge})
	return svc, bridge
}

func quickOrderSnapshot(skuID uint, qty int) *supplypoolcontract.ManualQuickFulfillOrder {
	return &supplypoolcontract.ManualQuickFulfillOrder{
		OrderID: 9001,
		OrderNo: "DJ202612170001-01",
		Status:  "paid",
		Items: []supplypoolcontract.ManualQuickFulfillItem{
			{ProductID: 28, SKUID: skuID, Quantity: qty, FulfillmentType: "manual"},
		},
	}
}

func TestManualQuickFulfillConfigAndDelivery(t *testing.T) {
	svc, bridge := setupQuickFulfillTest(t)
	bridge.order = quickOrderSnapshot(115, 2)

	view, err := svc.GetManualQuickFulfillConfig(9001)
	if err != nil {
		t.Fatalf("GetManualQuickFulfillConfig: %v", err)
	}
	if !view.Eligible || view.Config == nil || view.Config.Prefix != "MMC" || view.Quantity != 2 {
		t.Fatalf("unexpected config view: %#v", view)
	}
	if view.Config.RechargeURL != supplypooldomain.DefaultManualDeliveryRechargeURL {
		t.Fatalf("unexpected recharge url: %q", view.Config.RechargeURL)
	}

	res, err := svc.QuickDeliverManualOrder(9001, 7, 115, "AAAA-1111\nBBBB-2222")
	if err != nil {
		t.Fatalf("QuickDeliverManualOrder: %v", err)
	}
	if !res.Delivered || res.Quantity != 2 || res.Prefix != "MMC" || res.OrderID != 9001 {
		t.Fatalf("unexpected result: %#v", res)
	}
	if bridge.calls != 1 || bridge.lastAdminID != 7 || bridge.lastOrderID != 9001 {
		t.Fatalf("unexpected bridge call: %#v", bridge)
	}
	wantPayload := "卡密：MMC-AAAA-1111\n充值网站：https://gptplus.185101.xyz\n\n卡密：MMC-BBBB-2222\n充值网站：https://gptplus.185101.xyz"
	if bridge.lastPayload != wantPayload {
		t.Fatalf("unexpected payload: %q", bridge.lastPayload)
	}
}

func TestManualQuickFulfillRejectsMismatchAndIneligible(t *testing.T) {
	svc, bridge := setupQuickFulfillTest(t)
	bridge.order = quickOrderSnapshot(115, 1)

	// SKU 不匹配
	if _, err := svc.QuickDeliverManualOrder(9001, 7, 364, "AAAA-1111"); !errors.Is(err, supplypoolcontract.ErrManualQuickFulfillSKUMismatch) {
		t.Fatalf("expected sku mismatch, got %v", err)
	}
	// 前缀错配（已配置的其他 SKU 前缀）
	if _, err := svc.QuickDeliverManualOrder(9001, 7, 115, "MM5X-AAAA-1111"); !errors.Is(err, supplypoolcontract.ErrManualQuickFulfillPrefixMismatch) {
		t.Fatalf("expected prefix mismatch, got %v", err)
	}
	// 数量不匹配
	if _, err := svc.QuickDeliverManualOrder(9001, 7, 115, "AAAA-1111\nBBBB-2222"); !errors.Is(err, supplypoolcontract.ErrManualQuickFulfillQtyMismatch) {
		t.Fatalf("expected quantity mismatch, got %v", err)
	}
	// 已交付
	bridge.order.HasFulfillment = true
	view, err := svc.GetManualQuickFulfillConfig(9001)
	if err != nil {
		t.Fatalf("config already fulfilled: %v", err)
	}
	if view.Eligible || view.Reason != "already_delivered" {
		t.Fatalf("expected already_delivered ineligible, got %#v", view)
	}
	if _, err := svc.QuickDeliverManualOrder(9001, 7, 115, "AAAA-1111"); !errors.Is(err, supplypoolcontract.ErrManualQuickFulfillAlreadyDone) {
		t.Fatalf("expected already done, got %v", err)
	}
	// 未配置 SKU
	bridge.order = quickOrderSnapshot(9999, 1)
	view, err = svc.GetManualQuickFulfillConfig(9001)
	if err != nil {
		t.Fatalf("config unconfigured sku: %v", err)
	}
	if view.Eligible || view.Reason != "sku_not_configured" {
		t.Fatalf("expected sku_not_configured, got %#v", view)
	}
	// 多子订单父单不可用
	bridge.order = &supplypoolcontract.ManualQuickFulfillOrder{OrderID: 9001, OrderNo: "DJ-MULTI", Status: "paid", MultiChild: true}
	view, err = svc.GetManualQuickFulfillConfig(9001)
	if err != nil {
		t.Fatalf("config multi child: %v", err)
	}
	if view.Eligible || view.Reason != "multi_child" {
		t.Fatalf("expected multi_child, got %#v", view)
	}
	if bridge.calls != 0 {
		t.Fatalf("expected no fulfillment writes on rejected inputs, got %d", bridge.calls)
	}
}
