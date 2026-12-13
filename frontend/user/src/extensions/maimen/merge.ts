function isNamespaceObject(value: unknown): value is Record<string, unknown> {
  if (value === null || typeof value !== 'object' || Array.isArray(value)) {
    return false
  }
  const record = value as Record<string, unknown>
  // @intlify/unplugin-vue-i18n precompiles leaf string messages into AST nodes `{ t: 0, b: ... }`.
  // Treat compiled AST message roots as leaf values rather than nested translation namespaces.
  if (typeof record.t === 'number' && 'b' in record) {
    return false
  }
  return true
}

export function deepMergeLocaleRecord(
  base: Record<string, unknown>,
  overlay: Record<string, unknown>,
): Record<string, unknown> {
  const result: Record<string, unknown> = { ...base }
  for (const [key, value] of Object.entries(overlay)) {
    const existing = result[key]
    if (isNamespaceObject(existing) && isNamespaceObject(value)) {
      result[key] = deepMergeLocaleRecord(existing, value)
    } else {
      result[key] = value
    }
  }
  return result
}
