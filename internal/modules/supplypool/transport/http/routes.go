package supplypoolhttp

import "github.com/gin-gonic/gin"

// RegisterAdminRoutes 注册智能供货池后台管理路由。
func RegisterAdminRoutes(admin gin.IRoutes, handler *AdminHandler) {
	if admin == nil || handler == nil {
		panic("supplypool admin routes: required dependency is nil")
	}
	admin.GET("/supply-pool/products/:product_id", handler.GetProductPool)
	admin.PUT("/supply-pool/skus/:sku_id", handler.SaveSKUPolicy)
	admin.POST("/supply-pool/skus/batch-policy", handler.BatchSaveSKUPolicy)
	admin.POST("/supply-pool/skus/:sku_id/sources", handler.AddSource)
	admin.PUT("/supply-pool/sources/:id", handler.UpdateSource)
	admin.DELETE("/supply-pool/sources/:id", handler.RemoveSource)
	admin.GET("/supply-pool/candidates", handler.SearchCandidates)
	admin.POST("/supply-pool/sync", handler.TriggerSync)
	admin.GET("/supply-pool/plans", handler.ListPlans)
	admin.GET("/supply-pool/plans/:id", handler.GetPlan)
	admin.POST("/supply-pool/plans/:id/retry", handler.RetryShortage)
	admin.POST("/supply-pool/plans/:id/manual-fill", handler.ManualFillShortage)
	admin.POST("/supply-pool/plans/:id/partial-deliver", handler.DeliverPartialAndRefund)

	admin.GET("/supply-pool/product-badges", handler.ListPooledProductBadges)
	admin.GET("/supply-pool/agent-tiers", handler.ListAgentTiers)
	admin.POST("/supply-pool/agent-tiers", handler.CreateAgentTier)
	admin.PUT("/supply-pool/agent-tiers/:id", handler.UpdateAgentTier)
	admin.DELETE("/supply-pool/agent-tiers/:id", handler.DeleteAgentTier)
	admin.GET("/supply-pool/agent-matrix/:product_id", handler.GetProductAgentMatrix)
	admin.POST("/supply-pool/agent-matrix/:product_id/prices", handler.BatchSaveAgentTierPrices)
	admin.PUT("/supply-pool/agent-matrix/:product_id/exposure", handler.SetProductExposure)
	admin.POST("/supply-pool/agent-exposure/batch", handler.BatchSetProductsExposure)
	admin.GET("/supply-pool/order-trace/:order_id", handler.GetOrderTrace)
	admin.GET("/supply-pool/agent-operations", handler.GetAgentOperations)
	admin.GET("/supply-pool/agent-operations/:credential_id", handler.GetAgentOperationDetail)
	admin.GET("/supply-pool/credential-policy", handler.GetCredentialPolicy)
	admin.PUT("/supply-pool/credential-policy", handler.SaveCredentialPolicy)
	admin.POST("/supply-pool/mto-orders/:order_id/deliver", handler.DeliverMTOOrder)
	admin.GET("/supply-pool/batch-costs", handler.ListCardBatchCosts)
	admin.PUT("/supply-pool/batch-costs/:batch_id", handler.SaveCardBatchCost)
}

// RegisterUserAgentRoutes 注册用户端隐身代理工作台接口（需登录 JWT 鉴权）。
func RegisterUserAgentRoutes(user gin.IRoutes, handler *AgentWorkspaceHandler) {
	if user == nil || handler == nil {
		return
	}
	user.GET("/agent/overview", handler.GetOverview)
	user.POST("/agent/orders", handler.PurchaseOrder)
	user.GET("/agent/batches", handler.ListBatches)
	user.GET("/agent/batches/:order_no", handler.GetBatchDetail)
	user.POST("/agent/batches/:order_no/check-status", handler.CheckBatchStatus)
	user.GET("/agent/ledger", handler.GetLedger)
}
