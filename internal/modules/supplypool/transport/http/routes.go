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
}
