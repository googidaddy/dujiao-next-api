import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  formatCardWithRedemptionList,
  formatPureCardList,
  renderSafeMarkdown,
  shouldAutoOpenAnnouncement,
} from '../src/agent/safeMarkdown.ts'

test('renderSafeMarkdown strips XSS vectors including raw script, img onerror, and javascript links', () => {
  const malicious = [
    '# Claude 渠道规则通知',
    '<script>alert("xss")</script>',
    '<img src=x onerror=alert(1)>',
    '- 正常说明 **加粗** 与 `代码`',
    '- 危险链接 [点我](javascript:alert(1)) 与 [数据注入](data:text/html,<script>alert(2)</script>)',
    '- 安全链接 [激活中心](https://plus.185101.xyz/redeem)',
  ].join('\n')

  const html = renderSafeMarkdown(malicious)

  assert.equal(html.includes('<script'), false)
  assert.equal(html.includes('onerror='), false)
  assert.equal(html.includes('javascript:'), false)
  assert.equal(html.includes('data:text/html'), false)
  assert.equal(html.includes('<h2>Claude 渠道规则通知</h2>'), true)
  assert.equal(html.includes('<strong>加粗</strong>'), true)
  assert.equal(html.includes('<code>代码</code>'), true)
  assert.equal(
    html.includes('<a href="https://plus.185101.xyz/redeem" target="_blank" rel="noopener noreferrer">激活中心</a>'),
    true,
  )
})

test('dual copy formatters produce pure card list vs card + neutral activation url list cleanly', () => {
  const codes = ['ZS1A2B3C4D', '  ZS9X8Y7Z6W  ', '']
  assert.equal(formatPureCardList(codes), 'ZS1A2B3C4D\nZS9X8Y7Z6W')
  assert.equal(
    formatCardWithRedemptionList(codes, 'https://plus.185101.xyz', '激活网址'),
    'ZS1A2B3C4D  激活网址: https://plus.185101.xyz\nZS9X8Y7Z6W  激活网址: https://plus.185101.xyz',
  )
})

test('shouldAutoOpenAnnouncement respects mute-today and mute-version controls and reopens on version bump', () => {
  const annV1 = {
    enabled: true,
    title: '通知 V1',
    markdown: '内容',
    version: '1700000001',
  }
  assert.equal(shouldAutoOpenAnnouncement(annV1, '2026-12-11', null, null), true)
  assert.equal(shouldAutoOpenAnnouncement(annV1, '2026-12-11', '2026-12-11', null), false)
  assert.equal(shouldAutoOpenAnnouncement(annV1, '2026-12-12', '2026-12-11', null), true)
  assert.equal(shouldAutoOpenAnnouncement(annV1, '2026-12-12', null, '1700000001'), false)

  const annV2 = { ...annV1, version: '1700000099' }
  assert.equal(shouldAutoOpenAnnouncement(annV2, '2026-12-12', null, '1700000001'), true)
})

test('user agent workspace source and 3 locales contain zero upstream or retail-nav leaks', () => {
  const forbidden = ['vip666', 'vip555', 'ifaka', 'gtq', '光头强']
  const agentFiles = [
    '../src/agent/safeMarkdown.ts',
    '../src/agent/api.ts',
    '../src/agent/AgentWorkspace.vue',
  ]
  for (const rel of agentFiles) {
    const content = readFileSync(resolve(import.meta.dirname, rel), 'utf-8').toLowerCase()
    for (const word of forbidden) {
      assert.equal(content.includes(word.toLowerCase()), false, `forbidden keyword ${word} leaked in ${rel}`)
    }
  }

  for (const loc of ['zh-CN', 'zh-TW', 'en-US']) {
    const baseJsonPath = resolve(import.meta.dirname, `../src/i18n/locales/${loc}.json`)
    const extJsonPath = resolve(import.meta.dirname, `../src/extensions/maimen/locales/${loc}.json`)
    const baseRaw = readFileSync(baseJsonPath, 'utf-8')
    const extRaw = readFileSync(extJsonPath, 'utf-8')
    const baseParsed = JSON.parse(baseRaw)
    const extParsed = JSON.parse(extRaw)
    const agentWs = { ...(baseParsed?.agentWorkspace || {}), ...(extParsed?.agentWorkspace || {}) }
    const apiPanel = {
      ...(baseParsed?.personalCenter?.apiPanel || {}),
      ...(extParsed?.personalCenter?.apiPanel || {}),
    }
    assert.equal(typeof agentWs?.brandTitle, 'string', `missing agentWorkspace.brandTitle in ${loc}`)
    assert.equal(typeof agentWs?.apiSyncNotice, 'string', `missing agentWorkspace.apiSyncNotice in ${loc}`)
    assert.equal(typeof agentWs?.recharge?.minAmountHint, 'string', `missing minAmountHint in ${loc}`)
    assert.equal(
      typeof apiPanel?.workspaceOpenBtn,
      'string',
      `missing workspaceOpenBtn in ${loc}`,
    )
    assert.equal(
      typeof apiPanel?.copiedInline,
      'string',
      `missing copiedInline in ${loc}`,
    )
    for (const word of forbidden) {
      assert.equal(baseRaw.toLowerCase().includes(word.toLowerCase()), false, `forbidden keyword ${word} in base ${loc}.json`)
      assert.equal(extRaw.toLowerCase().includes(word.toLowerCase()), false, `forbidden keyword ${word} in ext ${loc}.json`)
    }
  }
})

test('ApiPanel, AgentWorkspace, and RechargeOrderDetail templates enforce modernized UX and FixedUsdtCashier parity', () => {
  const apiPanel = readFileSync(resolve(import.meta.dirname, '../src/views/personal/ApiPanel.vue'), 'utf-8')
  assert.equal(apiPanel.includes('hasViewedSecret'), false, 'obsolete first-generate banner must be removed')
  assert.equal(apiPanel.includes('copyWorkspaceUrl'), false, 'copy workspace URL button must be removed')
  assert.equal(apiPanel.includes("copiedTarget === 'secret'"), true, 'inline secret copied state must exist')

  const workspace = readFileSync(resolve(import.meta.dirname, '../src/agent/AgentWorkspace.vue'), 'utf-8')
  assert.equal(workspace.includes('moreExpanded'), false, 'collapsible more nav must be flattened')
  assert.equal(workspace.includes('rechargeForm.amount.trim'), false, 'unsafe .trim() on amount must not exist')
  assert.equal(workspace.includes('activeBatchCodes.length <= 200'), true, 'batch status check cap must match 200')
  assert.equal(workspace.includes('apiSyncNotice'), true, 'sync notice must appear in embedded API tab')

  for (const tpl of [
    '../src/views/RechargeOrderDetail.vue',
    '../src/templates/vault/RechargeOrderDetail.vue',
    '../src/templates/atelier/RechargeOrderDetail.vue',
  ]) {
    const src = readFileSync(resolve(import.meta.dirname, tpl), 'utf-8')
    assert.equal(src.includes('FixedUsdtCashier'), true, `FixedUsdtCashier missing in ${tpl}`)
  }
})
