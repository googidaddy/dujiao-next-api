package maimenext

import (
	"strings"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/app/httpserver/middleware"
	agentworkspacewiring "github.com/dujiao-next/internal/bootstrap/agentworkspace"
	supplypooltransport "github.com/dujiao-next/internal/modules/supplypool/transport/http"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// MountAdminRoutes 挂载 Maimen 扩展管理端路由（智能供货池、代理定价矩阵、批次进价与订单成本覆盖）。
func MountAdminRoutes(authorized gin.IRoutes, c *container.Container) {
	supplypooltransport.RegisterAdminRoutes(authorized, supplypooltransport.NewAdminHandler(c.SupplyPoolService))
}

// MountStorefrontUserRoutes 挂载 Maimen 扩展用户端路由（隐身代理工作台 /user/agent/*、支付宝中转页链接）。
func MountStorefrontUserRoutes(
	user gin.IRoutes,
	guest gin.IRoutes,
	c *container.Container,
	redisClient *redis.Client,
	giftCardRedeemRule middleware.RateLimitRule,
) {
	RegisterPayGuideRoutes(user, guest, c)
	agentWritePrefix := strings.TrimSuffix(giftCardRedeemRule.Prefix, "gift_card_redeem") + "agent_write"
	agentWriteRule := middleware.RateLimitRule{
		Prefix:        agentWritePrefix,
		WindowSeconds: 60,
		MaxRequests:   30,
		BlockSeconds:  60,
		MessageKey:    "error.rate_limited",
	}
	supplypooltransport.RegisterUserAgentRoutes(
		user,
		agentworkspacewiring.NewHandler(c),
		middleware.RateLimitMiddleware(redisClient, agentWriteRule, middleware.KeyByUserIDAndIP),
	)
}
