import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { EAGER_RESOURCES, loadLazyLocale } from './resources'

export const SUPPORTED_LOCALES = [
  { code: 'zh-Hans', name: '简体中文' },
  { code: 'zh-Hant', name: '繁體中文' },
  { code: 'en', name: 'English' },
  { code: 'ja', name: '日本語' },
  { code: 'ko', name: '한국어' },
] as const

export type SupportedLocale = (typeof SUPPORTED_LOCALES)[number]['code']

export const DEFAULT_LOCALE: SupportedLocale = 'zh-Hans'
export const LOCALE_STORAGE_KEY = 'kanri-locale'

export function normalizeLocale(input?: string | null): SupportedLocale {
  if (!input) return DEFAULT_LOCALE
  const lower = input.toLowerCase()
  if (
    lower.startsWith('zh-hant') ||
    lower.startsWith('zh-tw') ||
    lower.startsWith('zh-hk') ||
    lower.startsWith('zh-mo')
  ) {
    return 'zh-Hant'
  }
  if (lower.startsWith('zh')) return 'zh-Hans'
  if (lower.startsWith('ja')) return 'ja'
  if (lower.startsWith('ko')) return 'ko'
  if (lower.startsWith('en')) return 'en'
  return DEFAULT_LOCALE
}

export function detectPreferredLocale(siteDefault?: string | null): SupportedLocale {
  if (typeof window !== 'undefined') {
    try {
      const stored = window.localStorage.getItem(LOCALE_STORAGE_KEY)
      if (stored) return normalizeLocale(stored)
    } catch {
      // ignore storage errors
    }
    if (siteDefault) return normalizeLocale(siteDefault)
    if (navigator.language) return normalizeLocale(navigator.language)
  }
  return siteDefault ? normalizeLocale(siteDefault) : DEFAULT_LOCALE
}

const loadedLocales = new Set<SupportedLocale>(['zh-Hans', 'en'])

export async function ensureLocaleLoaded(locale: SupportedLocale): Promise<void> {
  if (loadedLocales.has(locale)) return
  if (locale === 'zh-Hant' || locale === 'ja' || locale === 'ko') {
    const bundle = await loadLazyLocale(locale)
    i18next.addResourceBundle(locale, 'common', bundle.common, true, true)
    i18next.addResourceBundle(locale, 'editor', bundle.editor, true, true)
    i18next.addResourceBundle(locale, 'viewer', bundle.viewer, true, true)
    i18next.addResourceBundle(locale, 'kanri', bundle.kanri, true, true)
    loadedLocales.add(locale)
  }
}

// Always initialize deterministically to DEFAULT_LOCALE so SSR HTML and initial client hydration match 100%.
// Client preferences are synchronized after mount inside AppProviders / BootstrapProvider.
if (!i18next.isInitialized) {
  void i18next.use(initReactI18next).init({
    lng: DEFAULT_LOCALE,
    fallbackLng: DEFAULT_LOCALE,
    defaultNS: 'kanri',
    ns: ['kanri', 'common', 'editor', 'viewer'],
    resources: EAGER_RESOURCES,
    interpolation: {
      escapeValue: false,
    },
    react: {
      useSuspense: false,
      bindI18nStore: 'added',
    },
  })
}

export async function switchLocale(
  rawLocale: string,
  persist = true,
): Promise<SupportedLocale> {
  const normalized = normalizeLocale(rawLocale)
  await ensureLocaleLoaded(normalized)
  await i18next.changeLanguage(normalized)
  if (typeof document !== 'undefined') {
    document.documentElement.lang = normalized
  }
  if (persist && typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(LOCALE_STORAGE_KEY, normalized)
    } catch {
      // ignore storage errors
    }
  }
  return normalized
}

export default i18next
