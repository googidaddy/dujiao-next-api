package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

const (
	// OGPLockoutPriceThreshold 上游维护锁单占位天价熔断阈值（如 88888 / 99999 自动判为下架缺货）
	OGPLockoutPriceThreshold = 50000
	// OGPDefaultTopupConversionRate 充值折算基准汇率（6.66 RMB = 1 USDT）
	OGPDefaultTopupConversionRate = "6.66"
)

// ComputeOGPEffectiveExchangeRate 计算实际购 U 汇率折算系数：ExchangeRate = R_buy / 6.66。
func ComputeOGPEffectiveExchangeRate(usdtBuyRate decimal.Decimal) decimal.Decimal {
	base, _ := decimal.NewFromString(OGPDefaultTopupConversionRate)
	if usdtBuyRate.LessThanOrEqual(decimal.Zero) || base.LessThanOrEqual(decimal.Zero) {
		return decimal.NewFromInt(1)
	}
	return usdtBuyRate.Div(base).Round(6)
}

// WrapOGPCardCode 幂等封装裸卡密为 brecharge 标准 OB-* / OBG*-* 前缀（已带标准前缀的原样保留）。
func WrapOGPCardCode(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	upper := strings.ToUpper(trimmed)
	for _, prefix := range []string{
		"OB-", "OBY-", "OB5X-", "OB20X-", "OB50X-",
		"OBG-", "OBG5X-", "OBG20X-",
		"ZS-", "ZSG-", "ZS100-", "ZS200-", "ZS500-", "ZSC10-", "ZSC20-", "ZSC40-",
		"ZG1-", "ZG2-", "ZG3-", "ZG4-", "ZG5-", "ZG6-", "ZG7-", "ZG8-",
		"HTTP://", "HTTPS://",
	} {
		if strings.HasPrefix(upper, prefix) {
			return trimmed
		}
	}
	if strings.HasPrefix(upper, "GS30-") || strings.HasPrefix(upper, "GE20X-") {
		return "OBG20X-" + trimmed
	}
	if strings.HasPrefix(upper, "GE5X-") {
		return "OBG5X-" + trimmed
	}
	if strings.HasPrefix(upper, "GEPRO-") || strings.HasPrefix(upper, "GEPR-") {
		return "OBG-" + trimmed
	}
	return "OB-" + trimmed
}

type ogpSyncCacheEntry struct {
	payload   string
	expiresAt time.Time
}

// OGPAdapter OGP Bearer 协议上游适配器（预埋，生产环境默认不启用自动路由）。
type OGPAdapter struct {
	baseURL    string
	apiKey     string
	bearer     string
	uploadsDir string
	client     *http.Client

	cacheMu   sync.Mutex
	syncCards map[uint]ogpSyncCacheEntry
}

func NewOGPAdapter(conn *siteconnectiondomain.Connection, uploadsDir string) *OGPAdapter {
	token := strings.TrimSpace(conn.ApiSecret)
	if token == "" {
		token = strings.TrimSpace(conn.ApiKey)
	}
	return &OGPAdapter{
		baseURL:    strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/"),
		apiKey:     strings.TrimSpace(conn.ApiKey),
		bearer:     token,
		uploadsDir: uploadsDir,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		syncCards: make(map[uint]ogpSyncCacheEntry),
	}
}

func (a *OGPAdapter) Ping(ctx context.Context) (*PingResult, error) {
	var raw map[string]interface{}
	if err := a.doRequest(ctx, http.MethodGet, "/api/v1/user/balance", nil, nil, &raw); err != nil {
		return nil, err
	}
	dataMap := unwrapOGPDataMap(raw)
	balance := stringifyOGPField(dataMap["balance"])
	if balance == "" {
		balance = "0.00"
	}
	currency := stringifyOGPField(dataMap["currency"])
	if currency == "" {
		currency = "CNY"
	}
	siteName := stringifyOGPField(dataMap["site_name"])
	if siteName == "" {
		siteName = "OGP Gateway"
	}
	return &PingResult{
		SiteName:        siteName,
		ProtocolVersion: "ogp-v1",
		Balance:         balance,
		Currency:        currency,
	}, nil
}

func (a *OGPAdapter) ListCategories(ctx context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{
		Supported:  false,
		Categories: []UpstreamCategory{},
	}, nil
}

type ogpRawProduct struct {
	ID          uint        `json:"id"`
	Name        string      `json:"name"`
	Title       interface{} `json:"title"`
	Description string      `json:"description"`
	Price       interface{} `json:"price"`
	PriceAmount interface{} `json:"price_amount"`
	Currency    string      `json:"currency"`
	Stock       *int        `json:"stock"`
	StockCount  *int        `json:"stock_quantity"`
	IsActive    *bool       `json:"is_active"`
	Status      string      `json:"status"`
	SKUs        []struct {
		ID       uint        `json:"id"`
		SKUCode  string      `json:"sku_code"`
		Name     string      `json:"name"`
		Price    interface{} `json:"price"`
		Stock    *int        `json:"stock"`
		IsActive *bool       `json:"is_active"`
	} `json:"skus"`
}

func (a *OGPAdapter) ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error) {
	page := opts.Page
	if page <= 0 {
		page = 1
	}
	pageSize := opts.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}
	path := fmt.Sprintf("/api/v1/products?page=%d&page_size=%d", page, pageSize)

	var raw interface{}
	if err := a.doRequest(ctx, http.MethodGet, path, nil, nil, &raw); err != nil {
		return nil, err
	}

	rawItems, total := extractOGPProductArray(raw)
	products := make([]UpstreamProduct, 0, len(rawItems))
	for _, item := range rawItems {
		mapped := mapOGPProduct(item)
		if !opts.IncludeInactive && !mapped.IsActive {
			continue
		}
		products = append(products, mapped)
	}
	if total < len(products) {
		total = len(products)
	}
	return &ProductListResult{
		Total:            total,
		Items:            products,
		Page:             page,
		PageSize:         pageSize,
		IncludesInactive: true,
	}, nil
}

func (a *OGPAdapter) GetProduct(ctx context.Context, productID uint) (*UpstreamProduct, error) {
	path := fmt.Sprintf("/api/v1/products/%d", productID)
	var raw map[string]interface{}
	err := a.doRequest(ctx, http.MethodGet, path, nil, nil, &raw)
	if err != nil {
		var ue *upstreamHTTPError
		if errors.As(err, &ue) && ue.Status == http.StatusNotFound {
			// 回退从列表中检索
			list, listErr := a.ListProducts(ctx, ListProductsOpts{Page: 1, PageSize: 200, IncludeInactive: true})
			if listErr == nil && list != nil {
				for i := range list.Items {
					if list.Items[i].ID == productID {
						return &list.Items[i], nil
					}
				}
			}
			return nil, ErrUpstreamProductDeleted
		}
		return nil, err
	}
	dataMap := unwrapOGPDataMap(raw)
	buf, _ := json.Marshal(dataMap)
	var item ogpRawProduct
	if uErr := json.Unmarshal(buf, &item); uErr != nil || item.ID == 0 {
		return nil, ErrUpstreamProductDeleted
	}
	mapped := mapOGPProduct(item)
	return &mapped, nil
}

func (a *OGPAdapter) CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	headers := map[string]string{}
	if strings.TrimSpace(req.DownstreamOrderNo) != "" {
		headers["Idempotency-Key"] = strings.TrimSpace(req.DownstreamOrderNo)
	}
	payload := map[string]interface{}{
		"product_id":        req.SKUID,
		"sku_id":            req.SKUID,
		"quantity":          req.Quantity,
		"external_order_no": req.DownstreamOrderNo,
	}
	if len(req.ManualFormData) > 0 {
		payload["manual_form_data"] = req.ManualFormData
	}

	var raw map[string]interface{}
	if err := a.doRequest(ctx, http.MethodPost, "/api/v1/orders", payload, headers, &raw); err != nil {
		var ue *upstreamHTTPError
		if errors.As(err, &ue) {
			return &CreateUpstreamOrderResp{
				OK:           false,
				ErrorCode:    ue.Code,
				ErrorMessage: ue.Message,
			}, nil
		}
		return nil, err
	}

	dataMap := unwrapOGPDataMap(raw)
	orderID := parseOGPUint(dataMap["order_id"])
	if orderID == 0 {
		orderID = parseOGPUint(dataMap["id"])
	}
	orderNo := stringifyOGPField(dataMap["order_no"])
	status := normalizeOGPOrderStatus(stringifyOGPField(dataMap["status"]))
	amount := stringifyOGPField(dataMap["amount"])
	if amount == "" {
		amount = stringifyOGPField(dataMap["total_amount"])
	}
	currency := stringifyOGPField(dataMap["currency"])
	if currency == "" {
		currency = "CNY"
	}

	// 若创建响应已同步返回卡密，暂存以供紧随其后的 GetOrder 读取并封装 OB* 前缀
	if cards := extractAndWrapOGPCards(dataMap); cards != "" && orderID > 0 {
		a.cacheSyncCards(orderID, cards)
		if status == "" || status == "pending" {
			status = constants.OrderStatusDelivered
		}
	}

	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderID:  orderID,
		OrderNo:  orderNo,
		Status:   status,
		Amount:   amount,
		Currency: currency,
	}, nil
}

func (a *OGPAdapter) GetOrder(ctx context.Context, orderID uint) (*UpstreamOrderDetail, error) {
	path := fmt.Sprintf("/api/v1/orders/%d", orderID)
	var raw map[string]interface{}
	if err := a.doRequest(ctx, http.MethodGet, path, nil, nil, &raw); err != nil {
		return nil, err
	}
	dataMap := unwrapOGPDataMap(raw)
	resolvedID := parseOGPUint(dataMap["order_id"])
	if resolvedID == 0 {
		resolvedID = parseOGPUint(dataMap["id"])
	}
	if resolvedID == 0 {
		resolvedID = orderID
	}
	orderNo := stringifyOGPField(dataMap["order_no"])
	status := normalizeOGPOrderStatus(stringifyOGPField(dataMap["status"]))
	amount := stringifyOGPField(dataMap["amount"])
	if amount == "" {
		amount = stringifyOGPField(dataMap["total_amount"])
	}
	currency := stringifyOGPField(dataMap["currency"])
	if currency == "" {
		currency = "CNY"
	}

	cardsPayload := extractAndWrapOGPCards(dataMap)
	if cardsPayload == "" {
		cardsPayload = a.popCachedSyncCards(resolvedID)
	}

	detail := &UpstreamOrderDetail{
		OrderID:  resolvedID,
		OrderNo:  orderNo,
		Status:   status,
		Amount:   amount,
		Currency: currency,
	}
	if cardsPayload != "" {
		now := time.Now().UTC()
		detail.Fulfillment = &UpstreamFulfillment{
			Type:        constants.FulfillmentTypeAuto,
			Status:      constants.FulfillmentStatusDelivered,
			Payload:     cardsPayload,
			DeliveredAt: &now,
		}
		if detail.Status == "" || detail.Status == constants.OrderStatusPaid || detail.Status == "processing" {
			detail.Status = constants.OrderStatusDelivered
		}
	}
	return detail, nil
}

func (a *OGPAdapter) CancelOrder(ctx context.Context, orderID uint) error {
	path := fmt.Sprintf("/api/v1/orders/%d/cancel", orderID)
	err := a.doRequest(ctx, http.MethodPost, path, map[string]interface{}{}, nil, nil)
	if err != nil {
		var ue *upstreamHTTPError
		if errors.As(err, &ue) && (ue.Status == http.StatusBadRequest || ue.Status == http.StatusConflict || ue.Status == http.StatusMethodNotAllowed) {
			return ErrUpstreamCancelNotAllowed
		}
		return err
	}
	return nil
}

func (a *OGPAdapter) DownloadImage(ctx context.Context, imageURL string) (string, error) {
	dn := &DujiaoNextAdapter{
		baseURL:    a.baseURL,
		uploadsDir: a.uploadsDir,
		client:     a.client,
	}
	return dn.DownloadImage(ctx, imageURL)
}

func (a *OGPAdapter) cacheSyncCards(orderID uint, payload string) {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	now := time.Now()
	for k, v := range a.syncCards {
		if now.After(v.expiresAt) {
			delete(a.syncCards, k)
		}
	}
	a.syncCards[orderID] = ogpSyncCacheEntry{
		payload:   payload,
		expiresAt: now.Add(15 * time.Minute),
	}
}

func (a *OGPAdapter) popCachedSyncCards(orderID uint) string {
	a.cacheMu.Lock()
	defer a.cacheMu.Unlock()
	entry, ok := a.syncCards[orderID]
	if !ok {
		return ""
	}
	delete(a.syncCards, orderID)
	if time.Now().After(entry.expiresAt) {
		return ""
	}
	return entry.payload
}

func (a *OGPAdapter) doRequest(
	ctx context.Context,
	method, path string,
	body interface{},
	extraHeaders map[string]string,
	result interface{},
) error {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal ogp request: %w", err)
		}
	}

	pacer := pacerFor(a.baseURL + "|ogp|" + a.apiKey)
	for attempt := 1; ; attempt++ {
		if err := pacer.wait(ctx); err != nil {
			return err
		}

		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, reader)
		if err != nil {
			return fmt.Errorf("create ogp request: %w", err)
		}
		if a.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+a.bearer)
		}
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for hk, hv := range extraHeaders {
			req.Header.Set(hk, hv)
		}

		resp, err := a.client.Do(req)
		if err != nil {
			return fmt.Errorf("send ogp request: %w", err)
		}
		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamAPIResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("read ogp response: %w", readErr)
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if result != nil && len(respBody) > 0 {
				if err := json.Unmarshal(respBody, result); err != nil {
					return fmt.Errorf("unmarshal ogp response: %w", err)
				}
			}
			return nil
		}

		logger.Warnw("ogp_upstream_request_error",
			"method", method, "path", path,
			"status", resp.StatusCode, "attempt", attempt)

		if attempt < maxRequestAttempts && shouldRetryUpstream(resp.StatusCode, method) {
			wait := upstreamRetryWait(resp, attempt)
			if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= wait {
				return newOGPHTTPError(resp.StatusCode, respBody)
			}
			if waitErr := sleepCtx(ctx, wait); waitErr != nil {
				return newOGPHTTPError(resp.StatusCode, respBody)
			}
			continue
		}
		return newOGPHTTPError(resp.StatusCode, respBody)
	}
}

func newOGPHTTPError(status int, respBody []byte) error {
	var parsed struct {
		Code         interface{} `json:"code"`
		ErrorCode    string      `json:"error_code"`
		Message      string      `json:"message"`
		ErrorMessage string      `json:"error_message"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	code := strings.TrimSpace(parsed.ErrorCode)
	if code == "" {
		code = stringifyOGPField(parsed.Code)
	}
	msg := strings.TrimSpace(parsed.ErrorMessage)
	if msg == "" {
		msg = strings.TrimSpace(parsed.Message)
	}
	return &upstreamHTTPError{
		Status:  status,
		Code:    code,
		Message: msg,
		Body:    string(respBody),
	}
}

func mapOGPProduct(item ogpRawProduct) UpstreamProduct {
	titleText := strings.TrimSpace(item.Name)
	if titleText == "" {
		if m, ok := item.Title.(map[string]interface{}); ok {
			for _, k := range []string{"zh-CN", "zh-TW", "en-US"} {
				if v := stringifyOGPField(m[k]); v != "" {
					titleText = v
					break
				}
			}
		} else {
			titleText = stringifyOGPField(item.Title)
		}
	}
	if titleText == "" {
		titleText = fmt.Sprintf("OGP #%d", item.ID)
	}
	titleJSON := jsonmap.JSON{
		"zh-CN": titleText,
		"zh-TW": titleText,
		"en-US": titleText,
	}

	rawPriceStr := stringifyOGPField(item.Price)
	if rawPriceStr == "" {
		rawPriceStr = stringifyOGPField(item.PriceAmount)
	}
	basePrice, _ := decimal.NewFromString(rawPriceStr)
	lockout := basePrice.GreaterThanOrEqual(decimal.NewFromInt(OGPLockoutPriceThreshold))

	active := true
	if item.IsActive != nil {
		active = *item.IsActive
	} else if s := strings.ToLower(strings.TrimSpace(item.Status)); s == "inactive" || s == "disabled" || s == "offline" {
		active = false
	}

	stockQty := -1
	if item.Stock != nil {
		stockQty = *item.Stock
	} else if item.StockCount != nil {
		stockQty = *item.StockCount
	}

	if lockout {
		active = false
		stockQty = 0
	} else if stockQty == 0 {
		// 显式 0 库存保持上架状态但标记 out_of_stock
	}

	currency := strings.TrimSpace(item.Currency)
	if currency == "" {
		currency = "CNY"
	}

	var skus []UpstreamSKU
	if len(item.SKUs) > 0 {
		for _, s := range item.SKUs {
			sp, _ := decimal.NewFromString(stringifyOGPField(s.Price))
			if sp.LessThanOrEqual(decimal.Zero) {
				sp = basePrice
			}
			skuLockout := sp.GreaterThanOrEqual(decimal.NewFromInt(OGPLockoutPriceThreshold))
			skuActive := active
			if s.IsActive != nil && !*s.IsActive {
				skuActive = false
			}
			sq := stockQty
			if s.Stock != nil {
				sq = *s.Stock
			}
			if skuLockout {
				skuActive = false
				sq = 0
			}
			stStatus := "in_stock"
			if !skuActive || sq == 0 {
				stStatus = "out_of_stock"
			}
			specName := strings.TrimSpace(s.Name)
			if specName == "" {
				specName = titleText
			}
			skuID := s.ID
			if skuID == 0 {
				skuID = item.ID
			}
			skus = append(skus, UpstreamSKU{
				ID:            skuID,
				SKUCode:       strings.TrimSpace(s.SKUCode),
				SpecValues:    jsonmap.JSON{"zh-CN": specName, "en-US": specName},
				PriceAmount:   sp.StringFixed(2),
				StockStatus:   stStatus,
				StockQuantity: sq,
				IsActive:      skuActive,
			})
		}
	} else {
		stStatus := "in_stock"
		if !active || stockQty == 0 {
			stStatus = "out_of_stock"
		}
		skus = []UpstreamSKU{
			{
				ID:            item.ID,
				SKUCode:       fmt.Sprintf("OGP-%d", item.ID),
				SpecValues:    jsonmap.JSON{"zh-CN": titleText, "en-US": titleText},
				PriceAmount:   basePrice.StringFixed(2),
				StockStatus:   stStatus,
				StockQuantity: stockQty,
				IsActive:      active,
			},
		}
	}

	anyActiveSKU := false
	for _, s := range skus {
		if s.IsActive {
			anyActiveSKU = true
			break
		}
	}
	if !anyActiveSKU {
		active = false
	}

	return UpstreamProduct{
		ID:              item.ID,
		Slug:            fmt.Sprintf("ogp-%d", item.ID),
		Title:           titleJSON,
		Description:     jsonmap.JSON{"zh-CN": item.Description},
		PriceAmount:     basePrice.StringFixed(2),
		Currency:        currency,
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        active,
		SKUs:            skus,
		UpdatedAt:       time.Now().UTC(),
	}
}

func unwrapOGPDataMap(raw map[string]interface{}) map[string]interface{} {
	if raw == nil {
		return map[string]interface{}{}
	}
	if nested, ok := raw["data"].(map[string]interface{}); ok && len(nested) > 0 {
		return nested
	}
	return raw
}

func extractOGPProductArray(raw interface{}) ([]ogpRawProduct, int) {
	var arrRaw interface{}
	total := 0
	switch v := raw.(type) {
	case []interface{}:
		arrRaw = v
		total = len(v)
	case map[string]interface{}:
		if t := parseOGPUint(v["total"]); t > 0 {
			total = int(t)
		}
		if items, ok := v["items"]; ok {
			arrRaw = items
		} else if data, ok := v["data"]; ok {
			if dm, dmOK := data.(map[string]interface{}); dmOK {
				if t := parseOGPUint(dm["total"]); t > 0 {
					total = int(t)
				}
				if innerItems, iOK := dm["items"]; iOK {
					arrRaw = innerItems
				} else if innerList, lOK := dm["products"]; lOK {
					arrRaw = innerList
				}
			} else {
				arrRaw = data
			}
		} else if list, ok := v["products"]; ok {
			arrRaw = list
		}
	}
	if arrRaw == nil {
		return nil, 0
	}
	buf, err := json.Marshal(arrRaw)
	if err != nil {
		return nil, 0
	}
	var out []ogpRawProduct
	if err := json.Unmarshal(buf, &out); err != nil {
		return nil, 0
	}
	return out, total
}

func extractAndWrapOGPCards(dataMap map[string]interface{}) string {
	var rawCodes []string
	for _, key := range []string{"cards", "card_codes", "secrets", "keys", "codes"} {
		if val, exists := dataMap[key]; exists && val != nil {
			switch tv := val.(type) {
			case []interface{}:
				for _, elem := range tv {
					if em, ok := elem.(map[string]interface{}); ok {
						for _, ck := range []string{"card", "code", "secret", "key"} {
							if s := stringifyOGPField(em[ck]); s != "" {
								rawCodes = append(rawCodes, s)
								break
							}
						}
					} else if s := stringifyOGPField(elem); s != "" {
						rawCodes = append(rawCodes, s)
					}
				}
			case string:
				for _, line := range strings.Split(tv, "\n") {
					if s := strings.TrimSpace(line); s != "" {
						rawCodes = append(rawCodes, s)
					}
				}
			}
		}
	}
	if len(rawCodes) == 0 {
		if fMap, ok := dataMap["fulfillment"].(map[string]interface{}); ok {
			if payload := stringifyOGPField(fMap["payload"]); payload != "" {
				for _, line := range strings.Split(payload, "\n") {
					if s := strings.TrimSpace(line); s != "" {
						rawCodes = append(rawCodes, s)
					}
				}
			}
		}
	}
	if len(rawCodes) == 0 {
		return ""
	}
	wrapped := make([]string, 0, len(rawCodes))
	for _, c := range rawCodes {
		if w := WrapOGPCardCode(c); w != "" {
			wrapped = append(wrapped, w)
		}
	}
	return strings.Join(wrapped, "\n")
}

func normalizeOGPOrderStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "completed", "delivered", "success", "fulfilled":
		return constants.OrderStatusDelivered
	case "canceled", "cancelled", "failed":
		return constants.OrderStatusCanceled
	case "refunded":
		return constants.OrderStatusRefunded
	case "processing", "pending", "paid":
		return constants.OrderStatusFulfilling
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func stringifyOGPField(v interface{}) string {
	switch val := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(val)
	case float64:
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case json.Number:
		return val.String()
	default:
		return strings.TrimSpace(fmt.Sprintf("%v", val))
	}
}

func parseOGPUint(v interface{}) uint {
	s := stringifyOGPField(v)
	if s == "" {
		return 0
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0
	}
	return uint(n)
}
