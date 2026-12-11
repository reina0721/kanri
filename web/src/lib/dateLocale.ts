import { formatDistanceToNow, setDefaultOptions } from 'date-fns'
import { enUS, ja, ko, zhCN, zhTW, type Locale } from 'date-fns/locale'
import i18next from 'i18next'

const DATE_FNS_LOCALES: Record<string, Locale> = {
  'zh-Hans': zhCN,
  'zh-Hant': zhTW,
  en: enUS,
  ja,
  ko,
}

const BCP47_TAGS: Record<string, string> = {
  'zh-Hans': 'zh-CN',
  'zh-Hant': 'zh-TW',
  en: 'en-US',
  ja: 'ja-JP',
  ko: 'ko-KR',
}

let activeTimezone =
  typeof window !== 'undefined' ? window.localStorage.getItem('kanri-timezone') || '' : ''

export function setActiveTimezone(tz: string): void {
  activeTimezone = tz.trim()
}

export function getActiveTimezone(): string {
  return activeTimezone
}

export function dateFnsLocale(lng?: string): Locale {
  const code = lng ?? i18next.language ?? 'zh-Hans'
  return DATE_FNS_LOCALES[code] ?? zhCN
}

export function bcp47(lng?: string): string {
  const raw = lng ?? i18next.language ?? 'zh-Hans'
  return BCP47_TAGS[raw] ?? raw
}

export function parseTimestamp(input?: string | number | Date | null): Date | null {
  if (input === null || input === undefined || input === '' || input === 0) return null
  if (input instanceof Date) {
    return Number.isNaN(input.getTime()) ? null : input
  }
  if (typeof input === 'number') {
    // Handle seconds vs milliseconds gracefully
    const ms = input < 1e12 ? input * 1000 : input
    const d = new Date(ms)
    return Number.isNaN(d.getTime()) ? null : d
  }
  const d = new Date(input)
  return Number.isNaN(d.getTime()) ? null : d
}

export function formatRelativeTime(
  input?: string | number | Date | null,
  lng?: string,
): string {
  const d = parseTimestamp(input)
  if (!d) return ''
  return formatDistanceToNow(d, { addSuffix: true, locale: dateFnsLocale(lng) })
}

export function formatDateTime(
  input?: string | number | Date | null,
  lng?: string,
  timezone?: string,
): string {
  const d = parseTimestamp(input)
  if (!d) return ''
  const tag = bcp47(lng)
  const tz = (timezone ?? activeTimezone).trim()
  if (tz) {
    try {
      return new Intl.DateTimeFormat(tag, {
        dateStyle: 'medium',
        timeStyle: 'short',
        timeZone: tz,
      }).format(d)
    } catch {
      // Invalid IANA timezone or unsupported Intl option; fall back safely
    }
  }
  try {
    return new Intl.DateTimeFormat(tag, {
      dateStyle: 'medium',
      timeStyle: 'short',
    }).format(d)
  } catch {
    return d.toLocaleString(tag)
  }
}

function applyDateFnsLocale(lng?: string): void {
  setDefaultOptions({ locale: dateFnsLocale(lng) })
}

applyDateFnsLocale()
i18next.on('languageChanged', applyDateFnsLocale)
