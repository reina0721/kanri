import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { http, KanriAdminError } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { Dashboard } from './index'

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a>,
}))
vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

const adapter = http.defaults.adapter

describe('Dashboard loading and error states (P1-2)', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en')
  })
  afterEach(async () => {
    await cleanup()
    http.defaults.adapter = adapter
  })

  it('shows neutral loading badges instead of red degraded badges while summary is in-flight', async () => {
    let resolveSummary!: () => void
    http.defaults.adapter = async (config) => {
      if (config.url === '/api/v1/admin/dashboard/summary') {
        await new Promise<void>((r) => {
          resolveSummary = r
        })
        return {
          config,
          headers: {},
          status: 200,
          statusText: 'OK',
          data: {
            data: {
              usersCount: 5,
              health: { live: true, ready: true, checkedAt: new Date().toISOString() },
            },
          },
        }
      }
      throw new Error(`Unexpected request ${config.url}`)
    }
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={client}>
        <Dashboard />
      </QueryClientProvider>,
    )
    await expect.element(screen.getByTestId('probe-loading').first()).toBeVisible()
    expect(screen.getByText(i18n.t('dashboard.unhealthy')).query()).toBeNull()
    resolveSummary()
    await expect.element(screen.getByText(i18n.t('dashboard.healthy')).first()).toBeVisible()
  })

  it('shows an error banner and neutral probe badges instead of false red degraded badges on 403/500', async () => {
    http.defaults.adapter = async () => {
      throw new KanriAdminError(403, 'cluster.forbidden', 'Access restricted')
    }
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={client}>
        <Dashboard />
      </QueryClientProvider>,
    )
    await expect.element(screen.getByTestId('dashboard-error-banner')).toHaveTextContent('Access restricted')
    await expect.element(screen.getByTestId('probe-unknown').first()).toBeVisible()
    expect(screen.getByText(i18n.t('dashboard.unhealthy')).query()).toBeNull()
  })
})
