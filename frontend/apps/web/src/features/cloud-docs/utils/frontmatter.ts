import { Document, isMap, isPair, isScalar, isSeq, parseDocument } from 'yaml'

export type DocStageWidth = 'reading' | 'wide' | 'full'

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
  width: DocStageWidth | ''
  customFields: FrontmatterCustomField[]
  protectedKeys: string[]
}

export interface FrontmatterUpdatePatch {
  title?: string
  subtitle?: string
  icon?: string
  cover?: string
  width?: DocStageWidth | ''
  customFields?: FrontmatterCustomField[]
}

export interface SplitFrontmatterResult {
  hasFrontmatter: boolean
  rawHead: string
  yamlText: string
  body: string
  eol: '\n' | '\r\n'
}

export const COVER_GRADIENT_PRESETS: Array<{ id: string; label: string; value: string }> = [
  {
    id: 'mist',
    label: 'Mist',
    value: 'linear-gradient(120deg, #e0ecff 0%, #f5f3ff 55%, #fce7f3 100%)',
  },
  {
    id: 'sakura',
    label: 'Sakura',
    value: 'linear-gradient(120deg, #ffe4ec 0%, #ffd6e7 50%, #fff1f5 100%)',
  },
  {
    id: 'sage',
    label: 'Sage',
    value: 'linear-gradient(120deg, #d1fae5 0%, #e0f2fe 60%, #eff6ff 100%)',
  },
  {
    id: 'sunset',
    label: 'Sunset',
    value: 'linear-gradient(120deg, #ffedd5 0%, #fde68a 45%, #fbcfe8 100%)',
  },
  {
    id: 'ocean',
    label: 'Ocean',
    value: 'linear-gradient(120deg, #1d4ed8 0%, #2563eb 50%, #0ea5e9 100%)',
  },
  {
    id: 'slate',
    label: 'Slate',
    value: 'linear-gradient(120deg, #1e293b 0%, #334155 55%, #475569 100%)',
  },
]

export const PAGE_ICON_PRESETS = [
  '📄', '📝', '📚', '✨', '🚀', '💡', '🎯', '🧩',
  '📐', '🔬', '🛠️', '⚙️', '📊', '🗺️', '🌿', '🌸',
  '🔥', '⚡', '🔒', '🏷️', '💬', '📅', '🎨', '🌟',
] as const

const FRONTMATTER_SPLIT_RE = /^(---\r?\n([\s\S]*?)\r?\n---(\r?\n|$))/
const NBSP_ONLY_LINE_RE = /^[ \t]*(?:&nbsp;|\u00a0|&#160;|&#xA0;)+[ \t]*$/i
const FENCE_LINE_RE = /^[ \t]*(`{3,}|~{3,})/

/**
 * Strips standalone `&nbsp;` / non-breaking-space placeholder lines produced by rich-text
 * serializers back into clean blank lines while leaving fenced code blocks untouched.
 */
export function cleanMarkdownArtifacts(markdown: string): string {
  if (!markdown || (!markdown.includes('&nbsp;') && !markdown.includes('\u00a0') && !markdown.includes('&#160;') && !markdown.includes('&#xA0;'))) {
    return markdown
  }
  const eol = markdown.includes('\r\n') ? '\r\n' : '\n'
  const lines = markdown.split(/\r?\n/)
  let activeFence: { char: string; len: number } | null = null
  let changed = false

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i]!
    const fenceMatch = FENCE_LINE_RE.exec(line)
    if (fenceMatch) {
      const marker = fenceMatch[1]!
      const char = marker[0]!
      if (!activeFence) {
        activeFence = { char, len: marker.length }
      } else if (activeFence.char === char && marker.length >= activeFence.len && line.trim() === marker) {
        activeFence = null
      }
      continue
    }
    if (activeFence) continue
    if (NBSP_ONLY_LINE_RE.test(line)) {
      lines[i] = ''
      changed = true
    }
  }

  return changed ? lines.join(eol) : markdown
}
const CORE_KEYS = new Set([
  'title',
  'subtitle',
  'description',
  'summary',
  'icon',
  'emoji',
  'cover',
  'banner',
  'width',
])

export function splitMarkdownFrontmatter(markdown: string): SplitFrontmatterResult {
  const m = markdown.match(FRONTMATTER_SPLIT_RE)
  if (!m) {
    const eol = markdown.includes('\r\n') ? '\r\n' : '\n'
    return {
      hasFrontmatter: false,
      rawHead: '',
      yamlText: '',
      body: cleanMarkdownArtifacts(markdown),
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
    body: cleanMarkdownArtifacts(markdown.slice(rawHead.length)),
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

function getDocString(doc: Document, keys: string[]): string {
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
      if (!keyStr || CORE_KEYS.has(keyStr.toLowerCase())) continue
      const valNode = item.value
      if (isScalar(valNode)) {
        const val = valNode.value
        if (typeof val === 'boolean') {
          customFields.push({ key: keyStr, valueType: 'boolean', value: val })
        } else if (typeof val === 'number') {
          customFields.push({ key: keyStr, valueType: 'number', value: val })
        } else {
          customFields.push({
            key: keyStr,
            valueType: 'string',
            value: val == null ? '' : String(val),
          })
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

  const rawWidth = getDocString(doc, ['width']).trim().toLowerCase()
  const width: DocStageWidth | '' =
    rawWidth === 'reading' || rawWidth === 'wide' || rawWidth === 'full' ? rawWidth : ''

  return {
    hasFrontmatter: true,
    rawHead: split.rawHead,
    eol: split.eol,
    parseError: null,
    title: getDocString(doc, ['title']),
    subtitle: getDocString(doc, ['subtitle', 'description', 'summary']),
    icon: getDocString(doc, ['icon', 'emoji']),
    cover: getDocString(doc, ['cover', 'banner']),
    width,
    customFields,
    protectedKeys,
  }
}

function resolveKey(doc: Document, candidates: string[], fallback: string): string {
  for (const k of candidates) {
    if (doc.has(k)) return k
  }
  return fallback
}

export function serializeFrontmatter(
  fields: Record<string, unknown>,
  eol: '\n' | '\r\n' = '\n',
): string {
  const entries = Object.entries(fields).filter(([, value]) => {
    if (value === undefined || value === null) return false
    if (typeof value === 'string') return value.trim().length > 0
    return true
  })
  if (entries.length === 0) return ''

  const doc = new Document({})
  if (isMap(doc.contents)) {
    doc.contents.flow = false
  }
  for (const [key, value] of entries) {
    const trimmedKey = key.trim()
    if (!trimmedKey) continue
    doc.set(trimmedKey, typeof value === 'string' ? value.trim() : value)
  }

  if (!isMap(doc.contents) || doc.contents.items.length === 0) {
    return ''
  }

  const serialized = doc.toString({ lineWidth: 0 }).trimEnd().replace(/\r?\n/g, eol)
  return `---${eol}${serialized}${eol}---${eol}`
}

export function applyFrontmatterPatch(
  rawHead: string,
  eol: '\n' | '\r\n',
  patch: FrontmatterUpdatePatch,
): string {
  const split = splitMarkdownFrontmatter(rawHead)
  const doc = split.hasFrontmatter
    ? parseDocument(split.yamlText, { keepSourceTokens: true })
    : new Document({})

  if (doc.errors.length > 0) {
    return rawHead
  }

  if (isMap(doc.contents)) {
    // Always enforce clean block-style YAML (`key: value`) rather than flow-style (`{ key: value }`).
    doc.contents.flow = false
  }

  const setOrDel = (key: string, val: string | undefined) => {
    if (val === undefined) return
    const trimmed = val.trim()
    if (!trimmed) doc.delete(key)
    else doc.set(key, trimmed)
  }

  if (patch.title !== undefined) {
    setOrDel(resolveKey(doc, ['title'], 'title'), patch.title)
  }
  if (patch.subtitle !== undefined) {
    setOrDel(resolveKey(doc, ['subtitle', 'description', 'summary'], 'subtitle'), patch.subtitle)
  }
  if (patch.icon !== undefined) {
    setOrDel(resolveKey(doc, ['icon', 'emoji'], 'icon'), patch.icon)
  }
  if (patch.cover !== undefined) {
    const clean = patch.cover.trim()
    if (!clean || isSafeFrontmatterCover(clean)) {
      setOrDel(resolveKey(doc, ['cover', 'banner'], 'cover'), clean)
    }
  }
  if (patch.width !== undefined) {
    setOrDel('width', patch.width)
  }
  if (patch.customFields !== undefined) {
    if (isMap(doc.contents)) {
      const protectedSet = new Set<string>()
      for (const item of doc.contents.items) {
        if (!isPair(item) || !isScalar(item.key)) continue
        const keyStr = String(item.key.value ?? '')
        if (!keyStr || CORE_KEYS.has(keyStr.toLowerCase())) continue
        const isSimple =
          isScalar(item.value) ||
          (isSeq(item.value) &&
            item.value.items.every((el) => isScalar(el) && typeof el.value !== 'object'))
        if (!isSimple) protectedSet.add(keyStr)
      }
      const existingKeys = doc.contents.items
        .filter((it) => isPair(it) && isScalar(it.key))
        .map((it) => String((it as { key: { value: unknown } }).key.value ?? ''))
      for (const k of existingKeys) {
        if (k && !CORE_KEYS.has(k.toLowerCase()) && !protectedSet.has(k)) {
          doc.delete(k)
        }
      }
    }
    for (const f of patch.customFields) {
      const k = f.key.trim()
      if (!k || CORE_KEYS.has(k.toLowerCase())) continue
      doc.set(k, f.value)
    }
  }

  if (!isMap(doc.contents) || doc.contents.items.length === 0) {
    return ''
  }

  const serialized = doc.toString({ lineWidth: 0 }).trimEnd().replace(/\r?\n/g, eol)
  return `---${eol}${serialized}${eol}---${eol}`
}

// ---------------------------------------------------------------------------
// Reading stats (CJK + Latin), TOC headings, Doc Tasks, Presentation Slides
// ---------------------------------------------------------------------------

export interface ReadingStats {
  words: number
  cjkChars: number
  latinWords: number
  minutes: number
}

export function computeReadingStats(markdown: string): ReadingStats {
  const { body } = splitMarkdownFrontmatter(markdown)
  const stripped = body
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`[^`]*`/g, ' ')
    .replace(/!\[[^\]]*\]\([^)]*\)/g, ' ')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/[#>*_~|-]+/g, ' ')
  const cjkChars = stripped.match(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g)?.length ?? 0
  const latinWords = stripped
    .replace(/[\u4e00-\u9fff\u3040-\u30ff\uac00-\ud7af]/g, ' ')
    .trim()
    .split(/\s+/)
    .filter(Boolean).length
  const words = cjkChars + latinWords
  // Typical reading speed: ~300 CJK chars/min or ~220 Latin words/min
  const rawMinutes = cjkChars / 300 + latinWords / 220
  const minutes = Math.max(1, Math.ceil(rawMinutes))
  return { words, cjkChars, latinWords, minutes }
}

export interface TocHeadingItem {
  id: string
  level: number
  text: string
  index: number
}

export function slugifyHeading(text: string): string {
  return (
    text
      .trim()
      .toLowerCase()
      .replace(/[^\p{L}\p{N}\s-]/gu, '')
      .replace(/\s+/g, '-')
      .slice(0, 64) || 'section'
  )
}

export function extractTocHeadings(markdown: string): TocHeadingItem[] {
  const { body } = splitMarkdownFrontmatter(markdown)
  const lines = body.replace(/\r\n/g, '\n').split('\n')
  const items: TocHeadingItem[] = []
  const seen = new Map<string, number>()
  let inFence = false

  for (const line of lines) {
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence
      continue
    }
    if (inFence) continue
    const match = /^(#{1,4})\s+(.+?)\s*#*$/.exec(line)
    if (!match) continue
    const level = match[1]!.length
    const cleanText = match[2]!
      .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
      .replace(/\[\[([^[\]|]+)(?:\|([^[\]]+))?\]\]/g, (_, target, alias) => alias || target)
      .replace(/[*_`~]/g, '')
      .trim()
    if (!cleanText) continue
    const base = slugifyHeading(cleanText)
    const count = seen.get(base) ?? 0
    seen.set(base, count + 1)
    const id = count === 0 ? base : `${base}-${count}`
    items.push({ id, level, text: cleanText, index: items.length })
  }
  return items
}

export interface ExtractedDocTask {
  blockRef: string
  title: string
  checked: boolean
}

export function extractDocumentTasks(markdown: string): ExtractedDocTask[] {
  const { body } = splitMarkdownFrontmatter(markdown)
  const lines = body.replace(/\r\n/g, '\n').split('\n')
  const tasks: ExtractedDocTask[] = []
  let inFence = false

  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i]!
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence
      continue
    }
    if (inFence) continue
    const m = /^\s*[-*+]\s+\[([ xX])\]\s+(.+)$/.exec(line)
    if (!m) continue
    const title = m[2]!.trim()
    if (!title) continue
    // Deterministic blockRef from index + normalized title prefix
    const slug = slugifyHeading(title).slice(0, 32)
    tasks.push({
      blockRef: `task-${tasks.length + 1}-${slug}`,
      title,
      checked: m[1]!.toLowerCase() === 'x',
    })
  }
  return tasks
}

export interface PresentationSlide {
  index: number
  title: string
  markdown: string
}

export function splitSlidesFromMarkdown(markdown: string, fallbackTitle: string): PresentationSlide[] {
  const { body } = splitMarkdownFrontmatter(markdown)
  const lines = body.replace(/\r\n/g, '\n').split('\n')
  const rawSlides: string[][] = []
  let current: string[] = []
  let inFence = false

  const flush = () => {
    const joined = current.join('\n').trim()
    if (joined) rawSlides.push([...current])
    current = []
  }

  for (const line of lines) {
    if (/^\s*(```|~~~)/.test(line)) {
      inFence = !inFence
      current.push(line)
      continue
    }
    if (!inFence) {
      if (/^\s*---+\s*$/.test(line)) {
        flush()
        continue
      }
      if (/^#{1,2}\s+/.test(line) && current.some((l) => l.trim().length > 0)) {
        flush()
      }
    }
    current.push(line)
  }
  flush()

  if (rawSlides.length === 0) {
    return []
  }

  return rawSlides.map((slideLines, idx) => {
    const md = slideLines.join('\n').trim()
    const heading = slideLines.find((l) => /^#{1,3}\s+/.test(l))
    const title = heading
      ? heading.replace(/^#{1,3}\s+/, '').trim()
      : `${fallbackTitle} · ${idx + 1}`
    return {
      index: idx,
      title,
      markdown: md,
    }
  })
}
