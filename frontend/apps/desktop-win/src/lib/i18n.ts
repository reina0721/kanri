import {
  SUPPORTED_LOCALES,
  formatByteSize,
  formatLocalizedDateTime,
  normalizeLocale,
  type SupportedLocale,
} from '@kanri/i18n'
import en from '../locales/en/desktop.json'
import ja from '../locales/ja/desktop.json'
import ko from '../locales/ko/desktop.json'
import zhHans from '../locales/zh-Hans/desktop.json'
import zhHant from '../locales/zh-Hant/desktop.json'

export { SUPPORTED_LOCALES, formatByteSize, formatLocalizedDateTime }
export type { SupportedLocale }

export const DESKTOP_LOCALE_LABELS: Readonly<Record<SupportedLocale, string>> = {
  'zh-Hans': '简体中文',
  'zh-Hant': '繁體中文',
  en: 'English',
  ja: '日本語',
  ko: '한국어',
}

function flattenDict(obj: Record<string, unknown>, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      Object.assign(out, flattenDict(v as Record<string, unknown>, key))
    } else if (typeof v === 'string') {
      out[key] = v
    }
  }
  return out
}

export const DESKTOP_CATALOGS: Readonly<Record<SupportedLocale, Readonly<Record<string, string>>>> = {
  'zh-Hans': flattenDict(zhHans as Record<string, unknown>),
  'zh-Hant': flattenDict(zhHant as Record<string, unknown>),
  en: flattenDict(en as Record<string, unknown>),
  ja: flattenDict(ja as Record<string, unknown>),
  ko: flattenDict(ko as Record<string, unknown>),
}

export function mapLocaleTag(raw?: string | null): SupportedLocale {
  return normalizeLocale(raw, 'zh-Hans')
}

export function translateDesktop(
  locale: SupportedLocale,
  key: string,
  params?: Readonly<Record<string, string | number>>,
): string {
  const dict = DESKTOP_CATALOGS[locale] ?? DESKTOP_CATALOGS['zh-Hans']
  const template = dict[key] ?? DESKTOP_CATALOGS.en[key] ?? key
  if (!params) return template
  return template.replace(/\{\{?([a-zA-Z0-9_]+)\}?\}/g, (match, name: string) => {
    const val = params[name]
    return val === undefined ? match : String(val)
  })
}

export function formatTransferRate(bytesPerSec: number, locale: SupportedLocale): string {
  if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) {
    return `${formatByteSize(0, locale)}/s`
  }
  return `${formatByteSize(bytesPerSec, locale)}/s`
}
