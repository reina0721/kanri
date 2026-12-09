import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { http } from '@/lib/api-client'
import { useAuthStore } from './auth-store'

const initial = useAuthStore.getInitialState()
const adapter = http.defaults.adapter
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

  it('shares pending startup checks and skips the account existence probe for an active session', async () => {
    await Promise.all([initial.auth.bootstrap(), initial.auth.bootstrap()])
    expect(requests).toEqual([setup, session, me, permissions])
    expect(useAuthStore.getState().profile).toEqual(profile)
  })

  it('checks account existence for a guest and directs an empty instance to bootstrap', async () => {
    responses[session] = { authenticated: false }
    responses[bootstrap] = { bootstrapped: false }
    await initial.auth.bootstrap()
    expect(requests).toEqual([setup, session, bootstrap])
    expect(useAuthStore.getState()).toMatchObject({ profile: null, initialized: true, bootstrapped: false })
  })

  it('keeps an unconfigured instance in setup', async () => {
    responses[setup] = { configured: false }
    await initial.auth.bootstrap()
    expect(requests).toEqual([setup])
    expect(useAuthStore.getState().setupStatus?.configured).toBe(false)
  })

  it('retains the signed-in identity when an older guest check finishes', async () => {
    let finish!: (status: { authenticated: boolean }) => void
    responses[session] = new Promise((resolve) => { finish = resolve })
    const pending = initial.auth.bootstrap()
    await expect.poll(() => requests).toContain(session)
    await initial.auth.refresh()
    finish({ authenticated: false })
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
})
