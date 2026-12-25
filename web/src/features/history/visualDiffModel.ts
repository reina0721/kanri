import type { DiffLine } from '@kanri/contracts-sdk'
import { diffArrays } from 'diff'
import type { StructuredConfigFormat } from '../editor/editorCapabilities'
import { flattenConfigEntries, parseStructuredConfig } from '../editor/config/configCodec'
import { formatIgnoreRuleEntry, parseIgnoreDocument } from '../editor/ignore/ignoreRulesCodec'
import { parseEditableFrontmatter, splitMarkdownFrontmatter } from '../editor/markdown/frontmatterModel'
import { parseTabularDocument } from '../editor/tabular/tabularCodec'

export function reconstructVersionsFromDiffLines(lines: DiffLine[]): {
  oldText: string
  newText: string
} {
  const oldLines: string[] = []
  const newLines: string[] = []
  for (const line of lines) {
    if (line.op === 'equal' || line.op === '=') {
      oldLines.push(line.text)
      newLines.push(line.text)
    } else if (line.op === 'delete' || line.op === '-') {
      oldLines.push(line.text)
    } else if (line.op === 'insert' || line.op === '+') {
      newLines.push(line.text)
    }
  }
  return {
    oldText: oldLines.join('\n'),
    newText: newLines.join('\n'),
  }
}

export interface InlineDiffSpan {
  op: 'equal' | 'delete' | 'insert'
  text: string
}

/**
 * CJK-aware inline tokenizer: splits Latin words, whitespace, punctuation, and
 * individual CJK ideographs so both English and Chinese/Japanese/Korean edits
 * highlight at natural human reading boundaries.
 */
function tokenizeForInlineDiff(text: string): string[] {
  const tokens = text.match(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]|[A-Za-z0-9_]+|\s+|[^\sA-Za-z0-9_\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g)
  return tokens ?? []
}

export function computeInlineTokenDiff(oldText: string, newText: string): InlineDiffSpan[] {
  const parts = diffArrays(tokenizeForInlineDiff(oldText), tokenizeForInlineDiff(newText))
  const spans: InlineDiffSpan[] = []
  for (const part of parts) {
    const joined = part.value.join('')
    if (!joined) continue
    const op: InlineDiffSpan['op'] = part.added ? 'insert' : part.removed ? 'delete' : 'equal'
    const last = spans[spans.length - 1]
    if (last && last.op === op) {
      last.text += joined
    } else {
      spans.push({ op, text: joined })
    }
  }
  return spans
}

export interface FrontmatterDeltaItem {
  key: string
  status: 'added' | 'removed' | 'modified'
  oldValue?: string
  newValue?: string
}

export interface MarkdownVisualBlockDiff {
  status: 'equal' | 'added' | 'removed' | 'modified'
  kind: 'heading' | 'code' | 'table' | 'quote' | 'list' | 'paragraph'
  oldBlock?: string
  newBlock?: string
  inlineSpans?: InlineDiffSpan[]
}

export interface MarkdownVisualDiffResult {
  frontmatterDeltas: FrontmatterDeltaItem[]
  blocks: MarkdownVisualBlockDiff[]
  stats: { added: number; removed: number; modified: number }
}

function classifyMdBlock(block: string): MarkdownVisualBlockDiff['kind'] {
  const t = block.trim()
  if (/^#{1,6}\s+/.test(t)) return 'heading'
  if (t.startsWith('```') || t.startsWith('$$')) return 'code'
  if (t.startsWith('|') && t.includes('\n')) return 'table'
  if (t.startsWith('>') || t.startsWith(':::')) return 'quote'
  if (/^(?:[-*+]|\d+\.)\s+/.test(t)) return 'list'
  return 'paragraph'
}

function segmentMarkdownBlocks(body: string): string[] {
  const lines = body.replace(/\r\n/g, '\n').split('\n')
  const blocks: string[] = []
  let buf: string[] = []
  let inFence = false
  let inMath = false

  const flush = () => {
    const joined = buf.join('\n').trim()
    if (joined) blocks.push(joined)
    buf = []
  }

  for (const ln of lines) {
    const trimmed = ln.trim()
    if (!inMath && trimmed.startsWith('```')) {
      if (!inFence) {
        flush()
        inFence = true
        buf.push(ln)
      } else {
        buf.push(ln)
        flush()
        inFence = false
      }
      continue
    }
    if (!inFence && trimmed === '$$') {
      if (!inMath) {
        flush()
        inMath = true
        buf.push(ln)
      } else {
        buf.push(ln)
        flush()
        inMath = false
      }
      continue
    }
    if (inFence || inMath) {
      buf.push(ln)
      continue
    }
    if (!trimmed) {
      flush()
      continue
    }
    if (/^#{1,6}\s+/.test(trimmed)) {
      flush()
      blocks.push(trimmed)
      continue
    }
    buf.push(ln)
  }
  flush()
  return blocks
}

function extractFlatFrontmatterMap(rawHead: string): Record<string, string> {
  if (!rawHead) return {}
  const meta = parseEditableFrontmatter(rawHead)
  if (meta.parseError) return {}
  const map: Record<string, string> = {}
  if (meta.title) map.title = meta.title
  if (meta.subtitle) map.subtitle = meta.subtitle
  if (meta.icon) map.icon = meta.icon
  if (meta.cover) map.cover = meta.cover
  if (meta.width) map.width = meta.width
  for (const cf of meta.customFields) {
    map[cf.key] = Array.isArray(cf.value) ? cf.value.join(', ') : String(cf.value)
  }
  return map
}

export function computeMarkdownVisualDiff(
  oldText: string,
  newText: string,
): MarkdownVisualDiffResult {
  const oldSplit = splitMarkdownFrontmatter(oldText)
  const newSplit = splitMarkdownFrontmatter(newText)
  const oldFm = extractFlatFrontmatterMap(oldSplit.rawHead)
  const newFm = extractFlatFrontmatterMap(newSplit.rawHead)

  const frontmatterDeltas: FrontmatterDeltaItem[] = []
  const fmKeys = Array.from(new Set([...Object.keys(oldFm), ...Object.keys(newFm)]))
  for (const key of fmKeys) {
    const a = oldFm[key]
    const b = newFm[key]
    if (a === undefined && b !== undefined) {
      frontmatterDeltas.push({ key, status: 'added', newValue: b })
    } else if (a !== undefined && b === undefined) {
      frontmatterDeltas.push({ key, status: 'removed', oldValue: a })
    } else if (a !== b) {
      frontmatterDeltas.push({ key, status: 'modified', oldValue: a, newValue: b })
    }
  }

  const oldBlocks = segmentMarkdownBlocks(oldSplit.body)
  const newBlocks = segmentMarkdownBlocks(newSplit.body)
  const rawParts = diffArrays(oldBlocks, newBlocks)

  const blocks: MarkdownVisualBlockDiff[] = []
  let added = 0
  let removed = 0
  let modified = 0

  let i = 0
  while (i < rawParts.length) {
    const cur = rawParts[i]!
    if (!cur.added && !cur.removed) {
      for (const blk of cur.value) {
        blocks.push({
          status: 'equal',
          kind: classifyMdBlock(blk),
          oldBlock: blk,
          newBlock: blk,
        })
      }
      i += 1
      continue
    }

    const removedList: string[] = []
    const addedList: string[] = []
    while (i < rawParts.length && rawParts[i]!.removed) {
      removedList.push(...rawParts[i]!.value)
      i += 1
    }
    while (i < rawParts.length && rawParts[i]!.added) {
      addedList.push(...rawParts[i]!.value)
      i += 1
    }

    const pairLen = Math.min(removedList.length, addedList.length)
    for (let k = 0; k < pairLen; k++) {
      const a = removedList[k]!
      const b = addedList[k]!
      const kind = classifyMdBlock(b)
      blocks.push({
        status: 'modified',
        kind,
        oldBlock: a,
        newBlock: b,
        inlineSpans: computeInlineTokenDiff(a, b),
      })
      modified += 1
    }
    for (let k = pairLen; k < removedList.length; k++) {
      const a = removedList[k]!
      blocks.push({ status: 'removed', kind: classifyMdBlock(a), oldBlock: a })
      removed += 1
    }
    for (let k = pairLen; k < addedList.length; k++) {
      const b = addedList[k]!
      blocks.push({ status: 'added', kind: classifyMdBlock(b), newBlock: b })
      added += 1
    }
  }

  return {
    frontmatterDeltas,
    blocks,
    stats: { added, removed, modified },
  }
}

export interface TabularDiffRow {
  status: 'equal' | 'added' | 'removed' | 'modified'
  oldRowNum?: number
  newRowNum?: number
  cells: Array<{
    oldVal?: string
    newVal?: string
    changed: boolean
  }>
}

export interface TabularVisualDiffResult {
  headers: string[]
  headersChanged: boolean
  oldHeaders: string[]
  rows: TabularDiffRow[]
  stats: { added: number; removed: number; modified: number }
}

export function computeTabularVisualDiff(
  oldText: string,
  newText: string,
  filename: string,
  mimeType?: string,
): TabularVisualDiffResult {
  const oldDoc = parseTabularDocument(oldText, filename, mimeType)
  const newDoc = parseTabularDocument(newText, filename, mimeType)
  const colCount = Math.max(oldDoc.headers.length, newDoc.headers.length)

  const pad = (arr: string[]) =>
    arr.length >= colCount
      ? arr.slice(0, colCount)
      : [...arr, ...Array.from({ length: colCount - arr.length }, () => '')]

  const headers = pad(newDoc.headers)
  const oldHeaders = pad(oldDoc.headers)
  const headersChanged = headers.some((h, idx) => h !== oldHeaders[idx])

  const oldSerialized = oldDoc.rows.map((r) => JSON.stringify(pad(r)))
  const newSerialized = newDoc.rows.map((r) => JSON.stringify(pad(r)))
  const parts = diffArrays(oldSerialized, newSerialized)

  const rows: TabularDiffRow[] = []
  let oldNum = 1
  let newNum = 1
  let added = 0
  let removed = 0
  let modified = 0

  let i = 0
  while (i < parts.length) {
    const cur = parts[i]!
    if (!cur.added && !cur.removed) {
      for (const s of cur.value) {
        const vals = JSON.parse(s) as string[]
        rows.push({
          status: 'equal',
          oldRowNum: oldNum++,
          newRowNum: newNum++,
          cells: vals.map((v) => ({ oldVal: v, newVal: v, changed: false })),
        })
      }
      i += 1
      continue
    }

    const delRows: string[][] = []
    const insRows: string[][] = []
    while (i < parts.length && parts[i]!.removed) {
      for (const s of parts[i]!.value) delRows.push(JSON.parse(s) as string[])
      i += 1
    }
    while (i < parts.length && parts[i]!.added) {
      for (const s of parts[i]!.value) insRows.push(JSON.parse(s) as string[])
      i += 1
    }

    const pairs = Math.min(delRows.length, insRows.length)
    for (let k = 0; k < pairs; k++) {
      const a = delRows[k]!
      const b = insRows[k]!
      rows.push({
        status: 'modified',
        oldRowNum: oldNum++,
        newRowNum: newNum++,
        cells: Array.from({ length: colCount }, (_, c) => ({
          oldVal: a[c] ?? '',
          newVal: b[c] ?? '',
          changed: (a[c] ?? '') !== (b[c] ?? ''),
        })),
      })
      modified += 1
    }
    for (let k = pairs; k < delRows.length; k++) {
      const a = delRows[k]!
      rows.push({
        status: 'removed',
        oldRowNum: oldNum++,
        cells: a.map((v) => ({ oldVal: v, changed: true })),
      })
      removed += 1
    }
    for (let k = pairs; k < insRows.length; k++) {
      const b = insRows[k]!
      rows.push({
        status: 'added',
        newRowNum: newNum++,
        cells: b.map((v) => ({ newVal: v, changed: true })),
      })
      added += 1
    }
  }

  return {
    headers,
    headersChanged,
    oldHeaders,
    rows,
    stats: { added, removed, modified },
  }
}

export interface ConfigDiffItem {
  path: string
  status: 'added' | 'removed' | 'modified' | 'equal'
  oldValue?: string
  newValue?: string
  type: string
  isSecret: boolean
}

export interface ConfigVisualDiffResult {
  ok: boolean
  error?: string
  items: ConfigDiffItem[]
  stats: { added: number; removed: number; modified: number }
}

export function computeConfigVisualDiff(
  oldText: string,
  newText: string,
  format: StructuredConfigFormat,
): ConfigVisualDiffResult {
  const oldParsed = parseStructuredConfig(format, oldText)
  const newParsed = parseStructuredConfig(format, newText)
  if (!oldParsed.ok || !newParsed.ok) {
    return {
      ok: false,
      error: oldParsed.error || newParsed.error || 'Parse error',
      items: [],
      stats: { added: 0, removed: 0, modified: 0 },
    }
  }

  const oldMap = new Map(flattenConfigEntries(oldParsed.nodes).map((e) => [e.path, e]))
  const newMap = new Map(flattenConfigEntries(newParsed.nodes).map((e) => [e.path, e]))
  const allPaths = Array.from(new Set([...oldMap.keys(), ...newMap.keys()]))

  const items: ConfigDiffItem[] = []
  let added = 0
  let removed = 0
  let modified = 0

  for (const path of allPaths) {
    const a = oldMap.get(path)
    const b = newMap.get(path)
    if (!a && b) {
      items.push({
        path,
        status: 'added',
        newValue: b.value,
        type: b.type,
        isSecret: b.isSecret,
      })
      added += 1
    } else if (a && !b) {
      items.push({
        path,
        status: 'removed',
        oldValue: a.value,
        type: a.type,
        isSecret: a.isSecret,
      })
      removed += 1
    } else if (a && b) {
      const changed = a.value !== b.value || a.type !== b.type
      if (changed) modified += 1
      items.push({
        path,
        status: changed ? 'modified' : 'equal',
        oldValue: a.value,
        newValue: b.value,
        type: b.type,
        isSecret: a.isSecret || b.isSecret,
      })
    }
  }

  return { ok: true, items, stats: { added, removed, modified } }
}

export interface IgnoreDiffItem {
  status: 'added' | 'removed' | 'equal'
  raw: string
  negated: boolean
  dirOnly: boolean
  rootAnchored: boolean
  pattern: string
}

export interface IgnoreVisualDiffResult {
  items: IgnoreDiffItem[]
  stats: { added: number; removed: number; modified: number }
}

export function computeIgnoreVisualDiff(
  oldText: string,
  newText: string,
): IgnoreVisualDiffResult {
  const oldRules = parseIgnoreDocument(oldText).entries.filter((e) => e.kind === 'rule')
  const newRules = parseIgnoreDocument(newText).entries.filter((e) => e.kind === 'rule')

  const oldRaw = oldRules.map((r) => formatIgnoreRuleEntry(r).trim())
  const newRaw = newRules.map((r) => formatIgnoreRuleEntry(r).trim())

  const oldByRaw = new Map(oldRules.map((r) => [formatIgnoreRuleEntry(r).trim(), r]))
  const newByRaw = new Map(newRules.map((r) => [formatIgnoreRuleEntry(r).trim(), r]))

  const parts = diffArrays(oldRaw, newRaw)
  const items: IgnoreDiffItem[] = []
  let added = 0
  let removed = 0

  for (const part of parts) {
    for (const raw of part.value) {
      const src = part.added ? newByRaw.get(raw) : oldByRaw.get(raw)
      const status: IgnoreDiffItem['status'] = part.added
        ? 'added'
        : part.removed
          ? 'removed'
          : 'equal'
      if (status === 'added') added += 1
      if (status === 'removed') removed += 1
      items.push({
        status,
        raw,
        negated: Boolean(src?.negated),
        dirOnly: Boolean(src?.dirOnly),
        rootAnchored: Boolean(src?.rootAnchored),
        pattern: src?.pattern ?? raw,
      })
    }
  }

  return { items, stats: { added, removed, modified: 0 } }
}
