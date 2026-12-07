import * as authAPI from '@/lib/api/auth'
import { KanriApiError } from '@/lib/api/client'
import * as setupAPI from '@/lib/api/setup'
import type { UserProfile, UserSettings } from '@/lib/api/types'
import { create } from 'zustand'

export type SystemState = 'checking' | 'ready' | 'unconfigured' | 'unreachable'

interface SessionState {
  initialized: boolean
  isLoading: boolean
  systemState: SystemState
  consoleUrlHint: string
  profile: UserProfile | null
  settings: UserSettings | null
  bootstrap: () => Promise<void>
  refreshMe: () => Promise<void>
  setProfile: (profile: UserProfile | null) => void
  setSettings: (settings: UserSettings | null) => void
  logout: () => Promise<void>
}

const DEFAULT_CONSOLE_URL =
  import.meta.env.VITE_CONSOLE_URL || 'http://localhost:5174/setup'

export const useSessionStore = create<SessionState>((set) => ({
  initialized: false,
  isLoading: false,
  systemState: 'checking',
  consoleUrlHint: DEFAULT_CONSOLE_URL,
  profile: null,
  settings: null,

  bootstrap: async () => {
    set({ isLoading: true })
    try {
      const setupStatus = await setupAPI.getSetupStatus()
      if (!setupStatus.configured) {
        set({
          systemState: 'unconfigured',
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
      set({ systemState: 'ready' })
    } catch (err) {
      // Distinguish unreachable / proxy gateway errors from structured responses.
      const isGatewayError =
        err instanceof KanriApiError ? err.status >= 500 : true
      set({
        systemState: isGatewayError ? 'unreachable' : 'unconfigured',
        profile: null,
        settings: null,
        initialized: true,
        isLoading: false,
      })
      return
    }

    try {
      const status = await authAPI.getSessionStatus()
      if (!status.authenticated) {
        set({ profile: null, settings: null, initialized: true, isLoading: false })
        return
      }
      const me = await authAPI.getMe()
      set({
        profile: me.profile,
        settings: me.settings,
        initialized: true,
        isLoading: false,
      })
    } catch {
      set({ profile: null, settings: null, initialized: true, isLoading: false })
    }
  },

  refreshMe: async () => {
    try {
      const me = await authAPI.getMe()
      set({ profile: me.profile, settings: me.settings, initialized: true })
    } catch {
      set({ profile: null, settings: null, initialized: true })
    }
  },

  setProfile: (profile) => set({ profile }),
  setSettings: (settings) => set({ settings }),

  logout: async () => {
    try {
      await authAPI.logout()
    } catch {
      // Ignore network errors on logout
    } finally {
      set({ profile: null, settings: null, initialized: true })
    }
  },
}))
