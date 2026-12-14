<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown, ReceiptText, RefreshCw } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminOrder, AdminProduct, AdminProductSKU } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { formatMoney, getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'
import { formatSkuDisplayLabel } from '@/utils/sku'

interface SkuCostPreset {
  key: string
  label: string
  unitCost: number
}

let cachedSkuCostPresets: SkuCostPreset[] | null = null
let pendingSkuCostPresets: Promise<SkuCostPreset[]> | null = null

const props = defineProps<{
  order: AdminOrder
}>()

const emit = defineEmits<{
  (e: 'view'): void
  (e: 'updated'): void
}>()

const { t, locale } = useI18n()
const menuOpen = ref(false)

const refundableRemaining = computed(() => {
  const order = props.order
  if (!order || !order.paid_at) return 0
  if (order.status === 'canceled' || order.status === 'refunded') return 0
  const rem = Number(order.total_amount || 0) - Number(order.refunded_amount || 0)
  return rem > 0.005 ? Math.round(rem * 100) / 100 : 0
})

const canQuickManualRefund = computed(() => refundableRemaining.value > 0)
const canQuickCostOverride = computed(
  () => Boolean(props.order?.paid_at) && props.order.status !== 'canceled',
)
const hasAnyAction = computed(() => canQuickManualRefund.value || canQuickCostOverride.value)

// --- 1. 线下标退弹窗 ---
const showQuickRefundModal = ref(false)
const quickRefundSubmitting = ref(false)
const quickRefundForm = reactive({
  amount: '',
  remark: '',
  paymentFeeRefunded: false,
})

const openQuickRefund = () => {
  menuOpen.value = false
  const rem = refundableRemaining.value
  if (rem <= 0) return
  quickRefundForm.amount = rem.toFixed(2)
  quickRefundForm.remark = ''
  quickRefundForm.paymentFeeRefunded = false
  showQuickRefundModal.value = true
}

const applyRefundRatioPreset = (ratio: number, presetRemark?: string) => {
  const rem = refundableRemaining.value
  if (rem <= 0) return
  quickRefundForm.amount = (Math.round(rem * ratio * 100) / 100).toFixed(2)
  if (presetRemark && !quickRefundForm.remark.trim()) {
    quickRefundForm.remark = presetRemark
  }
}

const submitQuickRefund = async () => {
  const maxRem = refundableRemaining.value
  const val = Number(String(quickRefundForm.amount || '').trim())
  if (!Number.isFinite(val) || val <= 0 || val > maxRem + 0.001) {
    notifyError(`请输入有效退款金额（0.01 ~ ${maxRem.toFixed(2)}）`)
    return
  }
  quickRefundSubmitting.value = true
  try {
    await adminAPI.manualRefundOrder(Number(props.order.id), {
      amount: val.toFixed(2),
      remark: quickRefundForm.remark.trim() || undefined,
      payment_fee_refunded: quickRefundForm.paymentFeeRefunded,
    })
    notifySuccess(`订单 ${props.order.order_no} 已登记线下退款 ¥${val.toFixed(2)}`)
    showQuickRefundModal.value = false
    emit('updated')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.message || '线下退款登记失败')
  } finally {
    quickRefundSubmitting.value = false
  }
}

// --- 2. 换卡 / 改成本弹窗 ---
const showCostOverrideModal = ref(false)
const costOverrideLoading = ref(false)
const costOverrideSaving = ref(false)
const skuCostPresets = ref<SkuCostPreset[]>([])
const selectedCostPresetKey = ref('')
const costOverrideForm = reactive({
  quantity: 1,
  currentCost: '0.00',
  manualOverride: false,
  totalCost: '',
  note: '',
})

const loadSkuCostPresetsOnce = async (currentLocale: string): Promise<SkuCostPreset[]> => {
  if (cachedSkuCostPresets) return cachedSkuCostPresets
  if (pendingSkuCostPresets) return pendingSkuCostPresets

  pendingSkuCostPresets = (async () => {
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
          const spec = formatSkuDisplayLabel(
            { sku_code: s.sku_code, spec_values: s.spec_values } as any,
            currentLocale,
          )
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
    cachedSkuCostPresets = list
    return list
  })()

  try {
    return await pendingSkuCostPresets
  } catch {
    pendingSkuCostPresets = null
    return []
  }
}

const openCostOverride = async () => {
  menuOpen.value = false
  selectedCostPresetKey.value = ''
  costOverrideForm.quantity = 1
  costOverrideForm.currentCost = '0.00'
  costOverrideForm.manualOverride = false
  costOverrideForm.totalCost = ''
  costOverrideForm.note = ''
  showCostOverrideModal.value = true
  costOverrideLoading.value = true
  try {
    const [viewRes, presets] = await Promise.all([
      adminAPI.getOrderCostOverride(Number(props.order.id)),
      loadSkuCostPresetsOnce(locale.value),
    ])
    skuCostPresets.value = presets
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
  const parsed = clearOverride ? 0 : Number(String(costOverrideForm.totalCost || '').trim())
  if (!clearOverride && (!Number.isFinite(parsed) || parsed < 0)) {
    notifyError('请输入大于或等于 0 的总成本金额')
    return
  }
  costOverrideSaving.value = true
  try {
    await adminAPI.saveOrderCostOverride(Number(props.order.id), {
      total_cost: clearOverride ? 0 : parsed,
      note: clearOverride ? '' : costOverrideForm.note.trim(),
      clear_override: clearOverride,
    })
    notifySuccess(
      clearOverride
        ? `已恢复订单 ${props.order.order_no} 的自动成本计算`
        : `已将订单 ${props.order.order_no} 记账总成本更新为 ¥${parsed.toFixed(2)}`,
    )
    showCostOverrideModal.value = false
    emit('updated')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.message || '保存订单成本失败')
  } finally {
    costOverrideSaving.value = false
  }
}
</script>

<template>
  <Button
    v-if="!hasAnyAction"
    size="xs"
    variant="outline"
    @click="emit('view')"
  >
    {{ t('admin.orders.view') }}
  </Button>

  <div
    v-else
    class="inline-flex h-7 items-center rounded border border-input bg-background shadow-sm overflow-hidden shrink-0"
  >
    <button
      type="button"
      class="inline-flex h-full items-center justify-center px-2 text-sm font-medium text-foreground hover:bg-accent hover:text-accent-foreground transition-colors whitespace-nowrap focus-visible:outline-none"
      @click="emit('view')"
    >
      {{ t('admin.orders.view') }}
    </button>
    <Popover v-model:open="menuOpen">
      <PopoverTrigger as-child>
        <button
          type="button"
          class="inline-flex h-full w-6 items-center justify-center border-l border-input text-muted-foreground hover:bg-accent hover:text-accent-foreground transition-colors focus-visible:outline-none"
          title="售后与记账修正"
          aria-label="售后与记账修正"
        >
          <ChevronDown
            class="h-3.5 w-3.5 transition-transform duration-150"
            :class="menuOpen ? 'rotate-180' : ''"
          />
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" :side-offset="6" class="w-48 p-1.5">
        <div class="px-2.5 py-1 text-[11px] font-medium text-muted-foreground border-b border-border/60 mb-1">
          售后与记账修正
        </div>
        <button
          v-if="canQuickManualRefund"
          type="button"
          class="flex w-full min-h-9 items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-amber-700 hover:bg-amber-50 dark:text-amber-300 dark:hover:bg-amber-950/40 transition-colors"
          @click="openQuickRefund"
        >
          <ReceiptText class="h-3.5 w-3.5 shrink-0" />
          <span>线下标退</span>
        </button>
        <button
          v-if="canQuickCostOverride"
          type="button"
          class="flex w-full min-h-9 items-center gap-2 rounded-md px-2.5 py-2 text-left text-xs font-medium text-foreground hover:bg-accent transition-colors"
          @click="openCostOverride"
        >
          <RefreshCw class="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
          <span>换卡 / 改成本</span>
        </button>
      </PopoverContent>
    </Popover>

    <Dialog v-if="showQuickRefundModal" v-model:open="showQuickRefundModal">
      <DialogScrollContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>线下退款登记（原路退回 / 部分扣费退单）</DialogTitle>
        </DialogHeader>
        <div class="space-y-4 text-xs">
          <div class="rounded-lg border bg-muted/20 p-3 space-y-1 font-mono">
            <div>订单号：{{ order.order_no }}</div>
            <div>
              实付：{{ formatMoney(order.total_amount, order.currency) }}
              · 已退：{{ formatMoney(order.refunded_amount || 0, order.currency) }}
              · 剩余可退：¥{{ refundableRemaining.toFixed(2) }}
            </div>
          </div>
          <div class="flex flex-wrap gap-2">
            <Button type="button" size="xs" variant="outline" @click="applyRefundRatioPreset(1, '线下原路全额退款')">
              全额退 100% (¥{{ refundableRemaining.toFixed(2) }})
            </Button>
            <Button
              type="button"
              size="xs"
              variant="outline"
              @click="applyRefundRatioPreset(0.88, '扣除 12% 手续费后线下退款')"
            >
              扣 12% 手续费 · 退 88% (¥{{ (Math.round(refundableRemaining * 88) / 100).toFixed(2) }})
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

    <Dialog v-if="showCostOverrideModal" v-model:open="showCostOverrideModal">
      <DialogScrollContent class="max-w-md">
        <DialogHeader>
          <DialogTitle>售后换卡 / 覆盖本单实际总成本</DialogTitle>
        </DialogHeader>
        <div class="space-y-4 text-xs">
          <p class="text-muted-foreground">
            适用于顾客卡充失败后拍「补差价」改发 iOS 现货卡或平换其他渠道卡密：直接将原单总成本切换为实际发出的卡密进价，跨站总账即按新成本与两单合计实收精准核算毛利。
          </p>
          <div class="rounded-lg border bg-muted/20 p-3 space-y-1 font-mono">
            <div>订单号：{{ order.order_no }}（数量 x{{ costOverrideForm.quantity }}）</div>
            <div>
              实收：{{ formatMoney(order.total_amount, order.currency) }}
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
            <Input
              v-model="costOverrideForm.totalCost"
              type="number"
              step="0.01"
              min="0"
              class="font-mono"
              :disabled="costOverrideLoading"
            />
          </div>
          <div class="space-y-1.5">
            <label class="block font-medium text-foreground">换卡 / 改成本备注（选填）</label>
            <Input
              v-model="costOverrideForm.note"
              placeholder="例如：卡充失败，顾客拍补差价单换发 Plus iOS"
              :disabled="costOverrideLoading"
            />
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
