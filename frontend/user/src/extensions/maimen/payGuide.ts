import { reactive } from 'vue'
import { userApi } from '../../api/client'
import {
  isMaimenAlipayRedirectPayment,
  payGuidePaymentID,
  resolvePayGuideInteractionMode,
  resolvePayGuideLink,
  resolvePayGuideQRCode,
  type PayGuidePaymentLike,
} from './payGuidePolicy'

export interface PayGuideGuestCredential {
  email: string
  order_password: string
}

export interface PayGuideContext {
  orderNo: string
  guest?: PayGuideGuestCredential | null
}

type GuideStatus = 'loading' | 'ready' | 'failed'

interface GuideEntry {
  status: GuideStatus
  url: string
}

const entries = reactive<Record<number, GuideEntry>>({})

function encodeGuestAuthorization(email: string, orderPassword: string): string {
  const bytes = new TextEncoder().encode(`${email.trim().toLowerCase()}\n${orderPassword.trim()}`)
  let binary = ''
  for (const byte of bytes) {
    binary += String.fromCharCode(byte)
  }
  const token = btoa(binary)
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/g, '')
  return `Guest ${token}`
}

export function payGuideEntry(payment: PayGuidePaymentLike): GuideEntry | undefined {
  const id = payGuidePaymentID(payment)
  return id > 0 ? entries[id] : undefined
}

export async function ensureMaimenPayGuide(payment: PayGuidePaymentLike, ctx: PayGuideContext): Promise<void> {
  if (!isMaimenAlipayRedirectPayment(payment)) return
  const id = payGuidePaymentID(payment)
  const orderNo = String(ctx?.orderNo || payment?.order_no || '').trim()
  if (id <= 0 || orderNo === '') return
  const existing = entries[id]
  if (existing && existing.status !== 'failed') return
  entries[id] = { status: 'loading', url: '' }
  try {
    const params = { order_no: orderNo, payment_id: id }
    let response
    if (ctx?.guest?.email && ctx?.guest?.order_password) {
      response = await userApi.get('/guest/payments/guide', {
        params,
        headers: { Authorization: encodeGuestAuthorization(ctx.guest.email, ctx.guest.order_password) },
        silentBusinessError: true,
      })
    } else {
      response = await userApi.get('/payments/guide', { params, silentBusinessError: true })
    }
    const guideURL = String(response?.data?.data?.guide_url || '').trim()
    if (!/^https?:\/\//i.test(guideURL)) {
      throw new Error('invalid guide url')
    }
    entries[id] = { status: 'ready', url: guideURL }
  } catch {
    entries[id] = { status: 'failed', url: '' }
  }
}

export function resolveMaimenInteractionMode(payment: PayGuidePaymentLike): string {
  return resolvePayGuideInteractionMode(payment, payGuideEntry(payment)?.status)
}

export function resolveMaimenPayLink(payment: PayGuidePaymentLike): string {
  const entry = payGuideEntry(payment)
  return resolvePayGuideLink(payment, entry?.url || '', entry?.status)
}

export function resolveMaimenQRCode(payment: PayGuidePaymentLike): string {
  const entry = payGuideEntry(payment)
  return resolvePayGuideQRCode(payment, entry?.url || '', entry?.status)
}

// 仅用于测试隔离：清空已缓存的中转页链接状态。
export function resetMaimenPayGuideStateForTest(): void {
  for (const key of Object.keys(entries)) {
    delete entries[Number(key)]
  }
}
