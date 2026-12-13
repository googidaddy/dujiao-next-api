<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminOrder, AdminOrderItem, AdminProduct, AdminProductSKU } from '@/api/types'
import IdCell from '@/components/IdCell.vue'
import { Copy, Globe, Layers, Network, Store } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { notifyError, notifySuccess } from '@/utils/notify'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import TableSkeleton from '@/components/TableSkeleton.vue'
import ListPagination from '@/components/ListPagination.vue'
import { useListRefresh, type ListFetchOptions } from '@/composables/useListRefresh'
import { copyText } from '@/utils/clipboard'
import {
  orderStatusClass,
  orderStatusLabel,
} from '@/utils/status'
import { formatDate, formatMoney, getLocalizedText, toRFC3339 } from '@/utils/format'
import { formatSkuDisplayLabel } from '@/utils/sku'
import OrderDetailDialog from './components/OrderDetailDialog.vue'
import OrderFulfillmentModal from './components/OrderFulfillmentModal.vue'
import { adminUrl } from '@/utils/adminBase'

const loading = ref(true)
const { refreshing, refreshList } = useListRefresh()
const orders = ref<AdminOrder[]>([])
const pagination = ref({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})
const filters = reactive({
  orderNo: '',
  guestEmail: '',
  createdFrom: '',
  createdTo: '',
  status: '',
  userId: '',
  userKeyword: '',
  productKeyword: '',
  sourceType: '',
  supplyMode: '',
  sortBy: '',
  sortOrder: '',
})

const isChainOrder = (order: AdminOrder) => {
  const ts = order.trace_summary
  if (!ts) return false
  return ts.source_type !== 'retail' || ts.supply_mode !== 'local'
}

const chainRowClass = (order: AdminOrder) => {
  const ts = order.trace_summary
  if (!ts || !isChainOrder(order)) return 'hover:bg-muted/30'
  if (ts.source_type === 'agent_api') {
    return 'border-l-2 border-l-sky-500 bg-sky-500/[0.025] hover:bg-sky-500/[0.06]'
  }
  if (ts.source_type === 'reseller') {
    return 'border-l-2 border-l-violet-500 bg-violet-500/[0.025] hover:bg-violet-500/[0.06]'
  }
  return 'border-l-2 border-l-indigo-500 bg-indigo-500/[0.02] hover:bg-indigo-500/[0.05]'
}

const callbackDotClass = (status?: string) => {
  if (status === 'sent' || status === 'success') return 'bg-emerald-500'
  if (status === 'failed') return 'bg-red-500'
  return 'bg-amber-500'
}

const handleCopyOrderNo = async (orderNo: string) => {
  try { await copyText(orderNo) } catch {}
}
const statusEdits = reactive<Record<number, string>>({})
const showDetail = ref(false)
const showFulfillmentModal = ref(false)
const selectedOrder = ref<AdminOrder | null>(null)
const fulfillmentParentId = ref<number | null>(null)
const maxRefundDays = ref(30)
const route = useRoute()
const { t, locale } = useI18n()
const userDetailLink = (userId: number) => adminUrl(`/users/${userId}`)

const itemSkuLabel = (item: AdminOrderItem & Record<string, unknown>) =>
  formatSkuDisplayLabel((item as any)?.sku_snapshot, locale.value)

const normalizeMaxRefundDays = (raw: unknown) => {
  const parsed = Number(raw)
  if (!Number.isFinite(parsed)) return 30
  const normalized = Math.trunc(parsed)
  if (normalized < 0) return 30
  if (normalized > 3650) return 3650
  return normalized
}

const normalizeFilterValue = (value: string) => (value === '__all__' ? '' : value)

const parseSortValue = (value: string) => {
  if (!value) return {}
  const lastUnderscore = value.lastIndexOf('_')
  if (lastUnderscore <= 0) return {}
  const order = value.slice(lastUnderscore + 1)
  if (order !== 'asc' && order !== 'desc') return {}
  const field = value.slice(0, lastUnderscore)
  return { sort_by: field, sort_order: order }
}

const toQueryText = (value: unknown) => {
  if (Array.isArray(value)) return String(value[0] || '').trim()
  if (value === undefined || value === null) return ''
  return String(value).trim()
}

const fetchOrders = async (page = 1, options: ListFetchOptions = {}) => {
  if (!options.preserveRows) loading.value = true
  try {
    const response = await adminAPI.getOrders({
      page,
      page_size: pagination.value.page_size,
      status: normalizeFilterValue(filters.status) || undefined,
      user_id: filters.userId || undefined,
      user_keyword: filters.userKeyword || undefined,
      order_no: filters.orderNo || undefined,
      guest_email: filters.guestEmail || undefined,
      product_keyword: filters.productKeyword || undefined,
      source_type: normalizeFilterValue(filters.sourceType) || undefined,
      supply_mode: normalizeFilterValue(filters.supplyMode) || undefined,
      created_from: toRFC3339(filters.createdFrom),
      created_to: toRFC3339(filters.createdTo),
      ...parseSortValue(normalizeFilterValue(filters.sortBy)),
    })
    orders.value = response.data.data || []
    pagination.value = response.data.pagination || pagination.value
    orders.value.forEach((order) => {
      statusEdits[order.id] = order.status
    })
  } catch (error) {
    if (!options.preserveRows) {
      orders.value = []
      pagination.value = { page: 1, page_size: pagination.value.page_size, total: 0, total_page: 0 }
    }
  } finally {
    if (!options.preserveRows) loading.value = false
  }
}

const fetchRefundConfig = async () => {
  try {
    const res = await adminAPI.getSettings({ key: 'order_config' })
    maxRefundDays.value = normalizeMaxRefundDays(res.data?.data?.max_refund_days)
  } catch {
    maxRefundDays.value = 30
  }
}

const handleSearch = () => {
  fetchOrders(1)
}
const debouncedSearch = useDebounceFn(handleSearch, 300)

const refresh = () => {
  refreshList(() => fetchOrders(pagination.value.page, { preserveRows: true }))
}

const changePage = (page: number) => {
  if (page < 1 || page > pagination.value.total_page) return
  fetchOrders(page)
}

const pageSizeOptions = [10, 20, 50, 100]

const changePageSize = (size: number) => {
  if (size === pagination.value.page_size) return
  pagination.value.page_size = size
  fetchOrders(1)
}

const canUpdateStatus = (order: AdminOrder) => {
  if (!order) return false
  return order.status !== 'completed' && order.status !== 'canceled' && order.status !== 'partially_refunded' && order.status !== 'refunded'
}

const updateStatus = async (order: AdminOrder) => {
  if (!canUpdateStatus(order)) return
  const status = statusEdits[order.id]
  if (!status || status === order.status) return
  await adminAPI.updateOrderStatus(order.id, { status })
  fetchOrders(pagination.value.page)
}

const markCompleted = async (order: AdminOrder) => {
  if (!order || order.status !== 'delivered') return
  await adminAPI.updateOrderStatus(order.id, { status: 'completed' })
  fetchOrders(pagination.value.page)
}

const canCreateFulfillment = (order: AdminOrder | null) => {
  if (!order) return false
  if (order.fulfillment) return false
  if (order.parent_id == null && Array.isArray(order.children) && order.children.length > 0) return false
  if (Array.isArray(order.items) && order.items.length > 0 && !order.items.every((item: AdminOrderItem) => item.fulfillment_type === 'manual')) {
    return false
  }
  return order.status === 'paid' || order.status === 'fulfilling'
}

const openDetail = (order: AdminOrder) => {
  showFulfillmentModal.value = false
  selectedOrder.value = order
  showDetail.value = true
}

const openDetailById = (orderId: number) => {
  if (!orderId || orderId <= 0) return
  showFulfillmentModal.value = false
  selectedOrder.value = { id: orderId } as AdminOrder
  showDetail.value = true
}

const openFulfillment = (order: AdminOrder, parentId?: number) => {
  showDetail.value = false
  fulfillmentParentId.value = parentId || null
  selectedOrder.value = order
  showFulfillmentModal.value = true
}

const handleDetailClose = (value: boolean) => {
  showDetail.value = value
  if (!value) {
    selectedOrder.value = null
  }
}

const handleFulfillmentClose = (value: boolean) => {
  showFulfillmentModal.value = value
  if (!value) {
    selectedOrder.value = null
    fulfillmentParentId.value = null
  }
}

const handleFulfillmentSuccess = (parentId?: number | null) => {
  showFulfillmentModal.value = false
  fulfillmentParentId.value = null
  if (parentId) {
    // Re-open detail dialog for the parent order
    selectedOrder.value = { id: parentId } as AdminOrder
    showDetail.value = true
  }
  fetchOrders(pagination.value.page)
}

const handleDetailOpenFulfillment = (order: AdminOrder, parentId?: number) => {
  openFulfillment(order, parentId)
}

const statusLabel = (status: string) => orderStatusLabel(t, status)

const statusClass = (status: string) => orderStatusClass(status)

// --- 行内快捷售后：「线下标退」与「换卡 / 改成本」 ---
const refundableRemaining = (order: AdminOrder | null) => {
  if (!order || !order.paid_at) return 0
  if (order.status === 'canceled' || order.status === 'refunded') return 0
  const rem = Number(order.total_amount || 0) - Number(order.refunded_amount || 0)
  return rem > 0.005 ? Math.round(rem * 100) / 100 : 0
}

const canQuickManualRefund = (order: AdminOrder) => refundableRemaining(order) > 0
const canQuickCostOverride = (order: AdminOrder) => Boolean(order?.paid_at) && order.status !== 'canceled'

const showQuickRefundModal = ref(false)
const quickRefundOrder = ref<AdminOrder | null>(null)
const quickRefundSubmitting = ref(false)
const quickRefundForm = reactive({
  amount: '',
  remark: '',
  paymentFeeRefunded: false,
})

const openQuickRefund = (order: AdminOrder) => {
  const rem = refundableRemaining(order)
  if (rem <= 0) return
  quickRefundOrder.value = order
  quickRefundForm.amount = rem.toFixed(2)
  quickRefundForm.remark = ''
  quickRefundForm.paymentFeeRefunded = false
  showQuickRefundModal.value = true
}

const applyRefundRatioPreset = (ratio: number, presetRemark?: string) => {
  if (!quickRefundOrder.value) return
  const rem = refundableRemaining(quickRefundOrder.value)
  if (rem <= 0) return
  quickRefundForm.amount = (Math.round(rem * ratio * 100) / 100).toFixed(2)
  if (presetRemark && !quickRefundForm.remark.trim()) {
    quickRefundForm.remark = presetRemark
  }
}

const submitQuickRefund = async () => {
  if (!quickRefundOrder.value) return
  const maxRem = refundableRemaining(quickRefundOrder.value)
  const val = Number(String(quickRefundForm.amount || '').trim())
  if (!Number.isFinite(val) || val <= 0 || val > maxRem + 0.001) {
    notifyError(`请输入有效退款金额（0.01 ~ ${maxRem.toFixed(2)}）`)
    return
  }
  quickRefundSubmitting.value = true
  try {
    await adminAPI.manualRefundOrder(Number(quickRefundOrder.value.id), {
      amount: val.toFixed(2),
      remark: quickRefundForm.remark.trim() || undefined,
      payment_fee_refunded: quickRefundForm.paymentFeeRefunded,
    })
    notifySuccess(`订单 ${quickRefundOrder.value.order_no} 已登记线下退款 ¥${val.toFixed(2)}`)
    showQuickRefundModal.value = false
    fetchOrders(pagination.value.page, { preserveRows: true })
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.message || '线下退款登记失败')
  } finally {
    quickRefundSubmitting.value = false
  }
}

interface SkuCostPreset {
  key: string
  label: string
  unitCost: number
}

const showCostOverrideModal = ref(false)
const costOverrideOrder = ref<AdminOrder | null>(null)
const costOverrideLoading = ref(false)
const costOverrideSaving = ref(false)
const skuCostPresets = ref<SkuCostPreset[]>([])
const skuPresetsLoaded = ref(false)
const selectedCostPresetKey = ref('')
const costOverrideForm = reactive({
  quantity: 1,
  currentCost: '0.00',
  manualOverride: false,
  totalCost: '',
  note: '',
})

const ensureSkuCostPresets = async () => {
  if (skuPresetsLoaded.value) return
  try {
    const rows: AdminProduct[] = []
    let page = 1
    let totalPage = 1
    do {
      const res = await adminAPI.getProducts({ page, page_size: 200 })
      const pageList: AdminProduct[] = Array.isArray(res.data?.data) ? res.data.data : []
      rows.push(...pageList)
      totalPage = Number(res.data?.pagination?.total_page || 1)
      page += 1
    } while (page <= totalPage && page <= 10)
    const list: SkuCostPreset[] = []
    rows.forEach((p) => {
      const pName = getLocalizedText(p.title || {}) || `#${p.id}`
      if (pName.includes('普票')) return
      const skus: AdminProductSKU[] = Array.isArray(p.skus) ? p.skus : []
      if (skus.length > 0) {
        skus.forEach((s) => {
          if (!s.is_active) return
          const unitCost = Number(s.cost_price_amount ?? p.cost_price_amount ?? 0)
          if (!Number.isFinite(unitCost) || unitCost <= 0) return
          const spec = formatSkuDisplayLabel({ sku_code: s.sku_code, spec_values: s.spec_values } as any, locale.value)
          const title = spec && spec !== 'DEFAULT' ? `${pName} · ${spec}` : pName
          list.push({
            key: `${p.id}-${s.id}`,
            label: `${title}（单卡成本 ¥${unitCost.toFixed(2)}）`,
            unitCost,
          })
        })
      } else {
        const unitCost = Number(p.cost_price_amount ?? 0)
        if (Number.isFinite(unitCost) && unitCost > 0) {
          list.push({
            key: `${p.id}-0`,
            label: `${pName}（单卡成本 ¥${unitCost.toFixed(2)}）`,
            unitCost,
          })
        }
      }
    })
    skuCostPresets.value = list
    skuPresetsLoaded.value = true
  } catch {
    skuCostPresets.value = []
  }
}

const openCostOverride = async (order: AdminOrder) => {
  costOverrideOrder.value = order
  selectedCostPresetKey.value = ''
  costOverrideForm.quantity = 1
  costOverrideForm.currentCost = '0.00'
  costOverrideForm.manualOverride = false
  costOverrideForm.totalCost = ''
  costOverrideForm.note = ''
  showCostOverrideModal.value = true
  costOverrideLoading.value = true
  try {
    const [viewRes] = await Promise.all([
      adminAPI.getOrderCostOverride(Number(order.id)),
      ensureSkuCostPresets(),
    ])
    const view = viewRes.data?.data
    if (view) {
      costOverrideForm.quantity = Math.max(1, Number(view.quantity || 1))
      costOverrideForm.currentCost = String(view.total_cost_amount ?? '0.00')
      costOverrideForm.manualOverride = Boolean(view.manual_override)
      costOverrideForm.totalCost = String(view.total_cost_amount ?? '0.00')
      costOverrideForm.note = String(view.override_note || '')
    }
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.message || '读取订单成本快照失败')
  } finally {
    costOverrideLoading.value = false
  }
}

const handleSelectCostPreset = (rawKey: unknown) => {
  const presetKey = String(rawKey || '').trim()
  if (!presetKey) return
  selectedCostPresetKey.value = presetKey
  if (presetKey === '__zero__') {
    costOverrideForm.totalCost = '0.00'
    return
  }
  const hit = skuCostPresets.value.find((p) => p.key === presetKey)
  if (!hit) return
  const total = Math.round(hit.unitCost * Math.max(1, costOverrideForm.quantity) * 100) / 100
  costOverrideForm.totalCost = total.toFixed(2)
  if (!costOverrideForm.note.trim()) {
    costOverrideForm.note = `售后换发 -> ${hit.label.replace(/（.*）$/, '')}`
  }
}

const submitCostOverride = async (clearOverride = false) => {
  if (!costOverrideOrder.value) return
  const parsed = clearOverride ? 0 : Number(String(costOverrideForm.totalCost || '').trim())
  if (!clearOverride && (!Number.isFinite(parsed) || parsed < 0)) {
    notifyError('请输入大于或等于 0 的总成本金额')
    return
  }
  costOverrideSaving.value = true
  try {
    await adminAPI.saveOrderCostOverride(Number(costOverrideOrder.value.id), {
      total_cost: clearOverride ? 0 : parsed,
      note: clearOverride ? '' : costOverrideForm.note.trim(),
      clear_override: clearOverride,
    })
    notifySuccess(
      clearOverride
        ? `已恢复订单 ${costOverrideOrder.value.order_no} 的自动成本计算`
        : `已将订单 ${costOverrideOrder.value.order_no} 记账总成本更新为 ¥${parsed.toFixed(2)}`
    )
    showCostOverrideModal.value = false
    fetchOrders(pagination.value.page, { preserveRows: true })
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.message || '保存订单成本失败')
  } finally {
    costOverrideSaving.value = false
  }
}

onMounted(() => {
  filters.userId = toQueryText(route.query.user_id)
  const initialSourceType = toQueryText(route.query.source_type)
  if (initialSourceType) filters.sourceType = initialSourceType
  const initialStatus = toQueryText(route.query.status)
  if (initialStatus) filters.status = initialStatus

  fetchRefundConfig()
  fetchOrders()

  const orderId = Number(route.query.order_id)
  if (Number.isFinite(orderId) && orderId > 0) {
    openDetailById(orderId)
  }
})

watch(
  () => route.query.order_id,
  (value) => {
    const orderId = Number(value)
    if (Number.isFinite(orderId) && orderId > 0) {
      openDetailById(orderId)
    }
  }
)

watch(
  () => [route.query.user_id, route.query.source_type, route.query.status],
  ([userIdVal, sourceTypeVal, statusVal]) => {
    filters.userId = toQueryText(userIdVal)
    const st = toQueryText(sourceTypeVal)
    if (st) filters.sourceType = st
    const status = toQueryText(statusVal)
    if (status) filters.status = status
    fetchOrders(1)
  }
)
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-2xl font-semibold">{{ t('admin.orders.title') }}</h1>
      </div>
    </div>

    <div class="rounded-xl border border-border bg-card p-4 shadow-sm">
      <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
        <div class="w-full md:w-32">
          <Input v-model="filters.userId" :placeholder="t('admin.orders.filterUserId')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="w-full md:w-56">
          <Input v-model="filters.userKeyword" :placeholder="t('admin.orders.filterUserKeyword')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="w-full md:w-48">
          <Input v-model="filters.orderNo" :placeholder="t('admin.orders.filterOrderNo')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="w-full md:w-48">
          <Input v-model="filters.guestEmail" :placeholder="t('admin.orders.filterGuestEmail')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="w-full md:w-48">
          <Input v-model="filters.productKeyword" :placeholder="t('admin.orders.filterProductKeyword')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="flex w-full flex-col gap-2 md:w-auto md:flex-row md:flex-wrap md:items-center">
          <span class="text-xs text-muted-foreground whitespace-nowrap">{{ t('admin.orders.filterCreatedRange') }}</span>
          <Input
            v-model="filters.createdFrom"
            type="datetime-local"
            class="h-9 w-full md:w-auto"
            :placeholder="t('admin.orders.filterCreatedFrom')"
            @update:modelValue="handleSearch"
          />
          <span class="hidden text-muted-foreground md:inline">-</span>
          <Input
            v-model="filters.createdTo"
            type="datetime-local"
            class="h-9 w-full md:w-auto"
            :placeholder="t('admin.orders.filterCreatedTo')"
            @update:modelValue="handleSearch"
          />
        </div>
        <div class="w-full md:w-40">
          <Select v-model="filters.sourceType" @update:modelValue="handleSearch">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('admin.orders.trace.filterSourceAll')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">{{ t('admin.orders.trace.filterSourceAll') }}</SelectItem>
              <SelectItem value="retail">{{ t('admin.orders.trace.sourceRetail') }}</SelectItem>
              <SelectItem value="agent_api">{{ t('admin.orders.trace.sourceAgentApi') }}</SelectItem>
              <SelectItem value="reseller">{{ t('admin.orders.trace.sourceReseller') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="w-full md:w-40">
          <Select v-model="filters.supplyMode" @update:modelValue="handleSearch">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('admin.orders.trace.filterSupplyAll')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">{{ t('admin.orders.trace.filterSupplyAll') }}</SelectItem>
              <SelectItem value="local">{{ t('admin.orders.trace.supplyLocal') }}</SelectItem>
              <SelectItem value="supply_pool">{{ t('admin.orders.trace.supplyPool') }}</SelectItem>
              <SelectItem value="mapping">{{ t('admin.orders.trace.supplyMapping') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="w-full md:w-40">
          <Select v-model="filters.status" @update:modelValue="handleSearch">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('admin.orders.filterStatusAll')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">{{ t('admin.orders.filterStatusAll') }}</SelectItem>
              <SelectItem value="pending_payment">{{ t('order.status.pending_payment') }}</SelectItem>
              <SelectItem value="paid">{{ t('order.status.paid') }}</SelectItem>
              <SelectItem value="fulfilling">{{ t('order.status.fulfilling') }}</SelectItem>
              <SelectItem value="partially_delivered">{{ t('order.status.partially_delivered') }}</SelectItem>
              <SelectItem value="partially_refunded">{{ t('order.status.partially_refunded') }}</SelectItem>
              <SelectItem value="delivered">{{ t('order.status.delivered') }}</SelectItem>
              <SelectItem value="completed">{{ t('order.status.completed') }}</SelectItem>
              <SelectItem value="canceled">{{ t('order.status.canceled') }}</SelectItem>
              <SelectItem value="refunded">{{ t('order.status.refunded') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="w-full md:w-48">
          <Select v-model="filters.sortBy" @update:modelValue="handleSearch">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('admin.orders.sortDefault')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">{{ t('admin.orders.sortDefault') }}</SelectItem>
              <SelectItem value="created_at_desc">{{ t('admin.orders.sortCreatedDesc') }}</SelectItem>
              <SelectItem value="created_at_asc">{{ t('admin.orders.sortCreatedAsc') }}</SelectItem>
              <SelectItem value="updated_at_desc">{{ t('admin.orders.sortUpdatedDesc') }}</SelectItem>
              <SelectItem value="updated_at_asc">{{ t('admin.orders.sortUpdatedAsc') }}</SelectItem>
              <SelectItem value="total_amount_desc">{{ t('admin.orders.sortAmountDesc') }}</SelectItem>
              <SelectItem value="total_amount_asc">{{ t('admin.orders.sortAmountAsc') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="hidden flex-1 sm:block"></div>
        <Button size="sm" class="w-full sm:w-auto" :disabled="refreshing" @click="refresh">{{ t('admin.common.refresh') }}</Button>
      </div>
    </div>

    <div class="rounded-xl border border-border bg-card overflow-x-auto relative">
      <Table class="min-w-[880px]">
        <TableHeader class="bg-muted/40 text-xs uppercase text-muted-foreground">
          <TableRow>
            <TableHead class="px-4 py-3">{{ t('admin.orders.table.id') }}</TableHead>
            <TableHead class="px-4 py-3 min-w-[140px]">{{ t('admin.orders.table.orderNo') }}</TableHead>
            <TableHead class="px-4 py-3 min-w-[140px]">{{ t('admin.orders.table.items') }}</TableHead>
            <TableHead class="px-4 py-3 min-w-[140px]">{{ t('admin.orders.table.user') }}</TableHead>
            <TableHead class="px-4 py-3 hidden xl:table-cell">{{ t('admin.orders.table.ip') }}</TableHead>
            <TableHead class="px-4 py-3">{{ t('admin.orders.table.amount') }}</TableHead>
            <TableHead class="px-4 py-3">{{ t('admin.orders.table.status') }}</TableHead>
            <TableHead class="px-4 py-3">{{ t('admin.orders.table.createdAt') }}</TableHead>
            <TableHead class="px-4 py-3">{{ t('admin.orders.table.updatedAt') }}</TableHead>
            <TableHead class="px-4 py-3 min-w-[140px] text-right sticky right-0 bg-muted/40 z-10">{{ t('admin.orders.table.action') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody class="divide-y divide-border">
          <TableRow v-if="loading">
            <TableCell :colspan="10" class="p-0">
              <TableSkeleton :columns="10" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="orders.length === 0">
            <TableCell colspan="10" class="px-4 py-8 text-center text-muted-foreground">{{ t('admin.orders.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="order in orders" :key="order.id" :class="chainRowClass(order)">
            <TableCell class="px-4 py-3">
              <IdCell :value="order.id" />
            </TableCell>
            <TableCell class="min-w-[170px] px-4 py-3">
              <div class="flex items-center gap-1.5">
                <span class="break-all font-medium text-foreground text-xs">{{ order.order_no }}</span>
                <button type="button" class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md border border-border/60 text-muted-foreground hover:text-foreground hover:border-border" :title="t('admin.common.copy')" @click="handleCopyOrderNo(order.order_no)">
                  <Copy class="h-3 w-3" />
                </button>
              </div>
              <div v-if="isChainOrder(order) && order.trace_summary" class="mt-1.5 flex flex-wrap items-center gap-1">
                <span
                  v-if="order.trace_summary.source_type === 'agent_api'"
                  class="inline-flex items-center gap-1 rounded-full border border-sky-500/30 bg-sky-500/10 px-2 py-0.5 text-[10px] font-medium text-sky-700 dark:text-sky-300"
                >
                  <Network class="h-2.5 w-2.5" />
                  <span>{{ t('admin.orders.trace.badgeAgent') }} #{{ order.trace_summary.api_credential_id }}</span>
                  <span v-if="order.trace_summary.agent_tier_name" class="opacity-80">· {{ order.trace_summary.agent_tier_name }}</span>
                  <span
                    v-if="order.trace_summary.callback_status"
                    class="ml-0.5 h-1.5 w-1.5 rounded-full"
                    :class="callbackDotClass(order.trace_summary.callback_status)"
                    :title="`${t('admin.orders.trace.callbackLabel')}: ${order.trace_summary.callback_status}`"
                  />
                </span>
                <span
                  v-else-if="order.trace_summary.source_type === 'reseller'"
                  class="inline-flex items-center gap-1 rounded-full border border-violet-500/30 bg-violet-500/10 px-2 py-0.5 text-[10px] font-medium text-violet-700 dark:text-violet-300"
                >
                  <Store class="h-2.5 w-2.5" />
                  <span>{{ order.trace_summary.reseller_domain || t('admin.orders.trace.sourceReseller') }}</span>
                </span>

                <span
                  v-if="order.trace_summary.supply_mode === 'supply_pool'"
                  class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium"
                  :class="
                    order.trace_summary.supply_plan_status === 'shortage'
                      ? 'border-red-500/40 bg-red-500/10 text-red-700 dark:text-red-300'
                      : 'border-indigo-500/30 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300'
                  "
                >
                  <Layers class="h-2.5 w-2.5" />
                  <span v-if="(order.trace_summary.supply_leg_count || 0) > 1">
                    {{ t('admin.orders.trace.poolSplitLegs', { count: order.trace_summary.supply_leg_count }) }}
                  </span>
                  <span v-else-if="order.trace_summary.supply_connections?.length">
                    {{ t('admin.orders.trace.poolPrefix') }} · {{ order.trace_summary.supply_connections[0] }}
                  </span>
                  <span v-else>{{ t('admin.orders.trace.supplyPool') }}</span>
                </span>
                <span
                  v-else-if="order.trace_summary.supply_mode === 'mapping'"
                  class="inline-flex items-center gap-1 rounded-full border border-indigo-500/30 bg-indigo-500/10 px-2 py-0.5 text-[10px] font-medium text-indigo-700 dark:text-indigo-300"
                >
                  <Globe class="h-2.5 w-2.5" />
                  <span>{{ order.trace_summary.supply_connections?.[0] || t('admin.orders.trace.supplyMapping') }}</span>
                </span>

                <button
                  v-if="order.trace_summary.downstream_order_no"
                  type="button"
                  class="inline-flex items-center gap-1 rounded border border-border/70 bg-background/80 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground hover:text-foreground"
                  :title="t('admin.common.copy')"
                  @click="handleCopyOrderNo(order.trace_summary.downstream_order_no)"
                >
                  <span>{{ t('admin.orders.trace.downstreamNoShort') }}: {{ order.trace_summary.downstream_order_no }}</span>
                  <Copy class="h-2.5 w-2.5" />
                </button>
              </div>
            </TableCell>
            <TableCell class="min-w-[140px] px-4 py-3">
              <div v-if="order.items && order.items.length > 0" class="space-y-1">
                <div v-for="item in order.items" :key="item.id" class="text-xs">
                  <span class="text-foreground">{{ getLocalizedText(item.title) || '-' }}</span>
                  <span v-if="itemSkuLabel(item)" class="ml-1 text-muted-foreground">
                    ({{ itemSkuLabel(item) }})
                  </span>
                  <span class="ml-1 text-muted-foreground">x{{ item.quantity }}</span>
                </div>
              </div>
              <span v-else class="text-xs text-muted-foreground">-</span>
            </TableCell>
            <TableCell class="min-w-[140px] px-4 py-3 text-xs text-muted-foreground">
              <div v-if="order.user_id">
                <div class="break-words text-foreground">{{ order.user_display_name || '-' }}</div>
                <div class="break-all text-muted-foreground">{{ order.user_email || '-' }}</div>
                <div class="mt-0.5">
                  <a :href="userDetailLink(order.user_id)" target="_blank" rel="noopener" class="text-primary underline-offset-4 hover:underline">
                    #{{ order.user_id }}
                  </a>
                </div>
              </div>
              <div v-else class="break-all">{{ t('admin.orders.guestLabel') }}: {{ order.guest_email || '-' }}</div>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs text-muted-foreground hidden xl:table-cell">{{ order.client_ip || '-' }}</TableCell>
            <TableCell class="px-4 py-3 font-mono text-xs text-foreground">
              <div>{{ formatMoney(order.total_amount, order.currency) }}</div>
              <div
                v-if="isChainOrder(order) && order.trace_summary?.estimated_net_profit !== undefined && order.paid_at"
                class="mt-1 text-[10px]"
                :class="
                  Number(order.trace_summary.estimated_net_profit) >= 0
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : 'text-red-600 dark:text-red-400'
                "
              >
                {{ t('admin.orders.trace.netProfitShort') }}:
                {{ Number(order.trace_summary.estimated_net_profit) >= 0 ? '+' : '' }}{{ formatMoney(order.trace_summary.estimated_net_profit, order.currency) }}
              </div>
            </TableCell>
            <TableCell class="px-4 py-3">
              <span class="inline-flex rounded-full border px-2 py-0.5 text-xs" :class="statusClass(order.status)">
                {{ statusLabel(order.status) }}
              </span>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs text-muted-foreground whitespace-nowrap">{{ formatDate(order.created_at) }}</TableCell>
            <TableCell class="px-4 py-3 text-xs text-muted-foreground whitespace-nowrap">{{ formatDate(order.updated_at) }}</TableCell>
            <TableCell class="min-w-[140px] px-4 py-3 sticky right-0 bg-card z-10">
              <div class="flex flex-wrap items-center justify-end gap-1.5">
                <Select v-if="canUpdateStatus(order)" v-model="statusEdits[order.id]">
                  <SelectTrigger class="h-7 w-[130px] text-xs">
                    <SelectValue :placeholder="t('admin.orders.filterStatusAll')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="pending_payment">{{ t('order.status.pending_payment') }}</SelectItem>
                    <SelectItem value="paid">{{ t('order.status.paid') }}</SelectItem>
                    <SelectItem value="fulfilling">{{ t('order.status.fulfilling') }}</SelectItem>
                    <SelectItem value="partially_delivered">{{ t('order.status.partially_delivered') }}</SelectItem>
                    <SelectItem value="partially_refunded">{{ t('order.status.partially_refunded') }}</SelectItem>
                    <SelectItem value="delivered">{{ t('order.status.delivered') }}</SelectItem>
                    <SelectItem value="completed">{{ t('order.status.completed') }}</SelectItem>
                    <SelectItem v-if="order.status === 'pending_payment'" value="canceled">{{ t('order.status.canceled') }}</SelectItem>
                    <SelectItem value="refunded">{{ t('order.status.refunded') }}</SelectItem>
                  </SelectContent>
                </Select>
                <Button v-if="canUpdateStatus(order)" size="xs" variant="outline" @click="updateStatus(order)">
                  {{ t('admin.orders.update') }}
                </Button>
                <Button v-if="canCreateFulfillment(order)" size="xs" variant="secondary" @click="openFulfillment(order)">
                  {{ t('admin.orders.fulfillmentCreate') }}
                </Button>
                <Button v-if="order.status === 'delivered'" size="xs" variant="outline" @click="markCompleted(order)">
                  {{ t('admin.orders.markCompleted') }}
                </Button>
                <Button v-if="canQuickManualRefund(order)" size="xs" variant="outline" class="text-amber-700 border-amber-300 hover:bg-amber-50 dark:text-amber-300 dark:border-amber-700" @click="openQuickRefund(order)">
                  线下标退
                </Button>
                <Button v-if="canQuickCostOverride(order)" size="xs" variant="outline" @click="openCostOverride(order)">
                  换卡/改成本
                </Button>
                <Button size="xs" variant="outline" @click="openDetail(order)">
                  {{ t('admin.orders.view') }}
                </Button>
              </div>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>

      <ListPagination
        :page="pagination.page"
        :total-page="pagination.total_page"
        :total="pagination.total"
        :page-size="pagination.page_size"
        :page-size-options="pageSizeOptions"
        @change-page="changePage"
        @change-page-size="changePageSize"
      />
    </div>

    <OrderDetailDialog
      :model-value="showDetail"
      :order="selectedOrder"
      site-currency=""
      :max-refund-days="maxRefundDays"
      @update:model-value="handleDetailClose"
      @refresh="refresh"
      @open-fulfillment="handleDetailOpenFulfillment"
    />

    <OrderFulfillmentModal
      :model-value="showFulfillmentModal"
      :order="selectedOrder"
      site-currency=""
      :parent-id="fulfillmentParentId"
      @update:model-value="handleFulfillmentClose"
      @success="handleFulfillmentSuccess"
    />

    <Dialog v-model:open="showQuickRefundModal">
      <DialogScrollContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>线下退款登记（原路退回 / 部分扣费退单）</DialogTitle>
        </DialogHeader>
        <div v-if="quickRefundOrder" class="space-y-4 text-xs">
          <div class="rounded-lg border bg-muted/20 p-3 space-y-1 font-mono">
            <div>订单号：{{ quickRefundOrder.order_no }}</div>
            <div>
              实付：{{ formatMoney(quickRefundOrder.total_amount, quickRefundOrder.currency) }}
              · 已退：{{ formatMoney(quickRefundOrder.refunded_amount || 0, quickRefundOrder.currency) }}
              · 剩余可退：¥{{ refundableRemaining(quickRefundOrder).toFixed(2) }}
            </div>
          </div>
          <div class="flex flex-wrap gap-2">
            <Button type="button" size="xs" variant="outline" @click="applyRefundRatioPreset(1, '线下原路全额退款')">
              全额退 100% (¥{{ refundableRemaining(quickRefundOrder).toFixed(2) }})
            </Button>
            <Button type="button" size="xs" variant="outline" @click="applyRefundRatioPreset(0.88, '扣除 12% 手续费后线下退款')">
              扣 12% 手续费 · 退 88% (¥{{ (Math.round(refundableRemaining(quickRefundOrder) * 88) / 100).toFixed(2) }})
            </Button>
          </div>
          <div class="space-y-1.5">
            <label class="block font-medium text-foreground">本次退款金额 (CNY ¥)</label>
            <Input v-model="quickRefundForm.amount" type="number" step="0.01" min="0.01" class="font-mono" />
          </div>
          <div class="space-y-1.5">
            <label class="block font-medium text-foreground">退款备注（选填）</label>
            <Input v-model="quickRefundForm.remark" placeholder="例如：卡充失败作废并线下支付宝退款" />
          </div>
          <label class="flex items-center gap-2 text-muted-foreground cursor-pointer">
            <Checkbox v-model:checked="quickRefundForm.paymentFeeRefunded" />
            <span>支付通道已退回商户手续费（支付宝直连退款不退 0.6%，请保持不勾选）</span>
          </label>
          <div class="flex justify-end gap-2 pt-1">
            <Button variant="outline" size="sm" @click="showQuickRefundModal = false">取消</Button>
            <Button size="sm" variant="destructive" :disabled="quickRefundSubmitting" @click="submitQuickRefund">
              {{ quickRefundSubmitting ? '提交中…' : '确认登记退款' }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="showCostOverrideModal">
      <DialogScrollContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>售后换卡 / 覆盖本单实际总成本</DialogTitle>
        </DialogHeader>
        <div v-if="costOverrideOrder" class="space-y-4 text-xs">
          <p class="text-muted-foreground">
            适用于顾客卡充失败后拍「补差价」改发 iOS 现货卡或平换其他渠道卡密：直接将原单总成本切换为实际发出的卡密进价，跨站总账即按新成本与两单合计实收精准核算毛利。
          </p>
          <div class="rounded-lg border bg-muted/20 p-3 space-y-1 font-mono">
            <div>订单号：{{ costOverrideOrder.order_no }}（数量 x{{ costOverrideForm.quantity }}）</div>
            <div>
              实收：{{ formatMoney(costOverrideOrder.total_amount, costOverrideOrder.currency) }}
              · 当前记账成本：¥{{ costOverrideForm.currentCost }}
              <span v-if="costOverrideForm.manualOverride" class="ml-1 text-amber-600">（人工锁定）</span>
            </div>
          </div>
          <div class="space-y-1.5">
            <label class="block font-medium text-foreground">按在售商品单卡成本一键套用</label>
            <Select :model-value="selectedCostPresetKey" @update:model-value="handleSelectCostPreset">
              <SelectTrigger class="h-9 w-full text-xs">
                <SelectValue placeholder="选择实际补发给顾客的商品规格（自动 × 订单数量）…" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__zero__">置零成本（¥0.00 · 例如已由关联单承担成本）</SelectItem>
                <SelectItem v-for="preset in skuCostPresets" :key="preset.key" :value="preset.key">
                  {{ preset.label }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-1.5">
            <label class="block font-medium text-foreground">本单实际总成本 (CNY ¥)</label>
            <Input v-model="costOverrideForm.totalCost" type="number" step="0.01" min="0" class="font-mono" :disabled="costOverrideLoading" />
          </div>
          <div class="space-y-1.5">
            <label class="block font-medium text-foreground">换卡 / 改成本备注（选填）</label>
            <Input v-model="costOverrideForm.note" placeholder="例如：卡充失败，顾客拍补差价单换发 Plus iOS" :disabled="costOverrideLoading" />
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
            <div>
              <Button
                v-if="costOverrideForm.manualOverride"
                variant="ghost"
                size="sm"
                :disabled="costOverrideSaving"
                @click="submitCostOverride(true)"
              >
                恢复自动计算成本
              </Button>
            </div>
            <div class="flex gap-2">
              <Button variant="outline" size="sm" @click="showCostOverrideModal = false">取消</Button>
              <Button size="sm" :disabled="costOverrideSaving || costOverrideLoading" @click="submitCostOverride(false)">
                {{ costOverrideSaving ? '保存中…' : '锁定本单成本' }}
              </Button>
            </div>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
