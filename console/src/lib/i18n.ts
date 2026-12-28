import i18next, { type BackendModule } from 'i18next'
import { initReactI18next } from 'react-i18next'

import zhHans from '../locales/zh-Hans.json'

export const CONSOLE_LOCALES = [
  { code: 'zh-Hans', name: '简体中文' },
  { code: 'zh-Hant', name: '繁體中文' },
  { code: 'en', name: 'English' },
  { code: 'ja', name: '日本語' },
  { code: 'ko', name: '한국어' },
] as const

export type ConsoleLocale = (typeof CONSOLE_LOCALES)[number]['code']

const LOCALE_LOADERS: Record<ConsoleLocale, () => Promise<Record<string, unknown>>> = {
  'zh-Hans': async () => zhHans as Record<string, unknown>,
  'zh-Hant': () =>
    import('../locales/zh-Hant.json').then((m) => m.default as Record<string, unknown>),
  en: () => import('../locales/en.json').then((m) => m.default as Record<string, unknown>),
  ja: () => import('../locales/ja.json').then((m) => m.default as Record<string, unknown>),
  ko: () => import('../locales/ko.json').then((m) => m.default as Record<string, unknown>),
}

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

export async function loadConsoleLocale(code: ConsoleLocale): Promise<Record<string, unknown>> {
  const existing = i18next.getResourceBundle(code, 'translation') as
    | Record<string, unknown>
    | undefined
  if (existing && Object.keys(existing).length > 0) {
    return existing
  }
  const bundle = await LOCALE_LOADERS[code]()
  i18next.addResourceBundle(code, 'translation', bundle, true, true)
  return bundle
}

const dynamicLocaleBackend: BackendModule = {
  type: 'backend',
  init: () => {},
  read: (language, _namespace, callback) => {
    const normalized = normalizeConsoleLocale(language)
    LOCALE_LOADERS[normalized]()
      .then((bundle) => callback(null, bundle))
      .catch((err) => callback(err as Error, null))
  },
}

function getInitialLocale(): ConsoleLocale {
  if (typeof window !== 'undefined') {
    const saved = window.localStorage.getItem('kanri-console-locale')
    if (saved) return normalizeConsoleLocale(saved)
    if (navigator.language) return normalizeConsoleLocale(navigator.language)
  }
  return 'zh-Hans'
}

function syncDocumentLang(lang?: string | null) {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = normalizeConsoleLocale(lang)
  }
}

export async function changeConsoleLocale(code: ConsoleLocale) {
  if (typeof window !== 'undefined') {
    window.localStorage.setItem('kanri-console-locale', code)
  }
  await loadConsoleLocale(code)
  await i18next.changeLanguage(code)
}

i18next.on('languageChanged', (lang) => {
  syncDocumentLang(lang)
})

const initialLocale = getInitialLocale()
syncDocumentLang(initialLocale)

void i18next
  .use(dynamicLocaleBackend)
  .use(initReactI18next)
  .init({
    lng: initialLocale,
    fallbackLng: 'zh-Hans',
    supportedLngs: ['zh-Hans', 'zh-Hant', 'en', 'ja', 'ko'],
    partialBundledLanguages: true,
    resources: {
      'zh-Hans': { translation: zhHans },
    },
    interpolation: { escapeValue: false },
  })

export default i18next
