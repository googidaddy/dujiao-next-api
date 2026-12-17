package container

import (
	supplypoolapp "github.com/dujiao-next/internal/modules/supplypool/application"
	supplypooladapters "github.com/dujiao-next/internal/modules/supplypool/infrastructure/adapters"
)

// initMaimenIntegrationExtensions 装配 Maimen 供货池、代理等级定价与跨模块桥接依赖。
func (c *Container) initMaimenIntegrationExtensions() {
	if c.SupplyPoolBridge != nil {
		if c.ApiCredentialService != nil {
			c.ApiCredentialService.SetPolicyProvider(c.SupplyPoolBridge)
		}
		c.SupplyPoolBridge.SetSettings(c.SettingService)
		c.SupplyPoolBridge.SetDownstream(c.DownstreamCallbackService)
		c.SupplyPoolBridge.SetBotNotifier(c.FulfillmentService)
		c.SupplyPoolBridge.SetRefunder(supplypooladapters.NewRefundAdapter(c.OrderStore, c.OrderRefundService))
	}
	c.SupplyPoolService = supplypoolapp.NewService(supplypoolapp.Options{
		Repository:   c.SupplyPoolRepo,
		Connections:  supplypooladapters.NewConnectionGateway(c.SiteConnectionService),
		Catalog:      c.SupplyPoolBridge,
		Delivery:     c.SupplyPoolBridge,
		Queue:        supplypooladapters.NewTaskQueue(c.QueueClient),
		Alerts:       supplypooladapters.NewAlertNotifier(c.NotificationService),
		Settings:     c.SettingService,
		QuickFulfill: supplypooladapters.NewQuickFulfillAdapter(c.OrderStore, c.FulfillmentService),
	})
	c.OrderService.SetSupplyPoolService(c.SupplyPoolService)
}
