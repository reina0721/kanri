import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import en from '../locales/en/desktop.json'
import ja from '../locales/ja/desktop.json'
import ko from '../locales/ko/desktop.json'
import zhHans from '../locales/zh-Hans/desktop.json'
import zhHant from '../locales/zh-Hant/desktop.json'

export const SUPPORTED_LOCALES = ['en', 'zh-Hans', 'zh-Hant', 'ja', 'ko'] as const
export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number]

export function mapLocaleTag(raw?: string | null): SupportedLocale {
  const tag = (raw || '').toLowerCase()
  if (tag.startsWith('zh-tw') || tag.startsWith('zh-hk') || tag.includes('hant')) return 'zh-Hant'
  if (tag.startsWith('zh')) return 'zh-Hans'
  if (tag.startsWith('ja')) return 'ja'
  if (tag.startsWith('ko')) return 'ko'
  return 'en'
}

if (!i18next.isInitialized) {
  void i18next.use(initReactI18next).init({
    lng: mapLocaleTag(typeof navigator !== 'undefined' ? navigator.language : 'en'),
    fallbackLng: 'en',
    defaultNS: 'desktop',
    ns: ['desktop'],
    interpolation: { escapeValue: false },
    resources: {
      en: { desktop: en },
      'zh-Hans': { desktop: zhHans },
      'zh-Hant': { desktop: zhHant },
      ja: { desktop: ja },
      ko: { desktop: ko },
    },
  })
}

export default i18next
