<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { AdminCardSecretBatch } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'

defineProps<{
  open: boolean
  batch: AdminCardSecretBatch | null
  skuLabel: string
  unitCost: string
  saving: boolean
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'update:unitCost', value: string): void
  (e: 'submit'): void
}>()

const { t } = useI18n()
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>{{ t('admin.cardSecrets.batchCostModalTitle') }}</DialogTitle>
      </DialogHeader>
      <div v-if="batch" class="space-y-4 text-xs">
        <p class="text-muted-foreground">{{ t('admin.cardSecrets.batchCostModalDesc') }}</p>
        <div class="rounded-lg border bg-muted/20 p-3 font-mono">
          #{{ batch.id }} · {{ batch.batch_no || '-' }} ({{ skuLabel }})
        </div>
        <div class="space-y-1.5">
          <label class="block text-xs font-medium text-foreground">{{ t('admin.cardSecrets.unitCostLabel') }}</label>
          <Input
            :model-value="unitCost"
            type="number"
            step="0.01"
            min="0"
            class="font-mono"
            :placeholder="t('admin.cardSecrets.unitCostPlaceholder')"
            @update:model-value="(v) => emit('update:unitCost', String(v ?? ''))"
          />
        </div>
        <div class="flex justify-end gap-2">
          <Button variant="outline" size="sm" @click="emit('update:open', false)">
            {{ t('admin.common.cancel') }}
          </Button>
          <Button size="sm" :disabled="saving" @click="emit('submit')">
            {{ t('admin.common.save') }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
