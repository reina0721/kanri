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

export function isMarkdownFile(name: string, mimeType?: string): boolean {
  const lower = name.toLowerCase()
  if (lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.mdx')) {
    return true
  }
  return mimeType === 'text/markdown' || mimeType === 'text/x-markdown'
}

export function isEditableTextFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (isMarkdownFile(name, mimeType)) return true
  if (previewKind === 'markdown' || previewKind === 'text' || previewKind === 'code') return true
  if (mimeType && (mimeType.startsWith('text/') || mimeType === 'application/json' || mimeType === 'application/xml' || mimeType === 'application/yaml')) {
    return true
  }
  const ext = name.split('.').pop()?.toLowerCase() ?? ''
  return [
    'txt', 'json', 'yaml', 'yml', 'toml', 'xml', 'csv', 'tsv', 'ini', 'conf', 'env',
    'js', 'jsx', 'ts', 'tsx', 'go', 'py', 'rs', 'java', 'c', 'cpp', 'h', 'cs', 'rb', 'php', 'sh', 'sql', 'css', 'html', 'svg',
  ].includes(ext)
}

export function isPdfFile(name: string, mimeType?: string, previewKind?: string): boolean {
  return previewKind === 'pdf' || mimeType === 'application/pdf' || name.toLowerCase().endsWith('.pdf')
}

export function isImageFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'image') return true
  if (mimeType?.startsWith('image/')) return true
  const ext = name.split('.').pop()?.toLowerCase() ?? ''
  return ['png', 'jpg', 'jpeg', 'gif', 'webp', 'bmp', 'avif', 'ico', 'svg'].includes(ext)
}

export function isAudioFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'audio' || mimeType?.startsWith('audio/')) return true
  const ext = name.split('.').pop()?.toLowerCase() ?? ''
  return ['mp3', 'wav', 'ogg', 'm4a', 'aac', 'flac'].includes(ext)
}

export function isVideoFile(name: string, mimeType?: string, previewKind?: string): boolean {
  if (previewKind === 'video' || mimeType?.startsWith('video/')) return true
  const ext = name.split('.').pop()?.toLowerCase() ?? ''
  return ['mp4', 'webm', 'ogv', 'mov', 'm4v'].includes(ext)
}
