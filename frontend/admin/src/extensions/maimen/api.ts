import type { api as ApiClient } from '@/api/client'
import type { AgentTier, AgentTierPrice } from '@/api/types'

export interface SupplyPoolLocalSKUView {
  id: number
  product_id: number
  sku_code: string
  spec_values?: Record<string, string>
  spec_values_json?: Record<string, string>
  price_amount: string | number
  cost_price_amount: string | number
  upstream_enabled?: boolean
  agent_display_name?: string
  agent_stock_policy?: 'hide_allow_backorder' | 'show_strict_cap' | string
  redemption_url_override?: string
  is_active: boolean
  auto_stock_available: number
  manual_stock_total?: number
}

export interface SupplyPoolLocalProductView {
  id: number
  slug?: string
  title?: Record<string, string>
  title_json?: Record<string, string>
  fulfillment_type: string
  has_manual_form_schema: boolean
  upstream_enabled?: boolean
  is_active: boolean
  price_amount: string | number
  cost_price_amount: string | number
  skus: SupplyPoolLocalSKUView[]
}

export interface SupplyPoolPolicy {
  id: number
  product_id: number
  local_sku_id: number
  enabled: boolean
  prefer_local_auto_stock: boolean
  pricing_enabled: boolean
  markup_percent: string | number
  markup_fixed: string | number
  rounding_mode: 'none' | 'ceil_tenth' | 'ceil_int'
  min_price: string | number
  min_unit_profit: string | number
  agent_stock_ratio: string | number
  anchor_source_id: number
  anchor_effective_cost: string | number
  last_synced_at?: string
}

export interface SupplyPoolSource {
  id: number
  pool_sku_id: number
  local_sku_id: number
  connection_id: number
  upstream_product_id: number
  upstream_sku_id: number
  upstream_sku_code: string
  upstream_title: string
  tier: number
  enabled: boolean
  upstream_price: string | number
  effective_cost: string | number
  upstream_stock: number
  upstream_is_active: boolean
  circuit_until?: string | null
  fail_streak: number
  last_error?: string
  last_synced_at?: string | null
}

export interface SupplyPoolSKUItem {
  local_sku: SupplyPoolLocalSKUView
  policy?: SupplyPoolPolicy
  sources: SupplyPoolSource[]
  anchor_cost: string
  preview_price: string
  profit_margin_pct: string
  visible_stock: number
  unlimited_stock: boolean
}

export interface SupplyPoolPayloadRule {
  id: number
  product_id: number
  enabled: boolean
  rules_json: string
  created_at?: string
  updated_at?: string
}

export interface SupplyPoolOverview {
  product: SupplyPoolLocalProductView
  items: SupplyPoolSKUItem[]
  payload_rule?: SupplyPoolPayloadRule | null
}

export interface SupplyPoolCandidate {
  connection_id: number
  connection_name: string
  exchange_rate: string
  upstream_product_id: number
  upstream_product_title: Record<string, string>
  upstream_fulfillment_type: string
  has_manual_form: boolean
  upstream_sku_id: number
  upstream_sku_code: string
  upstream_spec_values: Record<string, string>
  upstream_price: string
  effective_cost: string
  upstream_stock: number
  already_in_pool: boolean
}

export interface SupplyPoolLeg {
  id: number
  plan_id: number
  leg_seq: number
  source_id: number
  connection_id: number
  upstream_product_id: number
  upstream_sku_id: number
  tier: number
  quantity: number
  expected_unit_cost: string | number
  downstream_order_no: string
  upstream_order_id: number
  upstream_order_no: string
  upstream_amount: string | number
  upstream_currency: string
  status: string
  payload: string
  error_message: string
  retry_count: number
  created_at: string
  updated_at: string
}

export interface SupplyPoolPlan {
  id: number
  local_order_id: number
  local_order_no: string
  product_id: number
  local_sku_id: number
  total_quantity: number
  local_auto_quantity: number
  local_auto_payload: string
  manual_append_quantity: number
  manual_append_payload: string
  local_sell_unit: string | number
  local_sell_total: string | number
  min_profit_total: string | number
  locked_cost_total: string | number
  currency: string
  status: string
  shortage_reason: string
  decision_snapshot_json?: string
  next_leg_seq: number
  legs?: SupplyPoolLeg[]
  created_at: string
  updated_at: string
}

export interface ProductAgentSKUMatrixRow {
  local_sku: SupplyPoolLocalSKUView
  pooled: boolean
  effective_cost: string
  visible_stock: number
  unlimited_stock: boolean
  tier_prices: AgentTierPrice[]
}

export interface ProductAgentMatrixView {
  product: SupplyPoolLocalProductView
  tiers: AgentTier[]
  items: ProductAgentSKUMatrixRow[]
}

export type AgentOperationsWindow = 'today' | '7d' | '30d' | 'all'

export interface AgentTierCountItem {
  tier_id: number
  slug: string
  name: Record<string, string>
  count: number
}

export interface AgentOpsKPI {
  window: string
  net_gmv: string
  site_share_pct: string
  valid_order_count: number
  refund_order_count: number
  net_profit: string
  profit_margin_pct: string
  total_wallet_float: string
  low_balance_agent_count: number
  active_buyer_count: number
  approved_agent_count: number
  dormant_agent_count: number
  callback_success_pct: string
  tier_distribution: AgentTierCountItem[]
}

export interface AgentOpsTopSKU {
  product_id: number
  sku_id: number
  sku_code: string
  product_title: Record<string, string>
  spec_values: Record<string, string>
  order_count: number
  units: number
  net_gmv: string
  net_profit: string
}

export interface AgentOpsLowBalanceSignal {
  credential_id: number
  user_id: number
  display_name: string
  email: string
  wallet_balance: string
  daily_avg_7d: string
  orders_7d: number
}

export interface AgentOpsPendingManualSignal {
  order_id: number
  order_no: string
  credential_id: number
  user_id: number
  agent_email: string
  product_title: Record<string, string>
  spec_values: Record<string, string>
  quantity?: number
  is_mto_backorder?: boolean
  amount: string
  paid_at?: string
}

export interface SKUAgentExposureItemPayload {
  sku_id: number
  upstream_enabled?: boolean
  agent_display_name?: string
  stock_policy?: 'hide_allow_backorder' | 'show_strict_cap' | string
  redemption_url_override?: string
}

export interface SaveApiCredentialPolicyPayload {
  min_spend_or_recharge_amount: number
  api_doc_url: string
  agent_workspace_enabled?: boolean
  default_redemption_url?: string
  announcement_enabled?: boolean
  announcement_title?: string
  announcement_markdown?: string
}

export interface CardBatchCostRecord {
  id: number
  batch_id: number
  unit_cost: string | number
  currency: string
  cost_confirmed: boolean
}

export interface AgentOpsNearUpgradeSignal {
  credential_id: number
  user_id: number
  display_name: string
  email: string
  progress_basis: string
  next_tier_name: Record<string, string>
  next_tier_threshold: string
  remaining_amount: string
  progress_pct: number
}

export interface AgentOpsSignals {
  low_balance_agents: AgentOpsLowBalanceSignal[]
  pending_manual_orders: AgentOpsPendingManualSignal[]
  pending_manual_total: number
  near_upgrade_agents: AgentOpsNearUpgradeSignal[]
}

export interface AgentOpsSKUTag {
  sku_id: number
  product_title: Record<string, string>
  spec_values: Record<string, string>
  sku_code: string
  units: number
}

export interface AgentOpsLedgerRow {
  id: number
  user_id: number
  display_name: string
  email: string
  api_key: string
  status: string
  is_active: boolean
  ip_whitelist: string[]
  override_agent_tier_id?: number | null
  approved_at?: string
  created_at: string
  last_used_at?: string
  effective_tier_id: number
  effective_tier_name: Record<string, string>
  is_tier_locked: boolean
  next_tier_name?: Record<string, string>
  next_tier_threshold?: string
  progress_basis: string
  remaining_to_next?: string
  progress_pct: number
  wallet_balance: string
  total_spent: string
  total_recharged: string
  is_low_balance: boolean
  is_dormant: boolean
  window_orders: number
  window_refund_orders: number
  window_net_gmv: string
  window_net_profit: string
  window_margin_pct: string
  all_time_orders: number
  all_time_net_gmv: string
  orders_7d: number
  last_order_at?: string
  top_sku_tags: AgentOpsSKUTag[]
}

export interface AgentOperationsOverview {
  kpi: AgentOpsKPI
  top_skus: AgentOpsTopSKU[]
  signals: AgentOpsSignals
  agents: AgentOpsLedgerRow[]
}

export interface AgentOpsDailyPoint {
  date: string
  orders: number
  net_gmv: string
}

export interface AgentOpsSKUBreakdown {
  product_id: number
  sku_id: number
  sku_code: string
  product_title: Record<string, string>
  spec_values: Record<string, string>
  orders: number
  units: number
  avg_unit_price: string
  net_gmv: string
  net_profit: string
}

export interface AgentOpsRecentOrder {
  order_id: number
  order_no: string
  downstream_order_no?: string
  product_title: Record<string, string>
  spec_values: Record<string, string>
  quantity: number
  net_amount: string
  status: string
  callback_status: string
  paid_at?: string
  created_at: string
}

export interface AgentOperationDetail {
  agent: AgentOpsLedgerRow
  orders_30d: number
  net_gmv_30d: string
  net_profit_30d: string
  trend_14d: AgentOpsDailyPoint[]
  sku_breakdown: AgentOpsSKUBreakdown[]
  recent_orders: AgentOpsRecentOrder[]
}

export interface SaveAgentTierPayload {
  name: Record<string, string>
  slug: string
  sort_order: number
  spend_threshold: number
  recharge_threshold: number
  default_discount_rate: number
  is_active?: boolean
}

export interface SaveAgentTierPriceItemPayload {
  agent_tier_id: number
  sku_id: number
  pricing_mode: 'fixed' | 'cost_markup'
  fixed_price: number
  markup_percent: number
  markup_fixed: number
  rounding_mode: 'none' | 'ceil_tenth' | 'ceil_int'
  min_price: number
}

export interface ClearAgentTierPriceItemPayload {
  agent_tier_id: number
  sku_id: number
}

export interface SaveSupplyPoolSKUPolicyPayload {
  enabled: boolean
  prefer_local_auto_stock: boolean
  pricing_enabled: boolean
  markup_percent: number
  markup_fixed: number
  rounding_mode: string
  min_price: number
  min_unit_profit: number
  agent_stock_ratio: number
  apply_price_now: boolean
}

export interface BatchSaveSupplyPoolPolicyPayload {
  local_sku_ids: number[]
  enabled?: boolean
  prefer_local_auto_stock?: boolean
  pricing_enabled?: boolean
  markup_percent?: number
  markup_fixed?: number
  rounding_mode?: string
  min_price?: number
  min_unit_profit?: number
  agent_stock_ratio?: number
  apply_price_now: boolean
}

export function createMaimenAdminAPI(api: typeof ApiClient) {
  return {
    // 智能供货池、代理定价、MTO 发货与批次/单笔成本快照
    getSupplyPoolProduct: (productId: number) => api.get(`/admin/supply-pool/products/${productId}`),
    saveSupplyPoolPayloadRule: (productId: number, data: { enabled: boolean; rules_json: string }) =>
      api.put(`/admin/supply-pool/products/${productId}/payload-rule`, data),
    saveSupplyPoolSKUPolicy: (skuId: number, data: SaveSupplyPoolSKUPolicyPayload) =>
      api.put(`/admin/supply-pool/skus/${skuId}`, data),
    batchSaveSupplyPoolPolicy: (data: BatchSaveSupplyPoolPolicyPayload) =>
      api.post('/admin/supply-pool/skus/batch-policy', data),
    addSupplyPoolSource: (
      skuId: number,
      data: { connection_id: number; upstream_product_id: number; upstream_sku_id: number; tier: number; enabled?: boolean },
    ) => api.post(`/admin/supply-pool/skus/${skuId}/sources`, data),
    updateSupplyPoolSource: (id: number, data: { tier: number; enabled: boolean }) =>
      api.put(`/admin/supply-pool/sources/${id}`, data),
    removeSupplyPoolSource: (id: number) => api.delete(`/admin/supply-pool/sources/${id}`),
    searchSupplyPoolCandidates: (params: { local_sku_id?: number; connection_id?: number; keyword?: string }) =>
      api.get('/admin/supply-pool/candidates', { params }),
    syncSupplyPool: (data?: { local_sku_id?: number }) => api.post('/admin/supply-pool/sync', data || {}),
    getSupplyPoolPlans: (params?: Record<string, unknown>) => api.get('/admin/supply-pool/plans', { params }),
    getSupplyPoolPlan: (id: number) => api.get(`/admin/supply-pool/plans/${id}`),
    retrySupplyPoolShortage: (id: number) => api.post(`/admin/supply-pool/plans/${id}/retry`),
    manualFillSupplyPoolShortage: (id: number, data: { payload: string }) =>
      api.post(`/admin/supply-pool/plans/${id}/manual-fill`, data),
    partialDeliverSupplyPoolShortage: (id: number, data?: { remark?: string }) =>
      api.post(`/admin/supply-pool/plans/${id}/partial-deliver`, data || {}),
    getSupplyPoolProductBadges: () => api.get('/admin/supply-pool/product-badges'),
    getAgentTiers: (params?: { only_active?: boolean }) => api.get('/admin/supply-pool/agent-tiers', { params }),
    createAgentTier: (data: SaveAgentTierPayload) => api.post('/admin/supply-pool/agent-tiers', data),
    updateAgentTier: (id: number, data: SaveAgentTierPayload) => api.put(`/admin/supply-pool/agent-tiers/${id}`, data),
    deleteAgentTier: (id: number) => api.delete(`/admin/supply-pool/agent-tiers/${id}`),
    getProductAgentMatrix: (productId: number) => api.get(`/admin/supply-pool/agent-matrix/${productId}`),
    saveProductAgentPrices: (
      productId: number,
      data: { items: SaveAgentTierPriceItemPayload[]; clears: ClearAgentTierPriceItemPayload[] },
    ) => api.post(`/admin/supply-pool/agent-matrix/${productId}/prices`, data),
    setProductAgentExposure: (
      productId: number,
      data: {
        upstream_enabled?: boolean
        sku_enabled?: Record<number, boolean>
        sku_policies?: SKUAgentExposureItemPayload[]
      },
    ) => api.put(`/admin/supply-pool/agent-matrix/${productId}/exposure`, data),
    batchSetProductsAgentExposure: (data: { product_ids: number[]; upstream_enabled: boolean }) =>
      api.post('/admin/supply-pool/agent-exposure/batch', data),
    getOrderTrace: (orderId: number) => api.get(`/admin/supply-pool/order-trace/${orderId}`),
    getAgentOperations: (params?: { window?: AgentOperationsWindow }) =>
      api.get('/admin/supply-pool/agent-operations', { params }),
    getAgentOperationDetail: (credentialId: number) =>
      api.get(`/admin/supply-pool/agent-operations/${credentialId}`),
    getApiCredentialPolicy: () => api.get('/admin/supply-pool/credential-policy'),
    saveApiCredentialPolicy: (data: SaveApiCredentialPolicyPayload) =>
      api.put('/admin/supply-pool/credential-policy', data),
    deliverMTOOrder: (orderId: number, data: { payload: string; unit_cost: number }) =>
      api.post(`/admin/supply-pool/mto-orders/${orderId}/deliver`, data),
    getCardBatchCosts: (batchIds: number[]) =>
      api.get('/admin/supply-pool/batch-costs', {
        params: { batch_ids: batchIds.join(',') },
      }),
    saveCardBatchCost: (batchId: number, data: { unit_cost: number; confirmed?: boolean }) =>
      api.put(`/admin/supply-pool/batch-costs/${batchId}`, data),
    getOrderCostOverride: (orderId: number) => api.get(`/admin/supply-pool/orders/${orderId}/cost-override`),
    saveOrderCostOverride: (orderId: number, data: { total_cost: number; note?: string; clear_override?: boolean }) =>
      api.put(`/admin/supply-pool/orders/${orderId}/cost-override`, data),
    getManualQuickFulfillConfig: (orderId: number) =>
      api.get(`/admin/manual-fulfillment/orders/${orderId}/quick-config`),
    quickDeliverManualOrder: (orderId: number, data: { sku_id: number; secret: string }) =>
      api.post(`/admin/manual-fulfillment/orders/${orderId}/quick-deliver`, data),

    // API 凭证代理扩展方法
    grantApiCredential: (data: {
      user_id?: number
      email?: string
      override_agent_tier_id?: number | null
      ip_whitelist?: string[]
    }) => api.post('/admin/api-credentials/grant', data),
    updateApiCredentialAgentTier: (id: number, data: { override_agent_tier_id: number | null }) =>
      api.put(`/admin/api-credentials/${id}/agent-tier`, data),
    updateApiCredentialIPWhitelist: (id: number, data: { ip_whitelist: string[] }) =>
      api.put(`/admin/api-credentials/${id}/ip-whitelist`, data),
  }
}
