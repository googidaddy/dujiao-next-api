import test from 'node:test'
import assert from 'node:assert/strict'
import {
  isMaimenAlipayRedirectPayment,
  payGuidePaymentID,
  resolvePayGuideInteractionMode,
  resolvePayGuideLink,
  resolvePayGuideQRCode,
} from '../src/extensions/maimen/payGuidePolicy.ts'
import { shouldAutoOpenPaymentLink } from '../src/utils/paymentResumePolicy.ts'

const alipayPagePayment = {
  payment_id: 42,
  provider_type: 'official',
  channel_type: 'alipay',
  interaction_mode: 'page',
  pay_url: 'https://openapi.alipay.com/gateway.do?method=alipay.trade.page.pay',
  qr_code: '',
}

test('official alipay page payments are detected for the guide flow', () => {
  assert.equal(isMaimenAlipayRedirectPayment(alipayPagePayment), true)
  assert.equal(payGuidePaymentID(alipayPagePayment), 42)
  assert.equal(isMaimenAlipayRedirectPayment({ ...alipayPagePayment, provider_type: 'epay' }), false)
  assert.equal(isMaimenAlipayRedirectPayment({ ...alipayPagePayment, channel_type: 'usdt-trc20' }), false)
  assert.equal(isMaimenAlipayRedirectPayment({ ...alipayPagePayment, interaction_mode: 'qr' }), false)
  assert.equal(isMaimenAlipayRedirectPayment({ ...alipayPagePayment, pay_url: '   ' }), false)
  assert.equal(isMaimenAlipayRedirectPayment({ ...alipayPagePayment, payment_id: 0 }), false)
})

test('alipay page payments do not auto jump directly to alipay', () => {
  assert.equal(shouldAutoOpenPaymentLink(alipayPagePayment), false)
  // 非支付宝渠道仍保持原有自动跳转行为。
  assert.equal(
    shouldAutoOpenPaymentLink({ ...alipayPagePayment, provider_type: 'epay' }),
    true,
  )
})

test('guide loading state switches presentation to QR without leaking pay_url', () => {
  assert.equal(resolvePayGuideInteractionMode(alipayPagePayment, 'loading'), 'qr')
  assert.equal(resolvePayGuideInteractionMode(alipayPagePayment, 'ready'), 'qr')
  assert.equal(resolvePayGuideLink(alipayPagePayment, '', 'loading'), '')
  assert.equal(resolvePayGuideQRCode(alipayPagePayment, '', 'loading'), '')
})

test('guide ready state drives both QR content and pay link', () => {
  const guideURL = 'https://ouvg.top/pay-guide/abc.def'
  assert.equal(resolvePayGuideInteractionMode(alipayPagePayment, 'ready'), 'qr')
  assert.equal(resolvePayGuideLink(alipayPagePayment, guideURL, 'ready'), guideURL)
  assert.equal(resolvePayGuideQRCode(alipayPagePayment, guideURL, 'ready'), guideURL)
})

test('guide failure falls back to the original alipay redirect presentation', () => {
  assert.equal(resolvePayGuideInteractionMode(alipayPagePayment, 'failed'), 'page')
  assert.equal(resolvePayGuideLink(alipayPagePayment, '', 'failed'), alipayPagePayment.pay_url)
  assert.equal(resolvePayGuideQRCode(alipayPagePayment, '', 'failed'), '')
})

test('non alipay payments keep original interaction mode, link and qr content', () => {
  const usdt = {
    payment_id: 9,
    provider_type: 'epusdt',
    channel_type: 'usdt-trc20',
    interaction_mode: 'redirect',
    pay_url: 'https://pay.example.com/usdt',
    qr_code: 'https://pay.example.com/qr',
  }
  assert.equal(resolvePayGuideInteractionMode(usdt, 'ready'), 'redirect')
  assert.equal(resolvePayGuideLink(usdt, 'https://ouvg.top/pay-guide/x.y', 'ready'), 'https://pay.example.com/usdt')
  assert.equal(resolvePayGuideQRCode(usdt, 'https://ouvg.top/pay-guide/x.y', 'ready'), 'https://pay.example.com/qr')
})
