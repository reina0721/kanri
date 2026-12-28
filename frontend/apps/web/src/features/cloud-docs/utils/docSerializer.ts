import * as Y from 'yjs'
import type { CollabModality } from '../api'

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

export function isCollabModality(value: unknown): value is CollabModality {
  return value === 'page' || value === 'canvas' || value === 'sheet' || value === 'code'
}

export function primaryFieldForCollabMode(mode: CollabModality): CollabPrimaryField {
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

function getStringAttr(el: Y.XmlElement, key: string): string {
  const val = el.getAttribute(key)
  if (typeof val === 'string') return val
  if (typeof val === 'number' || typeof val === 'boolean') return String(val)
  return ''
}

function getIntAttr(el: Y.XmlElement, key: string, fallback: number): number {
  const val = el.getAttribute(key)
  if (typeof val === 'number' && Number.isFinite(val)) return Math.trunc(val)
  if (typeof val === 'string') {
    const parsed = Number.parseInt(val, 10)
    if (Number.isFinite(parsed)) return parsed
  }
  return fallback
}

function getBoolAttr(el: Y.XmlElement, key: string): boolean {
  const val = el.getAttribute(key)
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
    if (hasBold && hasItalic) str = `***${str}***`
    else if (hasBold) str = `**${str}**`
    else if (hasItalic) str = `*${str}*`
    if (hasStrike) str = `~~${str}~~`

    const linkVal = attrs.link
    if (linkVal != null && linkVal !== false) {
      let href = ''
      if (typeof linkVal === 'string') href = linkVal
      else if (typeof linkVal === 'object' && 'href' in linkVal) {
        const candidate = (linkVal as { href?: unknown }).href
        if (typeof candidate === 'string') href = candidate
      }
      if (href) str = `[${str}](${href})`
    }
    out += str
  }
  return out
}

function renderInlineChildren(el: Y.XmlElement): string {
  let out = ''
  for (const child of el.toArray()) {
    if (child instanceof Y.XmlText) {
      out += renderYTextInline(child)
    } else if (child instanceof Y.XmlElement) {
      if (child.nodeName === 'hardBreak') {
        out += '  \n'
      } else if (child.nodeName === 'inlineMath') {
        out += `$${getStringAttr(child, 'latex')}$`
      } else if (child.nodeName === 'wikiLink') {
        const target = getStringAttr(child, 'target')
        const anchor = getStringAttr(child, 'anchor')
        const alias = getStringAttr(child, 'alias')
        const base = anchor ? `${target}#${anchor}` : target
        out += alias ? `[[${base}|${alias}]]` : `[[${base}]]`
      } else if (child.nodeName === 'mentionChip') {
        const label = getStringAttr(child, 'label')
        const accountId = getStringAttr(child, 'accountId')
        out += accountId ? `@[${label}](kanri-user://${accountId})` : `@${label}`
      } else if (child.nodeName === 'image') {
        const alt = getStringAttr(child, 'alt')
        const src = getStringAttr(child, 'src')
        out += `![${alt}](${src})`
      } else {
        out += renderInlineChildren(child)
      }
    }
  }
  return out
}

function renderPlainChildren(el: Y.XmlElement): string {
  let out = ''
  for (const child of el.toArray()) {
    if (child instanceof Y.XmlText) out += child.toString()
    else if (child instanceof Y.XmlElement) out += renderPlainChildren(child)
  }
  return out
}

function renderContainerChildren(el: Y.XmlElement, listDepth: number): string {
  const parts: string[] = []
  for (const child of el.toArray()) {
    const rendered = renderXmlBlock(child, listDepth)
    if (rendered) parts.push(rendered)
  }
  return parts.join('\n\n')
}

function renderList(
  el: Y.XmlElement,
  ordered: boolean,
  isTask: boolean,
  start: number,
  depth: number,
): string {
  const indent = '  '.repeat(depth)
  const lines: string[] = []
  let num = start
  for (const item of el.toArray()) {
    if (!(item instanceof Y.XmlElement)) continue
    const prefix = isTask
      ? `- [${getBoolAttr(item, 'checked') ? 'x' : ' '}] `
      : ordered
        ? `${num++}. `
        : '- '
    const itemChildren = item.toArray()
    if (itemChildren.length === 0) {
      lines.push(`${indent}${prefix}`)
      continue
    }
    const first = itemChildren[0]
    let firstLine = ''
    let restStart = 1
    if (first instanceof Y.XmlElement && first.nodeName === 'paragraph') {
      firstLine = renderInlineChildren(first)
    } else if (first instanceof Y.XmlText) {
      firstLine = renderYTextInline(first)
    } else {
      restStart = 0
    }
    lines.push(`${indent}${prefix}${firstLine}`)
    for (let i = restStart; i < itemChildren.length; i += 1) {
      const sub = renderXmlBlock(itemChildren[i], depth + 1)
      if (sub) {
        lines.push(sub)
      }
    }
  }
  return lines.join('\n')
}

function renderTable(el: Y.XmlElement): string {
  const rows: string[][] = []
  for (const rowNode of el.toArray()) {
    if (!(rowNode instanceof Y.XmlElement)) continue
    const cells: string[] = []
    for (const cellNode of rowNode.toArray()) {
      if (!(cellNode instanceof Y.XmlElement)) continue
      const text = renderContainerChildren(cellNode, 0)
        .replace(/\n+/g, ' ')
        .replace(/\|/g, '\\|')
        .trim()
      cells.push(text)
    }
    if (cells.length > 0) rows.push(cells)
  }
  if (rows.length === 0) return ''
  const cols = rows.reduce((maxCols, row) => Math.max(maxCols, row.length), 0)
  const padRow = (row: string[]) =>
    `| ${Array.from({ length: cols }, (_, i) => row[i] ?? '').join(' | ')} |`
  const sep = Array.from({ length: cols }, () => '---')
  return [padRow(rows[0]!), `| ${sep.join(' | ')} |`, ...rows.slice(1).map(padRow)].join('\n')
}

function renderXmlBlock(node: unknown, listDepth: number): string {
  if (node instanceof Y.XmlText) return renderYTextInline(node)
  if (!(node instanceof Y.XmlElement)) return ''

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
      const width = getStringAttr(node, 'width')
      return width ? `![${alt}](${src}){width=${width}}` : `![${alt}](${src})`
    }
    case 'bulletList':
      return renderList(node, false, false, 1, listDepth)
    case 'orderedList':
      return renderList(node, true, false, Math.max(1, getIntAttr(node, 'start', 1)), listDepth)
    case 'taskList':
      return renderList(node, false, true, 1, listDepth)
    case 'table':
      return renderTable(node)
    case 'callout': {
      const kind = (getStringAttr(node, 'kind') || 'note').toUpperCase()
      const title = getStringAttr(node, 'title')
      const inner = renderContainerChildren(node, listDepth)
      const head = title ? `> [!${kind}] ${title}` : `> [!${kind}]`
      if (!inner) return head
      return `${head}\n${inner
        .split('\n')
        .map((ln) => (ln.trim() ? `> ${ln}` : '>'))
        .join('\n')}`
    }
    case 'toggleDetails': {
      const summary = getStringAttr(node, 'summary') || 'Details'
      const inner = renderContainerChildren(node, listDepth)
      return `<details>\n<summary>${summary}</summary>\n\n${inner}\n\n</details>`
    }
    case 'mermaidBlock': {
      const code = getStringAttr(node, 'code') || renderPlainChildren(node)
      return `\`\`\`mermaid\n${code}\n\`\`\``
    }
    case 'blockMath': {
      const latex = getStringAttr(node, 'latex') || renderPlainChildren(node)
      return `$$\n${latex}\n$$`
    }
    case 'pollBlock': {
      const pollId = getStringAttr(node, 'pollId')
      const title = getStringAttr(node, 'title')
      return `<!-- kanri:poll ${JSON.stringify({ pollId, title })} -->`
    }
    case 'rawMarkdownBlock':
      return getStringAttr(node, 'raw') || renderPlainChildren(node)
    default:
      return renderContainerChildren(node, listDepth)
  }
}

export function serializePageDocToMarkdown(
  blocks: Y.XmlFragment,
  pageMeta: Y.Map<unknown>,
): string {
  const head = readPageFrontmatter(pageMeta)
  const children = blocks.toArray()
  if (children.length === 0) return head
  const renderedBlocks: string[] = []
  for (const child of children) {
    const rendered = renderXmlBlock(child, 0)
    if (rendered) renderedBlocks.push(rendered)
  }
  let body = renderedBlocks.join('\n\n')
  if (body && !body.endsWith('\n')) body += '\n'
  return head + body
}
