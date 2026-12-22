export interface IgnoreRuleLine {
  id: string
  kind: 'section' | 'rule' | 'blank'
  raw: string
  lineNo: number
  /** For section comments (`# Heading`) */
  title?: string
  /** For rule lines */
  negated?: boolean
  dirOnly?: boolean
  rootAnchored?: boolean
  pattern?: string
  dirty?: boolean
}

export interface ParsedIgnoreDocument {
  entries: IgnoreRuleLine[]
  eol: '\n' | '\r\n'
  trailingNewline: boolean
}

export function parseIgnoreRuleText(rawLine: string): {
  negated: boolean
  dirOnly: boolean
  rootAnchored: boolean
  pattern: string
} {
  let s = rawLine.trim()
  let negated = false
  if (s.startsWith('!')) {
    negated = true
    s = s.slice(1)
  }
  let rootAnchored = false
  if (s.startsWith('/')) {
    rootAnchored = true
    s = s.slice(1)
  }
  let dirOnly = false
  if (s.endsWith('/') && s.length > 1) {
    dirOnly = true
    s = s.slice(0, -1)
  }
  return { negated, dirOnly, rootAnchored, pattern: s }
}

export function formatIgnoreRuleEntry(entry: IgnoreRuleLine): string {
  if (!entry.dirty) return entry.raw
  if (entry.kind === 'blank') return ''
  if (entry.kind === 'section') {
    const clean = (entry.title ?? '').trim()
    return clean ? `# ${clean}` : '#'
  }
  const pat = (entry.pattern ?? '').trim()
  if (!pat) return ''
  const neg = entry.negated ? '!' : ''
  const root = entry.rootAnchored ? '/' : ''
  const dir = entry.dirOnly ? '/' : ''
  return `${neg}${root}${pat}${dir}`
}

export function parseIgnoreDocument(text: string): ParsedIgnoreDocument {
  const eol: '\n' | '\r\n' = text.includes('\r\n') ? '\r\n' : '\n'
  const trailingNewline = text.endsWith('\n') || !text.trim()
  if (!text) {
    return { entries: [], eol, trailingNewline: true }
  }
  const normalized = text.replace(/\r\n/g, '\n')
  const rawLines = normalized.split('\n')
  if (trailingNewline && rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
    rawLines.pop()
  }

  const entries: IgnoreRuleLine[] = rawLines.map((raw, idx) => {
    const trimmed = raw.trim()
    if (!trimmed) {
      return { id: `ig-${idx + 1}`, kind: 'blank', raw, lineNo: idx + 1 }
    }
    if (trimmed.startsWith('#')) {
      return {
        id: `ig-${idx + 1}`,
        kind: 'section',
        raw,
        lineNo: idx + 1,
        title: trimmed.replace(/^#+\s*/, ''),
      }
    }
    const parsed = parseIgnoreRuleText(raw)
    return {
      id: `ig-${idx + 1}`,
      kind: 'rule',
      raw,
      lineNo: idx + 1,
      ...parsed,
    }
  })

  return { entries, eol, trailingNewline }
}

export function serializeIgnoreDocument(doc: ParsedIgnoreDocument): string {
  const lines = doc.entries.map(formatIgnoreRuleEntry)
  if (lines.length === 0) return ''
  const joined = lines.join(doc.eol)
  return doc.trailingNewline ? joined + doc.eol : joined
}
