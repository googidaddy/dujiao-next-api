package supplypoolhttp

import (
	"context"
	"errors"
	"strconv"
	"strings"

	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	supplypoolapp "github.com/dujiao-next/internal/modules/supplypool/application"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type SupplyPoolUseCase interface {
	GetProductPoolOverview(productID uint) (*supplypoolapp.ProductPoolOverview, error)
	SaveProductPayloadRule(productID uint, enabled bool, rulesJSON string) (*supplypooldomain.ProductPayloadRule, error)
	SaveSKUPolicy(input supplypoolapp.SaveSKUPolicyInput) (*supplypooldomain.PoolSKU, error)
	BatchSaveSKUPolicy(input supplypoolapp.BatchSaveSKUPolicyInput) (int, error)
	AddSource(ctx context.Context, input supplypoolapp.AddSourceInput) (*supplypooldomain.PoolSource, error)
	UpdateSource(sourceID uint, tier int, enabled bool) (*supplypooldomain.PoolSource, error)
	RemoveSource(sourceID uint) error
	SearchUpstreamCandidates(ctx context.Context, localSKUID uint, connectionID uint, keyword string) ([]supplypoolcontract.UpstreamSearchCandidate, error)
	SyncPoolSKU(ctx context.Context, localSKUID uint) error
	SyncAll(cfg settingsintegration.UpstreamSyncConfig) error
	ListPlans(filter supplypoolcontract.PlanListFilter) ([]supplypooldomain.PoolPlan, int64, error)
	GetPlan(planID uint) (*supplypooldomain.PoolPlan, error)
	RetryShortage(ctx context.Context, planID uint) (*supplypooldomain.PoolPlan, error)
	ManualFillShortage(planID uint, rawPayload string) (*supplypooldomain.PoolPlan, error)
	DeliverPartialAndRefund(planID uint, remark string) (*supplypooldomain.PoolPlan, error)
	ListPooledProductBadges() ([]supplypoolapp.PooledProductBadge, error)
	ListAgentTiers(onlyActive bool) ([]supplypooldomain.AgentTier, error)
	SaveAgentTier(input supplypoolapp.SaveAgentTierInput) (*supplypooldomain.AgentTier, error)
	DeleteAgentTier(id uint) error
	GetProductAgentMatrix(productID uint) (*supplypoolapp.ProductAgentMatrixView, error)
	BatchSaveAgentTierPrices(productID uint, items []supplypoolapp.SaveAgentTierPriceItem, clears []supplypoolapp.ClearAgentTierPriceItem) (int, error)
	SetProductUpstreamExposure(productID uint, productEnabled *bool, skuEnabled map[uint]bool, skuPolicies []supplypoolcontract.SKUAgentExposureItem) error
	BatchSetProductsUpstreamEnabled(productIDs []uint, enabled bool) (int64, error)
	GetOrderTrace(orderID uint) (*supplypoolcontract.OrderTraceView, error)
	GetAgentOperationsOverview(window string) (*supplypoolcontract.AgentOperationsOverview, error)
	GetAgentOperationDetail(credentialID uint) (*supplypoolcontract.AgentOperationDetail, error)
	GetApiCredentialPolicy() (settingsintegration.ApiCredentialConfig, error)
	SaveApiCredentialPolicy(input settingsintegration.ApiCredentialConfig) (settingsintegration.ApiCredentialConfig, error)
	DeliverMTOOrderWithCost(orderID uint, adminID uint, rawPayload string, unitCost *decimal.Decimal) error
	SaveCardBatchCost(batchID uint, unitCost decimal.Decimal, confirmed bool) (int, error)
	ListCardBatchCosts(batchIDs []uint) (map[uint]supplypooldomain.CardBatchCost, error)
	GetOrderCostOverride(orderID uint) (*supplypoolcontract.OrderCostOverrideView, error)
	OverrideOrderCost(orderID uint, totalCost decimal.Decimal, note string, clearOverride bool) (*supplypoolcontract.OrderCostOverrideView, error)
	GetManualQuickFulfillConfig(orderID uint) (*supplypoolapp.ManualQuickFulfillOrderView, error)
	QuickDeliverManualOrder(orderID, adminID, skuID uint, rawSecret string) (*supplypoolapp.ManualQuickFulfillResult, error)
}

type AdminHandler struct {
	service SupplyPoolUseCase
}

func NewAdminHandler(service SupplyPoolUseCase) *AdminHandler {
	if service == nil {
		panic("supplypool admin handler: service is nil")
	}
	return &AdminHandler{service: service}
}

func (h *AdminHandler) GetProductPool(c *gin.Context) {
	productID, err := ginutil.ParseParamUint(c, "product_id")
	if err != nil || productID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	overview, err := h.service.GetProductPoolOverview(productID)
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrPoolSKUNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.product_not_found", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, overview)
}

type saveSKUPolicyRequest struct {
	Enabled              bool    `json:"enabled"`
	PreferLocalAutoStock bool    `json:"prefer_local_auto_stock"`
	PricingEnabled       bool    `json:"pricing_enabled"`
	MarkupPercent        float64 `json:"markup_percent"`
	MarkupFixed          float64 `json:"markup_fixed"`
	RoundingMode         string  `json:"rounding_mode"`
	MinPrice             float64 `json:"min_price"`
	MinUnitProfit        float64 `json:"min_unit_profit"`
	AgentStockRatio      float64 `json:"agent_stock_ratio"`
	ApplyPriceNow        bool    `json:"apply_price_now"`
}

func (h *AdminHandler) SaveSKUPolicy(c *gin.Context) {
	skuID, err := ginutil.ParseParamUint(c, "sku_id")
	if err != nil || skuID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req saveSKUPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	saved, err := h.service.SaveSKUPolicy(supplypoolapp.SaveSKUPolicyInput{
		LocalSKUID:           skuID,
		Enabled:              req.Enabled,
		PreferLocalAutoStock: req.PreferLocalAutoStock,
		PricingEnabled:       req.PricingEnabled,
		MarkupPercent:        decimal.NewFromFloat(req.MarkupPercent),
		MarkupFixed:          decimal.NewFromFloat(req.MarkupFixed),
		RoundingMode:         req.RoundingMode,
		MinPrice:             decimal.NewFromFloat(req.MinPrice),
		MinUnitProfit:        decimal.NewFromFloat(req.MinUnitProfit),
		AgentStockRatio:      decimal.NewFromFloat(req.AgentStockRatio),
		ApplyPriceNow:        req.ApplyPriceNow,
	})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, saved)
}

type batchSavePolicyRequest struct {
	LocalSKUIDs          []uint   `json:"local_sku_ids" binding:"required"`
	Enabled              *bool    `json:"enabled"`
	PreferLocalAutoStock *bool    `json:"prefer_local_auto_stock"`
	PricingEnabled       *bool    `json:"pricing_enabled"`
	MarkupPercent        *float64 `json:"markup_percent"`
	MarkupFixed          *float64 `json:"markup_fixed"`
	RoundingMode         *string  `json:"rounding_mode"`
	MinPrice             *float64 `json:"min_price"`
	MinUnitProfit        *float64 `json:"min_unit_profit"`
	AgentStockRatio      *float64 `json:"agent_stock_ratio"`
	ApplyPriceNow        bool     `json:"apply_price_now"`
}

func (h *AdminHandler) BatchSaveSKUPolicy(c *gin.Context) {
	var req batchSavePolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	input := supplypoolapp.BatchSaveSKUPolicyInput{
		LocalSKUIDs:          req.LocalSKUIDs,
		Enabled:              req.Enabled,
		PreferLocalAutoStock: req.PreferLocalAutoStock,
		PricingEnabled:       req.PricingEnabled,
		RoundingMode:         req.RoundingMode,
		ApplyPriceNow:        req.ApplyPriceNow,
	}
	if req.MarkupPercent != nil {
		v := decimal.NewFromFloat(*req.MarkupPercent)
		input.MarkupPercent = &v
	}
	if req.MarkupFixed != nil {
		v := decimal.NewFromFloat(*req.MarkupFixed)
		input.MarkupFixed = &v
	}
	if req.MinPrice != nil {
		v := decimal.NewFromFloat(*req.MinPrice)
		input.MinPrice = &v
	}
	if req.MinUnitProfit != nil {
		v := decimal.NewFromFloat(*req.MinUnitProfit)
		input.MinUnitProfit = &v
	}
	if req.AgentStockRatio != nil {
		v := decimal.NewFromFloat(*req.AgentStockRatio)
		input.AgentStockRatio = &v
	}
	updated, err := h.service.BatchSaveSKUPolicy(input)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, gin.H{"updated": updated})
}

type addSourceRequest struct {
	ConnectionID      uint  `json:"connection_id" binding:"required"`
	UpstreamProductID uint  `json:"upstream_product_id" binding:"required"`
	UpstreamSKUID     uint  `json:"upstream_sku_id" binding:"required"`
	Tier              int   `json:"tier"`
	Enabled           *bool `json:"enabled"`
}

func (h *AdminHandler) AddSource(c *gin.Context) {
	skuID, err := ginutil.ParseParamUint(c, "sku_id")
	if err != nil || skuID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req addSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	src, err := h.service.AddSource(c.Request.Context(), supplypoolapp.AddSourceInput{
		LocalSKUID:        skuID,
		ConnectionID:      req.ConnectionID,
		UpstreamProductID: req.UpstreamProductID,
		UpstreamSKUID:     req.UpstreamSKUID,
		Tier:              req.Tier,
		Enabled:           enabled,
	})
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrSourceDuplicate) {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, src)
}

type updateSourceRequest struct {
	Tier    int  `json:"tier"`
	Enabled bool `json:"enabled"`
}

func (h *AdminHandler) UpdateSource(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req updateSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	src, err := h.service.UpdateSource(id, req.Tier, req.Enabled)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, src)
}

func (h *AdminHandler) RemoveSource(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	if err := h.service.RemoveSource(id); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *AdminHandler) SearchCandidates(c *gin.Context) {
	localSKUID, _ := ginutil.ParseQueryUint(c.Query("local_sku_id"), false)
	connID, _ := ginutil.ParseQueryUint(c.Query("connection_id"), false)
	keyword := c.Query("keyword")

	items, err := h.service.SearchUpstreamCandidates(c.Request.Context(), localSKUID, connID, keyword)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

type triggerSyncRequest struct {
	LocalSKUID uint `json:"local_sku_id"`
}

func (h *AdminHandler) TriggerSync(c *gin.Context) {
	var req triggerSyncRequest
	_ = c.ShouldBindJSON(&req)
	if req.LocalSKUID > 0 {
		if err := h.service.SyncPoolSKU(c.Request.Context(), req.LocalSKUID); err != nil {
			ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
			return
		}
		response.Success(c, gin.H{"synced": true})
		return
	}
	if err := h.service.SyncAll(settingsintegration.UpstreamSyncConfig{
		SyncConnConcurrency: 3,
		SyncPageSize:        50,
		SyncMaxPages:        200,
	}); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"synced": true})
}

func (h *AdminHandler) ListPlans(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	localSKUID, _ := ginutil.ParseQueryUint(c.Query("local_sku_id"), false)
	plans, total, err := h.service.ListPlans(supplypoolcontract.PlanListFilter{
		Status:     c.Query("status"),
		LocalSKUID: localSKUID,
		Search:     c.Query("search"),
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.SuccessWithPage(c, plans, response.BuildPagination(page, pageSize, total))
}

func (h *AdminHandler) GetPlan(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	plan, err := h.service.GetPlan(id)
	if err != nil {
		ginutil.RespondError(c, response.CodeNotFound, "error.not_found", err)
		return
	}
	response.Success(c, plan)
}

func (h *AdminHandler) RetryShortage(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	plan, err := h.service.RetryShortage(c.Request.Context(), id)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, plan)
}

type manualFillRequest struct {
	Payload string `json:"payload" binding:"required"`
}

func (h *AdminHandler) ManualFillShortage(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req manualFillRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	plan, err := h.service.ManualFillShortage(id, req.Payload)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, plan)
}

type partialDeliverRequest struct {
	Remark string `json:"remark"`
}

func (h *AdminHandler) DeliverPartialAndRefund(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req partialDeliverRequest
	_ = c.ShouldBindJSON(&req)
	plan, err := h.service.DeliverPartialAndRefund(id, req.Remark)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, plan)
}

func (h *AdminHandler) ListPooledProductBadges(c *gin.Context) {
	badges, err := h.service.ListPooledProductBadges()
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"items": badges})
}

func (h *AdminHandler) ListAgentTiers(c *gin.Context) {
	onlyActive := c.Query("only_active") == "true"
	tiers, err := h.service.ListAgentTiers(onlyActive)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"items": tiers})
}

type saveAgentTierRequest struct {
	Name                map[string]interface{} `json:"name" binding:"required"`
	Slug                string                 `json:"slug" binding:"required"`
	SortOrder           int                    `json:"sort_order"`
	SpendThreshold      float64                `json:"spend_threshold"`
	RechargeThreshold   float64                `json:"recharge_threshold"`
	DefaultDiscountRate float64                `json:"default_discount_rate"`
	IsActive            *bool                  `json:"is_active"`
}

func (h *AdminHandler) CreateAgentTier(c *gin.Context) {
	var req saveAgentTierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}
	rate := req.DefaultDiscountRate
	if rate <= 0 {
		rate = 100
	}
	saved, err := h.service.SaveAgentTier(supplypoolapp.SaveAgentTierInput{
		NameJSON:            jsonmap.JSON(req.Name),
		Slug:                req.Slug,
		SortOrder:           req.SortOrder,
		SpendThreshold:      decimal.NewFromFloat(req.SpendThreshold),
		RechargeThreshold:   decimal.NewFromFloat(req.RechargeThreshold),
		DefaultDiscountRate: decimal.NewFromFloat(rate),
		IsActive:            isActive,
	})
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrAgentTierSlugExists) {
			ginutil.RespondError(c, response.CodeBadRequest, "error.slug_exists", nil)
			return
		}
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, saved)
}

func (h *AdminHandler) UpdateAgentTier(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req saveAgentTierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}
	rate := req.DefaultDiscountRate
	if rate <= 0 {
		rate = 100
	}
	saved, err := h.service.SaveAgentTier(supplypoolapp.SaveAgentTierInput{
		ID:                  id,
		NameJSON:            jsonmap.JSON(req.Name),
		Slug:                req.Slug,
		SortOrder:           req.SortOrder,
		SpendThreshold:      decimal.NewFromFloat(req.SpendThreshold),
		RechargeThreshold:   decimal.NewFromFloat(req.RechargeThreshold),
		DefaultDiscountRate: decimal.NewFromFloat(rate),
		IsActive:            isActive,
	})
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrAgentTierSlugExists) {
			ginutil.RespondError(c, response.CodeBadRequest, "error.slug_exists", nil)
			return
		}
		if errors.Is(err, supplypoolcontract.ErrAgentTierNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.not_found", nil)
			return
		}
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, saved)
}

func (h *AdminHandler) DeleteAgentTier(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil || id == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	if err := h.service.DeleteAgentTier(id); err != nil {
		if errors.Is(err, supplypoolcontract.ErrAgentTierNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.not_found", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *AdminHandler) GetProductAgentMatrix(c *gin.Context) {
	productID, err := ginutil.ParseParamUint(c, "product_id")
	if err != nil || productID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	view, err := h.service.GetProductAgentMatrix(productID)
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrPoolSKUNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.product_not_found", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, view)
}

type batchSaveAgentPricesRequest struct {
	Items []struct {
		AgentTierID   uint    `json:"agent_tier_id" binding:"required"`
		SKUID         uint    `json:"sku_id" binding:"required"`
		PricingMode   string  `json:"pricing_mode"`
		FixedPrice    float64 `json:"fixed_price"`
		MarkupPercent float64 `json:"markup_percent"`
		MarkupFixed   float64 `json:"markup_fixed"`
		RoundingMode  string  `json:"rounding_mode"`
		MinPrice      float64 `json:"min_price"`
	} `json:"items"`
	Clears []struct {
		AgentTierID uint `json:"agent_tier_id" binding:"required"`
		SKUID       uint `json:"sku_id" binding:"required"`
	} `json:"clears"`
}

func (h *AdminHandler) BatchSaveAgentTierPrices(c *gin.Context) {
	productID, err := ginutil.ParseParamUint(c, "product_id")
	if err != nil || productID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req batchSaveAgentPricesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	items := make([]supplypoolapp.SaveAgentTierPriceItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, supplypoolapp.SaveAgentTierPriceItem{
			AgentTierID:   it.AgentTierID,
			SKUID:         it.SKUID,
			PricingMode:   it.PricingMode,
			FixedPrice:    decimal.NewFromFloat(it.FixedPrice),
			MarkupPercent: decimal.NewFromFloat(it.MarkupPercent),
			MarkupFixed:   decimal.NewFromFloat(it.MarkupFixed),
			RoundingMode:  it.RoundingMode,
			MinPrice:      decimal.NewFromFloat(it.MinPrice),
		})
	}
	clears := make([]supplypoolapp.ClearAgentTierPriceItem, 0, len(req.Clears))
	for _, cl := range req.Clears {
		clears = append(clears, supplypoolapp.ClearAgentTierPriceItem{
			AgentTierID: cl.AgentTierID,
			SKUID:       cl.SKUID,
		})
	}
	savedCount, err := h.service.BatchSaveAgentTierPrices(productID, items, clears)
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrAgentPriceBelowCost) {
			ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, err.Error(), err)
			return
		}
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, gin.H{"saved": savedCount, "cleared": len(clears)})
}

type setProductExposureRequest struct {
	UpstreamEnabled *bool                                     `json:"upstream_enabled"`
	SKUEnabled      map[uint]bool                             `json:"sku_enabled"`
	SKUPolicies     []supplypoolcontract.SKUAgentExposureItem `json:"sku_policies"`
}

func (h *AdminHandler) SetProductExposure(c *gin.Context) {
	productID, err := ginutil.ParseParamUint(c, "product_id")
	if err != nil || productID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req setProductExposureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	if err := h.service.SetProductUpstreamExposure(productID, req.UpstreamEnabled, req.SKUEnabled, req.SKUPolicies); err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, gin.H{"updated": true})
}

type batchSetProductsExposureRequest struct {
	ProductIDs      []uint `json:"product_ids" binding:"required"`
	UpstreamEnabled bool   `json:"upstream_enabled"`
}

func (h *AdminHandler) BatchSetProductsExposure(c *gin.Context) {
	var req batchSetProductsExposureRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	affected, err := h.service.BatchSetProductsUpstreamEnabled(req.ProductIDs, req.UpstreamEnabled)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, gin.H{"updated": affected})
}

func (h *AdminHandler) GetOrderTrace(c *gin.Context) {
	orderID, err := ginutil.ParseParamUint(c, "order_id")
	if err != nil || orderID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	trace, err := h.service.GetOrderTrace(orderID)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	if trace == nil {
		ginutil.RespondError(c, response.CodeNotFound, "error.order_not_found", nil)
		return
	}
	response.Success(c, trace)
}

func (h *AdminHandler) GetAgentOperations(c *gin.Context) {
	window := c.DefaultQuery("window", "7d")
	overview, err := h.service.GetAgentOperationsOverview(window)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, overview)
}

func (h *AdminHandler) GetAgentOperationDetail(c *gin.Context) {
	credentialID, err := ginutil.ParseParamUint(c, "credential_id")
	if err != nil || credentialID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	detail, err := h.service.GetAgentOperationDetail(credentialID)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	if detail == nil {
		ginutil.RespondError(c, response.CodeNotFound, "error.api_credential_not_found", nil)
		return
	}
	response.Success(c, detail)
}

func formatCredentialPolicyResponse(cfg settingsintegration.ApiCredentialConfig) gin.H {
	return gin.H{
		"min_spend_or_recharge_amount": cfg.MinSpendOrRecharge.StringFixed(2),
		"api_doc_url":                  cfg.ApiDocURL,
		"agent_workspace_enabled":      cfg.AgentWorkspaceEnabled,
		"default_redemption_url":       cfg.DefaultRedemptionURL,
		"announcement_enabled":         cfg.AnnouncementEnabled,
		"announcement_title":           cfg.AnnouncementTitle,
		"announcement_markdown":        cfg.AnnouncementMarkdown,
		"announcement_version":         cfg.AnnouncementVersion,
	}
}

func (h *AdminHandler) GetCredentialPolicy(c *gin.Context) {
	cfg, err := h.service.GetApiCredentialPolicy()
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, formatCredentialPolicyResponse(cfg))
}

type saveCredentialPolicyRequest struct {
	MinSpendOrRecharge    float64 `json:"min_spend_or_recharge_amount"`
	ApiDocURL             string  `json:"api_doc_url"`
	AgentWorkspaceEnabled *bool   `json:"agent_workspace_enabled"`
	DefaultRedemptionURL  *string `json:"default_redemption_url"`
	AnnouncementEnabled   *bool   `json:"announcement_enabled"`
	AnnouncementTitle     *string `json:"announcement_title"`
	AnnouncementMarkdown  *string `json:"announcement_markdown"`
}

func (h *AdminHandler) SaveCredentialPolicy(c *gin.Context) {
	var req saveCredentialPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	cur, _ := h.service.GetApiCredentialPolicy()
	cur.MinSpendOrRecharge = decimal.NewFromFloat(req.MinSpendOrRecharge)
	cur.ApiDocURL = req.ApiDocURL
	if req.AgentWorkspaceEnabled != nil {
		cur.AgentWorkspaceEnabled = *req.AgentWorkspaceEnabled
	}
	if req.DefaultRedemptionURL != nil {
		cur.DefaultRedemptionURL = *req.DefaultRedemptionURL
	}
	if req.AnnouncementEnabled != nil {
		cur.AnnouncementEnabled = *req.AnnouncementEnabled
	}
	if req.AnnouncementTitle != nil {
		cur.AnnouncementTitle = *req.AnnouncementTitle
	}
	if req.AnnouncementMarkdown != nil {
		cur.AnnouncementMarkdown = *req.AnnouncementMarkdown
	}
	cfg, err := h.service.SaveApiCredentialPolicy(cur)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, formatCredentialPolicyResponse(cfg))
}

type deliverMTOOrderRequest struct {
	Payload  string   `json:"payload" binding:"required"`
	UnitCost *float64 `json:"unit_cost"`
}

func (h *AdminHandler) DeliverMTOOrder(c *gin.Context) {
	orderID, err := ginutil.ParseParamUint(c, "order_id")
	if err != nil || orderID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req deliverMTOOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	adminID, _ := ginutil.GetAdminID(c)
	var unitCostPtr *decimal.Decimal
	if req.UnitCost != nil {
		v := decimal.NewFromFloat(*req.UnitCost)
		unitCostPtr = &v
	}
	if err := h.service.DeliverMTOOrderWithCost(orderID, adminID, req.Payload, unitCostPtr); err != nil {
		ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, err.Error(), err)
		return
	}
	response.Success(c, gin.H{"delivered": true})
}

func (h *AdminHandler) ListCardBatchCosts(c *gin.Context) {
	raw := strings.TrimSpace(c.Query("batch_ids"))
	if raw == "" {
		response.Success(c, gin.H{"items": map[uint]supplypooldomain.CardBatchCost{}})
		return
	}
	parts := strings.Split(raw, ",")
	ids := make([]uint, 0, len(parts))
	for _, p := range parts {
		if parsed, err := strconv.ParseUint(strings.TrimSpace(p), 10, 64); err == nil && parsed > 0 {
			ids = append(ids, uint(parsed))
		}
	}
	items, err := h.service.ListCardBatchCosts(ids)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

type saveCardBatchCostRequest struct {
	UnitCost  float64 `json:"unit_cost"`
	Confirmed *bool   `json:"confirmed"`
}

func (h *AdminHandler) SaveCardBatchCost(c *gin.Context) {
	batchID, err := ginutil.ParseParamUint(c, "batch_id")
	if err != nil || batchID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req saveCardBatchCostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	uc := decimal.NewFromFloat(req.UnitCost)
	if uc.IsNegative() {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	confirmed := uc.IsPositive()
	if req.Confirmed != nil {
		confirmed = *req.Confirmed
	}
	refreshed, err := h.service.SaveCardBatchCost(batchID, uc, confirmed)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	response.Success(c, gin.H{
		"batch_id":            batchID,
		"unit_cost":           uc.Round(4).StringFixed(4),
		"cost_confirmed":      confirmed && !uc.IsNegative(),
		"refreshed_snapshots": refreshed,
	})
}

func (h *AdminHandler) GetOrderCostOverride(c *gin.Context) {
	orderID, err := ginutil.ParseParamUint(c, "order_id")
	if err != nil || orderID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	view, err := h.service.GetOrderCostOverride(orderID)
	if err != nil {
		ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, err.Error(), err)
		return
	}
	response.Success(c, view)
}

type saveOrderCostOverrideRequest struct {
	TotalCost     float64 `json:"total_cost"`
	Note          string  `json:"note"`
	ClearOverride bool    `json:"clear_override"`
}

func (h *AdminHandler) SaveOrderCostOverride(c *gin.Context) {
	orderID, err := ginutil.ParseParamUint(c, "order_id")
	if err != nil || orderID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req saveOrderCostOverrideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	tc := decimal.NewFromFloat(req.TotalCost)
	if !req.ClearOverride && tc.IsNegative() {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	view, err := h.service.OverrideOrderCost(orderID, tc, req.Note, req.ClearOverride)
	if err != nil {
		ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, err.Error(), err)
		return
	}
	response.Success(c, view)
}

type saveProductPayloadRuleRequest struct {
	Enabled   bool   `json:"enabled"`
	RulesJSON string `json:"rules_json"`
}

func (h *AdminHandler) SaveProductPayloadRule(c *gin.Context) {
	productID, err := ginutil.ParseParamUint(c, "product_id")
	if err != nil || productID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	var req saveProductPayloadRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	saved, err := h.service.SaveProductPayloadRule(productID, req.Enabled, req.RulesJSON)
	if err != nil {
		if errors.Is(err, supplypoolcontract.ErrPoolSKUNotFound) {
			ginutil.RespondError(c, response.CodeNotFound, "error.product_not_found", nil)
			return
		}
		if errors.Is(err, supplypoolcontract.ErrInvalidInput) {
			ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, err.Error(), err)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, saved)
}
