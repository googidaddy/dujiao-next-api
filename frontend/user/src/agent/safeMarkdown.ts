const ESCAPE_MAP: Record<string, string> = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;',
}

function escapeHtml(raw: string): string {
  return raw.replace(/[&<>"']/g, (ch) => ESCAPE_MAP[ch] || ch)
}

function isSafeHttpUrl(rawUrl: string): boolean {
  const trimmed = rawUrl.trim()
  if (!trimmed) return false
  return /^https?:\/\/[^\s<>"'`]+$/i.test(trimmed)
}

function renderInlineMarkdown(escapedLine: string): string {
  const codeTokens: string[] = []
  let out = escapedLine.replace(/`([^`]+)`/g, (_m, code) => {
    const idx = codeTokens.length
    codeTokens.push(`<code>${code}</code>`)
    return `@@CODE_${idx}@@`
  })

  out = out.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_m, label, rawHref) => {
    const unescapedHref = String(rawHref)
      .replace(/&amp;/g, '&')
      .trim()
    if (!isSafeHttpUrl(unescapedHref)) {
      return label
    }
    const safeHref = escapeHtml(unescapedHref)
    return `<a href="${safeHref}" target="_blank" rel="noopener noreferrer">${label}</a>`
  })

  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
  out = out.replace(/\*([^*]+)\*/g, '<em>$1</em>')

  out = out.replace(/@@CODE_(\d+)@@/g, (_m, idxStr) => codeTokens[Number(idxStr)] || '')
  return out
}

/**
 * 双层防 XSS Markdown 渲染器：
 * 1. 先对全部原文执行严格 HTML 实体转义（阻断任何原生 <script>/<img onerror>/<iframe> 标签注入，纯 Node 单测同样生效）；
 * 2. 仅生成受控白名单标签（h2/h3/h4/p/ul/li/pre/code/strong/em/a[https?://]）；
 * 3. 在浏览器环境下二次经过 DOMPurify 严格白名单净化。
 */
export function renderSafeMarkdown(
  markdown: string,
  domSanitize?: (rawHtml: string) => string,
): string {
  const cleaned = String(markdown || '')
    .replace(/\r\n/g, '\n')
    .replace(/<(script|style|iframe|object|embed|form)\b[^>]*>[\s\S]*?<\/\1>/gi, '')
    .replace(/<\/?[a-zA-Z][^>]*>/g, '')
    .trim()
  if (!cleaned) return ''

  const lines = cleaned.split('\n')
  const blocks: string[] = []
  let inCodeBlock = false
  let codeBuffer: string[] = []
  let listBuffer: string[] = []

  const flushList = () => {
    if (listBuffer.length > 0) {
      blocks.push(`<ul>${listBuffer.map((item) => `<li>${item}</li>`).join('')}</ul>`)
      listBuffer = []
    }
  }

  for (const rawLine of lines) {
    const trimmed = rawLine.trim()
    if (trimmed.startsWith('```')) {
      flushList()
      if (!inCodeBlock) {
        inCodeBlock = true
        codeBuffer = []
      } else {
        inCodeBlock = false
        blocks.push(`<pre><code>${escapeHtml(codeBuffer.join('\n'))}</code></pre>`)
        codeBuffer = []
      }
      continue
    }

    if (inCodeBlock) {
      codeBuffer.push(rawLine)
      continue
    }

    if (!trimmed) {
      flushList()
      continue
    }

    const headingMatch = trimmed.match(/^(#{1,3})\s+(.+)$/)
    if (headingMatch) {
      flushList()
      const level = headingMatch[1]!.length
      const tag = level === 1 ? 'h2' : level === 2 ? 'h3' : 'h4'
      blocks.push(`<${tag}>${renderInlineMarkdown(escapeHtml(headingMatch[2]!))}</${tag}>`)
      continue
    }

    const listMatch = trimmed.match(/^[-*]\s+(.+)$/)
    if (listMatch) {
      listBuffer.push(renderInlineMarkdown(escapeHtml(listMatch[1]!)))
      continue
    }

    flushList()
    blocks.push(`<p>${renderInlineMarkdown(escapeHtml(trimmed))}</p>`)
  }

  if (inCodeBlock && codeBuffer.length > 0) {
    blocks.push(`<pre><code>${escapeHtml(codeBuffer.join('\n'))}</code></pre>`)
  }
  flushList()

  const html = blocks.join('\n')
  if (typeof domSanitize === 'function') {
    return domSanitize(html)
  }
  return html
}

export function formatPureCardList(codes: string[]): string {
  return (codes || [])
    .map((c) => String(c || '').trim())
    .filter(Boolean)
    .join('\n')
}

export function formatCardWithRedemptionList(
  codes: string[],
  redemptionUrl: string,
  label = '激活网址',
): string {
  const cleanUrl = String(redemptionUrl || '').trim()
  return (codes || [])
    .map((c) => String(c || '').trim())
    .filter(Boolean)
    .map((code) => (cleanUrl ? `${code}  ${label}: ${cleanUrl}` : code))
    .join('\n')
}

export interface AgentAnnouncementPayload {
  enabled: boolean
  title: string
  markdown: string
  version: string | number
}

export const ANNOUNCEMENT_MUTE_TODAY_KEY = 'agent_ann_mute_date'
export const ANNOUNCEMENT_MUTE_VERSION_KEY = 'agent_ann_mute_ver'

export function shouldAutoOpenAnnouncement(
  ann: AgentAnnouncementPayload | null | undefined,
  todayStr: string,
  mutedDate: string | null,
  mutedVersion: string | null,
): boolean {
  if (!ann || !ann.enabled || !String(ann.markdown || '').trim()) {
    return false
  }
  const verStr = ann.version !== undefined && ann.version !== null ? String(ann.version) : ''
  if (verStr && mutedVersion === verStr) {
    return false
  }
  if (todayStr && mutedDate === todayStr) {
    return false
  }
  return true
}
