<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDebounceFn } from '@vueuse/core'
import { ShieldCheck } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminUser, AgentTier } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'

const props = defineProps<{
  open: boolean
  activeTiers: AgentTier[]
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'granted'): void
}>()

const { t } = useI18n()
const granting = ref(false)
const userCandidates = ref<AdminUser[]>([])
const selectedUser = ref<AdminUser | null>(null)
const form = reactive({
  targetInput: '',
  tierMode: '__auto__',
  ipText: '',
})

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    selectedUser.value = null
    userCandidates.value = []
    form.targetInput = ''
    form.tierMode = '__auto__'
    form.ipText = ''
  },
)

const searchUserCandidates = async (kw: string) => {
  const clean = kw.trim()
  if (!clean) {
    userCandidates.value = []
    return
  }
  try {
    const res = await adminAPI.getUsers({ page: 1, page_size: 8, keyword: clean })
    userCandidates.value = Array.isArray(res.data?.data) ? res.data.data : []
  } catch {
    userCandidates.value = []
  }
}

const debouncedSearch = useDebounceFn((kw: string) => searchUserCandidates(kw), 260)

const pickCandidate = (u: AdminUser) => {
  selectedUser.value = u
  form.targetInput = u.email
  userCandidates.value = []
}

const submit = async () => {
  const rawTarget = form.targetInput.trim()
  if (!selectedUser.value && !rawTarget) {
    notifyError(t('agentPricing.grantModal.userRequired'))
    return
  }
  const ipEntries = form.ipText
    .split(/[\r\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)

  const payload: {
    user_id?: number
    email?: string
    override_agent_tier_id?: number | null
    ip_whitelist?: string[]
  } = {
    override_agent_tier_id: form.tierMode === '__auto__' ? null : Number(form.tierMode) || null,
    ip_whitelist: ipEntries,
  }

  if (selectedUser.value && selectedUser.value.email === rawTarget) {
    payload.user_id = selectedUser.value.id
    payload.email = selectedUser.value.email
  } else if (/^\d+$/.test(rawTarget)) {
    payload.user_id = Number(rawTarget)
  } else {
    payload.email = rawTarget
  }

  granting.value = true
  try {
    await adminAPI.grantApiCredential(payload)
    notifySuccess(t('agentPricing.messages.agentGranted'))
    emit('update:open', false)
    emit('granted')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
  } finally {
    granting.value = false
  }
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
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
            v-model="form.targetInput"
            :placeholder="t('agentPricing.grantModal.targetUserPlaceholder')"
            @update:model-value="
              (v) => {
                const str = String(v ?? '')
                if (selectedUser && selectedUser.email !== str) {
                  selectedUser = null
                }
                debouncedSearch(str)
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
              @click="pickCandidate(u)"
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
          <Select v-model="form.tierMode">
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
            v-model="form.ipText"
            rows="3"
            class="font-mono text-xs"
            :placeholder="t('apiCredentials.ipWhitelist.placeholder')"
          />
          <p class="text-[11px] text-muted-foreground">
            {{ t('agentPricing.grantModal.ipWhitelistHint') }}
          </p>
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <Button variant="outline" @click="emit('update:open', false)">{{ t('admin.common.cancel') }}</Button>
          <Button :disabled="granting" @click="submit">
            {{ t('agentPricing.grantModal.submitBtn') }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
