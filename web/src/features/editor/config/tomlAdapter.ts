import {
  isSensitiveConfigKey,
  type ConfigEntryNode,
  type ConfigParseResult,
  type ConfigValueType,
} from './configCodec'

interface TomlLine {
  kind: 'table' | 'entry' | 'other'
  raw: string
  lineNo: number
  tableName?: string
  isArrayTable?: boolean
  key?: string
  valueType?: ConfigValueType
  value?: string | number | boolean | null
  rawValue?: string
  comment?: string
}

function splitInlineComment(raw: string): { valuePart: string; comment: string } {
  let inSingle = false
  let inDouble = false
  let escaped = false
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i]!
    if (escaped) {
      escaped = false
      continue
    }
    if (inDouble && ch === '\\') {
      escaped = true
      continue
    }
    if (!inSingle && ch === '"') inDouble = !inDouble
    else if (!inDouble && ch === "'") inSingle = !inSingle
    else if (!inSingle && !inDouble && ch === '#') {
      return {
        valuePart: raw.slice(0, i).trim(),
        comment: raw.slice(i + 1).trim(),
      }
    }
  }
  return { valuePart: raw.trim(), comment: '' }
}

function parseTomlScalar(rawValue: string): {
  type: ConfigValueType
  value?: string | number | boolean | null
  raw?: string
} {
  if (rawValue === 'true' || rawValue === 'false') {
    return { type: 'boolean', value: rawValue === 'true' }
  }
  if (/^[+-]?\d+(?:_\d+)*(?:\.\d+(?:_\d+)*)?$/.test(rawValue)) {
    const n = Number(rawValue.replace(/_/g, ''))
    if (Number.isFinite(n)) return { type: 'number', value: n }
  }
  if (
    rawValue.startsWith('"') &&
    rawValue.endsWith('"') &&
    !rawValue.startsWith('"""') &&
    rawValue.length >= 2
  ) {
    try {
      return { type: 'string', value: JSON.parse(rawValue) as string }
    } catch {
      return { type: 'protected', raw: rawValue }
    }
  }
  if (
    rawValue.startsWith("'") &&
    rawValue.endsWith("'") &&
    !rawValue.startsWith("'''") &&
    rawValue.length >= 2
  ) {
    return { type: 'string', value: rawValue.slice(1, -1) }
  }
  // Inline tables, multiline strings, arrays, or dates stay safely protected verbatim
  return { type: 'protected', raw: rawValue }
}

function formatTomlScalar(node: ConfigEntryNode): string {
  if (node.type === 'protected') return node.raw ?? ''
  if (node.type === 'boolean') return node.value ? 'true' : 'false'
  if (node.type === 'number') {
    const n = Number(node.value)
    return Number.isFinite(n) ? String(n) : '0'
  }
  return JSON.stringify(String(node.value ?? ''))
}

function scanTomlLines(text: string): TomlLine[] {
  let currentTable = ''
  let insideMultiline = false
  return text.replace(/\r\n/g, '\n').split('\n').map((raw, idx) => {
    const trimmed = raw.trim()
    if (insideMultiline) {
      if (trimmed.includes('"""') || trimmed.includes("'''") || trimmed.endsWith(']')) {
        insideMultiline = false
      }
      return { kind: 'other', raw, lineNo: idx + 1 }
    }
    if (!trimmed || trimmed.startsWith('#')) {
      return { kind: 'other', raw, lineNo: idx + 1 }
    }
    const arrTableMatch = /^\s*\[\[([^\]]+)\]\]\s*(?:#.*)?$/.exec(raw)
    if (arrTableMatch && arrTableMatch[1]) {
      currentTable = `[[${arrTableMatch[1].trim()}]]#${idx + 1}`
      return {
        kind: 'table',
        raw,
        lineNo: idx + 1,
        tableName: currentTable,
        isArrayTable: true,
      }
    }
    const tableMatch = /^\s*\[([^\]]+)\]\s*(?:#.*)?$/.exec(raw)
    if (tableMatch && tableMatch[1]) {
      currentTable = tableMatch[1].trim()
      return { kind: 'table', raw, lineNo: idx + 1, tableName: currentTable }
    }
    const kvMatch = /^\s*([A-Za-z0-9_.-]+|"[^"]+"|'[^']+')\s*=\s*(.+)$/.exec(raw)
    if (kvMatch && kvMatch[1] && kvMatch[2]) {
      const key = kvMatch[1].trim()
      const { valuePart, comment } = splitInlineComment(kvMatch[2])
      if (
        (valuePart.startsWith('"""') && !valuePart.slice(3).includes('"""')) ||
        (valuePart.startsWith("'''") && !valuePart.slice(3).includes("'''")) ||
        (valuePart.startsWith('[') && !valuePart.endsWith(']'))
      ) {
        insideMultiline = true
        return { kind: 'other', raw, lineNo: idx + 1 }
      }
      const scalar = parseTomlScalar(valuePart)
      return {
        kind: 'entry',
        raw,
        lineNo: idx + 1,
        tableName: currentTable,
        key,
        valueType: scalar.type,
        value: scalar.value,
        rawValue: scalar.raw ?? valuePart,
        comment,
      }
    }
    return { kind: 'other', raw, lineNo: idx + 1 }
  })
}

export function parseTomlConfig(text: string): ConfigParseResult {
  const lines = scanTomlLines(text)
  const rootNodes: ConfigEntryNode[] = []
  const tables = new Map<string, ConfigEntryNode>()

  for (const ln of lines) {
    if (ln.kind === 'table' && ln.tableName) {
      const displayKey = ln.isArrayTable
        ? ln.tableName.replace(/#\d+$/, '')
        : ln.tableName
      const tblNode: ConfigEntryNode = {
        id: `toml-tbl-${ln.lineNo}-${ln.tableName}`,
        key: displayKey,
        type: 'object',
        children: [],
        line: ln.lineNo,
      }
      tables.set(ln.tableName, tblNode)
      rootNodes.push(tblNode)
    } else if (ln.kind === 'entry' && ln.key && ln.valueType) {
      const node: ConfigEntryNode = {
        id: `toml-${ln.lineNo}-${ln.tableName || 'root'}-${ln.key}`,
        key: ln.key,
        type: ln.valueType,
        value: ln.value,
        raw: ln.rawValue,
        comment: ln.comment || undefined,
        isSecret: isSensitiveConfigKey(ln.key),
        line: ln.lineNo,
      }
      if (ln.tableName && tables.has(ln.tableName)) {
        tables.get(ln.tableName)!.children!.push(node)
      } else {
        rootNodes.push(node)
      }
    }
  }

  return {
    format: 'toml',
    ok: true,
    error: null,
    nodes: rootNodes,
    warnings: [],
    supportsComments: true,
    supportsTypes: true,
    supportsNesting: true,
    rootKind: 'object',
  }
}

export function serializeTomlConfig(originalText: string, nodes: ConfigEntryNode[]): string {
  const eol = originalText.includes('\r\n') ? '\r\n' : '\n'
  const trailingNewline = originalText.endsWith('\n') || !originalText.trim()
  const lines = originalText ? scanTomlLines(originalText) : []

  const rootEntries: ConfigEntryNode[] = []
  const tableById = new Map<string, ConfigEntryNode>()
  const newTables: ConfigEntryNode[] = []

  for (const node of nodes) {
    if (node.type === 'object') {
      tableById.set(node.id, node)
      if (!node.id.startsWith('toml-tbl-')) {
        newTables.push(node)
      }
    } else {
      rootEntries.push(node)
    }
  }

  const emittedIds = new Set<string>()
  const outLines: string[] = []
  let activeTableNodeId = ''

  const flushNewEntries = (tblId: string) => {
    const pool = tblId ? (tableById.get(tblId)?.children ?? []) : rootEntries
    for (const entry of pool) {
      if (emittedIds.has(entry.id)) continue
      emittedIds.add(entry.id)
      const cmt = entry.comment?.trim() ? ` # ${entry.comment.trim()}` : ''
      outLines.push(`${entry.key} = ${formatTomlScalar(entry)}${cmt}`)
    }
  }

  for (const ln of lines) {
    if (ln.kind === 'table' && ln.tableName) {
      flushNewEntries(activeTableNodeId)
      const tblId = `toml-tbl-${ln.lineNo}-${ln.tableName}`
      activeTableNodeId = tblId
      if (tableById.has(tblId)) {
        outLines.push(ln.raw)
      }
      continue
    }
    if (ln.kind === 'entry' && ln.key) {
      const pool = activeTableNodeId
        ? (tableById.get(activeTableNodeId)?.children ?? [])
        : rootEntries
      const id = `toml-${ln.lineNo}-${ln.tableName || 'root'}-${ln.key}`
      const matched =
        pool.find((n) => n.id === id) ?? pool.find((n) => n.key === ln.key && !emittedIds.has(n.id))
      if (!matched) continue
      emittedIds.add(matched.id)
      const unchanged =
        matched.key === ln.key &&
        matched.type === ln.valueType &&
        (matched.type === 'protected'
          ? matched.raw === ln.rawValue
          : matched.value === ln.value) &&
        (matched.comment?.trim() ?? '') === (ln.comment ?? '')
      if (unchanged) {
        outLines.push(ln.raw)
      } else {
        const cmt = matched.comment?.trim() ? ` # ${matched.comment.trim()}` : ''
        outLines.push(`${matched.key} = ${formatTomlScalar(matched)}${cmt}`)
      }
      continue
    }
    outLines.push(ln.raw)
  }

  flushNewEntries(activeTableNodeId)

  for (const tbl of newTables) {
    if (outLines.length > 0 && outLines[outLines.length - 1] !== '') {
      outLines.push('')
    }
    outLines.push(tbl.key.startsWith('[') ? tbl.key : `[${tbl.key}]`)
    for (const entry of tbl.children ?? []) {
      const cmt = entry.comment?.trim() ? ` # ${entry.comment.trim()}` : ''
      outLines.push(`${entry.key} = ${formatTomlScalar(entry)}${cmt}`)
    }
  }

  while (outLines.length > 0 && outLines[outLines.length - 1] === '' && trailingNewline) {
    outLines.pop()
  }
  const body = outLines.join(eol)
  if (!body) return ''
  return trailingNewline ? body + eol : body
}
