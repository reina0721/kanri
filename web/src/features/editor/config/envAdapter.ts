import {
  isSensitiveConfigKey,
  type ConfigEntryNode,
  type ConfigParseResult,
} from './configCodec'

interface ParsedEnvLine {
  kind: 'entry' | 'other'
  raw: string
  lineNo: number
  exportPrefix?: string
  key?: string
  quote?: '"' | "'" | ''
  value?: string
  inlineComment?: string
}

const ENV_LINE_RE = /^(\s*)(export\s+)?([A-Za-z_][A-Za-z0-9_.-]*)(\s*=\s*)(.*)$/

function parseEnvValueSegment(rest: string): {
  value: string
  quote: '"' | "'" | ''
  inlineComment: string
} {
  const trimmed = rest.trimStart()
  if (trimmed.startsWith('"')) {
    let i = 1
    let value = ''
    while (i < trimmed.length) {
      const ch = trimmed[i]!
      if (ch === '\\' && i + 1 < trimmed.length) {
        const next = trimmed[i + 1]!
        if (next === 'n') value += '\n'
        else if (next === 'r') value += '\r'
        else if (next === 't') value += '\t'
        else value += next
        i += 2
        continue
      }
      if (ch === '"') {
        const after = trimmed.slice(i + 1)
        const cmtIdx = after.indexOf('#')
        return {
          value,
          quote: '"',
          inlineComment: cmtIdx >= 0 ? after.slice(cmtIdx + 1).trim() : '',
        }
      }
      value += ch
      i += 1
    }
    return { value, quote: '"', inlineComment: '' }
  }

  if (trimmed.startsWith("'")) {
    const endIdx = trimmed.indexOf("'", 1)
    if (endIdx >= 0) {
      const after = trimmed.slice(endIdx + 1)
      const cmtIdx = after.indexOf('#')
      return {
        value: trimmed.slice(1, endIdx),
        quote: "'",
        inlineComment: cmtIdx >= 0 ? after.slice(cmtIdx + 1).trim() : '',
      }
    }
  }

  const hashIdx = trimmed.search(/\s+#/)
  if (hashIdx >= 0) {
    return {
      value: trimmed.slice(0, hashIdx).trimEnd(),
      quote: '',
      inlineComment: trimmed.slice(hashIdx).replace(/^\s*#/, '').trim(),
    }
  }
  return { value: trimmed.trimEnd(), quote: '', inlineComment: '' }
}

function formatEnvValue(val: string, preferredQuote: '"' | "'" | ''): string {
  const needsDouble =
    preferredQuote === '"' ||
    val.includes('\n') ||
    val.includes('\r') ||
    val.includes('#') ||
    val.startsWith(' ') ||
    val.endsWith(' ') ||
    val.includes(' ')
  if (preferredQuote === "'" && !val.includes("'") && !val.includes('\n')) {
    return `'${val}'`
  }
  if (needsDouble) {
    const escaped = val
      .replace(/\\/g, '\\\\')
      .replace(/"/g, '\\"')
      .replace(/\n/g, '\\n')
      .replace(/\r/g, '\\r')
    return `"${escaped}"`
  }
  return val
}

function scanEnvLines(text: string): ParsedEnvLine[] {
  return text.replace(/\r\n/g, '\n').split('\n').map((raw, idx) => {
    const trimmed = raw.trim()
    if (!trimmed || trimmed.startsWith('#')) {
      return { kind: 'other', raw, lineNo: idx + 1 }
    }
    const m = ENV_LINE_RE.exec(raw)
    if (!m) {
      return { kind: 'other', raw, lineNo: idx + 1 }
    }
    const parsedVal = parseEnvValueSegment(m[5] ?? '')
    return {
      kind: 'entry',
      raw,
      lineNo: idx + 1,
      exportPrefix: m[2] ?? '',
      key: m[3]!,
      quote: parsedVal.quote,
      value: parsedVal.value,
      inlineComment: parsedVal.inlineComment,
    }
  })
}

export function parseEnvConfig(text: string): ConfigParseResult {
  const lines = scanEnvLines(text)
  const seenKeys = new Map<string, number>()
  const warnings: string[] = []
  const nodes: ConfigEntryNode[] = []

  lines.forEach((ln) => {
    if (ln.kind !== 'entry' || !ln.key) return
    const prevCount = seenKeys.get(ln.key) ?? 0
    seenKeys.set(ln.key, prevCount + 1)
    const isDup = prevCount > 0
    if (isDup) {
      warnings.push(`Duplicate key "${ln.key}" at line ${ln.lineNo}`)
    }
    nodes.push({
      id: `env-${ln.lineNo}-${ln.key}`,
      key: ln.key,
      type: 'string',
      value: ln.value ?? '',
      comment: ln.inlineComment || undefined,
      isSecret: isSensitiveConfigKey(ln.key),
      line: ln.lineNo,
      duplicate: isDup,
    })
  })

  return {
    format: 'env',
    ok: true,
    error: null,
    nodes,
    warnings,
    supportsComments: true,
    supportsTypes: false,
    supportsNesting: false,
    rootKind: 'object',
  }
}

export function serializeEnvConfig(originalText: string, nodes: ConfigEntryNode[]): string {
  const eol = originalText.includes('\r\n') ? '\r\n' : '\n'
  const trailingNewline = originalText.endsWith('\n') || !originalText.trim()
  const parsedLines = originalText ? scanEnvLines(originalText) : []

  // Map existing entries by lineNo/id so untouched comments and blank lines remain anchored
  const remainingById = new Map<string, ConfigEntryNode>()
  const remainingByKey = new Map<string, ConfigEntryNode[]>()
  for (const node of nodes) {
    remainingById.set(node.id, node)
    const arr = remainingByKey.get(node.key) ?? []
    arr.push(node)
    remainingByKey.set(node.key, arr)
  }

  const emittedIds = new Set<string>()
  const outLines: string[] = []

  for (const ln of parsedLines) {
    if (ln.kind !== 'entry' || !ln.key) {
      outLines.push(ln.raw)
      continue
    }
    const id = `env-${ln.lineNo}-${ln.key}`
    let matched = remainingById.get(id)
    if (!matched) {
      const byKey = remainingByKey.get(ln.key)
      matched = byKey?.find((n) => !emittedIds.has(n.id))
    }
    if (!matched) {
      // Entry was deleted by user
      continue
    }
    emittedIds.add(matched.id)
    const nextVal = String(matched.value ?? '')
    const nextComment = matched.comment?.trim() ?? ''
    if (
      matched.key === ln.key &&
      nextVal === (ln.value ?? '') &&
      nextComment === (ln.inlineComment ?? '')
    ) {
      outLines.push(ln.raw)
    } else {
      const formattedVal = formatEnvValue(nextVal, ln.quote ?? '')
      const suffix = nextComment ? ` # ${nextComment}` : ''
      outLines.push(`${ln.exportPrefix ?? ''}${matched.key}=${formattedVal}${suffix}`)
    }
  }

  // Append newly added entries
  for (const node of nodes) {
    if (emittedIds.has(node.id)) continue
    const formattedVal = formatEnvValue(String(node.value ?? ''), '')
    const suffix = node.comment?.trim() ? ` # ${node.comment.trim()}` : ''
    outLines.push(`${node.key}=${formattedVal}${suffix}`)
  }

  // Remove accidental duplicate trailing empty string if we re-add trailingNewline
  while (outLines.length > 0 && outLines[outLines.length - 1] === '' && trailingNewline) {
    outLines.pop()
  }

  const body = outLines.join(eol)
  if (!body) return ''
  return trailingNewline ? body + eol : body
}
