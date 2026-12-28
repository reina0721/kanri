import type { PreviewSiteConfig } from './types'

export function getFileExtension(name: string): string {
  const trimmed = name.trim()
  const idx = trimmed.lastIndexOf('.')
  if (idx <= 0 || idx === trimmed.length - 1) return ''
  return trimmed.slice(idx + 1).toLowerCase()
}

export function isMarkdownFile(name: string, mimeType?: string): boolean {
  const lower = name.toLowerCase()
  if (lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.mdx')) {
    return true
  }
  return mimeType === 'text/markdown' || mimeType === 'text/x-markdown'
}

export function isPdfFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'pdf') return true
  if (mimeType?.toLowerCase().startsWith('application/pdf')) return true
  return getFileExtension(name) === 'pdf'
}

const UNRENDERABLE_IMAGE_EXTS = new Set([
  'heic',
  'heif',
  'psd',
  'ai',
  'raw',
  'cr2',
  'nef',
  'dng',
  'arw',
])

const UNRENDERABLE_IMAGE_MIMES = new Set([
  'image/heic',
  'image/heif',
  'image/vnd.adobe.photoshop',
  'image/x-adobe-dng',
  'image/x-canon-cr2',
  'image/x-nikon-nef',
])

export function isUnrenderableImageFile(name: string, mimeType?: string): boolean {
  const cleanMime = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  if (cleanMime && UNRENDERABLE_IMAGE_MIMES.has(cleanMime)) return true
  const ext = getFileExtension(name)
  return Boolean(ext && UNRENDERABLE_IMAGE_EXTS.has(ext))
}

export function isImageFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (isUnrenderableImageFile(name, mimeType)) return false
  const ext = getFileExtension(name)
  // SVG is handled as StructuredTextViewer (sandboxed SVG preview + source code)
  if (ext === 'svg' || mimeType?.toLowerCase().startsWith('image/svg+xml')) return false
  if (previewKind === 'image') return true
  if (mimeType?.toLowerCase().startsWith('image/')) return true
  return ['png', 'jpg', 'jpeg', 'jfif', 'gif', 'webp', 'bmp', 'ico', 'avif'].includes(ext)
}

export function isAudioFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'audio' || mimeType?.toLowerCase().startsWith('audio/')) return true
  const ext = getFileExtension(name)
  return ['mp3', 'wav', 'ogg', 'oga', 'opus', 'm4a', 'aac', 'flac', 'weba'].includes(ext)
}

export function isVideoFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'video' || mimeType?.toLowerCase().startsWith('video/')) return true
  const ext = getFileExtension(name)
  return ['mp4', 'webm', 'ogv', 'mov', 'm4v', 'mkv'].includes(ext)
}

export function isZipFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (ext === 'zip') return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return (
    clean === 'application/zip' ||
    clean === 'application/x-zip-compressed' ||
    clean === 'application/x-zip' ||
    clean === 'multipart/x-zip'
  )
}

export function isEmailFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (ext === 'eml' || ext === 'msg') return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return clean === 'message/rfc822' || clean === 'application/vnd.ms-outlook'
}

export function isEpubFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (ext === 'epub') return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return clean === 'application/epub+zip'
}

export function isCsvFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (ext === 'csv' || ext === 'tsv') return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return clean === 'text/csv' || clean === 'text/tab-separated-values'
}

const WORD_EXTS = new Set(['docx', 'doc', 'docm', 'dotx', 'rtf', 'odt', 'wps'])
const SPREADSHEET_EXTS = new Set(['xlsx', 'xls', 'xlsm', 'xltx', 'ods', 'et'])
const PRESENTATION_EXTS = new Set(['pptx', 'ppt', 'pptm', 'ppsx', 'potx', 'odp', 'dps'])

export function isWordFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (WORD_EXTS.has(ext)) return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return (
    clean === 'application/msword' ||
    clean === 'application/vnd.openxmlformats-officedocument.wordprocessingml.document' ||
    clean === 'application/vnd.oasis.opendocument.text' ||
    clean === 'application/rtf' ||
    clean === 'text/rtf' ||
    clean === 'application/kswps'
  )
}

export function isSpreadsheetFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (SPREADSHEET_EXTS.has(ext)) return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return (
    clean === 'application/vnd.ms-excel' ||
    clean === 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' ||
    clean === 'application/vnd.oasis.opendocument.spreadsheet' ||
    clean === 'application/kset'
  )
}

export function isPresentationFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (PRESENTATION_EXTS.has(ext)) return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  return (
    clean === 'application/vnd.ms-powerpoint' ||
    clean === 'application/vnd.openxmlformats-officedocument.presentationml.presentation' ||
    clean === 'application/vnd.oasis.opendocument.presentation' ||
    clean === 'application/ksdps'
  )
}

export function isOfficeFile(name: string, mimeType?: string): boolean {
  return (
    isWordFile(name, mimeType) ||
    isSpreadsheetFile(name, mimeType) ||
    isPresentationFile(name, mimeType)
  )
}

export function isClientDocxPreviewFormat(name: string): boolean {
  const ext = getFileExtension(name)
  return ext === 'docx' || ext === 'docm' || ext === 'dotx'
}

const TEXT_CODE_EXTS = new Set([
  'md', 'markdown', 'mdx', 'txt', 'log', 'csv', 'tsv', 'json', 'jsonc', 'json5',
  'yaml', 'yml', 'toml', 'ini', 'conf', 'cfg', 'properties', 'env', 'xml', 'svg',
  'html', 'htm', 'css', 'scss', 'less', 'js', 'jsx', 'mjs', 'cjs', 'ts', 'tsx',
  'go', 'py', 'rs', 'java', 'kt', 'swift', 'c', 'h', 'cpp', 'hpp', 'cc', 'cs',
  'rb', 'php', 'sh', 'bash', 'zsh', 'ps1', 'bat', 'cmd', 'sql', 'graphql', 'gql',
  'proto', 'dockerfile', 'makefile', 'mk', 'nix', 'diff', 'patch', 'vue', 'svelte',
  'astro', 'prisma', 'tf', 'hcl', 'lua', 'r', 'scala', 'dart', 'zig', 'ahk',
])

const SPECIAL_TEXT_FILENAMES = new Set([
  'dockerfile',
  'makefile',
  'readme',
  'license',
  'changelog',
  '.gitignore',
  '.kanriignore',
  '.dockerignore',
  '.editorconfig',
  '.env',
  '.env.example',
  '.env.local',
])

export function isTextPreviewableFile(
  name: string,
  mimeType?: string,
  previewKind?: string,
): boolean {
  if (isOfficeFile(name, mimeType) || isPdfFile(name, mimeType, previewKind)) return false
  if (isEmailFile(name, mimeType) || isEpubFile(name, mimeType) || isZipFile(name, mimeType)) {
    return false
  }
  const lower = name.trim().toLowerCase()
  if (SPECIAL_TEXT_FILENAMES.has(lower) || lower.startsWith('.env.')) return true
  const ext = getFileExtension(name)
  if (TEXT_CODE_EXTS.has(ext)) return true
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  if (
    clean.startsWith('text/') ||
    clean === 'application/json' ||
    clean === 'application/yaml' ||
    clean === 'application/x-yaml' ||
    clean === 'application/xml' ||
    clean === 'application/javascript' ||
    clean === 'application/typescript' ||
    clean === 'image/svg+xml'
  ) {
    return true
  }
  return previewKind === 'text' || previewKind === 'markdown' || previewKind === 'code'
}

export function isFormatAllowedByPolicy(
  filename: string,
  enabledFormats?: string[],
  disabledFormats?: string[],
): boolean {
  const ext = getFileExtension(filename)
  if (!ext) return true
  const norm = (list?: string[]) =>
    (list ?? []).map((v) => v.trim().toLowerCase().replace(/^\./, '')).filter(Boolean)
  const disabled = norm(disabledFormats)
  if (disabled.includes(ext)) return false
  const enabled = norm(enabledFormats)
  if (enabled.length > 0 && !enabled.includes(ext)) return false
  return true
}

export type ClientNativeIneligibilityReason =
  | 'disabled'
  | 'dlp_restricted'
  | 'file_too_large'
  | 'no_stream'

export function getClientNativeOfficeEligibility(opts: {
  mode?: string
  watermarkDeliveryMode?: string
  maxFileMb?: number
  canDownload: boolean
  watermarkEnabled: boolean
  secureRasterForced?: boolean
  rawStreamUrl?: string
  sizeBytes?: number
}): { eligible: boolean; reason?: ClientNativeIneligibilityReason; maxBytes: number } {
  const maxBytes = Math.max(1, opts.maxFileMb ?? 25) * 1024 * 1024
  const mode = opts.mode || 'always_with_overlay'
  if (mode === 'disabled') {
    return { eligible: false, reason: 'disabled', maxBytes }
  }
  if (opts.secureRasterForced) {
    return { eligible: false, reason: 'dlp_restricted', maxBytes }
  }
  if (opts.watermarkEnabled && opts.watermarkDeliveryMode === 'server_always') {
    return { eligible: false, reason: 'dlp_restricted', maxBytes }
  }
  if (mode !== 'always_with_overlay' && (!opts.canDownload || opts.watermarkEnabled)) {
    return { eligible: false, reason: 'dlp_restricted', maxBytes }
  }
  if (opts.sizeBytes !== undefined && opts.sizeBytes > maxBytes) {
    return { eligible: false, reason: 'file_too_large', maxBytes }
  }
  if (!opts.rawStreamUrl) {
    return { eligible: false, reason: 'no_stream', maxBytes }
  }
  return { eligible: true, maxBytes }
}

export function getCodeLanguage(name: string, mimeType?: string): string {
  const lower = name.trim().toLowerCase()
  if (lower === 'dockerfile' || lower.startsWith('dockerfile.')) return 'dockerfile'
  if (lower === 'makefile') return 'makefile'
  const ext = getFileExtension(name)
  const map: Record<string, string> = {
    json: 'json',
    jsonc: 'json',
    yaml: 'yaml',
    yml: 'yaml',
    xml: 'xml',
    svg: 'xml',
    html: 'xml',
    htm: 'xml',
    css: 'css',
    scss: 'scss',
    less: 'less',
    js: 'javascript',
    jsx: 'javascript',
    mjs: 'javascript',
    cjs: 'javascript',
    ts: 'typescript',
    tsx: 'typescript',
    go: 'go',
    py: 'python',
    rs: 'rust',
    java: 'java',
    kt: 'kotlin',
    swift: 'swift',
    c: 'c',
    cpp: 'cpp',
    cc: 'cpp',
    h: 'c',
    hpp: 'cpp',
    cs: 'csharp',
    rb: 'ruby',
    php: 'php',
    sh: 'bash',
    bash: 'bash',
    zsh: 'bash',
    ps1: 'powershell',
    sql: 'sql',
    toml: 'ini',
    ini: 'ini',
    conf: 'ini',
    cfg: 'ini',
    md: 'markdown',
    markdown: 'markdown',
    mdx: 'markdown',
    diff: 'diff',
    patch: 'diff',
    proto: 'protobuf',
    nix: 'nix',
    ahk: 'autohotkey',
    nginx: 'nginx',
  }
  if (map[ext]) return map[ext]
  const clean = (mimeType ?? '').split(';')[0]?.trim().toLowerCase() ?? ''
  if (clean === 'application/json') return 'json'
  if (clean === 'application/yaml' || clean === 'application/x-yaml') return 'yaml'
  if (clean === 'application/xml' || clean === 'text/xml' || clean === 'image/svg+xml') {
    return 'xml'
  }
  return 'plaintext'
}

export function extractPreviewSiteConfig(
  raw?: Record<string, unknown> | null,
): PreviewSiteConfig {
  const cfg = (raw ?? {}) as Partial<PreviewSiteConfig>
  return {
    enabled: cfg.enabled !== false,
    watermarkEnabled: cfg.watermarkEnabled !== false,
    watermarkOpacity: typeof cfg.watermarkOpacity === 'number' ? cfg.watermarkOpacity : 0.14,
    watermarkRotation: typeof cfg.watermarkRotation === 'number' ? cfg.watermarkRotation : -24,
    watermarkFontSize: typeof cfg.watermarkFontSize === 'number' ? cfg.watermarkFontSize : 14,
    maxPages: typeof cfg.maxPages === 'number' ? cfg.maxPages : 200,
    pollTimeoutSeconds:
      typeof cfg.pollTimeoutSeconds === 'number' ? cfg.pollTimeoutSeconds : 120,
    zipPreviewMaxMb: typeof cfg.zipPreviewMaxMb === 'number' ? cfg.zipPreviewMaxMb : 50,
    csvPreviewMaxRows:
      typeof cfg.csvPreviewMaxRows === 'number' ? cfg.csvPreviewMaxRows : 500,
    secureRasterMode: cfg.secureRasterMode ?? 'off',
    watermarkDeliveryMode: cfg.watermarkDeliveryMode ?? 'tiered',
    officeClientViewerMode: cfg.officeClientViewerMode ?? 'always_with_overlay',
    officeClientMaxFileMb:
      typeof cfg.officeClientMaxFileMb === 'number' ? cfg.officeClientMaxFileMb : 25,
    officeClientPrefer: Boolean(cfg.officeClientPrefer),
    officeServerRenderEnabled: cfg.officeServerRenderEnabled !== false,
    defaultSpreadsheetView: cfg.defaultSpreadsheetView ?? 'grid',
    defaultPresentationView: cfg.defaultPresentationView ?? 'slides',
    spreadsheetMaxCols:
      typeof cfg.spreadsheetMaxCols === 'number' ? cfg.spreadsheetMaxCols : 200,
    spreadsheetPageSize:
      typeof cfg.spreadsheetPageSize === 'number' ? cfg.spreadsheetPageSize : 200,
    hideHiddenSheetsOnPreviewOnly: cfg.hideHiddenSheetsOnPreviewOnly !== false,
    hideFormulasOnPreviewOnly: cfg.hideFormulasOnPreviewOnly !== false,
    enabledFormats: Array.isArray(cfg.enabledFormats) ? cfg.enabledFormats : undefined,
    disabledFormats: Array.isArray(cfg.disabledFormats) ? cfg.disabledFormats : undefined,
    emailBlockRemoteImages: cfg.emailBlockRemoteImages !== false,
    streamGrantTtlSeconds:
      typeof cfg.streamGrantTtlSeconds === 'number' ? cfg.streamGrantTtlSeconds : 300,
    maxInlineTextBytes:
      typeof cfg.maxInlineTextBytes === 'number' && cfg.maxInlineTextBytes > 0
        ? cfg.maxInlineTextBytes
        : 5 * 1024 * 1024,
  }
}

export class ClientPreviewSizeError extends Error {
  actualBytes: number
  maxBytes: number

  constructor(actualBytes: number, maxBytes: number) {
    super(`File exceeds client preview limit (${actualBytes} > ${maxBytes})`)
    this.name = 'ClientPreviewSizeError'
    this.actualBytes = actualBytes
    this.maxBytes = maxBytes
  }
}

export async function fetchBoundedArrayBuffer(
  url: string,
  maxBytes: number,
  signal?: AbortSignal,
  declaredSizeBytes?: number,
): Promise<ArrayBuffer> {
  if (declaredSizeBytes !== undefined && declaredSizeBytes > maxBytes) {
    throw new ClientPreviewSizeError(declaredSizeBytes, maxBytes)
  }
  const res = await fetch(url, { credentials: 'include', signal })
  if (!res.ok) {
    throw new Error(`HTTP ${res.status}`)
  }
  const contentLength = Number(res.headers.get('content-length') || 0)
  if (Number.isFinite(contentLength) && contentLength > maxBytes) {
    throw new ClientPreviewSizeError(contentLength, maxBytes)
  }
  const buf = await res.arrayBuffer()
  if (buf.byteLength > maxBytes) {
    throw new ClientPreviewSizeError(buf.byteLength, maxBytes)
  }
  return buf
}

export function isSafeOfficeLinkUrl(raw: string): boolean {
  const trimmed = raw.trim()
  if (!trimmed) return false
  if (trimmed.startsWith('#')) return true
  try {
    const parsed = new URL(trimmed, 'https://kanri.invalid')
    return (
      parsed.protocol === 'http:' ||
      parsed.protocol === 'https:' ||
      parsed.protocol === 'mailto:'
    )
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
        const isSafeDataImage =
          name === 'src' &&
          lower.startsWith('data:image/') &&
          !lower.startsWith('data:image/svg')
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

export interface StructuredOutlineItem {
  label: string
  level: 1 | 2 | 3
  line?: number
  colIndex?: number
  headingId?: string
  badge?: string
}

export function slugifyHeading(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s-]/gu, '')
    .replace(/\s+/g, '-')
}

export function extractStructuredOutline(
  name: string,
  content: string,
  mimeType?: string,
): StructuredOutlineItem[] {
  const ext = getFileExtension(name)
  const items: StructuredOutlineItem[] = []
  const MAX_ITEMS = 120
  const push = (item: StructuredOutlineItem) => {
    if (items.length < MAX_ITEMS) items.push(item)
  }

  const lines = content.replace(/\r\n/g, '\n').split('\n')

  // Markdown headings
  if (isMarkdownFile(name, mimeType)) {
    let inFence = false
    lines.forEach((ln, i) => {
      if (/^\s*(```|~~~)/.test(ln)) {
        inFence = !inFence
        return
      }
      if (inFence) return
      const m = /^(#{1,3})\s+(.+?)\s*#*$/.exec(ln)
      if (m && m[1] && m[2]) {
        const level = Math.min(3, m[1].length) as 1 | 2 | 3
        const label = m[2].trim()
        push({
          label,
          level,
          line: i + 1,
          headingId: slugifyHeading(label),
          badge: `H${level}`,
        })
      }
    })
    return items
  }

  // CSV / TSV columns
  if (isCsvFile(name, mimeType)) {
    const first = lines.find((l) => l.trim().length > 0) ?? ''
    const sep = ext === 'tsv' ? '\t' : ','
    first.split(sep).forEach((col, idx) => {
      const cleaned = col.replace(/^"|"$/g, '').trim()
      if (cleaned) {
        push({ label: cleaned, level: 1, colIndex: idx, badge: `C${idx + 1}` })
      }
    })
    return items
  }

  // JSON top-level keys
  if (ext === 'json' || mimeType === 'application/json') {
    lines.forEach((ln, i) => {
      const m = /^\s{0,2}"([^"]{1,64})"\s*:/.exec(ln)
      if (m && m[1]) {
        push({ label: m[1], level: 1, line: i + 1, badge: 'key' })
      }
    })
    return items
  }

  // YAML keys
  if (ext === 'yaml' || ext === 'yml') {
    lines.forEach((ln, i) => {
      const trimmed = ln.trim()
      if (!trimmed || trimmed.startsWith('#')) return
      const m = /^(\s{0,2})([A-Za-z0-9_./-]+)\s*:/.exec(ln)
      if (m && m[2]) {
        const indent = m[1]?.length ?? 0
        push({
          label: m[2],
          level: indent === 0 ? 1 : 2,
          line: i + 1,
          badge: indent === 0 ? 'key' : undefined,
        })
      }
    })
    return items
  }

  // TOML / INI sections
  if (['toml', 'ini', 'conf', 'cfg', 'properties'].includes(ext)) {
    lines.forEach((ln, i) => {
      const m = /^\s*(\[\[?[^\]]+\]\]?)\s*$/.exec(ln)
      if (m && m[1]) {
        const clean = m[1].replace(/^\[+|\]+$/g, '')
        push({
          label: clean,
          level: m[1].startsWith('[[') ? 2 : 1,
          line: i + 1,
          badge: 'sec',
        })
      }
    })
    return items
  }

  // ENV files
  const lower = name.trim().toLowerCase()
  if (lower === '.env' || lower.startsWith('.env.') || ext === 'env') {
    lines.forEach((ln, i) => {
      const trimmed = ln.trim()
      const heading = /^#\s+(.+)$/.exec(trimmed)
      if (heading && heading[1] && heading[1].trim().length >= 2) {
        push({ label: heading[1].trim(), level: 1, line: i + 1, badge: '#' })
        return
      }
      const kv = /^(?:export\s+)?([A-Za-z_][A-Za-z0-9_.-]*)\s*=/.exec(trimmed)
      if (kv && kv[1]) {
        push({ label: kv[1], level: 2, line: i + 1, badge: 'env' })
      }
    })
    return items
  }

  // SQL statements
  if (ext === 'sql') {
    lines.forEach((ln, i) => {
      const m =
        /^\s*(CREATE|ALTER|DROP)\s+(?:OR\s+REPLACE\s+)?(TABLE|VIEW|INDEX|FUNCTION|PROCEDURE|TRIGGER)\s+(?:IF\s+NOT\s+EXISTS\s+)?([`"\w.]+)/i.exec(
          ln,
        )
      if (m && m[2] && m[3]) {
        push({ label: m[3], level: 1, line: i + 1, badge: m[2].toLowerCase() })
      }
    })
    return items
  }

  // HTML headings
  if (ext === 'html' || ext === 'htm') {
    lines.forEach((ln, i) => {
      const h = /<h([1-3])[^>]*>([^<]{1,80})<\/h\1>/i.exec(ln)
      if (h && h[1] && h[2]) {
        push({
          label: h[2].trim(),
          level: Math.min(3, Math.max(1, Number(h[1]))) as 1 | 2 | 3,
          line: i + 1,
          badge: `h${h[1]}`,
        })
      }
    })
    return items
  }

  // Go
  if (ext === 'go') {
    lines.forEach((ln, i) => {
      const typ = /^type\s+([A-Za-z_]\w*)\s+(struct|interface|\w+)/.exec(ln)
      if (typ && typ[1]) {
        push({
          label: typ[1],
          level: 1,
          line: i + 1,
          badge: typ[2] === 'interface' ? 'iface' : 'type',
        })
        return
      }
      const fn = /^func\s+(?:\([^)]*\)\s+)?([A-Za-z_]\w*)\s*\(/.exec(ln)
      if (fn && fn[1]) {
        const isMethod = ln.startsWith('func (')
        push({ label: fn[1], level: isMethod ? 2 : 1, line: i + 1, badge: isMethod ? 'mtd' : 'fn' })
      }
    })
    return items
  }

  // Python
  if (ext === 'py') {
    lines.forEach((ln, i) => {
      const cls = /^class\s+([A-Za-z_]\w*)/.exec(ln)
      if (cls && cls[1]) {
        push({ label: cls[1], level: 1, line: i + 1, badge: 'cls' })
        return
      }
      const fn = /^(\s{0,4})(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(/.exec(ln)
      if (fn && fn[2]) {
        push({ label: fn[2], level: fn[1] ? 2 : 1, line: i + 1, badge: 'def' })
      }
    })
    return items
  }

  // Rust
  if (ext === 'rs') {
    lines.forEach((ln, i) => {
      const item =
        /^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(fn|struct|enum|trait|impl|mod)\s+([A-Za-z_]\w*)/.exec(
          ln,
        )
      if (item && item[1] && item[2]) {
        push({
          label: item[2],
          level: item[1] === 'fn' ? 2 : 1,
          line: i + 1,
          badge: item[1],
        })
      }
    })
    return items
  }

  // TS/JS/C-like/Shell symbols
  lines.forEach((ln, i) => {
    const tsType =
      /^(?:export\s+(?:default\s+)?)?(interface|type|class|enum)\s+([A-Za-z_$][\w$]*)/.exec(ln)
    if (tsType && tsType[1] && tsType[2]) {
      push({ label: tsType[2], level: 1, line: i + 1, badge: tsType[1].slice(0, 4) })
      return
    }
    const tsFn =
      /^(?:export\s+(?:default\s+)?)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*[<(]/.exec(ln)
    if (tsFn && tsFn[1]) {
      push({ label: tsFn[1], level: 1, line: i + 1, badge: 'fn' })
      return
    }
    const arrow =
      /^export\s+(?:const|let)\s+([A-Za-z_$][\w$]*)\s*=\s*(?:async\s*)?(?:\(|[A-Za-z_$][\w$]*\s*=>)/.exec(
        ln,
      )
    if (arrow && arrow[1]) {
      push({ label: arrow[1], level: 2, line: i + 1, badge: 'const' })
      return
    }
    const shFn = /^([A-Za-z_][\w-]*)\s*\(\)\s*\{/.exec(ln)
    if (shFn && shFn[1]) {
      push({ label: shFn[1], level: 1, line: i + 1, badge: 'fn' })
    }
  })

  return items
}

function htmlDomToMarkdown(html: string): string {
  if (typeof DOMParser === 'undefined') return html
  const doc = new DOMParser().parseFromString(html, 'text/html')

  const walk = (node: Node): string => {
    if (node.nodeType === Node.TEXT_NODE) {
      return node.textContent ?? ''
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return ''
    const el = node as HTMLElement
    const tag = el.tagName.toLowerCase()
    const inner = () => Array.from(el.childNodes).map(walk).join('')

    switch (tag) {
      case 'h1':
        return `# ${inner().trim()}\n\n`
      case 'h2':
        return `## ${inner().trim()}\n\n`
      case 'h3':
        return `### ${inner().trim()}\n\n`
      case 'h4':
        return `#### ${inner().trim()}\n\n`
      case 'h5':
        return `##### ${inner().trim()}\n\n`
      case 'h6':
        return `###### ${inner().trim()}\n\n`
      case 'p': {
        const txt = inner().trim()
        return txt ? `${txt}\n\n` : ''
      }
      case 'br':
        return '\n'
      case 'strong':
      case 'b': {
        const txt = inner()
        return txt ? `**${txt}**` : ''
      }
      case 'em':
      case 'i': {
        const txt = inner()
        return txt ? `*${txt}*` : ''
      }
      case 's':
      case 'del': {
        const txt = inner()
        return txt ? `~~${txt}~~` : ''
      }
      case 'code':
        return `\`${inner()}\``
      case 'pre':
        return `\`\`\`\n${el.textContent ?? ''}\n\`\`\`\n\n`
      case 'blockquote': {
        const lines = inner()
          .trim()
          .split('\n')
          .map((l) => `> ${l}`)
        return `${lines.join('\n')}\n\n`
      }
      case 'a': {
        const href = el.getAttribute('href') ?? ''
        const txt = inner().trim() || href
        return href ? `[${txt}](${href})` : txt
      }
      case 'img': {
        const src = el.getAttribute('src') ?? ''
        const alt = el.getAttribute('alt') ?? 'image'
        return src ? `![${alt}](${src})` : ''
      }
      case 'ul': {
        const items = Array.from(el.children)
          .filter((c) => c.tagName.toLowerCase() === 'li')
          .map((li) => `- ${walk(li).trim()}`)
        return items.length ? `${items.join('\n')}\n\n` : ''
      }
      case 'ol': {
        const items = Array.from(el.children)
          .filter((c) => c.tagName.toLowerCase() === 'li')
          .map((li, idx) => `${idx + 1}. ${walk(li).trim()}`)
        return items.length ? `${items.join('\n')}\n\n` : ''
      }
      case 'li':
        return inner()
      case 'table': {
        const trs = Array.from(el.querySelectorAll('tr'))
        if (trs.length === 0) return ''
        const matrix = trs.map((tr) =>
          Array.from(tr.children).map((cell) =>
            walk(cell).replace(/\s+/g, ' ').trim().replaceAll('|', '\\|'),
          ),
        )
        const cols = Math.max(1, ...matrix.map((r) => r.length))
        const rowStr = (r: string[]) =>
          `| ${Array.from({ length: cols }, (_, i) => r[i] ?? '').join(' | ')} |`
        const out = [
          rowStr(matrix[0]!),
          `| ${Array.from({ length: cols }, () => '---').join(' | ')} |`,
          ...matrix.slice(1).map(rowStr),
        ]
        return `${out.join('\n')}\n\n`
      }
      default:
        return inner()
    }
  }

  return `${Array.from(doc.body.childNodes)
    .map(walk)
    .join('')
    .replace(/\n{3,}/g, '\n\n')
    .trim()}\n`
}

export async function convertDocxBufferToMarkdown(buffer: ArrayBuffer): Promise<string> {
  const mammothMod = await import('mammoth')
  const mammoth = mammothMod.default ?? mammothMod
  const result = await mammoth.convertToHtml({ arrayBuffer: buffer })
  return htmlDomToMarkdown(result.value || '')
}

export function arrayBufferToBase64(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer)
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(binary)
}
