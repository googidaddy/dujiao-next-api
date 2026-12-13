import zhCNOverlay from './locales/zh-CN.json'
import { deepMergeLocaleRecord } from './merge'

const lazyOverlays: Record<string, () => Promise<{ default: Record<string, unknown> }>> = {
  'zh-TW': () => import('./locales/zh-TW.json'),
  'en-US': () => import('./locales/en-US.json'),
}

export function mergeMaimenDefaultUserLocale<T extends Record<string, unknown>>(
  base: T,
): T & typeof zhCNOverlay {
  return deepMergeLocaleRecord(base, zhCNOverlay as unknown as Record<string, unknown>) as T &
    typeof zhCNOverlay
}

export async function mergeMaimenLazyUserLocale(
  locale: string,
  base: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const loader = lazyOverlays[locale]
  if (!loader) return base
  const mod = await loader()
  const overlay = (mod.default ?? mod) as Record<string, unknown>
  return deepMergeLocaleRecord(base, overlay)
}
