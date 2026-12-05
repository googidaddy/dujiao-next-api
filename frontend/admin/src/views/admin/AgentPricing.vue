<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useDebounceFn } from '@vueuse/core'
import {
  AlertTriangle,
  ArrowUpRight,
  CheckCircle2,
  Edit3,
  Globe,
  Layers,
  Lock,
  Plus,
  RotateCcw,
  Save,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-vue-next'
import {
  adminAPI,
  type ClearAgentTierPriceItemPayload,
  type ProductAgentMatrixView,
  type ProductAgentSKUMatrixRow,
  type SaveAgentTierPriceItemPayload,
} from '@/api/admin'
import type { AdminApiCredential, AdminProduct, AdminUser, AgentTier, PooledProductBadge } from '@/api/types'
import ProductSearchCombobox from '@/components/admin/ProductSearchCombobox.vue'
import IdCell from '@/components/IdCell.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import TableSkeleton from '@/components/TableSkeleton.vue'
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
const policyForm = reactive({
  min_spend_or_recharge_amount: '1000.00',
  api_doc_url: '',
})

const fetchPolicy = async () => {
  policyLoading.value = true
  try {
    const res = await adminAPI.getApiCredentialPolicy()
    const data = res.data?.data
    if (data) {
      policyForm.min_spend_or_recharge_amount = String(data.min_spend_or_recharge_amount ?? '1000.00')
      policyForm.api_doc_url = String(data.api_doc_url ?? '')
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
    })
    const saved = res.data?.data
    if (saved) {
      policyForm.min_spend_or_recharge_amount = String(saved.min_spend_or_recharge_amount ?? minVal.toFixed(2))
      policyForm.api_doc_url = String(saved.api_doc_url ?? '')
    }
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
const savingTier = ref(false)
const editingTierId = ref<number>(0)

const tierForm = reactive({
  name_zh_cn: '',
  name_zh_tw: '',
  name_en_us: '',
  slug: '',
  sort_order: 10,
  spend_threshold: 1000,
  recharge_threshold: 1000,
  default_discount_rate: 100,
  is_active: true,
})

const sortedTiers = computed(() =>
  [...tiers.value].sort((a, b) => (a.sort_order !== b.sort_order ? a.sort_order - b.sort_order : a.id - b.id)),
)

const activeTiers = computed(() => sortedTiers.value.filter((tier) => tier.is_active))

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
  editingTierId.value = 0
  const maxSort = sortedTiers.value.reduce((m, item) => Math.max(m, item.sort_order), 0)
  tierForm.name_zh_cn = ''
  tierForm.name_zh_tw = ''
  tierForm.name_en_us = ''
  tierForm.slug = ''
  tierForm.sort_order = maxSort + 10
  tierForm.spend_threshold = 10000
  tierForm.recharge_threshold = 10000
  tierForm.default_discount_rate = 100
  tierForm.is_active = true
  showTierModal.value = true
}

const openEditTierModal = (tier: AgentTier) => {
  editingTierId.value = tier.id
  tierForm.name_zh_cn = tier.name?.['zh-CN'] || ''
  tierForm.name_zh_tw = tier.name?.['zh-TW'] || tier.name?.['zh-CN'] || ''
  tierForm.name_en_us = tier.name?.['en-US'] || tier.name?.['zh-CN'] || ''
  tierForm.slug = tier.slug
  tierForm.sort_order = tier.sort_order
  tierForm.spend_threshold = Number(tier.spend_threshold || 0)
  tierForm.recharge_threshold = Number(tier.recharge_threshold || 0)
  tierForm.default_discount_rate = Number(tier.default_discount_rate || 100)
  tierForm.is_active = tier.is_active
  showTierModal.value = true
}

const submitTierModal = async () => {
  const zhCN = tierForm.name_zh_cn.trim()
  const slug = tierForm.slug.trim()
  if (!zhCN || !slug) {
    notifyError(t('agentPricing.messages.tierRequired'))
    return
  }
  savingTier.value = true
  try {
    const payload = {
      name: {
        'zh-CN': zhCN,
        'zh-TW': tierForm.name_zh_tw.trim() || zhCN,
        'en-US': tierForm.name_en_us.trim() || zhCN,
      },
      slug,
      sort_order: Number(tierForm.sort_order) || 10,
      spend_threshold: Math.max(0, Number(tierForm.spend_threshold) || 0),
      recharge_threshold: Math.max(0, Number(tierForm.recharge_threshold) || 0),
      default_discount_rate: Math.min(100, Math.max(1, Number(tierForm.default_discount_rate) || 100)),
      is_active: tierForm.is_active,
    }
    if (editingTierId.value > 0) {
      await adminAPI.updateAgentTier(editingTierId.value, payload)
    } else {
      await adminAPI.createAgentTier(payload)
    }
    notifySuccess(t('agentPricing.messages.tierSaved'))
    showTierModal.value = false
    await fetchTiers()
    if (selectedProductId.value > 0) {
      await fetchMatrix(selectedProductId.value)
    }
  } catch (err) {
    reportError(err)
  } finally {
    savingTier.value = false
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
const matrix = ref<ProductAgentMatrixView | null>(null)
const cellDrafts = reactive<Record<string, MatrixCellDraft>>({})
const dirtyKeys = ref<Set<string>>(new Set())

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
  dirtyKeys.value = new Set()
  if (!data) return
  const tierList = data.tiers?.length ? data.tiers : sortedTiers.value
  for (const row of data.items || []) {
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

  savingMatrix.value = true
  try {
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
const batchLoading = ref(false)
const batchSaving = ref(false)
const batchKeyword = ref('')
const batchFilter = ref<'all' | 'open' | 'closed'>('all')
const batchProducts = ref<AdminProduct[]>([])
const batchSelectedIds = ref<number[]>([])
const batchBadgesMap = ref<Map<number, number>>(new Map())

const filteredBatchProducts = computed(() => {
  if (batchFilter.value === 'open') {
    return batchProducts.value.filter((p) => Boolean(p.upstream_enabled))
  }
  if (batchFilter.value === 'closed') {
    return batchProducts.value.filter((p) => !p.upstream_enabled)
  }
  return batchProducts.value
})

const fetchBatchCatalog = async (kw = '') => {
  batchLoading.value = true
  try {
    const [prodRes, badgeRes] = await Promise.all([
      adminAPI.getProducts({ page: 1, page_size: 80, search: kw.trim() || undefined }),
      adminAPI.getSupplyPoolProductBadges(),
    ])
    batchProducts.value = Array.isArray(prodRes.data?.data) ? prodRes.data.data : []
    const badgeList: PooledProductBadge[] = badgeRes.data?.data?.items || []
    const m = new Map<number, number>()
    badgeList.forEach((b) => m.set(b.product_id, b.pooled_sku_count))
    batchBadgesMap.value = m
  } catch (err) {
    reportError(err)
  } finally {
    batchLoading.value = false
  }
}

const debouncedBatchSearch = useDebounceFn((kw: string) => fetchBatchCatalog(kw), 280)

const openBatchExposureModal = () => {
  batchSelectedIds.value = []
  batchKeyword.value = ''
  batchFilter.value = 'all'
  showBatchModal.value = true
  fetchBatchCatalog('')
}

const toggleBatchItem = (id: number, checked: boolean) => {
  if (checked) {
    if (!batchSelectedIds.value.includes(id)) {
      batchSelectedIds.value = [...batchSelectedIds.value, id]
    }
  } else {
    batchSelectedIds.value = batchSelectedIds.value.filter((x) => x !== id)
  }
}

const toggleBatchSelectAll = (checked: boolean) => {
  batchSelectedIds.value = checked ? filteredBatchProducts.value.map((p) => p.id) : []
}

const executeBatchExposure = async (enabled: boolean) => {
  if (batchSelectedIds.value.length === 0) return
  batchSaving.value = true
  try {
    await adminAPI.batchSetProductsAgentExposure({
      product_ids: batchSelectedIds.value,
      upstream_enabled: enabled,
    })
    notifySuccess(t('agentPricing.messages.batchExposureSaved', { count: batchSelectedIds.value.length }))
    batchSelectedIds.value = []
    await fetchBatchCatalog(batchKeyword.value)
    productComboboxRef.value?.reload()
    if (selectedProductId.value > 0) {
      await fetchMatrix(selectedProductId.value)
    }
  } catch (err) {
    reportError(err)
  } finally {
    batchSaving.value = false
  }
}

// ==================== 5. 手动指定开通代理 & 已开通代理管控 ====================
const activeWorkspaceTab = ref<'matrix' | 'agents'>(
  route.query.tab === 'agents' ? 'agents' : 'matrix',
)

const agentsLoading = ref(false)
const agents = ref<AdminApiCredential[]>([])
const agentsFilter = ref<'approved' | '__all__'>('approved')
const agentsSearch = ref('')
const savingAgentTierCredId = ref<number | null>(null)
const agentsPagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const userDetailLink = (userId: number) => adminUrl(`/users/${userId}`)
const formatDateTime = (raw?: string) => (raw ? new Date(raw).toLocaleString() : '-')

const fetchAgents = async (page = 1) => {
  agentsLoading.value = true
  try {
    const params: Record<string, unknown> = {
      page,
      page_size: agentsPagination.page_size,
    }
    if (agentsFilter.value !== '__all__') {
      params.status = agentsFilter.value
    }
    if (agentsSearch.value.trim()) {
      params.search = agentsSearch.value.trim()
    }
    const res = await adminAPI.getApiCredentials(params)
    agents.value = Array.isArray(res.data?.data) ? res.data.data : []
    const pg = res.data?.pagination
    if (pg) {
      agentsPagination.page = pg.page
      agentsPagination.page_size = pg.page_size
      agentsPagination.total = pg.total
      agentsPagination.total_page = pg.total_page
    }
  } catch (err) {
    reportError(err)
  } finally {
    agentsLoading.value = false
  }
}

const debouncedAgentsSearch = useDebounceFn(() => fetchAgents(1), 280)

const onWorkspaceTabChange = (val: string | number) => {
  activeWorkspaceTab.value = val === 'agents' ? 'agents' : 'matrix'
  if (activeWorkspaceTab.value === 'agents') {
    fetchAgents(agentsPagination.page)
  }
}

const handleChangeCredAgentTier = async (cred: AdminApiCredential, val: unknown) => {
  const str = String(val || '__auto__')
  const overrideId = str === '__auto__' ? null : Number(str)
  savingAgentTierCredId.value = cred.id
  try {
    await adminAPI.updateApiCredentialAgentTier(cred.id, {
      override_agent_tier_id: overrideId && overrideId > 0 ? overrideId : null,
    })
    cred.override_agent_tier_id = overrideId && overrideId > 0 ? overrideId : null
    notifySuccess(t('apiCredentials.agentTier.updated'))
  } catch (err) {
    reportError(err)
  } finally {
    savingAgentTierCredId.value = null
  }
}

const handleToggleCredActive = async (cred: AdminApiCredential) => {
  const msg = cred.is_active
    ? t('apiCredentials.toggle.disableConfirm')
    : t('apiCredentials.toggle.enableConfirm')
  const ok = await confirmAction(msg)
  if (!ok) return
  try {
    await adminAPI.updateApiCredentialStatus(cred.id, { is_active: !cred.is_active })
    cred.is_active = !cred.is_active
    notifySuccess(t('apiCredentials.toggle.success'))
  } catch (err) {
    reportError(err)
  }
}

const handleDeleteCred = async (cred: AdminApiCredential) => {
  const ok = await confirmAction(t('apiCredentials.delete.confirm'))
  if (!ok) return
  try {
    await adminAPI.deleteApiCredential(cred.id)
    notifySuccess(t('apiCredentials.delete.success'))
    await fetchAgents(agentsPagination.page)
  } catch (err) {
    reportError(err)
  }
}

const handleLegacyApprove = async (cred: AdminApiCredential) => {
  const ok = await confirmAction(t('apiCredentials.approve.confirm'))
  if (!ok) return
  try {
    await adminAPI.approveApiCredential(cred.id)
    notifySuccess(t('apiCredentials.approve.success'))
    await fetchAgents(agentsPagination.page)
  } catch (err) {
    reportError(err)
  }
}

// Modal 3: 手动指定用户开通代理
const showGrantModal = ref(false)
const grantingAgent = ref(false)
const userSearching = ref(false)
const userCandidates = ref<AdminUser[]>([])
const selectedGrantUser = ref<AdminUser | null>(null)
const grantForm = reactive({
  targetInput: '',
  tierMode: '__auto__',
  ipText: '',
})

const searchUserCandidates = async (kw: string) => {
  const clean = kw.trim()
  if (!clean) {
    userCandidates.value = []
    return
  }
  userSearching.value = true
  try {
    const res = await adminAPI.getUsers({ page: 1, page_size: 8, keyword: clean })
    userCandidates.value = Array.isArray(res.data?.data) ? res.data.data : []
  } catch {
    userCandidates.value = []
  } finally {
    userSearching.value = false
  }
}

const debouncedGrantUserSearch = useDebounceFn((kw: string) => searchUserCandidates(kw), 260)

const openGrantAgentModal = () => {
  selectedGrantUser.value = null
  userCandidates.value = []
  grantForm.targetInput = ''
  grantForm.tierMode = '__auto__'
  grantForm.ipText = ''
  showGrantModal.value = true
}

const pickGrantCandidate = (u: AdminUser) => {
  selectedGrantUser.value = u
  grantForm.targetInput = u.email
  userCandidates.value = []
}

const submitGrantAgent = async () => {
  const rawTarget = grantForm.targetInput.trim()
  if (!selectedGrantUser.value && !rawTarget) {
    notifyError(t('agentPricing.grantModal.userRequired'))
    return
  }
  const ipEntries = grantForm.ipText
    .split(/[\r\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)

  const payload: {
    user_id?: number
    email?: string
    override_agent_tier_id?: number | null
    ip_whitelist?: string[]
  } = {
    override_agent_tier_id:
      grantForm.tierMode === '__auto__' ? null : Number(grantForm.tierMode) || null,
    ip_whitelist: ipEntries,
  }

  if (selectedGrantUser.value && selectedGrantUser.value.email === rawTarget) {
    payload.user_id = selectedGrantUser.value.id
    payload.email = selectedGrantUser.value.email
  } else if (/^\d+$/.test(rawTarget)) {
    payload.user_id = Number(rawTarget)
  } else {
    payload.email = rawTarget
  }

  grantingAgent.value = true
  try {
    await adminAPI.grantApiCredential(payload)
    notifySuccess(t('agentPricing.messages.agentGranted'))
    showGrantModal.value = false
    activeWorkspaceTab.value = 'agents'
    await fetchAgents(1)
  } catch (err) {
    reportError(err)
  } finally {
    grantingAgent.value = false
  }
}

// Modal 4: 代配公网 IP 白名单
const showIPModal = ref(false)
const savingIPModal = ref(false)
const editingIPCred = ref<AdminApiCredential | null>(null)
const editingIPText = ref('')

const openIPWhitelistModal = (cred: AdminApiCredential) => {
  editingIPCred.value = cred
  editingIPText.value = Array.isArray(cred.ip_whitelist) ? cred.ip_whitelist.join('\n') : ''
  showIPModal.value = true
}

const submitIPWhitelistModal = async () => {
  if (!editingIPCred.value) return
  savingIPModal.value = true
  try {
    const entries = editingIPText.value
      .split(/[\r\n,;]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await adminAPI.updateApiCredentialIPWhitelist(editingIPCred.value.id, {
      ip_whitelist: entries,
    })
    const saved = Array.isArray(res.data?.data?.ip_whitelist) ? res.data.data.ip_whitelist : entries
    editingIPCred.value.ip_whitelist = saved
    notifySuccess(t('apiCredentials.ipWhitelist.saved'))
    showIPModal.value = false
  } catch (err) {
    reportError(err)
  } finally {
    savingIPModal.value = false
  }
}

onMounted(async () => {
  await Promise.all([fetchPolicy(), fetchTiers(), fetchAgents(1)])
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
        <div v-else class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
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
          {{ t('agentPricing.tabs.agents', { count: agentsPagination.total }) }}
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
          <CheckCircle2 v-if="dirtyKeys.size === 0" class="h-4 w-4 text-emerald-600" />
          <span>
            {{
              dirtyKeys.size > 0
                ? t('agentPricing.matrix.unsavedChanges', { count: dirtyKeys.size })
                : t('agentPricing.matrix.allSynced')
            }}
          </span>
        </div>
        <div class="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            :disabled="dirtyKeys.size === 0 || savingMatrix"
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

      <!-- Tab 2: 已开通代理管控 -->
      <TabsContent value="agents" class="mt-4">
        <div class="rounded-xl border bg-card overflow-hidden">
          <div class="p-4 border-b flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div class="flex flex-wrap items-center gap-2.5">
              <Select
                v-model="agentsFilter"
                @update:model-value="() => fetchAgents(1)"
              >
                <SelectTrigger class="h-9 w-[170px] text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="approved">{{ t('agentPricing.agentsTab.filterApproved') }}</SelectItem>
                  <SelectItem value="__all__">{{ t('agentPricing.agentsTab.filterAll') }}</SelectItem>
                </SelectContent>
              </Select>
              <div class="relative w-full sm:w-64">
                <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
                <Input
                  v-model="agentsSearch"
                  class="pl-8 h-9 text-xs"
                  :placeholder="t('apiCredentials.filters.searchPlaceholder')"
                  @update:model-value="debouncedAgentsSearch"
                  @keyup.enter="fetchAgents(1)"
                />
              </div>
              <Button size="sm" variant="outline" @click="fetchAgents(agentsPagination.page)">
                {{ t('admin.common.refresh') }}
              </Button>
            </div>

            <Button size="sm" @click="openGrantAgentModal">
              <UserPlus class="h-3.5 w-3.5 mr-1.5" />
              {{ t('agentPricing.actions.grantAgent') }}
            </Button>
          </div>

          <TableSkeleton v-if="agentsLoading" :rows="5" :columns="7" />
          <div v-else-if="agents.length === 0" class="py-12 text-center text-sm text-muted-foreground">
            {{ t('agentPricing.agentsTab.empty') }}
          </div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="border-b bg-muted/40 text-left text-xs font-medium text-muted-foreground">
                <tr>
                  <th class="p-3">{{ t('apiCredentials.columns.id') }}</th>
                  <th class="p-3 min-w-[180px]">{{ t('apiCredentials.columns.user') }}</th>
                  <th class="p-3 min-w-[130px]">{{ t('apiCredentials.columns.apiKey') }}</th>
                  <th class="p-3 min-w-[180px]">{{ t('apiCredentials.columns.agentTier') }}</th>
                  <th class="p-3 min-w-[130px]">{{ t('apiCredentials.columns.ipWhitelist') }}</th>
                  <th class="p-3 min-w-[90px]">{{ t('apiCredentials.columns.isActive') }}</th>
                  <th class="p-3 min-w-[140px]">{{ t('apiCredentials.columns.lastUsedAt') }}</th>
                  <th class="p-3 text-right min-w-[150px]">{{ t('apiCredentials.columns.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <tr v-for="cred in agents" :key="cred.id" class="hover:bg-muted/20">
                  <td class="p-3"><IdCell :value="cred.id" /></td>
                  <td class="p-3 text-xs">
                    <div class="font-medium text-foreground">{{ cred.user?.display_name || '-' }}</div>
                    <div class="text-muted-foreground break-all">{{ cred.user?.email || '-' }}</div>
                    <div class="text-muted-foreground mt-0.5">
                      ID:
                      <a
                        :href="userDetailLink(cred.user_id)"
                        target="_blank"
                        rel="noopener"
                        class="font-mono text-primary underline-offset-4 hover:underline"
                      >
                        #{{ cred.user_id }}
                      </a>
                    </div>
                  </td>
                  <td class="p-3 font-mono text-xs break-all">
                    <div>{{ cred.api_key || '-' }}</div>
                    <Badge
                      v-if="cred.status !== 'approved'"
                      variant="secondary"
                      class="mt-1 text-[10px]"
                    >
                      {{ t(`apiCredentials.status.${cred.status}`, cred.status) }}
                    </Badge>
                  </td>
                  <td class="p-3">
                    <Select
                      v-if="cred.status === 'approved'"
                      :model-value="cred.override_agent_tier_id ? String(cred.override_agent_tier_id) : '__auto__'"
                      :disabled="savingAgentTierCredId === cred.id"
                      @update:model-value="(v) => handleChangeCredAgentTier(cred, v)"
                    >
                      <SelectTrigger class="h-8 text-xs w-[168px]">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="__auto__">{{ t('apiCredentials.agentTier.auto') }}</SelectItem>
                        <SelectItem v-for="tier in activeTiers" :key="tier.id" :value="String(tier.id)">
                          {{ t('apiCredentials.agentTier.lockedPrefix') }}{{ getLocalizedText(tier.name) }}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                    <span v-else class="text-xs text-muted-foreground">-</span>
                  </td>
                  <td class="p-3">
                    <template v-if="cred.status === 'approved'">
                      <Badge
                        v-if="cred.ip_whitelist?.length"
                        variant="default"
                        class="cursor-pointer font-mono text-xs"
                        @click="openIPWhitelistModal(cred)"
                      >
                        {{ t('apiCredentials.ipWhitelist.count', { count: cred.ip_whitelist.length }) }}
                      </Badge>
                      <Badge
                        v-else
                        variant="secondary"
                        class="cursor-pointer text-xs"
                        @click="openIPWhitelistModal(cred)"
                      >
                        {{ t('apiCredentials.ipWhitelist.unset') }}
                      </Badge>
                    </template>
                    <span v-else class="text-xs text-muted-foreground">-</span>
                  </td>
                  <td class="p-3">
                    <Badge :variant="cred.is_active ? 'default' : 'outline'">
                      {{ cred.is_active ? 'ON' : 'OFF' }}
                    </Badge>
                  </td>
                  <td class="p-3 text-xs text-muted-foreground">
                    <div>{{ formatDateTime(cred.last_used_at) }}</div>
                    <div class="text-[11px]">{{ formatDateTime(cred.approved_at || cred.created_at) }}</div>
                  </td>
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

          <div
            v-if="agentsPagination.total_page > 1"
            class="p-3 border-t flex items-center justify-between text-xs text-muted-foreground"
          >
            <span>{{ agentsPagination.page }} / {{ agentsPagination.total_page }} ({{ agentsPagination.total }})</span>
            <div class="flex items-center gap-1.5">
              <Button
                size="xs"
                variant="outline"
                :disabled="agentsPagination.page <= 1"
                @click="fetchAgents(agentsPagination.page - 1)"
              >
                &laquo;
              </Button>
              <Button
                size="xs"
                variant="outline"
                :disabled="agentsPagination.page >= agentsPagination.total_page"
                @click="fetchAgents(agentsPagination.page + 1)"
              >
                &raquo;
              </Button>
            </div>
          </div>
        </div>
      </TabsContent>
    </Tabs>

    <!-- Modal 1: AgentTier Create / Edit -->
    <Dialog v-model:open="showTierModal">
      <DialogScrollContent class="max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {{
              editingTierId > 0
                ? t('agentPricing.tierModal.editTitle')
                : t('agentPricing.tierModal.createTitle')
            }}
          </DialogTitle>
        </DialogHeader>

        <div class="space-y-4 py-2">
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.nameZhCN') }} *</Label>
              <Input v-model="tierForm.name_zh_cn" placeholder="进阶代理 (满1万)" />
            </div>
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.nameZhTW') }}</Label>
              <Input v-model="tierForm.name_zh_tw" placeholder="進階代理 (滿1萬)" />
            </div>
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.nameEnUS') }}</Label>
              <Input v-model="tierForm.name_en_us" placeholder="Pro Agent (10k+)" />
            </div>
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.slug') }} *</Label>
              <Input v-model="tierForm.slug" placeholder="agent-tier-10k" class="font-mono" />
            </div>
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.sortOrder') }}</Label>
              <Input v-model.number="tierForm.sort_order" type="number" class="font-mono" />
              <p class="text-[11px] text-muted-foreground">{{ t('agentPricing.tierModal.sortHint') }}</p>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.spendThreshold') }}</Label>
              <Input v-model.number="tierForm.spend_threshold" type="number" min="0" step="100" class="font-mono" />
            </div>
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.rechargeThreshold') }}</Label>
              <Input v-model.number="tierForm.recharge_threshold" type="number" min="0" step="100" class="font-mono" />
            </div>
          </div>

          <div class="grid grid-cols-2 gap-3 items-center">
            <div class="space-y-1.5">
              <Label class="text-xs">{{ t('agentPricing.tierModal.defaultDiscountRate') }}</Label>
              <Input
                v-model.number="tierForm.default_discount_rate"
                type="number"
                min="1"
                max="100"
                step="0.5"
                class="font-mono"
              />
              <p class="text-[11px] text-muted-foreground">{{ t('agentPricing.tierModal.discountHint') }}</p>
            </div>
            <div class="flex items-center justify-between rounded-lg border p-3 mt-4">
              <span class="text-xs font-medium">{{ t('agentPricing.tierModal.isActive') }}</span>
              <Switch :model-value="tierForm.is_active" @update:model-value="(v) => (tierForm.is_active = v === true)" />
            </div>
          </div>

          <div class="flex justify-end gap-2 pt-2">
            <Button variant="outline" @click="showTierModal = false">{{ t('admin.common.cancel') }}</Button>
            <Button :disabled="savingTier" @click="submitTierModal">{{ t('admin.common.save') }}</Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- Modal 2: Batch Product API Exposure -->
    <Dialog v-model:open="showBatchModal">
      <DialogScrollContent class="max-w-3xl">
        <DialogHeader>
          <DialogTitle>{{ t('agentPricing.batchModal.title') }}</DialogTitle>
        </DialogHeader>

        <div class="space-y-4 py-2">
          <p class="text-xs text-muted-foreground">{{ t('agentPricing.batchModal.desc') }}</p>

          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="relative flex-1 min-w-[220px]">
              <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
              <Input
                :model-value="batchKeyword"
                class="pl-8 h-9 text-sm"
                :placeholder="t('supplyPool.combobox.searchPlaceholder')"
                @update:model-value="
                  (v) => {
                    batchKeyword = String(v ?? '')
                    debouncedBatchSearch(batchKeyword)
                  }
                "
              />
            </div>
            <div class="flex items-center gap-1">
              <Button
                size="sm"
                :variant="batchFilter === 'all' ? 'default' : 'outline'"
                @click="batchFilter = 'all'"
              >
                {{ t('supplyPool.combobox.filterAll') }}
              </Button>
              <Button
                size="sm"
                :variant="batchFilter === 'open' ? 'default' : 'outline'"
                @click="batchFilter = 'open'"
              >
                {{ t('agentPricing.batchModal.filterOpen') }}
              </Button>
              <Button
                size="sm"
                :variant="batchFilter === 'closed' ? 'default' : 'outline'"
                @click="batchFilter = 'closed'"
              >
                {{ t('agentPricing.batchModal.filterClosed') }}
              </Button>
            </div>
          </div>

          <div class="border rounded-lg max-h-[360px] overflow-y-auto">
            <table class="w-full text-xs">
              <thead class="bg-muted/40 border-b sticky top-0">
                <tr>
                  <th class="p-2.5 w-10 text-left">
                    <Checkbox
                      :model-value="
                        filteredBatchProducts.length > 0 &&
                        filteredBatchProducts.every((p) => batchSelectedIds.includes(p.id))
                      "
                      @update:model-value="(v) => toggleBatchSelectAll(v === true)"
                    />
                  </th>
                  <th class="p-2.5 text-left">{{ t('agentPricing.batchModal.colProduct') }}</th>
                  <th class="p-2.5 text-left">{{ t('agentPricing.batchModal.colRetailPrice') }}</th>
                  <th class="p-2.5 text-right">{{ t('agentPricing.batchModal.colStatus') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <tr v-if="batchLoading">
                  <td colspan="4" class="p-6 text-center text-muted-foreground">
                    {{ t('supplyPool.combobox.searching') }}
                  </td>
                </tr>
                <tr v-else-if="filteredBatchProducts.length === 0">
                  <td colspan="4" class="p-6 text-center text-muted-foreground">
                    {{ t('supplyPool.combobox.empty') }}
                  </td>
                </tr>
                <tr
                  v-for="prod in filteredBatchProducts"
                  :key="prod.id"
                  class="hover:bg-muted/20 cursor-pointer"
                  @click="toggleBatchItem(prod.id, !batchSelectedIds.includes(prod.id))"
                >
                  <td class="p-2.5" @click.stop>
                    <Checkbox
                      :model-value="batchSelectedIds.includes(prod.id)"
                      @update:model-value="(v) => toggleBatchItem(prod.id, v === true)"
                    />
                  </td>
                  <td class="p-2.5">
                    <div class="font-medium flex items-center gap-1.5">
                      <span class="font-mono text-muted-foreground">#{{ prod.id }}</span>
                      <span>{{ getLocalizedText(prod.title) }}</span>
                      <Badge
                        v-if="(batchBadgesMap.get(prod.id) || 0) > 0"
                        variant="secondary"
                        class="text-[10px] px-1.5 py-0"
                      >
                        {{ t('supplyPool.combobox.pooledBadge', { count: batchBadgesMap.get(prod.id) }) }}
                      </Badge>
                    </div>
                  </td>
                  <td class="p-2.5 font-mono">¥{{ prod.price_amount }}</td>
                  <td class="p-2.5 text-right">
                    <Badge
                      v-if="prod.upstream_enabled"
                      variant="default"
                      class="bg-sky-600 hover:bg-sky-600 text-white text-[10px]"
                    >
                      {{ t('supplyPool.combobox.apiOpenBadge') }}
                    </Badge>
                    <Badge v-else variant="outline" class="text-[10px]">
                      {{ t('agentPricing.batchModal.statusClosed') }}
                    </Badge>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
            <span class="text-xs text-muted-foreground">
              {{ t('agentPricing.batchModal.selectedCount', { count: batchSelectedIds.length }) }}
            </span>
            <div class="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                :disabled="batchSelectedIds.length === 0 || batchSaving"
                @click="executeBatchExposure(false)"
              >
                {{ t('agentPricing.batchModal.disableSelected') }}
              </Button>
              <Button
                variant="default"
                size="sm"
                :disabled="batchSelectedIds.length === 0 || batchSaving"
                @click="executeBatchExposure(true)"
              >
                {{ t('agentPricing.batchModal.enableSelected') }}
              </Button>
            </div>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- Modal 3: 手动指定用户开通代理 -->
    <Dialog v-model:open="showGrantModal">
      <DialogScrollContent class="max-w-lg">
        <DialogHeader>
          <DialogTitle>{{ t('agentPricing.grantModal.title') }}</DialogTitle>
        </DialogHeader>

        <div class="space-y-4 py-2">
          <div class="rounded-lg border border-emerald-500/30 bg-emerald-500/5 p-3 text-xs text-muted-foreground space-y-1">
            <div class="font-medium text-emerald-700 dark:text-emerald-400 flex items-center gap-1.5">
              <ShieldCheck class="h-4 w-4" />
              <span>{{ t('agentPricing.grantModal.securityTitle') }}</span>
            </div>
            <p>{{ t('agentPricing.grantModal.securityDesc') }}</p>
          </div>

          <div class="space-y-1.5 relative">
            <Label class="text-xs">{{ t('agentPricing.grantModal.targetUserLabel') }} *</Label>
            <Input
              v-model="grantForm.targetInput"
              :placeholder="t('agentPricing.grantModal.targetUserPlaceholder')"
              @update:model-value="
                (v) => {
                  const str = String(v ?? '')
                  if (selectedGrantUser && selectedGrantUser.email !== str) {
                    selectedGrantUser = null
                  }
                  debouncedGrantUserSearch(str)
                }
              "
            />
            <div
              v-if="userCandidates.length > 0"
              class="rounded-lg border bg-popover shadow-md max-h-48 overflow-y-auto divide-y text-xs"
            >
              <button
                v-for="u in userCandidates"
                :key="u.id"
                type="button"
                class="w-full px-3 py-2 text-left hover:bg-accent flex items-center justify-between gap-2"
                @click="pickGrantCandidate(u)"
              >
                <div class="min-w-0">
                  <div class="font-medium truncate">{{ u.email }}</div>
                  <div class="text-[11px] text-muted-foreground">
                    #{{ u.id }} · {{ u.display_name || '-' }}
                  </div>
                </div>
                <span class="font-mono text-[11px] text-muted-foreground shrink-0">
                  {{ t('agentPricing.grantModal.userBalance', { amount: u.wallet_balance ?? '0.00' }) }}
                </span>
              </button>
            </div>
            <p class="text-[11px] text-muted-foreground">
              {{ t('agentPricing.grantModal.targetUserHint') }}
            </p>
          </div>

          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.grantModal.tierLabel') }}</Label>
            <Select v-model="grantForm.tierMode">
              <SelectTrigger class="h-9 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__auto__">{{ t('apiCredentials.agentTier.auto') }}</SelectItem>
                <SelectItem v-for="tier in activeTiers" :key="tier.id" :value="String(tier.id)">
                  {{ t('apiCredentials.agentTier.lockedPrefix') }}{{ getLocalizedText(tier.name) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.grantModal.ipWhitelistLabel') }}</Label>
            <Textarea
              v-model="grantForm.ipText"
              rows="3"
              class="font-mono text-xs"
              :placeholder="t('apiCredentials.ipWhitelist.placeholder')"
            />
            <p class="text-[11px] text-muted-foreground">
              {{ t('agentPricing.grantModal.ipWhitelistHint') }}
            </p>
          </div>

          <div class="flex justify-end gap-2 pt-2">
            <Button variant="outline" @click="showGrantModal = false">{{ t('admin.common.cancel') }}</Button>
            <Button :disabled="grantingAgent" @click="submitGrantAgent">
              {{ t('agentPricing.grantModal.submitBtn') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- Modal 4: 代配公网出口 IP 白名单 -->
    <Dialog v-model:open="showIPModal">
      <DialogScrollContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t('apiCredentials.columns.ipWhitelist') }}</DialogTitle>
        </DialogHeader>
        <div v-if="editingIPCred" class="space-y-3 text-xs">
          <div class="text-muted-foreground">
            {{ editingIPCred.user?.email || `#${editingIPCred.user_id}` }}
          </div>
          <Textarea
            v-model="editingIPText"
            rows="4"
            class="font-mono text-xs"
            :placeholder="t('apiCredentials.ipWhitelist.placeholder')"
          />
          <div class="flex justify-end gap-2">
            <Button variant="outline" size="sm" @click="showIPModal = false">{{ t('admin.common.cancel') }}</Button>
            <Button size="sm" :disabled="savingIPModal" @click="submitIPWhitelistModal">
              {{ t('apiCredentials.ipWhitelist.save') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
