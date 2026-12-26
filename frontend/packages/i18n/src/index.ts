import en from './locales/en.json' with { type: 'json' }
import ja from './locales/ja.json' with { type: 'json' }
import ko from './locales/ko.json' with { type: 'json' }
import zhHans from './locales/zh-Hans.json' with { type: 'json' }
import zhHant from './locales/zh-Hant.json' with { type: 'json' }

export const SUPPORTED_LOCALES = ['zh-Hans', 'zh-Hant', 'en', 'ja', 'ko'] as const
export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number]
export const DEFAULT_LOCALE: SupportedLocale = 'zh-Hans'
export type UnitSystem = 'metric' | 'imperial'
export type TextDirection = 'ltr' | 'rtl'

export type BaseMessageKey = keyof typeof zhHans
export type TranslationKey = BaseMessageKey
export type TranslationParams = Readonly<Record<string, string | number>>
export type MessageCatalog<K extends string = string> = Readonly<Record<SupportedLocale, Readonly<Record<K, string>>>>

export const BASE_MESSAGES: MessageCatalog<BaseMessageKey> = {
  'zh-Hans': zhHans,
  'zh-Hant': zhHant,
  en,
  ja,
  ko,
}

const SUPPORTED_SET = new Set<string>(SUPPORTED_LOCALES)
const RTL_PREFIXES = ['ar', 'he', 'fa', 'ur']

export function normalizeLocale(raw?: string | null, fallback: SupportedLocale = 'zh-Hans'): SupportedLocale {
  if (!raw) return fallback
  const trimmed = raw.trim()
  if (SUPPORTED_SET.has(trimmed)) return trimmed as SupportedLocale
  const lower = trimmed.toLowerCase().replaceAll('_', '-')
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk') || lower.startsWith('zh-mo')) {
    return 'zh-Hant'
  }
  if (lower.startsWith('zh')) return 'zh-Hans'
  if (lower.startsWith('ja')) return 'ja'
  if (lower.startsWith('ko')) return 'ko'
  if (lower.startsWith('en')) return 'en'
  return fallback
}

export function negotiateAcceptLanguage(
  header?: string | null,
  fallback: SupportedLocale = 'zh-Hans',
): SupportedLocale {
  if (!header || !header.trim()) return fallback
  const candidates = header
    .split(',')
    .map(part => {
      const [rawTag, ...params] = part.trim().split(';')
      let q = 1
      for (const param of params) {
        const [k, v] = param.trim().split('=')
        if (k === 'q' && v) {
          const parsed = Number.parseFloat(v)
          if (Number.isFinite(parsed)) q = parsed
        }
      }
      return { tag: (rawTag ?? '').trim(), q }
    })
    .filter(item => item.tag.length > 0 && item.q > 0)
    .sort((a, b) => b.q - a.q)

  for (const item of candidates) {
    const lower = item.tag.toLowerCase().replaceAll('_', '-')
    if (lower === '*') return fallback
    if (
      lower.startsWith('zh')
      || lower.startsWith('en')
      || lower.startsWith('ja')
      || lower.startsWith('ko')
    ) {
      return normalizeLocale(item.tag, fallback)
    }
  }
  return fallback
}

export function resolveTextDirection(locale: string): TextDirection {
  const lower = locale.toLowerCase().replaceAll('_', '-')
  return RTL_PREFIXES.some(prefix => lower === prefix || lower.startsWith(`${prefix}-`)) ? 'rtl' : 'ltr'
}

export function formatMessage<K extends string>(
  catalog: MessageCatalog<K>,
  locale: SupportedLocale,
  key: K,
  params?: Readonly<Record<string, string | number>>,
): string {
  const template = catalog[locale]?.[key] ?? catalog.en?.[key] ?? String(key)
  if (!params) return template
  return template.replace(/\{([a-zA-Z0-9_]+)\}/g, (match, name: string) => {
    const val = params[name]
    return val === undefined ? match : String(val)
  })
}

export function tBase(
  locale: SupportedLocale,
  key: BaseMessageKey,
  params?: Readonly<Record<string, string | number>>,
): string {
  return formatMessage(BASE_MESSAGES, locale, key, params)
}

export const translate = tBase

export function formatCompactCount(value: number, locale: SupportedLocale): string {
  try {
    return new Intl.NumberFormat(locale, {
      notation: 'compact',
      maximumFractionDigits: 1,
    }).format(value)
  } catch {
    return String(value)
  }
}

export function formatLocalizedDateTime(
  value: Date | string | number,
  locale: SupportedLocale,
  timezone?: string,
): string {
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  try {
    return new Intl.DateTimeFormat(locale, {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZone: timezone || undefined,
    }).format(date)
  } catch {
    return date.toISOString()
  }
}

export function formatDistance(
  meters: number,
  unitSystem: UnitSystem,
  locale: SupportedLocale,
): string {
  if (!Number.isFinite(meters)) return '—'
  if (unitSystem === 'imperial') {
    const miles = meters / 1609.344
    return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(miles)} mi`
  }
  if (meters >= 1000) {
    return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(meters / 1000)} km`
  }
  return `${Math.round(meters)} m`
}

export function formatByteSize(bytes: number, locale: SupportedLocale): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let idx = 0
  let current = bytes
  while (current >= 1024 && idx < units.length - 1) {
    current /= 1024
    idx++
  }
  const formatted = new Intl.NumberFormat(locale, {
    maximumFractionDigits: idx === 0 ? 0 : 1,
  }).format(current)
  return `${formatted} ${units[idx]}`
}
