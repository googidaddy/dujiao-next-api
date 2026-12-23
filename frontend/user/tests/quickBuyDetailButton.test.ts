import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { deepMergeLocaleRecord } from '../src/extensions/maimen/merge.ts'

const readJson = (relativePath: string) =>
  JSON.parse(readFileSync(new URL(relativePath, import.meta.url), 'utf8'))

const quickBuySource = readFileSync(
  new URL('../src/components/ProductQuickBuy.vue', import.meta.url),
  'utf8',
)

const buttonSource = readFileSync(
  new URL('../src/extensions/maimen/components/QuickBuyDetailButton.vue', import.meta.url),
  'utf8',
)

test('ProductQuickBuy mounts maimen extension QuickBuyDetailButton wired to goToDetail', () => {
  assert.match(
    quickBuySource,
    /import QuickBuyDetailButton from '\.\.\/extensions\/maimen\/components\/QuickBuyDetailButton\.vue'/,
  )
  assert.match(quickBuySource, /<QuickBuyDetailButton\s+@click="goToDetail"\s*\/>/)
})

test('QuickBuyDetailButton uses i18n key and emits click', () => {
  assert.match(buttonSource, /t\('quickBuy\.readBeforeBuyingDetail'\)/)
  assert.match(buttonSource, /@click="emit\('click'\)"/)
})

test('maimen user locale overlays define quickBuy.readBeforeBuyingDetail across all 3 locales without overwriting base quickBuy keys', () => {
  const cases = [
    {
      locale: 'zh-CN',
      base: '../src/i18n/locales/zh-CN.json',
      overlay: '../src/extensions/maimen/locales/zh-CN.json',
      expected: '购前必读：查看商品详情',
    },
    {
      locale: 'zh-TW',
      base: '../src/i18n/locales/zh-TW.json',
      overlay: '../src/extensions/maimen/locales/zh-TW.json',
      expected: '購前必讀：查看商品詳情',
    },
    {
      locale: 'en-US',
      base: '../src/i18n/locales/en-US.json',
      overlay: '../src/extensions/maimen/locales/en-US.json',
      expected: 'Read Before Buying: Details',
    },
  ] as const

  for (const item of cases) {
    const base = readJson(item.base)
    const overlay = readJson(item.overlay)
    const merged = deepMergeLocaleRecord(base, overlay) as {
      quickBuy?: Record<string, string>
    }
    assert.equal(
      merged.quickBuy?.readBeforeBuyingDetail,
      item.expected,
      `${item.locale} should expose readBeforeBuyingDetail`,
    )
    assert.ok(
      merged.quickBuy?.buyNow && merged.quickBuy?.viewDetail,
      `${item.locale} should preserve upstream quickBuy keys`,
    )
  }
})
