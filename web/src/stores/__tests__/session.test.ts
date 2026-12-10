import { KanriApiError } from '@/lib/api/client'
import * as setupAPI from '@/lib/api/setup'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useSessionStore } from '../session'
import { useSiteConfigStore } from '../siteConfig'

describe('useSessionStore bootstrap deduplication and error mapping (P3-1)', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    useSessionStore.setState({
      initialized: false,
      isLoading: false,
      systemState: 'checking',
      profile: null,
      settings: null,
    })
  })
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('deduplicates concurrent bootstrap() calls (React StrictMode double mount)', async () => {
    const spy = vi.spyOn(setupAPI, 'getBootstrapSnapshot').mockImplementation(
      () =>
        new Promise((resolve) =>
          setTimeout(
            () =>
              resolve({
                setup: {
                  configured: true,
                  mode: 'running',
                  isLoopbackRequest: true,
                  requiresSetupToken: false,
                },
                bootstrapped: true,
                siteConfig: useSiteConfigStore.getState().config,
                session: { authenticated: false },
                me: null,
              }),
            10,
          ),
        ),
    )

    await Promise.all([useSessionStore.getState().bootstrap(), useSessionStore.getState().bootstrap()])
    expect(spy).toHaveBeenCalledTimes(1)
    expect(useSessionStore.getState().systemState).toBe('ready')
  })

  it('maps unexpected 4xx errors on /api/v1/bootstrap to unreachable instead of unconfigured', async () => {
    vi.spyOn(setupAPI, 'getBootstrapSnapshot').mockRejectedValue(
      new KanriApiError(429, 'rate.limited', 'Too many requests'),
    )
    await useSessionStore.getState().bootstrap()
    expect(useSessionStore.getState().systemState).toBe('unreachable')
  })
})
