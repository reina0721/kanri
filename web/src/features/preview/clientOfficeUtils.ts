import { getFileExtension } from '@/lib/capabilities'
import type { CjkFallback, HyperlinkTarget, ModelSource } from '@silurus/ooxml/docx'
import { unzipSync } from 'fflate'

export class ClientPreviewSizeError extends Error {
  readonly actualBytes: number
  readonly maxBytes: number

  constructor(actualBytes: number, maxBytes: number) {
    super(`File exceeds client preview limit (${actualBytes} > ${maxBytes})`)
    this.name = 'ClientPreviewSizeError'
    this.actualBytes = actualBytes
    this.maxBytes = maxBytes
  }
}

export const CLIENT_CANVAS_WORD_EXTS = new Set(['docx', 'docm', 'dotx', 'doc', 'odt'])
export const CLIENT_CANVAS_SPREADSHEET_EXTS = new Set(['xlsx', 'xlsm', 'xltx', 'xls', 'ods'])
export const CLIENT_CANVAS_PRESENTATION_EXTS = new Set(['pptx', 'pptm', 'ppsx', 'potx', 'ppt', 'odp'])
export const CLIENT_LEGACY_OFFICE_EXTS = new Set(['doc', 'xls', 'ppt'])
export const CLIENT_ODF_EXTS = new Set(['odt', 'ods', 'odp'])

export function isClientCanvasWordFile(filename: string): boolean {
  return CLIENT_CANVAS_WORD_EXTS.has(getFileExtension(filename))
}

export function isClientCanvasSpreadsheetFile(filename: string): boolean {
  return CLIENT_CANVAS_SPREADSHEET_EXTS.has(getFileExtension(filename))
}

export function isClientCanvasPresentationFile(filename: string): boolean {
  return CLIENT_CANVAS_PRESENTATION_EXTS.has(getFileExtension(filename))
}

export function isClientNativeOfficeFilename(filename: string): boolean {
  const ext = getFileExtension(filename)
  return (
    ext === 'rtf' ||
    CLIENT_CANVAS_WORD_EXTS.has(ext) ||
    CLIENT_CANVAS_SPREADSHEET_EXTS.has(ext) ||
    CLIENT_CANVAS_PRESENTATION_EXTS.has(ext)
  )
}

export function isLegacyOrOdfFormat(filename: string): boolean {
  const ext = getFileExtension(filename)
  return CLIENT_LEGACY_OFFICE_EXTS.has(ext) || CLIENT_ODF_EXTS.has(ext)
}

/**
 * Streams a binary source with a strict byte ceiling so spoofed or missing
 * Content-Length headers can never exhaust browser tab memory.
 */
export async function fetchBoundedArrayBuffer(
  url: string,
  maxBytes: number,
  signal?: AbortSignal,
  knownSizeBytes?: number,
): Promise<ArrayBuffer> {
  const safeMax = Math.max(1024 * 1024, maxBytes)
  if (knownSizeBytes !== undefined && knownSizeBytes > safeMax) {
    throw new ClientPreviewSizeError(knownSizeBytes, safeMax)
  }

  const ctrl = new AbortController()
  const onParentAbort = () => ctrl.abort()
  if (signal) {
    if (signal.aborted) {
      throw new DOMException('Aborted', 'AbortError')
    }
    signal.addEventListener('abort', onParentAbort, { once: true })
  }

  try {
    const res = await fetch(url, { credentials: 'include', signal: ctrl.signal })
    if (!res.ok) {
      let detail = ''
      try {
        const payload = (await res.json()) as { error?: { message?: string } }
        detail = payload?.error?.message?.trim() || ''
      } catch {
        // Non-JSON error response body
      }
      throw new Error(detail || `HTTP ${res.status}`)
    }

    const ct = (res.headers.get('content-type') || '').toLowerCase()
    if (ct.includes('application/pdf')) {
      throw new Error('Unexpected PDF stream returned for raw Office preview')
    }

    const clHeader = res.headers.get('content-length')
    if (clHeader) {
      const parsed = Number.parseInt(clHeader, 10)
      if (Number.isFinite(parsed) && parsed > safeMax) {
        ctrl.abort()
        throw new ClientPreviewSizeError(parsed, safeMax)
      }
    }

    if (!res.body || typeof res.body.getReader !== 'function') {
      const buf = await res.arrayBuffer()
      if (buf.byteLength > safeMax) {
        throw new ClientPreviewSizeError(buf.byteLength, safeMax)
      }
      return buf
    }

    const reader = res.body.getReader()
    const chunks: Uint8Array[] = []
    let total = 0
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      if (!value || value.byteLength === 0) continue
      total += value.byteLength
      if (total > safeMax) {
        ctrl.abort()
        void reader.cancel().catch(() => {})
        throw new ClientPreviewSizeError(total, safeMax)
      }
      chunks.push(value)
    }

    const out = new Uint8Array(total)
    let offset = 0
    for (const chunk of chunks) {
      out.set(chunk, offset)
      offset += chunk.byteLength
    }
    return out.buffer
  } finally {
    if (signal) {
      signal.removeEventListener('abort', onParentAbort)
    }
  }
}

export function isSafeOfficeLinkUrl(rawUrl: string): boolean {
  const trimmed = rawUrl.trim()
  if (!trimmed) return false
  try {
    const parsed = new URL(trimmed, window.location.origin)
    return parsed.protocol === 'http:' || parsed.protocol === 'https:' || parsed.protocol === 'mailto:'
  } catch {
    return false
  }
}

export function handleOfficeHyperlinkClick(target: HyperlinkTarget): void {
  if (target.kind !== 'external') return
  if (!isSafeOfficeLinkUrl(target.url)) return
  window.open(target.url, '_blank', 'noopener,noreferrer')
}

export function resolveCjkFallback(language: string | undefined): CjkFallback {
  const norm = (language || '').trim().toLowerCase()
  if (norm.startsWith('zh-hk')) return 'hk'
  if (norm.startsWith('zh-hant') || norm.startsWith('zh-tw')) return 'tc'
  if (norm.startsWith('zh')) return 'sc'
  if (norm.startsWith('ja')) return 'jp'
  if (norm.startsWith('ko')) return 'kr'
  return 'auto'
}

export function getOoxmlErrorCode(err: unknown): string | undefined {
  if (err && typeof err === 'object' && 'code' in err && typeof err.code === 'string') {
    return err.code
  }
  return undefined
}

export function isPasswordRequiredOoxmlError(err: unknown): boolean {
  const code = getOoxmlErrorCode(err)
  if (code === 'encrypted' || code === 'invalid-password') return true
  const msg = err instanceof Error ? err.message.toLowerCase() : ''
  return msg.includes('password') && (msg.includes('encrypt') || msg.includes('invalid'))
}

export function isInvalidPasswordOoxmlError(err: unknown): boolean {
  return getOoxmlErrorCode(err) === 'invalid-password'
}

export async function loadOptionalWordModelSources(ext: string): Promise<{
  legacyDoc?: ModelSource<'docx'>
  odt?: ModelSource<'docx'>
}> {
  if (ext === 'doc') {
    const mod = await import('@silurus/ooxml-legacy-office/doc')
    return { legacyDoc: mod.legacyDoc }
  }
  if (ext === 'odt') {
    const mod = await import('@silurus/ooxml-opendocument/odt')
    return { odt: mod.odt }
  }
  return {}
}

export async function loadOptionalSpreadsheetModelSources(ext: string): Promise<{
  legacyXls?: ModelSource<'xlsx'>
  ods?: ModelSource<'xlsx'>
}> {
  if (ext === 'xls') {
    const mod = await import('@silurus/ooxml-legacy-office/xls')
    return { legacyXls: mod.legacyXls }
  }
  if (ext === 'ods') {
    const mod = await import('@silurus/ooxml-opendocument/ods')
    return { ods: mod.ods }
  }
  return {}
}

export async function loadOptionalPresentationModelSources(ext: string): Promise<{
  legacyPpt?: ModelSource<'pptx'>
  odp?: ModelSource<'pptx'>
}> {
  if (ext === 'ppt') {
    const mod = await import('@silurus/ooxml-legacy-office/ppt')
    return { legacyPpt: mod.legacyPpt }
  }
  if (ext === 'odp') {
    const mod = await import('@silurus/ooxml-opendocument/odp')
    return { odp: mod.odp }
  }
  return {}
}

export interface ExtractedDocxHeading {
  title: string
  level: 1 | 2 | 3
}

/**
 * Extracts heading entries from a DOCX archive's word/document.xml for outline
 * navigation without requiring backend metadata round-trips.
 */
export function extractDocxHeadings(buffer: ArrayBuffer): ExtractedDocxHeading[] {
  try {
    const bytes = new Uint8Array(buffer)
    // Require ZIP magic header PK\x03\x04
    if (bytes.byteLength < 4 || bytes[0] !== 0x50 || bytes[1] !== 0x4b) {
      return []
    }
    const entries = unzipSync(bytes, {
      filter: (file) => file.name === 'word/document.xml',
    })
    const docXmlBytes = entries['word/document.xml']
    if (!docXmlBytes || docXmlBytes.byteLength === 0 || docXmlBytes.byteLength > 12 * 1024 * 1024) {
      return []
    }
    const xmlStr = new TextDecoder('utf-8', { fatal: false }).decode(docXmlBytes)
    const parsed = new DOMParser().parseFromString(xmlStr, 'application/xml')
    if (parsed.getElementsByTagName('parsererror').length > 0) {
      return []
    }
    const paragraphs = Array.from(parsed.getElementsByTagNameNS('*', 'p'))
    const out: ExtractedDocxHeading[] = []
    for (const p of paragraphs) {
      if (out.length >= 150) break
      const pStyle = p.getElementsByTagNameNS('*', 'pStyle')[0]
      if (!pStyle) continue
      const rawVal = (
        pStyle.getAttribute('w:val') ||
        pStyle.getAttribute('val') ||
        ''
      )
        .trim()
        .toLowerCase()
      const level = parseWordHeadingLevel(rawVal)
      if (!level) continue
      const textNodes = Array.from(p.getElementsByTagNameNS('*', 't'))
      const title = textNodes
        .map((n) => n.textContent || '')
        .join('')
        .trim()
      if (title) {
        out.push({ title: title.slice(0, 140), level })
      }
    }
    return out
  } catch {
    return []
  }
}

function parseWordHeadingLevel(styleVal: string): 1 | 2 | 3 | null {
  if (!styleVal) return null
  if (styleVal === 'title' || styleVal === '1' || styleVal === 'h1') return 1
  if (styleVal === '2' || styleVal === 'h2') return 2
  if (styleVal === '3' || styleVal === 'h3') return 3
  for (const prefix of ['heading', 'heading ', '标题', '标题 ']) {
    if (styleVal.startsWith(prefix)) {
      const rest = styleVal.slice(prefix.length).trim()
      const n = Number.parseInt(rest, 10)
      if (n === 1) return 1
      if (n === 2) return 2
      if (n >= 3 && n <= 6) return 3
    }
  }
  return null
}

/**
 * Checks whether raw DOCX XML likely contains OMML math equations so MathJax
 * (~1.25 MB gzip) is only dynamically loaded when actually needed.
 */
export function docxContainsMath(buffer: ArrayBuffer): boolean {
  try {
    const bytes = new Uint8Array(buffer)
    if (bytes.byteLength < 4 || bytes[0] !== 0x50 || bytes[1] !== 0x4b) {
      return false
    }
    const entries = unzipSync(bytes, {
      filter: (file) => file.name === 'word/document.xml',
    })
    const docXmlBytes = entries['word/document.xml']
    if (!docXmlBytes || docXmlBytes.byteLength === 0 || docXmlBytes.byteLength > 12 * 1024 * 1024) {
      return false
    }
    const xmlStr = new TextDecoder('utf-8', { fatal: false }).decode(docXmlBytes)
    return xmlStr.includes('<m:oMath') || xmlStr.includes(':oMath')
  } catch {
    return false
  }
}

const DISALLOWED_OFFICE_DOM_TAGS = new Set([
  'script',
  'iframe',
  'object',
  'embed',
  'applet',
  'form',
  'foreignobject',
  'base',
  'meta',
])

/**
 * Post-render sanitizer for fallback HTML/DOM Office renderers (docx-preview / rtf.js).
 * Strips executable elements, inline event handlers, and unsafe link/source protocols.
 */
export function sanitizeRenderedOfficeDom(root: HTMLElement): void {
  const all = Array.from(root.querySelectorAll('*'))
  for (const el of all) {
    const tag = el.tagName.toLowerCase()
    if (DISALLOWED_OFFICE_DOM_TAGS.has(tag)) {
      el.remove()
      continue
    }
    const attrs = Array.from(el.attributes)
    for (const attr of attrs) {
      const name = attr.name.toLowerCase()
      const val = attr.value.trim()
      if (name.startsWith('on') || name === 'srcdoc') {
        el.removeAttribute(attr.name)
        continue
      }
      if (name === 'href' || name === 'xlink:href' || name === 'src' || name === 'action') {
        const lower = val.toLowerCase()
        const isSafeDataImage = name === 'src' && lower.startsWith('data:image/') && !lower.startsWith('data:image/svg')
        const isBlob = name === 'src' && lower.startsWith('blob:')
        const isAnchor = (name === 'href' || name === 'xlink:href') && val.startsWith('#')
        if (!isSafeDataImage && !isBlob && !isAnchor && !isSafeOfficeLinkUrl(val)) {
          el.removeAttribute(attr.name)
        } else if (tag === 'a' && (name === 'href' || name === 'xlink:href') && !isAnchor) {
          el.setAttribute('target', '_blank')
          el.setAttribute('rel', 'noopener noreferrer')
        }
      }
    }
  }
}
