'use client'

import { create } from 'zustand'
import type { Space, UserSettings } from '@/lib/api/types'
import {
  ACCENT_PRESETS,
  THEME_STORAGE_KEYS,
  applyThemeToDocument,
  isValidAccentPreset,
  isValidThemeMode,
  normalizeHexColor,
  readStoredThemePreferences,
  type AccentPreset,
  type AccentSelection,
  type ThemeMode,
} from '@/lib/theme-storage'

export {
  ACCENT_PRESETS,
  applyThemeToDocument,
  type AccentPreset,
  type AccentSelection,
  type ThemeMode,
}

interface WorkspaceUiState {
  // Appearance preferences (deterministic defaults for SSR, hydrated in useEffect)
  themeMode: ThemeMode
  accentColor: AccentSelection
  customAccentHex: string | null
  reducedMotion: boolean
  editorMode: 'wysiwyg' | 'markdown' | 'split'
  preferencesHydrated: boolean

  // Persistent workspace navigation state
  activeSpaceId: string | null
  showArchivedSpaces: boolean
  sidebarCollapsed: boolean
  expandedNodeIds: Record<string, boolean>
  spacesCache: Space[]

  // Overlays & badges
  mobileNavOpen: boolean
  commandPaletteOpen: boolean
  notificationsOpen: boolean
  feedbackOpen: boolean
  feedbackInitialTab: 'submit' | 'mine'
  createSpaceDialogOpen: boolean
  unreadNotifications: number
  announcementDismissed: boolean

  // Actions
  hydratePreferences: () => void
  syncPreferencesFromServer: (settings?: Partial<UserSettings> | null) => void
  setThemeMode: (mode: ThemeMode) => void
  setAccentColor: (accent: AccentSelection) => void
  setCustomAccentHex: (hex: string | null) => void
  setReducedMotion: (val: boolean) => void
  setEditorMode: (mode: 'wysiwyg' | 'markdown' | 'split') => void
  setActiveSpaceId: (spaceId: string | null) => void
  setShowArchivedSpaces: (show: boolean) => void
  setSidebarCollapsed: (collapsed: boolean) => void
  toggleNodeExpanded: (nodeId: string) => void
  setNodeExpanded: (nodeId: string, expanded: boolean) => void
  setSpacesCache: (spaces: Space[]) => void
  setMobileNavOpen: (open: boolean) => void
  setCommandPaletteOpen: (open: boolean) => void
  setNotificationsOpen: (open: boolean) => void
  openFeedback: (tab?: 'submit' | 'mine') => void
  setFeedbackOpen: (open: boolean) => void
  setCreateSpaceDialogOpen: (open: boolean) => void
  setUnreadNotifications: (count: number) => void
  incrementUnreadNotifications: () => void
  dismissAnnouncement: () => void
  resetWorkspaceState: () => void
}

export const useWorkspaceUiStore = create<WorkspaceUiState>((set, get) => ({
  themeMode: 'light',
  accentColor: 'blue',
  customAccentHex: null,
  reducedMotion: false,
  editorMode: 'wysiwyg',
  preferencesHydrated: false,

  activeSpaceId: null,
  showArchivedSpaces: false,
  sidebarCollapsed: false,
  expandedNodeIds: {},
  spacesCache: [],

  mobileNavOpen: false,
  commandPaletteOpen: false,
  notificationsOpen: false,
  feedbackOpen: false,
  feedbackInitialTab: 'submit',
  createSpaceDialogOpen: false,
  unreadNotifications: 0,
  announcementDismissed: false,

  hydratePreferences: () => {
    if (typeof window === 'undefined' || get().preferencesHydrated) return
    try {
      const prefs = readStoredThemePreferences(window.localStorage)
      const savedEditor = window.localStorage.getItem(THEME_STORAGE_KEYS.editorMode) as
        | 'wysiwyg'
        | 'markdown'
        | 'split'
        | null
      const savedSpace = window.localStorage.getItem(THEME_STORAGE_KEYS.activeSpaceId)
      const savedCollapsed =
        window.localStorage.getItem(THEME_STORAGE_KEYS.sidebarCollapsed) === 'true'

      const editorMode =
        savedEditor === 'wysiwyg' || savedEditor === 'markdown' || savedEditor === 'split'
          ? savedEditor
          : 'wysiwyg'

      applyThemeToDocument(
        prefs.themeMode,
        prefs.accentColor,
        prefs.reducedMotion,
        prefs.customAccentHex,
      )
      set({
        themeMode: prefs.themeMode,
        accentColor: prefs.accentColor,
        customAccentHex: prefs.customAccentHex,
        reducedMotion: prefs.reducedMotion,
        editorMode,
        activeSpaceId: savedSpace || null,
        sidebarCollapsed: savedCollapsed,
        preferencesHydrated: true,
      })
    } catch {
      set({ preferencesHydrated: true })
    }
  },

  syncPreferencesFromServer: (settings) => {
    if (!settings) return
    const nextTheme = isValidThemeMode(settings.themeType)
      ? settings.themeType
      : get().themeMode

    let nextAccent = get().accentColor
    let nextCustomHex = get().customAccentHex
    if (typeof settings.accentColor === 'string' && settings.accentColor.trim()) {
      const raw = settings.accentColor.trim()
      const hex = normalizeHexColor(raw)
      if (hex) {
        nextAccent = 'custom'
        nextCustomHex = hex
      } else if (isValidAccentPreset(raw)) {
        nextAccent = raw
      }
    }

    const nextReduced =
      typeof settings.reducedMotion === 'boolean'
        ? settings.reducedMotion
        : get().reducedMotion

    set({
      themeMode: nextTheme,
      accentColor: nextAccent,
      customAccentHex: nextCustomHex,
      reducedMotion: nextReduced,
    })
    applyThemeToDocument(nextTheme, nextAccent, nextReduced, nextCustomHex)

    try {
      if (typeof window !== 'undefined') {
        window.localStorage.setItem(THEME_STORAGE_KEYS.themeMode, nextTheme)
        window.localStorage.setItem(THEME_STORAGE_KEYS.accentColor, nextAccent)
        if (nextCustomHex) {
          window.localStorage.setItem(THEME_STORAGE_KEYS.accentCustom, nextCustomHex)
        }
        window.localStorage.setItem(THEME_STORAGE_KEYS.reducedMotion, String(nextReduced))
      }
    } catch {
      // ignore
    }
  },

  setThemeMode: (mode) => {
    set({ themeMode: mode })
    applyThemeToDocument(mode, get().accentColor, get().reducedMotion, get().customAccentHex)
    try {
      window.localStorage.setItem(THEME_STORAGE_KEYS.themeMode, mode)
    } catch {
      // ignore
    }
  },

  setAccentColor: (accent) => {
    set({ accentColor: accent })
    applyThemeToDocument(get().themeMode, accent, get().reducedMotion, get().customAccentHex)
    try {
      window.localStorage.setItem(THEME_STORAGE_KEYS.accentColor, accent)
    } catch {
      // ignore
    }
  },

  setCustomAccentHex: (hex) => {
    const normalized = normalizeHexColor(hex)
    const nextAccent: AccentSelection = normalized ? 'custom' : 'blue'
    set({ customAccentHex: normalized, accentColor: nextAccent })
    applyThemeToDocument(get().themeMode, nextAccent, get().reducedMotion, normalized)
    try {
      window.localStorage.setItem(THEME_STORAGE_KEYS.accentColor, nextAccent)
      if (normalized) {
        window.localStorage.setItem(THEME_STORAGE_KEYS.accentCustom, normalized)
      } else {
        window.localStorage.removeItem(THEME_STORAGE_KEYS.accentCustom)
      }
    } catch {
      // ignore
    }
  },

  setReducedMotion: (val) => {
    set({ reducedMotion: val })
    applyThemeToDocument(get().themeMode, get().accentColor, val, get().customAccentHex)
    try {
      window.localStorage.setItem(THEME_STORAGE_KEYS.reducedMotion, String(val))
    } catch {
      // ignore
    }
  },

  setEditorMode: (mode) => {
    set({ editorMode: mode })
    try {
      window.localStorage.setItem(THEME_STORAGE_KEYS.editorMode, mode)
    } catch {
      // ignore
    }
  },

  setActiveSpaceId: (spaceId) => {
    set({ activeSpaceId: spaceId })
    try {
      if (spaceId) window.localStorage.setItem(THEME_STORAGE_KEYS.activeSpaceId, spaceId)
      else window.localStorage.removeItem(THEME_STORAGE_KEYS.activeSpaceId)
    } catch {
      // ignore
    }
  },

  setShowArchivedSpaces: (show) => set({ showArchivedSpaces: show }),

  setSidebarCollapsed: (collapsed) => {
    set({ sidebarCollapsed: collapsed })
    try {
      window.localStorage.setItem(THEME_STORAGE_KEYS.sidebarCollapsed, String(collapsed))
    } catch {
      // ignore
    }
  },

  toggleNodeExpanded: (nodeId) =>
    set((s) => ({
      expandedNodeIds: {
        ...s.expandedNodeIds,
        [nodeId]: !s.expandedNodeIds[nodeId],
      },
    })),

  setNodeExpanded: (nodeId, expanded) =>
    set((s) => ({
      expandedNodeIds: {
        ...s.expandedNodeIds,
        [nodeId]: expanded,
      },
    })),

  setSpacesCache: (spaces) => set({ spacesCache: spaces }),
  setMobileNavOpen: (open) => set({ mobileNavOpen: open }),
  setCommandPaletteOpen: (open) => set({ commandPaletteOpen: open }),
  setNotificationsOpen: (open) => set({ notificationsOpen: open }),
  openFeedback: (tab = 'submit') => set({ feedbackOpen: true, feedbackInitialTab: tab }),
  setFeedbackOpen: (open) => set({ feedbackOpen: open }),
  setCreateSpaceDialogOpen: (open) => set({ createSpaceDialogOpen: open }),
  setUnreadNotifications: (count) => set({ unreadNotifications: Math.max(0, count) }),
  incrementUnreadNotifications: () =>
    set((s) => ({ unreadNotifications: s.unreadNotifications + 1 })),
  dismissAnnouncement: () => set({ announcementDismissed: true }),

  resetWorkspaceState: () =>
    set({
      activeSpaceId: null,
      expandedNodeIds: {},
      spacesCache: [],
      mobileNavOpen: false,
      commandPaletteOpen: false,
      notificationsOpen: false,
      feedbackOpen: false,
      unreadNotifications: 0,
    }),
}))
