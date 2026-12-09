import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'

import zhHans from '../locales/zh-Hans.json'
import zhHant from '../locales/zh-Hant.json'
import en from '../locales/en.json'
import ja from '../locales/ja.json'
import ko from '../locales/ko.json'

export const CONSOLE_LOCALES = [
  { code: 'zh-Hans', name: '简体中文' },
  { code: 'zh-Hant', name: '繁體中文' },
  { code: 'en', name: 'English' },
  { code: 'ja', name: '日本語' },
  { code: 'ko', name: '한국어' },
] as const

export type ConsoleLocale = (typeof CONSOLE_LOCALES)[number]['code']

export function normalizeConsoleLocale(input?: string | null): ConsoleLocale {
  if (!input) return 'zh-Hans'
  const l = input.toLowerCase()
  if (l.startsWith('zh-hant') || l.startsWith('zh-tw') || l.startsWith('zh-hk')) return 'zh-Hant'
  if (l.startsWith('zh')) return 'zh-Hans'
  if (l.startsWith('ja')) return 'ja'
  if (l.startsWith('ko')) return 'ko'
  if (l.startsWith('en')) return 'en'
  return 'zh-Hans'
}

function getInitialLocale(): ConsoleLocale {
  if (typeof window !== 'undefined') {
    const saved = window.localStorage.getItem('kanri-console-locale')
    if (saved) return normalizeConsoleLocale(saved)
    if (navigator.language) return normalizeConsoleLocale(navigator.language)
  }
  return 'zh-Hans'
}

export async function changeConsoleLocale(code: ConsoleLocale) {
  if (typeof window !== 'undefined') {
    window.localStorage.setItem('kanri-console-locale', code)
  }
  await i18next.changeLanguage(code)
}

i18next.on('languageChanged', (lang) => {
  if (typeof document !== 'undefined') document.documentElement.lang = lang
})

i18next.use(initReactI18next).init({
  lng: getInitialLocale(),
  fallbackLng: 'zh-Hans',
  resources: {
    'zh-Hans': { translation: zhHans },
    'zh-Hant': { translation: zhHant },
    en: { translation: en },
    ja: { translation: ja },
    ko: { translation: ko },
  },
  interpolation: { escapeValue: false },
})

export default i18next
