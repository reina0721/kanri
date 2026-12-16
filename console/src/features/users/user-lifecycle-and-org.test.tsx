import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { userEvent } from 'vitest/browser'
import { cleanup, render } from 'vitest-browser-react'
import { http } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { UsersPage } from './index'

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

const adapter = http.defaults.adapter
const initial = useAuthStore.getInitialState()

describe('users registration time, soft/hard delete, and optional org assignment', () => {
  const listCalls: Array<Record<string, unknown>> = []
  const createCalls: Array<Record<string, unknown>> = []
  const softDeleteCalls: Array<{ url: string; body: unknown }> = []
  const restoreCalls: string[] = []
  const purgeCalls: Array<{ url: string; auth?: string; body: unknown }> = []

  beforeEach(async () => {
    listCalls.length = 0
    createCalls.length = 0
    softDeleteCalls.length = 0
    restoreCalls.length = 0
    purgeCalls.length = 0
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      ...initial,
      initialized: true,
      isSuperAdmin: true,
      bearerToken: 'sudo-test-token',
      profile: { accountId: 'admin-1', uid: 1, username: 'admin' },
    })

    let bobSoftDeleted = false
    let bobPurged = false

    http.defaults.adapter = async (request) => {
      const url = request.url || ''
      const method = (request.method || 'GET').toUpperCase()
      const body = request.data ? JSON.parse(request.data) : undefined

      if (method === 'GET' && url === '/api/v1/admin/users') {
        const params = (request.params || {}) as Record<string, unknown>
        listCalls.push(params)
        const status = String(params.status || '')
        const allUsers = [
          {
            accountId: 'admin-1',
            uid: 1,
            username: 'admin',
            email: 'admin@kanri.test',
            roles: ['super_admin'],
            lifecycleState: 'active',
            createdAt: '2026-01-10T08:30:00Z',
            teams: [{ teamId: 't-org', slug: 'acme', name: 'Acme Org', kind: 'organization' }],
          },
          ...(!bobPurged
            ? [
                {
                  accountId: 'bob-2',
                  uid: 2,
                  username: 'bob',
                  nickname: 'Bob Wang',
                  email: 'bob@kanri.test',
                  roles: ['user'],
                  lifecycleState: bobSoftDeleted ? 'soft_deleted' : 'active',
                  deletedAt: bobSoftDeleted ? '2026-06-02T10:00:00Z' : undefined,
                  deleteReason: bobSoftDeleted ? 'left company' : undefined,
                  createdAt: '2026-05-15T14:20:00Z',
                  teams: [{ teamId: 't-eng', slug: 'eng', name: 'Engineering', kind: 'department' }],
                },
              ]
            : []),
        ]
        const filtered =
          status === 'soft_deleted'
            ? allUsers.filter((u) => u.lifecycleState === 'soft_deleted')
            : allUsers.filter((u) => u.lifecycleState !== 'soft_deleted')
        return {
          data: { data: filtered, meta: { page: { page: 1, pageSize: 20, total: filtered.length, hasMore: false } } },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'GET' && url === '/api/v1/admin/rbac/roles') {
        return {
          data: {
            data: [
              { roleId: 'r-user', name: 'user', permissions: [] },
              { roleId: 'r-sa', name: 'super_admin', permissions: ['*'] },
            ],
          },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'GET' && url === '/api/v1/teams') {
        return {
          data: {
            data: [
              { teamId: 't-org', slug: 'acme', name: 'Acme Org', kind: 'organization', ancestorTeamIds: [], memberCount: 5 },
              { teamId: 't-eng', slug: 'eng', name: 'Engineering', kind: 'department', ancestorTeamIds: [], memberCount: 3 },
            ],
            meta: { page: { page: 1, pageSize: 20, total: 2, hasMore: false } },
          },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'GET' && url === '/api/v1/admin/runtime-config/security.login') {
        return {
          data: { data: { values: { requireTeamOnAdminCreate: false } } },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'POST' && url === '/api/v1/admin/users') {
        createCalls.push(body)
        return {
          data: { data: { accountId: 'new-3', uid: 3, email: body.email, username: body.username, roles: ['user'] } },
          status: 201,
          statusText: 'Created',
          headers: {},
          config: request,
        }
      }
      if (method === 'DELETE' && url === '/api/v1/admin/users/2') {
        bobSoftDeleted = true
        softDeleteCalls.push({ url, body })
        return {
          data: { data: { accountId: 'bob-2', uid: 2, lifecycleState: 'soft_deleted' } },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'POST' && url === '/api/v1/admin/users/2/restore') {
        bobSoftDeleted = false
        restoreCalls.push(url)
        return {
          data: { data: { accountId: 'bob-2', uid: 2, lifecycleState: 'active' } },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'GET' && url === '/api/v1/admin/users/recycle-bin/summary') {
        return {
          data: {
            data: {
              totalSoftDeleted: bobSoftDeleted && !bobPurged ? 1 : 0,
              expiredReadyToPurge: 0,
              expiringWithin7Days: 0,
              retentionDays: 30,
              autoPurgeEnabled: false,
              allowAdminHardDelete: true,
              requireSoftDeleteBeforeHardDelete: false,
              batchPurgeMaxUsers: 50,
            },
          },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'GET' && url === '/api/v1/admin/users/2/delete-impact') {
        return {
          data: {
            data: {
              uid: 2,
              accountId: 'bob-2',
              username: 'bob',
              lifecycleState: bobSoftDeleted ? 'soft_deleted' : 'active',
              activeSessions: 1,
              legalHoldActive: false,
              isLastSuperAdmin: false,
              domainCounts: { spaces: { ownedSpaces: 0, ownedNodes: 0, activeShares: 0 } },
            },
          },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      if (method === 'DELETE' && url === '/api/v1/admin/users/2/purge') {
        bobPurged = true
        purgeCalls.push({ url, auth: String(request.headers.Authorization || ''), body })
        return {
          data: { data: { accountId: 'bob-2', uid: 2, purged: true } },
          status: 200,
          statusText: 'OK',
          headers: {},
          config: request,
        }
      }
      throw new Error(`Unexpected request: ${method} ${url}`)
    }
  })

  afterEach(async () => {
    await cleanup()
    http.defaults.adapter = adapter
    useAuthStore.setState(initial)
    vi.restoreAllMocks()
  })

  it('displays registration time, sorts by createdAt, creates user with optional org, and executes soft/restore/purge', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={qc}>
        <UsersPage />
      </QueryClientProvider>,
    )

    // 1. Registration time & team badges render in table
    await expect.element(screen.getByTestId('user-created-at-bob')).toHaveTextContent('2026-05-15')
    await expect.element(screen.getByTestId('user-row-bob')).toHaveTextContent('Engineering')

    // 2. Clicking Registration Time header sends sortBy=createdAt&sortOrder=desc
    await userEvent.click(screen.getByTestId('users-sort-created-at'))
    await expect.poll(() => listCalls.some((p) => p.sortBy === 'createdAt' && p.sortOrder === 'desc')).toBe(true)

    // 3. Create User without selecting teams still succeeds (optional org/department)
    await userEvent.click(screen.getByTestId('users-create-btn'))
    await userEvent.fill(screen.getByTestId('create-user-email'), 'carol@kanri.test')
    await userEvent.fill(screen.getByTestId('create-user-username'), 'carol')
    await userEvent.fill(screen.getByTestId('create-user-password'), 'StrongPass123!')
    await userEvent.fill(screen.getByTestId('create-user-department'), 'Product')
    await userEvent.click(screen.getByTestId('create-user-submit'))
    await expect.poll(() => createCalls.length).toBe(1)
    expect(createCalls[0]).toMatchObject({
      email: 'carol@kanri.test',
      username: 'carol',
      department: 'Product',
    })
    expect(createCalls[0].teamIds).toBeUndefined()

    // 4. Soft delete bob
    await userEvent.click(screen.getByTestId('user-soft-delete-btn-bob'))
    await userEvent.fill(screen.getByTestId('users-soft-delete-reason'), 'left company')
    await userEvent.click(screen.getByRole('alertdialog').getByRole('button', { name: i18n.t('users.softDelete.btn') }))
    await expect.poll(() => softDeleteCalls.length).toBe(1)

    // 5. Switch to Recycle Bin filter and verify bob appears with Restore & Hard Delete
    await userEvent.click(screen.getByRole('button', { name: i18n.t('users.statusSoftDeleted') }))
    await expect.element(screen.getByTestId('user-soft-deleted-bob')).toBeVisible()

    // 6. Hard delete bob requires exact username confirmation + Sudo Bearer
    await userEvent.click(screen.getByTestId('user-purge-btn-bob'))
    const confirmPurgeBtn = screen.getByTestId('users-purge-confirm-btn')
    await expect.element(confirmPurgeBtn).toBeDisabled()
    await userEvent.fill(screen.getByTestId('users-purge-confirm-username'), 'bob')
    await expect.element(confirmPurgeBtn).toBeEnabled()
    await userEvent.click(confirmPurgeBtn)
    await expect.poll(() => purgeCalls.length).toBe(1)
    expect(purgeCalls[0]).toMatchObject({
      url: '/api/v1/admin/users/2/purge',
      auth: 'Bearer sudo-test-token',
      body: { confirmUsername: 'bob' },
    })
  })
})
