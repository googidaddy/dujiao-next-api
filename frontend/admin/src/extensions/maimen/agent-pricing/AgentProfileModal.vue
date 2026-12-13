<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ExternalLink } from 'lucide-vue-next'
import { adminAPI, type AgentOperationDetail } from '@/api/admin'
import TableSkeleton from '@/components/TableSkeleton.vue'
import { Badge } from '@/components/ui/badge'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { adminUrl } from '@/utils/adminBase'
import { getLocalizedText } from '@/utils/format'
import { notifyError } from '@/utils/notify'
import { orderStatusClass, orderStatusLabel } from '@/utils/status'

const props = defineProps<{
  open: boolean
  credentialId: number | null
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
}>()

const { t } = useI18n()
const loading = ref(false)
const detail = ref<AgentOperationDetail | null>(null)

watch(
  () => [props.open, props.credentialId] as const,
  async ([isOpen, credId]) => {
    if (!isOpen || !credId || credId <= 0) return
    loading.value = true
    detail.value = null
    try {
      const res = await adminAPI.getAgentOperationDetail(credId)
      detail.value = res.data?.data || null
    } catch (err: any) {
      notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
      emit('update:open', false)
    } finally {
      loading.value = false
    }
  },
  { immediate: true },
)

const trendMaxGmv = computed(() => {
  const pts = detail.value?.trend_14d || []
  let max = 0
  for (const pt of pts) {
    const v = Number(pt.net_gmv) || 0
    if (v > max) max = v
  }
  return max > 0 ? max : 1
})

const agentOrdersLink = (userId: number) => adminUrl(`/orders?source_type=agent_api&user_id=${userId}`)
const orderDetailLink = (orderId: number) => adminUrl(`/orders?order_id=${orderId}`)

const formatProductSpecLabel = (
  titleMap?: Record<string, string>,
  specMap?: Record<string, string>,
  fallbackCode?: string,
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
  if (title) return title
  if (spec) return spec
  return fallbackCode || '-'
}

const callbackDotClass = (status?: string) => {
  if (status === 'sent' || status === 'success') return 'bg-emerald-500'
  if (status === 'failed') return 'bg-red-500'
  return 'bg-amber-500'
}

const callbackStatusText = (status?: string) => {
  if (status === 'sent' || status === 'success') return t('agentPricing.ops.callbackSent')
  if (status === 'failed') return t('agentPricing.ops.callbackFailed')
  return t('agentPricing.ops.callbackPending')
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-3xl">
      <DialogHeader>
        <DialogTitle class="flex items-center justify-between gap-2 pr-6">
          <span>{{ t('agentPricing.ops.drawerTitle') }}</span>
          <a
            v-if="detail?.agent"
            :href="agentOrdersLink(detail.agent.user_id)"
            class="text-xs font-normal text-primary hover:underline inline-flex items-center gap-1"
          >
            {{ t('agentPricing.ops.drawerViewAllOrders') }}
          </a>
        </DialogTitle>
      </DialogHeader>

      <TableSkeleton v-if="loading" :rows="5" :columns="4" />
      <div v-else-if="detail" class="space-y-5 py-1 text-xs">
        <div class="rounded-lg border bg-muted/20 p-3 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div class="space-y-0.5">
            <div class="text-sm font-semibold text-foreground flex items-center gap-2">
              <span>{{ detail.agent.display_name || detail.agent.email }}</span>
              <Badge variant="secondary" class="text-[11px]">
                {{
                  detail.agent.effective_tier_id > 0
                    ? getLocalizedText(detail.agent.effective_tier_name)
                    : '-'
                }}
              </Badge>
            </div>
            <div class="text-muted-foreground font-mono">
              UID #{{ detail.agent.user_id }} · {{ detail.agent.email }} · {{ detail.agent.api_key }}
            </div>
          </div>
          <div class="text-right font-mono text-muted-foreground">
            {{
              t('agentPricing.ops.drawerAllTimeHint', {
                amount: detail.agent.all_time_net_gmv,
                count: detail.agent.all_time_orders,
              })
            }}
          </div>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
          <div class="rounded-lg border p-2.5 space-y-1">
            <div class="text-muted-foreground">{{ t('agentPricing.ops.drawer30dGmv') }}</div>
            <div class="text-base font-bold font-mono">¥{{ detail.net_gmv_30d }}</div>
          </div>
          <div class="rounded-lg border p-2.5 space-y-1">
            <div class="text-muted-foreground">{{ t('agentPricing.ops.drawer30dProfit') }}</div>
            <div class="text-base font-bold font-mono text-emerald-600 dark:text-emerald-400">
              +¥{{ detail.net_profit_30d }}
            </div>
          </div>
          <div class="rounded-lg border p-2.5 space-y-1">
            <div class="text-muted-foreground">{{ t('agentPricing.ops.drawer30dOrders') }}</div>
            <div class="text-base font-bold font-mono">{{ detail.orders_30d }}</div>
          </div>
          <div class="rounded-lg border p-2.5 space-y-1">
            <div class="text-muted-foreground">{{ t('agentPricing.ops.drawerWallet') }}</div>
            <div
              class="text-base font-bold font-mono"
              :class="detail.agent.is_low_balance ? 'text-amber-600 dark:text-amber-400' : ''"
            >
              ¥{{ detail.agent.wallet_balance }}
            </div>
          </div>
        </div>

        <div class="rounded-lg border p-3 space-y-2.5">
          <div class="font-semibold text-foreground">{{ t('agentPricing.ops.drawerTrendTitle') }}</div>
          <div class="flex items-end gap-1.5 h-28 pt-2">
            <div
              v-for="pt in detail.trend_14d"
              :key="pt.date"
              class="flex-1 min-w-0 flex flex-col items-center justify-end h-full gap-1 group"
              :title="`${pt.date}: ¥${pt.net_gmv} (${pt.orders})`"
            >
              <div class="w-full flex-1 flex items-end justify-center">
                <div
                  class="w-full max-w-[22px] rounded-t transition-all"
                  :class="Number(pt.net_gmv) > 0 ? 'bg-sky-500 group-hover:bg-sky-400' : 'bg-muted'"
                  :style="{
                    height:
                      Number(pt.net_gmv) > 0
                        ? `${Math.max(10, Math.round((Number(pt.net_gmv) / trendMaxGmv) * 100))}%`
                        : '4px',
                  }"
                />
              </div>
              <span class="font-mono text-[9px] text-muted-foreground truncate">{{ pt.date.slice(5) }}</span>
            </div>
          </div>
        </div>

        <div class="rounded-lg border overflow-hidden">
          <div class="px-3 py-2 border-b bg-muted/30 font-semibold text-foreground">
            {{ t('agentPricing.ops.drawerSkuTitle') }}
          </div>
          <div v-if="!detail.sku_breakdown?.length" class="py-6 text-center text-muted-foreground">
            {{ t('agentPricing.ops.drawerSkuEmpty') }}
          </div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-xs">
              <thead class="border-b bg-muted/20 text-left text-muted-foreground">
                <tr>
                  <th class="p-2.5">{{ t('agentPricing.ops.drawerColSku') }}</th>
                  <th class="p-2.5">{{ t('agentPricing.ops.drawerColUnits') }}</th>
                  <th class="p-2.5">{{ t('agentPricing.ops.drawerColAvgPrice') }}</th>
                  <th class="p-2.5 text-right">{{ t('agentPricing.ops.drawerColGmvProfit') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y">
                <tr v-for="sb in detail.sku_breakdown" :key="sb.sku_id">
                  <td class="p-2.5 font-medium">
                    {{ formatProductSpecLabel(sb.product_title, sb.spec_values, sb.sku_code) }}
                  </td>
                  <td class="p-2.5 font-mono text-muted-foreground">
                    {{ t('agentPricing.ops.topSkusUnits', { count: sb.units, total: sb.orders }) }}
                  </td>
                  <td class="p-2.5 font-mono">¥{{ sb.avg_unit_price }}</td>
                  <td class="p-2.5 text-right font-mono">
                    <span class="font-semibold">¥{{ sb.net_gmv }}</span>
                    <span class="text-emerald-600 dark:text-emerald-400 ml-1.5">+¥{{ sb.net_profit }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <div class="rounded-lg border overflow-hidden">
          <div class="px-3 py-2 border-b bg-muted/30 font-semibold text-foreground">
            {{ t('agentPricing.ops.drawerRecentTitle') }}
          </div>
          <div v-if="!detail.recent_orders?.length" class="py-6 text-center text-muted-foreground">
            {{ t('agentPricing.ops.drawerRecentEmpty') }}
          </div>
          <div v-else class="divide-y">
            <div
              v-for="ro in detail.recent_orders"
              :key="ro.order_id"
              class="px-3 py-2 flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between hover:bg-muted/20"
            >
              <div class="min-w-0 space-y-0.5">
                <div class="flex items-center gap-2">
                  <a
                    :href="orderDetailLink(ro.order_id)"
                    class="font-mono font-semibold text-primary hover:underline inline-flex items-center gap-0.5"
                  >
                    {{ ro.order_no }}
                    <ExternalLink class="h-3 w-3" />
                  </a>
                  <span
                    class="inline-flex items-center rounded border px-1.5 py-0 text-[10px]"
                    :class="orderStatusClass(ro.status)"
                  >
                    {{ orderStatusLabel(t, ro.status) }}
                  </span>
                </div>
                <div class="text-muted-foreground truncate">
                  {{ formatProductSpecLabel(ro.product_title, ro.spec_values) }} ×{{ ro.quantity }}
                  <template v-if="ro.downstream_order_no">
                    · <span class="font-mono">{{ ro.downstream_order_no }}</span>
                  </template>
                </div>
              </div>
              <div class="flex items-center gap-3 shrink-0 font-mono">
                <span class="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
                  <span class="h-2 w-2 rounded-full" :class="callbackDotClass(ro.callback_status)" />
                  {{ callbackStatusText(ro.callback_status) }}
                </span>
                <span class="font-semibold text-foreground">¥{{ ro.net_amount }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
