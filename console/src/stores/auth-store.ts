import { create } from 'zustand'
import * as adminAPI from '@/lib/admin-api'
import { KanriAdminError } from '@/lib/api-client'

interface AuthState {
  initialized: boolean
  loading: boolean
  setupStatus: adminAPI.SetupStatus | null
  bootstrapped: boolean | null
  backendUnreachable: boolean
  profile: adminAPI.UserProfile | null
  permissions: string[]
  isSuperAdmin: boolean
  bearerToken: string
  bearerExpiresAt: string | null
  hasPermission: (...codes: string[]) => boolean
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

export const useAuthStore = create<AuthState>()((set, get) => ({
  initialized: false,
  loading: false,
  setupStatus: null,
  bootstrapped: null,
  backendUnreachable: false,
  profile: null,
  permissions: [],
  isSuperAdmin: false,
  bearerToken: '',
  bearerExpiresAt: null,
  hasPermission: (...codes: string[]) => {
    const state = get()
    if (state.isSuperAdmin || state.permissions.includes('*')) return true
    if (codes.length === 0) return true
    return codes.some((code) => state.permissions.includes(code))
  },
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
            bootstrapped: false,
            backendUnreachable: false,
            profile: null,
            permissions: [],
            isSuperAdmin: false,
            auth: { ...s.auth, user: null },
          }))
          return
        }
        const bootStatus = await adminAPI.getBootstrapStatus().catch(() => ({ bootstrapped: true }))
        set({
          setupStatus,
          bootstrapped: bootStatus.bootstrapped,
          backendUnreachable: false,
        })
      } catch (err) {
        const unreachable =
          err instanceof KanriAdminError ? err.status === 0 || err.status >= 500 : true
        set((s) => ({
          initialized: true,
          loading: false,
          setupStatus: null,
          bootstrapped: null,
          backendUnreachable: unreachable,
          profile: null,
          permissions: [],
          isSuperAdmin: false,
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
            permissions: [],
            isSuperAdmin: false,
            auth: { ...s.auth, user: null },
          }))
          return
        }
        const [me, perms] = await Promise.all([
          adminAPI.getMe(),
          adminAPI.getMyPermissions().catch(() => ({
            accountId: '',
            roleNames: [],
            permissions: [] as string[],
            isSuperAdmin: false,
          })),
        ])
        set((s) => ({
          initialized: true,
          loading: false,
          bootstrapped: true,
          profile: me.profile,
          permissions: perms.permissions,
          isSuperAdmin:
            perms.isSuperAdmin ||
            perms.permissions.includes('*') ||
            (me.profile.roles ?? []).includes('super_admin'),
          auth: { ...s.auth, user: me.profile },
        }))
      } catch {
        set((s) => ({
          initialized: true,
          loading: false,
          profile: null,
          permissions: [],
          isSuperAdmin: false,
          auth: { ...s.auth, user: null },
        }))
      }
    },
    refresh: async () => {
      const [setupStatus, me, perms] = await Promise.all([
        adminAPI.getSetupStatus().catch(() => null),
        adminAPI.getMe(),
        adminAPI.getMyPermissions().catch(() => ({
          accountId: '',
          roleNames: [],
          permissions: [] as string[],
          isSuperAdmin: false,
        })),
      ])
      set((s) => ({
        initialized: true,
        backendUnreachable: false,
        bootstrapped: true,
        setupStatus: setupStatus ?? s.setupStatus,
        profile: me.profile,
        permissions: perms.permissions,
        isSuperAdmin:
          perms.isSuperAdmin ||
          perms.permissions.includes('*') ||
          (me.profile.roles ?? []).includes('super_admin'),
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
        permissions: [],
        isSuperAdmin: false,
        bearerToken: '',
        bearerExpiresAt: null,
        auth: { ...s.auth, user: null },
      }))
    },
    reset: () =>
      set((s) => ({
        initialized: true,
        profile: null,
        permissions: [],
        isSuperAdmin: false,
        bearerToken: '',
        bearerExpiresAt: null,
        auth: { ...s.auth, user: null },
      })),
  },
}))
