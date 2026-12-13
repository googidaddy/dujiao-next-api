import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { resolveApiEligibilityState } from '../src/utils/apiEligibility.ts'

test('blocks apply button and hides doc url when both spend and recharge are below 1000', () => {
  const state = resolveApiEligibilityState(
    {
      eligible: false,
      threshold: '1000.00',
      total_spent: '320.50',
      total_recharged: '600.00',
      api_doc_url: 'https://apidoc.example.com',
    },
    null,
  )

  assert.equal(state.canApply, false)
  assert.equal(state.thresholdText, '1000.00')
  assert.equal(state.spentPercent, 32.1)
  assert.equal(state.rechargedPercent, 60)
  assert.equal(state.remainingText, '400.00')
  assert.equal(state.apiDocUrl, '')
})

test('unlocks apply and exposes https apidoc link when either spend or recharge reaches threshold', () => {
  const byRecharge = resolveApiEligibilityState(
    {
      eligible: true,
      threshold: '1000.00',
      total_spent: '150.00',
      total_recharged: '1000.00',
      api_doc_url: 'https://apidoc.185101.xyz',
    },
    null,
  )

  assert.equal(byRecharge.canApply, true)
  assert.equal(byRecharge.rechargedPercent, 100)
  assert.equal(byRecharge.remainingText, '0.00')
  assert.equal(byRecharge.apiDocUrl, 'https://apidoc.185101.xyz')
})

test('approved credential stays permanently valid and retains doc link even if post-refund totals drop below threshold', () => {
  const approvedAfterRefund = resolveApiEligibilityState(
    {
      eligible: true,
      threshold: '1000.00',
      total_spent: '500.00',
      total_recharged: '500.00',
      api_doc_url: 'https://apidoc.185101.xyz/guide',
    },
    'approved',
  )

  assert.equal(approvedAfterRefund.canApply, true)
  assert.equal(approvedAfterRefund.apiDocUrl, 'https://apidoc.185101.xyz/guide')
})

test('rejects unsafe non-http(s) doc urls', () => {
  const unsafe = resolveApiEligibilityState(
    {
      eligible: true,
      threshold: '1000.00',
      total_spent: '1200.00',
      total_recharged: '0.00',
      api_doc_url: 'javascript:alert(1)',
    },
    'approved',
  )

  assert.equal(unsafe.apiDocUrl, '')
})

test('user locale files define all new apiPanel threshold and doc keys in zh-CN, zh-TW, and en-US', () => {
  const requiredKeys = [
    'viewApiDoc',
    'thresholdTitle',
    'thresholdDesc',
    'spentProgress',
    'rechargeProgress',
    'goRecharge',
    'ipWhitelistTitle',
    'ipWhitelistBadgeLocked',
    'ipWhitelistBadgeBound',
    'ipWhitelistDesc',
    'ipWhitelistAddCurrent',
    'ipWhitelistEmptyHint',
    'ipWhitelistPlaceholder',
    'ipWhitelistSave',
    'ipWhitelistSaving',
    'ipWhitelistSaved',
    'ipWhitelistSaveFailed',
    'ipWhitelistRemoveAria',
  ]
  for (const loc of ['zh-CN', 'zh-TW', 'en-US']) {
    const baseJsonPath = resolve(import.meta.dirname, `../src/i18n/locales/${loc}.json`)
    const extJsonPath = resolve(import.meta.dirname, `../src/extensions/maimen/locales/${loc}.json`)
    const baseParsed = JSON.parse(readFileSync(baseJsonPath, 'utf-8'))
    const extParsed = JSON.parse(readFileSync(extJsonPath, 'utf-8'))
    const apiPanel = {
      ...(baseParsed?.personalCenter?.apiPanel || {}),
      ...(extParsed?.personalCenter?.apiPanel || {}),
    }
    for (const k of requiredKeys) {
      assert.equal(typeof apiPanel[k], 'string', `missing personalCenter.apiPanel.${k} in ${loc}`)
      assert.ok(apiPanel[k].trim().length > 0, `empty personalCenter.apiPanel.${k} in ${loc}`)
    }
  }
})
