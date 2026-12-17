<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle2, Copy, PackageCheck } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminOrder, AdminOrderItem } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'
import { resolveSkuCodeFromSnapshot, resolveSkuSpecFromSnapshot } from '@/utils/sku'

interface QuickFulfillSkuConfig {
  sku_id: number
  product_id: number
  prefix: string
  recharge_url: string
  payload_template: string
}

interface QuickFulfillConfigResponse {
  order_id: number
  order_no: string
  eligible: boolean
  reason?: string
  product_id?: number
  sku_id?: number
  quantity?: number
  config?: QuickFulfillSkuConfig
  known_prefixes?: string[]
}

const props = defineProps<{
  order: AdminOrder | null
}>()

const emit = defineEmits<{
  (e: 'delivered'): void
}>()

const { t, locale } = useI18n()

const quickConfig = ref<QuickFulfillConfigResponse | null>(null)
const loadingConfig = ref(false)
const dialogOpen = ref(false)
const secret = ref('')
const submitting = ref(false)
let loadSeq = 0

const targetItem = computed<AdminOrderItem | null>(() => {
  const order = props.order
  if (!order) return null
  const children = Array.isArray(order.children) ? order.children : []
  if (children.length > 1) return null
  const onlyChild = children.length === 1 ? children[0] : null
  if (onlyChild) {
    const childItems = Array.isArray(onlyChild.items) ? onlyChild.items : []
    const childItem = childItems.length === 1 ? childItems[0] : null
    return childItem || null
  }
  const items = Array.isArray(order.items) ? order.items : []
  const onlyItem = items.length === 1 ? items[0] : null
  return onlyItem || null
})

const baseEligible = computed(() => {
  const order = props.order
  if (!order || !order.id) return false
  if (order.fulfillment) return false
  if (order.status !== 'paid' && order.status !== 'fulfilling') return false
  const children = Array.isArray(order.children) ? order.children : []
  if (children.length > 1) return false
  const onlyChild = children.length === 1 ? children[0] : null
  if (onlyChild?.fulfillment) return false
  const item = targetItem.value
  if (!item || item.fulfillment_type !== 'manual' || !item.sku_id) return false
  return Number(item.quantity || 0) > 0
})

const loadConfig = async () => {
  const seq = ++loadSeq
  quickConfig.value = null
  const order = props.order
  if (!baseEligible.value || !order) return
  loadingConfig.value = true
  try {
    const res = await adminAPI.getManualQuickFulfillConfig(Number(order.id))
    if (seq !== loadSeq) return
    const data = res.data?.data as QuickFulfillConfigResponse | undefined
    if (data?.eligible && data.config) {
      quickConfig.value = data
    }
  } catch {
    if (seq === loadSeq) quickConfig.value = null
  } finally {
    if (seq === loadSeq) loadingConfig.value = false
  }
}

watch(
  () => [
    props.order?.id,
    props.order?.status,
    Boolean(props.order?.fulfillment),
    Boolean(props.order?.children?.[0]?.fulfillment),
    baseEligible.value,
  ],
  () => {
    void loadConfig()
  },
  { immediate: true },
)

const skuConfig = computed<QuickFulfillSkuConfig | null>(() => quickConfig.value?.config || null)
const quantity = computed(() => Math.max(1, Number(quickConfig.value?.quantity || targetItem.value?.quantity || 1)))
const productTitle = computed(() => getLocalizedText(targetItem.value?.title || {}))
const skuCode = computed(() => {
  const code = resolveSkuCodeFromSnapshot(targetItem.value?.sku_snapshot, {
    defaultLabel: t('admin.orders.itemSkuDefaultCode'),
  })
  if (code) return code
  return targetItem.value?.sku_id ? `#${targetItem.value.sku_id}` : '-'
})
const skuSpec = computed(
  () => resolveSkuSpecFromSnapshot(targetItem.value?.sku_snapshot, locale.value) || t('admin.orders.itemSkuSpecEmpty'),
)
const prefix = computed(() => String(skuConfig.value?.prefix || '').toUpperCase())
const rechargeUrl = computed(() => String(skuConfig.value?.recharge_url || ''))
const knownPrefixes = computed(() =>
  (quickConfig.value?.known_prefixes || []).map((p) => String(p).trim().toUpperCase()).filter(Boolean),
)

const cleanCode = (raw: string) => String(raw || '').replace(/\s+/g, '')

const normalizeCode = (raw: string) => {
  const code = cleanCode(raw)
  if (!code) return { full: '', raw: '', mismatch: false }
  const currentPrefix = prefix.value
  const upper = code.toUpperCase()
  const head = `${currentPrefix}-`
  if (upper.startsWith(head)) {
    const rawCode = code.slice(head.length)
    return { full: `${currentPrefix}-${rawCode}`, raw: rawCode, mismatch: false }
  }
  const m = upper.match(/^([A-Z0-9]{1,16})-/)
  const headPrefix = m && m[1] ? m[1] : ''
  if (headPrefix && headPrefix !== currentPrefix && knownPrefixes.value.includes(headPrefix)) {
    return { full: code, raw: code, mismatch: true }
  }
  return { full: `${currentPrefix}-${code}`, raw: code, mismatch: false }
}

const parsedLines = computed(() =>
  secret.value
    .replace(/\r/g, '')
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
    .map((line) => normalizeCode(line)),
)

const filledCount = computed(() => parsedLines.value.filter((item) => item.raw).length)
const hasPrefixMismatch = computed(() => parsedLines.value.some((item) => item.mismatch))

const counterText = computed(() => {
  const filled = filledCount.value
  const total = quantity.value
  if (filled > total) return t('quickFulfill.filledTooMany', { filled, total })
  if (filled < total) return t('quickFulfill.filledNeedMore', { filled, total, missing: total - filled })
  return t('quickFulfill.filledCount', { filled, total })
})

const counterClass = computed(() => {
  const filled = filledCount.value
  const total = quantity.value
  if (filled > total) return 'text-amber-600 dark:text-amber-400'
  if (filled === total) return 'text-emerald-600 dark:text-emerald-400 font-medium'
  return 'text-muted-foreground'
})

const renderBlock = (fullCode: string) => {
  const template = skuConfig.value?.payload_template || '卡密：{code}\n充值网站：{recharge_url}'
  return template.replace(/\{code\}/g, fullCode).replace(/\{recharge_url\}/g, rechargeUrl.value)
}

const previewText = computed(() =>
  parsedLines.value
    .slice(0, quantity.value)
    .map((item) => renderBlock(item.full))
    .join('\n\n'),
)

const previewMeta = computed(() =>
  t('quickFulfill.previewMeta', { count: Math.min(filledCount.value, quantity.value) }),
)

const submitDisabled = computed(
  () => submitting.value || hasPrefixMismatch.value || filledCount.value !== quantity.value,
)

const openDialog = () => {
  secret.value = ''
  dialogOpen.value = true
}

const closeDialog = () => {
  if (submitting.value) return
  dialogOpen.value = false
}

const pasteFromClipboard = async () => {
  try {
    const text = await navigator.clipboard.readText()
    if (text) {
      secret.value = text
    }
  } catch {
    notifyError(t('quickFulfill.pasteFailed'))
  }
}

const submit = async () => {
  const order = props.order
  const config = skuConfig.value
  if (!order || !config || submitDisabled.value) return
  submitting.value = true
  try {
    await adminAPI.quickDeliverManualOrder(Number(order.id), {
      sku_id: Number(config.sku_id),
      secret: secret.value,
    })
    notifySuccess(t('quickFulfill.success'))
    dialogOpen.value = false
    emit('delivered')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.message || t('quickFulfill.failed'))
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div
    v-if="quickConfig && skuConfig && !loadingConfig"
    class="flex flex-col gap-2 rounded-xl border border-primary/30 bg-primary/5 p-3 sm:flex-row sm:items-center sm:justify-between"
  >
    <div class="min-w-0">
      <div class="flex items-center gap-1.5 text-sm font-semibold text-foreground">
        <PackageCheck class="h-4 w-4 text-primary" />
        {{ t('quickFulfill.button') }}
      </div>
      <div class="mt-0.5 break-words text-xs text-muted-foreground">
        {{ skuCode }} · {{ t('quickFulfill.prefixFixed') }} {{ skuConfig.prefix }} ·
        {{ t('quickFulfill.quantityUnit', { count: quantity }) }}
      </div>
    </div>
    <Button size="sm" class="w-full shrink-0 sm:w-auto" @click="openDialog">
      {{ t('quickFulfill.button') }}
    </Button>
  </div>

  <Dialog :open="dialogOpen" @update:open="(value) => { if (!value) closeDialog() }">
    <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-md p-4 sm:p-5">
      <DialogHeader>
        <DialogTitle>{{ t('quickFulfill.title') }}</DialogTitle>
      </DialogHeader>
      <div v-if="skuConfig" class="space-y-3">
        <p class="text-xs text-muted-foreground">
          {{ t('quickFulfill.subtitle', { orderNo: quickConfig?.order_no || props.order?.order_no || '' }) }}
        </p>

        <div class="space-y-2 rounded-lg border bg-muted/20 p-3 text-xs">
          <div class="flex items-start justify-between gap-3">
            <span class="shrink-0 text-muted-foreground">{{ t('quickFulfill.product') }}</span>
            <span class="break-words text-right font-medium text-foreground">{{ productTitle }}</span>
          </div>
          <div class="flex items-start justify-between gap-3">
            <span class="shrink-0 text-muted-foreground">{{ t('quickFulfill.lockedSku') }}</span>
            <span class="break-all text-right font-medium text-foreground">
              {{ skuCode }}
              <span class="ml-1 inline-flex items-center rounded-full bg-muted px-1.5 py-0.5 text-[10px] font-normal text-muted-foreground">
                {{ t('quickFulfill.autoLock') }}
              </span>
            </span>
          </div>
          <div class="flex items-start justify-between gap-3">
            <span class="shrink-0 text-muted-foreground">{{ t('quickFulfill.spec') }}</span>
            <span class="break-words text-right text-muted-foreground">{{ skuSpec }}</span>
          </div>
          <div class="flex items-center justify-between gap-3">
            <span class="shrink-0 text-muted-foreground">{{ t('quickFulfill.quantity') }}</span>
            <span class="font-medium text-foreground">{{ t('quickFulfill.quantityUnit', { count: quantity }) }}</span>
          </div>
        </div>

        <div class="space-y-2 rounded-lg border bg-muted/20 p-3 text-xs">
          <div class="flex items-center justify-between gap-3">
            <span class="text-muted-foreground">{{ t('quickFulfill.prefixFixed') }}</span>
            <span class="inline-flex min-w-[76px] items-center justify-center rounded-md bg-primary px-3 py-1.5 font-mono text-sm font-semibold tracking-wide text-primary-foreground">
              {{ skuConfig.prefix }}
            </span>
          </div>
          <div class="flex items-center justify-between gap-3">
            <span class="shrink-0 text-muted-foreground">{{ t('quickFulfill.rechargeUrlFixed') }}</span>
            <span class="break-all text-right font-mono text-[11.5px] text-foreground">{{ rechargeUrl }}</span>
          </div>
        </div>

        <div>
          <div class="mb-1.5 flex items-center justify-between gap-2">
            <span class="text-xs font-medium text-foreground">{{ t('quickFulfill.cardCode') }}</span>
            <span class="text-[11px] text-muted-foreground">{{ t('quickFulfill.cardHint') }}</span>
          </div>
          <Textarea
            v-model="secret"
            :rows="quantity > 1 ? 4 : 2"
            class="font-mono text-xs"
            spellcheck="false"
            autocomplete="off"
            :placeholder="
              quantity > 1
                ? t('quickFulfill.placeholderMany', { count: quantity })
                : t('quickFulfill.placeholderOne', { prefix: skuConfig.prefix })
            "
          />
          <div class="mt-1.5 flex items-center justify-between gap-2">
            <Button type="button" size="sm" variant="outline" class="h-7 px-2 text-xs" @click="pasteFromClipboard">
              <Copy class="mr-1 h-3 w-3" />
              {{ t('quickFulfill.pasteClipboard') }}
            </Button>
            <span class="text-[11px]" :class="counterClass">{{ counterText }}</span>
          </div>
          <p v-if="hasPrefixMismatch" class="mt-1.5 text-xs text-destructive">
            {{ t('quickFulfill.prefixMismatch', { prefix: skuConfig.prefix }) }}
          </p>
        </div>

        <div class="overflow-hidden rounded-lg border">
          <div class="flex items-center justify-between border-b bg-muted/30 px-3 py-1.5 text-[11px] font-medium text-muted-foreground">
            <span>{{ t('quickFulfill.previewTitle') }}</span>
            <span>{{ previewMeta }}</span>
          </div>
          <pre
            v-if="previewText"
            class="max-h-40 overflow-y-auto whitespace-pre-wrap break-all bg-background p-2.5 font-mono text-xs leading-relaxed text-foreground"
          >{{ previewText }}</pre>
          <p v-else class="bg-background p-2.5 text-xs text-muted-foreground">
            {{ t('quickFulfill.previewEmpty') }}
          </p>
        </div>

        <div class="flex flex-col-reverse gap-2 pt-1 sm:flex-row sm:justify-end">
          <Button variant="outline" size="sm" class="w-full sm:w-auto" :disabled="submitting" @click="closeDialog">
            {{ t('quickFulfill.cancel') }}
          </Button>
          <Button size="sm" class="w-full sm:w-auto" :disabled="submitDisabled" @click="submit">
            <CheckCircle2 class="mr-1 h-3.5 w-3.5" />
            {{ submitting ? t('quickFulfill.submitting') : t('quickFulfill.submit') }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
