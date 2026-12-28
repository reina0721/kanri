import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'
import copy from 'copy-to-clipboard'
import { format, formatDistanceToNow } from 'date-fns'
import { enUS, ja, ko, zhCN, zhTW, type Locale } from 'date-fns/locale'

export function cn(...inputs: ClassValue[]): string {
  return twMerge(clsx(inputs))
}

export function copyTextToClipboard(text: string): void {
  try {
    void copy(text)
  } catch {
    // ignore clipboard errors
  }
}

export function formatBytes(bytes?: number | null): string {
  if (bytes === undefined || bytes === null || !Number.isFinite(bytes) || bytes < 0) {
    return '0 B'
  }
  if (bytes < 1024) return `${Math.round(bytes)} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let idx = 0
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024
    idx += 1
  }
  return `${value >= 100 ? value.toFixed(0) : value >= 10 ? value.toFixed(1) : value.toFixed(2)} ${units[idx]}`
}

function resolveDateLocale(lang?: string): Locale {
  const lower = (lang || 'zh-Hans').toLowerCase()
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk')) return zhTW
  if (lower.startsWith('zh')) return zhCN
  if (lower.startsWith('ja')) return ja
  if (lower.startsWith('ko')) return ko
  return enUS
}

function parseDateValue(input?: string | number | Date | null): Date | null {
  if (input === undefined || input === null || input === '') return null
  if (input instanceof Date) return Number.isNaN(input.getTime()) ? null : input
  if (typeof input === 'number') {
    const ms = input < 1e12 ? input * 1000 : input
    const d = new Date(ms)
    return Number.isNaN(d.getTime()) ? null : d
  }
  const d = new Date(input)
  return Number.isNaN(d.getTime()) ? null : d
}

export function formatDateTime(input?: string | number | Date | null, lang?: string): string {
  const d = parseDateValue(input)
  if (!d) return '—'
  try {
    return format(d, 'yyyy-MM-dd HH:mm', { locale: resolveDateLocale(lang) })
  } catch {
    return d.toISOString().slice(0, 16).replace('T', ' ')
  }
}

export function formatRelativeTime(input?: string | number | Date | null, lang?: string): string {
  const d = parseDateValue(input)
  if (!d) return '—'
  try {
    return formatDistanceToNow(d, { addSuffix: true, locale: resolveDateLocale(lang) })
  } catch {
    return formatDateTime(d, lang)
  }
}

const RESERVED_WINDOWS_NAMES = new Set([
  'CON', 'PRN', 'AUX', 'NUL',
  'COM1', 'COM2', 'COM3', 'COM4', 'COM5', 'COM6', 'COM7', 'COM8', 'COM9',
  'LPT1', 'LPT2', 'LPT3', 'LPT4', 'LPT5', 'LPT6', 'LPT7', 'LPT8', 'LPT9',
])

export type FilenameErrorKey =
  | 'empty'
  | 'tooLong'
  | 'illegalChar'
  | 'trailingDotOrSpace'
  | 'reservedName'
  | 'dotSegment'

export function validateWindowsFilename(raw: string): FilenameErrorKey | null {
  const name = raw.trim()
  if (!name) return 'empty'
  if (name === '.' || name === '..') return 'dotSegment'
  if (name.length > 255) return 'tooLong'
  if (/[<>:"/\\|?*]/.test(name)) return 'illegalChar'
  for (let i = 0; i < name.length; i += 1) {
    if (name.charCodeAt(i) < 32) return 'illegalChar'
  }
  if (/[. ]$/.test(raw)) return 'trailingDotOrSpace'
  const base = name.split('.')[0]?.toUpperCase() ?? ''
  if (RESERVED_WINDOWS_NAMES.has(base)) return 'reservedName'
  return null
}

export function slugifySpaceName(raw: string): string {
  const cleaned = raw
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
  return cleaned || `space-${Math.random().toString(36).slice(2, 8)}`
}
