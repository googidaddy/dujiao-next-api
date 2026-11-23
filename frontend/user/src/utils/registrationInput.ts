export const AUTH_TUTORIAL_PATH = '/blog/delivery'

export interface SplitEmailLocalResult {
  localPart: string
  matchedDomain: string | null
}

/**
 * 当站点启用邮箱后缀下拉选择时，识别用户在「邮箱前缀」框中粘贴或自动填充的完整邮箱：
 * - 若 @ 后的域名命中允许列表（忽略大小写），自动拆出前缀并返回规范化的白名单域名；
 * - 若未命中（例如正在输入末尾 @，或填写了不支持的外部后缀），保留原输入避免误删字符。
 */
export function splitAllowedEmailLocalInput(
  raw: string,
  allowedDomains: readonly string[],
): SplitEmailLocalResult {
  if (!raw.includes('@')) {
    return { localPart: raw, matchedDomain: null }
  }

  const trimmed = raw.trim()
  const atIndex = trimmed.lastIndexOf('@')
  if (atIndex <= 0 || atIndex === trimmed.length - 1) {
    return { localPart: raw, matchedDomain: null }
  }

  const prefix = trimmed.slice(0, atIndex).trim()
  const suffix = trimmed.slice(atIndex + 1).trim().toLowerCase()
  if (!prefix || !suffix || prefix.includes('@')) {
    return { localPart: raw, matchedDomain: null }
  }

  const matched = allowedDomains.find((item) => item.trim().toLowerCase() === suffix)
  if (!matched) {
    return { localPart: raw, matchedDomain: null }
  }

  return {
    localPart: prefix,
    matchedDomain: matched,
  }
}

/**
 * 失焦清理：若用户在邮箱前缀框末尾顺手多打了裸 `@`（如 `alice@`），移除末尾 `@`。
 */
export function stripTrailingBareAt(raw: string): string {
  const trimmed = raw.trim()
  if (trimmed.endsWith('@') && !trimmed.slice(0, -1).includes('@')) {
    return trimmed.slice(0, -1).trim()
  }
  return raw
}

/**
 * 合成用于校验和提交的完整注册邮箱：
 * - 命中允许后缀时自动拼接为 `prefix@matchedDomain`；
 * - 若用户在前缀框填了不在白名单内的完整邮箱（如 `alice@outlook.com`），原样返回该邮箱而非拼成双 `@`，
 *   以便后续校验器准确提示「当前邮箱后缀不允许注册」而非笼统的格式错误。
 */
export function composeRegistrationEmail(
  emailDomainSelectionRequired: boolean,
  fullEmail: string,
  emailLocalPart: string,
  selectedEmailDomain: string,
  allowedDomains: readonly string[],
): string {
  if (!emailDomainSelectionRequired) {
    return fullEmail.trim()
  }

  const split = splitAllowedEmailLocalInput(emailLocalPart, allowedDomains)
  if (split.matchedDomain && split.localPart) {
    return `${split.localPart}@${split.matchedDomain}`
  }

  const trimmedLocal = emailLocalPart.trim()
  if (!trimmedLocal) return ''

  const atIndex = trimmedLocal.lastIndexOf('@')
  if (atIndex > 0 && atIndex < trimmedLocal.length - 1) {
    return trimmedLocal
  }

  const cleanedLocal = stripTrailingBareAt(trimmedLocal).trim()
  const domain = selectedEmailDomain.trim()
  if (!cleanedLocal || !domain) return ''
  return `${cleanedLocal}@${domain}`
}

export type RegistrationPasswordIssue = 'too_short' | 'missing_complexity' | null

/**
 * 对齐后端 `passwordpolicy.Validate` 的线上策略（min_length=8 + 大写 + 小写 + 数字），
 * 在密码框失焦与表单提交前提前拦截，避免用户发完邮箱验证码后才因缺少大小写或数字被拒。
 */
export function checkRegistrationPassword(password: string): RegistrationPasswordIssue {
  if (!password) return null
  if (Array.from(password).length < 8) {
    return 'too_short'
  }
  const hasUpper = /\p{Lu}/u.test(password)
  const hasLower = /\p{Ll}/u.test(password)
  const hasNumber = /\p{Nd}/u.test(password)
  if (!hasUpper || !hasLower || !hasNumber) {
    return 'missing_complexity'
  }
  return null
}
