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

export function validateWindowsFilename(name: string): FilenameValidationError | null {
  if (!name || name.trim().length === 0) return 'empty'
  if (name === '.' || name === '..') return 'dotSegment'
  if (name.length > 255) return 'tooLong'
  if (/[<>:"/\\|?*]/.test(name)) return 'illegalChar'
  for (let i = 0; i < name.length; i++) {
    if (name.charCodeAt(i) < 32) return 'illegalChar'
  }
  if (name.endsWith(' ') || name.endsWith('.')) return 'trailingDotOrSpace'
  const stem = name.split('.')[0]?.toUpperCase() ?? ''
  if (WINDOWS_RESERVED_NAMES.has(stem)) return 'reservedName'
  return null
}
