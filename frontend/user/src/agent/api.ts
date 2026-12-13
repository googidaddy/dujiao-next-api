import { userApi } from '../api/client'
import type { AgentAnnouncementPayload } from './safeMarkdown'

export interface AgentWorkspaceTierStep {
  id: number
  slug: string
  name: Record<string, string>
  sort_order: number
  spend_threshold: string
  recharge_threshold: string
  reached: boolean
  is_current: boolean
}

export interface AgentWorkspaceSKUItem {
  product_id: number
  sku_id: number
  sku_code: string
  category_name?: string
  display_name: string
  retail_price: string
  agent_unit_price: string
  currency: string
  stock_policy: 'hide_allow_backorder' | 'show_strict_cap' | string
  visible_stock?: number | null
  in_stock: boolean
  redemption_url: string
}

export interface AgentWorkspaceOverview {
  workspace_enabled: boolean
  unlocked: boolean
  credential_id?: number
  threshold: string
  total_spent: string
  total_recharged: string
  progress_pct: number
  remaining_to_unlock: string
  wallet_balance: string
  currency: string
  current_tier?: AgentWorkspaceTierStep | null
  tier_steps: AgentWorkspaceTierStep[]
  next_tier_name?: Record<string, string>
  next_tier_remaining?: string
  next_tier_progress_pct: number
  announcement: AgentAnnouncementPayload
  status_lookup_enabled: boolean
  processing_count: number
  products: AgentWorkspaceSKUItem[]
  recent_batches: AgentWorkspaceBatchSummary[]
}

export interface AgentWorkspaceCreateOrderResult {
  order_id: number
  order_no: string
  display_name: string
  quantity: number
  unit_price: string
  total_amount: string
  currency: string
  wallet_balance: string
  status: string
  status_text: string
  redemption_url: string
  delivered_count: number
  pure_codes?: string[]
}

export interface AgentWorkspaceBatchSummary {
  order_id: number
  order_no: string
  product_id?: number
  sku_id: number
  display_name: string
  quantity: number
  unit_price: string
  total_amount: string
  refunded_amount?: string
  currency: string
  status: string
  status_text: string
  redemption_url: string
  delivered_count: number
  pure_codes?: string[]
  paid_at?: string
  created_at: string
}

export interface AgentWorkspaceCDKStatusItem {
  code: string
  code_mask?: string
  status: 'unused' | 'processing' | 'used' | 'failed' | string
  label: string
}

export interface AgentWorkspaceRechargeRow {
  recharge_no: string
  amount: string
  payable_amount: string
  fee_amount: string
  refunded_amount?: string
  currency: string
  status: string
  paid_at?: string
  created_at: string
}

export interface AgentWorkspaceTxnRow {
  id: number
  type: string
  direction: 'in' | 'out' | string
  amount: string
  balance_before?: string
  balance_after: string
  currency: string
  reference: string
  remark: string
  created_at: string
}

export const agentWorkspaceAPI = {
  getOverview: () => userApi.get('/agent/overview'),
  createOrder: (data: { sku_id: number; quantity: number; idempotency_key: string }) =>
    userApi.post('/agent/orders', data),
  getBatches: (params?: { page?: number; page_size?: number; status?: string }) =>
    userApi.get('/agent/batches', { params }),
  getBatchDetail: (orderNo: string) =>
    userApi.get(`/agent/batches/${encodeURIComponent(orderNo)}`),
  checkBatchStatus: (orderNo: string) =>
    userApi.post(`/agent/batches/${encodeURIComponent(orderNo)}/check-status`, {}),
  getLedger: (params?: { tab?: 'recharges' | 'transactions'; page?: number; page_size?: number }) =>
    userApi.get('/agent/ledger', { params }),
}
