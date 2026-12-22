import { toContentWidth, type ContentWidth } from '@/lib/contentWidth'
import { isMap, isPair, isScalar, isSeq, parseDocument, type Document } from 'yaml'

const FRONTMATTER_SPLIT_RE = /^(---\r?\n([\s\S]*?)\r?\n---(\r?\n|$))/

export interface FrontmatterCustomField {
  key: string
  valueType: 'string' | 'number' | 'boolean' | 'list'
  value: string | number | boolean | string[]
}

export interface EditableFrontmatter {
  hasFrontmatter: boolean
  rawHead: string
  eol: '\n' | '\r\n'
  parseError: string | null
  title: string
  subtitle: string
  icon: string
  cover: string
  width: ContentWidth | ''
  customFields: FrontmatterCustomField[]
  protectedKeys: string[]
}

export interface SplitFrontmatterResult {
  hasFrontmatter: boolean
  rawHead: string
  yamlText: string
  body: string
  eol: '\n' | '\r\n'
}

const CORE_KEYS = new Set(['title', 'subtitle', 'description', 'summary', 'icon', 'emoji', 'cover', 'banner', 'width'])

export function splitMarkdownFrontmatter(markdown: string): SplitFrontmatterResult {
  const m = markdown.match(FRONTMATTER_SPLIT_RE)
  if (!m) {
    const eol = markdown.includes('\r\n') ? '\r\n' : '\n'
    return {
      hasFrontmatter: false,
      rawHead: '',
      yamlText: '',
      body: markdown,
      eol,
    }
  }
  const rawHead = m[1]!
  const yamlText = m[2]!
  const eol = rawHead.includes('\r\n') ? '\r\n' : '\n'
  return {
    hasFrontmatter: true,
    rawHead,
    yamlText,
    body: markdown.slice(rawHead.length),
    eol,
  }
}

export function isSafeFrontmatterCover(value: string): boolean {
  const trimmed = value.trim()
  if (!trimmed) return true
  return (
    trimmed.startsWith('https://') ||
    trimmed.startsWith('http://') ||
    trimmed.startsWith('kanri-node://') ||
    trimmed.startsWith('linear-gradient(')
  )
}

function getStringValue(doc: Document, keys: string[]): string {
  for (const k of keys) {
    const v = doc.get(k)
    if (typeof v === 'string' && v.trim()) return v
    if (typeof v === 'number' || typeof v === 'boolean') return String(v)
  }
  return ''
}

export function parseEditableFrontmatter(markdown: string): EditableFrontmatter {
  const split = splitMarkdownFrontmatter(markdown)
  if (!split.hasFrontmatter) {
    return {
      hasFrontmatter: false,
      rawHead: '',
      eol: split.eol,
      parseError: null,
      title: '',
      subtitle: '',
      icon: '',
      cover: '',
      width: '',
      customFields: [],
      protectedKeys: [],
    }
  }

  const doc = parseDocument(split.yamlText, { keepSourceTokens: true })
  if (doc.errors.length > 0) {
    return {
      hasFrontmatter: true,
      rawHead: split.rawHead,
      eol: split.eol,
      parseError: doc.errors[0]!.message,
      title: '',
      subtitle: '',
      icon: '',
      cover: '',
      width: '',
      customFields: [],
      protectedKeys: [],
    }
  }

  const customFields: FrontmatterCustomField[] = []
  const protectedKeys: string[] = []

  if (isMap(doc.contents)) {
    for (const item of doc.contents.items) {
      if (!isPair(item) || !isScalar(item.key)) continue
      const keyStr = String(item.key.value ?? '')
      if (!keyStr) continue
      const lower = keyStr.toLowerCase()
      if (CORE_KEYS.has(lower)) continue

      const valNode = item.value
      if (isScalar(valNode)) {
        const val = valNode.value
        if (typeof val === 'boolean') {
          customFields.push({ key: keyStr, valueType: 'boolean', value: val })
        } else if (typeof val === 'number') {
          customFields.push({ key: keyStr, valueType: 'number', value: val })
        } else {
          customFields.push({ key: keyStr, valueType: 'string', value: val == null ? '' : String(val) })
        }
      } else if (
        isSeq(valNode) &&
        valNode.items.every((el) => isScalar(el) && typeof el.value !== 'object')
      ) {
        customFields.push({
          key: keyStr,
          valueType: 'list',
          value: valNode.items.map((el) => (isScalar(el) && el.value != null ? String(el.value) : '')),
        })
      } else {
        protectedKeys.push(keyStr)
      }
    }
  }

  const rawWidth = getStringValue(doc, ['width']).trim().toLowerCase()
  const width: ContentWidth | '' =
    rawWidth === 'reading' || rawWidth === 'wide' || rawWidth === 'full'
      ? toContentWidth(rawWidth)
      : ''

  return {
    hasFrontmatter: true,
    rawHead: split.rawHead,
    eol: split.eol,
    parseError: null,
    title: getStringValue(doc, ['title']),
    subtitle: getStringValue(doc, ['subtitle', 'description', 'summary']),
    icon: getStringValue(doc, ['icon', 'emoji']),
    cover: getStringValue(doc, ['cover', 'banner']),
    width,
    customFields,
    protectedKeys,
  }
}

function resolveExistingKey(doc: Document, candidates: string[], fallback: string): string {
  for (const k of candidates) {
    if (doc.has(k)) return k
  }
  return fallback
}

export interface FrontmatterUpdatePatch {
  title?: string
  subtitle?: string
  icon?: string
  cover?: string
  width?: ContentWidth | ''
  setCustom?: FrontmatterCustomField
  renameCustom?: { from: string; to: string }
  deleteKey?: string
  removeAll?: boolean
}

/**
 * Applies a minimal AST patch to the YAML frontmatter block, preserving all
 * existing comments, key ordering, and nested complex fields verbatim.
 */
export function applyFrontmatterPatch(
  currentRawHead: string,
  eol: '\n' | '\r\n',
  patch: FrontmatterUpdatePatch,
): string {
  if (patch.removeAll) {
    return ''
  }

  const split = splitMarkdownFrontmatter(currentRawHead)
  const doc: Document = split.hasFrontmatter
    ? parseDocument(split.yamlText, { keepSourceTokens: true })
    : parseDocument('{}', { keepSourceTokens: true })

  if (doc.errors.length > 0) {
    return currentRawHead
  }
  if (!isMap(doc.contents)) {
    doc.contents = doc.createNode({})
  }

  const setOrDelete = (candidates: string[], primary: string, nextVal: string | undefined) => {
    if (nextVal === undefined) return
    const key = resolveExistingKey(doc, candidates, primary)
    const trimmed = nextVal.trim()
    if (!trimmed) {
      doc.delete(key)
    } else {
      doc.set(key, nextVal)
    }
  }

  setOrDelete(['title'], 'title', patch.title)
  setOrDelete(['subtitle', 'description', 'summary'], 'subtitle', patch.subtitle)
  setOrDelete(['icon', 'emoji'], 'icon', patch.icon)
  setOrDelete(['cover', 'banner'], 'cover', patch.cover)
  if (patch.width !== undefined) {
    if (!patch.width) {
      doc.delete('width')
    } else {
      doc.set('width', patch.width)
    }
  }

  if (patch.renameCustom && patch.renameCustom.from !== patch.renameCustom.to) {
    const cleanTo = patch.renameCustom.to.trim()
    if (cleanTo && !doc.has(cleanTo) && isMap(doc.contents)) {
      for (const item of doc.contents.items) {
        if (isPair(item) && isScalar(item.key) && String(item.key.value) === patch.renameCustom.from) {
          item.key.value = cleanTo
          break
        }
      }
    }
  }

  if (patch.setCustom) {
    const k = patch.setCustom.key.trim()
    if (k) {
      doc.set(k, patch.setCustom.value)
    }
  }

  if (patch.deleteKey) {
    doc.delete(patch.deleteKey)
  }

  if (isMap(doc.contents) && doc.contents.items.length === 0) {
    return ''
  }

  const serialized = doc.toString({ lineWidth: 0 }).trimEnd()
  if (!serialized || serialized === '{}') {
    return ''
  }
  const normalizedYaml = serialized.replace(/\r?\n/g, eol)
  return `---${eol}${normalizedYaml}${eol}---${eol}`
}
