<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { PackageCheck } from 'lucide-vue-next'
import { adminAPI, type AgentOpsPendingManualSignal } from '@/api/admin'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'

const props = defineProps<{
  open: boolean
  order: AgentOpsPendingManualSignal | null
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'delivered'): void
}>()

const { t } = useI18n()
const submitting = ref(false)
const form = reactive({
  unit_cost: '',
  payload: '',
})

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    form.unit_cost = ''
    form.payload = ''
  },
)

const lineCount = computed(() =>
  form.payload
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter(Boolean).length,
)

const formatProductSpecLabel = (
  titleMap?: Record<string, string>,
  specMap?: Record<string, string>,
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
  return title || spec || '-'
}

const submit = async () => {
  if (!props.order) return
  if (lineCount.value === 0) {
    notifyError(t('agentPricing.messages.mtoPayloadRequired'))
    return
  }
  const unitCost = Math.max(0, Number(form.unit_cost) || 0)
  submitting.value = true
  try {
    await adminAPI.deliverMTOOrder(props.order.order_id, {
      payload: form.payload.trim(),
      unit_cost: unitCost,
    })
    notifySuccess(t('agentPricing.messages.mtoDelivered'))
    emit('update:open', false)
    emit('delivered')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-lg">
      <DialogHeader>
        <DialogTitle>{{ t('agentPricing.ops.mtoModalTitle') }}</DialogTitle>
      </DialogHeader>
      <div v-if="order" class="space-y-4 text-xs">
        <p class="text-muted-foreground">{{ t('agentPricing.ops.mtoModalDesc') }}</p>
        <div class="rounded-lg border bg-muted/20 p-3 space-y-1 font-mono">
          <div class="font-semibold text-foreground">
            {{
              t('agentPricing.ops.mtoOrderMeta', {
                orderNo: order.order_no,
                qty: order.quantity ?? 1,
                amount: order.amount,
              })
            }}
          </div>
          <div class="text-muted-foreground">
            {{ formatProductSpecLabel(order.product_title, order.spec_values) }} ·
            {{ order.agent_email }}
          </div>
        </div>
        <div class="space-y-1.5">
          <Label class="text-xs">{{ t('agentPricing.ops.mtoUnitCostLabel') }}</Label>
          <Input
            v-model="form.unit_cost"
            type="number"
            step="0.01"
            min="0"
            class="font-mono"
            placeholder="0.00"
          />
          <p class="text-[11px] text-muted-foreground">{{ t('agentPricing.ops.mtoUnitCostHint') }}</p>
        </div>
        <div class="space-y-1.5">
          <Label class="text-xs">
            {{
              t('agentPricing.ops.mtoPayloadLabel', {
                current: lineCount,
                expected: order.quantity ?? 1,
              })
            }}
          </Label>
          <Textarea
            v-model="form.payload"
            rows="8"
            class="font-mono text-xs"
            :placeholder="t('agentPricing.ops.mtoPayloadPlaceholder')"
          />
        </div>
        <div class="flex justify-end gap-2 pt-1">
          <Button variant="outline" size="sm" @click="emit('update:open', false)">
            {{ t('admin.common.cancel') }}
          </Button>
          <Button size="sm" :disabled="submitting" @click="submit">
            <PackageCheck class="h-3.5 w-3.5 mr-1" />
            {{ t('agentPricing.ops.mtoSubmitBtn') }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
