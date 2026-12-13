package supplypoolhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	supplypoolapp "github.com/dujiao-next/internal/modules/supplypool/application"
	supplypoolcontract "github.com/dujiao-next/internal/modules/supplypool/contract"
	supplypooldomain "github.com/dujiao-next/internal/modules/supplypool/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

var (
	ErrAgentWorkspaceDisabled = errors.New("agent workspace is disabled")
	ErrAgentNotUnlocked       = errors.New("agent workspace not unlocked")
	ErrAgentInsufficientFund  = errors.New("wallet balance insufficient")
	ErrAgentStockInsufficient = errors.New("sku stock insufficient")
	ErrAgentOrderInProgress   = errors.New("duplicate request in progress")
)

var acquireAgentOrderLock = cache.AcquireLock

// AgentPurchaseInput 代理工作台一步式原子采购输入。
type AgentPurchaseInput struct {
	UserID         uint
	CredentialID   uint
	SKUID          uint
	Quantity       int
	IdempotencyKey string
	ClientIP       string
	ManualFormData jsonmap.JSON
}

// AgentPurchaseResult 代理工作台采购结果（现货秒出卡时直接带回 PureCodes，超额直采时返回 processing）。
type AgentPurchaseResult struct {
	OrderID        uint     `json:"order_id"`
	OrderNo        string   `json:"order_no"`
	DisplayName    string   `json:"display_name"`
	Quantity       int      `json:"quantity"`
	UnitPrice      string   `json:"unit_price"`
	TotalAmount    string   `json:"total_amount"`
	Currency       string   `json:"currency"`
	WalletBalance  string   `json:"wallet_balance"`
	Status         string   `json:"status"`      // delivered | processing
	StatusText     string   `json:"status_text"` // "已发货" | "正在处理发货..."
	RedemptionURL  string   `json:"redemption_url"`
	DeliveredCount int      `json:"delivered_count"`
	PureCodes      []string `json:"pure_codes,omitempty"`
}

// AgentWorkspaceDependencies 隔离 transport 层与外部具体模块的耦合。
type AgentWorkspaceDependencies struct {
	GetOverview      func(userID uint) (*supplypoolapp.AgentWorkspaceOverview, error)
	ExecutePurchase  func(ctx context.Context, input AgentPurchaseInput) (*AgentPurchaseResult, error)
	ListBatches      func(userID uint, page, pageSize int, statusFilter string) ([]supplypoolcontract.AgentWorkspaceBatchSummary, int64, int, error)
	GetBatchDetail   func(userID uint, orderNo string) (*supplypoolcontract.AgentWorkspaceBatchSummary, error)
	CheckBatchStatus func(ctx context.Context, userID uint, orderNo string) ([]supplypoolapp.LocalCardStatusItem, error)
	ListRecharges    func(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceRechargeRow, int64, error)
	ListTransactions func(userID uint, page, pageSize int) ([]supplypoolcontract.AgentWorkspaceTxnRow, int64, error)
}

type AgentWorkspaceHandler struct {
	deps AgentWorkspaceDependencies
}

func NewAgentWorkspaceHandler(deps AgentWorkspaceDependencies) *AgentWorkspaceHandler {
	return &AgentWorkspaceHandler{deps: deps}
}

func (h *AgentWorkspaceHandler) GetOverview(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok || userID == 0 {
		return
	}
	if h == nil || h.deps.GetOverview == nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	overview, err := h.deps.GetOverview(userID)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, overview)
}

type agentPurchaseRequest struct {
	SKUID          uint         `json:"sku_id" binding:"required"`
	Quantity       int          `json:"quantity" binding:"required,min=1,max=200"`
	IdempotencyKey string       `json:"idempotency_key" binding:"required"`
	ManualFormData jsonmap.JSON `json:"manual_form_data"`
}

func (h *AgentWorkspaceHandler) PurchaseOrder(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok || userID == 0 {
		return
	}
	var req agentPurchaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	idemKey := strings.TrimSpace(req.IdempotencyKey)
	if len(idemKey) < 6 || len(idemKey) > 80 {
		ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, "无效的幂等请求标识", nil)
		return
	}
	if req.Quantity <= 0 || req.Quantity > 200 {
		ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, "单次采购数量需在 1~200 之间", nil)
		return
	}

	// Redis 60s 幂等互斥锁，彻底杜绝网页双击或弱网重试造成连扣
	lockCtx, cancelLock := context.WithTimeout(c.Request.Context(), 15*time.Second)
	unlock, lockErr := acquireAgentOrderLock(lockCtx, fmt.Sprintf("agent_ws:order:%d:%s", userID, idemKey), 60*time.Second)
	cancelLock()
	if lockErr != nil {
		logger.Warnw("agent_workspace_order_lock_busy", "user_id", userID, "idem_key", idemKey, "error", lockErr)
		c.JSON(http.StatusConflict, gin.H{
			"status_code": response.CodeBadRequest,
			"msg":         "订单正在处理中，请勿重复点击",
		})
		return
	}
	defer unlock()

	res, err := h.deps.ExecutePurchase(c.Request.Context(), AgentPurchaseInput{
		UserID:         userID,
		SKUID:          req.SKUID,
		Quantity:       req.Quantity,
		IdempotencyKey: idemKey,
		ClientIP:       c.ClientIP(),
		ManualFormData: req.ManualFormData,
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrAgentWorkspaceDisabled):
			ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, "代理工作台暂未开启", nil)
		case errors.Is(err, ErrAgentNotUnlocked):
			c.JSON(http.StatusForbidden, gin.H{"status_code": 403, "msg": "请先在「API 对接」页面开通代理资格"})
		case errors.Is(err, ErrAgentInsufficientFund):
			c.JSON(http.StatusPaymentRequired, gin.H{"status_code": 402, "msg": "可用购卡余额不足，请先充值钱包余额"})
		case errors.Is(err, ErrAgentStockInsufficient):
			ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, "当前可用库存不足，请调小采购数量", nil)
		default:
			ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, "采购下单失败，请稍后重试", err)
		}
		return
	}
	response.Success(c, res)
}

func respondAgentGateError(c *gin.Context, err error) bool {
	if errors.Is(err, ErrAgentWorkspaceDisabled) {
		c.JSON(http.StatusForbidden, gin.H{"status_code": 403, "msg": "代理工作台暂未开启"})
		return true
	}
	if errors.Is(err, ErrAgentNotUnlocked) {
		c.JSON(http.StatusForbidden, gin.H{"status_code": 403, "msg": "请先在「API 对接」页面开通代理资格"})
		return true
	}
	return false
}

func (h *AgentWorkspaceHandler) ListBatches(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok || userID == 0 {
		return
	}
	page, pageSize := ginutil.ParsePagination(c)
	statusFilter := strings.TrimSpace(c.Query("status"))
	items, total, procCnt, err := h.deps.ListBatches(userID, page, pageSize, statusFilter)
	if err != nil {
		if respondAgentGateError(c, err) {
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{
		"items":            items,
		"processing_count": procCnt,
		"pagination":       response.BuildPagination(page, pageSize, total),
	})
}

func (h *AgentWorkspaceHandler) GetBatchDetail(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok || userID == 0 {
		return
	}
	orderNo := strings.TrimSpace(c.Param("order_no"))
	if orderNo == "" {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	detail, err := h.deps.GetBatchDetail(userID, orderNo)
	if err != nil {
		if respondAgentGateError(c, err) {
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	if detail == nil {
		ginutil.RespondError(c, response.CodeNotFound, "error.order_not_found", nil)
		return
	}
	response.Success(c, detail)
}

func (h *AgentWorkspaceHandler) CheckBatchStatus(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok || userID == 0 {
		return
	}
	orderNo := strings.TrimSpace(c.Param("order_no"))
	if orderNo == "" {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return
	}
	items, err := h.deps.CheckBatchStatus(c.Request.Context(), userID, orderNo)
	if err != nil {
		if respondAgentGateError(c, err) {
			return
		}
		ginutil.RespondErrorWithMsg(c, response.CodeBadRequest, "暂无法获取卡密激活状态，请稍后再试", err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

func (h *AgentWorkspaceHandler) GetLedger(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok || userID == 0 {
		return
	}
	page, pageSize := ginutil.ParsePagination(c)
	tab := strings.ToLower(strings.TrimSpace(c.DefaultQuery("tab", "transactions")))
	if tab == "recharges" {
		items, total, err := h.deps.ListRecharges(userID, page, pageSize)
		if err != nil {
			if respondAgentGateError(c, err) {
				return
			}
			ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
			return
		}
		response.Success(c, gin.H{
			"items":      items,
			"pagination": response.BuildPagination(page, pageSize, total),
		})
		return
	}
	items, total, err := h.deps.ListTransactions(userID, page, pageSize)
	if err != nil {
		if respondAgentGateError(c, err) {
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{
		"items":      items,
		"pagination": response.BuildPagination(page, pageSize, total),
	})
}

// SanitizeAgentUpstreamLeak 防御性文本清洗（确保不向代理工作台透传任何内部错误细节）。
var _ = constants.OrderStatusDelivered
var _ = supplypooldomain.OrderSourceAgentWeb
var _ = decimal.Zero
