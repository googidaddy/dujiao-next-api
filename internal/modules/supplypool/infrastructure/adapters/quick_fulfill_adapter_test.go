package adapters

import (
	"errors"
	"testing"

	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
)

type fakeQuickOrderReader struct {
	order *orderdomain.Order
}

func (f *fakeQuickOrderReader) GetByID(id uint) (*orderdomain.Order, error) {
	if f.order == nil || f.order.ID != id {
		return nil, nil
	}
	return f.order, nil
}

type fakeQuickCreator struct {
	calls int
	input fulfillmentapp.CreateManualInput
	err   error
}

func (f *fakeQuickCreator) CreateManual(input fulfillmentapp.CreateManualInput) (*fulfillmentdomain.Fulfillment, error) {
	f.calls++
	f.input = input
	if f.err != nil {
		return nil, f.err
	}
	return &fulfillmentdomain.Fulfillment{OrderID: input.OrderID}, nil
}

func TestQuickFulfillAdapterResolvesParentLeafAndMapsErrors(t *testing.T) {
	parentID := uint(10)
	childID := uint(11)
	parent := &orderdomain.Order{
		ID:      parentID,
		OrderNo: "DJ-PARENT",
		Status:  "paid",
		Children: []orderdomain.Order{
			{
				ID:       childID,
				OrderNo:  "DJ-PARENT-01",
				ParentID: &parentID,
				Status:   "paid",
				Items: []orderdomain.OrderItem{
					{ProductID: 28, SKUID: 115, Quantity: 2, FulfillmentType: "manual"},
				},
			},
		},
	}
	reader := &fakeQuickOrderReader{order: parent}
	creator := &fakeQuickCreator{}
	adapter := NewQuickFulfillAdapter(reader, creator)

	snap, err := adapter.GetManualQuickFulfillOrder(10)
	if err != nil {
		t.Fatalf("GetManualQuickFulfillOrder: %v", err)
	}
	if snap == nil || snap.OrderID != childID || snap.OrderNo != "DJ-PARENT-01" || snap.MultiChild {
		t.Fatalf("unexpected snapshot: %#v", snap)
	}
	if len(snap.Items) != 1 || snap.Items[0].SKUID != 115 || snap.Items[0].Quantity != 2 {
		t.Fatalf("unexpected items: %#v", snap.Items)
	}

	// 多子订单父单不可快捷发货
	parent.Children = append(parent.Children, orderdomain.Order{ID: 12, OrderNo: "DJ-PARENT-02", ParentID: &parentID, Status: "paid"})
	snap, err = adapter.GetManualQuickFulfillOrder(10)
	if err != nil {
		t.Fatalf("GetManualQuickFulfillOrder multi: %v", err)
	}
	if snap == nil || !snap.MultiChild {
		t.Fatalf("expected MultiChild snapshot, got %#v", snap)
	}

	// 错误映射
	if err := adapter.CreateManualQuickFulfillment(childID, 7, "payload"); err != nil {
		t.Fatalf("CreateManualQuickFulfillment: %v", err)
	}
	if creator.calls != 1 || creator.input.OrderID != childID || creator.input.AdminID != 7 || creator.input.Payload != "payload" {
		t.Fatalf("unexpected creator call: %#v", creator.input)
	}
	cases := []struct {
		src  error
		want error
	}{
		{fulfillmentapp.ErrFulfillmentExists, supplypoolcontract.ErrManualQuickFulfillAlreadyDone},
		{fulfillmentapp.ErrOrderStatusInvalid, supplypoolcontract.ErrManualQuickFulfillStatusInvalid},
		{fulfillmentapp.ErrFulfillmentInvalid, supplypoolcontract.ErrManualQuickFulfillInvalid},
		{fulfillmentapp.ErrOrderNotFound, supplypoolcontract.ErrManualQuickFulfillNotFound},
	}
	for _, tc := range cases {
		creator.err = tc.src
		if err := adapter.CreateManualQuickFulfillment(childID, 7, "payload"); !errors.Is(err, tc.want) {
			t.Fatalf("source %v: got %v want %v", tc.src, err, tc.want)
		}
	}
}
