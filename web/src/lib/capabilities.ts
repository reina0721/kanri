import type { Capability } from './api/types'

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
  const idx = name.lastIndexOf('.')
  if (idx <= 0 || idx === name.length - 1) return ''
  return name.slice(idx + 1).toLowerCase()
}

export function isMarkdownFile(name: string, mimeType?: string): boolean {
  const lower = name.toLowerCase()
  if (lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.mdx')) {
    return true
  }
  return mimeType === 'text/markdown' || mimeType === 'text/x-markdown'
}

export function isImageFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'image') return true
  if (mimeType?.startsWith('image/')) return true
  const ext = getFileExtension(name)
  return ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'avif', 'ico', 'svg'].includes(ext)
}

export function isCsvFile(name: string, mimeType?: string): boolean {
  if (mimeType === 'text/csv' || mimeType === 'text/tab-separated-values') return true
  const ext = getFileExtension(name)
  return ext === 'csv' || ext === 'tsv'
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
  const ext = getFileExtension(name)
  return [
    'txt', 'json', 'yaml', 'yml', 'toml', 'xml', 'csv', 'tsv', 'ini', 'conf', 'env',
    'js', 'jsx', 'ts', 'tsx', 'go', 'py', 'rs', 'java', 'c', 'cpp', 'h', 'cs', 'rb', 'php',
    'sh', 'bash', 'zsh', 'ps1', 'sql', 'css', 'scss', 'html', 'htm', 'log', 'dockerfile',
  ].includes(ext)
}

export function isPdfFile(name: string, mimeType?: string, previewKind?: string): boolean {
  return previewKind === 'pdf' || mimeType === 'application/pdf' || name.toLowerCase().endsWith('.pdf')
}

export function isOfficeFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'office') return true
  const ext = getFileExtension(name)
  if (['doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx', 'odt', 'ods', 'odp', 'rtf'].includes(ext)) {
    return true
  }
  if (!mimeType) return false
  return (
    mimeType.includes('officedocument') ||
    mimeType === 'application/msword' ||
    mimeType === 'application/vnd.ms-excel' ||
    mimeType === 'application/vnd.ms-powerpoint' ||
    mimeType.startsWith('application/vnd.oasis.opendocument.')
  )
}

export function isAudioFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'audio' || mimeType?.startsWith('audio/')) return true
  const ext = getFileExtension(name)
  return ['mp3', 'wav', 'ogg', 'm4a', 'aac', 'flac'].includes(ext)
}

export function isVideoFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'video' || mimeType?.startsWith('video/')) return true
  const ext = getFileExtension(name)
  return ['mp4', 'webm', 'ogv', 'mov', 'm4v'].includes(ext)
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
