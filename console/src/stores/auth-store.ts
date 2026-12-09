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

async function readIdentity() {
  const [me, perms] = await Promise.all([
    adminAPI.getMe(),
    adminAPI.getMyPermissions().catch(() => ({ permissions: [] as string[], isSuperAdmin: false })),
  ])
  return {
    profile: me.profile,
    permissions: perms.permissions,
    isSuperAdmin:
      perms.isSuperAdmin ||
      perms.permissions.includes('*') ||
      (me.profile.roles ?? []).includes('super_admin'),
  }
}

async function readBootstrapState(generation: number) {
  const guest = { profile: null, permissions: [], isSuperAdmin: false }
  let setupStatus: adminAPI.SetupStatus
  try {
    setupStatus = await adminAPI.getSetupStatus()
  } catch (err) {
    const backendUnreachable =
      err instanceof KanriAdminError ? err.status === 0 || err.status >= 500 : true
    return { ...guest, setupStatus: null, bootstrapped: null, backendUnreachable }
  }
  const state = { ...guest, setupStatus, bootstrapped: false, backendUnreachable: false }
  if (!setupStatus.configured || generation !== authGeneration) return state

  const session = await adminAPI.getSessionStatus().catch(() => null)
  if (generation !== authGeneration) return state
  if (session?.authenticated) {
    const identity = await readIdentity().catch(() => guest)
    return { ...state, ...identity, bootstrapped: true }
  }
  const bootStatus = await adminAPI.getBootstrapStatus().catch(() => ({ bootstrapped: true }))
  return { ...state, bootstrapped: bootStatus.bootstrapped }
}

let authGeneration = 0
let pendingBootstrap: Promise<void> | undefined

function beginAuthChange() {
  pendingBootstrap = undefined
  return ++authGeneration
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
    bootstrap: () => {
      if (pendingBootstrap) return pendingBootstrap
      const generation = beginAuthChange()
      set({ loading: true })
      pendingBootstrap = readBootstrapState(generation).then((snapshot) => {
        if (generation !== authGeneration) return
        set((s) => ({
          ...snapshot,
          initialized: true,
          loading: false,
          auth: { ...s.auth, user: snapshot.profile },
        }))
      }).finally(() => {
        if (generation === authGeneration) pendingBootstrap = undefined
      })
      return pendingBootstrap
    },
    refresh: async () => {
      const generation = beginAuthChange()
      try {
        const identity = await readIdentity()
        if (generation !== authGeneration) return
        set((s) => ({
          ...identity,
          initialized: true,
          loading: false,
          backendUnreachable: false,
          bootstrapped: true,
          setupStatus: s.setupStatus?.configured ? s.setupStatus : null,
          auth: { ...s.auth, user: identity.profile },
        }))
      } finally {
        if (generation === authGeneration && get().loading) set({ loading: false })
      }
    },
    setBearerToken: (token, expiresAt = null) =>
      set({ bearerToken: token, bearerExpiresAt: expiresAt }),
    clearBearerSession: () => set({ bearerToken: '', bearerExpiresAt: null }),
    logout: async () => {
      beginAuthChange()
      await adminAPI.logout().catch(() => {})
      get().auth.reset()
    },
    reset: () => {
      beginAuthChange()
      set((s) => ({
        initialized: true,
        loading: false,
        profile: null,
        permissions: [],
        isSuperAdmin: false,
        bearerToken: '',
        bearerExpiresAt: null,
        auth: { ...s.auth, user: null },
      }))
    },
  },
}))
