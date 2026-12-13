<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI, type AgentOpsLedgerRow } from '@/api/admin'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'
import { notifyError, notifySuccess } from '@/utils/notify'

const props = defineProps<{
  open: boolean
  credential: AgentOpsLedgerRow | null
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'saved', ipWhitelist: string[]): void
}>()

const { t } = useI18n()
const saving = ref(false)
const ipText = ref('')

watch(
  () => [props.open, props.credential] as const,
  ([isOpen, cred]) => {
    if (!isOpen || !cred) return
    ipText.value = Array.isArray(cred.ip_whitelist) ? cred.ip_whitelist.join('\n') : ''
  },
  { immediate: true },
)

const submit = async () => {
  if (!props.credential) return
  saving.value = true
  try {
    const entries = ipText.value
      .split(/[\r\n,;]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await adminAPI.updateApiCredentialIPWhitelist(props.credential.id, {
      ip_whitelist: entries,
    })
    const saved = Array.isArray(res.data?.data?.ip_whitelist) ? res.data.data.ip_whitelist : entries
    notifySuccess(t('apiCredentials.ipWhitelist.saved'))
    emit('saved', saved)
    emit('update:open', false)
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-md">
      <DialogHeader>
        <DialogTitle>{{ t('apiCredentials.columns.ipWhitelist') }}</DialogTitle>
      </DialogHeader>
      <div v-if="credential" class="space-y-3 text-xs">
        <div class="text-muted-foreground">
          {{ credential.email || `#${credential.user_id}` }}
        </div>
        <Textarea
          v-model="ipText"
          rows="4"
          class="font-mono text-xs"
          :placeholder="t('apiCredentials.ipWhitelist.placeholder')"
        />
        <div class="flex justify-end gap-2">
          <Button variant="outline" size="sm" @click="emit('update:open', false)">{{ t('admin.common.cancel') }}</Button>
          <Button size="sm" :disabled="saving" @click="submit">
            {{ t('apiCredentials.ipWhitelist.save') }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
