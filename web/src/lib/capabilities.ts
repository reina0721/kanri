import type { Capability } from '@kanri/contracts-sdk'

export const ALL_CAPABILITIES: Capability[] = [
  'browse',
  'preview',
  'download',
  'create',
  'edit',
  'rename_move',
  'delete',
  'history_view',
  'history_restore',
  'sync_push',
  'share',
  'manage_acl',
]

export function hasCapability(
  caps: readonly string[] | undefined | null,
  cap: Capability,
): boolean {
  return Boolean(caps && caps.includes(cap))
}

export function hasAnyCapability(
  caps: readonly string[] | undefined | null,
  required: readonly Capability[],
): boolean {
  if (!caps || caps.length === 0) return false
  return required.some((c) => caps.includes(c))
}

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

const UNRENDERABLE_IMAGE_EXTS = new Set([
  'heic', 'heif', 'psd', 'ai', 'raw', 'cr2', 'nef', 'dng', 'arw',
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

export function inferBrowserMimeType(name: string, rawType?: string): string {
  const clean = (rawType ?? '').trim()
  const base = clean.split(';')[0]?.trim().toLowerCase() ?? ''
  if (clean && base !== 'application/octet-stream') {
    return clean
  }
  const ext = getFileExtension(name)
  const map: Record<string, string> = {
    png: 'image/png',
    jpg: 'image/jpeg',
    jpeg: 'image/jpeg',
    jfif: 'image/jpeg',
    gif: 'image/gif',
    webp: 'image/webp',
    svg: 'image/svg+xml',
    bmp: 'image/bmp',
    ico: 'image/x-icon',
    avif: 'image/avif',
    tif: 'image/tiff',
    tiff: 'image/tiff',
    heic: 'image/heic',
    heif: 'image/heif',
    psd: 'image/vnd.adobe.photoshop',
    pdf: 'application/pdf',
    mp3: 'audio/mpeg',
    wav: 'audio/wav',
    ogg: 'audio/ogg',
    oga: 'audio/ogg',
    opus: 'audio/opus',
    flac: 'audio/flac',
    m4a: 'audio/mp4',
    aac: 'audio/aac',
    weba: 'audio/webm',
    mp4: 'video/mp4',
    m4v: 'video/mp4',
    webm: 'video/webm',
    ogv: 'video/ogg',
    mov: 'video/quicktime',
    mkv: 'video/x-matroska',
    zip: 'application/zip',
    epub: 'application/epub+zip',
    eml: 'message/rfc822',
    msg: 'application/vnd.ms-outlook',
    doc: 'application/msword',
    docx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    docm: 'application/vnd.ms-word.document.macroEnabled.12',
    dotx: 'application/vnd.openxmlformats-officedocument.wordprocessingml.template',
    xls: 'application/vnd.ms-excel',
    xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    xlsm: 'application/vnd.ms-excel.sheet.macroEnabled.12',
    xltx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.template',
    ppt: 'application/vnd.ms-powerpoint',
    pptx: 'application/vnd.openxmlformats-officedocument.presentationml.presentation',
    pptm: 'application/vnd.ms-powerpoint.presentation.macroEnabled.12',
    ppsx: 'application/vnd.openxmlformats-officedocument.presentationml.slideshow',
    potx: 'application/vnd.openxmlformats-officedocument.presentationml.template',
    wps: 'application/kswps',
    et: 'application/kset',
    dps: 'application/ksdps',
    rtf: 'application/rtf',
    odt: 'application/vnd.oasis.opendocument.text',
    ods: 'application/vnd.oasis.opendocument.spreadsheet',
    odp: 'application/vnd.oasis.opendocument.presentation',
    md: 'text/markdown',
    markdown: 'text/markdown',
    mdx: 'text/markdown',
    txt: 'text/plain',
    json: 'application/json',
    yaml: 'application/yaml',
    yml: 'application/yaml',
    csv: 'text/csv',
    tsv: 'text/tab-separated-values',
    xml: 'application/xml',
    html: 'text/html',
    htm: 'text/html',
    css: 'text/css',
  }
  return map[ext] ?? ''
}

export function isImageFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (isUnrenderableImageFile(name, mimeType)) return false
  if (previewKind === 'image') return true
  if (mimeType?.startsWith('image/')) return true
  const ext = getFileExtension(name)
  return ['png', 'jpg', 'jpeg', 'jfif', 'gif', 'webp', 'bmp', 'avif', 'ico', 'svg', 'tif', 'tiff'].includes(ext)
}

export function isCsvFile(name: string, mimeType?: string): boolean {
  if (mimeType === 'text/csv' || mimeType === 'text/tab-separated-values') return true
  const ext = getFileExtension(name)
  return ext === 'csv' || ext === 'tsv'
}

export function isEnvFile(name: string): boolean {
  const lower = name.trim().toLowerCase()
  return lower === '.env' || lower.startsWith('.env.') || lower.endsWith('.env')
}

export function isEditableTextFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (isImageFile(name, mimeType, previewKind)) return false
  if (isMarkdownFile(name, mimeType)) return true
  if (previewKind === 'markdown' || previewKind === 'text' || previewKind === 'code') return true
  if (
    mimeType &&
    (mimeType.startsWith('text/') ||
      mimeType === 'application/json' ||
      mimeType === 'application/xml' ||
      mimeType === 'application/yaml' ||
      mimeType === 'application/x-yaml')
  ) {
    return true
  }
  const lower = name.trim().toLowerCase()
  if (
    lower === '.gitignore' ||
    lower === '.kanriignore' ||
    lower === '.dockerignore' ||
    lower === '.npmignore' ||
    isEnvFile(lower)
  ) {
    return true
  }
  const ext = getFileExtension(name)
  return [
    'txt', 'json', 'jsonl', 'ndjson', 'yaml', 'yml', 'toml', 'xml', 'csv', 'tsv', 'ini', 'conf', 'cfg', 'properties', 'env', 'gitignore', 'kanriignore',
    'js', 'jsx', 'mjs', 'cjs', 'ts', 'tsx', 'go', 'py', 'rs', 'java', 'kt', 'swift', 'c', 'cpp', 'cc', 'h', 'hpp', 'cs', 'rb', 'php',
    'vue', 'svelte', 'graphql', 'gql', 'proto', 'tf', 'sh', 'bash', 'zsh', 'ps1', 'bat', 'cmd', 'sql', 'css', 'scss', 'less', 'html', 'htm',
    'diff', 'patch', 'log', 'dockerfile',
  ].includes(ext)
}

export function isPdfFile(name: string, mimeType?: string, previewKind?: string): boolean {
  return previewKind === 'pdf' || mimeType === 'application/pdf' || name.toLowerCase().endsWith('.pdf')
}

export function isWordFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (['doc', 'docx', 'docm', 'dotx', 'odt', 'rtf', 'wps'].includes(ext)) return true
  if (!mimeType) return false
  return (
    mimeType.includes('wordprocessingml') ||
    mimeType === 'application/msword' ||
    mimeType === 'application/vnd.oasis.opendocument.text' ||
    mimeType === 'application/rtf' ||
    mimeType === 'text/rtf' ||
    mimeType === 'application/kswps'
  )
}

export function isSpreadsheetFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (['xls', 'xlsx', 'xlsm', 'xltx', 'ods', 'et'].includes(ext)) return true
  if (!mimeType) return false
  return (
    mimeType.includes('spreadsheetml') ||
    mimeType === 'application/vnd.ms-excel' ||
    mimeType === 'application/vnd.oasis.opendocument.spreadsheet' ||
    mimeType === 'application/kset'
  )
}

export function isPresentationFile(name: string, mimeType?: string): boolean {
  const ext = getFileExtension(name)
  if (['ppt', 'pptx', 'pptm', 'ppsx', 'potx', 'odp', 'dps'].includes(ext)) return true
  if (!mimeType) return false
  return (
    mimeType.includes('presentationml') ||
    mimeType === 'application/vnd.ms-powerpoint' ||
    mimeType === 'application/vnd.oasis.opendocument.presentation' ||
    mimeType === 'application/ksdps'
  )
}

export function isOfficeFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'office') return true
  return (
    isWordFile(name, mimeType) ||
    isSpreadsheetFile(name, mimeType) ||
    isPresentationFile(name, mimeType)
  )
}

export function isEmailFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'email') return true
  const ext = getFileExtension(name)
  if (ext === 'eml' || ext === 'msg') return true
  return mimeType === 'message/rfc822' || mimeType === 'application/vnd.ms-outlook'
}

export function isEbookFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'ebook') return true
  return getFileExtension(name) === 'epub' || mimeType === 'application/epub+zip'
}

export function isFormatAllowedByPolicy(
  name: string,
  enabledFormats?: readonly string[],
  disabledFormats?: readonly string[],
): boolean {
  const ext = getFileExtension(name)
  if (!ext) return true
  const norm = (list?: readonly string[]) =>
    (list ?? []).map((s) => s.trim().toLowerCase().replace(/^\./, '')).filter(Boolean)
  const disabled = norm(disabledFormats)
  if (disabled.includes(ext)) return false
  const enabled = norm(enabledFormats)
  if (enabled.length > 0 && !enabled.includes(ext)) return false
  return true
}

const CLIENT_CANVAS_WORD_EXTS = new Set(['docx', 'docm', 'dotx', 'doc', 'odt'])
const CLIENT_CANVAS_EXCEL_EXTS = new Set(['xlsx', 'xlsm', 'xltx', 'xls', 'ods'])
const CLIENT_CANVAS_SLIDE_EXTS = new Set(['pptx', 'pptm', 'ppsx', 'potx', 'ppt', 'odp'])

export function isClientCanvasWordFormat(name: string): boolean {
  return CLIENT_CANVAS_WORD_EXTS.has(getFileExtension(name))
}

export function isClientCanvasSpreadsheetFormat(name: string): boolean {
  return CLIENT_CANVAS_EXCEL_EXTS.has(getFileExtension(name))
}

export function isClientCanvasPresentationFormat(name: string): boolean {
  return CLIENT_CANVAS_SLIDE_EXTS.has(getFileExtension(name))
}

export function isClientCanvasOfficeFormat(name: string): boolean {
  const ext = getFileExtension(name)
  return (
    CLIENT_CANVAS_WORD_EXTS.has(ext) ||
    CLIENT_CANVAS_EXCEL_EXTS.has(ext) ||
    CLIENT_CANVAS_SLIDE_EXTS.has(ext)
  )
}

export function isClientCompatWordFormat(name: string): boolean {
  const ext = getFileExtension(name)
  return ext === 'docx' || ext === 'rtf'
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

export function canUseClientNativeOfficeViewer(opts: {
  mode?: string
  watermarkDeliveryMode?: string
  maxFileMb?: number
  canDownload: boolean
  watermarkEnabled: boolean
  sizeBytes?: number
}): boolean {
  return getClientNativeOfficeEligibility({
    ...opts,
    rawStreamUrl: 'present',
  }).eligible
}

export function isAudioFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'audio' || mimeType?.startsWith('audio/')) return true
  const ext = getFileExtension(name)
  return ['mp3', 'wav', 'ogg', 'oga', 'opus', 'm4a', 'aac', 'flac', 'weba'].includes(ext)
}

export function isVideoFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'video' || mimeType?.startsWith('video/')) return true
  const ext = getFileExtension(name)
  return ['mp4', 'webm', 'ogv', 'mov', 'm4v', 'mkv'].includes(ext)
}

export function isZipFile(mimeType?: string, name?: string): boolean {
  const candidates = [mimeType ?? '', name ?? ''].map((v) => v.trim().toLowerCase())
  for (const val of candidates) {
    if (!val) continue
    if (
      val === 'application/zip' ||
      val === 'application/x-zip-compressed' ||
      val === 'application/x-zip' ||
      val === 'multipart/x-zip' ||
      val.endsWith('.zip')
    ) {
      return true
    }
  }
  return false
}

export function getCodeLanguage(name: string, mimeType?: string): string {
  const ext = getFileExtension(name)
  const map: Record<string, string> = {
    json: 'json',
    yaml: 'yaml',
    yml: 'yaml',
    xml: 'xml',
    html: 'xml',
    htm: 'xml',
    css: 'css',
    scss: 'scss',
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
    c: 'c',
    cpp: 'cpp',
    h: 'c',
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
    md: 'markdown',
    markdown: 'markdown',
  }
  if (map[ext]) return map[ext]
  if (mimeType === 'application/json') return 'json'
  if (mimeType === 'application/yaml' || mimeType === 'application/x-yaml') return 'yaml'
  if (mimeType === 'application/xml' || mimeType === 'text/xml') return 'xml'
  return 'plaintext'
}
