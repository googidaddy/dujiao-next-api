import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import i18n from '@/i18n'

describe('SupplyPool tri-lingual i18n coverage', () => {
  const vueSource = readFileSync(resolve(__dirname, '../views/admin/SupplyPool.vue'), 'utf-8')
  const staticKeys = Array.from(vueSource.matchAll(/\bt\(\s*['"](supplyPool\.[a-zA-Z0-9_.]+)['"]/g))
    .map((m) => m[1])
    .filter((k): k is string => Boolean(k))

  it('uses top-level supplyPool.* keys and never broken admin.supplyPool.* keys', () => {
    expect(vueSource).not.toContain('admin.supplyPool.')
    expect(staticKeys.length).toBeGreaterThan(60)
  })

  it.each(['zh-CN', 'zh-TW', 'en-US'] as const)('resolves all SupplyPool keys in %s', (loc) => {
    i18n.global.locale.value = loc
    for (const key of staticKeys) {
      expect(i18n.global.te(key, loc), `missing key ${key} in ${loc}`).toBe(true)
      const rendered = i18n.global.t(key, {
        count: 3,
        sku: 'US (+1)',
        product: 10,
        total: 100,
        local: 10,
        fulfilled: 50,
        manual: 0,
        obtained: 60,
        missing: 40,
      })
      expect(rendered).not.toBe(key)
    }

    // Dynamic status map keys
    for (const st of ['pending', 'dispatching', 'shortage', 'fulfilled', 'partially_fulfilled', 'canceled']) {
      expect(i18n.global.te(`supplyPool.plans.statusMap.${st}`, loc)).toBe(true)
    }
    for (const lst of ['pending', 'submitting', 'accepted', 'fulfilled', 'failed_reallocated', 'failed_terminal', 'canceled']) {
      expect(i18n.global.te(`supplyPool.plans.legStatusMap.${lst}`, loc)).toBe(true)
    }
  })
})
