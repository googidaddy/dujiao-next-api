package authz

// applyMaimenRolePolicies 集中注入 Maimen 扩展模块（智能供货池、代理体系、批次进价、线下标退与成本覆盖）的预置角色 RBAC 策略，
// 使 internal/authz/bootstrap.go 与上游预置策略保持最小冲突面。
func applyMaimenRolePolicies(seeds []RoleSeed) []RoleSeed {
	extraByRole := map[string][]Policy{
		"operations": {
			{Object: "/admin/supply-pool/batch-costs", Action: "GET"},
			{Object: "/admin/supply-pool/batch-costs/:batch_id", Action: "PUT"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "GET"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "PUT"},
			{Object: "/admin/supply-pool/products/:product_id/payload-rule", Action: "PUT"},
			{Object: "/admin/manual-fulfillment/orders/:order_id/quick-config", Action: "GET"},
			{Object: "/admin/manual-fulfillment/orders/:order_id/quick-deliver", Action: "POST"},
		},
		"support": {
			{Object: "/admin/supply-pool/order-trace/:order_id", Action: "GET"},
			{Object: "/admin/supply-pool/mto-orders/:order_id/deliver", Action: "POST"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "GET"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "PUT"},
			{Object: "/admin/manual-fulfillment/orders/:order_id/quick-config", Action: "GET"},
			{Object: "/admin/manual-fulfillment/orders/:order_id/quick-deliver", Action: "POST"},
		},
		"integration": {
			{Object: "/admin/api-credentials/grant", Action: "POST"},
			{Object: "/admin/api-credentials/:id/agent-tier", Action: "PUT"},
			{Object: "/admin/api-credentials/:id/ip-whitelist", Action: "PUT"},
			{Object: "/admin/supply-pool/products/:product_id", Action: "GET"},
			{Object: "/admin/supply-pool/products/:product_id/payload-rule", Action: "PUT"},
			{Object: "/admin/supply-pool/product-badges", Action: "GET"},
			{Object: "/admin/supply-pool/skus/:sku_id", Action: "PUT"},
			{Object: "/admin/supply-pool/skus/batch-policy", Action: "POST"},
			{Object: "/admin/supply-pool/skus/:sku_id/sources", Action: "POST"},
			{Object: "/admin/supply-pool/sources/:id", Action: "PUT"},
			{Object: "/admin/supply-pool/sources/:id", Action: "DELETE"},
			{Object: "/admin/supply-pool/candidates", Action: "GET"},
			{Object: "/admin/supply-pool/sync", Action: "POST"},
			{Object: "/admin/supply-pool/plans", Action: "GET"},
			{Object: "/admin/supply-pool/plans/:id", Action: "GET"},
			{Object: "/admin/supply-pool/plans/:id/retry", Action: "POST"},
			{Object: "/admin/supply-pool/plans/:id/manual-fill", Action: "POST"},
			{Object: "/admin/supply-pool/plans/:id/partial-deliver", Action: "POST"},
			{Object: "/admin/supply-pool/agent-tiers", Action: "GET"},
			{Object: "/admin/supply-pool/agent-tiers", Action: "POST"},
			{Object: "/admin/supply-pool/agent-tiers/:id", Action: "PUT"},
			{Object: "/admin/supply-pool/agent-tiers/:id", Action: "DELETE"},
			{Object: "/admin/supply-pool/agent-matrix/:product_id", Action: "GET"},
			{Object: "/admin/supply-pool/agent-matrix/:product_id/prices", Action: "POST"},
			{Object: "/admin/supply-pool/agent-matrix/:product_id/exposure", Action: "PUT"},
			{Object: "/admin/supply-pool/agent-exposure/batch", Action: "POST"},
			{Object: "/admin/supply-pool/order-trace/:order_id", Action: "GET"},
			{Object: "/admin/supply-pool/agent-operations", Action: "GET"},
			{Object: "/admin/supply-pool/agent-operations/:credential_id", Action: "GET"},
			{Object: "/admin/supply-pool/credential-policy", Action: "GET"},
			{Object: "/admin/supply-pool/credential-policy", Action: "PUT"},
			{Object: "/admin/supply-pool/mto-orders/:order_id/deliver", Action: "POST"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "GET"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "PUT"},
			{Object: "/admin/supply-pool/batch-costs", Action: "GET"},
			{Object: "/admin/supply-pool/batch-costs/:batch_id", Action: "PUT"},
			{Object: "/admin/products", Action: "GET"},
			{Object: "/admin/manual-fulfillment/orders/:order_id/quick-config", Action: "GET"},
			{Object: "/admin/manual-fulfillment/orders/:order_id/quick-deliver", Action: "POST"},
		},
		"finance": {
			{Object: "/admin/supply-pool/order-trace/:order_id", Action: "GET"},
			{Object: "/admin/orders/:id/manual-refund", Action: "POST"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "GET"},
			{Object: "/admin/supply-pool/orders/:order_id/cost-override", Action: "PUT"},
			{Object: "/admin/order-refunds/:id/payment-fee", Action: "PATCH"},
		},
	}

	for i := range seeds {
		extras, ok := extraByRole[seeds[i].Role]
		if !ok || len(extras) == 0 {
			continue
		}
		existing := make(map[string]struct{}, len(seeds[i].Policies))
		for _, p := range seeds[i].Policies {
			existing[p.Object+"|"+p.Action] = struct{}{}
		}
		for _, p := range extras {
			key := p.Object + "|" + p.Action
			if _, dup := existing[key]; dup {
				continue
			}
			existing[key] = struct{}{}
			seeds[i].Policies = append(seeds[i].Policies, p)
		}
	}
	return seeds
}
