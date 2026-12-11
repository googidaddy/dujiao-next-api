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
    const jsonPath = resolve(import.meta.dirname, `../src/i18n/locales/${loc}.json`)
    const raw = readFileSync(jsonPath, 'utf-8')
    const parsed = JSON.parse(raw)
    assert.equal(typeof parsed?.agentWorkspace?.brandTitle, 'string', `missing agentWorkspace.brandTitle in ${loc}`)
    assert.equal(
      typeof parsed?.personalCenter?.apiPanel?.workspaceOpenBtn,
      'string',
      `missing workspaceOpenBtn in ${loc}`,
    )
    for (const word of forbidden) {
      assert.equal(raw.toLowerCase().includes(word.toLowerCase()), false, `forbidden keyword ${word} in ${loc}.json`)
    }
  }
})
