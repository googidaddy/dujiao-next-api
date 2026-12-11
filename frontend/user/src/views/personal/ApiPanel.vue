<template>
  <div class="space-y-6 api-panel-enter">
    <div class="rounded-2xl border bg-card p-7 shadow-sm">
      <div>
        <div>
          <PanelHeading :title="t('personalCenter.apiPanel.title')" :description="t('personalCenter.apiPanel.subtitle')" :icon="Key">
            <template #actions>
              <div class="flex flex-wrap items-center gap-2">
                <a
                  v-if="eligibilityState.apiDocUrl"
                  :href="eligibilityState.apiDocUrl"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-flex items-center gap-1.5 rounded-full border border-border bg-secondary/70 px-3 py-1 text-xs font-semibold text-foreground transition-colors hover:bg-secondary"
                >
                  <ExternalLink class="h-3.5 w-3.5" />
                  <span>{{ t('personalCenter.apiPanel.viewApiDoc') }}</span>
                </a>
                <Badge variant="accent" size="sm">{{ t('personalCenter.tabs.api') }}</Badge>
              </div>
            </template>
          </PanelHeading>

          <Alert v-if="panelAlert" class="mb-5" :variant="pageAlertVariant(panelAlert.level)" :class="pageAlertToneClass(panelAlert.level)">
            <AlertDescription>{{ panelAlert.message }}</AlertDescription>
          </Alert>

          <!-- Loading -->
          <div v-if="loading" class="space-y-3">
            <div v-for="idx in 3" :key="idx" class="h-16 animate-pulse rounded-xl border bg-muted"></div>
          </div>

          <!-- No credential / null -->
          <div v-else-if="!credential" class="rounded-xl border border-dashed p-5 space-y-4">
            <p class="text-sm text-muted-foreground">
              {{ t('personalCenter.apiPanel.noCredential') }}
            </p>

            <!-- Threshold Not Met Card -->
            <div
              v-if="eligibility && !eligibilityState.canApply"
              class="rounded-2xl bg-secondary/60 p-4 space-y-3.5"
            >
              <div class="flex items-start gap-3">
                <div class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-warning/15 text-warning">
                  <Lock class="h-4 w-4" />
                </div>
                <div class="min-w-0 flex-1">
                  <h3 class="text-sm font-semibold text-foreground">
                    {{ t('personalCenter.apiPanel.thresholdTitle', { amount: eligibilityState.thresholdText }) }}
                  </h3>
                  <p class="mt-1 text-xs text-muted-foreground">
                    {{ t('personalCenter.apiPanel.thresholdDesc', { remaining: eligibilityState.remainingText }) }}
                  </p>
                </div>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                <div class="rounded-xl bg-card p-3 space-y-1.5">
                  <div class="flex items-center justify-between text-xs">
                    <span class="text-muted-foreground">{{ t('personalCenter.apiPanel.spentProgress') }}</span>
                    <span class="font-mono tabular-nums text-foreground">
                      {{ eligibilityState.spentText }} / {{ eligibilityState.thresholdText }}
                    </span>
                  </div>
                  <div class="h-1.5 w-full overflow-hidden rounded-full bg-foreground/10">
                    <div
                      class="h-full rounded-full bg-foreground transition-all duration-500"
                      :style="{ width: `${eligibilityState.spentPercent}%` }"
                    />
                  </div>
                </div>

                <div class="rounded-xl bg-card p-3 space-y-1.5">
                  <div class="flex items-center justify-between text-xs">
                    <span class="text-muted-foreground">{{ t('personalCenter.apiPanel.rechargeProgress') }}</span>
                    <span class="font-mono tabular-nums text-foreground">
                      {{ eligibilityState.rechargedText }} / {{ eligibilityState.thresholdText }}
                    </span>
                  </div>
                  <div class="h-1.5 w-full overflow-hidden rounded-full bg-foreground/10">
                    <div
                      class="h-full rounded-full bg-foreground transition-all duration-500"
                      :style="{ width: `${eligibilityState.rechargedPercent}%` }"
                    />
                  </div>
                </div>
              </div>

              <div class="pt-1">
                <Button as-child size="sm" class="font-bold">
                  <router-link to="/me/wallet">
                    <Wallet class="h-4 w-4 mr-1.5" />
                    {{ t('personalCenter.apiPanel.goRecharge') }}
                  </router-link>
                </Button>
              </div>
            </div>

            <Button v-else type="button" :disabled="submitting" class="font-bold" @click="handleApply">
              {{ submitting ? t('personalCenter.apiPanel.applying') : t('personalCenter.apiPanel.apply') }}
            </Button>
          </div>

          <!-- Legacy Pending review (if reached threshold, allow immediate self-activation) -->
          <div v-else-if="credential.status === 'pending_review'" class="rounded-xl border border-dashed p-5 space-y-4">
            <div class="flex items-start gap-3">
              <div class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-warning/15 text-warning">
                <AlertTriangle class="h-4 w-4" />
              </div>
              <div>
                <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiPanel.pendingTitle') }}</h3>
                <p class="mt-1 text-sm text-muted-foreground">{{ t('personalCenter.apiPanel.pendingDesc') }}</p>
              </div>
            </div>
            <Button
              v-if="eligibilityState.canApply"
              type="button"
              :disabled="submitting"
              class="font-bold"
              @click="handleApply"
            >
              {{ submitting ? t('personalCenter.apiPanel.applying') : t('personalCenter.apiPanel.apply') }}
            </Button>
          </div>

          <!-- Rejected -->
          <div v-else-if="credential.status === 'rejected'" class="rounded-xl border border-dashed p-5">
            <div class="flex items-start gap-3">
              <div class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-destructive/15 text-destructive">
                <XCircle class="h-4 w-4" />
              </div>
              <div>
                <h3 class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiPanel.rejectedTitle') }}</h3>
                <p v-if="credential.reject_reason" class="mt-1 text-sm text-muted-foreground">
                  {{ t('personalCenter.apiPanel.rejectReason', { reason: credential.reject_reason }) }}
                </p>
                <p
                  v-if="eligibility && !eligibilityState.canApply"
                  class="mt-2 text-xs text-muted-foreground"
                >
                  {{ t('personalCenter.apiPanel.thresholdTitle', { amount: eligibilityState.thresholdText }) }}
                </p>
                <Button
                  v-else
                  type="button"
                  :disabled="submitting"
                  class="mt-4 font-bold"
                  @click="handleApply"
                >
                  {{ submitting ? t('personalCenter.apiPanel.applying') : t('personalCenter.apiPanel.reapply') }}
                </Button>
              </div>
            </div>
          </div>

          <!-- Approved / Active -->
          <template v-else>
            <div class="space-y-4">
              <!-- Stealth Agent Workspace Entry Card (hidden when already inside /agent) -->
              <div
                v-if="!props.embeddedInAgent && credential.is_active"
                class="rounded-2xl border border-primary/25 bg-primary/5 p-4 sm:p-5 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"
              >
                <div class="min-w-0 space-y-1">
                  <div class="flex items-center gap-2">
                    <Sparkles class="h-4 w-4 text-primary shrink-0" />
                    <h3 class="text-sm font-bold text-foreground">
                      {{ t('personalCenter.apiPanel.workspaceBannerTitle') }}
                    </h3>
                  </div>
                  <p class="text-xs text-muted-foreground leading-relaxed">
                    {{ t('personalCenter.apiPanel.workspaceBannerDesc') }}
                  </p>
                </div>
                <div class="flex flex-wrap items-center gap-2 shrink-0">
                  <Button as-child size="sm" class="font-bold">
                    <router-link to="/agent">
                      <span>{{ t('personalCenter.apiPanel.workspaceOpenBtn') }}</span>
                      <ArrowUpRight class="h-3.5 w-3.5 ml-1" />
                    </router-link>
                  </Button>
                  <Button type="button" variant="outline" size="sm" @click="copyWorkspaceUrl">
                    {{ t('personalCenter.apiPanel.workspaceCopyUrlBtn') }}
                  </Button>
                </div>
              </div>

              <!-- First-time notice: secret never viewed -->
              <div
                v-if="!hasViewedSecret && !newSecret"
                class="rounded-2xl bg-secondary p-4"
              >
                <div class="flex items-start gap-3">
                  <div class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-info text-white">
                    <Info class="h-4 w-4" />
                  </div>
                  <div class="flex-1">
                    <h3 class="text-sm font-semibold text-info">{{ t('personalCenter.apiPanel.approvedNoticeTitle') }}</h3>
                    <p class="mt-1 text-xs text-info/80">
                      {{ t('personalCenter.apiPanel.approvedNoticeDesc') }}
                    </p>
                    <Button size="sm" class="mt-3" :disabled="submitting" @click="handleFirstGenerate">
                      {{ submitting ? t('personalCenter.apiPanel.regenerating') : t('personalCenter.apiPanel.generateSecret') }}
                    </Button>
                  </div>
                </div>
              </div>

              <!-- API Key -->
              <div class="rounded-2xl bg-secondary/60 p-4">
                <div class="text-xs text-muted-foreground">API Key</div>
                <div class="mt-2 flex flex-wrap items-center gap-2">
                  <span class="rounded-lg bg-card px-2.5 py-1 font-mono text-sm text-foreground break-all">
                    {{ credential.api_key || '-' }}
                  </span>
                  <Button type="button" variant="outline" size="sm" @click="copyToClipboard(credential.api_key || '')">
                    {{ t('personalCenter.apiPanel.copy') }}
                  </Button>
                </div>
              </div>

              <!-- API Secret -->
              <div class="rounded-2xl bg-secondary/60 p-4">
                <div class="text-xs text-muted-foreground">API Secret</div>
                <div class="mt-2 flex flex-wrap items-center gap-2">
                  <span class="rounded-lg bg-card px-2.5 py-1 font-mono text-sm text-foreground">
                    {{ maskedSecret }}
                  </span>
                  <Button type="button" variant="outline" size="sm" :disabled="submitting" @click="handleRegenerate">
                    {{ t('personalCenter.apiPanel.regenerate') }}
                  </Button>
                </div>
                <p class="mt-2 text-xs text-muted-foreground">
                  {{ t('personalCenter.apiPanel.secretHint') }}
                </p>
              </div>

              <!-- Newly generated secret (shown once) -->
              <div
                v-if="newSecret"
                class="rounded-2xl border border-success/25 bg-success/10 p-4 shadow-sm new-secret-burst"
              >
                <div class="flex items-start gap-3">
                  <div class="mt-0.5 flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-success text-white">
                    <Check class="h-4 w-4" />
                  </div>
                  <div class="flex-1">
                    <h3 class="text-sm font-semibold text-success">{{ t('personalCenter.apiPanel.newSecretTitle') }}</h3>
                    <p class="mt-1 text-xs text-success/80">
                      {{ t('personalCenter.apiPanel.newSecretWarning') }}
                    </p>
                    <div class="mt-3 flex flex-wrap items-center gap-2">
                      <span class="rounded-lg border border-success/30 bg-card px-2.5 py-1 font-mono text-sm text-foreground break-all">
                        {{ newSecret }}
                      </span>
                      <Button size="xs" variant="outline" @click="copyToClipboard(newSecret)">
                        {{ t('personalCenter.apiPanel.copySecret') }}
                      </Button>
                    </div>
                  </div>
                </div>
              </div>

              <!-- Server Outbound IP Whitelist -->
              <div
                class="rounded-2xl border-2 p-4 sm:p-5 space-y-3.5 transition-colors"
                :class="ipWhitelistItems.length === 0 ? 'border-warning/50 bg-warning/5' : 'border-border bg-secondary/60'"
              >
                <div class="flex flex-wrap items-start justify-between gap-2">
                  <div class="min-w-0 flex-1">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="text-sm font-semibold text-foreground">{{ t('personalCenter.apiPanel.ipWhitelistTitle') }}</span>
                      <Badge :variant="ipWhitelistItems.length === 0 ? 'secondary' : 'default'" size="sm">
                        {{
                          ipWhitelistItems.length === 0
                            ? t('personalCenter.apiPanel.ipWhitelistBadgeLocked')
                            : t('personalCenter.apiPanel.ipWhitelistBadgeBound', { count: ipWhitelistItems.length })
                        }}
                      </Badge>
                    </div>
                    <p class="mt-1 text-xs text-muted-foreground">
                      {{ t('personalCenter.apiPanel.ipWhitelistDesc') }}
                    </p>
                  </div>
                  <Button
                    v-if="canQuickAddCurrentIP"
                    type="button"
                    variant="outline"
                    size="sm"
                    :disabled="savingWhitelist"
                    @click="handleAddCurrentIP"
                  >
                    {{ t('personalCenter.apiPanel.ipWhitelistAddCurrent', { ip: credential.client_ip }) }}
                  </Button>
                </div>

                <div v-if="ipWhitelistItems.length > 0" class="flex flex-wrap gap-2">
                  <span
                    v-for="(ip, idx) in ipWhitelistItems"
                    :key="ip"
                    class="inline-flex items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 py-1 font-mono text-xs font-semibold text-foreground"
                  >
                    <span class="h-1.5 w-1.5 rounded-full bg-success" />
                    <span>{{ ip }}</span>
                    <button
                      type="button"
                      class="ml-0.5 text-muted-foreground transition-colors hover:text-destructive disabled:opacity-50"
                      :disabled="savingWhitelist"
                      :aria-label="t('personalCenter.apiPanel.ipWhitelistRemoveAria', { ip })"
                      @click="handleRemoveWhitelistIP(idx)"
                    >
                      ✕
                    </button>
                  </span>
                </div>
                <p v-else class="text-xs font-medium text-warning">
                  {{ t('personalCenter.apiPanel.ipWhitelistEmptyHint') }}
                </p>

                <div class="flex flex-wrap gap-2 pt-0.5">
                  <input
                    v-model="ipInput"
                    type="text"
                    autocomplete="off"
                    spellcheck="false"
                    :placeholder="t('personalCenter.apiPanel.ipWhitelistPlaceholder')"
                    class="min-w-[200px] flex-1 rounded-xl border border-border bg-card px-3 py-2 font-mono text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-2 focus:ring-ring"
                    @keyup.enter="handleAddWhitelistInput"
                  />
                  <Button
                    type="button"
                    size="sm"
                    class="font-bold"
                    :disabled="savingWhitelist || !ipInput.trim()"
                    @click="handleAddWhitelistInput"
                  >
                    {{ savingWhitelist ? t('personalCenter.apiPanel.ipWhitelistSaving') : t('personalCenter.apiPanel.ipWhitelistSave') }}
                  </Button>
                </div>
              </div>

              <!-- Enable / Disable toggle -->
              <div class="rounded-2xl bg-secondary/60 p-4">
                <div class="flex items-center justify-between">
                  <div>
                    <div class="text-sm font-medium text-foreground">{{ t('personalCenter.apiPanel.statusLabel') }}</div>
                    <div class="mt-1 text-xs text-muted-foreground">
                      {{ credential.is_active ? t('personalCenter.apiPanel.statusEnabled') : t('personalCenter.apiPanel.statusDisabled') }}
                    </div>
                  </div>
                  <Switch :model-value="credential.is_active" :disabled="submitting" @update:model-value="handleToggleStatus" />
                </div>
              </div>
            </div>
          </template>

          <!-- Confirm dialog -->
          <Teleport to="body">
            <Transition name="fade">
              <div
                v-if="showConfirm"
                class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 backdrop-blur-sm cursor-pointer"
                @click.self="showConfirm = false"
              >
                <div role="dialog" aria-modal="true" class="mx-4 w-full max-w-sm rounded-2xl border bg-card p-6 shadow-2xl">
                  <h3 class="text-base font-bold text-foreground">{{ t('personalCenter.apiPanel.regenerateTitle') }}</h3>
                  <p class="mt-2 text-sm text-muted-foreground">
                    {{ t('personalCenter.apiPanel.regenerateDesc') }}
                  </p>
                  <div class="mt-5 flex justify-end gap-3">
                    <Button type="button" variant="outline" class="font-semibold" @click="showConfirm = false">
                      {{ t('personalCenter.apiPanel.cancel') }}
                    </Button>
                    <Button type="button" variant="destructive" :disabled="submitting" class="font-bold" @click="confirmRegenerate">
                      {{ submitting ? t('personalCenter.apiPanel.regenerating') : t('personalCenter.apiPanel.regenerateConfirm') }}
                    </Button>
                  </div>
                </div>
              </div>
            </Transition>
          </Teleport>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiCredentialAPI } from '../../api'
import { pageAlertVariant, pageAlertToneClass, type PageAlert } from '../../utils/alerts'
import { resolveApiEligibilityState, type RawApplicantEligibility } from '../../utils/apiEligibility'
import { AlertTriangle, XCircle, Info, Check, Key, Lock, Wallet, ExternalLink, Sparkles, ArrowUpRight } from 'lucide-vue-next'
import PanelHeading from '../../components/shared/PanelHeading.vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'

const props = withDefaults(
  defineProps<{
    embeddedInAgent?: boolean
  }>(),
  {
    embeddedInAgent: false,
  },
)

const { t } = useI18n()

interface CredentialData {
  id: number
  api_key: string
  api_secret_masked?: string
  ip_whitelist?: string[]
  client_ip?: string
  status: string
  is_active: boolean
  reject_reason?: string
  created_at?: string
  updated_at?: string
}

const loading = ref(true)
const submitting = ref(false)
const savingWhitelist = ref(false)
const ipInput = ref('')
const credential = ref<CredentialData | null>(null)
const eligibility = ref<RawApplicantEligibility | null>(null)
const panelAlert = ref<PageAlert | null>(null)
const newSecret = ref('')
const showConfirm = ref(false)
const hasViewedSecret = ref(false)

const eligibilityState = computed(() =>
  resolveApiEligibilityState(eligibility.value, credential.value?.status ?? null),
)

const ipWhitelistItems = computed(() =>
  Array.isArray(credential.value?.ip_whitelist) ? credential.value!.ip_whitelist! : [],
)

const canQuickAddCurrentIP = computed(() => {
  const ip = credential.value?.client_ip?.trim()
  return Boolean(ip && !ipWhitelistItems.value.includes(ip))
})

const maskedSecret = computed(() => {
  if (credential.value?.api_secret_masked) {
    return credential.value.api_secret_masked
  }
  return '••••••••••••'
})

const secretViewedKey = 'api_secret_viewed'

const loadCredential = async () => {
  loading.value = true
  panelAlert.value = null
  try {
    const response = await apiCredentialAPI.getMy()
    const data = response.data.data
    eligibility.value = data?.eligibility || null
    // 后端返回 {status: "none"} 表示无凭证
    if (!data || data.status === 'none') {
      credential.value = null
    } else {
      // 将 api_secret_tail 映射为前端需要的 api_secret_masked 格式
      if (data.api_secret_tail) {
        data.api_secret_masked = '••••••••' + data.api_secret_tail
      }
      credential.value = data
      // 检查用户是否已生成过密钥
      hasViewedSecret.value = localStorage.getItem(secretViewedKey) === String(data.id)
    }
  } catch (err: any) {
    // 404 or no credential is normal
    credential.value = null
  } finally {
    loading.value = false
  }
}

const handleApply = async () => {
  submitting.value = true
  panelAlert.value = null
  try {
    const res = await apiCredentialAPI.apply()
    const applied = res.data?.data
    if (applied?.api_secret) {
      newSecret.value = applied.api_secret
    }
    if (applied?.id && applied?.api_secret) {
      localStorage.setItem(secretViewedKey, String(applied.id))
      hasViewedSecret.value = true
    }
    panelAlert.value = {
      level: 'success',
      message: t('personalCenter.apiPanel.applySuccess'),
    }
    await loadCredential()
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('personalCenter.apiPanel.applyFailed'),
    }
  } finally {
    submitting.value = false
  }
}

const handleFirstGenerate = async () => {
  submitting.value = true
  panelAlert.value = null
  try {
    const response = await apiCredentialAPI.regenerate()
    const data = response.data.data
    if (data?.api_secret) {
      newSecret.value = data.api_secret
    }
    if (credential.value) {
      localStorage.setItem(secretViewedKey, String(credential.value.id))
      hasViewedSecret.value = true
    }
    await loadCredential()
    panelAlert.value = {
      level: 'success',
      message: t('personalCenter.apiPanel.generateSuccess'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('personalCenter.apiPanel.regenerateFailed'),
    }
  } finally {
    submitting.value = false
  }
}

const handleRegenerate = () => {
  newSecret.value = ''
  showConfirm.value = true
}

const confirmRegenerate = async () => {
  submitting.value = true
  panelAlert.value = null
  try {
    const response = await apiCredentialAPI.regenerate()
    const data = response.data.data
    if (data?.api_secret) {
      newSecret.value = data.api_secret
    }
    if (credential.value) {
      localStorage.setItem(secretViewedKey, String(credential.value.id))
      hasViewedSecret.value = true
    }
    // Reload credential to get updated masked secret
    await loadCredential()
    panelAlert.value = {
      level: 'success',
      message: t('personalCenter.apiPanel.regenerateSuccess'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('personalCenter.apiPanel.regenerateFailed'),
    }
  } finally {
    submitting.value = false
    showConfirm.value = false
  }
}

const handleToggleStatus = async () => {
  if (!credential.value) return
  submitting.value = true
  panelAlert.value = null
  const newStatus = !credential.value.is_active
  try {
    await apiCredentialAPI.updateStatus({ is_active: newStatus })
    credential.value.is_active = newStatus
    panelAlert.value = {
      level: 'success',
      message: newStatus ? t('personalCenter.apiPanel.enabled') : t('personalCenter.apiPanel.disabled'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('personalCenter.apiPanel.toggleFailed'),
    }
  } finally {
    submitting.value = false
  }
}

const copyToClipboard = async (text: string) => {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    panelAlert.value = {
      level: 'success',
      message: t('personalCenter.apiPanel.copied'),
    }
  } catch {
    panelAlert.value = {
      level: 'error',
      message: t('personalCenter.apiPanel.copyFailed'),
    }
  }
}

const persistIPWhitelist = async (nextEntries: string[], clearInputOnSuccess = false) => {
  if (!credential.value) return
  savingWhitelist.value = true
  panelAlert.value = null
  try {
    const response = await apiCredentialAPI.updateIPWhitelist({ ip_whitelist: nextEntries })
    const saved = response.data?.data?.ip_whitelist
    credential.value.ip_whitelist = Array.isArray(saved) ? saved : nextEntries
    if (clearInputOnSuccess) {
      ipInput.value = ''
    }
    panelAlert.value = {
      level: 'success',
      message: t('personalCenter.apiPanel.ipWhitelistSaved'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('personalCenter.apiPanel.ipWhitelistSaveFailed'),
    }
  } finally {
    savingWhitelist.value = false
  }
}

const handleAddWhitelistInput = async () => {
  const raw = ipInput.value.trim()
  if (!raw) return
  const parts = raw
    .split(/[\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (parts.length === 0) return
  await persistIPWhitelist([...ipWhitelistItems.value, ...parts], true)
}

const handleAddCurrentIP = async () => {
  const ip = credential.value?.client_ip?.trim()
  if (!ip) return
  await persistIPWhitelist([...ipWhitelistItems.value, ip], false)
}

const handleRemoveWhitelistIP = async (idx: number) => {
  const next = ipWhitelistItems.value.filter((_, i) => i !== idx)
  await persistIPWhitelist(next, false)
}

const copyWorkspaceUrl = async () => {
  const url = `${window.location.origin}/agent`
  try {
    await navigator.clipboard.writeText(url)
    panelAlert.value = {
      level: 'success',
      message: t('personalCenter.apiPanel.workspaceUrlCopied'),
    }
  } catch {
    panelAlert.value = {
      level: 'error',
      message: t('personalCenter.apiPanel.copyFailed'),
    }
  }
}

onMounted(() => {
  loadCredential()
})
</script>

<style scoped>
.api-panel-enter {
  animation: api-panel-enter 0.45s ease both;
}

.new-secret-burst {
  animation: new-secret-burst 0.45s ease both;
}

@keyframes api-panel-enter {
  from {
    opacity: 0;
    transform: translateY(10px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

@keyframes new-secret-burst {
  0% {
    opacity: 0;
    transform: translateY(8px) scale(0.98);
  }
  100% {
    opacity: 1;
    transform: translateY(0) scale(1);
  }
}

.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.2s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
