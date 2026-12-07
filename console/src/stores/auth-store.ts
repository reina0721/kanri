import { create } from 'zustand'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError } from '@/lib/api-client'

interface AuthState {
  initialized: boolean
  loading: boolean
  setupStatus: adminAPI.SetupStatus | null
  backendUnreachable: boolean
  profile: adminAPI.UserProfile | null
  bearerToken: string
  bearerExpiresAt: string | null
  auth: {
    user: adminAPI.UserProfile | null
    bootstrap: () => Promise<void>
    refresh: () => Promise<void>
    setBearerToken: (token: string, expiresAt?: string | null) => void
    clearBearerSession: () => void
    logout: () => Promise<void>
    reset: () => void
  }
}

export const useAuthStore = create<AuthState>()((set) => ({
  initialized: false,
  loading: false,
  setupStatus: null,
  backendUnreachable: false,
  profile: null,
  bearerToken: '',
  bearerExpiresAt: null,
  auth: {
    user: null,
    bootstrap: async () => {
      set({ loading: true })
      try {
        const setupStatus = await adminAPI.getSetupStatus()
        if (!setupStatus.configured) {
          set((s) => ({
            initialized: true,
            loading: false,
            setupStatus,
            backendUnreachable: false,
            profile: null,
            auth: { ...s.auth, user: null },
          }))
          return
        }
        set({ setupStatus, backendUnreachable: false })
      } catch (err) {
        const unreachable =
          err instanceof KanriAdminError ? err.status === 0 || err.status >= 500 : true
        set((s) => ({
          initialized: true,
          loading: false,
          setupStatus: null,
          backendUnreachable: unreachable,
          profile: null,
          auth: { ...s.auth, user: null },
        }))
        return
      }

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
      const setupStatus = await adminAPI.getSetupStatus().catch(() => null)
      const me = await adminAPI.getMe()
      set((s) => ({
        initialized: true,
        backendUnreachable: false,
        setupStatus: setupStatus ?? s.setupStatus,
        profile: me.profile,
        auth: { ...s.auth, user: me.profile },
      }))
    },
    setBearerToken: (token, expiresAt = null) =>
      set({ bearerToken: token, bearerExpiresAt: expiresAt }),
    clearBearerSession: () => set({ bearerToken: '', bearerExpiresAt: null }),
    logout: async () => {
      await adminAPI.logout().catch(() => {})
      set((s) => ({
        initialized: true,
        profile: null,
        bearerToken: '',
        bearerExpiresAt: null,
        auth: { ...s.auth, user: null },
      }))
    },
    reset: () =>
      set((s) => ({
        initialized: true,
        profile: null,
        bearerToken: '',
        bearerExpiresAt: null,
        auth: { ...s.auth, user: null },
      })),
  },
}))
