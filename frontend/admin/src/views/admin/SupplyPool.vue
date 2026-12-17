<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  adminAPI,
  type SupplyPoolCandidate,
  type SupplyPoolOverview,
  type SupplyPoolPlan,
  type SupplyPoolSKUItem,
  type SupplyPoolSource,
} from '@/api/admin'
import type { AdminSiteConnection } from '@/api/types'
import ProductSearchCombobox from '@/components/admin/ProductSearchCombobox.vue'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Checkbox } from '@/components/ui/checkbox'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Dialog, DialogScrollContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import ListPagination from '@/components/ListPagination.vue'
import TableSkeleton from '@/components/TableSkeleton.vue'
import { confirmAction } from '@/utils/confirm'
import { notifyError, notifySuccess } from '@/utils/notify'
import { getLocalizedText } from '@/utils/format'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const reportError = (err: unknown) => notifyError(err instanceof Error ? err.message : undefined)

const activeTab = ref<'config' | 'plans'>('config')

// ==================== Tab 1: SKU 供货池配置 ====================
const productsLoading = ref(false)
const overviewLoading = ref(false)
const syncingAll = ref(false)
const syncingSkuId = ref<number | null>(null)
const togglingProductApi = ref(false)

const connections = ref<AdminSiteConnection[]>([])
const selectedProductId = ref<number>(Number(route.query.product_id) > 0 ? Number(route.query.product_id) : 0)
const productComboboxRef = ref<InstanceType<typeof ProductSearchCombobox> | null>(null)
const overview = ref<SupplyPoolOverview | null>(null)
const selectedSkuIds = ref<number[]>([])

const formatSkuSpec = (specValues?: Record<string, string>, fallbackCode?: string) => {
  if (specValues && Object.keys(specValues).length > 0) {
    const localized = getLocalizedText(specValues)
    if (localized && localized !== '-') return localized
    const vals = Object.values(specValues).filter(Boolean)
    if (vals.length > 0) return vals.join(' / ')
  }
  return fallbackCode || 'DEFAULT'
}

const countSourcesByTier = (sources: SupplyPoolSource[] | undefined, tier: number) =>
  (sources || []).filter((s) => s.tier === tier && s.enabled).length

const countCircuitBroken = (sources: SupplyPoolSource[] | undefined) => {
  const now = Date.now()
  return (sources || []).filter((s) => s.circuit_until && new Date(s.circuit_until).getTime() > now).length
}

const isSourceCircuitOpen = (source: SupplyPoolSource) =>
  Boolean(source.circuit_until && new Date(source.circuit_until).getTime() > Date.now())

const loadInitialCatalog = async () => {
  productsLoading.value = true
  try {
    const connRes = await adminAPI.getSiteConnections({ page: 1, page_size: 200 })
    connections.value = connRes.data?.data || []
    if (selectedProductId.value > 0) {
      await fetchProductOverview(selectedProductId.value)
    }
  } catch (err) {
    reportError(err)
  } finally {
    productsLoading.value = false
  }
}

const fetchProductOverview = async (productId?: number) => {
  const pid = productId ?? Number(selectedProductId.value)
  if (!pid || Number.isNaN(pid)) return
  overviewLoading.value = true
  try {
    const res = await adminAPI.getSupplyPoolProduct(pid)
    overview.value = res.data?.data || null
    selectedSkuIds.value = []
  } catch (err) {
    reportError(err)
  } finally {
    overviewLoading.value = false
  }
}

const onSelectProduct = (id: number) => {
  selectedProductId.value = id
  if (id > 0) {
    fetchProductOverview(id)
  }
}

const handleToggleProductExposure = async (enabled: boolean) => {
  if (!overview.value?.product?.id) return
  togglingProductApi.value = true
  try {
    await adminAPI.setProductAgentExposure(overview.value.product.id, {
      upstream_enabled: enabled,
    })
    overview.value.product.upstream_enabled = enabled
    productComboboxRef.value?.reload()
    notifySuccess(t('supplyPool.messages.exposureUpdated'))
  } catch (err) {
    reportError(err)
  } finally {
    togglingProductApi.value = false
  }
}

const goToAgentPricing = () => {
  const pid = overview.value?.product?.id || selectedProductId.value
  router.push(pid > 0 ? `/agent-pricing?product_id=${pid}` : '/agent-pricing')
}

const toggleSkuSelection = (skuId: number, checked: boolean) => {
  if (checked) {
    if (!selectedSkuIds.value.includes(skuId)) {
      selectedSkuIds.value = [...selectedSkuIds.value, skuId]
    }
  } else {
    selectedSkuIds.value = selectedSkuIds.value.filter((id) => id !== skuId)
  }
}

const allSkusSelected = computed(() => {
  const items = overview.value?.items || []
  return items.length > 0 && items.every((item) => selectedSkuIds.value.includes(item.local_sku.id))
})

const toggleSelectAllSkus = (checked: boolean) => {
  if (!overview.value?.items) return
  selectedSkuIds.value = checked ? overview.value.items.map((i) => i.local_sku.id) : []
}

const handleSyncAll = async () => {
  syncingAll.value = true
  try {
    await adminAPI.syncSupplyPool()
    notifySuccess(t('supplyPool.messages.synced'))
    if (selectedProductId.value) {
      await fetchProductOverview(Number(selectedProductId.value))
    }
  } catch (err) {
    reportError(err)
  } finally {
    syncingAll.value = false
  }
}

const handleSyncSingleSku = async (skuId: number) => {
  syncingSkuId.value = skuId
  try {
    await adminAPI.syncSupplyPool({ local_sku_id: skuId })
    notifySuccess(t('supplyPool.messages.synced'))
    await fetchProductOverview()
  } catch (err) {
    reportError(err)
  } finally {
    syncingSkuId.value = null
  }
}

// ---- Policy & Batch Policy Modal ----
const showPolicyModal = ref(false)
const isBatchPolicy = ref(false)
const editingSkuItem = ref<SupplyPoolSKUItem | null>(null)
const savingPolicy = ref(false)

const policyForm = reactive({
  enabled: true,
  prefer_local_auto_stock: true,
  pricing_enabled: true,
  markup_percent: 20,
  markup_fixed: 0,
  rounding_mode: 'ceil_tenth',
  min_price: 0,
  min_unit_profit: 0.5,
  agent_stock_ratio: 1,
  apply_price_now: true,
})

const openSinglePolicyModal = (item: SupplyPoolSKUItem) => {
  isBatchPolicy.value = false
  editingSkuItem.value = item
  const pol = item.policy
  policyForm.enabled = pol ? pol.enabled : true
  policyForm.prefer_local_auto_stock = pol ? pol.prefer_local_auto_stock : true
  policyForm.pricing_enabled = pol ? pol.pricing_enabled : true
  policyForm.markup_percent = pol ? Number(pol.markup_percent) : 20
  policyForm.markup_fixed = pol ? Number(pol.markup_fixed) : 0
  policyForm.rounding_mode = pol?.rounding_mode || 'ceil_tenth'
  policyForm.min_price = pol ? Number(pol.min_price) : 0
  policyForm.min_unit_profit = pol ? Number(pol.min_unit_profit) : 0.5
  policyForm.agent_stock_ratio = pol ? Number(pol.agent_stock_ratio) : 1
  policyForm.apply_price_now = true
  showPolicyModal.value = true
}

const openBatchPolicyModal = () => {
  if (selectedSkuIds.value.length === 0) return
  isBatchPolicy.value = true
  editingSkuItem.value = null
  policyForm.enabled = true
  policyForm.prefer_local_auto_stock = true
  policyForm.pricing_enabled = true
  policyForm.markup_percent = 20
  policyForm.markup_fixed = 0
  policyForm.rounding_mode = 'ceil_tenth'
  policyForm.min_price = 0
  policyForm.min_unit_profit = 0.5
  policyForm.agent_stock_ratio = 1
  policyForm.apply_price_now = true
  showPolicyModal.value = true
}

const submitPolicyForm = async () => {
  savingPolicy.value = true
  try {
    if (isBatchPolicy.value) {
      await adminAPI.batchSaveSupplyPoolPolicy({
        local_sku_ids: selectedSkuIds.value,
        enabled: policyForm.enabled,
        prefer_local_auto_stock: policyForm.prefer_local_auto_stock,
        pricing_enabled: policyForm.pricing_enabled,
        markup_percent: Number(policyForm.markup_percent),
        markup_fixed: Number(policyForm.markup_fixed),
        rounding_mode: policyForm.rounding_mode,
        min_price: Number(policyForm.min_price),
        min_unit_profit: Number(policyForm.min_unit_profit),
        agent_stock_ratio: Number(policyForm.agent_stock_ratio),
        apply_price_now: policyForm.apply_price_now,
      })
      notifySuccess(t('supplyPool.messages.batchSaved', { count: selectedSkuIds.value.length }))
    } else if (editingSkuItem.value) {
      await adminAPI.saveSupplyPoolSKUPolicy(editingSkuItem.value.local_sku.id, {
        enabled: policyForm.enabled,
        prefer_local_auto_stock: policyForm.prefer_local_auto_stock,
        pricing_enabled: policyForm.pricing_enabled,
        markup_percent: Number(policyForm.markup_percent),
        markup_fixed: Number(policyForm.markup_fixed),
        rounding_mode: policyForm.rounding_mode,
        min_price: Number(policyForm.min_price),
        min_unit_profit: Number(policyForm.min_unit_profit),
        agent_stock_ratio: Number(policyForm.agent_stock_ratio),
        apply_price_now: policyForm.apply_price_now,
      })
      notifySuccess(t('supplyPool.messages.policySaved'))
    }
    showPolicyModal.value = false
    await fetchProductOverview()
    productComboboxRef.value?.refreshBadges()
  } catch (err) {
    reportError(err)
  } finally {
    savingPolicy.value = false
  }
}

// ---- Candidate Sources Modal ----
const showSourcesModal = ref(false)
const activeSourceSkuItem = ref<SupplyPoolSKUItem | null>(null)
const candidateConnectionId = ref('__all__')
const candidateKeyword = ref('')
const candidatesLoading = ref(false)
const candidates = ref<SupplyPoolCandidate[]>([])
const addingCandidateKey = ref<string | null>(null)

const connectionNameMap = computed(() => {
  const m = new Map<number, string>()
  connections.value.forEach((c) => m.set(c.id, c.name))
  return m
})

const openSourcesModal = async (item: SupplyPoolSKUItem) => {
  activeSourceSkuItem.value = item
  candidateConnectionId.value = '__all__'
  const specText = formatSkuSpec(item.local_sku.spec_values || item.local_sku.spec_values_json, '')
  candidateKeyword.value = specText === 'DEFAULT' ? '' : specText.split(/[（(/]/)[0]?.trim() || ''
  showSourcesModal.value = true
  await searchCandidates()
}

const refreshActiveSkuItemFromOverview = async () => {
  await fetchProductOverview()
  if (activeSourceSkuItem.value && overview.value?.items) {
    const updated = overview.value.items.find((i) => i.local_sku.id === activeSourceSkuItem.value?.local_sku.id)
    if (updated) activeSourceSkuItem.value = updated
  }
}

const searchCandidates = async () => {
  if (!activeSourceSkuItem.value) return
  candidatesLoading.value = true
  try {
    const params: { local_sku_id: number; connection_id?: number; keyword?: string } = {
      local_sku_id: activeSourceSkuItem.value.local_sku.id,
    }
    if (candidateConnectionId.value !== '__all__') {
      params.connection_id = Number(candidateConnectionId.value)
    }
    if (candidateKeyword.value.trim()) {
      params.keyword = candidateKeyword.value.trim()
    }
    const res = await adminAPI.searchSupplyPoolCandidates(params)
    candidates.value = res.data?.data?.items || []
  } catch (err) {
    reportError(err)
  } finally {
    candidatesLoading.value = false
  }
}

const handleAddCandidate = async (cand: SupplyPoolCandidate, tier: number) => {
  if (!activeSourceSkuItem.value) return
  const key = `${cand.connection_id}-${cand.upstream_sku_id}`
  addingCandidateKey.value = key
  try {
    await adminAPI.addSupplyPoolSource(activeSourceSkuItem.value.local_sku.id, {
      connection_id: cand.connection_id,
      upstream_product_id: cand.upstream_product_id,
      upstream_sku_id: cand.upstream_sku_id,
      tier,
      enabled: true,
    })
    cand.already_in_pool = true
    notifySuccess(t('supplyPool.messages.sourceAdded'))
    await refreshActiveSkuItemFromOverview()
    productComboboxRef.value?.refreshBadges()
  } catch (err) {
    reportError(err)
  } finally {
    addingCandidateKey.value = null
  }
}

const handleUpdateSource = async (src: SupplyPoolSource, tier: number, enabled: boolean) => {
  try {
    await adminAPI.updateSupplyPoolSource(src.id, { tier, enabled })
    notifySuccess(t('supplyPool.messages.sourceUpdated'))
    await refreshActiveSkuItemFromOverview()
  } catch (err) {
    reportError(err)
  }
}

const handleRemoveSource = async (src: SupplyPoolSource) => {
  const confirmed = await confirmAction({ description: t('supplyPool.sourcesModal.removeConfirm') })
  if (!confirmed) return
  try {
    await adminAPI.removeSupplyPoolSource(src.id)
    notifySuccess(t('supplyPool.messages.sourceRemoved'))
    await refreshActiveSkuItemFromOverview()
    await searchCandidates()
  } catch (err) {
    reportError(err)
  }
}

// ==================== Tab 2: 拆单履约与缺口工作台 ====================
const plansLoading = ref(false)
const plans = ref<SupplyPoolPlan[]>([])
const expandedPlanId = ref<number | null>(null)
const planFilters = reactive({
  status: '__all__',
  search: '',
})
const planPagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const fetchPlans = async () => {
  plansLoading.value = true
  try {
    const params: Record<string, unknown> = {
      page: planPagination.page,
      page_size: planPagination.page_size,
    }
    if (planFilters.status !== '__all__') params.status = planFilters.status
    if (planFilters.search.trim()) params.search = planFilters.search.trim()
    const res = await adminAPI.getSupplyPoolPlans(params)
    plans.value = res.data?.data || []
    const pag = res.data?.pagination
    if (pag) {
      planPagination.total = pag.total || 0
      planPagination.total_page = pag.total_page || 1
    }
  } catch (err) {
    reportError(err)
  } finally {
    plansLoading.value = false
  }
}

const fulfilledLegsQty = (plan: SupplyPoolPlan) =>
  (plan.legs || []).filter((l) => l.status === 'fulfilled').reduce((sum, l) => sum + l.quantity, 0)

const obtainedTotalQty = (plan: SupplyPoolPlan) =>
  plan.local_auto_quantity + fulfilledLegsQty(plan) + plan.manual_append_quantity

const missingQty = (plan: SupplyPoolPlan) => Math.max(0, plan.total_quantity - obtainedTotalQty(plan))

const toggleExpandPlan = async (plan: SupplyPoolPlan) => {
  if (expandedPlanId.value === plan.id) {
    expandedPlanId.value = null
    return
  }
  expandedPlanId.value = plan.id
  if (!plan.legs || plan.legs.length === 0) {
    try {
      const res = await adminAPI.getSupplyPoolPlan(plan.id)
      const detail: SupplyPoolPlan | undefined = res.data?.data
      if (detail) {
        const idx = plans.value.findIndex((p) => p.id === plan.id)
        if (idx >= 0) plans.value[idx] = detail
      }
    } catch (err) {
      reportError(err)
    }
  }
}

const planStatusVariant = (status: string) => {
  if (status === 'shortage') return 'destructive' as const
  if (status === 'fulfilled') return 'default' as const
  if (status === 'partially_fulfilled') return 'secondary' as const
  return 'outline' as const
}

const handleRetryShortage = async (plan: SupplyPoolPlan) => {
  const confirmed = await confirmAction({ description: t('supplyPool.plans.retryConfirm') })
  if (!confirmed) return
  try {
    await adminAPI.retrySupplyPoolShortage(plan.id)
    notifySuccess(t('supplyPool.messages.retried'))
    await fetchPlans()
  } catch (err) {
    reportError(err)
  }
}

// Manual Fill Modal
const showManualFillModal = ref(false)
const activeShortagePlan = ref<SupplyPoolPlan | null>(null)
const manualFillPayload = ref('')
const submittingShortageOp = ref(false)

const openManualFillModal = (plan: SupplyPoolPlan) => {
  activeShortagePlan.value = plan
  manualFillPayload.value = ''
  showManualFillModal.value = true
}

const submitManualFill = async () => {
  if (!activeShortagePlan.value || !manualFillPayload.value.trim()) return
  submittingShortageOp.value = true
  try {
    await adminAPI.manualFillSupplyPoolShortage(activeShortagePlan.value.id, {
      payload: manualFillPayload.value,
    })
    notifySuccess(t('supplyPool.messages.manualFilled'))
    showManualFillModal.value = false
    await fetchPlans()
  } catch (err) {
    reportError(err)
  } finally {
    submittingShortageOp.value = false
  }
}

// Partial Deliver & Refund Modal
const showPartialModal = ref(false)
const partialRemark = ref('')

const openPartialModal = (plan: SupplyPoolPlan) => {
  activeShortagePlan.value = plan
  partialRemark.value = ''
  showPartialModal.value = true
}

const submitPartialDeliver = async () => {
  if (!activeShortagePlan.value) return
  submittingShortageOp.value = true
  try {
    await adminAPI.partialDeliverSupplyPoolShortage(activeShortagePlan.value.id, {
      remark: partialRemark.value.trim(),
    })
    notifySuccess(t('supplyPool.messages.partialDelivered'))
    showPartialModal.value = false
    await fetchPlans()
  } catch (err) {
    reportError(err)
  } finally {
    submittingShortageOp.value = false
  }
}

const showPayloadRuleModal = ref(false)
const savingPayloadRule = ref(false)
const payloadRuleForm = reactive({
  enabled: false,
  rules_json: '[]',
})

const APPLE_ID_PRESET_RULES = JSON.stringify(
  [
    {
      segment_count: 6,
      first_anchor: 'email',
      last_anchor: 'date',
      template: '账号：$1\n密码：$2\n密保（朋友/工作/家人）：$3 / $4 / $5\n出生日期：$6',
    },
    {
      segment_count: 4,
      first_anchor: 'email',
      last_anchor: 'date',
      forbid_url_in: [3],
      template: '账号：$1\n密码：$2\n密保（朋友/工作/家人）：$3\n出生日期：$4',
    },
  ],
  null,
  2,
)

const openPayloadRuleModal = () => {
  const cur = overview.value?.payload_rule
  payloadRuleForm.enabled = Boolean(cur?.enabled)
  if (cur?.rules_json && cur.rules_json.trim() !== '' && cur.rules_json.trim() !== '[]') {
    try {
      payloadRuleForm.rules_json = JSON.stringify(JSON.parse(cur.rules_json), null, 2)
    } catch {
      payloadRuleForm.rules_json = cur.rules_json
    }
  } else {
    payloadRuleForm.rules_json = APPLE_ID_PRESET_RULES
  }
  showPayloadRuleModal.value = true
}

const applyAppleIdPreset = () => {
  payloadRuleForm.enabled = true
  payloadRuleForm.rules_json = APPLE_ID_PRESET_RULES
}

const submitPayloadRule = async () => {
  if (!overview.value?.product?.id) return
  savingPayloadRule.value = true
  try {
    const res = await adminAPI.saveSupplyPoolPayloadRule(overview.value.product.id, {
      enabled: payloadRuleForm.enabled,
      rules_json: payloadRuleForm.rules_json,
    })
    overview.value.payload_rule = res.data?.data || {
      id: overview.value.payload_rule?.id || 0,
      product_id: overview.value.product.id,
      enabled: payloadRuleForm.enabled,
      rules_json: payloadRuleForm.rules_json,
    }
    notifySuccess(t('supplyPool.messages.payloadRuleSaved'))
    showPayloadRuleModal.value = false
  } catch (err) {
    reportError(err)
  } finally {
    savingPayloadRule.value = false
  }
}

const onTabChange = (val: string | number) => {
  activeTab.value = val === 'plans' ? 'plans' : 'config'
  if (activeTab.value === 'plans') {
    fetchPlans()
  }
}

onMounted(() => {
  loadInitialCatalog()
  fetchPlans()
})
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight">{{ t('supplyPool.title') }}</h1>
        <p class="text-sm text-muted-foreground">{{ t('supplyPool.subtitle') }}</p>
      </div>
      <div class="flex items-center gap-2">
        <Button variant="outline" :disabled="syncingAll" @click="handleSyncAll">
          {{ t('supplyPool.productSelect.syncAll') }}
        </Button>
      </div>
    </div>

    <Tabs :model-value="activeTab" @update:model-value="onTabChange">
      <TabsList>
        <TabsTrigger value="config">{{ t('supplyPool.tabs.config') }}</TabsTrigger>
        <TabsTrigger value="plans">{{ t('supplyPool.tabs.plans') }}</TabsTrigger>
      </TabsList>

      <!-- ==================== Tab 1: SKU 供货池配置 ==================== -->
      <TabsContent value="config" class="space-y-4 mt-4">
        <div class="rounded-lg border bg-card p-4">
          <div class="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
            <div class="w-full lg:max-w-xl space-y-1.5">
              <Label>{{ t('supplyPool.productSelect.label') }}</Label>
              <ProductSearchCombobox
                ref="productComboboxRef"
                :model-value="selectedProductId"
                :auto-select-first="selectedProductId <= 0"
                :placeholder="t('supplyPool.productSelect.placeholder')"
                @update:model-value="onSelectProduct"
              />
            </div>
            <div class="flex flex-wrap items-center gap-3">
              <div
                v-if="overview?.product"
                class="flex items-center gap-2 rounded-md border bg-muted/20 px-3 py-1.5 text-xs"
              >
                <span class="text-muted-foreground">{{ t('supplyPool.productSelect.apiExposureLabel') }}</span>
                <Switch
                  :model-value="Boolean(overview.product.upstream_enabled)"
                  :disabled="togglingProductApi"
                  @update:model-value="(v) => handleToggleProductExposure(v === true)"
                />
              </div>
              <Button
                v-if="overview?.product"
                variant="outline"
                size="sm"
                @click="openPayloadRuleModal"
              >
                {{ t('supplyPool.productSelect.payloadRuleBtn') }}
                <Badge v-if="overview?.payload_rule?.enabled" variant="default" class="ml-1.5 px-1.5 py-0 text-[10px]">
                  {{ t('supplyPool.productSelect.payloadRuleActive') }}
                </Badge>
              </Button>
              <Button variant="outline" size="sm" @click="goToAgentPricing">
                {{ t('supplyPool.productSelect.goAgentPricing') }}
              </Button>
              <Button
                v-if="selectedSkuIds.length > 0"
                variant="default"
                size="sm"
                @click="openBatchPolicyModal"
              >
                {{ t('supplyPool.productSelect.batchPolicy', { count: selectedSkuIds.length }) }}
              </Button>
            </div>
          </div>
        </div>

        <div class="rounded-lg border bg-card overflow-hidden">
          <TableSkeleton v-if="productsLoading || overviewLoading" :rows="6" :columns="6" />
          <div v-else-if="overview && overview.items.length > 0" class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="border-b bg-muted/40 text-left text-xs font-medium text-muted-foreground">
                <tr>
                  <th class="p-3 w-10">
                    <Checkbox :model-value="allSkusSelected" @update:model-value="(v) => toggleSelectAllSkus(v === true)" />
                  </th>
                  <th class="p-3">{{ t('supplyPool.skuTable.sku') }}</th>
                  <th class="p-3">{{ t('supplyPool.skuTable.mode') }}</th>
                  <th class="p-3">{{ t('supplyPool.skuTable.sources') }}</th>
                  <th class="p-3">{{ t('supplyPool.skuTable.pricing') }}</th>
                  <th class="p-3">{{ t('supplyPool.skuTable.stock') }}</th>
                  <th class="p-3 text-right">{{ t('supplyPool.skuTable.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <tr v-for="item in overview.items" :key="item.local_sku.id" class="hover:bg-muted/20">
                  <td class="p-3">
                    <Checkbox
                      :model-value="selectedSkuIds.includes(item.local_sku.id)"
                      @update:model-value="(v) => toggleSkuSelection(item.local_sku.id, v === true)"
                    />
                  </td>
                  <td class="p-3">
                    <div class="font-medium">{{ formatSkuSpec(item.local_sku.spec_values || item.local_sku.spec_values_json, item.local_sku.sku_code) }}</div>
                    <div class="text-xs text-muted-foreground flex items-center gap-2 mt-0.5">
                      <span>#{{ item.local_sku.id }} · {{ item.local_sku.sku_code }}</span>
                      <span>· {{ t('supplyPool.skuTable.localAutoStock', { count: item.local_sku.auto_stock_available }) }}</span>
                    </div>
                  </td>
                  <td class="p-3">
                    <div class="flex flex-col gap-1 items-start">
                      <Badge v-if="item.policy?.enabled && item.sources?.length > 0" variant="default">
                        {{ t('supplyPool.skuTable.modePooled') }}
                      </Badge>
                      <Badge v-else variant="outline">
                        {{ t('supplyPool.skuTable.modeNative') }}
                      </Badge>
                      <span
                        v-if="item.policy?.prefer_local_auto_stock && item.local_sku.auto_stock_available > 0"
                        class="text-xs text-emerald-600 dark:text-emerald-400"
                      >
                        {{ t('supplyPool.skuTable.tier0Badge', { count: item.local_sku.auto_stock_available }) }}
                      </span>
                    </div>
                  </td>
                  <td class="p-3">
                    <div v-if="item.sources && item.sources.length > 0" class="flex flex-wrap gap-1.5">
                      <Badge v-if="countSourcesByTier(item.sources, 1) > 0" variant="secondary">
                        T1: {{ countSourcesByTier(item.sources, 1) }}
                      </Badge>
                      <Badge v-if="countSourcesByTier(item.sources, 2) > 0" variant="outline">
                        T2: {{ countSourcesByTier(item.sources, 2) }}
                      </Badge>
                      <Badge v-if="countSourcesByTier(item.sources, 3) > 0" variant="outline">
                        T3: {{ countSourcesByTier(item.sources, 3) }}
                      </Badge>
                      <Badge v-if="countCircuitBroken(item.sources) > 0" variant="destructive">
                        {{ t('supplyPool.skuTable.circuitBroken', { count: countCircuitBroken(item.sources) }) }}
                      </Badge>
                    </div>
                    <span v-else class="text-xs text-muted-foreground">{{ t('supplyPool.skuTable.noSources') }}</span>
                  </td>
                  <td class="p-3">
                    <div class="space-y-0.5 text-xs">
                      <div>
                        <span class="text-muted-foreground">{{ t('supplyPool.skuTable.anchorCost') }}:</span>
                        <span class="font-mono ml-1">{{ item.anchor_cost || '-' }}</span>
                      </div>
                      <div>
                        <span class="text-muted-foreground">{{ t('supplyPool.skuTable.currentPrice') }}:</span>
                        <span class="font-mono font-semibold ml-1">{{ item.local_sku.price_amount }}</span>
                        <span v-if="item.preview_price" class="text-muted-foreground ml-1.5">
                          ({{ t('supplyPool.skuTable.previewPrice') }}: {{ item.preview_price }})
                        </span>
                      </div>
                      <div v-if="item.profit_margin_pct">
                        <span class="text-muted-foreground">{{ t('supplyPool.skuTable.marginPct') }}:</span>
                        <span class="font-mono ml-1 text-emerald-600 dark:text-emerald-400">{{ item.profit_margin_pct }}%</span>
                      </div>
                    </div>
                  </td>
                  <td class="p-3 font-mono">
                    <Badge v-if="item.unlimited_stock" variant="secondary">
                      {{ t('supplyPool.skuTable.unlimited') }}
                    </Badge>
                    <span v-else>{{ item.visible_stock }}</span>
                  </td>
                  <td class="p-3 text-right">
                    <div class="flex justify-end gap-1.5">
                      <Button size="sm" variant="outline" @click="openSourcesModal(item)">
                        {{ t('supplyPool.skuTable.manageSources', { count: item.sources?.length || 0 }) }}
                      </Button>
                      <Button size="sm" variant="outline" @click="openSinglePolicyModal(item)">
                        {{ t('supplyPool.skuTable.editPolicy') }}
                      </Button>
                      <Button
                        v-if="item.sources && item.sources.length > 0"
                        size="sm"
                        variant="ghost"
                        :disabled="syncingSkuId === item.local_sku.id"
                        @click="handleSyncSingleSku(item.local_sku.id)"
                      >
                        {{ t('supplyPool.skuTable.syncSku') }}
                      </Button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="p-8 text-center text-sm text-muted-foreground">
            {{ t('supplyPool.productSelect.placeholder') }}
          </div>
        </div>
      </TabsContent>

      <!-- ==================== Tab 2: 拆单履约与缺口工作台 ==================== -->
      <TabsContent value="plans" class="space-y-4 mt-4">
        <div class="rounded-lg border bg-card p-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="flex flex-wrap items-center gap-2">
            <Select v-model="planFilters.status" @update:model-value="() => { planPagination.page = 1; fetchPlans() }">
              <SelectTrigger class="w-48">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__all__">{{ t('supplyPool.plans.allStatus') }}</SelectItem>
                <SelectItem value="shortage">{{ t('supplyPool.plans.statusMap.shortage') }}</SelectItem>
                <SelectItem value="dispatching">{{ t('supplyPool.plans.statusMap.dispatching') }}</SelectItem>
                <SelectItem value="fulfilled">{{ t('supplyPool.plans.statusMap.fulfilled') }}</SelectItem>
                <SelectItem value="partially_fulfilled">{{ t('supplyPool.plans.statusMap.partially_fulfilled') }}</SelectItem>
                <SelectItem value="pending">{{ t('supplyPool.plans.statusMap.pending') }}</SelectItem>
              </SelectContent>
            </Select>
            <Button
              size="sm"
              :variant="planFilters.status === 'shortage' ? 'destructive' : 'outline'"
              @click="() => { planFilters.status = planFilters.status === 'shortage' ? '__all__' : 'shortage'; planPagination.page = 1; fetchPlans() }"
            >
              {{ t('supplyPool.plans.shortageOnly') }}
            </Button>
            <Input
              v-model="planFilters.search"
              class="w-60"
              :placeholder="t('supplyPool.plans.searchPlaceholder')"
              @keyup.enter="() => { planPagination.page = 1; fetchPlans() }"
            />
          </div>
          <Button variant="outline" size="sm" @click="fetchPlans">
            {{ t('supplyPool.plans.refresh') }}
          </Button>
        </div>

        <div class="rounded-lg border bg-card overflow-hidden">
          <TableSkeleton v-if="plansLoading" :rows="5" :columns="6" />
          <div v-else-if="plans.length > 0" class="overflow-x-auto">
            <table class="w-full text-sm">
              <thead class="border-b bg-muted/40 text-left text-xs font-medium text-muted-foreground">
                <tr>
                  <th class="p-3">{{ t('supplyPool.plans.orderNo') }}</th>
                  <th class="p-3">{{ t('supplyPool.plans.progress') }}</th>
                  <th class="p-3">{{ t('supplyPool.plans.financials') }}</th>
                  <th class="p-3">{{ t('supplyPool.plans.status') }}</th>
                  <th class="p-3">{{ t('supplyPool.plans.createdAt') }}</th>
                  <th class="p-3 text-right">{{ t('supplyPool.plans.actions') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <template v-for="plan in plans" :key="plan.id">
                  <tr class="hover:bg-muted/20">
                    <td class="p-3 font-mono font-medium">
                      <div>{{ plan.local_order_no }}</div>
                      <div class="text-xs text-muted-foreground">SKU #{{ plan.local_sku_id }}</div>
                    </td>
                    <td class="p-3 text-xs">
                      {{
                        t('supplyPool.plans.progressDetail', {
                          total: plan.total_quantity,
                          local: plan.local_auto_quantity,
                          fulfilled: fulfilledLegsQty(plan),
                          manual: plan.manual_append_quantity,
                        })
                      }}
                    </td>
                    <td class="p-3 font-mono text-xs">
                      {{ plan.local_sell_total }} / {{ plan.locked_cost_total }} / {{ plan.min_profit_total }}
                      <span class="text-muted-foreground">{{ plan.currency }}</span>
                    </td>
                    <td class="p-3">
                      <Badge :variant="planStatusVariant(plan.status)">
                        {{ t(`supplyPool.plans.statusMap.${plan.status}`) }}
                      </Badge>
                      <div v-if="plan.shortage_reason" class="text-xs text-destructive mt-1 max-w-xs truncate" :title="plan.shortage_reason">
                        {{ plan.shortage_reason }}
                      </div>
                    </td>
                    <td class="p-3 text-xs text-muted-foreground">
                      {{ new Date(plan.created_at).toLocaleString() }}
                    </td>
                    <td class="p-3 text-right">
                      <div class="flex justify-end flex-wrap gap-1.5">
                        <Button size="sm" variant="ghost" @click="toggleExpandPlan(plan)">
                          {{ t('supplyPool.plans.viewLegs', { count: plan.legs?.length || 0 }) }}
                        </Button>
                        <template v-if="plan.status === 'shortage'">
                          <Button size="sm" variant="outline" @click="handleRetryShortage(plan)">
                            {{ t('supplyPool.plans.retryBtn') }}
                          </Button>
                          <Button size="sm" variant="default" @click="openManualFillModal(plan)">
                            {{ t('supplyPool.plans.manualFillBtn') }}
                          </Button>
                          <Button
                            v-if="obtainedTotalQty(plan) > 0"
                            size="sm"
                            variant="secondary"
                            @click="openPartialModal(plan)"
                          >
                            {{ t('supplyPool.plans.partialDeliverBtn') }}
                          </Button>
                        </template>
                      </div>
                    </td>
                  </tr>

                  <!-- 分片展开明细 -->
                  <tr v-if="expandedPlanId === plan.id" class="bg-muted/15">
                    <td colspan="6" class="p-4">
                      <div class="text-xs font-semibold mb-2">{{ t('supplyPool.plans.legsTitle') }}</div>
                      <table v-if="plan.legs && plan.legs.length > 0" class="w-full text-xs border rounded">
                        <thead class="bg-muted/40 text-left">
                          <tr>
                            <th class="p-2">{{ t('supplyPool.plans.legSeq') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legDownstreamNo') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legTier') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legQty') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legCost') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legUpstreamOrder') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legStatus') }}</th>
                            <th class="p-2">{{ t('supplyPool.plans.legError') }}</th>
                          </tr>
                        </thead>
                        <tbody class="divide-y">
                          <tr v-for="leg in plan.legs" :key="leg.id">
                            <td class="p-2 font-mono">L{{ leg.leg_seq }}</td>
                            <td class="p-2 font-mono">{{ leg.downstream_order_no }}</td>
                            <td class="p-2">Tier {{ leg.tier }}</td>
                            <td class="p-2 font-mono">{{ leg.quantity }}</td>
                            <td class="p-2 font-mono">{{ leg.expected_unit_cost }} / {{ leg.upstream_amount }}</td>
                            <td class="p-2 font-mono">{{ leg.upstream_order_no || '-' }}</td>
                            <td class="p-2">{{ t(`supplyPool.plans.legStatusMap.${leg.status}`) }}</td>
                            <td class="p-2 text-destructive max-w-xs truncate" :title="leg.error_message">
                              {{ leg.error_message || '-' }}
                            </td>
                          </tr>
                        </tbody>
                      </table>
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
            <div class="p-3 border-t">
              <ListPagination
                :page="planPagination.page"
                :total-page="planPagination.total_page"
                :total="planPagination.total"
                :page-size="planPagination.page_size"
                @change="(p: number) => { planPagination.page = p; fetchPlans() }"
              />
            </div>
          </div>
          <div v-else class="p-8 text-center text-sm text-muted-foreground">
            {{ t('supplyPool.plans.empty') }}
          </div>
        </div>
      </TabsContent>
    </Tabs>

    <!-- ==================== 定价公式与利润守卫弹窗 ==================== -->
    <Dialog v-model:open="showPolicyModal">
      <DialogScrollContent class="max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {{
              isBatchPolicy
                ? t('supplyPool.policyModal.batchTitle', { count: selectedSkuIds.length })
                : t('supplyPool.policyModal.title')
            }}
          </DialogTitle>
        </DialogHeader>
        <div class="space-y-4 py-2">
          <div class="flex items-center justify-between gap-3 rounded-md border p-3">
            <div>
              <div class="text-sm font-medium">{{ t('supplyPool.policyModal.enabled') }}</div>
              <div class="text-xs text-muted-foreground">{{ t('supplyPool.policyModal.enabledHint') }}</div>
            </div>
            <Switch v-model="policyForm.enabled" />
          </div>

          <div class="flex items-center justify-between gap-3 rounded-md border p-3">
            <div>
              <div class="text-sm font-medium">{{ t('supplyPool.policyModal.preferLocalAuto') }}</div>
              <div class="text-xs text-muted-foreground">{{ t('supplyPool.policyModal.preferLocalAutoHint') }}</div>
            </div>
            <Switch v-model="policyForm.prefer_local_auto_stock" />
          </div>

          <div class="flex items-center justify-between gap-3 rounded-md border p-3">
            <div class="text-sm font-medium">{{ t('supplyPool.policyModal.pricingEnabled') }}</div>
            <Switch v-model="policyForm.pricing_enabled" />
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label>{{ t('supplyPool.policyModal.markupPercent') }}</Label>
              <Input v-model.number="policyForm.markup_percent" type="number" step="0.1" />
            </div>
            <div class="space-y-1.5">
              <Label>{{ t('supplyPool.policyModal.markupFixed') }}</Label>
              <Input v-model.number="policyForm.markup_fixed" type="number" step="0.1" />
            </div>
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label>{{ t('supplyPool.policyModal.roundingMode') }}</Label>
              <Select v-model="policyForm.rounding_mode">
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">{{ t('supplyPool.policyModal.roundingNone') }}</SelectItem>
                  <SelectItem value="ceil_tenth">{{ t('supplyPool.policyModal.roundingTenth') }}</SelectItem>
                  <SelectItem value="ceil_int">{{ t('supplyPool.policyModal.roundingInt') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="space-y-1.5">
              <Label>{{ t('supplyPool.policyModal.minPrice') }}</Label>
              <Input v-model.number="policyForm.min_price" type="number" step="0.1" />
            </div>
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label>{{ t('supplyPool.policyModal.minUnitProfit') }}</Label>
              <Input v-model.number="policyForm.min_unit_profit" type="number" step="0.1" />
            </div>
            <div class="space-y-1.5">
              <Label>{{ t('supplyPool.policyModal.agentStockRatio') }}</Label>
              <Input v-model.number="policyForm.agent_stock_ratio" type="number" step="0.05" min="0.01" max="1" />
            </div>
          </div>

          <div class="flex items-center gap-2 pt-1">
            <Checkbox :model-value="policyForm.apply_price_now" @update:model-value="(v) => { policyForm.apply_price_now = v === true }" />
            <span class="text-xs text-muted-foreground">{{ t('supplyPool.policyModal.applyPriceNow') }}</span>
          </div>

          <div class="flex justify-end gap-2 pt-2">
            <Button variant="outline" @click="showPolicyModal = false">
              {{ t('supplyPool.policyModal.cancel') }}
            </Button>
            <Button :disabled="savingPolicy" @click="submitPolicyForm">
              {{ t('supplyPool.policyModal.save') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- ==================== 候选源管理与跨连接搜索弹窗 ==================== -->
    <Dialog v-model:open="showSourcesModal">
      <DialogScrollContent class="max-w-4xl">
        <DialogHeader>
          <DialogTitle>
            {{
              t('supplyPool.sourcesModal.title', {
                sku: activeSourceSkuItem
                  ? formatSkuSpec(activeSourceSkuItem.local_sku.spec_values || activeSourceSkuItem.local_sku.spec_values_json, activeSourceSkuItem.local_sku.sku_code)
                  : '',
              })
            }}
          </DialogTitle>
        </DialogHeader>

        <div v-if="activeSourceSkuItem" class="space-y-6 py-2">
          <!-- 已入池候选源 -->
          <div class="space-y-2">
            <div class="text-sm font-semibold">{{ t('supplyPool.sourcesModal.boundTitle') }}</div>
            <div v-if="activeSourceSkuItem.sources && activeSourceSkuItem.sources.length > 0" class="border rounded-md overflow-x-auto">
              <table class="w-full text-xs">
                <thead class="bg-muted/40 text-left">
                  <tr>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.colTier') }}</th>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.colSource') }}</th>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.cost') }}</th>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.stock') }}</th>
                    <th class="p-2.5 text-right">{{ t('supplyPool.skuTable.actions') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y">
                  <tr v-for="src in activeSourceSkuItem.sources" :key="src.id">
                    <td class="p-2.5 w-44">
                      <Select
                        :model-value="String(src.tier)"
                        @update:model-value="(v: unknown) => handleUpdateSource(src, Number(v), src.enabled)"
                      >
                        <SelectTrigger class="h-8 text-xs">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="1">{{ t('supplyPool.sourcesModal.tier1') }}</SelectItem>
                          <SelectItem value="2">{{ t('supplyPool.sourcesModal.tier2') }}</SelectItem>
                          <SelectItem value="3">{{ t('supplyPool.sourcesModal.tier3') }}</SelectItem>
                        </SelectContent>
                      </Select>
                    </td>
                    <td class="p-2.5">
                      <div class="font-medium">
                        [{{ connectionNameMap.get(src.connection_id) || `#${src.connection_id}` }}]
                        {{ src.upstream_title }}
                      </div>
                      <div class="text-muted-foreground flex items-center gap-2 mt-0.5">
                        <span>{{ t('supplyPool.sourcesModal.upstreamIds', { product: src.upstream_product_id, sku: src.upstream_sku_id }) }}</span>
                        <Badge :variant="src.upstream_is_active ? 'secondary' : 'destructive'" class="text-[10px] px-1.5 py-0">
                          {{ src.upstream_is_active ? t('supplyPool.sourcesModal.statusActive') : t('supplyPool.sourcesModal.statusInactive') }}
                        </Badge>
                        <Badge v-if="isSourceCircuitOpen(src)" variant="destructive" class="text-[10px] px-1.5 py-0">
                          {{ t('supplyPool.sourcesModal.circuitAlert') }}
                        </Badge>
                      </div>
                    </td>
                    <td class="p-2.5 font-mono">
                      <div class="font-semibold">{{ src.effective_cost }}</div>
                      <div class="text-muted-foreground">{{ t('supplyPool.sourcesModal.rawPrice') }}: {{ src.upstream_price }}</div>
                    </td>
                    <td class="p-2.5 font-mono">
                      {{ src.upstream_stock === -1 ? '∞' : src.upstream_stock }}
                    </td>
                    <td class="p-2.5 text-right">
                      <div class="flex items-center justify-end gap-2">
                        <Switch
                          :model-value="src.enabled"
                          @update:model-value="(v) => handleUpdateSource(src, src.tier, Boolean(v))"
                        />
                        <Button size="sm" variant="ghost" class="text-destructive h-7 px-2" @click="handleRemoveSource(src)">
                          ×
                        </Button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="rounded-md border border-dashed p-4 text-center text-xs text-muted-foreground">
              {{ t('supplyPool.sourcesModal.emptyBound') }}
            </div>
          </div>

          <!-- 跨连接搜索添加候选源 -->
          <div class="space-y-3 pt-2 border-t">
            <div class="text-sm font-semibold">{{ t('supplyPool.sourcesModal.searchTitle') }}</div>
            <div class="flex flex-col gap-2 sm:flex-row">
              <Select v-model="candidateConnectionId">
                <SelectTrigger class="w-full sm:w-52">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__all__">{{ t('supplyPool.sourcesModal.allConnections') }}</SelectItem>
                  <SelectItem v-for="conn in connections" :key="conn.id" :value="String(conn.id)">
                    {{ conn.name }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <Input
                v-model="candidateKeyword"
                class="flex-1"
                :placeholder="t('supplyPool.sourcesModal.keywordPlaceholder')"
                @keyup.enter="searchCandidates"
              />
              <Button :disabled="candidatesLoading" @click="searchCandidates">
                {{ t('supplyPool.sourcesModal.searchBtn') }}
              </Button>
            </div>

            <div class="border rounded-md max-h-80 overflow-y-auto">
              <TableSkeleton v-if="candidatesLoading" :rows="4" :columns="4" />
              <table v-else-if="candidates.length > 0" class="w-full text-xs">
                <thead class="bg-muted/40 text-left sticky top-0">
                  <tr>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.colConnection') }}</th>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.colUpstreamSpec') }}</th>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.cost') }}</th>
                    <th class="p-2.5">{{ t('supplyPool.sourcesModal.stock') }}</th>
                    <th class="p-2.5 text-right">{{ t('supplyPool.skuTable.actions') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y">
                  <tr v-for="cand in candidates" :key="`${cand.connection_id}-${cand.upstream_sku_id}`">
                    <td class="p-2.5 font-medium">{{ cand.connection_name }}</td>
                    <td class="p-2.5">
                      <div>{{ getLocalizedText(cand.upstream_product_title) }}</div>
                      <div class="text-muted-foreground">
                        {{ formatSkuSpec(cand.upstream_spec_values, cand.upstream_sku_code) }}
                        (SKU #{{ cand.upstream_sku_id }})
                      </div>
                    </td>
                    <td class="p-2.5 font-mono">
                      <div class="font-semibold">{{ cand.effective_cost }}</div>
                      <div class="text-muted-foreground">{{ cand.upstream_price }} × {{ cand.exchange_rate }}</div>
                    </td>
                    <td class="p-2.5 font-mono">{{ cand.upstream_stock === -1 ? '∞' : cand.upstream_stock }}</td>
                    <td class="p-2.5 text-right">
                      <Badge v-if="cand.already_in_pool" variant="secondary">
                        {{ t('supplyPool.sourcesModal.alreadyAdded') }}
                      </Badge>
                      <Badge v-else-if="cand.has_manual_form" variant="outline">
                        {{ t('supplyPool.sourcesModal.manualFormBlocked') }}
                      </Badge>
                      <div v-else class="flex justify-end gap-1">
                        <Button
                          size="sm"
                          variant="default"
                          class="h-7 px-2 text-xs"
                          :disabled="addingCandidateKey === `${cand.connection_id}-${cand.upstream_sku_id}`"
                          @click="handleAddCandidate(cand, 1)"
                        >
                          {{ t('supplyPool.sourcesModal.addToTier1') }}
                        </Button>
                        <Button
                          size="sm"
                          variant="outline"
                          class="h-7 px-2 text-xs"
                          :disabled="addingCandidateKey === `${cand.connection_id}-${cand.upstream_sku_id}`"
                          @click="handleAddCandidate(cand, 2)"
                        >
                          {{ t('supplyPool.sourcesModal.addToTier2') }}
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          class="h-7 px-2 text-xs"
                          :disabled="addingCandidateKey === `${cand.connection_id}-${cand.upstream_sku_id}`"
                          @click="handleAddCandidate(cand, 3)"
                        >
                          {{ t('supplyPool.sourcesModal.addToTier3') }}
                        </Button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
              <div v-else class="p-6 text-center text-xs text-muted-foreground">
                {{ t('supplyPool.sourcesModal.noCandidates') }}
              </div>
            </div>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- ==================== 缺口手动补卡发货弹窗 ==================== -->
    <Dialog v-model:open="showManualFillModal">
      <DialogScrollContent class="max-w-lg">
        <DialogHeader>
          <DialogTitle>{{ t('supplyPool.plans.manualFillModal.title') }}</DialogTitle>
        </DialogHeader>
        <div v-if="activeShortagePlan" class="space-y-4 py-2">
          <p class="text-xs text-muted-foreground">
            {{
              t('supplyPool.plans.manualFillModal.hint', {
                total: activeShortagePlan.total_quantity,
                obtained: obtainedTotalQty(activeShortagePlan),
                missing: missingQty(activeShortagePlan),
              })
            }}
          </p>
          <Textarea
            v-model="manualFillPayload"
            rows="6"
            class="font-mono text-xs"
            :placeholder="t('supplyPool.plans.manualFillModal.placeholder')"
          />
          <div class="flex justify-end gap-2">
            <Button variant="outline" @click="showManualFillModal = false">
              {{ t('supplyPool.policyModal.cancel') }}
            </Button>
            <Button :disabled="submittingShortageOp || !manualFillPayload.trim()" @click="submitManualFill">
              {{ t('supplyPool.plans.manualFillModal.submit') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- ==================== 部分发货并退差价弹窗 ==================== -->
    <Dialog v-model:open="showPartialModal">
      <DialogScrollContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t('supplyPool.plans.partialModal.title') }}</DialogTitle>
        </DialogHeader>
        <div v-if="activeShortagePlan" class="space-y-4 py-2">
          <p class="text-xs text-muted-foreground">
            {{ t('supplyPool.plans.partialModal.hint') }}
          </p>
          <div class="space-y-1.5">
            <Label>{{ t('supplyPool.plans.partialModal.remarkLabel') }}</Label>
            <Input
              v-model="partialRemark"
              :placeholder="t('supplyPool.plans.partialModal.remarkPlaceholder')"
            />
          </div>
          <div class="flex justify-end gap-2">
            <Button variant="outline" @click="showPartialModal = false">
              {{ t('supplyPool.policyModal.cancel') }}
            </Button>
            <Button :disabled="submittingShortageOp" @click="submitPartialDeliver">
              {{ t('supplyPool.plans.partialModal.submit') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <!-- ==================== 商品级前台零售卡密展示模板弹窗 ==================== -->
    <Dialog v-model:open="showPayloadRuleModal">
      <DialogScrollContent class="max-w-xl">
        <DialogHeader>
          <DialogTitle>{{ t('supplyPool.payloadRuleModal.title') }}</DialogTitle>
        </DialogHeader>
        <div class="space-y-4 py-2">
          <p class="text-xs text-muted-foreground leading-relaxed">
            {{ t('supplyPool.payloadRuleModal.desc') }}
          </p>
          <div class="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/20 p-3">
            <Label class="cursor-pointer">{{ t('supplyPool.payloadRuleModal.enabled') }}</Label>
            <Switch
              :model-value="payloadRuleForm.enabled"
              @update:model-value="(v) => (payloadRuleForm.enabled = v === true)"
            />
          </div>
          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <Label>{{ t('supplyPool.payloadRuleModal.rulesJsonLabel') }}</Label>
              <Button variant="outline" size="sm" type="button" @click="applyAppleIdPreset">
                {{ t('supplyPool.payloadRuleModal.presetAppleId') }}
              </Button>
            </div>
            <Textarea
              v-model="payloadRuleForm.rules_json"
              rows="11"
              class="font-mono text-xs"
            />
          </div>
          <div class="flex justify-end gap-2">
            <Button variant="outline" @click="showPayloadRuleModal = false">
              {{ t('supplyPool.policyModal.cancel') }}
            </Button>
            <Button :disabled="savingPayloadRule" @click="submitPayloadRule">
              {{ t('supplyPool.payloadRuleModal.save') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
