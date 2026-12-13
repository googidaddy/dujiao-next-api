<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Activity,
  AlertTriangle,
  ArrowUpRight,
  BarChart3,
  Bell,
  CheckCircle2,
  Clock,
  Edit3,
  Flame,
  Globe,
  Layers,
  Lock,
  PackageCheck,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  TrendingUp,
  UserPlus,
  Users,
  Wallet,
} from 'lucide-vue-next'
import {
  adminAPI,
  type AgentOperationsOverview,
  type AgentOperationsWindow,
  type AgentOpsLedgerRow,
  type AgentOpsPendingManualSignal,
  type ClearAgentTierPriceItemPayload,
  type ProductAgentMatrixView,
  type ProductAgentSKUMatrixRow,
  type SKUAgentExposureItemPayload,
  type SaveAgentTierPriceItemPayload,
} from '@/api/admin'
import type { AgentTier } from '@/api/types'
import ProductSearchCombobox from '@/components/admin/ProductSearchCombobox.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import TableSkeleton from '@/components/TableSkeleton.vue'
import AgentAnnouncementModal from '@/extensions/maimen/agent-pricing/AgentAnnouncementModal.vue'
import AgentBatchExposureModal from '@/extensions/maimen/agent-pricing/AgentBatchExposureModal.vue'
import AgentGrantModal from '@/extensions/maimen/agent-pricing/AgentGrantModal.vue'
import AgentIpWhitelistModal from '@/extensions/maimen/agent-pricing/AgentIpWhitelistModal.vue'
import AgentMtoDeliverModal from '@/extensions/maimen/agent-pricing/AgentMtoDeliverModal.vue'
import AgentProfileModal from '@/extensions/maimen/agent-pricing/AgentProfileModal.vue'
import AgentTierModal from '@/extensions/maimen/agent-pricing/AgentTierModal.vue'
import { adminUrl } from '@/utils/adminBase'
import { confirmAction } from '@/utils/confirm'
import { getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'

type CellMode = 'inherit' | 'fixed' | 'cost_markup'
type RoundingMode = 'none' | 'ceil_tenth' | 'ceil_int'

interface MatrixCellDraft {
  mode: CellMode
  fixed_price: string
  markup_percent: string
  markup_fixed: string
  rounding_mode: RoundingMode
  min_price: string
  hadSavedRecord: boolean
}

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const reportError = (err: unknown) => {
  const anyErr = err as { response?: { data?: { msg?: string; message?: string } }; message?: string }
  notifyError(anyErr?.response?.data?.msg || anyErr?.response?.data?.message || anyErr?.message)
}

// ==================== 1. 准入门槛与外链策略 ====================
const policyLoading = ref(false)
const policySaving = ref(false)
const showAnnouncementModal = ref(false)
const policyForm = reactive({
  min_spend_or_recharge_amount: '100.00',
  api_doc_url: '',
  agent_workspace_enabled: true,
  default_redemption_url: 'https://plus.185101.xyz',
  announcement_enabled: false,
  announcement_title: '',
  announcement_markdown: '',
})

const fetchPolicy = async () => {
  policyLoading.value = true
  try {
    const res = await adminAPI.getApiCredentialPolicy()
    const data = res.data?.data
    if (data) {
      policyForm.min_spend_or_recharge_amount = String(data.min_spend_or_recharge_amount ?? '100.00')
      policyForm.api_doc_url = String(data.api_doc_url ?? '')
      policyForm.agent_workspace_enabled = data.agent_workspace_enabled !== false
      policyForm.default_redemption_url = String(data.default_redemption_url ?? 'https://plus.185101.xyz')
      policyForm.announcement_enabled = Boolean(data.announcement_enabled)
      policyForm.announcement_title = String(data.announcement_title ?? '')
      policyForm.announcement_markdown = String(data.announcement_markdown ?? '')
    }
  } catch (err) {
    reportError(err)
  } finally {
    policyLoading.value = false
  }
}

const handleSavePolicy = async () => {
  const minVal = Number(policyForm.min_spend_or_recharge_amount)
  if (Number.isNaN(minVal) || minVal < 0) {
    notifyError(t('agentPricing.messages.invalidThreshold'))
    return
  }
  policySaving.value = true
  try {
    const res = await adminAPI.saveApiCredentialPolicy({
      min_spend_or_recharge_amount: minVal,
      api_doc_url: policyForm.api_doc_url.trim(),
      agent_workspace_enabled: policyForm.agent_workspace_enabled,
      default_redemption_url: policyForm.default_redemption_url.trim(),
      announcement_enabled: policyForm.announcement_enabled,
      announcement_title: policyForm.announcement_title.trim(),
      announcement_markdown: policyForm.announcement_markdown,
    })
    const saved = res.data?.data
    if (saved) {
      policyForm.min_spend_or_recharge_amount = String(saved.min_spend_or_recharge_amount ?? minVal.toFixed(2))
      policyForm.api_doc_url = String(saved.api_doc_url ?? '')
      policyForm.agent_workspace_enabled = saved.agent_workspace_enabled !== false
      policyForm.default_redemption_url = String(saved.default_redemption_url ?? policyForm.default_redemption_url)
      policyForm.announcement_enabled = Boolean(saved.announcement_enabled)
      policyForm.announcement_title = String(saved.announcement_title ?? '')
      policyForm.announcement_markdown = String(saved.announcement_markdown ?? '')
    }
    showAnnouncementModal.value = false
    notifySuccess(t('agentPricing.messages.policySaved'))
  } catch (err) {
    reportError(err)
  } finally {
    policySaving.value = false
  }
}

// ==================== 2. 独立代理阶梯档位管理 ====================
const tiersLoading = ref(false)
const tiers = ref<AgentTier[]>([])
const showTierModal = ref(false)
const editingTier = ref<AgentTier | null>(null)

const sortedTiers = computed(() =>
  [...tiers.value].sort((a, b) => (a.sort_order !== b.sort_order ? a.sort_order - b.sort_order : a.id - b.id)),
)

const activeTiers = computed(() => sortedTiers.value.filter((tier) => tier.is_active))
const nextTierSortOrder = computed(
  () => sortedTiers.value.reduce((m, item) => Math.max(m, item.sort_order), 0) + 10,
)

const fetchTiers = async () => {
  tiersLoading.value = true
  try {
    const res = await adminAPI.getAgentTiers()
    tiers.value = Array.isArray(res.data?.data?.items) ? res.data.data.items : []
  } catch (err) {
    reportError(err)
  } finally {
    tiersLoading.value = false
  }
}

const openCreateTierModal = () => {
  editingTier.value = null
  showTierModal.value = true
}

const openEditTierModal = (tier: AgentTier) => {
  editingTier.value = tier
  showTierModal.value = true
}

const handleTierSaved = async () => {
  await fetchTiers()
  if (selectedProductId.value > 0) {
    await fetchMatrix(selectedProductId.value)
  }
  if (activeWorkspaceTab.value === 'agents') {
    await fetchAgentOperations()
  }
}

const handleDeleteTier = async (tier: AgentTier) => {
  const ok = await confirmAction({
    description: t('agentPricing.tierModal.deleteConfirm', { name: getLocalizedText(tier.name) }),
  })
  if (!ok) return
  try {
    await adminAPI.deleteAgentTier(tier.id)
    notifySuccess(t('agentPricing.messages.tierDeleted'))
    await fetchTiers()
    if (selectedProductId.value > 0) {
      await fetchMatrix(selectedProductId.value)
    }
    if (activeWorkspaceTab.value === 'agents') {
      await fetchAgentOperations()
    }
  } catch (err) {
    reportError(err)
  }
}

// ==================== 3. 单商品 API 开放开关与 SKU × 阶梯定价矩阵 ====================
const selectedProductId = ref<number>(Number(route.query.product_id) > 0 ? Number(route.query.product_id) : 0)
const productComboboxRef = ref<InstanceType<typeof ProductSearchCombobox> | null>(null)
const matrixLoading = ref(false)
const savingMatrix = ref(false)
const savingExposure = ref(false)
interface SkuPolicyDraft {
  agent_display_name: string
  stock_policy: 'hide_allow_backorder' | 'show_strict_cap'
  redemption_url_override: string
}

const matrix = ref<ProductAgentMatrixView | null>(null)
const cellDrafts = reactive<Record<string, MatrixCellDraft>>({})
const skuPolicyDrafts = reactive<Record<number, SkuPolicyDraft>>({})
const dirtyKeys = ref<Set<string>>(new Set())
const dirtySkuPolicyIds = ref<Set<number>>(new Set())

const totalDirtyCount = computed(() => dirtyKeys.value.size + dirtySkuPolicyIds.value.size)

const getSkuPolicyDraft = (row: ProductAgentSKUMatrixRow): SkuPolicyDraft => {
  const sid = row.local_sku.id
  if (!skuPolicyDrafts[sid]) {
    skuPolicyDrafts[sid] = {
      agent_display_name: String(row.local_sku.agent_display_name ?? ''),
      stock_policy:
        row.local_sku.agent_stock_policy === 'show_strict_cap'
          ? 'show_strict_cap'
          : 'hide_allow_backorder',
      redemption_url_override: String(row.local_sku.redemption_url_override ?? ''),
    }
  }
  return skuPolicyDrafts[sid]
}

const markSkuPolicyDirty = (skuId: number) => {
  const next = new Set(dirtySkuPolicyIds.value)
  next.add(skuId)
  dirtySkuPolicyIds.value = next
}

const quickFill = reactive({
  targetTierId: '__first__',
  mode: 'cost_markup' as 'cost_markup' | 'retail_discount',
  value: 8,
  rounding: 'ceil_tenth' as RoundingMode,
})

const cellKey = (skuId: number, tierId: number) => `${skuId}_${tierId}`

const formatSkuSpec = (row: ProductAgentSKUMatrixRow) => {
  const spec = row.local_sku.spec_values || row.local_sku.spec_values_json
  if (spec && Object.keys(spec).length > 0) {
    const localized = getLocalizedText(spec)
    if (localized && localized !== '-') return localized
    const vals = Object.values(spec).filter(Boolean)
    if (vals.length > 0) return vals.join(' / ')
  }
  return row.local_sku.sku_code || 'DEFAULT'
}

const applyRounding = (val: number, mode: RoundingMode): number => {
  if (!Number.isFinite(val) || val <= 0) return 0
  if (mode === 'ceil_int') return Math.ceil(val - 1e-9)
  if (mode === 'ceil_tenth') return Math.ceil(val * 10 - 1e-9) / 10
  return Math.round(val * 100) / 100
}

const hydrateDraftsFromMatrix = (data: ProductAgentMatrixView | null) => {
  Object.keys(cellDrafts).forEach((k) => delete cellDrafts[k])
  Object.keys(skuPolicyDrafts).forEach((k) => delete skuPolicyDrafts[Number(k)])
  dirtyKeys.value = new Set()
  dirtySkuPolicyIds.value = new Set()
  if (!data) return
  const tierList = data.tiers?.length ? data.tiers : sortedTiers.value
  for (const row of data.items || []) {
    skuPolicyDrafts[row.local_sku.id] = {
      agent_display_name: String(row.local_sku.agent_display_name ?? ''),
      stock_policy:
        row.local_sku.agent_stock_policy === 'show_strict_cap'
          ? 'show_strict_cap'
          : 'hide_allow_backorder',
      redemption_url_override: String(row.local_sku.redemption_url_override ?? ''),
    }
    const savedByTier = new Map<number, (typeof row.tier_prices)[number]>()
    ;(row.tier_prices || []).forEach((tp) => savedByTier.set(tp.agent_tier_id, tp))
    for (const tier of tierList) {
      const k = cellKey(row.local_sku.id, tier.id)
      const saved = savedByTier.get(tier.id)
      if (saved) {
        cellDrafts[k] = {
          mode: saved.pricing_mode === 'cost_markup' ? 'cost_markup' : 'fixed',
          fixed_price: String(saved.fixed_price ?? ''),
          markup_percent: String(saved.markup_percent ?? '10'),
          markup_fixed: String(saved.markup_fixed ?? '0'),
          rounding_mode: (saved.rounding_mode as RoundingMode) || 'none',
          min_price: String(saved.min_price ?? '0'),
          hadSavedRecord: true,
        }
      } else {
        cellDrafts[k] = {
          mode: 'inherit',
          fixed_price: '',
          markup_percent: '10',
          markup_fixed: '0',
          rounding_mode: 'ceil_tenth',
          min_price: '0',
          hadSavedRecord: false,
        }
      }
    }
  }
  const firstActive = tierList.find((t) => t.is_active)
  if (firstActive && quickFill.targetTierId === '__first__') {
    quickFill.targetTierId = String(firstActive.id)
  }
}

const fetchMatrix = async (productId?: number) => {
  const pid = productId ?? selectedProductId.value
  if (!pid || pid <= 0) return
  matrixLoading.value = true
  try {
    const res = await adminAPI.getProductAgentMatrix(pid)
    const data: ProductAgentMatrixView | null = res.data?.data || null
    matrix.value = data
    if (data?.tiers?.length) {
      tiers.value = data.tiers
    }
    hydrateDraftsFromMatrix(data)
  } catch (err) {
    reportError(err)
  } finally {
    matrixLoading.value = false
  }
}

const onSelectProduct = (productId: number) => {
  selectedProductId.value = productId
  if (productId > 0) {
    fetchMatrix(productId)
  }
}

const markDirty = (skuId: number, tierId: number) => {
  const next = new Set(dirtyKeys.value)
  next.add(cellKey(skuId, tierId))
  dirtyKeys.value = next
}

const getDraft = (skuId: number, tierId: number): MatrixCellDraft => {
  const k = cellKey(skuId, tierId)
  if (!cellDrafts[k]) {
    cellDrafts[k] = {
      mode: 'inherit',
      fixed_price: '',
      markup_percent: '10',
      markup_fixed: '0',
      rounding_mode: 'ceil_tenth',
      min_price: '0',
      hadSavedRecord: false,
    }
  }
  return cellDrafts[k]
}

const setCellMode = (row: ProductAgentSKUMatrixRow, tier: AgentTier, mode: CellMode) => {
  const draft = getDraft(row.local_sku.id, tier.id)
  draft.mode = mode
  if (mode === 'fixed' && (!draft.fixed_price || Number(draft.fixed_price) <= 0)) {
    const retail = Number(row.local_sku.price_amount || 0)
    const rate = Number(tier.default_discount_rate || 100)
    const fallback = rate < 100 ? Math.round(retail * rate) / 100 : retail
    draft.fixed_price = fallback > 0 ? fallback.toFixed(2) : ''
  }
  markDirty(row.local_sku.id, tier.id)
}

const previewCellMetrics = (row: ProductAgentSKUMatrixRow, tier: AgentTier) => {
  const draft = getDraft(row.local_sku.id, tier.id)
  const retail = Number(row.local_sku.price_amount || 0)
  const cost = Number(row.effective_cost || row.local_sku.cost_price_amount || 0)
  let rawPrice = retail
  let sourceLabel = t('agentPricing.matrix.sourceRetail')

  if (draft.mode === 'fixed') {
    const fp = Number(draft.fixed_price || 0)
    rawPrice = fp > 0 ? Math.round(fp * 100) / 100 : 0
    sourceLabel = t('agentPricing.matrix.sourceFixed')
  } else if (draft.mode === 'cost_markup') {
    const pct = Number(draft.markup_percent || 0)
    const fix = Number(draft.markup_fixed || 0)
    const minP = Number(draft.min_price || 0)
    if (cost > 0) {
      let calc = cost * (1 + pct / 100) + fix
      if (minP > 0 && calc < minP) calc = minP
      rawPrice = applyRounding(calc, draft.rounding_mode)
    } else {
      rawPrice = minP > 0 ? Math.round(minP * 100) / 100 : 0
    }
    sourceLabel = t('agentPricing.matrix.sourceFormula')
  } else {
    const rate = Number(tier.default_discount_rate || 100)
    if (rate > 0 && rate < 100) {
      rawPrice = Math.round(retail * rate) / 100
      sourceLabel = t('agentPricing.matrix.sourceTierDiscount', { rate })
    }
  }

  const cappedAtRetail = rawPrice > retail && retail > 0
  const effectiveAgentPrice = cappedAtRetail ? retail : rawPrice
  const unitProfit = effectiveAgentPrice - cost
  const marginPct = effectiveAgentPrice > 0 ? (unitProfit / effectiveAgentPrice) * 100 : 0

  return {
    rawPrice,
    effectiveAgentPrice,
    cost,
    retail,
    unitProfit,
    marginPct,
    belowCost: effectiveAgentPrice > 0 && cost > 0 && effectiveAgentPrice < cost,
    zeroInvalid: draft.mode !== 'inherit' && rawPrice <= 0,
    cappedAtRetail,
    sourceLabel,
  }
}

const applyQuickFillToTier = () => {
  if (!matrix.value?.items?.length) return
  const targetTiers =
    quickFill.targetTierId === '__all__'
      ? activeTiers.value
      : activeTiers.value.filter((t) => String(t.id) === quickFill.targetTierId)
  if (targetTiers.length === 0) return

  const baseVal = Number(quickFill.value)
  if (Number.isNaN(baseVal)) return

  targetTiers.forEach((tier, idx) => {
    // 若选择全部阶梯一键填入：高阶梯自动比前一档再多让利 2%（不低于 1%）
    const stepOffset = quickFill.targetTierId === '__all__' ? idx * 2 : 0
    for (const row of matrix.value!.items) {
      const draft = getDraft(row.local_sku.id, tier.id)
      if (quickFill.mode === 'cost_markup') {
        const pct = Math.max(1, baseVal - stepOffset)
        draft.mode = 'cost_markup'
        draft.markup_percent = String(pct)
        draft.markup_fixed = '0'
        draft.rounding_mode = quickFill.rounding
      } else {
        const retail = Number(row.local_sku.price_amount || 0)
        const discRate = Math.min(99.9, Math.max(1, baseVal - stepOffset))
        const calc = applyRounding((retail * discRate) / 100, quickFill.rounding)
        draft.mode = 'fixed'
        draft.fixed_price = calc > 0 ? calc.toFixed(2) : ''
      }
      markDirty(row.local_sku.id, tier.id)
    }
  })
  notifySuccess(t('agentPricing.messages.quickFilled'))
}

const handleSaveMatrix = async () => {
  if (!matrix.value?.product?.id) return
  const items: SaveAgentTierPriceItemPayload[] = []
  const clears: ClearAgentTierPriceItemPayload[] = []

  for (const row of matrix.value.items) {
    for (const tier of sortedTiers.value) {
      const draft = getDraft(row.local_sku.id, tier.id)
      const preview = previewCellMetrics(row, tier)
      if (preview.belowCost) {
        notifyError(
          t('agentPricing.messages.belowCostBlocked', {
            sku: formatSkuSpec(row),
            tier: getLocalizedText(tier.name),
          }),
        )
        return
      }
      if (draft.mode === 'inherit') {
        if (draft.hadSavedRecord) {
          clears.push({
            agent_tier_id: tier.id,
            sku_id: row.local_sku.id,
          })
        }
        continue
      }
      if (draft.mode === 'fixed') {
        const fp = Number(draft.fixed_price)
        if (!Number.isFinite(fp) || fp <= 0) {
          notifyError(
            t('agentPricing.messages.invalidFixedPrice', {
              sku: formatSkuSpec(row),
              tier: getLocalizedText(tier.name),
            }),
          )
          return
        }
        items.push({
          agent_tier_id: tier.id,
          sku_id: row.local_sku.id,
          pricing_mode: 'fixed',
          fixed_price: fp,
          markup_percent: 0,
          markup_fixed: 0,
          rounding_mode: 'none',
          min_price: 0,
        })
      } else {
        items.push({
          agent_tier_id: tier.id,
          sku_id: row.local_sku.id,
          pricing_mode: 'cost_markup',
          fixed_price: 0,
          markup_percent: Math.max(0, Number(draft.markup_percent) || 0),
          markup_fixed: Math.max(0, Number(draft.markup_fixed) || 0),
          rounding_mode: draft.rounding_mode || 'none',
          min_price: Math.max(0, Number(draft.min_price) || 0),
        })
      }
    }
  }

  const skuPoliciesPayload: SKUAgentExposureItemPayload[] = []
  if (dirtySkuPolicyIds.value.size > 0) {
    for (const row of matrix.value.items) {
      if (!dirtySkuPolicyIds.value.has(row.local_sku.id)) continue
      const pDraft = getSkuPolicyDraft(row)
      skuPoliciesPayload.push({
        sku_id: row.local_sku.id,
        upstream_enabled: row.local_sku.upstream_enabled !== false,
        agent_display_name: pDraft.agent_display_name.trim(),
        stock_policy: pDraft.stock_policy,
        redemption_url_override: pDraft.redemption_url_override.trim(),
      })
    }
  }

  savingMatrix.value = true
  try {
    if (skuPoliciesPayload.length > 0) {
      await adminAPI.setProductAgentExposure(matrix.value.product.id, {
        sku_policies: skuPoliciesPayload,
      })
    }
    await adminAPI.saveProductAgentPrices(matrix.value.product.id, { items, clears })
    notifySuccess(t('agentPricing.messages.matrixSaved'))
    await fetchMatrix(matrix.value.product.id)
  } catch (err) {
    reportError(err)
  } finally {
    savingMatrix.value = false
  }
}

const handleToggleProductMasterExposure = async (enabled: boolean) => {
  if (!matrix.value?.product?.id) return
  savingExposure.value = true
  try {
    await adminAPI.setProductAgentExposure(matrix.value.product.id, {
      upstream_enabled: enabled,
    })
    matrix.value.product.upstream_enabled = enabled
    productComboboxRef.value?.reload()
    notifySuccess(t('agentPricing.messages.exposureSaved'))
  } catch (err) {
    reportError(err)
  } finally {
    savingExposure.value = false
  }
}

const handleToggleSkuExposure = async (row: ProductAgentSKUMatrixRow, enabled: boolean) => {
  if (!matrix.value?.product?.id) return
  savingExposure.value = true
  try {
    await adminAPI.setProductAgentExposure(matrix.value.product.id, {
      sku_enabled: { [row.local_sku.id]: enabled },
    })
    row.local_sku.upstream_enabled = enabled
    notifySuccess(t('agentPricing.messages.exposureSaved'))
  } catch (err) {
    reportError(err)
  } finally {
    savingExposure.value = false
  }
}

const goToSupplyPool = () => {
  const pid = matrix.value?.product?.id || selectedProductId.value
  router.push(pid > 0 ? `/supply-pool?product_id=${pid}` : '/supply-pool')
}

// ==================== 4. 批量商品 API 开放白名单抽屉弹窗 ====================
const showBatchModal = ref(false)

const openBatchExposureModal = () => {
  showBatchModal.value = true
}

const handleBatchExposureChanged = async () => {
  productComboboxRef.value?.reload()
  if (selectedProductId.value > 0) {
    await fetchMatrix(selectedProductId.value)
  }
}

// ==================== 5. 代理经营与管理视图 (2026 Operations Ledger & Profile) ====================
const activeWorkspaceTab = ref<'matrix' | 'agents'>(
  route.query.tab === 'agents' ? 'agents' : 'matrix',
)

type OpsQuickFilter = 'approved' | 'active' | 'low_balance' | 'dormant' | 'other'
type OpsSortMode = 'gmv' | 'profit' | 'orders' | 'balance_asc'

const opsWindow = ref<AgentOperationsWindow>('7d')
const opsLoading = ref(false)
const opsOverview = ref<AgentOperationsOverview | null>(null)
const opsQuickFilter = ref<OpsQuickFilter>('approved')
const opsSearch = ref('')
const opsSort = ref<OpsSortMode>('gmv')
const savingAgentTierCredId = ref<number | null>(null)

const showProfileModal = ref(false)
const profileCredentialId = ref<number | null>(null)

const userDetailLink = (userId: number) => adminUrl(`/users/${userId}`)
const agentOrdersLink = (userId: number) => adminUrl(`/orders?source_type=agent_api&user_id=${userId}`)
const pendingManualOrdersLink = computed(() => adminUrl('/orders?source_type=agent_api&status=paid'))
const orderDetailLink = (orderId: number) => adminUrl(`/orders?order_id=${orderId}`)
const formatDateTime = (raw?: string) => (raw ? new Date(raw).toLocaleString() : '-')

const formatProductSpecLabel = (
  titleMap?: Record<string, string>,
  specMap?: Record<string, string>,
  fallbackCode?: string,
) => {
  const title = titleMap && Object.keys(titleMap).length > 0 ? getLocalizedText(titleMap) : ''
  let spec = ''
  if (specMap && Object.keys(specMap).length > 0) {
    const loc = getLocalizedText(specMap)
    if (loc && loc !== '-') {
      spec = loc
    } else {
      const vals = Object.values(specMap).filter(Boolean)
      if (vals.length > 0) spec = vals.join(' / ')
    }
  }
  if (title && spec && spec !== title) return `${title} · ${spec}`
  if (title) return title
  if (spec) return spec
  return fallbackCode || '-'
}

const formatCredStatusLabel = (status: string) => {
  if (status === 'pending_review') return t('apiCredentials.status.pending_review')
  if (status === 'rejected') return t('apiCredentials.status.rejected')
  return t('apiCredentials.status.approved')
}

const fetchAgentOperations = async () => {
  opsLoading.value = true
  try {
    const res = await adminAPI.getAgentOperations({ window: opsWindow.value })
    opsOverview.value = res.data?.data || null
  } catch (err) {
    reportError(err)
  } finally {
    opsLoading.value = false
  }
}

const changeOpsWindow = (w: AgentOperationsWindow) => {
  if (opsWindow.value === w) return
  opsWindow.value = w
  fetchAgentOperations()
}

const allOpsAgents = computed<AgentOpsLedgerRow[]>(() => opsOverview.value?.agents || [])

const approvedAgentTabCount = computed(() => {
  if (opsOverview.value?.kpi) return opsOverview.value.kpi.approved_agent_count
  return allOpsAgents.value.filter((r) => r.status === 'approved' && r.is_active).length
})

const opsFilterCounts = computed(() => {
  const list = allOpsAgents.value
  return {
    approved: list.filter((r) => r.status === 'approved' && r.is_active).length,
    active: list.filter((r) => r.status === 'approved' && r.is_active && r.window_orders > 0).length,
    low_balance: list.filter((r) => r.status === 'approved' && r.is_active && r.is_low_balance).length,
    dormant: list.filter((r) => r.status === 'approved' && r.is_active && r.is_dormant).length,
    other: list.filter((r) => r.status !== 'approved' || !r.is_active).length,
  }
})

const filteredSortedAgents = computed<AgentOpsLedgerRow[]>(() => {
  let rows = allOpsAgents.value
  switch (opsQuickFilter.value) {
    case 'approved':
      rows = rows.filter((r) => r.status === 'approved' && r.is_active)
      break
    case 'active':
      rows = rows.filter((r) => r.status === 'approved' && r.is_active && r.window_orders > 0)
      break
    case 'low_balance':
      rows = rows.filter((r) => r.status === 'approved' && r.is_active && r.is_low_balance)
      break
    case 'dormant':
      rows = rows.filter((r) => r.status === 'approved' && r.is_active && r.is_dormant)
      break
    case 'other':
      rows = rows.filter((r) => r.status !== 'approved' || !r.is_active)
      break
  }

  const kw = opsSearch.value.trim().toLowerCase()
  if (kw) {
    rows = rows.filter(
      (r) =>
        (r.display_name || '').toLowerCase().includes(kw) ||
        (r.email || '').toLowerCase().includes(kw) ||
        (r.api_key || '').toLowerCase().includes(kw) ||
        String(r.user_id).includes(kw) ||
        String(r.id).includes(kw),
    )
  }

  return [...rows].sort((a, b) => {
    if (opsSort.value === 'profit') {
      const diff = Number(b.window_net_profit) - Number(a.window_net_profit)
      if (diff !== 0) return diff
    } else if (opsSort.value === 'orders') {
      const diff = b.window_orders - a.window_orders
      if (diff !== 0) return diff
    } else if (opsSort.value === 'balance_asc') {
      const diff = Number(a.wallet_balance) - Number(b.wallet_balance)
      if (diff !== 0) return diff
    }
    const gmvDiff = Number(b.window_net_gmv) - Number(a.window_net_gmv)
    if (gmvDiff !== 0) return gmvDiff
    const allDiff = Number(b.all_time_net_gmv) - Number(a.all_time_net_gmv)
    if (allDiff !== 0) return allDiff
    return b.id - a.id
  })
})

const topSkuMaxGmv = computed(() => {
  const list = opsOverview.value?.top_skus || []
  let max = 0
  for (const item of list) {
    const v = Number(item.net_gmv) || 0
    if (v > max) max = v
  }
  return max > 0 ? max : 1
})

const hasAnySignal = computed(() => {
  const sig = opsOverview.value?.signals
  if (!sig) return false
  return (
    (sig.low_balance_agents?.length || 0) > 0 ||
    (sig.pending_manual_orders?.length || 0) > 0 ||
    (sig.near_upgrade_agents?.length || 0) > 0
  )
})

const openAgentProfileModal = (credentialId: number) => {
  profileCredentialId.value = credentialId
  showProfileModal.value = true
}

const onWorkspaceTabChange = (val: string | number) => {
  activeWorkspaceTab.value = val === 'agents' ? 'agents' : 'matrix'
  if (activeWorkspaceTab.value === 'agents') {
    fetchAgentOperations()
  }
}

const handleChangeCredAgentTier = async (cred: AgentOpsLedgerRow, val: unknown) => {
  const str = String(val || '__auto__')
  const overrideId = str === '__auto__' ? null : Number(str)
  savingAgentTierCredId.value = cred.id
  try {
    await adminAPI.updateApiCredentialAgentTier(cred.id, {
      override_agent_tier_id: overrideId && overrideId > 0 ? overrideId : null,
    })
    notifySuccess(t('apiCredentials.agentTier.updated'))
    await fetchAgentOperations()
  } catch (err) {
    reportError(err)
  } finally {
    savingAgentTierCredId.value = null
  }
}

const handleToggleCredActive = async (cred: AgentOpsLedgerRow) => {
  const msg = cred.is_active
    ? t('apiCredentials.toggle.disableConfirm')
    : t('apiCredentials.toggle.enableConfirm')
  const ok = await confirmAction(msg)
  if (!ok) return
  try {
    await adminAPI.updateApiCredentialStatus(cred.id, { is_active: !cred.is_active })
    notifySuccess(t('apiCredentials.toggle.success'))
    await fetchAgentOperations()
  } catch (err) {
    reportError(err)
  }
}

const handleDeleteCred = async (cred: AgentOpsLedgerRow) => {
  const ok = await confirmAction(t('apiCredentials.delete.confirm'))
  if (!ok) return
  try {
    await adminAPI.deleteApiCredential(cred.id)
    notifySuccess(t('apiCredentials.delete.success'))
    await fetchAgentOperations()
  } catch (err) {
    reportError(err)
  }
}

const handleLegacyApprove = async (cred: AgentOpsLedgerRow) => {
  const ok = await confirmAction(t('apiCredentials.approve.confirm'))
  if (!ok) return
  try {
    await adminAPI.approveApiCredential(cred.id)
    notifySuccess(t('apiCredentials.approve.success'))
    await fetchAgentOperations()
  } catch (err) {
    reportError(err)
  }
}

// Modal 3: 手动指定用户开通代理
const showGrantModal = ref(false)

const openGrantAgentModal = () => {
  showGrantModal.value = true
}

const handleAgentGranted = async () => {
  activeWorkspaceTab.value = 'agents'
  opsQuickFilter.value = 'approved'
  await fetchAgentOperations()
}

// Modal 4: 代配公网 IP 白名单
const showIPModal = ref(false)
const editingIPCred = ref<AgentOpsLedgerRow | null>(null)

const openIPWhitelistModal = (cred: AgentOpsLedgerRow) => {
  editingIPCred.value = cred
  showIPModal.value = true
}

const handleIPWhitelistSaved = (saved: string[]) => {
  if (editingIPCred.value) {
    editingIPCred.value.ip_whitelist = saved
  }
}

// Modal 6: MTO 超额直采单 · 一键直发并录成本
const showMtoModal = ref(false)
const activeMtoOrder = ref<AgentOpsPendingManualSignal | null>(null)

const openMtoDeliverModal = (mo: AgentOpsPendingManualSignal) => {
  activeMtoOrder.value = mo
  showMtoModal.value = true
}

onMounted(async () => {
  await Promise.all([fetchPolicy(), fetchTiers(), fetchAgentOperations()])
  if (selectedProductId.value > 0) {
    await fetchMatrix(selectedProductId.value)
  }
})
</script>

<template>
  <div class="space-y-6">
    <!-- Header -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-2xl font-bold tracking-tight">{{ t('agentPricing.title') }}</h1>
          <Badge variant="secondary" class="text-xs font-normal">
            <ShieldCheck class="h-3.5 w-3.5 mr-1 text-emerald-600" />
            {{ t('agentPricing.isolatedBadge') }}
          </Badge>
        </div>
        <p class="text-sm text-muted-foreground mt-1">{{ t('agentPricing.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <Button variant="secondary" @click="openGrantAgentModal">
          <UserPlus class="h-4 w-4 mr-1.5" />
          {{ t('agentPricing.actions.grantAgent') }}
        </Button>
        <Button variant="outline" @click="openBatchExposureModal">
          <Globe class="h-4 w-4 mr-1.5" />
          {{ t('agentPricing.actions.batchExposure') }}
        </Button>
        <Button variant="default" @click="openCreateTierModal">
          <Plus class="h-4 w-4 mr-1.5" />
          {{ t('agentPricing.actions.addTier') }}
        </Button>
      </div>
    </div>

    <!-- Top Control Strip: API Policy + Agent Tiers -->
    <div class="grid grid-cols-1 xl:grid-cols-12 gap-4">
      <!-- Card 1: API Credential Threshold & Doc URL -->
      <div class="xl:col-span-5 rounded-xl border bg-card p-4 space-y-4">
        <div class="flex items-start justify-between gap-2">
          <div>
            <h2 class="text-sm font-semibold flex items-center gap-1.5">
              <Lock class="h-4 w-4 text-primary" />
              {{ t('agentPricing.policyCard.title') }}
            </h2>
            <p class="text-xs text-muted-foreground mt-0.5">
              {{ t('agentPricing.policyCard.desc') }}
            </p>
          </div>
          <Button size="sm" :disabled="policySaving || policyLoading" @click="handleSavePolicy">
            <Save class="h-3.5 w-3.5 mr-1" />
            {{ t('agentPricing.policyCard.save') }}
          </Button>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.policyCard.thresholdLabel') }}</Label>
            <Input
              v-model="policyForm.min_spend_or_recharge_amount"
              type="number"
              step="0.01"
              min="0"
              class="h-9 font-mono"
            />
            <p class="text-[11px] text-muted-foreground">
              {{ t('agentPricing.policyCard.thresholdHint') }}
            </p>
          </div>
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.policyCard.docUrlLabel') }}</Label>
            <Input
              v-model="policyForm.api_doc_url"
              type="url"
              :placeholder="t('agentPricing.policyCard.docUrlPlaceholder')"
              class="h-9 font-mono text-xs"
            />
            <p class="text-[11px] text-muted-foreground">
              {{ t('agentPricing.policyCard.docUrlHint') }}
            </p>
          </div>
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.policyCard.redemptionUrlLabel') }}</Label>
            <Input
              v-model="policyForm.default_redemption_url"
              type="url"
              :placeholder="t('agentPricing.policyCard.redemptionUrlPlaceholder')"
              class="h-9 font-mono text-xs"
            />
            <p class="text-[11px] text-muted-foreground">
              {{ t('agentPricing.policyCard.redemptionUrlHint') }}
            </p>
          </div>
          <div class="space-y-1.5 flex flex-col justify-between">
            <div class="flex items-center justify-between gap-2 rounded-lg border bg-muted/20 px-3 py-2">
              <div class="min-w-0">
                <div class="text-xs font-medium">{{ t('agentPricing.policyCard.workspaceEnabledLabel') }}</div>
                <div class="text-[11px] text-muted-foreground truncate">
                  {{ t('agentPricing.policyCard.workspaceEnabledHint') }}
                </div>
              </div>
              <Switch v-model="policyForm.agent_workspace_enabled" />
            </div>
            <div class="flex items-center justify-between gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                class="w-full h-8 text-xs justify-between"
                @click="showAnnouncementModal = true"
              >
                <span class="inline-flex items-center gap-1.5">
                  <Bell class="h-3.5 w-3.5 text-amber-500" />
                  {{ t('agentPricing.policyCard.announcementBtn') }}
                </span>
                <Badge v-if="policyForm.announcement_enabled" variant="secondary" class="text-[10px] px-1.5 py-0">
                  {{ t('agentPricing.policyCard.announcementActiveBadge') }}
                </Badge>
              </Button>
            </div>
          </div>
        </div>
      </div>

      <!-- Card 2: Agent Tiers Strip -->
      <div class="xl:col-span-7 rounded-xl border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between">
          <div>
            <h2 class="text-sm font-semibold">{{ t('agentPricing.tiersCard.title') }}</h2>
            <p class="text-xs text-muted-foreground mt-0.5">{{ t('agentPricing.tiersCard.desc') }}</p>
          </div>
          <span class="text-xs text-muted-foreground">
            {{ t('agentPricing.tiersCard.count', { count: sortedTiers.length }) }}
          </span>
        </div>

        <div v-if="sortedTiers.length === 0" class="text-xs text-muted-foreground py-4 text-center">
          {{ t('agentPricing.tiersCard.empty') }}
        </div>
        <div v-else class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2.5">
          <div
            v-for="tier in sortedTiers"
            :key="tier.id"
            class="rounded-lg border p-3 transition-colors flex flex-col justify-between gap-2"
            :class="tier.is_active ? 'bg-muted/20 border-border' : 'bg-muted/5 opacity-60 border-dashed'"
          >
            <div class="flex items-start justify-between gap-1">
              <div class="min-w-0">
                <div class="font-semibold text-sm truncate">{{ getLocalizedText(tier.name) }}</div>
                <div class="text-[11px] font-mono text-muted-foreground">
                  {{ tier.slug }} · #{{ tier.sort_order }}
                </div>
              </div>
              <div class="flex items-center gap-0.5 shrink-0">
                <Button variant="ghost" size="icon" class="h-7 w-7" @click="openEditTierModal(tier)">
                  <Edit3 class="h-3.5 w-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  class="h-7 w-7 text-destructive hover:text-destructive"
                  @click="handleDeleteTier(tier)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>

            <div class="space-y-0.5 text-[11px] text-muted-foreground">
              <div>
                {{ t('agentPricing.tiersCard.spendOrRecharge') }}:
                <span class="font-mono text-foreground font-medium">
                  ¥{{ tier.spend_threshold }} / ¥{{ tier.recharge_threshold }}
                </span>
              </div>
              <div class="flex items-center justify-between">
                <span>
                  {{ t('agentPricing.tiersCard.fallbackDiscount') }}:
                  <span class="font-mono text-foreground">{{ tier.default_discount_rate }}%</span>
                </span>
                <Badge :variant="tier.is_active ? 'secondary' : 'outline'" class="text-[10px] px-1.5 py-0 h-4">
                  {{ tier.is_active ? 'ON' : 'OFF' }}
                </Badge>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Workspace Tabs: Matrix vs Active Agents -->
    <Tabs :model-value="activeWorkspaceTab" @update:model-value="onWorkspaceTabChange">
      <TabsList>
        <TabsTrigger value="matrix">
          <Layers class="h-3.5 w-3.5 mr-1.5" />
          {{ t('agentPricing.tabs.matrix') }}
        </TabsTrigger>
        <TabsTrigger value="agents">
          <Users class="h-3.5 w-3.5 mr-1.5" />
          {{ t('agentPricing.tabs.agents', { count: approvedAgentTabCount }) }}
        </TabsTrigger>
      </TabsList>

      <TabsContent value="matrix" class="mt-4">
        <!-- Main Matrix Workspace -->
        <div class="rounded-xl border bg-card overflow-hidden">
      <!-- Product Selector & Exposure Bar -->
      <div class="p-4 border-b space-y-4">
        <div class="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
          <div class="w-full lg:max-w-xl space-y-1.5">
            <Label>{{ t('agentPricing.matrix.selectProductLabel') }}</Label>
            <ProductSearchCombobox
              ref="productComboboxRef"
              :model-value="selectedProductId"
              auto-select-first
              @update:model-value="onSelectProduct"
            />
          </div>

          <div v-if="matrix?.product" class="flex flex-wrap items-center gap-3">
            <div
              class="flex items-center gap-2.5 rounded-lg border px-3.5 py-2 transition-colors"
              :class="
                matrix.product.upstream_enabled
                  ? 'border-sky-500/40 bg-sky-500/5'
                  : 'border-border bg-muted/20'
              "
            >
              <div class="text-xs">
                <div class="font-medium flex items-center gap-1.5">
                  <Globe
                    class="h-3.5 w-3.5"
                    :class="matrix.product.upstream_enabled ? 'text-sky-600' : 'text-muted-foreground'"
                  />
                  <span>{{ t('agentPricing.matrix.masterExposureTitle') }}</span>
                </div>
                <div class="text-[11px] text-muted-foreground">
                  {{
                    matrix.product.upstream_enabled
                      ? t('agentPricing.matrix.masterExposureOnDesc')
                      : t('agentPricing.matrix.masterExposureOffDesc')
                  }}
                </div>
              </div>
              <Switch
                :model-value="Boolean(matrix.product.upstream_enabled)"
                :disabled="savingExposure"
                @update:model-value="(v) => handleToggleProductMasterExposure(v === true)"
              />
            </div>

            <Button variant="outline" size="sm" @click="goToSupplyPool">
              <Layers class="h-3.5 w-3.5 mr-1.5" />
              {{ t('agentPricing.matrix.goSupplyPool') }}
              <ArrowUpRight class="h-3.5 w-3.5 ml-1" />
            </Button>
          </div>
        </div>

        <!-- One-Click Formula Fill Bar -->
        <div
          v-if="matrix?.items?.length && activeTiers.length > 0"
          class="rounded-lg border border-dashed bg-muted/20 p-3 flex flex-wrap items-end gap-3"
        >
          <div class="flex items-center gap-1.5 text-xs font-medium text-muted-foreground mr-1 self-center">
            <Sparkles class="h-4 w-4 text-amber-500" />
            <span>{{ t('agentPricing.quickFill.title') }}</span>
          </div>

          <div class="space-y-1 w-40">
            <Label class="text-[11px]">{{ t('agentPricing.quickFill.targetTier') }}</Label>
            <Select v-model="quickFill.targetTierId">
              <SelectTrigger class="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__all__">{{ t('agentPricing.quickFill.allTiersStep') }}</SelectItem>
                <SelectItem v-for="tier in activeTiers" :key="tier.id" :value="String(tier.id)">
                  {{ getLocalizedText(tier.name) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div class="space-y-1 w-40">
            <Label class="text-[11px]">{{ t('agentPricing.quickFill.ruleMode') }}</Label>
            <Select v-model="quickFill.mode">
              <SelectTrigger class="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="cost_markup">{{ t('agentPricing.quickFill.modeCostMarkup') }}</SelectItem>
                <SelectItem value="retail_discount">{{ t('agentPricing.quickFill.modeRetailDiscount') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div class="space-y-1 w-28">
            <Label class="text-[11px]">
              {{
                quickFill.mode === 'cost_markup'
                  ? t('agentPricing.quickFill.markupPctLabel')
                  : t('agentPricing.quickFill.discountRateLabel')
              }}
            </Label>
            <Input v-model.number="quickFill.value" type="number" step="0.5" class="h-8 text-xs font-mono" />
          </div>

          <div class="space-y-1 w-36">
            <Label class="text-[11px]">{{ t('agentPricing.quickFill.roundingLabel') }}</Label>
            <Select v-model="quickFill.rounding">
              <SelectTrigger class="h-8 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="none">{{ t('supplyPool.policyModal.roundingNone') }}</SelectItem>
                <SelectItem value="ceil_tenth">{{ t('supplyPool.policyModal.roundingTenth') }}</SelectItem>
                <SelectItem value="ceil_int">{{ t('supplyPool.policyModal.roundingInt') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <Button size="sm" variant="secondary" class="h-8 text-xs" @click="applyQuickFillToTier">
            {{ t('agentPricing.quickFill.applyBtn') }}
          </Button>
        </div>
      </div>

      <!-- Matrix Table -->
      <TableSkeleton v-if="matrixLoading" :rows="5" :columns="5" />
      <div v-else-if="!matrix || matrix.items.length === 0" class="py-12 text-center text-sm text-muted-foreground">
        {{ t('agentPricing.matrix.empty') }}
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-sm border-collapse">
          <thead class="border-b bg-muted/40 text-left text-xs font-medium text-muted-foreground">
            <tr>
              <th class="p-3 min-w-[210px]">{{ t('agentPricing.matrix.colSku') }}</th>
              <th class="p-3 min-w-[165px]">{{ t('agentPricing.matrix.colCostRetail') }}</th>
              <th
                v-for="tier in activeTiers"
                :key="tier.id"
                class="p-3 min-w-[260px] border-l bg-muted/20"
              >
                <div class="flex items-center justify-between gap-1">
                  <span class="font-semibold text-foreground">{{ getLocalizedText(tier.name) }}</span>
                  <Badge variant="outline" class="font-mono text-[10px] px-1.5 py-0">
                    ≥¥{{ tier.spend_threshold }}
                  </Badge>
                </div>
                <div class="text-[11px] font-normal text-muted-foreground mt-0.5">
                  {{ t('agentPricing.matrix.colTierSub', { rate: tier.default_discount_rate }) }}
                </div>
              </th>
            </tr>
          </thead>

          <tbody class="divide-y">
            <tr
              v-for="row in matrix.items"
              :key="row.local_sku.id"
              class="align-top hover:bg-muted/10"
              :class="!row.local_sku.upstream_enabled ? 'opacity-65' : ''"
            >
              <!-- Col 1: SKU & SKU API Exposure Switch -->
              <td class="p-3 space-y-2">
                <div>
                  <div class="font-medium">{{ formatSkuSpec(row) }}</div>
                  <div class="text-xs text-muted-foreground font-mono mt-0.5">
                    #{{ row.local_sku.id }} · {{ row.local_sku.sku_code }}
                  </div>
                </div>
                <div class="flex items-center gap-2 text-xs">
                  <Switch
                    :model-value="row.local_sku.upstream_enabled !== false"
                    :disabled="savingExposure"
                    @update:model-value="(v) => handleToggleSkuExposure(row, v === true)"
                  />
                  <span class="text-muted-foreground">
                    {{
                      row.local_sku.upstream_enabled !== false
                        ? t('agentPricing.matrix.skuOpen')
                        : t('agentPricing.matrix.skuHidden')
                    }}
                  </span>
                </div>
                <div class="flex flex-wrap gap-1">
                  <Badge v-if="row.pooled" variant="secondary" class="text-[10px] px-1.5 py-0">
                    {{ t('supplyPool.skuTable.modePooled') }}
                  </Badge>
                  <Badge variant="outline" class="text-[10px] px-1.5 py-0 font-mono">
                    {{
                      row.unlimited_stock
                        ? t('supplyPool.skuTable.unlimited')
                        : `${t('supplyPool.skuTable.stock')}: ${row.visible_stock}`
                    }}
                  </Badge>
                </div>

                <!-- 工作台标准简称 & 双轨库存策略 -->
                <div class="pt-1.5 border-t border-dashed space-y-1.5">
                  <Input
                    v-model="getSkuPolicyDraft(row).agent_display_name"
                    class="h-7 text-xs px-2"
                    :placeholder="t('agentPricing.matrix.agentDisplayNamePlaceholder')"
                    @update:model-value="() => markSkuPolicyDirty(row.local_sku.id)"
                  />
                  <Select
                    :model-value="getSkuPolicyDraft(row).stock_policy"
                    @update:model-value="
                      (v) => {
                        getSkuPolicyDraft(row).stock_policy =
                          v === 'show_strict_cap' ? 'show_strict_cap' : 'hide_allow_backorder'
                        markSkuPolicyDirty(row.local_sku.id)
                      }
                    "
                  >
                    <SelectTrigger class="h-7 text-[11px] px-2">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="hide_allow_backorder">
                        {{ t('agentPricing.matrix.stockPolicyBackorder') }}
                      </SelectItem>
                      <SelectItem value="show_strict_cap">
                        {{ t('agentPricing.matrix.stockPolicyStrictCap') }}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <Input
                    v-model="getSkuPolicyDraft(row).redemption_url_override"
                    class="h-7 text-[11px] font-mono px-2"
                    :placeholder="t('agentPricing.matrix.redemptionUrlOverridePlaceholder')"
                    @update:model-value="() => markSkuPolicyDirty(row.local_sku.id)"
                  />
                </div>
              </td>

              <!-- Col 2: Effective Cost & Retail Price -->
              <td class="p-3 space-y-1.5 text-xs">
                <div class="flex items-center justify-between gap-2">
                  <span class="text-muted-foreground">
                    {{ row.pooled ? t('agentPricing.matrix.poolAnchorCost') : t('agentPricing.matrix.localCost') }}
                  </span>
                  <span class="font-mono font-medium">¥{{ row.effective_cost || '0.00' }}</span>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span class="text-muted-foreground">{{ t('agentPricing.matrix.retailPrice') }}</span>
                  <span class="font-mono font-semibold text-foreground">¥{{ row.local_sku.price_amount }}</span>
                </div>
              </td>

              <!-- Dynamic Tier Cells -->
              <td
                v-for="tier in activeTiers"
                :key="tier.id"
                class="p-3 border-l space-y-2"
              >
                <div class="inline-flex rounded-md border bg-muted/40 p-0.5 text-[11px] w-full">
                  <button
                    type="button"
                    class="flex-1 rounded py-1 px-1.5 transition-colors"
                    :class="
                      getDraft(row.local_sku.id, tier.id).mode === 'inherit'
                        ? 'bg-background shadow-sm font-medium text-foreground'
                        : 'text-muted-foreground hover:text-foreground'
                    "
                    @click="setCellMode(row, tier, 'inherit')"
                  >
                    {{ t('agentPricing.matrix.modeInherit') }}
                  </button>
                  <button
                    type="button"
                    class="flex-1 rounded py-1 px-1.5 transition-colors"
                    :class="
                      getDraft(row.local_sku.id, tier.id).mode === 'fixed'
                        ? 'bg-background shadow-sm font-medium text-foreground'
                        : 'text-muted-foreground hover:text-foreground'
                    "
                    @click="setCellMode(row, tier, 'fixed')"
                  >
                    {{ t('agentPricing.matrix.modeFixed') }}
                  </button>
                  <button
                    type="button"
                    class="flex-1 rounded py-1 px-1.5 transition-colors"
                    :class="
                      getDraft(row.local_sku.id, tier.id).mode === 'cost_markup'
                        ? 'bg-background shadow-sm font-medium text-foreground'
                        : 'text-muted-foreground hover:text-foreground'
                    "
                    @click="setCellMode(row, tier, 'cost_markup')"
                  >
                    {{ t('agentPricing.matrix.modeFormula') }}
                  </button>
                </div>

                <!-- Fixed Mode Input -->
                <div v-if="getDraft(row.local_sku.id, tier.id).mode === 'fixed'" class="flex items-center gap-1.5">
                  <span class="text-xs text-muted-foreground font-mono">¥</span>
                  <Input
                    v-model="getDraft(row.local_sku.id, tier.id).fixed_price"
                    type="number"
                    step="0.01"
                    min="0"
                    class="h-8 text-xs font-mono"
                    :placeholder="t('agentPricing.matrix.fixedPlaceholder')"
                    @update:model-value="() => markDirty(row.local_sku.id, tier.id)"
                  />
                </div>

                <!-- Cost Markup Mode Inputs -->
                <div
                  v-else-if="getDraft(row.local_sku.id, tier.id).mode === 'cost_markup'"
                  class="grid grid-cols-2 gap-1.5 text-[11px]"
                >
                  <div>
                    <span class="text-muted-foreground block mb-0.5">{{ t('agentPricing.matrix.markupPct') }}</span>
                    <Input
                      v-model="getDraft(row.local_sku.id, tier.id).markup_percent"
                      type="number"
                      step="0.5"
                      min="0"
                      class="h-7 text-xs font-mono px-2"
                      @update:model-value="() => markDirty(row.local_sku.id, tier.id)"
                    />
                  </div>
                  <div>
                    <span class="text-muted-foreground block mb-0.5">{{ t('agentPricing.matrix.markupFixed') }}</span>
                    <Input
                      v-model="getDraft(row.local_sku.id, tier.id).markup_fixed"
                      type="number"
                      step="0.1"
                      min="0"
                      class="h-7 text-xs font-mono px-2"
                      @update:model-value="() => markDirty(row.local_sku.id, tier.id)"
                    />
                  </div>
                  <div>
                    <span class="text-muted-foreground block mb-0.5">{{ t('agentPricing.matrix.minPrice') }}</span>
                    <Input
                      v-model="getDraft(row.local_sku.id, tier.id).min_price"
                      type="number"
                      step="0.1"
                      min="0"
                      class="h-7 text-xs font-mono px-2"
                      @update:model-value="() => markDirty(row.local_sku.id, tier.id)"
                    />
                  </div>
                  <div>
                    <span class="text-muted-foreground block mb-0.5">{{ t('agentPricing.quickFill.roundingLabel') }}</span>
                    <Select
                      :model-value="getDraft(row.local_sku.id, tier.id).rounding_mode"
                      @update:model-value="
                        (v) => {
                          getDraft(row.local_sku.id, tier.id).rounding_mode = (v as RoundingMode) || 'none'
                          markDirty(row.local_sku.id, tier.id)
                        }
                      "
                    >
                      <SelectTrigger class="h-7 text-[11px] px-2">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="none">{{ t('supplyPool.policyModal.roundingNone') }}</SelectItem>
                        <SelectItem value="ceil_tenth">{{ t('supplyPool.policyModal.roundingTenth') }}</SelectItem>
                        <SelectItem value="ceil_int">{{ t('supplyPool.policyModal.roundingInt') }}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                </div>

                <!-- Computed Agent Price & Profit Readout -->
                <div
                  v-for="metrics in [previewCellMetrics(row, tier)]"
                  :key="`m-${row.local_sku.id}-${tier.id}`"
                  class="rounded-md px-2.5 py-1.5 text-xs space-y-0.5"
                  :class="
                    metrics.belowCost
                      ? 'bg-destructive/10 border border-destructive/30'
                      : 'bg-muted/30 border border-border/60'
                  "
                >
                  <div class="flex items-center justify-between">
                    <span class="text-[11px] text-muted-foreground">{{ metrics.sourceLabel }}</span>
                    <span class="font-mono font-bold text-sm">
                      ¥{{ metrics.effectiveAgentPrice.toFixed(2) }}
                    </span>
                  </div>
                  <div class="flex items-center justify-between text-[11px]">
                    <span class="text-muted-foreground">{{ t('agentPricing.matrix.unitProfit') }}</span>
                    <span
                      class="font-mono font-medium flex items-center gap-1"
                      :class="
                        metrics.belowCost
                          ? 'text-destructive'
                          : 'text-emerald-600 dark:text-emerald-400'
                      "
                    >
                      <AlertTriangle v-if="metrics.belowCost" class="h-3 w-3" />
                      {{ metrics.unitProfit >= 0 ? '+' : '' }}¥{{ metrics.unitProfit.toFixed(2) }}
                      ({{ metrics.marginPct.toFixed(1) }}%)
                    </span>
                  </div>
                  <div v-if="metrics.cappedAtRetail" class="text-[10px] text-amber-600 dark:text-amber-400">
                    {{ t('agentPricing.matrix.cappedAtRetailHint') }}
                  </div>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Matrix Footer Action Bar -->
      <div
        v-if="matrix && matrix.items.length > 0"
        class="p-4 border-t bg-muted/20 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between"
      >
        <div class="text-xs text-muted-foreground flex items-center gap-2">
          <CheckCircle2 v-if="totalDirtyCount === 0" class="h-4 w-4 text-emerald-600" />
          <span>
            {{
              totalDirtyCount > 0
                ? t('agentPricing.matrix.unsavedChanges', { count: totalDirtyCount })
                : t('agentPricing.matrix.allSynced')
            }}
          </span>
        </div>
        <div class="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            :disabled="totalDirtyCount === 0 || savingMatrix"
            @click="hydrateDraftsFromMatrix(matrix)"
          >
            <RotateCcw class="h-3.5 w-3.5 mr-1" />
            {{ t('agentPricing.matrix.resetBtn') }}
          </Button>
          <Button size="sm" :disabled="savingMatrix" @click="handleSaveMatrix">
            <Save class="h-3.5 w-3.5 mr-1.5" />
            {{ t('agentPricing.matrix.saveBtn') }}
          </Button>
        </div>
      </div>
    </div>
      </TabsContent>

      <!-- Tab 2: 代理经营与管理 (2026 Unified Operations Ledger & Profile) -->
      <TabsContent value="agents" class="mt-4 space-y-4">
        <!-- Layer 1: Window Switcher & Toolbar -->
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="inline-flex items-center rounded-lg border bg-muted/40 p-1 text-xs w-fit">
            <button
              v-for="win in (['today', '7d', '30d', 'all'] as AgentOperationsWindow[])"
              :key="win"
              type="button"
              class="rounded-md px-3 py-1.5 font-medium transition-all"
              :class="
                opsWindow === win
                  ? 'bg-background text-foreground shadow-sm'
                  : 'text-muted-foreground hover:text-foreground'
              "
              @click="changeOpsWindow(win)"
            >
              {{
                win === 'today'
                  ? t('agentPricing.ops.windowToday')
                  : win === '7d'
                    ? t('agentPricing.ops.window7d')
                    : win === '30d'
                      ? t('agentPricing.ops.window30d')
                      : t('agentPricing.ops.windowAll')
              }}
            </button>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="outline" :disabled="opsLoading" @click="fetchAgentOperations">
              <RefreshCw class="h-3.5 w-3.5 mr-1.5" :class="opsLoading ? 'animate-spin' : ''" />
              {{ t('admin.common.refresh') }}
            </Button>
            <Button size="sm" @click="openGrantAgentModal">
              <UserPlus class="h-3.5 w-3.5 mr-1.5" />
              {{ t('agentPricing.actions.grantAgent') }}
            </Button>
          </div>
        </div>

        <!-- Layer 2: 4 Top Operations KPI Cards -->
        <div class="grid grid-cols-1 sm:grid-cols-2 xl:grid-cols-4 gap-3.5">
          <!-- KPI 1: Net GMV & Site Share -->
          <div class="rounded-xl border bg-card p-4 space-y-2">
            <div class="flex items-center justify-between text-xs text-muted-foreground">
              <span class="font-medium">{{ t('agentPricing.ops.kpiNetGmv') }}</span>
              <TrendingUp class="h-4 w-4 text-sky-600 dark:text-sky-400" />
            </div>
            <div class="flex items-baseline gap-2">
              <span class="text-2xl font-bold font-mono tracking-tight">
                ¥{{ opsOverview?.kpi?.net_gmv ?? '0.00' }}
              </span>
              <Badge variant="secondary" class="text-[11px] font-mono">
                {{ t('agentPricing.ops.kpiSiteShare', { rate: opsOverview?.kpi?.site_share_pct ?? '0.0' }) }}
              </Badge>
            </div>
            <div class="flex items-center justify-between text-[11px] text-muted-foreground">
              <span>{{ t('agentPricing.ops.kpiValidOrders', { count: opsOverview?.kpi?.valid_order_count ?? 0 }) }}</span>
              <span v-if="(opsOverview?.kpi?.refund_order_count ?? 0) > 0" class="text-amber-600 dark:text-amber-400">
                {{ t('agentPricing.ops.kpiRefundOrders', { count: opsOverview?.kpi?.refund_order_count ?? 0 }) }}
              </span>
            </div>
          </div>

          <!-- KPI 2: Net Gross Profit & Blended Margin -->
          <div class="rounded-xl border bg-card p-4 space-y-2">
            <div class="flex items-center justify-between text-xs text-muted-foreground">
              <span class="font-medium">{{ t('agentPricing.ops.kpiNetProfit') }}</span>
              <BarChart3 class="h-4 w-4 text-emerald-600 dark:text-emerald-400" />
            </div>
            <div class="flex items-baseline gap-2">
              <span class="text-2xl font-bold font-mono tracking-tight text-emerald-600 dark:text-emerald-400">
                ¥{{ opsOverview?.kpi?.net_profit ?? '0.00' }}
              </span>
              <Badge variant="outline" class="text-[11px] font-mono border-emerald-500/30 text-emerald-700 dark:text-emerald-400">
                {{ t('agentPricing.ops.kpiMarginRate', { rate: opsOverview?.kpi?.profit_margin_pct ?? '0.0' }) }}
              </Badge>
            </div>
            <p class="text-[11px] text-muted-foreground truncate">
              {{ t('agentPricing.ops.kpiProfitHint') }}
            </p>
          </div>

          <!-- KPI 3: Agent Wallet Float & Low Balance Alert -->
          <div class="rounded-xl border bg-card p-4 space-y-2">
            <div class="flex items-center justify-between text-xs text-muted-foreground">
              <span class="font-medium">{{ t('agentPricing.ops.kpiWalletFloat') }}</span>
              <Wallet class="h-4 w-4 text-indigo-600 dark:text-indigo-400" />
            </div>
            <div class="text-2xl font-bold font-mono tracking-tight">
              ¥{{ opsOverview?.kpi?.total_wallet_float ?? '0.00' }}
            </div>
            <div class="flex items-center justify-between text-[11px]">
              <button
                v-if="(opsOverview?.kpi?.low_balance_agent_count ?? 0) > 0"
                type="button"
                class="inline-flex items-center gap-1 text-amber-600 dark:text-amber-400 font-medium hover:underline"
                @click="opsQuickFilter = 'low_balance'"
              >
                <AlertTriangle class="h-3 w-3" />
                {{ t('agentPricing.ops.kpiLowBalanceAlert', { count: opsOverview?.kpi?.low_balance_agent_count ?? 0 }) }}
              </button>
              <span v-else class="text-emerald-600 dark:text-emerald-400 flex items-center gap-1">
                <CheckCircle2 class="h-3 w-3" />
                {{ t('agentPricing.ops.kpiWalletHealthy') }}
              </span>
            </div>
          </div>

          <!-- KPI 4: Active Buyers / Approved & Tier Distribution + Webhook Rate -->
          <div class="rounded-xl border bg-card p-4 space-y-2">
            <div class="flex items-center justify-between text-xs text-muted-foreground">
              <span class="font-medium">{{ t('agentPricing.ops.kpiActiveBuyers') }}</span>
              <Activity class="h-4 w-4 text-violet-600 dark:text-violet-400" />
            </div>
            <div class="flex items-baseline justify-between gap-2">
              <div class="text-2xl font-bold font-mono tracking-tight">
                {{ opsOverview?.kpi?.active_buyer_count ?? 0 }}
                <span class="text-sm font-normal text-muted-foreground">
                  / {{ opsOverview?.kpi?.approved_agent_count ?? 0 }}
                </span>
              </div>
              <span class="text-[11px] font-mono text-muted-foreground">
                {{ t('agentPricing.ops.kpiCallbackRate', { rate: opsOverview?.kpi?.callback_success_pct ?? '100.0' }) }}
              </span>
            </div>
            <div class="flex flex-wrap items-center gap-1 text-[10px]">
              <span
                v-for="td in opsOverview?.kpi?.tier_distribution || []"
                :key="td.tier_id"
                class="inline-flex items-center gap-1 rounded bg-muted px-1.5 py-0.5 font-mono text-muted-foreground"
              >
                {{ getLocalizedText(td.name) }}: <strong class="text-foreground">{{ td.count }}</strong>
              </span>
              <button
                v-if="(opsOverview?.kpi?.dormant_agent_count ?? 0) > 0"
                type="button"
                class="text-muted-foreground hover:text-foreground hover:underline ml-auto"
                @click="opsQuickFilter = 'dormant'"
              >
                {{ t('agentPricing.ops.kpiDormantCount', { count: opsOverview?.kpi?.dormant_agent_count ?? 0 }) }}
              </button>
            </div>
          </div>
        </div>

        <!-- Layer 3: Top Picked SKUs & Actionable Signals -->
        <div class="grid grid-cols-1 xl:grid-cols-12 gap-4">
          <!-- Left: Top Picked SKUs Horizontal Bars -->
          <div class="xl:col-span-7 rounded-xl border bg-card p-4 space-y-3">
            <div class="flex items-center justify-between gap-2">
              <div>
                <h3 class="text-sm font-semibold flex items-center gap-1.5">
                  <Flame class="h-4 w-4 text-orange-500" />
                  {{ t('agentPricing.ops.topSkusTitle') }}
                </h3>
                <p class="text-xs text-muted-foreground mt-0.5">{{ t('agentPricing.ops.topSkusSub') }}</p>
              </div>
            </div>

            <div
              v-if="!opsOverview?.top_skus || opsOverview.top_skus.length === 0"
              class="py-8 text-center text-xs text-muted-foreground"
            >
              {{ t('agentPricing.ops.topSkusEmpty') }}
            </div>
            <div v-else class="space-y-2.5">
              <div
                v-for="(item, idx) in opsOverview.top_skus"
                :key="item.sku_id"
                class="space-y-1"
              >
                <div class="flex items-center justify-between gap-2 text-xs">
                  <div class="flex items-center gap-2 min-w-0">
                    <span class="font-mono text-[11px] text-muted-foreground w-4 shrink-0">#{{ idx + 1 }}</span>
                    <span class="font-medium truncate">
                      {{ formatProductSpecLabel(item.product_title, item.spec_values, item.sku_code) }}
                    </span>
                  </div>
                  <div class="flex items-center gap-2.5 shrink-0 font-mono text-xs">
                    <span class="text-muted-foreground text-[11px]">
                      {{ t('agentPricing.ops.topSkusUnits', { count: item.units, total: item.order_count }) }}
                    </span>
                    <span class="font-semibold">¥{{ item.net_gmv }}</span>
                    <span class="text-emerald-600 dark:text-emerald-400 text-[11px]">
                      {{ t('agentPricing.ops.topSkusProfit', { amount: item.net_profit }) }}
                    </span>
                  </div>
                </div>
                <div class="h-1.5 w-full rounded-full bg-muted overflow-hidden">
                  <div
                    class="h-full rounded-full bg-sky-500/80 transition-all"
                    :style="{ width: `${Math.max(4, Math.round(((Number(item.net_gmv) || 0) / topSkuMaxGmv) * 100))}%` }"
                  />
                </div>
              </div>
            </div>
          </div>

          <!-- Right: Actionable Signals -->
          <div class="xl:col-span-5 rounded-xl border bg-card p-4 space-y-3">
            <div>
              <h3 class="text-sm font-semibold flex items-center gap-1.5">
                <Sparkles class="h-4 w-4 text-amber-500" />
                {{ t('agentPricing.ops.signalsTitle') }}
              </h3>
              <p class="text-xs text-muted-foreground mt-0.5">{{ t('agentPricing.ops.signalsSub') }}</p>
            </div>

            <div
              v-if="!hasAnySignal"
              class="py-8 text-center text-xs text-muted-foreground flex flex-col items-center gap-1.5"
            >
              <CheckCircle2 class="h-5 w-5 text-emerald-500" />
              <span>{{ t('agentPricing.ops.signalsAllClear') }}</span>
            </div>

            <div v-else class="space-y-2.5 text-xs">
              <!-- Signal 1: Pending Manual Fulfillment Agent Orders -->
              <div
                v-if="(opsOverview?.signals?.pending_manual_orders?.length || 0) > 0"
                class="rounded-lg border border-sky-500/30 bg-sky-500/5 p-2.5 space-y-1.5"
              >
                <div class="flex items-center justify-between">
                  <span class="font-semibold text-sky-700 dark:text-sky-300 flex items-center gap-1">
                    <Clock class="h-3.5 w-3.5" />
                    {{
                      t('agentPricing.ops.signalManualTitle', {
                        count: opsOverview?.signals?.pending_manual_total ?? 0,
                      })
                    }}
                  </span>
                  <a
                    :href="pendingManualOrdersLink"
                    class="text-[11px] font-medium text-primary hover:underline"
                  >
                    {{ t('agentPricing.ops.signalManualAction') }}
                  </a>
                </div>
                <div
                  v-for="mo in (opsOverview?.signals?.pending_manual_orders || []).slice(0, 5)"
                  :key="mo.order_id"
                  class="flex items-center justify-between gap-2 text-[11px] py-0.5"
                >
                  <div class="min-w-0 flex items-center gap-1.5">
                    <Badge
                      v-if="mo.is_mto_backorder"
                      variant="secondary"
                      class="text-[10px] px-1.5 py-0 shrink-0 border-sky-500/30 text-sky-700 dark:text-sky-300"
                    >
                      {{ t('agentPricing.ops.mtoBadge') }}
                    </Badge>
                    <a
                      :href="orderDetailLink(mo.order_id)"
                      class="truncate hover:underline text-foreground font-mono"
                    >
                      {{ mo.order_no }} · {{ formatProductSpecLabel(mo.product_title, mo.spec_values) }}
                      <template v-if="mo.quantity">×{{ mo.quantity }}</template>
                    </a>
                  </div>
                  <div class="flex items-center gap-1.5 shrink-0">
                    <span class="font-mono text-muted-foreground">¥{{ mo.amount }}</span>
                    <Button
                      size="sm"
                      variant="secondary"
                      class="h-6 px-2 text-[11px]"
                      @click="openMtoDeliverModal(mo)"
                    >
                      <PackageCheck class="h-3 w-3 mr-1" />
                      {{ t('agentPricing.ops.mtoDeliverBtn') }}
                    </Button>
                  </div>
                </div>
              </div>

              <!-- Signal 2: Active Agents with Low Wallet Balance (< ¥200) -->
              <div
                v-if="(opsOverview?.signals?.low_balance_agents?.length || 0) > 0"
                class="rounded-lg border border-amber-500/30 bg-amber-500/5 p-2.5 space-y-1.5"
              >
                <div class="flex items-center justify-between">
                  <span class="font-semibold text-amber-700 dark:text-amber-300 flex items-center gap-1">
                    <AlertTriangle class="h-3.5 w-3.5" />
                    {{ t('agentPricing.ops.signalLowBalanceTitle') }}
                  </span>
                  <button
                    type="button"
                    class="text-[11px] font-medium text-primary hover:underline"
                    @click="opsQuickFilter = 'low_balance'"
                  >
                    {{ t('agentPricing.ops.signalLowBalanceAction') }}
                  </button>
                </div>
                <div
                  v-for="lb in (opsOverview?.signals?.low_balance_agents || []).slice(0, 3)"
                  :key="lb.credential_id"
                  class="flex items-center justify-between gap-2 text-[11px]"
                >
                  <button
                    type="button"
                    class="truncate hover:underline text-left text-foreground"
                    @click="openAgentProfileModal(lb.credential_id)"
                  >
                    {{ lb.display_name || lb.email }}
                  </button>
                  <span class="font-mono text-amber-700 dark:text-amber-300 shrink-0">
                    {{ t('agentPricing.ops.signalLowBalanceMeta', { amount: lb.wallet_balance, count: lb.orders_7d }) }}
                  </span>
                </div>
              </div>

              <!-- Signal 3: Near Next Tier Upgrade (>= 75%) -->
              <div
                v-if="(opsOverview?.signals?.near_upgrade_agents?.length || 0) > 0"
                class="rounded-lg border border-emerald-500/30 bg-emerald-500/5 p-2.5 space-y-1.5"
              >
                <div class="font-semibold text-emerald-700 dark:text-emerald-300 flex items-center gap-1">
                  <TrendingUp class="h-3.5 w-3.5" />
                  {{ t('agentPricing.ops.signalNearUpgradeTitle') }}
                </div>
                <div
                  v-for="nu in (opsOverview?.signals?.near_upgrade_agents || []).slice(0, 3)"
                  :key="nu.credential_id"
                  class="flex items-center justify-between gap-2 text-[11px]"
                >
                  <button
                    type="button"
                    class="truncate hover:underline text-left text-foreground"
                    @click="openAgentProfileModal(nu.credential_id)"
                  >
                    {{ nu.display_name || nu.email }}
                  </button>
                  <span class="font-mono text-emerald-700 dark:text-emerald-300 shrink-0">
                    {{
                      t('agentPricing.ops.signalNearUpgradeMeta', {
                        tier: getLocalizedText(nu.next_tier_name),
                        amount: nu.remaining_amount,
                        rate: nu.progress_pct,
                      })
                    }}
                  </span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Layer 4: Agent Operations Ledger Table -->
        <div class="rounded-xl border bg-card overflow-hidden">
          <div class="p-4 border-b flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
            <!-- Quick Filter Pills -->
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                v-for="pill in ([
                  { key: 'approved', label: t('agentPricing.ops.filterApproved', { count: opsFilterCounts.approved }) },
                  { key: 'active', label: t('agentPricing.ops.filterActive', { count: opsFilterCounts.active }) },
                  { key: 'low_balance', label: t('agentPricing.ops.filterLowBalance', { count: opsFilterCounts.low_balance }) },
                  { key: 'dormant', label: t('agentPricing.ops.filterDormant', { count: opsFilterCounts.dormant }) },
                  { key: 'other', label: t('agentPricing.ops.filterOther', { count: opsFilterCounts.other }) },
                ] as { key: OpsQuickFilter; label: string }[])"
                :key="pill.key"
                type="button"
                class="rounded-full border px-3 py-1 text-xs transition-colors"
                :class="
                  opsQuickFilter === pill.key
                    ? 'border-primary bg-primary/10 text-primary font-medium'
                    : 'border-border bg-background text-muted-foreground hover:text-foreground'
                "
                @click="opsQuickFilter = pill.key"
              >
                {{ pill.label }}
              </button>
            </div>

            <!-- Search & Sort -->
            <div class="flex flex-wrap items-center gap-2">
              <div class="relative w-full sm:w-56">
                <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  v-model="opsSearch"
                  class="pl-8 h-9 text-xs"
                  :placeholder="t('apiCredentials.filters.searchPlaceholder')"
                />
              </div>
              <Select v-model="opsSort">
                <SelectTrigger class="h-9 w-[185px] text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="gmv">{{ t('agentPricing.ops.sortGmv') }}</SelectItem>
                  <SelectItem value="profit">{{ t('agentPricing.ops.sortProfit') }}</SelectItem>
                  <SelectItem value="orders">{{ t('agentPricing.ops.sortOrders') }}</SelectItem>
                  <SelectItem value="balance_asc">{{ t('agentPricing.ops.sortBalanceAsc') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <TableSkeleton v-if="opsLoading && !opsOverview" :rows="5" :columns="7" />
          <div
            v-else-if="filteredSortedAgents.length === 0"
            class="py-12 text-center text-sm text-muted-foreground"
          >
            {{ t('agentPricing.agentsTab.empty') }}
          </div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="border-b bg-muted/40 text-left text-xs font-medium text-muted-foreground">
                <tr>
                  <th class="p-3 min-w-[200px]">{{ t('agentPricing.ops.colAgent') }}</th>
                  <th class="p-3 min-w-[190px]">{{ t('agentPricing.ops.colTierProgress') }}</th>
                  <th class="p-3 min-w-[155px]">{{ t('agentPricing.ops.colWallet') }}</th>
                  <th class="p-3 min-w-[145px]">{{ t('agentPricing.ops.colWindowPerf') }}</th>
                  <th class="p-3 min-w-[200px]">{{ t('agentPricing.ops.colProfitSkus') }}</th>
                  <th class="p-3 min-w-[155px]">{{ t('agentPricing.ops.colActivity') }}</th>
                  <th class="p-3 text-right min-w-[200px]">{{ t('agentPricing.ops.colActions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <tr
                  v-for="cred in filteredSortedAgents"
                  :key="cred.id"
                  class="hover:bg-muted/20 align-top"
                  :class="!cred.is_active ? 'opacity-65' : ''"
                >
                  <!-- Col 1: Agent Identity & API Key + IP Whitelist Badge -->
                  <td class="p-3 text-xs space-y-1">
                    <div class="flex items-center gap-1.5">
                      <button
                        type="button"
                        class="font-semibold text-foreground hover:text-primary hover:underline text-left"
                        @click="openAgentProfileModal(cred.id)"
                      >
                        {{ cred.display_name || cred.email || `#${cred.user_id}` }}
                      </button>
                      <Badge v-if="!cred.is_active" variant="outline" class="text-[10px] px-1.5 py-0">
                        OFF
                      </Badge>
                      <Badge
                        v-if="cred.status !== 'approved'"
                        variant="secondary"
                        class="text-[10px] px-1.5 py-0"
                      >
                        {{ formatCredStatusLabel(cred.status) }}
                      </Badge>
                    </div>
                    <div class="text-muted-foreground break-all">{{ cred.email || '-' }}</div>
                    <div class="flex flex-wrap items-center gap-1.5 pt-0.5">
                      <a
                        :href="userDetailLink(cred.user_id)"
                        target="_blank"
                        rel="noopener"
                        class="font-mono text-[11px] text-primary hover:underline"
                      >
                        UID #{{ cred.user_id }}
                      </a>
                      <span class="text-muted-foreground">·</span>
                      <span class="font-mono text-[11px] text-muted-foreground">
                        {{ cred.api_key ? `${cred.api_key.slice(0, 12)}…` : '-' }}
                      </span>
                      <Badge
                        v-if="cred.status === 'approved'"
                        :variant="cred.ip_whitelist?.length ? 'secondary' : 'outline'"
                        class="cursor-pointer text-[10px] px-1.5 py-0 font-mono"
                        @click="openIPWhitelistModal(cred)"
                      >
                        {{
                          cred.ip_whitelist?.length
                            ? t('apiCredentials.ipWhitelist.count', { count: cred.ip_whitelist.length })
                            : t('apiCredentials.ipWhitelist.unset')
                        }}
                      </Badge>
                    </div>
                  </td>

                  <!-- Col 2: Effective Tier Selector & Upgrade Progress Bar -->
                  <td class="p-3 space-y-1.5">
                    <Select
                      v-if="cred.status === 'approved'"
                      :model-value="cred.override_agent_tier_id ? String(cred.override_agent_tier_id) : '__auto__'"
                      :disabled="savingAgentTierCredId === cred.id"
                      @update:model-value="(v) => handleChangeCredAgentTier(cred, v)"
                    >
                      <SelectTrigger class="h-8 text-xs w-[172px]">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="__auto__">
                          {{ t('apiCredentials.agentTier.auto') }}
                          <template v-if="!cred.is_tier_locked && cred.effective_tier_id > 0">
                            ({{ getLocalizedText(cred.effective_tier_name) }})
                          </template>
                        </SelectItem>
                        <SelectItem v-for="tier in activeTiers" :key="tier.id" :value="String(tier.id)">
                          {{ t('apiCredentials.agentTier.lockedPrefix') }}{{ getLocalizedText(tier.name) }}
                        </SelectItem>
                      </SelectContent>
                    </Select>

                    <div v-if="cred.status === 'approved'" class="space-y-1 max-w-[172px]">
                      <div class="flex items-center justify-between text-[11px]">
                        <span class="font-medium text-foreground truncate">
                          {{ cred.effective_tier_id > 0 ? getLocalizedText(cred.effective_tier_name) : '-' }}
                        </span>
                        <span v-if="cred.is_tier_locked" class="text-[10px] text-amber-600 dark:text-amber-400">
                          {{ t('agentPricing.ops.tierLockedBadge') }}
                        </span>
                        <span v-else class="font-mono text-[10px] text-muted-foreground">
                          {{ cred.progress_pct }}%
                        </span>
                      </div>
                      <div class="h-1.5 w-full rounded-full bg-muted overflow-hidden">
                        <div
                          class="h-full rounded-full transition-all"
                          :class="cred.progress_pct >= 100 ? 'bg-emerald-500' : 'bg-primary'"
                          :style="{ width: `${Math.min(100, Math.max(4, cred.progress_pct))}%` }"
                        />
                      </div>
                      <div class="text-[10px] text-muted-foreground truncate">
                        <template v-if="cred.next_tier_name && cred.remaining_to_next">
                          {{
                            t('agentPricing.ops.tierNextRemain', {
                              tier: getLocalizedText(cred.next_tier_name),
                              amount: cred.remaining_to_next,
                            })
                          }}
                        </template>
                        <template v-else>
                          {{ t('agentPricing.ops.tierMaxReached') }}
                        </template>
                      </div>
                    </div>
                  </td>

                  <!-- Col 3: Wallet Balance & Cumulative Spend / Recharge -->
                  <td class="p-3 text-xs space-y-1">
                    <div class="flex items-center gap-1.5">
                      <span
                        class="font-mono font-bold text-sm"
                        :class="cred.is_low_balance ? 'text-amber-600 dark:text-amber-400' : 'text-foreground'"
                      >
                        ¥{{ cred.wallet_balance }}
                      </span>
                      <Badge
                        v-if="cred.is_low_balance"
                        variant="outline"
                        class="text-[10px] px-1.5 py-0 border-amber-500/40 text-amber-600 dark:text-amber-400"
                      >
                        {{ t('agentPricing.ops.walletLowBadge') }}
                      </Badge>
                    </div>
                    <div class="text-[11px] font-mono text-muted-foreground">
                      {{
                        t('agentPricing.ops.spentAndRecharged', {
                          amount: cred.total_spent,
                          total: cred.total_recharged,
                        })
                      }}
                    </div>
                  </td>

                  <!-- Col 4: Window Net GMV & Orders + All-Time Sub -->
                  <td class="p-3 text-xs space-y-1">
                    <div class="flex items-baseline gap-1.5">
                      <span class="font-mono font-bold text-sm">¥{{ cred.window_net_gmv }}</span>
                      <span class="text-[11px] text-muted-foreground">
                        {{ t('agentPricing.ops.windowOrdersCount', { count: cred.window_orders }) }}
                      </span>
                    </div>
                    <div class="text-[11px] font-mono text-muted-foreground">
                      {{
                        t('agentPricing.ops.allTimeSub', {
                          amount: cred.all_time_net_gmv,
                          count: cred.all_time_orders,
                        })
                      }}
                    </div>
                  </td>

                  <!-- Col 5: Net Profit & Margin + Top Picked SKU Tags -->
                  <td class="p-3 text-xs space-y-1.5">
                    <div class="flex items-center gap-1.5">
                      <span class="font-mono font-semibold text-emerald-600 dark:text-emerald-400">
                        +¥{{ cred.window_net_profit }}
                      </span>
                      <span
                        v-if="cred.window_orders > 0"
                        class="rounded bg-emerald-500/10 px-1.5 py-0.5 font-mono text-[10px] text-emerald-700 dark:text-emerald-300"
                      >
                        {{ t('agentPricing.ops.marginBadge', { rate: cred.window_margin_pct }) }}
                      </span>
                    </div>
                    <div v-if="cred.top_sku_tags?.length" class="flex flex-wrap gap-1">
                      <span
                        v-for="tag in cred.top_sku_tags"
                        :key="tag.sku_id"
                        class="inline-flex items-center gap-1 rounded border bg-muted/40 px-1.5 py-0.5 text-[10px] text-muted-foreground max-w-[180px] truncate"
                      >
                        {{ formatProductSpecLabel(tag.product_title, tag.spec_values, tag.sku_code) }}
                        <strong class="font-mono text-foreground">×{{ tag.units }}</strong>
                      </span>
                    </div>
                    <div v-else class="text-[11px] text-muted-foreground">
                      {{ t('agentPricing.ops.noSkuTags') }}
                    </div>
                  </td>

                  <!-- Col 6: Last Order & Last API Activity -->
                  <td class="p-3 text-xs text-muted-foreground space-y-1">
                    <div>
                      <span class="text-[11px]">{{ t('agentPricing.ops.lastOrderLabel') }}: </span>
                      <span class="font-mono text-[11px] text-foreground">
                        {{ cred.last_order_at ? formatDateTime(cred.last_order_at) : t('agentPricing.ops.neverOrdered') }}
                      </span>
                    </div>
                    <div class="text-[11px]">
                      {{ t('agentPricing.ops.lastApiUsedLabel') }}: {{ formatDateTime(cred.last_used_at) }}
                    </div>
                    <Badge
                      v-if="cred.is_dormant"
                      variant="outline"
                      class="text-[10px] px-1.5 py-0 text-muted-foreground"
                    >
                      {{ t('agentPricing.ops.dormantBadge') }}
                    </Badge>
                  </td>

                  <!-- Col 7: Actions -->
                  <td class="p-3 text-right">
                    <div class="inline-flex flex-wrap justify-end gap-1">
                      <Button
                        v-if="cred.status === 'pending_review'"
                        size="xs"
                        variant="default"
                        @click="handleLegacyApprove(cred)"
                      >
                        {{ t('apiCredentials.actions.approve') }}
                      </Button>
                      <Button
                        v-if="cred.status === 'approved'"
                        size="xs"
                        variant="secondary"
                        @click="openAgentProfileModal(cred.id)"
                      >
                        {{ t('agentPricing.ops.actionProfile') }}
                      </Button>
                      <Button
                        v-if="cred.status === 'approved'"
                        as="a"
                        :href="agentOrdersLink(cred.user_id)"
                        size="xs"
                        variant="outline"
                      >
                        {{ t('agentPricing.ops.actionOrders') }}
                      </Button>
                      <Button
                        v-if="cred.status === 'approved'"
                        size="xs"
                        variant="outline"
                        @click="openIPWhitelistModal(cred)"
                      >
                        IP
                      </Button>
                      <Button
                        v-if="cred.status === 'approved'"
                        size="xs"
                        :variant="cred.is_active ? 'outline' : 'default'"
                        @click="handleToggleCredActive(cred)"
                      >
                        {{ cred.is_active ? t('apiCredentials.actions.disable') : t('apiCredentials.actions.enable') }}
                      </Button>
                      <Button size="xs" variant="destructive" @click="handleDeleteCred(cred)">
                        {{ t('apiCredentials.actions.delete') }}
                      </Button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </TabsContent>
    </Tabs>

    <AgentTierModal
      v-model:open="showTierModal"
      :editing-tier="editingTier"
      :next-sort-order="nextTierSortOrder"
      @saved="handleTierSaved"
    />

    <AgentBatchExposureModal
      v-model:open="showBatchModal"
      @changed="handleBatchExposureChanged"
    />

    <AgentGrantModal
      v-model:open="showGrantModal"
      :active-tiers="activeTiers"
      @granted="handleAgentGranted"
    />

    <AgentIpWhitelistModal
      v-model:open="showIPModal"
      :credential="editingIPCred"
      @saved="handleIPWhitelistSaved"
    />

    <AgentAnnouncementModal
      v-model:open="showAnnouncementModal"
      v-model:enabled="policyForm.announcement_enabled"
      v-model:title="policyForm.announcement_title"
      v-model:markdown="policyForm.announcement_markdown"
      :saving="policySaving"
      @save="handleSavePolicy"
    />

    <AgentMtoDeliverModal
      v-model:open="showMtoModal"
      :order="activeMtoOrder"
      @delivered="fetchAgentOperations"
    />

    <AgentProfileModal
      v-model:open="showProfileModal"
      :credential-id="profileCredentialId"
    />
  </div>
</template>
