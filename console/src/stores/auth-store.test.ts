import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { http } from '@/lib/api-client'
import { PUBLIC_SITE_CONFIG_QUERY_KEY, queryClient } from '@/lib/query-client'
import { useAuthStore } from './auth-store'

const initial = useAuthStore.getInitialState()
const adapter = http.defaults.adapter
const bootstrapSnap = '/api/v1/bootstrap'
const setup = '/api/v1/system/setup/status'
const session = '/api/v1/auth/session'
const bootstrap = '/api/v1/auth/bootstrap/status'
const me = '/api/v1/me'
const permissions = '/api/v1/me/permissions'
const profile = { accountId: 'current', uid: 1, username: 'reader' }

describe('console session hydration', () => {
  let requests: string[]
  let responses: Record<string, unknown>
  beforeEach(() => {
    useAuthStore.setState(initial, true)
    requests = []
    responses = {
      [bootstrapSnap]: {
        setup: { configured: true, mode: 'running' },
        bootstrapped: true,
        siteConfig: {},
        session: { authenticated: true },
        me: { profile },
        permissions: { permissions: ['documents.read'], isSuperAdmin: false },
      },
      [setup]: { configured: true, mode: 'running' },
      [session]: { authenticated: true },
      [bootstrap]: { bootstrapped: true },
      [me]: { profile },
      [permissions]: { permissions: ['documents.read'], isSuperAdmin: false },
    }
    http.defaults.adapter = async (config) => {
      const path = config.url!
      requests.push(path)
      if (!(path in responses)) throw new Error(`Unexpected request ${path}`)
      return { config, headers: {}, status: 200, statusText: 'OK', data: { data: await responses[path] } }
    }
  })
  afterEach(() => {
    initial.auth.reset()
    useAuthStore.setState(initial, true)
    http.defaults.adapter = adapter
  })

  it('loads the profile and current permissions after sign-in without another setup probe', async () => {
    let finish!: (value: { profile: typeof profile }) => void
    responses[me] = new Promise((resolve) => { finish = resolve })
    const pending = initial.auth.refresh()
    await expect.poll(() => requests).toContain(permissions)
    finish({ profile })
    await pending
    expect(requests).toEqual([me, permissions])
    expect(useAuthStore.getState()).toMatchObject({ profile, permissions: ['documents.read'], bootstrapped: true })
  })

  it('shares pending startup checks via a single aggregated /api/v1/bootstrap request', async () => {
    await Promise.all([initial.auth.bootstrap(), initial.auth.bootstrap()])
    expect(requests).toEqual([bootstrapSnap])
    expect(useAuthStore.getState()).toMatchObject({
      profile,
      permissions: ['documents.read'],
      bootstrapped: true,
    })
  })

  it('directs an empty instance to bootstrap when guest snapshot reports bootstrapped=false', async () => {
    responses[bootstrapSnap] = {
      setup: { configured: true, mode: 'running' },
      bootstrapped: false,
      siteConfig: {},
      session: { authenticated: false },
      me: null,
      permissions: null,
    }
    await initial.auth.bootstrap()
    expect(requests).toEqual([bootstrapSnap])
    expect(useAuthStore.getState()).toMatchObject({ profile: null, initialized: true, bootstrapped: false })
  })

  it('keeps an unconfigured instance in setup', async () => {
    responses[bootstrapSnap] = {
      setup: { configured: false, mode: 'setup' },
      bootstrapped: false,
      siteConfig: null,
      session: { authenticated: false },
      me: null,
      permissions: null,
    }
    await initial.auth.bootstrap()
    expect(requests).toEqual([bootstrapSnap])
    expect(useAuthStore.getState().setupStatus?.configured).toBe(false)
  })

  it('retains the signed-in identity when an older guest bootstrap check finishes', async () => {
    let finish!: (snap: Record<string, unknown>) => void
    responses[bootstrapSnap] = new Promise((resolve) => { finish = resolve })
    const pending = initial.auth.bootstrap()
    await expect.poll(() => requests).toContain(bootstrapSnap)
    await initial.auth.refresh()
    finish({
      setup: { configured: true, mode: 'running' },
      bootstrapped: false,
      siteConfig: {},
      session: { authenticated: false },
      me: null,
      permissions: null,
    })
    await pending
    expect(requests).not.toContain(bootstrap)
    expect(useAuthStore.getState()).toMatchObject({ profile, bootstrapped: true, loading: false })
  })

  it('keeps a reset session signed out when an in-flight permission read completes', async () => {
    let finish!: (value: { permissions: string[], isSuperAdmin: boolean }) => void
    responses[permissions] = new Promise((resolve) => { finish = resolve })
    const pending = initial.auth.refresh()
    await expect.poll(() => requests).toContain(permissions)
    initial.auth.reset()
    finish({ permissions: ['*'], isSuperAdmin: true })
    await pending
    expect(useAuthStore.getState()).toMatchObject({ profile: null, permissions: [], isSuperAdmin: false })
  })

  it('clears queryClient on reset, logout, and cross-account refresh (P0-2) and hydrates siteConfig (P1-6)', async () => {
    const mockSiteConfig = { siteName: 'Hydrated Kanri', auth: { mailDeliveryEnabled: true } }
    responses[bootstrapSnap] = {
      setup: { configured: true, mode: 'running' },
      bootstrapped: true,
      siteConfig: mockSiteConfig,
      session: { authenticated: true },
      me: { profile },
      permissions: { permissions: ['*'], isSuperAdmin: true },
    }
    await initial.auth.bootstrap()
    expect(queryClient.getQueryData(PUBLIC_SITE_CONFIG_QUERY_KEY)).toEqual(mockSiteConfig)

    // Seed sensitive admin cache under user A.
    queryClient.setQueryData(['admin-users', '', '', 1, 20], { items: [{ accountId: 'secret' }] })
    expect(queryClient.getQueryData(['admin-users', '', '', 1, 20])).toBeDefined()

    // Reset must wipe all cached queries immediately.
    initial.auth.reset()
    expect(queryClient.getQueryData(['admin-users', '', '', 1, 20])).toBeUndefined()

    // Switching accounts via refresh() must also wipe cached queries.
    queryClient.setQueryData(['admin-dashboard-summary'], { usersCount: 99 })
    responses[me] = { profile: { accountId: 'other-admin', uid: 2, username: 'admin2' } }
    await initial.auth.refresh()
    expect(queryClient.getQueryData(['admin-dashboard-summary'])).toBeUndefined()
  })
})
