import { useDesignModeStore, type ThemeMode } from '@/features/designtoggle/designmode'
import * as authAPI from '@/lib/api/auth'
import i18next, { normalizeLocale } from '@/lib/i18n'
import { create } from 'zustand'

interface UserSettingsState {
  locale: string
  defaultViewMode: 'grid' | 'list'
  editorMode: 'split' | 'markdown'
  autoSave: boolean
  toggleAutoSave: () => void
  setLocale: (locale: string, persistRemote?: boolean) => Promise<void>
  setThemeType: (mode: ThemeMode, persistRemote?: boolean) => void
  setDefaultViewMode: (mode: 'grid' | 'list') => void
  setEditorMode: (mode: 'split' | 'markdown') => void
  hydrateFromServer: (settings: {
    locale?: string
    themeType?: string
    defaultViewMode?: string
    editorMode?: string
  }) => void
}

function getInitialLocale(): string {
  if (typeof window !== 'undefined') {
    const stored = window.localStorage.getItem('kanri-locale')
    if (stored) return normalizeLocale(stored)
    if (navigator.language) return normalizeLocale(navigator.language)
  }
  return 'zh-Hans'
}

function normalizeThemeMode(raw?: string): ThemeMode | null {
  if (raw === 'light' || raw === 'dark' || raw === 'system') return raw
  return null
}

export const useUserSettingsStore = create<UserSettingsState>((set) => ({
  locale: getInitialLocale(),
  defaultViewMode: 'list',
  editorMode: 'split',
  autoSave: false,
  toggleAutoSave: () => set((s) => ({ autoSave: !s.autoSave })),

  setLocale: async (locale, persistRemote = true) => {
    const norm = normalizeLocale(locale)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem('kanri-locale', norm)
    }
    await i18next.changeLanguage(norm)
    set({ locale: norm })
    if (persistRemote) {
      await authAPI.patchMySettings({ locale: norm }).catch(() => {})
    }
  },

  setThemeType: (mode, persistRemote = true) => {
    useDesignModeStore.getState().setMode(mode, persistRemote)
  },

  setDefaultViewMode: (defaultViewMode) => {
    set({ defaultViewMode })
    authAPI.patchMySettings({ defaultViewMode }).catch(() => {})
  },

  setEditorMode: (editorMode) => {
    set({ editorMode })
    authAPI.patchMySettings({ editorMode }).catch(() => {})
  },

  hydrateFromServer: (settings) => {
    const serverLocale = settings.locale ? normalizeLocale(settings.locale) : null
    const nextLocale = serverLocale ?? getInitialLocale()
    if (typeof window !== 'undefined' && serverLocale) {
      window.localStorage.setItem('kanri-locale', serverLocale)
    }
    void i18next.changeLanguage(nextLocale)

    const serverTheme = normalizeThemeMode(settings.themeType)
    if (serverTheme) {
      useDesignModeStore.getState().setMode(serverTheme, false)
    }

    set({
      locale: nextLocale,
      defaultViewMode: settings.defaultViewMode === 'grid' ? 'grid' : 'list',
      editorMode: settings.editorMode === 'markdown' ? 'markdown' : 'split',
    })
  },
}))
