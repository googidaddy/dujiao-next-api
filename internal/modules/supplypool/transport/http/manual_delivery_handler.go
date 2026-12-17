package supplypoolhttp

import (
	"errors"
	"strings"

	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

// GetManualQuickFulfillConfig 返回订单详情快捷发货按钮的资格与固定 SKU 配置。
func (h *AdminHandler) GetManualQuickFulfillConfig(c *gin.Context) {
	orderID, err := ginutil.ParseParamUint(c, "order_id")
	if err != nil || orderID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	view, err := h.service.GetManualQuickFulfillConfig(orderID)
	if err != nil {
		switch {
		case errors.Is(err, supplypoolcontract.ErrManualQuickFulfillNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.order_not_found", nil)
		case errors.Is(err, supplypoolcontract.ErrInvalidInput):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		}
		return
	}
	response.Success(c, view)
}

type manualQuickDeliverRequest struct {
	SKUID  uint   `json:"sku_id" binding:"required"`
	Secret string `json:"secret" binding:"required"`
}

// QuickDeliverManualOrder 按订单锁定 SKU 与固定前缀渲染交付内容并完成人工发货。
func (h *AdminHandler) QuickDeliverManualOrder(c *gin.Context) {
	orderID, err := ginutil.ParseParamUint(c, "order_id")
	if err != nil || orderID == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	adminID, ok := ginutil.GetAdminID(c)
	if !ok || adminID == 0 {
		ginutil.RespondError(c, response.CodeUnauthorized, "error.unauthorized", nil)
		return
	}
	var req manualQuickDeliverRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	if strings.TrimSpace(req.Secret) == "" {
		ginutil.RespondError(c, response.CodeBadRequest, "error.fulfillment_invalid", nil)
		return
	}
	result, err := h.service.QuickDeliverManualOrder(orderID, adminID, req.SKUID, req.Secret)
	if err != nil {
		switch {
		case errors.Is(err, supplypoolcontract.ErrManualQuickFulfillNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.order_not_found", nil)
		case errors.Is(err, supplypoolcontract.ErrManualQuickFulfillAlreadyDone):
			ginutil.RespondError(c, response.CodeBadRequest, "error.fulfillment_exists", nil)
		case errors.Is(err, supplypoolcontract.ErrManualQuickFulfillStatusInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.order_status_invalid", nil)
		case errors.Is(err, supplypoolcontract.ErrManualQuickFulfillSKUMismatch),
			errors.Is(err, supplypoolcontract.ErrManualQuickFulfillPrefixMismatch),
			errors.Is(err, supplypoolcontract.ErrManualQuickFulfillQtyMismatch),
			errors.Is(err, supplypoolcontract.ErrManualQuickFulfillNotEligible),
			errors.Is(err, supplypoolcontract.ErrManualQuickFulfillInvalid),
			errors.Is(err, supplypoolcontract.ErrInvalidInput):
			ginutil.RespondError(c, response.CodeBadRequest, "error.fulfillment_invalid", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		}
		return
	}
	response.Success(c, result)
}
