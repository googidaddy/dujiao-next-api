<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { CardBatchCostRecord } from '@/api/admin'

defineProps<{
  costInfo: CardBatchCostRecord | null
}>()

const emit = defineEmits<{
  (e: 'edit'): void
}>()

const { t } = useI18n()
</script>

<template>
  <span
    v-if="costInfo?.cost_confirmed"
    class="rounded-full border border-sky-200 bg-sky-50 px-2 py-1 font-mono text-sky-700"
  >
    {{ t('admin.cardSecrets.batchCostSetBadge', { cost: costInfo.unit_cost }) }}
  </span>
  <span
    v-else
    class="rounded-full border border-dashed border-amber-300 bg-amber-50/70 px-2 py-1 text-amber-700"
  >
    {{ t('admin.cardSecrets.batchCostUnsetBadge') }}
  </span>
  <span
    role="button"
    tabindex="0"
    class="rounded-full border border-primary/30 bg-primary/5 px-2.5 py-1 text-primary hover:bg-primary/10 font-medium"
    @click.stop="emit('edit')"
    @keydown.enter.stop="emit('edit')"
  >
    {{ t('admin.cardSecrets.batchCostEditBtn') }}
  </span>
</template>
