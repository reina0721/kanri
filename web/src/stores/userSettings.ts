import { useDesignModeStore, type ThemeMode } from '@/features/designtoggle/designmode'
import * as authAPI from '@/lib/api/auth'
import { toContentWidth, type ContentWidth } from '@/lib/contentWidth'
import { setActiveTimezone } from '@/lib/dateLocale'
import i18next, { detectInitialLocale, normalizeLocale } from '@/lib/i18n'
import { create } from 'zustand'

export type EditorMode = 'split' | 'markdown' | 'wysiwyg'

export const ACCENT_COLOR_PRESETS = [
  'default',
  'blue',
  'violet',
  'rose',
  'amber',
  'teal',
] as const

export type AccentColorPreset = (typeof ACCENT_COLOR_PRESETS)[number]

interface UserSettingsState {
  locale: string
  timezone: string
  accentColor: string
  reducedMotion: boolean
  defaultViewMode: 'grid' | 'list'
  editorMode: EditorMode
  contentWidth: ContentWidth
  autoSave: boolean
  toggleAutoSave: () => void
  setContentWidth: (width: ContentWidth) => void
  setLocale: (locale: string, persistRemote?: boolean) => Promise<void>
  setTimezone: (timezone: string, persistRemote?: boolean) => void
  setThemeType: (mode: ThemeMode, persistRemote?: boolean) => void
  setAccentColor: (accentColor: string, persistRemote?: boolean) => void
  setReducedMotion: (reducedMotion: boolean, persistRemote?: boolean) => void
  setDefaultViewMode: (mode: 'grid' | 'list') => void
  setEditorMode: (mode: EditorMode, persistRemote?: boolean) => void
  hydrateFromServer: (settings: {
    locale?: string
    timezone?: string
    themeType?: string
    accentColor?: string
    reducedMotion?: boolean
    defaultViewMode?: string
    editorMode?: string
  }) => void
}

function normalizeThemeMode(raw?: string): ThemeMode | null {
  if (raw === 'light' || raw === 'dark' || raw === 'system') return raw
  return null
}

function normalizeEditorMode(raw?: string): EditorMode {
  if (raw === 'markdown' || raw === 'wysiwyg' || raw === 'split') return raw
  return 'split'
}

function normalizeAccentColor(raw?: string): string {
  const trimmed = (raw ?? '').trim().toLowerCase()
  if (!trimmed || trimmed === 'default' || trimmed === 'emerald') return ''
  return trimmed
}

function readStoredString(key: string): string {
  if (typeof window === 'undefined') return ''
  try {
    return window.localStorage.getItem(key) || ''
  } catch {
    return ''
  }
}

function readStoredBool(key: string): boolean {
  return readStoredString(key) === 'true'
}

function writeStoredString(key: string, value: string): void {
  if (typeof window === 'undefined') return
  try {
    if (value) {
      window.localStorage.setItem(key, value)
    } else {
      window.localStorage.removeItem(key)
    }
  } catch {
    // ignore storage quota errors
  }
}

const initialTimezone = readStoredString('kanri-timezone')
if (initialTimezone) {
  setActiveTimezone(initialTimezone)
}

export const useUserSettingsStore = create<UserSettingsState>((set) => ({
  locale: detectInitialLocale(),
  timezone: initialTimezone,
  accentColor: normalizeAccentColor(readStoredString('kanri-accent-color')),
  reducedMotion: readStoredBool('kanri-reduced-motion'),
  defaultViewMode: 'list',
  editorMode: normalizeEditorMode(readStoredString('kanri-editor-mode')),
  contentWidth: toContentWidth(readStoredString('kanri-content-width')),
  autoSave: readStoredString('kanri-autosave') !== 'false',
  toggleAutoSave: () =>
    set((s) => {
      const next = !s.autoSave
      writeStoredString('kanri-autosave', next ? 'true' : 'false')
      return { autoSave: next }
    }),
  setContentWidth: (width) => {
    const norm = toContentWidth(width)
    writeStoredString('kanri-content-width', norm)
    set({ contentWidth: norm })
  },

  setLocale: async (locale, persistRemote = true) => {
    const norm = normalizeLocale(locale)
    writeStoredString('kanri-locale', norm)
    await i18next.changeLanguage(norm)
    set({ locale: norm })
    if (persistRemote) {
      await authAPI.patchMySettings({ locale: norm }).catch(() => {})
    }
  },

  setTimezone: (timezone, persistRemote = true) => {
    const clean = timezone.trim()
    setActiveTimezone(clean)
    writeStoredString('kanri-timezone', clean)
    set({ timezone: clean })
    if (persistRemote && clean) {
      authAPI.patchMySettings({ timezone: clean }).catch(() => {})
    }
  },

  setThemeType: (mode, persistRemote = true) => {
    useDesignModeStore.getState().setMode(mode, persistRemote)
  },

  setAccentColor: (accentColor, persistRemote = true) => {
    const norm = normalizeAccentColor(accentColor)
    writeStoredString('kanri-accent-color', norm)
    set({ accentColor: norm })
    if (persistRemote) {
      authAPI.patchMySettings({ accentColor: norm }).catch(() => {})
    }
  },

  setReducedMotion: (reducedMotion, persistRemote = true) => {
    writeStoredString('kanri-reduced-motion', reducedMotion ? 'true' : '')
    set({ reducedMotion })
    if (persistRemote) {
      authAPI.patchMySettings({ reducedMotion }).catch(() => {})
    }
  },

  setDefaultViewMode: (defaultViewMode) => {
    set({ defaultViewMode })
    authAPI.patchMySettings({ defaultViewMode }).catch(() => {})
  },

  setEditorMode: (editorMode, persistRemote = true) => {
    const norm = normalizeEditorMode(editorMode)
    writeStoredString('kanri-editor-mode', norm)
    set({ editorMode: norm })
    if (persistRemote) {
      authAPI.patchMySettings({ editorMode: norm }).catch(() => {})
    }
  },

  hydrateFromServer: (settings) => {
    const serverLocale = settings.locale ? normalizeLocale(settings.locale) : null
    const nextLocale = serverLocale ?? normalizeLocale(i18next.language)
    if (serverLocale) {
      writeStoredString('kanri-locale', serverLocale)
    }
    void i18next.changeLanguage(nextLocale)

    const serverTheme = normalizeThemeMode(settings.themeType)
    if (serverTheme) {
      useDesignModeStore.getState().setMode(serverTheme, false)
    }

    const nextTimezone = (settings.timezone ?? '').trim()
    setActiveTimezone(nextTimezone)
    writeStoredString('kanri-timezone', nextTimezone)

    const nextAccent = normalizeAccentColor(settings.accentColor)
    writeStoredString('kanri-accent-color', nextAccent)

    const nextReducedMotion = Boolean(settings.reducedMotion)
    writeStoredString('kanri-reduced-motion', nextReducedMotion ? 'true' : '')

    const nextEditorMode = normalizeEditorMode(settings.editorMode)
    writeStoredString('kanri-editor-mode', nextEditorMode)

    set({
      locale: nextLocale,
      timezone: nextTimezone,
      accentColor: nextAccent,
      reducedMotion: nextReducedMotion,
      defaultViewMode: settings.defaultViewMode === 'grid' ? 'grid' : 'list',
      editorMode: nextEditorMode,
    })
  },
}))
