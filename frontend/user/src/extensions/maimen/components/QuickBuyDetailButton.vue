<template>
  <button
    type="button"
    class="inline-flex shrink-0 cursor-pointer items-center gap-0.5 whitespace-nowrap rounded-full border border-rose-200/90 bg-rose-50 px-2.5 py-1 text-[11.5px] font-semibold leading-tight text-rose-700 shadow-xs transition-colors hover:border-rose-300 hover:bg-rose-100 active:scale-[0.98] focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-rose-500 dark:border-rose-500/35 dark:bg-rose-500/15 dark:text-rose-200 dark:hover:bg-rose-500/25"
    @click="emit('click')"
  >
    <span>{{ t('quickBuy.readBeforeBuyingDetail') }}</span>
    <ChevronRight class="h-3 w-3 shrink-0" :stroke-width="2.5" aria-hidden="true" />
  </button>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ChevronRight } from 'lucide-vue-next'

const emit = defineEmits<{
  click: []
}>()

const { t } = useI18n()
</script>
