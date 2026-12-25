import * as authAPI from '@/lib/api/auth'
import { KanriApiError, registerSessionInvalidatedHandler } from '@/lib/api/client'
import * as setupAPI from '@/lib/api/setup'
import type { UserProfile, UserSettings } from '@kanri/contracts-sdk'
import { create } from 'zustand'
import { clearOfflineCache } from '@/lib/offlineCache'
import { queryClient } from '@/lib/queryClient'
import { useUploadQueueStore } from '@/lib/upload/uploadManager'
import { useDrawersStore } from './drawers'
import { useLocksStore } from './locks'
import { useNotificationsStore } from './notifications'
import { useRealtimeStore } from './realtime'
import { useSiteConfigStore } from './siteConfig'
import { useTreeStore } from './tree'
import { useUserDirectoryStore } from './userDirectory'

export type SystemState = 'checking' | 'ready' | 'unconfigured' | 'unreachable'

interface SessionState {
  initialized: boolean
  isLoading: boolean
  systemState: SystemState
  sessionCookieSecure: boolean
  consoleUrlHint: string
  profile: UserProfile | null
  settings: UserSettings | null
  roleNames: string[]
  permissions: string[]
  isSuperAdmin: boolean
  hasPermission: (...codes: string[]) => boolean
  canCreateSpace: () => boolean
  bootstrap: () => Promise<void>
  refreshMe: () => Promise<void>
  setProfile: (profile: UserProfile | null) => void
  setSettings: (settings: UserSettings | null) => void
  logout: () => Promise<void>
}

const DEFAULT_CONSOLE_URL =
  import.meta.env.VITE_CONSOLE_URL || '/console/setup'

let pendingBootstrap: Promise<void> | null = null
let authEpoch = 0

function classifyBootstrapError(err: unknown): SystemState {
  if (err instanceof KanriApiError && err.code === 'setup.not_configured') {
    return 'unconfigured'
  }
  return 'unreachable'
}

const EMPTY_PERMS = {
  roleNames: [] as string[],
  permissions: [] as string[],
  isSuperAdmin: false,
}

function normalizePermissions(
  profile: UserProfile | null,
  raw?: { roleNames?: string[]; permissions?: string[]; isSuperAdmin?: boolean } | null,
) {
  const permissions = raw?.permissions ?? []
  const roleNames = raw?.roleNames ?? profile?.roles ?? []
  const isSuperAdmin =
    Boolean(raw?.isSuperAdmin) ||
    permissions.includes('*') ||
    roleNames.includes('super_admin') ||
    (profile?.roles ?? []).includes('super_admin')
  return { roleNames, permissions, isSuperAdmin }
}

async function fetchPermissionsSafe(profile: UserProfile | null) {
  const raw =
    typeof authAPI.getMyPermissions === 'function'
      ? await authAPI.getMyPermissions().catch(() => null)
      : null
  return normalizePermissions(profile, raw)
}

export const useSessionStore = create<SessionState>((set, get) => ({
  initialized: false,
  isLoading: false,
  systemState: 'checking',
  sessionCookieSecure: true,
  consoleUrlHint: DEFAULT_CONSOLE_URL,
  profile: null,
  settings: null,
  ...EMPTY_PERMS,

  hasPermission: (...codes: string[]) => {
    const state = get()
    if (state.isSuperAdmin || state.permissions.includes('*')) return true
    if (codes.length === 0) return true
    return codes.some((code) => state.permissions.includes(code))
  },

  canCreateSpace: () => {
    const state = get()
    return (
      state.isSuperAdmin ||
      state.permissions.includes('*') ||
      state.permissions.includes('spaces.create') ||
      state.permissions.includes('admin.spaces.write')
    )
  },

  bootstrap: async () => {
    if (pendingBootstrap) {
      return pendingBootstrap
    }
    const epoch = authEpoch
    set({ isLoading: true })
    const run = (async () => {
      try {
        const snap = await setupAPI.getBootstrapSnapshot()
        if (epoch !== authEpoch) return
        if (!snap.setup.configured) {
          set({
            systemState: 'unconfigured',
            sessionCookieSecure: snap.setup.sessionCookieSecure ?? true,
            consoleUrlHint:
              import.meta.env.VITE_CONSOLE_URL ||
              snap.setup.defaults?.consoleUrlHint ||
              DEFAULT_CONSOLE_URL,
            profile: null,
            settings: null,
            ...EMPTY_PERMS,
            initialized: true,
            isLoading: false,
          })
          return
        }
        set({
          systemState: 'ready',
          sessionCookieSecure: snap.setup.sessionCookieSecure ?? true,
          consoleUrlHint:
            import.meta.env.VITE_CONSOLE_URL ||
            snap.setup.defaults?.consoleUrlHint ||
            DEFAULT_CONSOLE_URL,
        })
        if (snap.siteConfig) {
          useSiteConfigStore.getState().hydrateSiteConfig(snap.siteConfig)
        } else {
          await useSiteConfigStore.getState().loadSiteConfig(true)
        }
        if (epoch !== authEpoch) return
        if (snap.session?.authenticated) {
          if (snap.me) {
            const perms = snap.permissions
              ? normalizePermissions(snap.me.profile, snap.permissions)
              : await fetchPermissionsSafe(snap.me.profile)
            if (epoch !== authEpoch) return
            set({
              profile: snap.me.profile,
              settings: snap.me.settings,
              ...perms,
              initialized: true,
              isLoading: false,
            })
            return
          }
          try {
            const me = await authAPI.getMe()
            const perms = await fetchPermissionsSafe(me.profile)
            if (epoch !== authEpoch) return
            set({
              profile: me.profile,
              settings: me.settings,
              ...perms,
              initialized: true,
              isLoading: false,
            })
            return
          } catch {
            if (epoch !== authEpoch) return
          }
        }
        set({ profile: null, settings: null, ...EMPTY_PERMS, initialized: true, isLoading: false })
        return
      } catch (err) {
        if (epoch !== authEpoch) return
        // Fallback for legacy backends or unit tests mocking individual endpoints.
        if (!(err instanceof KanriApiError && err.status === 404)) {
          set({
            systemState: classifyBootstrapError(err),
            profile: null,
            settings: null,
            ...EMPTY_PERMS,
            initialized: true,
            isLoading: false,
          })
          return
        }
      }

      try {
        const setupStatus = await setupAPI.getSetupStatus()
        if (epoch !== authEpoch) return
        if (!setupStatus.configured) {
          set({
            systemState: 'unconfigured',
            sessionCookieSecure: setupStatus.sessionCookieSecure ?? true,
            consoleUrlHint:
              import.meta.env.VITE_CONSOLE_URL ||
              setupStatus.defaults?.consoleUrlHint ||
              DEFAULT_CONSOLE_URL,
            profile: null,
            settings: null,
            initialized: true,
            isLoading: false,
          })
          return
        }
        set({
          systemState: 'ready',
          sessionCookieSecure: setupStatus.sessionCookieSecure ?? true,
          consoleUrlHint:
            import.meta.env.VITE_CONSOLE_URL ||
            setupStatus.defaults?.consoleUrlHint ||
            DEFAULT_CONSOLE_URL,
        })
      } catch (err) {
        if (epoch !== authEpoch) return
        set({
          systemState: classifyBootstrapError(err),
          profile: null,
          settings: null,
          initialized: true,
          isLoading: false,
        })
        return
      }

      // Load dynamic site configuration (branding, portal limits, feature flags)
      await useSiteConfigStore.getState().loadSiteConfig(true)
      if (epoch !== authEpoch) return

      try {
        const status = await authAPI.getSessionStatus()
        if (epoch !== authEpoch) return
        if (!status.authenticated) {
          set({ profile: null, settings: null, ...EMPTY_PERMS, initialized: true, isLoading: false })
          return
        }
        const me = await authAPI.getMe()
        const perms = await fetchPermissionsSafe(me.profile)
        if (epoch !== authEpoch) return
        set({
          profile: me.profile,
          settings: me.settings,
          ...perms,
          initialized: true,
          isLoading: false,
        })
      } catch {
        if (epoch !== authEpoch) return
        set({ profile: null, settings: null, ...EMPTY_PERMS, initialized: true, isLoading: false })
      }
    })().finally(() => {
      if (pendingBootstrap === run) {
        pendingBootstrap = null
      }
    })
    pendingBootstrap = run
    return run
  },

  refreshMe: async () => {
    try {
      const me = await authAPI.getMe()
      const perms = await fetchPermissionsSafe(me.profile)
      set({
        profile: me.profile,
        settings: me.settings,
        ...perms,
        initialized: true,
      })
    } catch (err) {
      set({ profile: null, settings: null, ...EMPTY_PERMS, initialized: true })
      throw err
    }
  },

  setProfile: (profile) => set({ profile }),
  setSettings: (settings) => set({ settings }),

  logout: async () => {
    authEpoch += 1
    pendingBootstrap = null
    try {
      await authAPI.logout()
    } catch {
      // Ignore network errors on logout
    } finally {
      useTreeStore.getState().reset()
      useDrawersStore.getState().close()
      useLocksStore.getState().reset()
      useNotificationsStore.getState().reset()
      useUserDirectoryStore.getState().reset()
      useRealtimeStore.getState().reset()
      useUploadQueueStore.getState().clearAll()
      void clearOfflineCache()
      void import('@/features/collab/yjsProvider').then((m) => m.clearAllCollabOfflineCaches())
      if (typeof BroadcastChannel !== 'undefined') {
        try {
          const bc = new BroadcastChannel('kanri-realtime-sync')
          bc.postMessage({ type: 'session_logout' })
          bc.close()
        } catch {
          // ignore
        }
      }
      queryClient.clear()
      set({ profile: null, settings: null, ...EMPTY_PERMS, initialized: true, isLoading: false })
    }
  },
}))

registerSessionInvalidatedHandler((err) => {
  const current = useSessionStore.getState()
  if (!current.profile) return
  if (
    err.status === 401 ||
    err.code === 'auth.account_deleted' ||
    err.code === 'accounts.account_deleted' ||
    err.code === 'accounts.account_banned' ||
    err.code === 'auth.session_revoked'
  ) {
    authEpoch += 1
    pendingBootstrap = null
    useTreeStore.getState().reset()
    useDrawersStore.getState().close()
    useLocksStore.getState().reset()
    useNotificationsStore.getState().reset()
    useUserDirectoryStore.getState().reset()
    useRealtimeStore.getState().reset()
    useUploadQueueStore.getState().clearAll()
    void clearOfflineCache()
    void import('@/features/collab/yjsProvider').then((m) => m.clearAllCollabOfflineCaches())
    queryClient.clear()
    useSessionStore.setState({
      profile: null,
      settings: null,
      ...EMPTY_PERMS,
      initialized: true,
      isLoading: false,
    })
  }
})
