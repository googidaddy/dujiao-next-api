import { api } from './client'
import type {
  AdminCategory,
  AdminProduct,
  AdminFulfillment,
  AdminCardSecret,
  AdminCoupon,
  AdminMemberLevel,
  AdminMemberLevelPrice,
  AdminPromotion,
  AdminWholesalePrice,
  AdminBanner,
  AdminPost,
  AdminPaymentChannel,
  AdminUser,
  AdminSiteConnection,
  AdminResellerProfileApprovePayload,
  AdminResellerProfileUpdatePayload,
  AdminResellerProductSettingUpdatePayload,
  AdminResellerReasonPayload,
  AdminResellerSiteConfigPayload,
  AdminResellerSystemDomainPayload,
  AgentTier,
  AgentTierPrice,
} from './types'

export interface CaptchaPayload {
  captcha_id?: string
  captcha_code?: string
  turnstile_token?: string
}

export interface AdminLoginRequest {
  username: string
  password: string
  captcha_payload?: CaptchaPayload
}

export interface AdminLoginPasswordResponse {
  requires_totp: false
  token: string
  user: {
    id: number
    username: string
  }
  expires_at: string
}

export interface AdminLoginChallengeResponse {
  requires_totp: true
  challenge_token: string
  challenge_expires_at: string
}

export type AdminLoginResponse = AdminLoginPasswordResponse | AdminLoginChallengeResponse

export interface TwoFAStatus {
  enabled: boolean
  enabled_at?: string
  recovery_codes_remaining: number
  recovery_codes_total: number
}

export interface SetupTwoFAResponse {
  secret: string
  otpauth_url: string
  expires_at: string
}

export interface EnableTwoFAResponse {
  enabled_at: string
  recovery_codes: string[]
}

export interface Verify2FAPayload {
  challenge_token: string
  code?: string
  recovery_code?: string
}

export interface AdminAuthzPolicy {
  subject: string
  object: string
  action: string
}

export interface AdminAuthzRole {
  role: string
  immutable: boolean
}

export interface AdminAuthzMeResponse {
  admin_id: number
  is_super: boolean
  roles: string[]
  policies: AdminAuthzPolicy[]
}

export interface AdminAuthzAdmin {
  id: number
  username: string
  is_super: boolean
  last_login_at?: string
  created_at?: string
  roles?: string[]
  totp_enabled?: boolean
  totp_enabled_at?: string
}

export interface AuthzCreateAdminRequest {
  username: string
  password: string
  is_super?: boolean
}

export interface AdminAPIToken {
  id: number
  admin_id: number
  name: string
  ip_whitelist: string[]
  expires_at: string
  last_used_at: string | null
  revoked_at: string | null
  created_at: string
  status: 'active' | 'expired' | 'revoked' | 'invalidated'
}

export interface CreateAdminAPITokenRequest {
  name: string
  expires_at: string
  ip_whitelist: string[]
}

export interface AuthzUpdateAdminRequest {
  username?: string
  password?: string
  is_super?: boolean
}

export interface AdminAuthzAuditLog {
  id: number
  operator_admin_id: number
  operator_username: string
  target_admin_id?: number
  target_username: string
  action: string
  role: string
  object: string
  method: string
  request_id: string
  detail: Record<string, unknown>
  created_at: string
}

export interface AdminPermissionCatalogItem {
  module: string
  method: string
  object: string
  permission: string
}

export interface AdminWalletAccount {
  id: number
  user_id: number
  balance: string
  created_at: string
  updated_at: string
}

export interface AdminWalletTransaction {
  id: number
  user_id: number
  order_id?: number | null
  type: string
  direction: string
  amount: string
  balance_before: string
  balance_after: string
  currency: string
  reference: string
  remark: string
  created_at: string
  updated_at: string
}

export interface AdminWalletRechargeUser {
  id: number
  email: string
  display_name: string
}

export interface AdminWalletRecharge {
  id: number
  recharge_no: string
  client_ip?: string
  refunded_amount?: string
  user_id: number
  payment_id: number
  channel_id: number
  provider_type: string
  channel_type: string
  interaction_mode: string
  amount: string
  payable_amount: string
  fee_rate: string
  fee_amount: string
  currency: string
  status: string
  remark?: string
  paid_at?: string
  created_at: string
  updated_at: string
  channel_name?: string
  payment_status?: string
  user?: AdminWalletRechargeUser
}

export interface AdminAdjustWalletPayload {
  amount: string
  operation?: 'add' | 'subtract'
  currency?: string
  remark: string
}

export interface AdminRefundToWalletPayload {
  amount: string
  remark?: string
}

export interface AdminManualRefundPayload {
  amount: string
  remark?: string
  payment_fee_refunded?: boolean
}

export interface AdminManualConfirmPaymentPayload {
  payment_id: number
  provider_ref?: string
  remark?: string
}

export interface AdminUpdateRefundPaymentFeePayload {
  payment_fee_refunded: boolean
}

export interface AdminBatchCardSecretStatusPayload {
  ids?: number[]
  batch_id?: number
  filter?: AdminCardSecretQueryPayload
  status: 'available' | 'reserved' | 'used'
}

export interface AdminBatchCardSecretDeletePayload {
  ids?: number[]
  batch_id?: number
  filter?: AdminCardSecretQueryPayload
}

export interface AdminExportCardSecretsPayload {
  ids?: number[]
  batch_id?: number
  filter?: AdminCardSecretQueryPayload
  format: 'txt' | 'csv'
}

export interface AdminExportAvailableCardSecretsPayload {
  product_id: number
  sku_id?: number
  batch_id?: number
  limit: number
  format: 'txt' | 'csv'
  delete_after_export?: boolean
}

export interface AdminCardSecretQueryPayload {
  product_id?: number
  sku_id?: number
  batch_id?: number
  status?: string
  secret?: string
  batch_no?: string
}

export type AdminGiftCardStatus = 'active' | 'redeemed' | 'disabled'

export interface AdminGenerateGiftCardsPayload {
  name: string
  quantity: number
  amount: string
  expires_at?: string
}

export interface AdminUpdateGiftCardPayload {
  name?: string
  status?: Exclude<AdminGiftCardStatus, 'redeemed'>
  expires_at?: string
}

export interface AdminBatchGiftCardStatusPayload {
  ids: number[]
  status: 'active' | 'disabled'
}

export interface AdminExportGiftCardsPayload {
  ids: number[]
  format: 'txt' | 'csv'
}

export interface AdminGenerateInviteCodesPayload {
  quantity: number
  code?: string
  max_uses: number
  expires_at?: string
  note?: string
}

export interface AdminUpdateInviteCodePayload {
  max_uses?: number
  expires_at?: string
  status?: 'active' | 'disabled'
  note?: string
}

export interface AdminAffiliateSetting {
  enabled: boolean
  commission_rate: number
  confirm_days: number
  min_withdraw_amount: number
  withdraw_channels: string[]
}

export interface ComplianceStatus {
  acknowledged: boolean
  acknowledged_at?: string
  acknowledged_by_admin_id?: number
  acknowledged_by_username?: string
  version?: string
}

export interface ComplianceAcknowledgePayload {
  segment1: string
  segment2: string
  segment3: string
}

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

export interface SupplyPoolOverview {
  product: SupplyPoolLocalProductView
  items: SupplyPoolSKUItem[]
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

export const adminAPI = {
  login: (data: AdminLoginRequest) => api.post('/admin/login', data),
  verify2FA: (data: Verify2FAPayload) => api.post('/admin/login/verify-2fa', data),
  // 合规声明
  getComplianceStatus: () => api.get('/admin/compliance/status'),
  acknowledgeCompliance: (data: ComplianceAcknowledgePayload) =>
    api.post('/admin/compliance/acknowledge', data),
  get2FAStatus: () => api.get('/admin/2fa/status'),
  setup2FA: () => api.post('/admin/2fa/setup', {}),
  enable2FA: (data: { code: string }) => api.post('/admin/2fa/enable', data),
  disable2FA: (data: { code?: string; recovery_code?: string }) => api.post('/admin/2fa/disable', data),
  regenerateRecoveryCodes: (data: { code: string }) => api.post('/admin/2fa/recovery-codes/regenerate', data),
  resetAdmin2FA: (id: number) => api.post(`/admin/authz/admins/${id}/2fa/reset`, {}),
  getAuthzMe: () => api.get('/admin/authz/me'),
  listAuthzRoles: () => api.get('/admin/authz/roles', { params: { include_metadata: true } }),
  listAuthzAdmins: () => api.get("/admin/authz/admins"),
  listAdminAPITokens: (id: number) => api.get(`/admin/authz/admins/${id}/api-tokens`),
  createAdminAPIToken: (id: number, data: CreateAdminAPITokenRequest) => api.post(`/admin/authz/admins/${id}/api-tokens`, data),
  revokeAdminAPIToken: (id: number, tokenId: number) => api.delete(`/admin/authz/admins/${id}/api-tokens/${tokenId}`),
  rotateAdminAPIToken: (id: number, tokenId: number) => api.post(`/admin/authz/admins/${id}/api-tokens/${tokenId}/rotate`),
  createAuthzAdmin: (data: AuthzCreateAdminRequest) => api.post("/admin/authz/admins", data),
  updateAuthzAdmin: (id: number, data: AuthzUpdateAdminRequest) => api.put(`/admin/authz/admins/${id}`, data),
  deleteAuthzAdmin: (id: number) => api.delete(`/admin/authz/admins/${id}`),
  listAuthzAuditLogs: (params?: Record<string, unknown>) => api.get("/admin/authz/audit-logs", { params }),
  listAuthzPermissionCatalog: () => api.get("/admin/authz/permissions/catalog"),
  createAuthzRole: (data: { role: string }) => api.post('/admin/authz/roles', data),
  deleteAuthzRole: (role: string) => api.delete(`/admin/authz/roles/${encodeURIComponent(role)}`),
  getAuthzRolePolicies: (role: string) => api.get(`/admin/authz/roles/${encodeURIComponent(role)}/policies`),
  grantAuthzPolicy: (data: { role: string; object: string; action: string }) => api.post('/admin/authz/policies', data),
  revokeAuthzPolicy: (data: { role: string; object: string; action: string }) => api.delete('/admin/authz/policies', { data }),
  getAuthzAdminRoles: (id: number) => api.get(`/admin/authz/admins/${id}/roles`),
  setAuthzAdminRoles: (id: number, data: { roles: string[] }) => api.put(`/admin/authz/admins/${id}/roles`, data),
  upload: (formData: FormData, scene = 'common') => {
    const payload = new FormData()
    formData.forEach((value, key) => {
      payload.append(key, value)
    })
    payload.append('scene', scene)
    return api.post('/admin/upload', payload)
  },
  // 素材管理
  getMedia: (params?: Record<string, unknown>) => api.get('/admin/media', { params }),
  updateMedia: (id: number, data: { name: string }) => api.put(`/admin/media/${id}`, data),
  deleteMedia: (id: number) => api.delete(`/admin/media/${id}`),
  batchDeleteMedia: (ids: number[]) => api.post('/admin/media/batch-delete', { ids }),

  getProducts: (params?: Record<string, unknown>) => api.get('/admin/products', { params }),
  getProduct: (id: number) => api.get(`/admin/products/${id}`),
  createProduct: (data: Partial<AdminProduct>) => api.post('/admin/products', data),
  updateProduct: (id: number, data: Partial<AdminProduct>) => api.put(`/admin/products/${id}`, data),
  patchProduct: (id: number, data: { is_active?: boolean; sort_order?: number; category_id?: number }) => api.patch(`/admin/products/${id}`, data),
  updateProductWholesalePrices: (id: number, data: { wholesale_prices: AdminWholesalePrice[] }) =>
    api.patch(`/admin/products/${id}/wholesale-prices`, data),
  deleteProduct: (id: number) => api.delete(`/admin/products/${id}`),
  batchUpdateProductStatus: (ids: number[], isActive: boolean) => api.post('/admin/products/batch-status', { ids, is_active: isActive }),
  batchUpdateProductCategory: (ids: number[], categoryId: number) => api.post('/admin/products/batch-category', { ids, category_id: categoryId }),
  batchUpdateProductStockDisplay: (ids: number[], stockDisplayMode: string) =>
    api.post('/admin/products/batch-stock-display', { ids, stock_display_mode: stockDisplayMode }),
  batchUpdateProductPurchaseType: (ids: number[], purchaseType: string) =>
    api.post('/admin/products/batch-purchase-type', { ids, purchase_type: purchaseType }),
  batchDeleteProducts: (ids: number[]) => api.post('/admin/products/batch-delete', { ids }),
  getCategories: (params?: Record<string, unknown>) => api.get('/admin/categories', { params }),
  createCategory: (data: Partial<AdminCategory>) => api.post('/admin/categories', data),
  updateCategory: (id: number, data: Partial<AdminCategory>) => api.put(`/admin/categories/${id}`, data),
  patchCategoryActive: (id: number, isActive: boolean) => api.patch(`/admin/categories/${id}/active`, { is_active: isActive }),
  deleteCategory: (id: number) => api.delete(`/admin/categories/${id}`),
  getPosts: (params?: Record<string, unknown>) => api.get('/admin/posts', { params }),
  getPost: (id: number) => api.get(`/admin/posts/${id}`),
  createPost: (data: Partial<AdminPost> & { product_ids?: number[] }) => api.post('/admin/posts', data),
  updatePost: (id: number, data: Partial<AdminPost> & { product_ids?: number[] }) => api.put(`/admin/posts/${id}`, data),
  deletePost: (id: number) => api.delete(`/admin/posts/${id}`),
  getPostRelatedProducts: (id: number) => api.get(`/admin/posts/${id}/products`),
  getBanners: (params?: Record<string, unknown>) => api.get('/admin/banners', { params }),
  getBanner: (id: number) => api.get(`/admin/banners/${id}`),
  createBanner: (data: Partial<AdminBanner>) => api.post('/admin/banners', data),
  updateBanner: (id: number, data: Partial<AdminBanner>) => api.put(`/admin/banners/${id}`, data),
  deleteBanner: (id: number) => api.delete(`/admin/banners/${id}`),
  getSettings: (params?: Record<string, unknown>) => api.get('/admin/settings', { params }),
  updateSettings: (data: Record<string, unknown>) => api.put('/admin/settings', data),
  getHomeAnnouncement: () => api.get('/admin/settings', { params: { key: 'home_announcement' } }),
  updateHomeAnnouncement: (value: Record<string, unknown>) => api.put('/admin/settings', { key: 'home_announcement', value }),
  getSMTPSettings: () => api.get('/admin/settings/smtp'),
  updateSMTPSettings: (data: Record<string, unknown>) => api.put('/admin/settings/smtp', data),
  testSMTPSettings: (data: Record<string, unknown>) => api.post('/admin/settings/smtp/test', data),
  getCaptchaSettings: () => api.get('/admin/settings/captcha'),
  updateCaptchaSettings: (data: Record<string, unknown>) => api.put('/admin/settings/captcha', data),
  getTelegramAuthSettings: () => api.get('/admin/settings/telegram-auth'),
  updateTelegramAuthSettings: (data: Record<string, unknown>) => api.put('/admin/settings/telegram-auth', data),
  getGoogleAuthSettings: () => api.get('/admin/settings/google-auth'),
  updateGoogleAuthSettings: (data: Record<string, unknown>) => api.put('/admin/settings/google-auth', data),
  getOrderEmailTemplateSettings: () => api.get('/admin/settings/order-email-template'),
  updateOrderEmailTemplateSettings: (data: Record<string, unknown>) => api.put('/admin/settings/order-email-template', data),
  resetOrderEmailTemplateSettings: () => api.post('/admin/settings/order-email-template/reset'),
  getNotificationCenterSettings: () => api.get('/admin/settings/notification-center'),
  updateNotificationCenterSettings: (data: Record<string, unknown>) => api.put('/admin/settings/notification-center', data),
  listNotificationLogs: (params?: Record<string, unknown>) => api.get('/admin/settings/notification-center/logs', { params }),
  testNotificationCenterSettings: (data: Record<string, unknown>) => api.post('/admin/settings/notification-center/test', data),
  getAffiliateSettings: () => api.get('/admin/settings/affiliate'),
  updateAffiliateSettings: (data: AdminAffiliateSetting) => api.put('/admin/settings/affiliate', data),
  getPublicConfig: () => api.get('/public/config'),
  getImageCaptcha: () => api.get('/public/captcha/image'),
  getSystemVersion: () => api.get('/admin/system/version'),
  checkSystemUpdate: (params?: { owner?: string; repo?: string }) =>
    api.get('/admin/system/version/check', { params }),
  getUpdateCapability: () => api.get('/admin/system/update/capability'),
  getUpdateStatus: () => api.get('/admin/system/update/status'),
  startSystemUpdate: () => api.post('/admin/system/update/start'),
  // force：迁移已开始或元数据不可信时，确认风险后强制回滚
  rollbackSystemUpdate: (data?: { force?: boolean }) =>
    api.post('/admin/system/update/rollback', data ?? {}),
  restartSystemService: () => api.post('/admin/system/restart'),
  getDashboardOverview: (params?: Record<string, unknown>) => api.get('/admin/dashboard/overview', { params }),
  getDashboardTrends: (params?: Record<string, unknown>) => api.get('/admin/dashboard/trends', { params }),
  getDashboardRankings: (params?: Record<string, unknown>) => api.get('/admin/dashboard/rankings', { params }),
  getDashboardInventoryAlerts: () => api.get('/admin/dashboard/inventory-alerts'),
  updatePassword: (data: { old_password: string; new_password: string }) => api.put('/admin/password', data),
  getOrders: (params?: Record<string, unknown>) => api.get('/admin/orders', { params }),
  getOrder: (id: number) => api.get(`/admin/orders/${id}`),
  updateOrderStatus: (id: number, data: { status: string }) => api.patch(`/admin/orders/${id}`, data),
  createFulfillment: (data: Partial<AdminFulfillment>) => api.post('/admin/fulfillments', data),
  downloadFulfillment: (orderId: number) => api.get(`/admin/orders/${orderId}/fulfillment/download`, { blob: true }),
  getPayments: (params?: Record<string, unknown>) => api.get('/admin/payments', { params }),
  getPayment: (id: number) => api.get(`/admin/payments/${id}`),
  exportPayments: (params?: Record<string, unknown>) => api.get('/admin/payments/export', { params, blob: true }),
  createPaymentChannel: (data: Partial<AdminPaymentChannel>) => api.post('/admin/payment-channels', data),
  getPaymentChannels: (params?: Record<string, unknown>) => api.get('/admin/payment-channels', { params }),
  getPaymentChannel: (id: number) => api.get(`/admin/payment-channels/${id}`),
  testWechatPayPublicKey: (id: number) => api.post(`/admin/payment-channels/${id}/wechatpay-public-key-test`, {}),
  updatePaymentChannel: (id: number, data: Partial<AdminPaymentChannel>) => api.put(`/admin/payment-channels/${id}`, data),
  deletePaymentChannel: (id: number) => api.delete(`/admin/payment-channels/${id}`),
  getUsers: (params?: Record<string, unknown>) => api.get('/admin/users', { params }),
  getUserLoginLogs: (params?: Record<string, unknown>) => api.get('/admin/user-login-logs', { params }),
  getUser: (id: number) => api.get(`/admin/users/${id}`),
  getUserWallet: (id: number) => api.get(`/admin/users/${id}/wallet`),
  getUserWalletTransactions: (id: number, params?: Record<string, unknown>) =>
    api.get(`/admin/users/${id}/wallet/transactions`, { params }),
  getWalletRecharge: (id: number) => api.get(`/admin/wallet/recharges/${id}`),
  manualConfirmRecharge: (id: number, payload: { payment_id: number; provider_ref?: string; remark?: string }) => api.post(`/admin/wallet/recharges/${id}/manual-confirm-payment`, payload),
  manualRefundRecharge: (id: number, payload: { amount: string; remark?: string; request_id: string; payment_fee_refunded: boolean }) => api.post(`/admin/wallet/recharges/${id}/manual-refund`, payload),

  getWalletRecharges: (params?: Record<string, unknown>) =>
    api.get('/admin/wallet/recharges', { params }),
  adjustUserWallet: (id: number, data: AdminAdjustWalletPayload) =>
    api.post(`/admin/users/${id}/wallet/adjust`, data),
  updateUser: (id: number, data: Partial<AdminUser>) => api.put(`/admin/users/${id}`, data),
  unbindUserTelegram: (id: number) => api.delete(`/admin/users/${id}/oauth/telegram`),
  unbindUserGoogle: (id: number) => api.delete(`/admin/users/${id}/oauth/google`),
  resetUser2FA: (id: number) => api.delete(`/admin/users/${id}/2fa`),
  batchUpdateUserStatus: (data: { user_ids: number[]; status: string }) => api.put('/admin/users/batch-status', data),
  getUserCouponUsages: (id: number, params?: Record<string, unknown>) => api.get(`/admin/users/${id}/coupon-usages`, { params }),
  getAffiliateUsers: (params?: Record<string, unknown>) => api.get('/admin/affiliates/users', { params }),
  updateAffiliateUserStatus: (id: number, data: { status: string }) =>
    api.patch(`/admin/affiliates/users/${id}/status`, data),
  batchUpdateAffiliateUserStatus: (data: { profile_ids: number[]; status: string }) =>
    api.patch('/admin/affiliates/users/batch-status', data),
  getAffiliateCommissions: (params?: Record<string, unknown>) => api.get('/admin/affiliates/commissions', { params }),
  getAffiliateWithdraws: (params?: Record<string, unknown>) => api.get('/admin/affiliates/withdraws', { params }),
  rejectAffiliateWithdraw: (id: number, data: { reason?: string }) => api.post(`/admin/affiliates/withdraws/${id}/reject`, data),
  payAffiliateWithdraw: (id: number) => api.post(`/admin/affiliates/withdraws/${id}/pay`, {}),
  getResellerOperationsOverview: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/operations/overview', { params }),
  getResellerOperationsFinance: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/operations/finance', { params }),
  getResellerLedgerEntries: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/ledger-entries', { params }),
  getResellerBalanceAccounts: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/balance-accounts', { params }),
  getResellerWithdraws: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/withdraws', { params }),
  rejectResellerWithdraw: (id: number, data: { reason?: string }) =>
    api.post(`/admin/resellers/withdraws/${id}/reject`, data),
  payResellerWithdraw: (id: number) =>
    api.post(`/admin/resellers/withdraws/${id}/pay`, {}),
  getResellerProfiles: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/profiles', { params }),
  getResellerProfile: (id: number) =>
    api.get(`/admin/resellers/profiles/${id}`),
  updateResellerProfile: (id: number, data: AdminResellerProfileUpdatePayload) =>
    api.put(`/admin/resellers/profiles/${id}`, data),
  assignResellerSystemDomain: (id: number, data: AdminResellerSystemDomainPayload) =>
    api.put(`/admin/resellers/profiles/${id}/system-domain`, data),
  approveResellerProfile: (id: number, data: AdminResellerProfileApprovePayload) =>
    api.post(`/admin/resellers/profiles/${id}/approve`, data),
  rejectResellerProfile: (id: number, data: AdminResellerReasonPayload) =>
    api.post(`/admin/resellers/profiles/${id}/reject`, data),
  disableResellerProfile: (id: number, data: AdminResellerReasonPayload) =>
    api.post(`/admin/resellers/profiles/${id}/disable`, data),
  restoreResellerProfile: (id: number) =>
    api.post(`/admin/resellers/profiles/${id}/restore`, {}),
  getResellerDomains: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/domains', { params }),
  approveResellerDomain: (id: number) =>
    api.post(`/admin/resellers/domains/${id}/approve`, {}),
  disableResellerDomain: (id: number) =>
    api.post(`/admin/resellers/domains/${id}/disable`, {}),
  setPrimaryResellerDomain: (id: number) =>
    api.post(`/admin/resellers/domains/${id}/set-primary`, {}),
  getResellerSiteConfigs: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/site-configs', { params }),
  getResellerSiteConfig: (resellerId: number) =>
    api.get(`/admin/resellers/site-configs/${resellerId}`),
  updateResellerSiteConfig: (resellerId: number, data: AdminResellerSiteConfigPayload) =>
    api.put(`/admin/resellers/site-configs/${resellerId}`, data),
  resetResellerSiteConfig: (resellerId: number) =>
    api.post(`/admin/resellers/site-configs/${resellerId}/reset`, {}),
  getResellerProductSettings: (params?: Record<string, unknown>) =>
    api.get('/admin/resellers/product-settings', { params }),
  getResellerProductSetting: (resellerId: number, productId: number) =>
    api.get(`/admin/resellers/product-settings/${resellerId}/${productId}`),
  updateResellerProductSettings: (
    resellerId: number,
    productId: number,
    data: AdminResellerProductSettingUpdatePayload,
  ) => api.put(`/admin/resellers/product-settings/${resellerId}/${productId}`, data),
  previewResellerProductSettings: (
    resellerId: number,
    productId: number,
    data: AdminResellerProductSettingUpdatePayload,
  ) => api.post(`/admin/resellers/product-settings/${resellerId}/${productId}/preview`, data),
  resetResellerProductSetting: (resellerId: number, productId: number, skuId = 0) =>
    api.delete(`/admin/resellers/product-settings/${resellerId}/${productId}`, { params: { sku_id: skuId } }),
  refundOrderToWallet: (id: number, data: AdminRefundToWalletPayload) =>
    api.post(`/admin/orders/${id}/refund-to-wallet`, data),
  manualRefundOrder: (id: number, data: AdminManualRefundPayload) =>
    api.post(`/admin/orders/${id}/manual-refund`, data),
  manualConfirmOrderPayment: (id: number, data: AdminManualConfirmPaymentPayload) =>
    api.post(`/admin/orders/${id}/manual-confirm-payment`, data),
  getOrderRefunds: (params?: Record<string, unknown>) => api.get('/admin/order-refunds', { params }),
  getOrderRefund: (id: number) => api.get(`/admin/order-refunds/${id}`),
  updateOrderRefundPaymentFee: (id: number, data: AdminUpdateRefundPaymentFeePayload) =>
    api.patch(`/admin/order-refunds/${id}/payment-fee`, data),
  createCoupon: (data: Partial<AdminCoupon>) => api.post('/admin/coupons', data),
  getCoupons: (params?: Record<string, unknown>) => api.get('/admin/coupons', { params }),
  updateCoupon: (id: number, data: Partial<AdminCoupon>) => api.put(`/admin/coupons/${id}`, data),
  deleteCoupon: (id: number) => api.delete(`/admin/coupons/${id}`),
  generateGiftCards: (data: AdminGenerateGiftCardsPayload) =>
    api.post('/admin/gift-cards/generate', data),
  getGiftCards: (params?: Record<string, unknown>) => api.get('/admin/gift-cards', { params }),
  updateGiftCard: (id: number, data: AdminUpdateGiftCardPayload) => api.put(`/admin/gift-cards/${id}`, data),
  deleteGiftCard: (id: number) => api.delete(`/admin/gift-cards/${id}`),
  batchUpdateGiftCardStatus: (data: AdminBatchGiftCardStatusPayload) =>
    api.patch('/admin/gift-cards/batch-status', data),
  exportGiftCards: (data: AdminExportGiftCardsPayload) =>
    api.post('/admin/gift-cards/export', data, { blob: true }),
  generateInviteCodes: (data: AdminGenerateInviteCodesPayload) =>
    api.post('/admin/invite-codes/generate', data),
  getInviteCodes: (params?: Record<string, unknown>) => api.get('/admin/invite-codes', { params }),
  updateInviteCode: (id: number, data: AdminUpdateInviteCodePayload) => api.put(`/admin/invite-codes/${id}`, data),
  deleteInviteCode: (id: number) => api.delete(`/admin/invite-codes/${id}`),
  getInviteCodeUsers: (id: number, params?: Record<string, unknown>) =>
    api.get(`/admin/invite-codes/${id}/users`, { params }),
  createPromotion: (data: Partial<AdminPromotion>) => api.post('/admin/promotions', data),
  getPromotions: (params?: Record<string, unknown>) => api.get('/admin/promotions', { params }),
  updatePromotion: (id: number, data: Partial<AdminPromotion>) => api.put(`/admin/promotions/${id}`, data),
  deletePromotion: (id: number) => api.delete(`/admin/promotions/${id}`),

  // 会员等级
  getMemberLevels: (params?: Record<string, unknown>) => api.get('/admin/member-levels', { params }),
  createMemberLevel: (data: Partial<AdminMemberLevel>) => api.post('/admin/member-levels', data),
  updateMemberLevel: (id: number, data: Partial<AdminMemberLevel>) => api.put(`/admin/member-levels/${id}`, data),
  deleteMemberLevel: (id: number) => api.delete(`/admin/member-levels/${id}`),
  getMemberLevelPrices: (productId: number) => api.get('/admin/member-level-prices', { params: { product_id: productId } }),
  batchUpsertMemberLevelPrices: (data: { prices: Partial<AdminMemberLevelPrice>[] }) => api.post('/admin/member-level-prices/batch', data),
  deleteMemberLevelPrice: (id: number) => api.delete(`/admin/member-level-prices/${id}`),
  getUserProductPrices: (params: { user_id: number; page?: number; page_size?: number }) => api.get('/admin/member-user-prices', { params }),
  batchUpsertUserProductPrices: (data: { prices: { user_id: number; product_id: number; sku_id: number; price_amount: number }[] }) =>
    api.post('/admin/member-user-prices/batch', data),
  deleteUserProductPrice: (id: number) => api.delete(`/admin/member-user-prices/${id}`),
  setUserMemberLevel: (userId: number, memberLevelId: number) => api.put(`/admin/users/${userId}/member-level`, { member_level_id: memberLevelId }),
  backfillMemberLevels: () => api.post('/admin/member-levels/backfill'),
  createCardSecretBatch: (data: { product_id: number; sku_id?: number; name?: string; secrets: string[]; batch_no?: string; note?: string; deduplicate?: boolean }) => api.post('/admin/card-secrets/batch', data),
  importCardSecretCSV: (formData: FormData) =>
    api.post('/admin/card-secrets/import', formData),
  getCardSecrets: (params?: Record<string, unknown>) => api.get('/admin/card-secrets', { params }),
  updateCardSecret: (id: number, data: Partial<AdminCardSecret>) => api.put(`/admin/card-secrets/${id}`, data),
  batchUpdateCardSecretStatus: (data: AdminBatchCardSecretStatusPayload) =>
    api.patch('/admin/card-secrets/batch-status', data),
  batchDeleteCardSecrets: (data: AdminBatchCardSecretDeletePayload) =>
    api.post('/admin/card-secrets/batch-delete', data),
  exportCardSecrets: (data: AdminExportCardSecretsPayload) =>
    api.post('/admin/card-secrets/export', data, { blob: true }),
  exportAvailableCardSecrets: (data: AdminExportAvailableCardSecretsPayload) =>
    api.post('/admin/card-secrets/export-available', data, { blob: true }),
  getCardSecretStats: (params?: Record<string, unknown>) => api.get('/admin/card-secrets/stats', { params }),
  getCardSecretBatches: (params?: Record<string, unknown>) => api.get('/admin/card-secrets/batches', { params }),
  getCardSecretTemplate: () => api.get('/admin/card-secrets/template'),
  // Site Connections
  getSiteConnections: (params?: Record<string, unknown>) => api.get('/admin/site-connections', { params }),
  getSiteConnection: (id: number) => api.get(`/admin/site-connections/${id}`),
  createSiteConnection: (data: Partial<AdminSiteConnection>) => api.post('/admin/site-connections', data),
  updateSiteConnection: (id: number, data: Partial<AdminSiteConnection>) => api.put(`/admin/site-connections/${id}`, data),
  deleteSiteConnection: (id: number) => api.delete(`/admin/site-connections/${id}`),
  pingSiteConnection: (id: number) => api.post(`/admin/site-connections/${id}/ping`),
  updateSiteConnectionStatus: (id: number, data: { is_active?: boolean; status?: string }) => api.put(`/admin/site-connections/${id}/status`, data),
  reapplyConnectionMarkup: (id: number) => api.post(`/admin/site-connections/${id}/reapply-markup`),
  // Product Mappings
  getProductMappings: (params?: Record<string, unknown>) => api.get('/admin/product-mappings', { params }),
  getProductMapping: (id: number) => api.get(`/admin/product-mappings/${id}`),
  importUpstreamProduct: (data: Record<string, unknown>) => api.post('/admin/product-mappings/import', data),
  batchImportUpstreamProducts: (data: Record<string, unknown>) => api.post('/admin/product-mappings/batch-import', data),
  syncProductMapping: (id: number) => api.post(`/admin/product-mappings/${id}/sync`),
  updateProductMappingStatus: (id: number, data: { is_active: boolean }) => api.put(`/admin/product-mappings/${id}/status`, data),
  deleteProductMapping: (id: number) => api.delete(`/admin/product-mappings/${id}`),
  batchSyncProductMappings: (ids: number[]) => api.post('/admin/product-mappings/batch-sync', { ids }),
  batchUpdateProductMappingStatus: (ids: number[], isActive: boolean) => api.post('/admin/product-mappings/batch-status', { ids, is_active: isActive }),
  batchDeleteProductMappings: (ids: number[]) => api.post('/admin/product-mappings/batch-delete', { ids }),
  getUpstreamProducts: (params?: Record<string, unknown>) => api.get('/admin/upstream-products', { params }),
  getUpstreamCategories: (params: { connection_id: string }) => api.get('/admin/upstream-categories', { params }),
  getUpstreamCategoryCounts: (params: { connection_id: string }) => api.get('/admin/upstream-category-counts', { params }),
  batchImportByCategory: (data: Record<string, unknown>) => api.post('/admin/product-mappings/batch-import-by-category', data),
  // Procurement Orders
  getProcurementOrders: (params?: Record<string, unknown>) => api.get('/admin/procurement-orders', { params }),
  getProcurementOrderStats: (params?: Record<string, unknown>) => api.get('/admin/procurement-orders/stats', { params }),
  getProcurementOrder: (id: number) => api.get(`/admin/procurement-orders/${id}`),
  downloadProcurementUpstreamPayload: (id: number) => api.get(`/admin/procurement-orders/${id}/upstream-payload/download`, { blob: true }),
  retryProcurementOrder: (id: number) => api.post(`/admin/procurement-orders/${id}/retry`),
  cancelProcurementOrder: (id: number) => api.post(`/admin/procurement-orders/${id}/cancel`),

  // 智能供货池 (Smart Supply Pool)
  getSupplyPoolProduct: (productId: number) => api.get(`/admin/supply-pool/products/${productId}`),
  saveSupplyPoolSKUPolicy: (skuId: number, data: SaveSupplyPoolSKUPolicyPayload) => api.put(`/admin/supply-pool/skus/${skuId}`, data),
  batchSaveSupplyPoolPolicy: (data: BatchSaveSupplyPoolPolicyPayload) => api.post('/admin/supply-pool/skus/batch-policy', data),
  addSupplyPoolSource: (skuId: number, data: { connection_id: number; upstream_product_id: number; upstream_sku_id: number; tier: number; enabled?: boolean }) =>
    api.post(`/admin/supply-pool/skus/${skuId}/sources`, data),
  updateSupplyPoolSource: (id: number, data: { tier: number; enabled: boolean }) => api.put(`/admin/supply-pool/sources/${id}`, data),
  removeSupplyPoolSource: (id: number) => api.delete(`/admin/supply-pool/sources/${id}`),
  searchSupplyPoolCandidates: (params: { local_sku_id?: number; connection_id?: number; keyword?: string }) =>
    api.get('/admin/supply-pool/candidates', { params }),
  syncSupplyPool: (data?: { local_sku_id?: number }) => api.post('/admin/supply-pool/sync', data || {}),
  getSupplyPoolPlans: (params?: Record<string, unknown>) => api.get('/admin/supply-pool/plans', { params }),
  getSupplyPoolPlan: (id: number) => api.get(`/admin/supply-pool/plans/${id}`),
  retrySupplyPoolShortage: (id: number) => api.post(`/admin/supply-pool/plans/${id}/retry`),
  manualFillSupplyPoolShortage: (id: number, data: { payload: string }) => api.post(`/admin/supply-pool/plans/${id}/manual-fill`, data),
  partialDeliverSupplyPoolShortage: (id: number, data?: { remark?: string }) => api.post(`/admin/supply-pool/plans/${id}/partial-deliver`, data || {}),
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
  getOrderCostOverride: (orderId: number) =>
    api.get(`/admin/supply-pool/orders/${orderId}/cost-override`),
  saveOrderCostOverride: (
    orderId: number,
    data: { total_cost: number; note?: string; clear_override?: boolean }
  ) => api.put(`/admin/supply-pool/orders/${orderId}/cost-override`, data),

  // 对账管理
  runReconciliation: (data: { connection_id: number; type: string; time_range_start: string; time_range_end: string }) => api.post('/admin/reconciliation/run', data),
  getReconciliationJobs: (params?: Record<string, unknown>) => api.get('/admin/reconciliation/jobs', { params }),
  getReconciliationJob: (id: number, params?: Record<string, unknown>) => api.get(`/admin/reconciliation/jobs/${id}`, { params }),
  resolveReconciliationItem: (id: number, data: { resolution?: string; remark?: string }) => api.put(`/admin/reconciliation/items/${id}/resolve`, data),

  // API 凭证管理
  getApiCredentials: (params?: Record<string, unknown>) => api.get('/admin/api-credentials', { params }),
  grantApiCredential: (data: {
    user_id?: number
    email?: string
    override_agent_tier_id?: number | null
    ip_whitelist?: string[]
  }) => api.post('/admin/api-credentials/grant', data),
  getApiCredential: (id: number) => api.get(`/admin/api-credentials/${id}`),
  approveApiCredential: (id: number) => api.post(`/admin/api-credentials/${id}/approve`),
  rejectApiCredential: (id: number, data: { reason: string }) => api.post(`/admin/api-credentials/${id}/reject`, data),
  updateApiCredentialStatus: (id: number, data: { is_active: boolean }) => api.put(`/admin/api-credentials/${id}/status`, data),
  updateApiCredentialAgentTier: (id: number, data: { override_agent_tier_id: number | null }) =>
    api.put(`/admin/api-credentials/${id}/agent-tier`, data),
  updateApiCredentialIPWhitelist: (id: number, data: { ip_whitelist: string[] }) =>
    api.put(`/admin/api-credentials/${id}/ip-whitelist`, data),
  deleteApiCredential: (id: number) => api.delete(`/admin/api-credentials/${id}`),

  // Channel Clients (Bot Clients)
  getChannelClients: () => api.get('/admin/channel-clients'),
  createChannelClient: (data: { name: string; channel_type: string; description?: string; bot_token?: string; callback_url?: string }) => api.post('/admin/channel-clients', data),
  getChannelClient: (id: number) => api.get(`/admin/channel-clients/${id}`),
  updateChannelClient: (id: number, data: { name?: string; description?: string; bot_token?: string; callback_url?: string }) => api.put(`/admin/channel-clients/${id}`, data),
  updateChannelClientStatus: (id: number, data: { status: number }) => api.put(`/admin/channel-clients/${id}/status`, data),
  resetChannelClientSecret: (id: number) => api.post(`/admin/channel-clients/${id}/reset-secret`),
  deleteChannelClient: (id: number) => api.delete(`/admin/channel-clients/${id}`),

  // Telegram Bot Settings
  getTelegramBotSettings: () => api.get('/admin/settings/telegram-bot'),
  updateTelegramBotSettings: (data: Record<string, unknown>) => api.put('/admin/settings/telegram-bot', data),
  getTelegramBotRuntimeStatus: () => api.get('/admin/settings/telegram-bot/runtime-status'),
  getTelegramBroadcasts: (params?: Record<string, unknown>) =>
    api.get('/admin/telegram-bot/broadcasts', { params }),
  getTelegramBroadcast: (id: number) =>
    api.get(`/admin/telegram-bot/broadcasts/${id}`),
  createTelegramBroadcast: (data: {
    title: string
    recipient_type: string
    user_ids?: number[]
    filters?: Record<string, unknown>
    attachment_url?: string
    attachment_name?: string
    message_html: string
  }) => api.post('/admin/telegram-bot/broadcasts', data),
  deleteTelegramBroadcast: (id: number) => api.delete(`/admin/telegram-bot/broadcasts/${id}`),
  getTelegramBroadcastUsers: (params?: Record<string, unknown>) =>
    api.get('/admin/telegram-bot/users', { params }),

  // 广告代理
  renderAdSlot: (slotCode: string, params?: Record<string, string>) =>
    api.get(`/admin/ads/render/${slotCode}`, { params }),
  reportAdImpression: (data: { tenant: string; client: string; slot_code: string; items: { ad_id: number; impression_token: string }[] }) =>
    api.post('/admin/ads/impression', data),

  // 文章分类
  getPostCategories: (params?: Record<string, unknown>) => api.get('/admin/post-categories', { params }),
  createPostCategory: (data: any) => api.post('/admin/post-categories', data),
  updatePostCategory: (id: number, data: any) => api.put(`/admin/post-categories/${id}`, data),
  deletePostCategory: (id: number) => api.delete(`/admin/post-categories/${id}`),
  patchPostCategoryStatus: (id: number, is_active: boolean) => api.patch(`/admin/post-categories/${id}/status`, { is_active }),
}
