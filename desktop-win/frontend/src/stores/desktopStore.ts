import { create } from 'zustand'
import { desktopBridge } from '../lib/bridge'
import i18next, { mapLocaleTag } from '../lib/i18n'
import type { ProfileSummary, ServiceStatus, StatusSnapshot, UpdateCheckResult } from '../types'

export type DesktopTab = 'spaces' | 'changes' | 'history' | 'settings'

interface DesktopStoreState {
  snapshot: StatusSnapshot | null
  profiles: ProfileSummary[]
  loading: boolean
  error: string | null
  activeTab: DesktopTab
  selectedSpaceId: string
  serviceStatus: ServiceStatus | null
  updateInfo: UpdateCheckResult | null

  setActiveTab: (tab: DesktopTab) => void
  setSelectedSpaceId: (spaceId: string) => void
  setSnapshot: (snap: StatusSnapshot) => void
  setProfiles: (profiles: ProfileSummary[]) => void
  hydrate: () => Promise<void>
  refreshProfiles: () => Promise<void>
  refreshServiceStatus: () => Promise<void>
  checkForUpdates: () => Promise<UpdateCheckResult | null>
}

export function applyDesktopTheme(theme: 'system' | 'light' | 'dark' | undefined) {
  if (typeof document === 'undefined') return
  const pref = theme || 'system'
  const prefersDark =
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
  const isDark = pref === 'dark' || (pref === 'system' && prefersDark)
  document.documentElement.classList.toggle('dark', isDark)
}

export function normalizeSnapshot(snap: StatusSnapshot): StatusSnapshot {
  const spaces = Array.isArray(snap.spaces) ? snap.spaces : []
  const activeTransfers = Array.isArray(snap.activeTransfers) ? snap.activeTransfers : []
  const recentEvents = Array.isArray(snap.recentEvents) ? snap.recentEvents : []
  const pendingBySpace =
    snap.pendingBySpace && typeof snap.pendingBySpace === 'object' ? snap.pendingBySpace : {}
  const remoteWipe = snap.remoteWipe
    ? {
        ...snap.remoteWipe,
        localFolders: Array.isArray(snap.remoteWipe.localFolders)
          ? snap.remoteWipe.localFolders
          : [],
      }
    : undefined
  return {
    ...snap,
    spaces,
    activeTransfers,
    recentEvents,
    pendingBySpace,
    policy: {
      ...snap.policy,
      ignoredFilenamePatterns: Array.isArray(snap.policy?.ignoredFilenamePatterns)
        ? snap.policy.ignoredFilenamePatterns
        : [],
    },
    remoteWipe,
  }
}

export const useDesktopStore = create<DesktopStoreState>((set, get) => ({
  snapshot: null,
  profiles: [],
  loading: true,
  error: null,
  activeTab: 'spaces',
  selectedSpaceId: '',
  serviceStatus: null,
  updateInfo: null,

  setActiveTab: (activeTab) => set({ activeTab }),
  setSelectedSpaceId: (selectedSpaceId) => set({ selectedSpaceId }),
  setProfiles: (profiles) => set({ profiles }),

  setSnapshot: (rawSnap) => {
    const snap = normalizeSnapshot(rawSnap)
    const prevSelected = get().selectedSpaceId
    const nextSelected =
      prevSelected && snap.spaces.some((s) => s.spaceId === prevSelected)
        ? prevSelected
        : (snap.spaces[0]?.spaceId ?? '')
    if (snap.prefs?.language) {
      const target = mapLocaleTag(snap.prefs.language)
      if (i18next.language !== target) void i18next.changeLanguage(target)
    }
    applyDesktopTheme(snap.prefs?.theme)
    set({ snapshot: snap, loading: false, error: null, selectedSpaceId: nextSelected })
  },

  hydrate: async () => {
    set({ loading: true, error: null })
    try {
      const [snap, sysLoc, profs] = await Promise.all([
        desktopBridge.getSnapshot(),
        desktopBridge.getSystemLocale().catch(() => ({ locale: 'en' })),
        desktopBridge.listProfiles().catch(() => [] as ProfileSummary[]),
      ])
      const targetLoc = mapLocaleTag(snap.prefs.language || sysLoc.locale)
      if (i18next.language !== targetLoc) {
        void i18next.changeLanguage(targetLoc)
      }
      set({ profiles: profs })
      get().setSnapshot(snap)
    } catch (err) {
      set({ loading: false, error: err instanceof Error ? err.message : String(err) })
    }
  },

  refreshProfiles: async () => {
    try {
      const profs = await desktopBridge.listProfiles()
      set({ profiles: profs })
    } catch {
      // ignore if profile listing unavailable
    }
  },

  refreshServiceStatus: async () => {
    try {
      const st = await desktopBridge.getServiceStatus()
      set({ serviceStatus: st })
    } catch {
      // ignore if unsupported
    }
  },

  checkForUpdates: async () => {
    try {
      const res = await desktopBridge.checkUpdate()
      set({ updateInfo: res })
      return res
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err)
      const fallback: UpdateCheckResult = {
        status: 'error',
        available: false,
        currentVersion: get().snapshot?.appVersion ?? '',
        latestVersion: get().snapshot?.appVersion ?? '',
        channel: get().snapshot?.policy.desktopUpdateChannel ?? 'stable',
        error: msg,
      }
      set({ updateInfo: fallback })
      return fallback
    }
  },
}))
