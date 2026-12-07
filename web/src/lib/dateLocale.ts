import { setDefaultOptions } from 'date-fns'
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

export function dateFnsLocale(lng?: string): Locale {
  const code = lng ?? i18next.language ?? 'zh-Hans'
  return DATE_FNS_LOCALES[code] ?? zhCN
}

export function bcp47(lng?: string): string {
  const raw = lng ?? i18next.language ?? 'zh-Hans'
  return BCP47_TAGS[raw] ?? raw
}

function applyDateFnsLocale(lng?: string): void {
  setDefaultOptions({ locale: dateFnsLocale(lng) })
}

applyDateFnsLocale()
i18next.on('languageChanged', applyDateFnsLocale)
