import type { CollabDocMode } from '@/lib/api/collab'
import * as Y from 'yjs'

export const COLLAB_FIELD_BLOCKS = 'blocks' as const
export const COLLAB_FIELD_PAGE_META = 'pageMeta' as const
export const COLLAB_FIELD_ANNOTATIONS = 'annotations' as const
export const COLLAB_FIELD_CANVAS = 'canvas' as const
export const COLLAB_FIELD_SHEETS = 'sheets' as const
export const COLLAB_FIELD_CODEMIRROR = 'codemirror' as const

export type CollabPrimaryField =
  | typeof COLLAB_FIELD_BLOCKS
  | typeof COLLAB_FIELD_CANVAS
  | typeof COLLAB_FIELD_SHEETS
  | typeof COLLAB_FIELD_CODEMIRROR

export function isCollabDocMode(value: unknown): value is CollabDocMode {
  return value === 'page' || value === 'canvas' || value === 'sheet' || value === 'code'
}

export function primaryFieldForCollabMode(mode: CollabDocMode): CollabPrimaryField {
  switch (mode) {
    case 'page':
      return COLLAB_FIELD_BLOCKS
    case 'canvas':
      return COLLAB_FIELD_CANVAS
    case 'sheet':
      return COLLAB_FIELD_SHEETS
    case 'code':
      return COLLAB_FIELD_CODEMIRROR
  }
}

/**
 * Reads optional YAML frontmatter from Y.Map("pageMeta").
 * Prefers the canonical backend key ("frontmatter") and falls back to
 * "frontmatterRaw" for editor compatibility.
 */
export function readPageFrontmatter(pageMeta: Y.Map<unknown>): string {
  const canonical = pageMeta.get('frontmatter')
  if (typeof canonical === 'string' && canonical.length > 0) {
    return canonical.endsWith('\n') ? canonical : `${canonical}\n`
  }
  const compat = pageMeta.get('frontmatterRaw')
  if (typeof compat === 'string' && compat.length > 0) {
    return compat.endsWith('\n') ? compat : `${compat}\n`
  }
  return ''
}

function getAttr(el: Y.XmlElement, key: string): unknown {
  return el.getAttribute(key)
}

function getStringAttr(el: Y.XmlElement, key: string): string {
  const val = getAttr(el, key)
  if (typeof val === 'string') return val
  if (typeof val === 'number' || typeof val === 'boolean') return String(val)
  return ''
}

function getIntAttr(el: Y.XmlElement, key: string, fallback: number): number {
  const val = getAttr(el, key)
  if (typeof val === 'number' && Number.isFinite(val)) return Math.trunc(val)
  if (typeof val === 'string') {
    const parsed = Number.parseInt(val, 10)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

function getBoolAttr(el: Y.XmlElement, key: string): boolean {
  const val = getAttr(el, key)
  if (typeof val === 'boolean') return val
  if (typeof val === 'string') return val.toLowerCase() === 'true'
  return false
}

function renderYTextInline(txt: Y.XmlText): string {
  const deltas = txt.toDelta() as Array<{
    insert?: unknown
    attributes?: Record<string, unknown>
  }>
  let out = ''
  for (const delta of deltas) {
    if (typeof delta.insert !== 'string' || delta.insert.length === 0) continue
    let str = delta.insert
    const attrs = delta.attributes
    if (!attrs || Object.keys(attrs).length === 0) {
      out += str
      continue
    }
    if (attrs.code != null && attrs.code !== false) {
      str = `\`${str}\``
    }
    const hasBold = attrs.bold != null && attrs.bold !== false
    const hasItalic = attrs.italic != null && attrs.italic !== false
    const hasStrike = attrs.strike != null && attrs.strike !== false
    if (hasBold && hasItalic) {
      str = `***${str}***`
    } else if (hasBold) {
      str = `**${str}**`
    } else if (hasItalic) {
      str = `*${str}*`
    }
    if (hasStrike) {
      str = `~~${str}~~`
    }
    const linkVal = attrs.link
    if (linkVal != null && linkVal !== false) {
      let href = ''
      if (typeof linkVal === 'string') {
        href = linkVal
      } else if (typeof linkVal === 'object' && 'href' in linkVal) {
        const candidate = (linkVal as { href?: unknown }).href
        if (typeof candidate === 'string') href = candidate
      }
      if (href) {
        str = `[${str}](${href})`
      }
    }
    out += str
  }
  return out
}

function renderPlainChildren(frag: Y.XmlFragment): string {
  let out = ''
  for (const child of frag.toArray()) {
    if (child instanceof Y.XmlText) {
      out += child.toString()
    } else if (child instanceof Y.XmlElement) {
      out += renderPlainChildren(child)
    }
  }
  return out
}

function renderInlineChildren(frag: Y.XmlFragment): string {
  let out = ''
  for (const child of frag.toArray()) {
    if (child instanceof Y.XmlText) {
      out += renderYTextInline(child)
    } else if (child instanceof Y.XmlElement) {
      switch (child.nodeName) {
        case 'hardBreak':
          out += '  \n'
          break
        case 'image': {
          const src = getStringAttr(child, 'src')
          const alt = getStringAttr(child, 'alt')
          out += `![${alt}](${src})`
          break
        }
        case 'wikiLink': {
          const target = getStringAttr(child, 'target')
          const alias = getStringAttr(child, 'alias')
          out += alias && alias !== target ? `[[${target}|${alias}]]` : `[[${target}]]`
          break
        }
        case 'mention': {
          const id = getStringAttr(child, 'id')
          const label = getStringAttr(child, 'label')
          const kind = getStringAttr(child, 'kind') || 'user'
          out += `@[${label}](${kind}:${id})`
          break
        }
        case 'inlineMath': {
          const latex = getStringAttr(child, 'latex')
          out += `$${latex}$`
          break
        }
        default:
          out += renderInlineChildren(child)
          break
      }
    }
  }
  return out
}

function renderContainerChildren(frag: Y.XmlFragment, listDepth: number): string {
  const parts: string[] = []
  for (const child of frag.toArray()) {
    const rendered = renderXmlBlock(child, listDepth)
    if (rendered) parts.push(rendered)
  }
  return parts.join('\n\n')
}

function renderList(
  frag: Y.XmlFragment,
  ordered: boolean,
  task: boolean,
  start: number,
  depth: number,
): string {
  const indent = '  '.repeat(depth)
  const lines: string[] = []
  let idx = start
  for (const child of frag.toArray()) {
    if (!(child instanceof Y.XmlElement)) continue
    let prefix = '- '
    if (task) {
      prefix = getBoolAttr(child, 'checked') ? '- [x] ' : '- [ ] '
    } else if (ordered) {
      prefix = `${idx}. `
      idx += 1
    }
    const itemLines: string[] = []
    for (const sub of child.toArray()) {
      if (
        sub instanceof Y.XmlElement &&
        (sub.nodeName === 'bulletList' ||
          sub.nodeName === 'orderedList' ||
          sub.nodeName === 'taskList')
      ) {
        itemLines.push(renderXmlBlock(sub, depth + 1))
      } else {
        const rendered = renderXmlBlock(sub, depth)
        if (rendered) {
          itemLines.push(
            itemLines.length === 0 ? `${indent}${prefix}${rendered}` : `${indent}  ${rendered}`,
          )
        }
      }
    }
    if (itemLines.length === 0) {
      itemLines.push(`${indent}${prefix}`)
    }
    lines.push(itemLines.join('\n'))
  }
  return lines.join('\n')
}

function renderTable(frag: Y.XmlFragment): string {
  const rows: string[][] = []
  for (const rowNode of frag.toArray()) {
    if (!(rowNode instanceof Y.XmlElement)) continue
    const cells: string[] = []
    for (const cellNode of rowNode.toArray()) {
      if (!(cellNode instanceof Y.XmlElement)) continue
      const cellText = renderContainerChildren(cellNode, 0)
        .replace(/\n/g, ' ')
        .replace(/\|/g, '\\|')
        .trim()
      cells.push(cellText)
    }
    if (cells.length > 0) rows.push(cells)
  }
  if (rows.length === 0) return ''
  const cols = rows.reduce((maxCols, row) => Math.max(maxCols, row.length), 0)
  const padRow = (row: string[]) => {
    const padded = Array.from({ length: cols }, (_, i) => row[i] ?? '')
    return `| ${padded.join(' | ')} |`
  }
  const sep = Array.from({ length: cols }, () => '---')
  return [padRow(rows[0]!), `| ${sep.join(' | ')} |`, ...rows.slice(1).map(padRow)].join('\n')
}

function renderXmlBlock(node: unknown, listDepth: number): string {
  if (node instanceof Y.XmlText) {
    return renderYTextInline(node)
  }
  if (!(node instanceof Y.XmlElement)) {
    return ''
  }
  switch (node.nodeName) {
    case 'heading': {
      const level = Math.min(6, Math.max(1, getIntAttr(node, 'level', 1)))
      return `${'#'.repeat(level)} ${renderInlineChildren(node)}`
    }
    case 'paragraph':
      return renderInlineChildren(node)
    case 'blockquote': {
      const inner = renderContainerChildren(node, listDepth)
      if (!inner) return '>'
      return inner
        .split('\n')
        .map((line) => `> ${line}`)
        .join('\n')
    }
    case 'codeBlock': {
      const lang = getStringAttr(node, 'language')
      const code = renderPlainChildren(node)
      const fence = code.includes('```') ? '~~~~' : '```'
      return `${fence}${lang}\n${code}\n${fence}`
    }
    case 'horizontalRule':
      return '---'
    case 'image': {
      const src = getStringAttr(node, 'src')
      const alt = getStringAttr(node, 'alt')
      return `![${alt}](${src})`
    }
    case 'bulletList':
      return renderList(node, false, false, 1, listDepth)
    case 'orderedList': {
      const start = Math.max(1, getIntAttr(node, 'start', 1))
      return renderList(node, true, false, start, listDepth)
    }
    case 'taskList':
      return renderList(node, false, true, 1, listDepth)
    case 'table':
      return renderTable(node)
    case 'callout': {
      const kind = getStringAttr(node, 'kind') || 'info'
      const title = getStringAttr(node, 'title')
      const inner = renderContainerChildren(node, listDepth)
      const header = title
        ? `:::callout{kind="${kind}" title="${title.replace(/"/g, "'")}"}`
        : `:::callout{kind="${kind}"}`
      return `${header}\n${inner}\n:::`
    }
    case 'columns': {
      const cols: string[] = []
      for (const colNode of node.toArray()) {
        if (colNode instanceof Y.XmlElement) {
          cols.push(`:::column\n${renderContainerChildren(colNode, listDepth)}\n:::`)
        }
      }
      return `:::columns\n${cols.join('\n')}\n:::`
    }
    case 'details': {
      const summary = getStringAttr(node, 'summary')
      const inner = renderContainerChildren(node, listDepth)
      return `:::toggle{summary=${JSON.stringify(summary)}}\n${inner}\n:::`
    }
    case 'mermaidBlock': {
      const code = getStringAttr(node, 'code') || renderPlainChildren(node)
      return `\`\`\`mermaid\n${code}\n\`\`\``
    }
    case 'mathBlock': {
      const latex = getStringAttr(node, 'latex') || renderPlainChildren(node)
      return `$$\n${latex}\n$$`
    }
    case 'rawSpecialBlock': {
      const raw = getStringAttr(node, 'raw')
      return raw || renderPlainChildren(node)
    }
    case 'databaseView':
    case 'syncedBlock':
    case 'whiteboardBlock':
    case 'pollBlock':
    case 'bookmark':
    case 'templateButton':
      return `:::${node.nodeName} ${JSON.stringify(node.getAttributes())}\n:::`
    default:
      return renderContainerChildren(node, listDepth)
  }
}

/**
 * Serializes a Cloud Docs Y.Doc ("blocks" XmlFragment + "pageMeta" Map) into
 * canonical Markdown matching domains/collab/engine/internal/materializer.
 */
export function serializePageDocToMarkdown(
  blocks: Y.XmlFragment,
  pageMeta: Y.Map<unknown>,
): string {
  const head = readPageFrontmatter(pageMeta)
  const children = blocks.toArray()
  if (children.length === 0) {
    return head
  }
  const renderedBlocks: string[] = []
  for (const child of children) {
    const rendered = renderXmlBlock(child, 0)
    if (rendered) renderedBlocks.push(rendered)
  }
  let body = renderedBlocks.join('\n\n')
  if (body && !body.endsWith('\n')) {
    body += '\n'
  }
  return head + body
}

/**
 * Deterministically serializes a structured Y.Map ("canvas" or "sheets") to JSON.
 */
export function serializeYMapToJson(map: Y.Map<unknown>): string {
  const keys = Array.from(map.keys()).sort()
  if (keys.length === 0) return ''
  const out: Record<string, unknown> = {}
  for (const key of keys) {
    const val = map.get(key)
    if (val === undefined || val === null) continue
    if (typeof val === 'string') {
      const trimmed = val.trim()
      if (trimmed.length > 0) {
        try {
          out[key] = JSON.parse(trimmed)
          continue
        } catch {
          // Keep non-JSON string as-is
        }
      }
    }
    out[key] = val
  }
  return JSON.stringify(out)
}
