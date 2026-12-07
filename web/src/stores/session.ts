import * as authAPI from '@/lib/api/auth'
import type { UserProfile, UserSettings } from '@/lib/api/types'
import { create } from 'zustand'

interface SessionState {
  initialized: boolean
  isLoading: boolean
  profile: UserProfile | null
  settings: UserSettings | null
  bootstrap: () => Promise<void>
  refreshMe: () => Promise<void>
  setProfile: (profile: UserProfile | null) => void
  setSettings: (settings: UserSettings | null) => void
  logout: () => Promise<void>
}

export const useSessionStore = create<SessionState>((set) => ({
  initialized: false,
  isLoading: false,
  profile: null,
  settings: null,

  bootstrap: async () => {
    set({ isLoading: true })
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
