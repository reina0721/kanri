import { useDesignModeStore, type ThemeMode } from '@/features/designtoggle/designmode'
import * as authAPI from '@/lib/api/auth'
import type { UploadIgnoreSettingsDTO } from '@kanri/contracts-sdk'
import { toContentWidth, type ContentWidth } from '@/lib/contentWidth'
import { setActiveTimezone } from '@/lib/dateLocale'
import type { FileCategory } from '@/lib/fileTaxonomy'
import i18next, { detectInitialLocale, normalizeLocale } from '@/lib/i18n'
import {
  DEFAULT_ENABLED_PRESETS,
  DEFAULT_UPLOAD_IGNORE_CONFIG,
  UPLOAD_IGNORE_PRESETS,
  type UploadIgnorePresetId,
  type UploadIgnoreUserConfig,
  type UploadPreflightMode,
} from '@/lib/upload/ignoreRules'
import { create } from 'zustand'

export type EditorMode = 'split' | 'markdown' | 'wysiwyg'

export const ACCENT_COLOR_PRESETS = [
  'default',
  'emerald',
  'violet',
  'rose',
  'amber',
  'teal',
] as const

export type AccentColorPreset = (typeof ACCENT_COLOR_PRESETS)[number]

const VALID_PRESET_SET = new Set<string>(UPLOAD_IGNORE_PRESETS.map((p) => p.id))

function normalizeUploadIgnoreConfig(raw?: UploadIgnoreSettingsDTO | null): UploadIgnoreUserConfig {
  if (!raw) {
    return {
      ...DEFAULT_UPLOAD_IGNORE_CONFIG,
      enabledPresets: [...DEFAULT_ENABLED_PRESETS],
      spacePatterns: {},
    }
  }
  const presets: UploadIgnorePresetId[] = Array.isArray(raw.enabledPresets)
    ? (raw.enabledPresets.filter((p) => VALID_PRESET_SET.has(p)) as UploadIgnorePresetId[])
    : [...DEFAULT_ENABLED_PRESETS]
  const mode: UploadPreflightMode =
    raw.preflightMode === 'always' || raw.preflightMode === 'silent' ? raw.preflightMode : 'smart'
  const spacePatterns: Record<string, string> = {}
  if (raw.spacePatterns && typeof raw.spacePatterns === 'object') {
    for (const [k, v] of Object.entries(raw.spacePatterns)) {
      if (typeof v === 'string' && v.trim()) {
        spacePatterns[k] = v
      }
    }
  }
  return {
    enabledPresets: presets,
    globalPatterns: typeof raw.globalPatterns === 'string' ? raw.globalPatterns : '',
    spacePatterns,
    respectLocalGitignore:
      raw.respectLocalGitignore === undefined ? true : Boolean(raw.respectLocalGitignore),
    respectSpaceIgnore:
      raw.respectSpaceIgnore === undefined ? true : Boolean(raw.respectSpaceIgnore),
    preflightMode: mode,
  }
}

interface UserSettingsState {
  locale: string
  timezone: string
  accentColor: string
  reducedMotion: boolean
  defaultViewMode: 'grid' | 'list'
  editorMode: EditorMode
  contentWidth: ContentWidth
  widthByCategory: Partial<Record<FileCategory, ContentWidth>>
  autoSave: boolean
  uploadIgnore: UploadIgnoreUserConfig
  toggleAutoSave: () => void
  setContentWidth: (width: ContentWidth) => void
  setCategoryContentWidth: (category: FileCategory, width: ContentWidth) => void
  setUploadIgnore: (
    next: UploadIgnoreUserConfig | ((prev: UploadIgnoreUserConfig) => UploadIgnoreUserConfig),
    persistRemote?: boolean,
  ) => Promise<void>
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
    uploadIgnore?: UploadIgnoreSettingsDTO
  }) => void
}

function normalizeThemeMode(raw?: string): ThemeMode | null {
  if (raw === 'light' || raw === 'dark' || raw === 'system') return raw
  return null
}

function normalizeEditorMode(raw?: string): EditorMode {
  if (raw === 'markdown' || raw === 'wysiwyg' || raw === 'split') return raw
  return 'wysiwyg'
}

function normalizeAccentColor(raw?: string): string {
  const trimmed = (raw ?? '').trim().toLowerCase()
  if (!trimmed || trimmed === 'default' || trimmed === 'blue') return ''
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

function readStoredJson<T>(key: string, fallback: T): T {
  const raw = readStoredString(key)
  if (!raw) return fallback
  try {
    return JSON.parse(raw) as T
  } catch {
    return fallback
  }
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

const initialUploadIgnore = normalizeUploadIgnoreConfig(
  readStoredJson<UploadIgnoreSettingsDTO | null>('kanri-upload-ignore', null),
)

const initialWidthByCategory = readStoredJson<Partial<Record<FileCategory, ContentWidth>>>(
  'kanri-width-by-category',
  {},
)

export const useUserSettingsStore = create<UserSettingsState>((set, get) => ({
  locale: detectInitialLocale(),
  timezone: initialTimezone,
  accentColor: normalizeAccentColor(readStoredString('kanri-accent-color')),
  reducedMotion: readStoredBool('kanri-reduced-motion'),
  defaultViewMode: 'list',
  editorMode: normalizeEditorMode(readStoredString('kanri-editor-mode')),
  contentWidth: toContentWidth(readStoredString('kanri-content-width')),
  widthByCategory: initialWidthByCategory,
  autoSave: readStoredString('kanri-autosave') !== 'false',
  uploadIgnore: initialUploadIgnore,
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
  setCategoryContentWidth: (category, width) => {
    const norm = toContentWidth(width)
    const nextMap = { ...get().widthByCategory, [category]: norm }
    writeStoredString('kanri-width-by-category', JSON.stringify(nextMap))
    if (category === 'markdown') {
      writeStoredString('kanri-content-width', norm)
      set({ widthByCategory: nextMap, contentWidth: norm })
    } else {
      set({ widthByCategory: nextMap })
    }
  },
  setUploadIgnore: async (nextOrUpdater, persistRemote = true) => {
    const prev = get().uploadIgnore
    const next = normalizeUploadIgnoreConfig(
      typeof nextOrUpdater === 'function' ? nextOrUpdater(prev) : nextOrUpdater,
    )
    writeStoredString('kanri-upload-ignore', JSON.stringify(next))
    set({ uploadIgnore: next })
    if (persistRemote) {
      await authAPI
        .patchMySettings({
          uploadIgnore: {
            enabledPresets: next.enabledPresets,
            globalPatterns: next.globalPatterns,
            spacePatterns: next.spacePatterns,
            respectLocalGitignore: next.respectLocalGitignore,
            respectSpaceIgnore: next.respectSpaceIgnore,
            preflightMode: next.preflightMode,
          },
        })
        .catch(() => {})
    }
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

    const nextUploadIgnore = settings.uploadIgnore
      ? normalizeUploadIgnoreConfig(settings.uploadIgnore)
      : get().uploadIgnore
    if (settings.uploadIgnore) {
      writeStoredString('kanri-upload-ignore', JSON.stringify(nextUploadIgnore))
    }

    set({
      locale: nextLocale,
      timezone: nextTimezone,
      accentColor: nextAccent,
      reducedMotion: nextReducedMotion,
      defaultViewMode: settings.defaultViewMode === 'grid' ? 'grid' : 'list',
      editorMode: nextEditorMode,
      uploadIgnore: nextUploadIgnore,
    })
  },
}))
