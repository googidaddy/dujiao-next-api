package upstream

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/shopspring/decimal"
)

func TestComputeOGPEffectiveExchangeRateAndWrapCardCode(t *testing.T) {
	buyRate := decimal.RequireFromString("7.26")
	rate := ComputeOGPEffectiveExchangeRate(buyRate)
	// 7.26 / 6.66 = 1.090090
	if rate.StringFixed(6) != "1.090090" {
		t.Fatalf("unexpected effective exchange rate: got %s", rate.StringFixed(6))
	}

	if got := WrapOGPCardCode("A1B2C3D4"); got != "OB-A1B2C3D4" {
		t.Fatalf("expected OB-A1B2C3D4, got %s", got)
	}
	if got := WrapOGPCardCode("OB-A1B2C3D4"); got != "OB-A1B2C3D4" {
		t.Fatalf("expected idempotent OB-A1B2C3D4, got %s", got)
	}
	if got := WrapOGPCardCode("GS30-AAAA-BBBB-CCCC-DDDD-11"); got != "OBG20X-GS30-AAAA-BBBB-CCCC-DDDD-11" {
		t.Fatalf("expected OBG20X-GS30-..., got %s", got)
	}
	if got := WrapOGPCardCode("ZS-998877"); got != "ZS-998877" {
		t.Fatalf("expected ZS- prefix preserved, got %s", got)
	}
}

func TestOGPAdapterLockoutCircuitBreakerAndOrderDelivery(t *testing.T) {
	restore := SetRequestPacing(0, 0)
	defer restore()

	var capturedIdemKey string
	var capturedAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/user/balance":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"data": map[string]interface{}{
					"balance":  "1280.50",
					"currency": "CNY",
				},
			})
		case "/api/v1/products":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"items": []map[string]interface{}{
					{
						"id":    101,
						"name":  "Gemini Advanced 1M",
						"price": "58.00",
						"stock": 12,
					},
					{
						"id":    102,
						"name":  "Maintenance Locked SKU",
						"price": "99999.00",
						"stock": 500,
					},
				},
			})
		case "/api/v1/orders":
			capturedIdemKey = r.Header.Get("Idempotency-Key")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"data": map[string]interface{}{
					"order_id": 9001,
					"order_no": "OGP-ORD-9001",
					"status":   "completed",
					"amount":   "116.00",
					"cards":    []string{"RAWKEY111", "OB-READY222"},
				},
			})
		case "/api/v1/orders/9001":
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"data": map[string]interface{}{
					"order_id": 9001,
					"order_no": "OGP-ORD-9001",
					"status":   "completed",
					"amount":   "116.00",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter, err := NewAdapter(&siteconnectiondomain.Connection{
		BaseURL:   srv.URL,
		ApiKey:    "ogp_****9999",
		ApiSecret: "test_bearer_token_9999",
		Protocol:  constants.ConnectionProtocolOGP,
	}, t.TempDir())
	if err != nil {
		t.Fatalf("NewAdapter(ogp) error: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pingRes, err := adapter.Ping(ctx)
	if err != nil {
		t.Fatalf("Ping error: %v", err)
	}
	if capturedAuth != "Bearer test_bearer_token_9999" || pingRes.Balance != "1280.50" {
		t.Fatalf("unexpected ping auth=%q balance=%q", capturedAuth, pingRes.Balance)
	}

	prods, err := adapter.ListProducts(ctx, ListProductsOpts{Page: 1, PageSize: 50, IncludeInactive: true})
	if err != nil || len(prods.Items) != 2 {
		t.Fatalf("ListProducts error=%v len=%d", err, len(prods.Items))
	}
	if !prods.Items[0].IsActive || prods.Items[0].SKUs[0].StockQuantity != 12 {
		t.Fatalf("expected item 101 active with stock 12, got %+v", prods.Items[0])
	}
	if prods.Items[1].IsActive || prods.Items[1].SKUs[0].IsActive || prods.Items[1].SKUs[0].StockQuantity != 0 {
		t.Fatalf("expected lockout price 99999 item 102 circuit-broken inactive with 0 stock, got %+v", prods.Items[1])
	}

	ordResp, err := adapter.CreateOrder(ctx, CreateUpstreamOrderReq{
		SKUID:             101,
		Quantity:          2,
		DownstreamOrderNo: "DJ-DOWN-001",
	})
	if err != nil || !ordResp.OK || ordResp.OrderID != 9001 {
		t.Fatalf("CreateOrder error=%v resp=%+v", err, ordResp)
	}
	if capturedIdemKey != "DJ-DOWN-001" {
		t.Fatalf("expected Idempotency-Key DJ-DOWN-001, got %q", capturedIdemKey)
	}

	detail, err := adapter.GetOrder(ctx, 9001)
	if err != nil || detail.Fulfillment == nil {
		t.Fatalf("GetOrder error=%v detail=%+v", err, detail)
	}
	if detail.Fulfillment.Payload != "OB-RAWKEY111\nOB-READY222" {
		t.Fatalf("expected OB-wrapped payload, got %q", detail.Fulfillment.Payload)
	}
}
