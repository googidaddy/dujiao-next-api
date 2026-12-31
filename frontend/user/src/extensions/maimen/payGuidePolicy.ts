export type PayGuidePaymentLike = {
  payment_id?: unknown
  id?: unknown
  provider_type?: unknown
  channel_type?: unknown
  interaction_mode?: unknown
  pay_url?: unknown
  qr_code?: unknown
  order_no?: unknown
} | null | undefined

const ALIPAY_REDIRECT_MODES = new Set(['page', 'wap', 'redirect'])

export const payGuidePaymentID = (payment: PayGuidePaymentLike): number => {
  const id = Number(payment?.payment_id ?? payment?.id ?? 0)
  return Number.isFinite(id) && id > 0 ? id : 0
}

export const normalizePayGuideMode = (mode: unknown): string => String(mode || '').trim().toLowerCase()

// 官方支付宝的跳转类支付（当前线上为 page）需要先经本站 5 秒提示页，再跳真实支付宝收银台。
export const isMaimenAlipayRedirectPayment = (payment: PayGuidePaymentLike): boolean => {
  if (!payment) return false
  const provider = String(payment.provider_type || '').trim().toLowerCase()
  const channel = String(payment.channel_type || '').trim().toLowerCase()
  if (provider !== 'official' || channel !== 'alipay') return false
  if (!ALIPAY_REDIRECT_MODES.has(normalizePayGuideMode(payment.interaction_mode))) return false
  if (!String(payment.pay_url || '').trim()) return false
  return payGuidePaymentID(payment) > 0
}

export const shouldUseMaimenPayGuideQR = (
  payment: PayGuidePaymentLike,
  guideState: 'loading' | 'ready' | 'failed' | undefined,
): boolean => isMaimenAlipayRedirectPayment(payment) && guideState !== 'failed'

export const resolvePayGuideInteractionMode = (
  payment: PayGuidePaymentLike,
  guideState: 'loading' | 'ready' | 'failed' | undefined,
): string => {
  if (shouldUseMaimenPayGuideQR(payment, guideState)) return 'qr'
  return normalizePayGuideMode(payment?.interaction_mode)
}

export const resolvePayGuideLink = (
  payment: PayGuidePaymentLike,
  guideURL: string,
  guideState: 'loading' | 'ready' | 'failed' | undefined,
): string => {
  if (isMaimenAlipayRedirectPayment(payment)) {
    if (guideState === 'ready' && guideURL) return guideURL
    if (guideState === 'failed' || guideState === undefined) return String(payment?.pay_url || '').trim()
    return ''
  }
  return String(payment?.pay_url || '').trim()
}

export const resolvePayGuideQRCode = (
  payment: PayGuidePaymentLike,
  guideURL: string,
  guideState: 'loading' | 'ready' | 'failed' | undefined,
): string => {
  if (isMaimenAlipayRedirectPayment(payment)) {
    return guideState === 'ready' && guideURL ? guideURL : ''
  }
  return String(payment?.qr_code || '').trim()
}
