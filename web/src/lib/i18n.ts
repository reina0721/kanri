import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import zhCommon from '../locales/zh-Hans/common.json'
import zhEditor from '../locales/zh-Hans/editor.json'
import zhViewer from '../locales/zh-Hans/viewer.json'
import enCommon from '../locales/en/common.json'
import enEditor from '../locales/en/editor.json'
import enViewer from '../locales/en/viewer.json'
import './dateLocale'
import './documentLang'

const eagerDomainModules = import.meta.glob<{ default: Record<string, unknown> }>(
  '../locales/{zh-Hans,en}/domains/*.json',
  { eager: true },
)

const lazyLocaleModules = import.meta.glob<{ default: Record<string, unknown> }>(
  '../locales/{zh-Hant,ja,ko}/*.json',
)

const lazyDomainModules = import.meta.glob<{ default: Record<string, unknown> }>(
  '../locales/{zh-Hant,ja,ko}/domains/*.json',
)

const LOCALE_PATH_PATTERN = /\.\.\/locales\/([^/]+)\/([^/]+)\.json$/
const DOMAIN_PATH_PATTERN = /\.\.\/locales\/([^/]+)\/domains\/([^/]+)\.json$/

function mergeEagerDomains(lang: string): Record<string, unknown> {
  const merged: Record<string, unknown> = {}
  for (const [filePath, mod] of Object.entries(eagerDomainModules)) {
    const match = DOMAIN_PATH_PATTERN.exec(filePath)
    if (!match || match[1] !== lang) continue
    Object.assign(merged, mod.default)
  }
  return merged
}

const resources: Record<string, Record<string, Record<string, unknown>>> = {
  'zh-Hans': {
    common: zhCommon,
    editor: zhEditor,
    kanri: mergeEagerDomains('zh-Hans'),
    viewer: zhViewer,
  },
  en: {
    common: enCommon,
    editor: enEditor,
    kanri: mergeEagerDomains('en'),
    viewer: enViewer,
  },
}

const loadedLocales = new Set<string>(['zh-Hans', 'en'])

export async function loadLocaleBundle(locale: string): Promise<void> {
  const normalized = normalizeLocale(locale)
  if (loadedLocales.has(normalized)) return
  const loaders: Promise<void>[] = []
  for (const [filePath, loader] of Object.entries(lazyLocaleModules)) {
    const match = LOCALE_PATH_PATTERN.exec(filePath)
    if (!match) continue
    const [, lang, namespace] = match
    if (lang !== normalized) continue
    loaders.push(
      loader().then((mod) => {
        i18next.addResourceBundle(lang, namespace, mod.default, true, true)
      }),
    )
  }
  for (const [filePath, loader] of Object.entries(lazyDomainModules)) {
    const match = DOMAIN_PATH_PATTERN.exec(filePath)
    if (!match || match[1] !== normalized) continue
    loaders.push(
      loader().then((mod) => {
        i18next.addResourceBundle(normalized, 'kanri', mod.default, true, true)
      }),
    )
  }
  await Promise.all(loaders)
  loadedLocales.add(normalized)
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

const initialLocale = detectInitialLocale()

i18next.use(initReactI18next).init({
  lng: initialLocale,
  fallbackLng: 'zh-Hans',
  defaultNS: 'kanri',
  resources,
  interpolation: {
    escapeValue: false,
  },
})

const origChangeLanguage = i18next.changeLanguage.bind(i18next)
i18next.changeLanguage = ((lng?: string, callback?: Parameters<typeof origChangeLanguage>[1]) => {
  const res = origChangeLanguage(lng, callback)
  if (lng) {
    const normalized = normalizeLocale(lng)
    if (!loadedLocales.has(normalized)) {
      return loadLocaleBundle(normalized).then(() => origChangeLanguage(lng, callback))
    }
  }
  return res
}) as typeof i18next.changeLanguage

if (!loadedLocales.has(initialLocale)) {
  void loadLocaleBundle(initialLocale).then(() => origChangeLanguage(initialLocale))
}

export default i18next
