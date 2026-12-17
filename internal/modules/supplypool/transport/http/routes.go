package supplypoolhttp

import "github.com/gin-gonic/gin"

// RegisterAdminRoutes 注册智能供货池后台管理路由。
func RegisterAdminRoutes(admin gin.IRoutes, handler *AdminHandler) {
	if admin == nil || handler == nil {
		panic("supplypool admin routes: required dependency is nil")
	}
	admin.GET("/supply-pool/products/:product_id", handler.GetProductPool)
	admin.PUT("/supply-pool/products/:product_id/payload-rule", handler.SaveProductPayloadRule)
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
	admin.GET("/supply-pool/orders/:order_id/cost-override", handler.GetOrderCostOverride)
	admin.PUT("/supply-pool/orders/:order_id/cost-override", handler.SaveOrderCostOverride)
	admin.GET("/manual-fulfillment/orders/:order_id/quick-config", handler.GetManualQuickFulfillConfig)
	admin.POST("/manual-fulfillment/orders/:order_id/quick-deliver", handler.QuickDeliverManualOrder)
}

// RegisterUserAgentRoutes 注册用户端隐身代理工作台接口（需登录 JWT 鉴权，写与查态接口额外挂载独立用户级限流）。
func RegisterUserAgentRoutes(user gin.IRoutes, handler *AgentWorkspaceHandler, writeMiddlewares ...gin.HandlerFunc) {
	if user == nil || handler == nil {
		return
	}
	user.GET("/agent/overview", handler.GetOverview)
	orderHandlers := append(append([]gin.HandlerFunc{}, writeMiddlewares...), handler.PurchaseOrder)
	user.POST("/agent/orders", orderHandlers...)
	user.GET("/agent/batches", handler.ListBatches)
	user.GET("/agent/batches/:order_no", handler.GetBatchDetail)
	statusHandlers := append(append([]gin.HandlerFunc{}, writeMiddlewares...), handler.CheckBatchStatus)
	user.POST("/agent/batches/:order_no/check-status", statusHandlers...)
	user.GET("/agent/ledger", handler.GetLedger)
}
