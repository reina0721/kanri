const WINDOWS_RESERVED_NAMES = new Set([
  'CON', 'PRN', 'AUX', 'NUL',
  'COM1', 'COM2', 'COM3', 'COM4', 'COM5', 'COM6', 'COM7', 'COM8', 'COM9',
  'LPT1', 'LPT2', 'LPT3', 'LPT4', 'LPT5', 'LPT6', 'LPT7', 'LPT8', 'LPT9',
])

// Mirrors Kanri backend's strict Windows-safe filename rules so desktop sync never collides.
export type FilenameValidationError =
  | 'empty'
  | 'tooLong'
  | 'illegalChar'
  | 'trailingDotOrSpace'
  | 'reservedName'
  | 'dotSegment'

const utf8Encoder = new TextEncoder()

export function utf8ByteLength(str: string): number {
  return utf8Encoder.encode(str).length
}

function truncateToUtf8Bytes(str: string, maxBytes: number): string {
  if (utf8ByteLength(str) <= maxBytes) return str
  let out = ''
  let bytes = 0
  for (const ch of str) {
    const chBytes = utf8Encoder.encode(ch).length
    if (bytes + chBytes > maxBytes) break
    out += ch
    bytes += chBytes
  }
  return out
}

export function validateWindowsFilename(name: string): FilenameValidationError | null {
  if (!name || name.trim().length === 0) return 'empty'
  if (name === '.' || name === '..') return 'dotSegment'
  if (utf8ByteLength(name) > 255) return 'tooLong'
  if (/[<>:"/\\|?*]/.test(name)) return 'illegalChar'
  for (let i = 0; i < name.length; i++) {
    if (name.charCodeAt(i) < 32) return 'illegalChar'
  }
  if (name.endsWith(' ') || name.endsWith('.')) return 'trailingDotOrSpace'
  const stem = (name.split('.')[0] ?? '').trim().toUpperCase()
  if (WINDOWS_RESERVED_NAMES.has(stem)) return 'reservedName'
  return null
}

export function sanitizeFilename(raw: string): string {
  let stripped = ''
  for (let i = 0; i < raw.length; i++) {
    stripped += raw.charCodeAt(i) < 32 ? '_' : raw[i]
  }
  let clean = stripped
    .replace(/[<>:"/\\|?*]/g, '_')
    .replace(/[. ]+$/, '')
    .trim()
  if (!clean || clean === '.' || clean === '..') {
    clean = 'file'
  }
  const stem = (clean.split('.')[0] ?? '').trim().toUpperCase()
  if (WINDOWS_RESERVED_NAMES.has(stem)) {
    clean = `_${clean}`
  }
  if (utf8ByteLength(clean) > 255) {
    const dot = clean.lastIndexOf('.')
    const ext = dot > 0 ? clean.slice(dot) : ''
    const extBytes = utf8ByteLength(ext)
    if (dot > 0 && extBytes <= 40 && extBytes < 255) {
      clean = `${truncateToUtf8Bytes(clean.slice(0, dot), 255 - extBytes)}${ext}`
    } else {
      clean = truncateToUtf8Bytes(clean, 255)
    }
    clean = clean.replace(/[. ]+$/, '') || 'file'
  }
  return clean
}
