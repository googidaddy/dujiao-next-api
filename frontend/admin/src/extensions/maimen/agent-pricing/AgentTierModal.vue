<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AgentTier } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { notifyError, notifySuccess } from '@/utils/notify'

const props = defineProps<{
  open: boolean
  editingTier: AgentTier | null
  nextSortOrder: number
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'saved'): void
}>()

const { t } = useI18n()
const saving = ref(false)
const form = reactive({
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

watch(
  () => [props.open, props.editingTier] as const,
  ([isOpen, tier]) => {
    if (!isOpen) return
    if (tier) {
      form.name_zh_cn = tier.name?.['zh-CN'] || ''
      form.name_zh_tw = tier.name?.['zh-TW'] || tier.name?.['zh-CN'] || ''
      form.name_en_us = tier.name?.['en-US'] || tier.name?.['zh-CN'] || ''
      form.slug = tier.slug
      form.sort_order = tier.sort_order
      form.spend_threshold = Number(tier.spend_threshold || 0)
      form.recharge_threshold = Number(tier.recharge_threshold || 0)
      form.default_discount_rate = Number(tier.default_discount_rate || 100)
      form.is_active = tier.is_active
    } else {
      form.name_zh_cn = ''
      form.name_zh_tw = ''
      form.name_en_us = ''
      form.slug = ''
      form.sort_order = props.nextSortOrder
      form.spend_threshold = 10000
      form.recharge_threshold = 10000
      form.default_discount_rate = 100
      form.is_active = true
    }
  },
  { immediate: true },
)

const submit = async () => {
  const zhCN = form.name_zh_cn.trim()
  const slug = form.slug.trim()
  if (!zhCN || !slug) {
    notifyError(t('agentPricing.messages.tierRequired'))
    return
  }
  saving.value = true
  try {
    const payload = {
      name: {
        'zh-CN': zhCN,
        'zh-TW': form.name_zh_tw.trim() || zhCN,
        'en-US': form.name_en_us.trim() || zhCN,
      },
      slug,
      sort_order: Number(form.sort_order) || 10,
      spend_threshold: Math.max(0, Number(form.spend_threshold) || 0),
      recharge_threshold: Math.max(0, Number(form.recharge_threshold) || 0),
      default_discount_rate: Math.min(100, Math.max(1, Number(form.default_discount_rate) || 100)),
      is_active: form.is_active,
    }
    if (props.editingTier && props.editingTier.id > 0) {
      await adminAPI.updateAgentTier(props.editingTier.id, payload)
    } else {
      await adminAPI.createAgentTier(payload)
    }
    notifySuccess(t('agentPricing.messages.tierSaved'))
    emit('update:open', false)
    emit('saved')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-lg">
      <DialogHeader>
        <DialogTitle>
          {{
            editingTier && editingTier.id > 0
              ? t('agentPricing.tierModal.editTitle')
              : t('agentPricing.tierModal.createTitle')
          }}
        </DialogTitle>
      </DialogHeader>

      <div class="space-y-4 py-2">
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.nameZhCN') }} *</Label>
            <Input v-model="form.name_zh_cn" placeholder="进阶 (满1万)" />
          </div>
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.nameZhTW') }}</Label>
            <Input v-model="form.name_zh_tw" placeholder="進階 (滿1萬)" />
          </div>
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.nameEnUS') }}</Label>
            <Input v-model="form.name_en_us" placeholder="Advanced (10k+)" />
          </div>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.slug') }} *</Label>
            <Input v-model="form.slug" placeholder="agent-tier-10k" class="font-mono" />
          </div>
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.sortOrder') }}</Label>
            <Input v-model.number="form.sort_order" type="number" class="font-mono" />
            <p class="text-[11px] text-muted-foreground">{{ t('agentPricing.tierModal.sortHint') }}</p>
          </div>
        </div>

        <div class="grid grid-cols-2 gap-3">
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.spendThreshold') }}</Label>
            <Input v-model.number="form.spend_threshold" type="number" min="0" step="100" class="font-mono" />
          </div>
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.rechargeThreshold') }}</Label>
            <Input v-model.number="form.recharge_threshold" type="number" min="0" step="100" class="font-mono" />
          </div>
        </div>

        <div class="grid grid-cols-2 gap-3 items-center">
          <div class="space-y-1.5">
            <Label class="text-xs">{{ t('agentPricing.tierModal.defaultDiscountRate') }}</Label>
            <Input
              v-model.number="form.default_discount_rate"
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
            <Switch :model-value="form.is_active" @update:model-value="(v) => (form.is_active = v === true)" />
          </div>
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <Button variant="outline" @click="emit('update:open', false)">{{ t('admin.common.cancel') }}</Button>
          <Button :disabled="saving" @click="submit">{{ t('admin.common.save') }}</Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
