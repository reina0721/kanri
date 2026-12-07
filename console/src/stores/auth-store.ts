import { create } from 'zustand'
import * as adminAPI from '@/lib/admin-api'

interface AuthState {
  initialized: boolean
  loading: boolean
  profile: adminAPI.UserProfile | null
  bearerToken: string
  auth: {
    user: adminAPI.UserProfile | null
    bootstrap: () => Promise<void>
    refresh: () => Promise<void>
    setBearerToken: (token: string) => void
    logout: () => Promise<void>
    reset: () => void
  }
}

export const useAuthStore = create<AuthState>()((set) => ({
  initialized: false,
  loading: false,
  profile: null,
  bearerToken: '',
  auth: {
    user: null,
    bootstrap: async () => {
      set({ loading: true })
      try {
        const status = await adminAPI.getSessionStatus()
        if (!status.authenticated) {
          set((s) => ({
            initialized: true,
            loading: false,
            profile: null,
            auth: { ...s.auth, user: null },
          }))
          return
        }
        const me = await adminAPI.getMe()
        set((s) => ({
          initialized: true,
          loading: false,
          profile: me.profile,
          auth: { ...s.auth, user: me.profile },
        }))
      } catch {
        set((s) => ({
          initialized: true,
          loading: false,
          profile: null,
          auth: { ...s.auth, user: null },
        }))
      }
    },
    refresh: async () => {
      const me = await adminAPI.getMe()
      set((s) => ({
        initialized: true,
        profile: me.profile,
        auth: { ...s.auth, user: me.profile },
      }))
    },
    setBearerToken: (token) => set({ bearerToken: token }),
    logout: async () => {
      await adminAPI.logout().catch(() => {})
      set((s) => ({
        initialized: true,
        profile: null,
        bearerToken: '',
        auth: { ...s.auth, user: null },
      }))
    },
    reset: () =>
      set((s) => ({
        initialized: true,
        profile: null,
        bearerToken: '',
        auth: { ...s.auth, user: null },
      })),
  },
}))
