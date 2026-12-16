import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { UsersPage } from './index'

const initialAuth = useAuthStore.getInitialState()

const mockListAdminUsers = vi.fn()
const mockListRbacRoles = vi.fn()
const mockListTeamsPaged = vi.fn()
const mockGetRuntimeConfigNamespace = vi.fn()
const mockAdminCreateUser = vi.fn()
const mockSetUserRestriction = vi.fn()
const mockAdminLogoutAllUserSessions = vi.fn()
const mockAdminRemoveAllUserTeams = vi.fn()
const mockAdminListSyncClients = vi.fn()
const mockAdminRevokeSyncClient = vi.fn()
const mockAdminRemoteWipeSyncClient = vi.fn()
const mockAdminRevokeAllUserTokens = vi.fn()
const mockRevokeAllUserDirectACL = vi.fn()
const mockGetUserDeleteImpact = vi.fn()
const mockGetBulkDeleteImpact = vi.fn()
const mockGetRecycleBinSummary = vi.fn()
const mockBulkRestoreUsers = vi.fn()
const mockBulkPurgeUsers = vi.fn()
const mockBulkMutateUsersTeams = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminUsers: (...args: unknown[]) => mockListAdminUsers(...args),
    listRbacRoles: () => mockListRbacRoles(),
    listTeamsPaged: (...args: unknown[]) => mockListTeamsPaged(...args),
    getRuntimeConfigNamespace: (...args: unknown[]) => mockGetRuntimeConfigNamespace(...args),
    adminCreateUser: (...args: unknown[]) => mockAdminCreateUser(...args),
    setUserRestriction: (...args: unknown[]) => mockSetUserRestriction(...args),
    adminLogoutAllUserSessions: (...args: unknown[]) => mockAdminLogoutAllUserSessions(...args),
    adminRemoveAllUserTeams: (...args: unknown[]) => mockAdminRemoveAllUserTeams(...args),
    adminListSyncClients: (...args: unknown[]) => mockAdminListSyncClients(...args),
    adminRevokeSyncClient: (...args: unknown[]) => mockAdminRevokeSyncClient(...args),
    adminRemoteWipeSyncClient: (...args: unknown[]) => mockAdminRemoteWipeSyncClient(...args),
    adminRevokeAllUserTokens: (...args: unknown[]) => mockAdminRevokeAllUserTokens(...args),
    revokeAllUserDirectACL: (...args: unknown[]) => mockRevokeAllUserDirectACL(...args),
    getUserDeleteImpact: (...args: unknown[]) => mockGetUserDeleteImpact(...args),
    getBulkDeleteImpact: (...args: unknown[]) => mockGetBulkDeleteImpact(...args),
    getRecycleBinSummary: (...args: unknown[]) => mockGetRecycleBinSummary(...args),
    bulkRestoreUsers: (...args: unknown[]) => mockBulkRestoreUsers(...args),
    bulkPurgeUsers: (...args: unknown[]) => mockBulkPurgeUsers(...args),
    bulkMutateUsersTeams: (...args: unknown[]) => mockBulkMutateUsersTeams(...args),
  }
})

function renderUsersPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <UsersPage />
    </QueryClientProvider>,
  )
}

describe('UsersPage P0-2 Governance', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      ...initialAuth,
      initialized: true,
      isSuperAdmin: true,
      bearerToken: 'sudo-gov-token',
      profile: { accountId: 'admin-1', uid: 1, username: 'admin' },
    })
    mockGetUserDeleteImpact.mockResolvedValue({
      uid: 1002,
      accountId: 'acc-alice',
      username: 'alice',
      lifecycleState: 'active',
      activeSessions: 1,
      legalHoldActive: false,
      isLastSuperAdmin: false,
      domainCounts: { spaces: { ownedSpaces: 0, ownedNodes: 0, activeShares: 0 } },
    })
    mockGetBulkDeleteImpact.mockResolvedValue({
      totalAccounts: 1,
      legalHoldCount: 0,
      lastSuperAdminCount: 0,
      memorializedCount: 0,
      activeSessions: 0,
      ownedSpaces: 1,
      ownedNodes: 3,
      activeShares: 2,
      teamMemberships: 1,
      activePats: 0,
      syncClients: 0,
      activeLocks: 0,
    })
    mockGetRecycleBinSummary.mockResolvedValue({
      totalSoftDeleted: 1,
      expiredReadyToPurge: 1,
      expiringWithin7Days: 0,
      retentionDays: 30,
      autoPurgeEnabled: false,
      allowAdminHardDelete: true,
      requireSoftDeleteBeforeHardDelete: false,
      batchPurgeMaxUsers: 50,
    })
    mockListAdminUsers.mockResolvedValue({
      items: [
        {
          accountId: 'acc-alice',
          uid: 1002,
          email: 'alice@kanri.local',
          username: 'alice',
          nickname: 'Alice Zhang',
          roles: ['user'],
          restrictionState: 'none',
        } satisfies AdminAPI.UserProfile,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockListRbacRoles.mockResolvedValue([])
    mockListTeamsPaged.mockResolvedValue({
      items: [
        { teamId: 'team-bus1', slug: 'bus1', name: '1部', kind: 'department' },
      ],
      page: { page: 1, pageSize: 100, total: 1, hasMore: false },
    })
    mockGetRuntimeConfigNamespace.mockResolvedValue({
      namespace: 'security.login',
      version: 1,
      values: { adminBatchImportMaxRows: 2, adminPasswordResetRevokeSessions: true },
      defaults: {},
      schema: { namespace: 'security.login', owner: 'domains.accounts', fields: [] },
    })
  })

  it('parses RFC-4180 CSV via PapaParse, enforces dynamic max row cap, and imports valid rows', async () => {
    mockAdminCreateUser.mockResolvedValue({
      accountId: 'acc-new',
      uid: 1003,
      email: 'bob@kanri.local',
      username: 'bob',
      roles: ['user'],
    })

    const screen = await renderUsersPage()
    await expect.element(screen.getByTestId('user-row-alice')).toBeVisible()

    await userEvent.click(screen.getByTestId('users-csv-import-btn'))
    await expect.element(screen.getByTestId('csv-import-dialog')).toBeVisible()

    const textarea = screen.getByTestId('csv-import-textarea')
    // Paste 3 rows (exceeds dynamic cap of 2) -> start button disabled
    await userEvent.fill(
      textarea,
      [
        'email,username,password,nickname,roles',
        'u1@kanri.local,user1,Pass1234!,User One,',
        'u2@kanri.local,user2,Pass1234!,User Two,',
        'u3@kanri.local,user3,Pass1234!,User Three,',
      ].join('\n'),
    )
    await expect.element(screen.getByTestId('csv-import-start-btn')).toBeDisabled()

    // Now paste 1 valid + 1 invalid row (within limit 2) -> start button enabled for 1 valid row
    await userEvent.clear(textarea)
    await userEvent.fill(
      textarea,
      [
        'email,username,password,nickname,roles,teams,department,jobTitle',
        'bob@kanri.local,bob,StrongPass123!,Bob Li,security_auditor,bus1,一部,部长',
        'bad-email,x,short,Bad,,,,',
      ].join('\n'),
    )
    await expect.element(screen.getByTestId('csv-import-start-btn')).toBeEnabled()
    await userEvent.click(screen.getByTestId('csv-import-start-btn'))

    expect(mockAdminCreateUser).toHaveBeenCalledTimes(1)
    expect(mockAdminCreateUser).toHaveBeenCalledWith({
      email: 'bob@kanri.local',
      username: 'bob',
      password: 'StrongPass123!',
      nickname: 'Bob Li',
      roles: ['security_auditor'],
      teamIds: ['team-bus1'],
      department: '一部',
      jobTitle: '部长',
    })
  })

  it('executes the 5-step guided offboarding wizard including optional remote wipe', async () => {
    mockSetUserRestriction.mockResolvedValue({})
    mockAdminLogoutAllUserSessions.mockResolvedValue({ uid: 1002, revokedAll: true })
    mockAdminRemoveAllUserTeams.mockResolvedValue({ accountId: 'acc-alice', removedCount: 2 })
    mockAdminListSyncClients.mockResolvedValue({
      items: [
        {
          clientId: 'cli-1',
          accountId: 'acc-alice',
          deviceName: 'Alice-Laptop',
          platform: 'windows',
          appVersion: '1.0.0',
          spaceIds: [],
          lastSeenAt: Date.now(),
          createdAt: Date.now(),
        },
      ],
    })
    mockAdminRevokeSyncClient.mockResolvedValue({ revoked: true, clientId: 'cli-1' })
    mockAdminRemoteWipeSyncClient.mockResolvedValue({ wiped: true, clientId: 'cli-1' })
    mockAdminRevokeAllUserTokens.mockResolvedValue({ accountId: 'acc-alice', revokedCount: 3 })
    mockRevokeAllUserDirectACL.mockResolvedValue({ accountId: 'acc-alice', revokedCount: 4 })

    const screen = await renderUsersPage()
    await expect.element(screen.getByTestId('user-row-alice')).toBeVisible()

    await userEvent.click(screen.getByTestId('user-offboard-btn-alice'))
    await expect.element(screen.getByTestId('offboard-dialog')).toBeVisible()

    // Toggle Remote Wipe ON
    await userEvent.click(screen.getByTestId('offboard-wipe-switch'))
    await userEvent.click(screen.getByTestId('offboard-execute-btn'))

    await expect.element(screen.getByTestId('offboard-step-acl')).toHaveTextContent('4 direct ACL')
    expect(mockSetUserRestriction).toHaveBeenCalledWith(1002, {
      state: 'banned',
      reason: 'Employee offboarding',
    })
    expect(mockAdminLogoutAllUserSessions).toHaveBeenCalledWith(1002)
    expect(mockAdminRemoveAllUserTeams).toHaveBeenCalledWith('acc-alice')
    expect(mockAdminRevokeSyncClient).toHaveBeenCalledWith('cli-1')
    expect(mockAdminRemoteWipeSyncClient).toHaveBeenCalledWith('cli-1')
    expect(mockAdminRevokeAllUserTokens).toHaveBeenCalledWith('acc-alice')
    expect(mockRevokeAllUserDirectACL).toHaveBeenCalledWith('acc-alice')
  })

  it('supports Recycle Bin summary, bulk restore, and Sudo bulk purge with PURGE N confirmation', async () => {
    mockListAdminUsers.mockImplementation(async (params?: { status?: string }) => {
      if (params?.status === 'soft_deleted') {
        return {
          items: [
            {
              accountId: 'acc-del-1',
              uid: 2001,
              email: 'del1@kanri.local',
              username: 'del1',
              nickname: 'Deleted One',
              roles: ['user'],
              lifecycleState: 'soft_deleted',
              deletedAt: '2026-01-01T00:00:00Z',
              scheduledPurgeAt: '2026-01-31T00:00:00Z',
            } satisfies AdminAPI.UserProfile,
          ],
          page: { page: 1, pageSize: 20, total: 1, hasMore: false },
        }
      }
      return {
        items: [],
        page: { page: 1, pageSize: 20, total: 0, hasMore: false },
      }
    })
    mockBulkRestoreUsers.mockResolvedValue({ succeededUids: [2001], failed: [] })
    mockBulkPurgeUsers.mockResolvedValue({
      succeededUids: [],
      failed: [{ uid: 2001, code: 'accounts.legal_hold_active', message: 'Under legal hold' }],
    })

    const screen = await renderUsersPage()
    await userEvent.click(screen.getByRole('button', { name: i18n.t('users.statusSoftDeleted') }))
    await expect.element(screen.getByTestId('recycle-bin-banner')).toBeVisible()
    await expect.element(screen.getByTestId('user-row-del1')).toBeVisible()

    // Select deleted user -> Recycle Bin bulk bar shows Bulk Restore & Bulk Purge
    await userEvent.click(screen.getByTestId('user-select-del1'))
    await expect.element(screen.getByTestId('users-bulk-restore-btn')).toBeVisible()
    await expect.element(screen.getByTestId('users-bulk-purge-btn')).toBeVisible()

    // Trigger Bulk Purge -> requires PURGE 1 phrase, shows impact card, surfaces partial failure dialog
    await userEvent.click(screen.getByTestId('users-bulk-purge-btn'))
    await expect.element(screen.getByTestId('users-bulk-purge-dialog')).toBeVisible()
    await expect.element(screen.getByTestId('delete-impact-card')).toBeVisible()
    await expect.element(screen.getByTestId('users-bulk-purge-confirm')).toBeDisabled()

    await userEvent.fill(screen.getByTestId('users-bulk-purge-phrase'), 'PURGE 1')
    await expect.element(screen.getByTestId('users-bulk-purge-confirm')).toBeEnabled()
    await userEvent.click(screen.getByTestId('users-bulk-purge-confirm'))

    expect(mockBulkPurgeUsers).toHaveBeenCalledWith('sudo-gov-token', {
      uids: [2001],
      confirmPhrase: 'PURGE 1',
      reason: undefined,
    })
    await expect.element(screen.getByTestId('bulk-op-result-dialog')).toBeVisible()
    await expect.element(screen.getByTestId('bulk-result-select-failed-btn')).toBeVisible()
  })
})
