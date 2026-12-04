export interface RawApplicantEligibility {
  eligible?: boolean
  threshold?: string | number
  total_spent?: string | number
  total_recharged?: string | number
  api_doc_url?: string
}

export interface ApiEligibilityState {
  canApply: boolean
  hasThreshold: boolean
  thresholdAmount: number
  thresholdText: string
  spentAmount: number
  spentText: string
  spentPercent: number
  rechargedAmount: number
  rechargedText: string
  rechargedPercent: number
  remainingAmount: number
  remainingText: string
  apiDocUrl: string
}

const toSafeAmount = (raw: unknown): number => {
  const num = Number(raw)
  if (!Number.isFinite(num) || num < 0) return 0
  return Math.round(num * 100) / 100
}

const calcPercent = (current: number, target: number): number => {
  if (target <= 0) return 100
  if (current <= 0) return 0
  return Math.min(100, Math.round((current / target) * 1000) / 10)
}

const sanitizeExternalDocUrl = (raw: unknown): string => {
  if (typeof raw !== 'string') return ''
  const trimmed = raw.trim()
  if (!trimmed) return ''
  if (/^https?:\/\//i.test(trimmed)) {
    return trimmed
  }
  return ''
}

export function resolveApiEligibilityState(
  raw?: RawApplicantEligibility | null,
  credentialStatus?: string | null,
): ApiEligibilityState {
  const isApproved = credentialStatus === 'approved'
  if (!raw) {
    return {
      canApply: true,
      hasThreshold: false,
      thresholdAmount: 0,
      thresholdText: '0.00',
      spentAmount: 0,
      spentText: '0.00',
      spentPercent: 100,
      rechargedAmount: 0,
      rechargedText: '0.00',
      rechargedPercent: 100,
      remainingAmount: 0,
      remainingText: '0.00',
      apiDocUrl: '',
    }
  }

  const thresholdAmount = toSafeAmount(raw.threshold)
  const spentAmount = toSafeAmount(raw.total_spent)
  const rechargedAmount = toSafeAmount(raw.total_recharged)
  const hasThreshold = thresholdAmount > 0
  const meetsByAmount = !hasThreshold || spentAmount >= thresholdAmount || rechargedAmount >= thresholdAmount
  const canApply = isApproved || (typeof raw.eligible === 'boolean' ? raw.eligible : meetsByAmount)
  const bestProgress = Math.max(spentAmount, rechargedAmount)
  const remainingAmount = canApply ? 0 : Math.max(0, Math.round((thresholdAmount - bestProgress) * 100) / 100)

  return {
    canApply,
    hasThreshold,
    thresholdAmount,
    thresholdText: thresholdAmount.toFixed(2),
    spentAmount,
    spentText: spentAmount.toFixed(2),
    spentPercent: calcPercent(spentAmount, thresholdAmount),
    rechargedAmount,
    rechargedText: rechargedAmount.toFixed(2),
    rechargedPercent: calcPercent(rechargedAmount, thresholdAmount),
    remainingAmount,
    remainingText: remainingAmount.toFixed(2),
    apiDocUrl: canApply ? sanitizeExternalDocUrl(raw.api_doc_url) : '',
  }
}
