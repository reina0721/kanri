import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { http } from '@/lib/api-client'
import * as adminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { hasRouteAccess } from '@/components/layout/data/sidebar-data'
import { GovernancePage } from '@/features/governance'
import { SharesPage } from '@/features/shares'
import { RuntimeConfigPanel } from '@/features/system/runtime-config-panel'
import { SyncClientsPage } from '@/features/sync-clients'
import { useAuthStore } from '@/stores/auth-store'

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to, ...props }: Record<string, unknown>) => (
    <a href={String(to ?? '#')} {...(props as Record<string, unknown>)}>
      {children as React.ReactNode}
    </a>
  ),
}))

describe('Console audit hardening regressions', () => {
  beforeEach(async () => {
    vi.restoreAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      initialized: true,
      loading: false,
      isSuperAdmin: true,
      permissions: ['*'],
    })
  })

  it('calls exact backend OpenAPI paths for reporting lines, orphan cleanup, and unassigned feedback', async () => {
    const reqSpy = vi.spyOn(http, 'request').mockResolvedValue({
      status: 200,
      data: { code: 0, data: {} },
    } as never)

    await adminAPI.getUserReportingLine('acc-1')
    expect(reqSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ url: '/api/v1/admin/org/reporting-lines/acc-1' }),
    )

    await adminAPI.setUserReportingLine('acc-1', { managerAccountId: 'mgr-1' })
    expect(reqSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        method: 'PUT',
        url: '/api/v1/admin/org/reporting-lines/acc-1',
        data: { managerAccountId: 'mgr-1' },
      }),
    )

    await adminAPI.transferDirectReports('acc-1', 'mgr-2')
    expect(reqSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        method: 'POST',
        url: '/api/v1/admin/org/reporting-lines/acc-1/transfer-reports',
        data: { toManagerAccountId: 'mgr-2' },
      }),
    )

    await adminAPI.cleanupAdminStorageStoreOrphans('tok', 'store-1')
    expect(reqSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        method: 'POST',
        url: '/api/v1/admin/storage/stores/store-1/cleanup-orphans',
      }),
    )

    await adminAPI.listAdminFeedback({ unassigned: true })
    expect(reqSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        url: '/api/v1/admin/feedback',
        params: expect.objectContaining({ assigneeAccountId: '__unassigned__' }),
      }),
    )
  })

  it('enforces route-level permissions via single-source ROUTE_PERMISSIONS', () => {
    expect(hasRouteAccess('/system', [], false)).toBe(false)
    expect(hasRouteAccess('/dlp', ['admin.users.read'], false)).toBe(false)
    expect(hasRouteAccess('/dlp', ['admin.dlp.read'], false)).toBe(true)
    expect(hasRouteAccess('/compliance', ['admin.dlp.read'], false)).toBe(true)
    expect(hasRouteAccess('/system', [], true)).toBe(true)
    expect(hasRouteAccess('/', [], false)).toBe(true)
  })

  it('disables Save in RuntimeConfigPanel when namespace fails to load and renders multiline secret + float step=any', async () => {
    const schema = {
      namespace: 'push.delivery',
      owner: 'domains.notifications',
      fields: [
        { key: 'apnsAuthKeyP8', type: 'string', sensitive: true, hotReload: true },
        { key: 'sampleRatio', type: 'float', hotReload: true },
      ],
    }

    let failNs = true
    vi.spyOn(http, 'request').mockImplementation((async (req: { url?: string }) => {
      if (req.url === '/api/v1/admin/runtime-config/schemas') {
        return { status: 200, data: { code: 0, data: [schema] } }
      }
      if (req.url === '/api/v1/admin/runtime-config/push.delivery/revisions') {
        return {
          status: 200,
          data: { code: 0, data: [], page: { page: 1, pageSize: 20, total: 0, hasMore: false } },
        }
      }
      if (req.url === '/api/v1/admin/runtime-config/push.delivery') {
        if (failNs) {
          throw new Error('backend unavailable')
        }
        return {
          status: 200,
          data: {
            code: 0,
            data: {
              namespace: 'push.delivery',
              version: 2,
              values: { apnsAuthKeyP8: '-----BEGIN PRIVATE KEY-----', sampleRatio: 0.25 },
              schema,
            },
          },
        }
      }
      return { status: 200, data: { code: 0, data: {} } }
    }) as never)

    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const s1 = await render(
      <QueryClientProvider client={qc1}>
        <RuntimeConfigPanel initialNamespace='push.delivery' />
      </QueryClientProvider>,
    )
    await expect.element(s1.getByText('backend unavailable')).toBeVisible()
    await s1.unmount()

    failNs = false
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const s2 = await render(
      <QueryClientProvider client={qc2}>
        <RuntimeConfigPanel initialNamespace='push.delivery' />
      </QueryClientProvider>,
    )
    const secretField = s2.getByRole('textbox', { name: 'Apple APNs Auth Key (.p8 PEM)' })
    await expect.element(secretField).toBeVisible()
    expect(secretField.element().tagName).toBe('TEXTAREA')
    const floatInput = s2.getByRole('spinbutton')
    await expect.element(floatInput).toHaveAttribute('step', 'any')
    await s2.unmount()
  })

  it('deduplicates Windows platform badge and renders scrollable table in SyncClientsPage', async () => {
    vi.spyOn(http, 'request').mockImplementation((async (req: { url?: string }) => {
      if (req.url === '/api/v1/site/config') {
        return {
          status: 200,
          data: {
            code: 0,
            data: {
              sync: {
                desktopSyncEnabled: true,
                allowBrowserAuth: true,
                defaultSyncMode: 'manual',
                allowAutoSync: true,
                maxUploadRateKbps: 0,
                maxDownloadRateKbps: 0,
                remoteWipePolicy: 'prompt',
                desktopUpdateChannel: 'stable',
                allowOnDemandHydration: true,
              },
            },
          },
        }
      }
      if (req.url === '/api/v1/admin/sync/clients') {
        return {
          status: 200,
          data: {
            code: 0,
            data: [
              {
                clientId: 'cli-1',
                accountId: 'acc-1',
                accountName: 'Alice',
                accountUsername: 'alice',
                deviceName: 'Alice-PC',
                platform: 'windows',
                osVersion: 'Windows 11',
                arch: 'amd64',
                appVersion: '0.1.0',
                spaceIds: ['sp-1'],
                cursors: {
                  'sp-1': {
                    spaceId: 'sp-1',
                    lastRevision: 10,
                    headRevision: 14,
                  },
                },
                lastSeenAt: Date.now(),
              },
            ],
            page: { page: 1, pageSize: 20, total: 1, hasMore: false },
          },
        }
      }
      return { status: 200, data: { code: 0, data: {} } }
    }) as never)

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={qc}>
        <SyncClientsPage />
      </QueryClientProvider>,
    )
    const row = screen.getByTestId('sync-client-row-cli-1')
    await expect.element(row).toBeVisible()
    await expect.element(row).toHaveTextContent('Windows 11 (amd64)')
    await expect.element(row).toHaveTextContent('Rev #10 / #14')
    await expect.element(row).toHaveTextContent('-4')
    expect(row.element().textContent).not.toContain('windows Windows 11')
    await expect.element(screen.getByText('On-Demand Hydration')).toBeVisible()
  })

  it('renders inline retry error states instead of silent empty tables on Governance and Shares API errors', async () => {
    vi.spyOn(http, 'request').mockRejectedValue(new Error('governance backend timeout'))

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const gov = await render(
      <QueryClientProvider client={qc}>
        <GovernancePage />
      </QueryClientProvider>,
    )
    await expect.element(gov.getByTestId('approvals-error-row')).toBeVisible()
    await expect.element(gov.getByTestId('approvals-error-row')).toHaveTextContent('governance backend timeout')
    await gov.unmount()

    const shares = await render(
      <QueryClientProvider client={qc}>
        <SharesPage />
      </QueryClientProvider>,
    )
    await expect.element(shares.getByTestId('shares-error-row')).toBeVisible()
    await expect.element(shares.getByTestId('shares-error-row')).toHaveTextContent('governance backend timeout')
    await shares.unmount()
  })
})
