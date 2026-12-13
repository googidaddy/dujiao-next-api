import zhCNOverlay from './locales/zh-CN'
import zhTWOverlay from './locales/zh-TW'
import enUSOverlay from './locales/en-US'

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function deepMergeRecord(
  base: Record<string, unknown>,
  overlay: Record<string, unknown>,
): Record<string, unknown> {
  const result: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(overlay)) {
    const existing = result[key]
    if (isPlainObject(existing) && isPlainObject(value)) {
      result[key] = deepMergeRecord(existing, value)
    } else {
      result[key] = value
    }
  }
  return result
}

const OVERLAYS: Record<string, Record<string, unknown>> = {
  'zh-CN': zhCNOverlay,
  'zh-TW': zhTWOverlay,
  'en-US': enUSOverlay,
}

export function applyMaimenAdminLocales<T extends Record<string, Record<string, unknown>>>(
  messages: T,
): T {
  const next: Record<string, Record<string, unknown>> = { ...messages }
  for (const [locale, overlay] of Object.entries(OVERLAYS)) {
    next[locale] = deepMergeRecord(next[locale] ?? {}, overlay)
  }
  return next as T
}
