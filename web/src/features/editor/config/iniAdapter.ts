import {
  isSensitiveConfigKey,
  type ConfigEntryNode,
  type ConfigParseResult,
} from './configCodec'

interface IniLine {
  kind: 'section' | 'entry' | 'other'
  raw: string
  lineNo: number
  section?: string
  key?: string
  sep?: string
  value?: string
  comment?: string
}

function scanIniLines(text: string): IniLine[] {
  let currentSection = ''
  return text.replace(/\r\n/g, '\n').split('\n').map((raw, idx) => {
    const trimmed = raw.trim()
    if (!trimmed || trimmed.startsWith('#') || trimmed.startsWith(';')) {
      return { kind: 'other', raw, lineNo: idx + 1 }
    }
    const secMatch = /^\s*\[([^\]]+)\]\s*(?:[#;].*)?$/.exec(raw)
    if (secMatch && secMatch[1]) {
      currentSection = secMatch[1].trim()
      return { kind: 'section', raw, lineNo: idx + 1, section: currentSection }
    }
    const kvMatch = /^\s*([^=:#;\r\n]+?)\s*([=:])\s*(.*)$/.exec(raw)
    if (kvMatch && kvMatch[1]) {
      const key = kvMatch[1].trim()
      const sep = kvMatch[2]!
      const rest = kvMatch[3] ?? ''
      const cmtMatch = /\s+([#;])\s*(.*)$/.exec(rest)
      const value = cmtMatch ? rest.slice(0, cmtMatch.index).trimEnd() : rest.trimEnd()
      const comment = cmtMatch ? cmtMatch[2]!.trim() : ''
      return {
        kind: 'entry',
        raw,
        lineNo: idx + 1,
        section: currentSection,
        key,
        sep,
        value,
        comment,
      }
    }
    return { kind: 'other', raw, lineNo: idx + 1 }
  })
}

export function parseIniConfig(text: string): ConfigParseResult {
  const lines = scanIniLines(text)
  const rootNodes: ConfigEntryNode[] = []
  const sections = new Map<string, ConfigEntryNode>()

  for (const ln of lines) {
    if (ln.kind === 'section' && ln.section) {
      if (!sections.has(ln.section)) {
        const secNode: ConfigEntryNode = {
          id: `ini-sec-${ln.lineNo}-${ln.section}`,
          key: ln.section,
          type: 'object',
          children: [],
          line: ln.lineNo,
        }
        sections.set(ln.section, secNode)
        rootNodes.push(secNode)
      }
    } else if (ln.kind === 'entry' && ln.key) {
      const entryNode: ConfigEntryNode = {
        id: `ini-${ln.lineNo}-${ln.section || 'root'}-${ln.key}`,
        key: ln.key,
        type: 'string',
        value: ln.value ?? '',
        comment: ln.comment || undefined,
        isSecret: isSensitiveConfigKey(ln.key),
        line: ln.lineNo,
      }
      if (ln.section && sections.has(ln.section)) {
        sections.get(ln.section)!.children!.push(entryNode)
      } else {
        rootNodes.push(entryNode)
      }
    }
  }

  return {
    format: 'ini',
    ok: true,
    error: null,
    nodes: rootNodes,
    warnings: [],
    supportsComments: true,
    supportsTypes: false,
    supportsNesting: true,
    rootKind: 'object',
  }
}

export function serializeIniConfig(originalText: string, nodes: ConfigEntryNode[]): string {
  const eol = originalText.includes('\r\n') ? '\r\n' : '\n'
  const trailingNewline = originalText.endsWith('\n') || !originalText.trim()
  const lines = originalText ? scanIniLines(originalText) : []

  // Build desired entries map per section ('' for root)
  const rootEntries: ConfigEntryNode[] = []
  const sectionOrder: string[] = []
  const sectionEntries = new Map<string, ConfigEntryNode[]>()

  for (const node of nodes) {
    if (node.type === 'object') {
      sectionOrder.push(node.key)
      sectionEntries.set(node.key, node.children ?? [])
    } else {
      rootEntries.push(node)
    }
  }

  const emittedIds = new Set<string>()
  const outLines: string[] = []
  let activeSection = ''

  const flushNewForSection = (sec: string) => {
    const desired = sec === '' ? rootEntries : (sectionEntries.get(sec) ?? [])
    for (const entry of desired) {
      if (emittedIds.has(entry.id)) continue
      emittedIds.add(entry.id)
      const cmt = entry.comment?.trim() ? ` # ${entry.comment.trim()}` : ''
      outLines.push(`${entry.key} = ${String(entry.value ?? '')}${cmt}`)
    }
  }

  for (const ln of lines) {
    if (ln.kind === 'section' && ln.section) {
      flushNewForSection(activeSection)
      activeSection = ln.section
      if (sectionEntries.has(ln.section)) {
        outLines.push(ln.raw)
      }
      continue
    }
    if (ln.kind === 'entry' && ln.key) {
      const sec = ln.section ?? ''
      const pool = sec === '' ? rootEntries : (sectionEntries.get(sec) ?? [])
      const id = `ini-${ln.lineNo}-${sec || 'root'}-${ln.key}`
      const matched =
        pool.find((n) => n.id === id) ?? pool.find((n) => n.key === ln.key && !emittedIds.has(n.id))
      if (!matched) continue
      emittedIds.add(matched.id)
      const nextVal = String(matched.value ?? '')
      const nextCmt = matched.comment?.trim() ?? ''
      if (matched.key === ln.key && nextVal === (ln.value ?? '') && nextCmt === (ln.comment ?? '')) {
        outLines.push(ln.raw)
      } else {
        const sep = ln.sep === ':' ? ': ' : ' = '
        const cmt = nextCmt ? ` # ${nextCmt}` : ''
        outLines.push(`${matched.key}${sep}${nextVal}${cmt}`)
      }
      continue
    }
    outLines.push(ln.raw)
  }

  flushNewForSection(activeSection)

  // Emit brand new sections added by user
  const seenSections = new Set(lines.filter((l) => l.kind === 'section').map((l) => l.section))
  for (const sec of sectionOrder) {
    if (seenSections.has(sec)) continue
    if (outLines.length > 0 && outLines[outLines.length - 1] !== '') {
      outLines.push('')
    }
    outLines.push(`[${sec}]`)
    flushNewForSection(sec)
  }

  while (outLines.length > 0 && outLines[outLines.length - 1] === '' && trailingNewline) {
    outLines.pop()
  }
  const body = outLines.join(eol)
  if (!body) return ''
  return trailingNewline ? body + eol : body
}
