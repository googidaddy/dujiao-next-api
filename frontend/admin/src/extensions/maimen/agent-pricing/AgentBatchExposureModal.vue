<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDebounceFn } from '@vueuse/core'
import { Search } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminProduct, PooledProductBadge } from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'changed'): void
}>()

const { t } = useI18n()
const loading = ref(false)
const saving = ref(false)
const keyword = ref('')
const filter = ref<'all' | 'open' | 'closed'>('all')
const products = ref<AdminProduct[]>([])
const selectedIds = ref<number[]>([])
const badgesMap = ref<Map<number, number>>(new Map())

const filteredProducts = computed(() => {
  if (filter.value === 'open') return products.value.filter((p) => Boolean(p.upstream_enabled))
  if (filter.value === 'closed') return products.value.filter((p) => !p.upstream_enabled)
  return products.value
})

const fetchCatalog = async (kw = '') => {
  loading.value = true
  try {
    const badgePromise = adminAPI.getSupplyPoolProductBadges()
    const allProds: AdminProduct[] = []
    let page = 1
    let totalPage = 1
    do {
      const prodRes = await adminAPI.getProducts({ page, page_size: 200, search: kw.trim() || undefined })
      const list = Array.isArray(prodRes.data?.data) ? prodRes.data.data : []
      allProds.push(...list)
      totalPage = Number(prodRes.data?.pagination?.total_page || 1)
      page += 1
    } while (page <= totalPage && page <= 10)
    const badgeRes = await badgePromise
    products.value = allProds
    const badgeList: PooledProductBadge[] = badgeRes.data?.data?.items || []
    const m = new Map<number, number>()
    badgeList.forEach((b) => m.set(b.product_id, b.pooled_sku_count))
    badgesMap.value = m
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
  } finally {
    loading.value = false
  }
}

const debouncedSearch = useDebounceFn((kw: string) => fetchCatalog(kw), 280)

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    selectedIds.value = []
    keyword.value = ''
    filter.value = 'all'
    fetchCatalog('')
  },
)

const toggleItem = (id: number, checked: boolean) => {
  if (checked) {
    if (!selectedIds.value.includes(id)) selectedIds.value = [...selectedIds.value, id]
  } else {
    selectedIds.value = selectedIds.value.filter((x) => x !== id)
  }
}

const toggleSelectAll = (checked: boolean) => {
  selectedIds.value = checked ? filteredProducts.value.map((p) => p.id) : []
}

const executeExposure = async (enabled: boolean) => {
  if (selectedIds.value.length === 0) return
  saving.value = true
  try {
    await adminAPI.batchSetProductsAgentExposure({
      product_ids: selectedIds.value,
      upstream_enabled: enabled,
    })
    notifySuccess(t('agentPricing.messages.batchExposureSaved', { count: selectedIds.value.length }))
    selectedIds.value = []
    await fetchCatalog(keyword.value)
    emit('changed')
  } catch (err: any) {
    notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-3xl">
      <DialogHeader>
        <DialogTitle>{{ t('agentPricing.batchModal.title') }}</DialogTitle>
      </DialogHeader>

      <div class="space-y-4 py-2">
        <p class="text-xs text-muted-foreground">{{ t('agentPricing.batchModal.desc') }}</p>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="relative flex-1 min-w-[220px]">
            <Search class="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
            <Input
              :model-value="keyword"
              class="pl-8 h-9 text-sm"
              :placeholder="t('supplyPool.combobox.searchPlaceholder')"
              @update:model-value="
                (v) => {
                  keyword = String(v ?? '')
                  debouncedSearch(keyword)
                }
              "
            />
          </div>
          <div class="flex items-center gap-1">
            <Button size="sm" :variant="filter === 'all' ? 'default' : 'outline'" @click="filter = 'all'">
              {{ t('supplyPool.combobox.filterAll') }}
            </Button>
            <Button size="sm" :variant="filter === 'open' ? 'default' : 'outline'" @click="filter = 'open'">
              {{ t('agentPricing.batchModal.filterOpen') }}
            </Button>
            <Button size="sm" :variant="filter === 'closed' ? 'default' : 'outline'" @click="filter = 'closed'">
              {{ t('agentPricing.batchModal.filterClosed') }}
            </Button>
          </div>
        </div>

        <div class="border rounded-lg max-h-[360px] overflow-y-auto">
          <table class="w-full text-xs">
            <thead class="bg-muted/40 border-b sticky top-0">
              <tr>
                <th class="p-2.5 w-10 text-left">
                  <Checkbox
                    :model-value="
                      filteredProducts.length > 0 &&
                      filteredProducts.every((p) => selectedIds.includes(p.id))
                    "
                    @update:model-value="(v) => toggleSelectAll(v === true)"
                  />
                </th>
                <th class="p-2.5 text-left">{{ t('agentPricing.batchModal.colProduct') }}</th>
                <th class="p-2.5 text-left">{{ t('agentPricing.batchModal.colRetailPrice') }}</th>
                <th class="p-2.5 text-right">{{ t('agentPricing.batchModal.colStatus') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y">
              <tr v-if="loading">
                <td colspan="4" class="p-6 text-center text-muted-foreground">
                  {{ t('supplyPool.combobox.searching') }}
                </td>
              </tr>
              <tr v-else-if="filteredProducts.length === 0">
                <td colspan="4" class="p-6 text-center text-muted-foreground">
                  {{ t('supplyPool.combobox.empty') }}
                </td>
              </tr>
              <tr
                v-for="prod in filteredProducts"
                :key="prod.id"
                class="hover:bg-muted/20 cursor-pointer"
                @click="toggleItem(prod.id, !selectedIds.includes(prod.id))"
              >
                <td class="p-2.5" @click.stop>
                  <Checkbox
                    :model-value="selectedIds.includes(prod.id)"
                    @update:model-value="(v) => toggleItem(prod.id, v === true)"
                  />
                </td>
                <td class="p-2.5">
                  <div class="font-medium flex items-center gap-1.5">
                    <span class="font-mono text-muted-foreground">#{{ prod.id }}</span>
                    <span>{{ getLocalizedText(prod.title) }}</span>
                    <Badge
                      v-if="(badgesMap.get(prod.id) || 0) > 0"
                      variant="secondary"
                      class="text-[10px] px-1.5 py-0"
                    >
                      {{ t('supplyPool.combobox.pooledBadge', { count: badgesMap.get(prod.id) }) }}
                    </Badge>
                  </div>
                </td>
                <td class="p-2.5 font-mono">¥{{ prod.price_amount }}</td>
                <td class="p-2.5 text-right">
                  <Badge
                    v-if="prod.upstream_enabled"
                    variant="default"
                    class="bg-sky-600 hover:bg-sky-600 text-white text-[10px]"
                  >
                    {{ t('supplyPool.combobox.apiOpenBadge') }}
                  </Badge>
                  <Badge v-else variant="outline" class="text-[10px]">
                    {{ t('agentPricing.batchModal.statusClosed') }}
                  </Badge>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
          <span class="text-xs text-muted-foreground">
            {{ t('agentPricing.batchModal.selectedCount', { count: selectedIds.length }) }}
          </span>
          <div class="flex items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              :disabled="selectedIds.length === 0 || saving"
              @click="executeExposure(false)"
            >
              {{ t('agentPricing.batchModal.disableSelected') }}
            </Button>
            <Button
              variant="default"
              size="sm"
              :disabled="selectedIds.length === 0 || saving"
              @click="executeExposure(true)"
            >
              {{ t('agentPricing.batchModal.enableSelected') }}
            </Button>
          </div>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
