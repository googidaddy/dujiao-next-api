package upstreamwiring

import (
	"errors"
	"fmt"
	"time"

	paymentapp "github.com/dujiao-next/internal/modules/payment/application"

	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/constants"
	productapplication "github.com/dujiao-next/internal/modules/catalog/product/application"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	"github.com/dujiao-next/internal/modules/catalog/product/manualform"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	upstreamtransport "github.com/dujiao-next/internal/modules/upstreamapi/transport/http"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// NewHandler connects application services to the upstream HTTP
// transport without leaking concrete implementations into transport.
func NewHandler(c *container.Container) *upstreamtransport.Handler {
	return upstreamtransport.New(upstreamtransport.Dependencies{
		Categories:        c.CategoryRepo,
		Products:          productServiceAdapter{products: c.ProductReadService, supplyPool: c.SupplyPoolService},
		Users:             c.UserStore,
		ProductRepository: c.ProductRepo,
		SKUs:              c.ProductSKURepo,
		ProductMappings:   c.ProductMappingRepo,
		SKUMappings:       c.SKUMappingRepo,
		MemberLevels:      c.MemberLevelService,
		Settings:          c.SettingService,
		Wallet:            c.WalletService,
		Orders:            orderServiceAdapter{orders: c.OrderService},
		Payments:          paymentServiceAdapter{payments: c.PaymentService},
		Procurements:      c.ProcurementOrderService,
		DownstreamRefs:    c.DownstreamOrderRefRepo,
		Connections:       c.SiteConnectionRepo,
		ConnectionSecrets: c.SiteConnectionService,
		SupplyPool:        c.SupplyPoolService,
		PoolCallbacks:     c.SupplyPoolService,
	})
}

type productServiceAdapter struct {
	products   *productapplication.Service
	supplyPool supplypoolcontract.StockOverlayProvider
}

func (a productServiceAdapter) ListForUpstreamSync(updatedAfter *time.Time, includeInactive bool, page, pageSize int, categoryID uint) ([]productdomain.Product, int64, error) {
	return a.products.ListForUpstreamSync(updatedAfter, includeInactive, page, pageSize, categoryID)
}

func (a productServiceAdapter) ListInternalAutoWarehouse(includeInactive bool, page, pageSize int) ([]productdomain.Product, int64, error) {
	var isActive *bool
	if !includeInactive {
		t := true
		isActive = &t
	}
	var pooledByProd map[uint]map[uint]interface{}
	if a.supplyPool != nil {
		if m, err := a.supplyPool.ListActivePooledSKUsByProductIDs(nil); err == nil && len(m) > 0 {
			pooledByProd = make(map[uint]map[uint]interface{}, len(m))
			for pid, skus := range m {
				if len(skus) > 0 {
					pooledByProd[pid] = make(map[uint]interface{}, len(skus))
					for sid := range skus {
						pooledByProd[pid][sid] = struct{}{}
					}
				}
			}
		}
	}
	if len(pooledByProd) == 0 {
		return a.products.ListAdmin("", "", constants.FulfillmentTypeAuto, "", nil, isActive, 0, page, pageSize)
	}

	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	const scanPageSize = 200
	var matched []productdomain.Product
	for scanPage := 1; scanPage <= 25; scanPage++ {
		batch, total, err := a.products.ListAdmin("", "", "", "", nil, isActive, 0, scanPage, scanPageSize)
		if err != nil {
			return nil, 0, err
		}
		for _, p := range batch {
			if p.FulfillmentType == constants.FulfillmentTypeAuto || len(pooledByProd[p.ID]) > 0 {
				matched = append(matched, p)
			}
		}
		if len(batch) == 0 || int64(scanPage*scanPageSize) >= total {
			break
		}
	}
	totalMatched := int64(len(matched))
	start := (page - 1) * pageSize
	if start >= len(matched) {
		return []productdomain.Product{}, totalMatched, nil
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return matched[start:end], totalMatched, nil
}

func (a productServiceAdapter) ApplyAutoStockCounts(products []productdomain.Product) error {
	return a.products.ApplyAutoStockCounts(products)
}

func (a productServiceAdapter) GetAdminByID(id string) (*productdomain.Product, error) {
	product, err := a.products.GetAdminByID(id)
	if errors.Is(err, productcontract.ErrNotFound) {
		return nil, fmt.Errorf("%w: %v", upstreamtransport.ErrProductNotFound, err)
	}
	return product, err
}

type orderServiceAdapter struct {
	orders *orderapp.OrderService
}

func (a orderServiceAdapter) CreateOrder(input upstreamtransport.CreateOrderInput) (*orderdomain.Order, error) {
	items := make([]orderapp.CreateOrderItem, 0, len(input.Items))
	for _, item := range input.Items {
		items = append(items, orderapp.CreateOrderItem{
			ProductID: item.ProductID, SKUID: item.SKUID, Quantity: item.Quantity, FulfillmentType: item.FulfillmentType,
		})
	}
	order, err := a.orders.CreateOrder(orderapp.CreateOrderInput{
		UserID: input.UserID, ApiCredentialID: input.ApiCredentialID, IsUpstreamAPIOrder: input.IsUpstreamAPIOrder,
		Items: items, ClientIP: input.ClientIP,
		ManualFormData: input.ManualFormData, SkipRiskControl: input.SkipRiskControl,
	})
	return order, mapOrderError(err)
}

func (a orderServiceAdapter) GetOrderByUser(orderID, userID uint) (*orderdomain.Order, error) {
	order, err := a.orders.GetOrderByUser(orderID, userID)
	return order, mapOrderError(err)
}

func (a orderServiceAdapter) CancelOrder(orderID, userID uint) (*orderdomain.Order, error) {
	order, err := a.orders.CancelOrder(orderID, userID)
	return order, mapOrderError(err)
}

func (a orderServiceAdapter) BuildLocalRefundRecordsForOrder(order *orderdomain.Order) ([]jsonmap.JSON, error) {
	return a.orders.BuildLocalRefundRecordsForOrder(order)
}

type paymentServiceAdapter struct {
	payments *paymentapp.PaymentService
}

func (a paymentServiceAdapter) CreatePayment(input upstreamtransport.CreatePaymentInput) (*upstreamtransport.CreatePaymentResult, error) {
	result, err := a.payments.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID: input.OrderID, UseBalance: input.UseBalance, ClientIP: input.ClientIP,
	})
	if err != nil || result == nil {
		return nil, err
	}
	return &upstreamtransport.CreatePaymentResult{OrderPaid: result.OrderPaid}, nil
}

func mapOrderError(err error) error {
	if err == nil {
		return nil
	}
	for _, mapping := range []struct {
		sources []error
		target  error
	}{
		{[]error{orderapp.ErrOrderNotFound}, upstreamtransport.ErrOrderNotFound},
		{[]error{orderapp.ErrOrderCancelNotAllowed}, upstreamtransport.ErrOrderCancelNotAllowed},
		{[]error{walletcontract.ErrInsufficientBalance}, upstreamtransport.ErrWalletInsufficient},
		{[]error{orderapp.ErrCardSecretInsufficient, orderapp.ErrManualStockInsufficient, supplypoolcontract.ErrStockInsufficient}, upstreamtransport.ErrStockInsufficient},
		{[]error{orderapp.ErrProductNotAvailable, productcontract.ErrNotFound}, upstreamtransport.ErrProductUnavailable},
		{[]error{orderapp.ErrProductSKUInvalid, orderapp.ErrProductSKURequired}, upstreamtransport.ErrSKUUnavailable},
		{[]error{orderapp.ErrInvalidOrderItem}, upstreamtransport.ErrInvalidOrderItem},
		{[]error{manualform.ErrRequiredMissing, manualform.ErrFieldInvalid, manualform.ErrTypeInvalid, manualform.ErrOptionInvalid}, upstreamtransport.ErrManualFormInvalid},
	} {
		for _, source := range mapping.sources {
			if errors.Is(err, source) {
				return fmt.Errorf("%w: %v", mapping.target, err)
			}
		}
	}
	return err
}
