import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import './dateLocale'
import './documentLang'

const localeModules = import.meta.glob<{ default: Record<string, unknown> }>(
  '../locales/*/*.json',
  { eager: true },
)

const LOCALE_PATH_PATTERN = /\.\.\/locales\/([^/]+)\/([^/]+)\.json$/

const resources: Record<string, Record<string, Record<string, unknown>>> = {}

for (const path in localeModules) {
  const match = LOCALE_PATH_PATTERN.exec(path)
  if (!match) continue
  const [, lang, namespace] = match
  resources[lang] ??= {}
  resources[lang][namespace] = localeModules[path].default
}

export const SUPPORTED_LOCALES = [
  { code: 'zh-Hans', name: '简体中文' },
  { code: 'zh-Hant', name: '繁體中文' },
  { code: 'en', name: 'English' },
  { code: 'ja', name: '日本語' },
  { code: 'ko', name: '한국어' },
] as const

export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number]['code']

export function normalizeLocale(input?: string | null): SupportedLocale {
  if (!input) return 'zh-Hans'
  const lower = input.toLowerCase()
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk') || lower.startsWith('zh-mo')) {
    return 'zh-Hant'
  }
  if (lower.startsWith('zh')) return 'zh-Hans'
  if (lower.startsWith('ja')) return 'ja'
  if (lower.startsWith('ko')) return 'ko'
  if (lower.startsWith('en')) return 'en'
  return 'zh-Hans'
}

export function getAvailableLanguages() {
  return SUPPORTED_LOCALES.map((l) => ({ code: l.code, name: l.name }))
}

export function detectInitialLocale(siteDefault?: string): SupportedLocale {
  if (typeof window !== 'undefined') {
    const stored = window.localStorage.getItem('kanri-locale')
    if (stored) return normalizeLocale(stored)
    if (siteDefault) return normalizeLocale(siteDefault)
    if (navigator.language) return normalizeLocale(navigator.language)
  }
  return 'zh-Hans'
}

i18next.use(initReactI18next).init({
  lng: detectInitialLocale(),
  fallbackLng: 'zh-Hans',
  defaultNS: 'kanri',
  resources,
  interpolation: {
    escapeValue: false,
  },
})

export default i18next
