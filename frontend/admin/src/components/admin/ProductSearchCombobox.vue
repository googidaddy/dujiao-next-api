<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDebounceFn } from '@vueuse/core'
import { Check, ChevronsUpDown, Globe, Layers, Loader2, Search, X } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminProduct, PooledProductBadge } from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { getLocalizedText } from '@/utils/format'

const props = withDefaults(
  defineProps<{
    modelValue: number | string | null
    autoSelectFirst?: boolean
    placeholder?: string
    disabled?: boolean
  }>(),
  {
    autoSelectFirst: false,
    placeholder: '',
    disabled: false,
  },
)

const emit = defineEmits<{
  'update:modelValue': [value: number]
  select: [product: AdminProduct]
}>()

const { t } = useI18n()

const open = ref(false)
const loading = ref(false)
const searchQuery = ref('')
const quickFilter = ref<'all' | 'pooled' | 'api_enabled'>('all')
const items = ref<AdminProduct[]>([])
const totalMatched = ref(0)
const selectedProductCache = ref<AdminProduct | null>(null)
const pooledCountMap = ref<Map<number, number>>(new Map())
const searchInputRef = ref<InstanceType<typeof Input> | null>(null)

const numericValue = computed(() => {
  const n = Number(props.modelValue)
  return Number.isFinite(n) && n > 0 ? n : 0
})

const selectedProduct = computed<AdminProduct | null>(() => {
  if (!numericValue.value) return null
  const inList = items.value.find((p) => p.id === numericValue.value)
  if (inList) return inList
  if (selectedProductCache.value?.id === numericValue.value) return selectedProductCache.value
  return null
})

const pooledCountOf = (productId: number) => pooledCountMap.value.get(productId) || 0

const displayedItems = computed(() => {
  if (quickFilter.value === 'pooled') {
    return items.value.filter((p) => pooledCountOf(p.id) > 0)
  }
  if (quickFilter.value === 'api_enabled') {
    return items.value.filter((p) => Boolean(p.upstream_enabled))
  }
  return items.value
})

const refreshBadges = async () => {
  try {
    const res = await adminAPI.getSupplyPoolProductBadges()
    const list: PooledProductBadge[] = res.data?.data?.items || []
    const next = new Map<number, number>()
    list.forEach((b) => {
      if (b.product_id > 0 && b.pooled_sku_count > 0) {
        next.set(b.product_id, b.pooled_sku_count)
      }
    })
    pooledCountMap.value = next
  } catch {
    // non-blocking badge enrichment
  }
}

const fetchRemoteProducts = async (keyword = '') => {
  loading.value = true
  try {
    const pageSize = quickFilter.value === 'all' ? 35 : 100
    const params: Record<string, unknown> = {
      page: 1,
      page_size: pageSize,
    }
    if (keyword.trim()) {
      params.search = keyword.trim()
    }
    const res = await adminAPI.getProducts(params)
    const list: AdminProduct[] = Array.isArray(res.data?.data) ? res.data.data : []
    items.value = list
    totalMatched.value = res.data?.pagination?.total ?? list.length

    if (!numericValue.value && props.autoSelectFirst && list.length > 0) {
      const preferred =
        list.find((p) => p.is_active && pooledCountOf(p.id) > 0) ||
        list.find((p) => p.is_active) ||
        list[0]
      if (preferred) {
        selectedProductCache.value = preferred
        emit('update:modelValue', preferred.id)
        emit('select', preferred)
      }
    } else if (numericValue.value) {
      const hit = list.find((p) => p.id === numericValue.value)
      if (hit) selectedProductCache.value = hit
    }
  } finally {
    loading.value = false
  }
}

const ensureSelectedLoaded = async (id: number) => {
  if (!id) return
  const hit = items.value.find((p) => p.id === id)
  if (hit) {
    selectedProductCache.value = hit
    return
  }
  if (selectedProductCache.value?.id === id) return
  try {
    const res = await adminAPI.getProduct(id)
    if (res.data?.data) {
      selectedProductCache.value = res.data.data
    }
  } catch {
    // ignore missing product
  }
}

const debouncedFetch = useDebounceFn((kw: string) => {
  fetchRemoteProducts(kw)
}, 280)

const onSearchInput = (val: string | number) => {
  const str = String(val ?? '')
  searchQuery.value = str
  debouncedFetch(str)
}

const clearSearch = () => {
  searchQuery.value = ''
  fetchRemoteProducts('')
}

const setQuickFilter = (mode: 'all' | 'pooled' | 'api_enabled') => {
  if (quickFilter.value === mode) return
  quickFilter.value = mode
  fetchRemoteProducts(searchQuery.value)
}

const chooseProduct = (prod: AdminProduct) => {
  selectedProductCache.value = prod
  emit('update:modelValue', prod.id)
  emit('select', prod)
  open.value = false
}

watch(
  () => numericValue.value,
  (id) => {
    if (id > 0) ensureSelectedLoaded(id)
  },
)

watch(open, async (isOpen) => {
  if (isOpen) {
    refreshBadges()
    await nextTick()
    const el = (searchInputRef.value as unknown as { $el?: HTMLElement })?.$el
    if (el instanceof HTMLInputElement) {
      el.focus()
    } else {
      el?.querySelector?.('input')?.focus()
    }
  }
})

defineExpose({
  refreshBadges,
  reload: () => fetchRemoteProducts(searchQuery.value),
})

onMounted(async () => {
  await refreshBadges()
  await fetchRemoteProducts('')
  if (numericValue.value > 0) {
    await ensureSelectedLoaded(numericValue.value)
  }
})
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <Button
        type="button"
        variant="outline"
        role="combobox"
        :aria-expanded="open"
        :disabled="disabled"
        class="w-full justify-between font-normal h-10 px-3 text-left"
      >
        <div v-if="selectedProduct" class="flex items-center gap-2 min-w-0 flex-1 pr-2">
          <span
            class="h-2 w-2 rounded-full shrink-0"
            :class="selectedProduct.is_active ? 'bg-emerald-500' : 'bg-zinc-400'"
          />
          <span class="font-mono text-xs text-muted-foreground shrink-0">#{{ selectedProduct.id }}</span>
          <span class="truncate font-medium">{{ getLocalizedText(selectedProduct.title) }}</span>
          <Badge
            v-if="pooledCountOf(selectedProduct.id) > 0"
            variant="secondary"
            class="shrink-0 text-[11px] px-1.5 py-0 h-5"
          >
            {{ t('supplyPool.combobox.pooledBadge', { count: pooledCountOf(selectedProduct.id) }) }}
          </Badge>
          <Badge
            v-if="selectedProduct.upstream_enabled"
            variant="default"
            class="shrink-0 text-[11px] px-1.5 py-0 h-5 bg-sky-600 hover:bg-sky-600 text-white"
          >
            {{ t('supplyPool.combobox.apiOpenBadge') }}
          </Badge>
        </div>
        <span v-else class="text-muted-foreground truncate">
          {{ placeholder || t('supplyPool.combobox.placeholder') }}
        </span>
        <ChevronsUpDown class="ml-1 h-4 w-4 shrink-0 opacity-50" />
      </Button>
    </PopoverTrigger>

    <PopoverContent class="w-[min(92vw,520px)] p-0" align="start">
      <div class="p-2.5 border-b space-y-2">
        <div class="relative flex items-center">
          <Search class="absolute left-2.5 h-4 w-4 text-muted-foreground pointer-events-none" />
          <Input
            ref="searchInputRef"
            :model-value="searchQuery"
            class="pl-8 pr-8 h-9 text-sm"
            :placeholder="t('supplyPool.combobox.searchPlaceholder')"
            @update:model-value="onSearchInput"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="absolute right-2.5 text-muted-foreground hover:text-foreground"
            @click="clearSearch"
          >
            <X class="h-3.5 w-3.5" />
          </button>
        </div>

        <div class="flex items-center justify-between gap-1.5 flex-wrap">
          <div class="flex items-center gap-1">
            <button
              type="button"
              class="px-2.5 py-1 rounded-md text-xs font-medium transition-colors"
              :class="
                quickFilter === 'all'
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/60 text-muted-foreground hover:bg-muted'
              "
              @click="setQuickFilter('all')"
            >
              {{ t('supplyPool.combobox.filterAll') }}
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-xs font-medium transition-colors"
              :class="
                quickFilter === 'pooled'
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/60 text-muted-foreground hover:bg-muted'
              "
              @click="setQuickFilter('pooled')"
            >
              <Layers class="h-3 w-3" />
              {{ t('supplyPool.combobox.filterPooled') }}
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2.5 py-1 rounded-md text-xs font-medium transition-colors"
              :class="
                quickFilter === 'api_enabled'
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/60 text-muted-foreground hover:bg-muted'
              "
              @click="setQuickFilter('api_enabled')"
            >
              <Globe class="h-3 w-3" />
              {{ t('supplyPool.combobox.filterApiOpen') }}
            </button>
          </div>
          <span class="text-[11px] text-muted-foreground">
            {{ t('supplyPool.combobox.matchedTotal', { count: quickFilter === 'all' ? totalMatched : displayedItems.length }) }}
          </span>
        </div>
      </div>

      <div class="max-h-[320px] overflow-y-auto p-1">
        <div v-if="loading" class="flex items-center justify-center gap-2 py-8 text-xs text-muted-foreground">
          <Loader2 class="h-4 w-4 animate-spin" />
          <span>{{ t('supplyPool.combobox.searching') }}</span>
        </div>
        <div v-else-if="displayedItems.length === 0" class="py-8 text-center text-xs text-muted-foreground">
          {{ t('supplyPool.combobox.empty') }}
        </div>
        <button
          v-for="prod in displayedItems"
          :key="prod.id"
          type="button"
          class="w-full flex items-center justify-between gap-2 rounded-md px-2.5 py-2 text-left text-sm transition-colors hover:bg-accent"
          :class="prod.id === numericValue ? 'bg-accent/70 font-medium' : ''"
          @click="chooseProduct(prod)"
        >
          <div class="flex items-center gap-2 min-w-0 flex-1">
            <Check
              class="h-4 w-4 shrink-0"
              :class="prod.id === numericValue ? 'opacity-100 text-primary' : 'opacity-0'"
            />
            <span
              class="h-2 w-2 rounded-full shrink-0"
              :class="prod.is_active ? 'bg-emerald-500' : 'bg-zinc-400'"
            />
            <span class="font-mono text-xs text-muted-foreground shrink-0">#{{ prod.id }}</span>
            <div class="min-w-0 flex-1">
              <div class="truncate">{{ getLocalizedText(prod.title) }}</div>
              <div class="text-[11px] text-muted-foreground truncate">
                {{ prod.slug }} · ¥{{ prod.price_amount }}
              </div>
            </div>
          </div>

          <div class="flex items-center gap-1 shrink-0">
            <Badge
              v-if="pooledCountOf(prod.id) > 0"
              variant="secondary"
              class="text-[10px] px-1.5 py-0 h-5"
            >
              {{ t('supplyPool.combobox.pooledBadge', { count: pooledCountOf(prod.id) }) }}
            </Badge>
            <Badge
              v-if="prod.upstream_enabled"
              variant="default"
              class="text-[10px] px-1.5 py-0 h-5 bg-sky-600 hover:bg-sky-600 text-white"
            >
              {{ t('supplyPool.combobox.apiOpenBadge') }}
            </Badge>
          </div>
        </button>
      </div>
    </PopoverContent>
  </Popover>
</template>
