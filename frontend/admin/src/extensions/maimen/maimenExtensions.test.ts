import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import i18n from '@/i18n'
import { adminAPI } from '@/api/admin'

describe('Maimen 2026 decoupled extension module & Orders anti-misclick contract', () => {
  it('removes inline manual-refund & cost-override buttons from Orders.vue and mounts MaimenOrderActions', () => {
    const ordersVue = readFileSync(resolve(__dirname, '../../views/admin/Orders.vue'), 'utf-8')
    expect(ordersVue).toContain('<MaimenOrderActions')
    expect(ordersVue).not.toContain('openQuickRefund')
    expect(ordersVue).not.toContain('openCostOverride')
  })

  it('integrates view & after-sales inside unified Split Button [查看详情 | ▾] without dangling wrap', () => {
    const ordersVue = readFileSync(resolve(__dirname, '../../views/admin/Orders.vue'), 'utf-8')
    expect(ordersVue).toContain('whitespace-nowrap')
    expect(ordersVue).toContain('@view="openDetail(order)"')

    const actionsVue = readFileSync(
      resolve(__dirname, './components/MaimenOrderActions.vue'),
      'utf-8',
    )
    expect(actionsVue).toContain('PopoverTrigger')
    expect(actionsVue).toContain('ChevronDown')
    expect(actionsVue).toContain('border-l border-input')
    expect(actionsVue).toContain('min-h-9')
    expect(actionsVue).toContain('线下标退')
    expect(actionsVue).toContain('换卡 / 改成本')
    expect(actionsVue).not.toContain('MoreHorizontal')
  })

  it('extracts batch cost pills & modal cleanly out of CardSecrets.vue', () => {
    const cardSecretsVue = readFileSync(
      resolve(__dirname, '../../views/admin/CardSecrets.vue'),
      'utf-8',
    )
    expect(cardSecretsVue).toContain('<MaimenBatchCostPills')
    expect(cardSecretsVue).toContain('<MaimenBatchCostModal')
    expect(cardSecretsVue).toContain('useBatchCosts')
  })

  it('exposes all custom Maimen adminAPI methods via extension seam', () => {
    expect(typeof adminAPI.getSupplyPoolProduct).toBe('function')
    expect(typeof adminAPI.getAgentTiers).toBe('function')
    expect(typeof adminAPI.getProductAgentMatrix).toBe('function')
    expect(typeof adminAPI.getAgentOperations).toBe('function')
    expect(typeof adminAPI.getApiCredentialPolicy).toBe('function')
    expect(typeof adminAPI.deliverMTOOrder).toBe('function')
    expect(typeof adminAPI.getCardBatchCosts).toBe('function')
    expect(typeof adminAPI.getOrderCostOverride).toBe('function')
    expect(typeof adminAPI.grantApiCredential).toBe('function')
    expect(typeof adminAPI.getManualQuickFulfillConfig).toBe('function')
    expect(typeof adminAPI.quickDeliverManualOrder).toBe('function')
  })

  it('mounts QuickFulfillButton inside OrderDetailDialog via single-line extension seam', () => {
    const detailVue = readFileSync(
      resolve(__dirname, '../../views/admin/components/OrderDetailDialog.vue'),
      'utf-8',
    )
    expect(detailVue).toContain('<QuickFulfillButton')
    expect(detailVue).toContain("from '@/extensions/maimen/components/QuickFulfillButton.vue'")
    const quickVue = readFileSync(
      resolve(__dirname, './components/QuickFulfillButton.vue'),
      'utf-8',
    )
    expect(quickVue).toContain("getManualQuickFulfillConfig")
    expect(quickVue).toContain("quickDeliverManualOrder")
  })

  it('merges Maimen admin locale overlays into all 3 languages', () => {
    for (const loc of ['zh-CN', 'zh-TW', 'en-US'] as const) {
      expect(i18n.global.te('agentPricing.title', loc)).toBe(true)
      expect(i18n.global.te('supplyPool.title', loc)).toBe(true)
      expect(i18n.global.te('admin.cardSecrets.batchCostEditBtn', loc)).toBe(true)
      expect(i18n.global.te('quickFulfill.title', loc)).toBe(true)
      expect(i18n.global.te('quickFulfill.prefixFixed', loc)).toBe(true)
    }
  })
})
