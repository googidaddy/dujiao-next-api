<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Save } from 'lucide-vue-next'
import DOMPurify from 'dompurify'
import { marked } from 'marked'
import { Button } from '@/components/ui/button'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

const props = defineProps<{
  open: boolean
  saving: boolean
  enabled: boolean
  title: string
  markdown: string
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'update:enabled', value: boolean): void
  (e: 'update:title', value: string): void
  (e: 'update:markdown', value: string): void
  (e: 'save'): void
}>()

const { t } = useI18n()

const renderedHtml = computed(() => {
  const md = props.markdown.trim()
  if (!md) return ''
  const rawHtml = marked.parse(md, { async: false }) as string
  return DOMPurify.sanitize(rawHtml, {
    FORBID_TAGS: ['script', 'iframe', 'object', 'embed', 'form', 'style'],
    FORBID_ATTR: ['onerror', 'onload', 'onclick', 'style'],
  })
})
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogScrollContent class="max-w-2xl">
      <DialogHeader>
        <DialogTitle>{{ t('agentPricing.policyCard.announcementModalTitle') }}</DialogTitle>
      </DialogHeader>
      <div class="space-y-4 text-xs">
        <p class="text-muted-foreground">{{ t('agentPricing.policyCard.announcementModalDesc') }}</p>
        <div class="flex items-center justify-between rounded-lg border bg-muted/20 px-3.5 py-2.5">
          <span class="font-medium text-foreground">{{ t('agentPricing.policyCard.announcementEnableSwitch') }}</span>
          <Switch :model-value="enabled" @update:model-value="(v) => emit('update:enabled', v === true)" />
        </div>
        <div class="space-y-1.5">
          <Label class="text-xs">{{ t('agentPricing.policyCard.announcementTitleLabel') }}</Label>
          <Input
            :model-value="title"
            :placeholder="t('agentPricing.policyCard.announcementTitlePlaceholder')"
            @update:model-value="(v) => emit('update:title', String(v ?? ''))"
          />
        </div>
        <div class="space-y-1.5">
          <Label class="text-xs">{{ t('agentPricing.policyCard.announcementMarkdownLabel') }}</Label>
          <Textarea
            :model-value="markdown"
            rows="6"
            class="font-mono text-xs"
            :placeholder="t('agentPricing.policyCard.announcementMarkdownPlaceholder')"
            @update:model-value="(v) => emit('update:markdown', String(v ?? ''))"
          />
        </div>
        <div v-if="renderedHtml" class="space-y-1.5">
          <Label class="text-xs text-muted-foreground">{{ t('agentPricing.policyCard.announcementPreviewLabel') }}</Label>
          <div
            class="rounded-lg border bg-muted/20 p-3.5 prose prose-sm dark:prose-invert max-w-none text-xs leading-relaxed"
            v-html="renderedHtml"
          />
        </div>
        <div class="flex justify-end gap-2 pt-1">
          <Button variant="outline" size="sm" @click="emit('update:open', false)">
            {{ t('admin.common.cancel') }}
          </Button>
          <Button size="sm" :disabled="saving" @click="emit('save')">
            <Save class="h-3.5 w-3.5 mr-1" />
            {{ t('agentPricing.policyCard.save') }}
          </Button>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
