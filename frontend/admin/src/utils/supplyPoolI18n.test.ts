import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import i18n from '@/i18n'

describe('SupplyPool, AgentPricing & Full-Chain Order Trace tri-lingual i18n coverage', () => {
  const filesToScan = [
    '../views/admin/SupplyPool.vue',
    '../views/admin/AgentPricing.vue',
    '../views/admin/ApiCredentials.vue',
    '../views/admin/Orders.vue',
    '../views/admin/CardSecrets.vue',
    '../views/admin/components/OrderDetailDialog.vue',
    '../components/admin/ProductSearchCombobox.vue',
    '../extensions/maimen/components/MaimenOrderActions.vue',
    '../extensions/maimen/components/MaimenBatchCostPills.vue',
    '../extensions/maimen/components/MaimenBatchCostModal.vue',
    '../extensions/maimen/components/QuickFulfillButton.vue',
    '../extensions/maimen/agent-pricing/AgentAnnouncementModal.vue',
    '../extensions/maimen/agent-pricing/AgentBatchExposureModal.vue',
    '../extensions/maimen/agent-pricing/AgentGrantModal.vue',
    '../extensions/maimen/agent-pricing/AgentIpWhitelistModal.vue',
    '../extensions/maimen/agent-pricing/AgentMtoDeliverModal.vue',
    '../extensions/maimen/agent-pricing/AgentProfileModal.vue',
    '../extensions/maimen/agent-pricing/AgentTierModal.vue',
  ]

  const allStaticKeys = new Set<string>()
  for (const relPath of filesToScan) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf-8')
    expect(src).not.toContain('admin.supplyPool.')
    expect(src).not.toContain('admin.agentPricing.')
    for (const m of src.matchAll(/\bt\(\s*['"]([a-zA-Z0-9_]+(?:\.[a-zA-Z0-9_]+)+)['"]\s*[,)]/g)) {
      if (m[1]) allStaticKeys.add(m[1])
    }
  }

  it('extracts static translation keys across all supply pool & agent pricing views', () => {
    expect(allStaticKeys.size).toBeGreaterThan(180)
  })

  it.each(['zh-CN', 'zh-TW', 'en-US'] as const)('resolves all static & dynamic keys in %s', (loc) => {
    i18n.global.locale.value = loc
    for (const key of allStaticKeys) {
      expect(i18n.global.te(key, loc), `missing key ${key} in ${loc}`).toBe(true)
      const rendered = i18n.global.t(key, {
        count: 3,
        amount: '0.00',
        sku: 'US (+1)',
        tier: 'Pro Agent',
        name: 'Tier 10k',
        rate: 92,
        id: 12,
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

    expect(i18n.global.te('admin.navItems.agentPricing', loc)).toBe(true)

    for (const st of ['pending', 'dispatching', 'shortage', 'fulfilled', 'partially_fulfilled', 'canceled']) {
      expect(i18n.global.te(`supplyPool.plans.statusMap.${st}`, loc)).toBe(true)
    }
    for (const lst of ['pending', 'submitting', 'accepted', 'fulfilled', 'failed_reallocated', 'failed_terminal', 'canceled']) {
      expect(i18n.global.te(`supplyPool.plans.legStatusMap.${lst}`, loc)).toBe(true)
    }
    for (const dec of [
      'selected',
      'lower_priority_standby',
      'local_stock_covered',
      'cost_exceeds_budget',
      'out_of_stock',
      'circuit_open',
      'disabled_or_inactive',
      'non_auto_skipped',
    ]) {
      expect(i18n.global.te(`admin.orders.trace.decisions.${dec}`, loc)).toBe(true)
    }
  })
})
