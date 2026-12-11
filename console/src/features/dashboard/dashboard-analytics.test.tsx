import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { Dashboard } from './index'

const mockGetDashboardSummary = vi.fn()
const mockGetStorageUsageHistory = vi.fn()
const mockGetActivityAnalytics = vi.fn()
const mockGetSecurityPosture = vi.fn()
const mockGetTopSpaceAnalytics = vi.fn()
const mockGetApprovalSummary = vi.fn()
const mockListOrgActiveSessions = vi.fn()
const mockRevokeOrgSession = vi.fn()
const mockBulkRevokeOrgSessions = vi.fn()

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a>,
}))
vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    getDashboardSummary: () => mockGetDashboardSummary(),
    getStorageUsageHistory: (...args: unknown[]) => mockGetStorageUsageHistory(...args),
    getActivityAnalytics: (...args: unknown[]) => mockGetActivityAnalytics(...args),
    getSecurityPosture: (...args: unknown[]) => mockGetSecurityPosture(...args),
    getTopSpaceAnalytics: (...args: unknown[]) => mockGetTopSpaceAnalytics(...args),
    getApprovalSummary: () => mockGetApprovalSummary(),
    listOrgActiveSessions: (...args: unknown[]) => mockListOrgActiveSessions(...args),
    revokeOrgSession: (...args: unknown[]) => mockRevokeOrgSession(...args),
    bulkRevokeOrgSessions: (...args: unknown[]) => mockBulkRevokeOrgSessions(...args),
  }
})

function renderDashboard() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <Dashboard />
    </QueryClientProvider>,
  )
}

describe('Dashboard Analytics, Security Posture & Active Sessions', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
      bearerToken: 'elevated-session-token',
      bearerExpiresAt: null,
    })

    mockGetDashboardSummary.mockResolvedValue({
      usersCount: 42,
      teamsCount: 6,
      spacesCount: 12,
      syncClientsCount: 18,
      publicSharesCount: 5,
      mfaCoveragePercent: 85.7,
      activeSessionsCount: 29,
      lockedAccountsCount: 2,
      health: { live: true, ready: true, checkedAt: '2026-12-11T10:00:00Z' },
    } satisfies AdminAPI.DashboardSummary)

    mockGetStorageUsageHistory.mockResolvedValue([
      {
        date: '2026-12-10',
        totalSpaces: 12,
        logicalUsedBytes: 20 * 1024 * 1024,
        trashUsedBytes: 0,
        historyUsedBytes: 0,
        uniquePhysicalBytes: 10 * 1024 * 1024,
        blobCount: 120,
        recordedAt: '2026-12-10T00:00:00Z',
      },
    ])

    mockGetActivityAnalytics.mockResolvedValue({
      days: 30,
      todayDau: 18,
      wau7d: 31,
      mau30d: 40,
      totalAccounts: 42,
      activeSessionsCount: 29,
      series: [{ date: '2026-12-10', dau: 18, mauRolling30d: 40 }],
    } satisfies AdminAPI.ActivityAnalytics)

    mockGetSecurityPosture.mockResolvedValue({
      days: 30,
      totalAccounts: 42,
      mfaEnabledCount: 36,
      mfaTotpCount: 28,
      mfaEmailCount: 8,
      mfaCoveragePercent: 85.7,
      currentlyLockedCount: 2,
      activeSessionsCount: 29,
      dailyMetrics: [
        { date: '2026-12-10', loginSuccesses: 50, loginFailures: 4, lockoutsTriggered: 1 },
      ],
    } satisfies AdminAPI.SecurityPosture)

    mockGetTopSpaceAnalytics.mockResolvedValue({
      days: 30,
      spaces: [
        {
          spaceId: 'sp-eng',
          spaceName: 'Engineering Wiki',
          views: 300,
          downloads: 45,
          edits: 22,
          totalHits: 367,
        },
      ],
      nodes: [
        {
          spaceId: 'sp-eng',
          spaceName: 'Engineering Wiki',
          nodeId: 'nd-1',
          nodeName: 'Architecture.md',
          views: 150,
          downloads: 20,
          edits: 8,
          totalHits: 178,
        },
      ],
    } satisfies AdminAPI.TopSpaceAnalytics)

    mockGetApprovalSummary.mockResolvedValue({
      pendingCount: 7,
      approvedCount: 40,
      rejectedCount: 3,
      withdrawnCount: 1,
      expiredCount: 0,
      escalatedPendingCount: 2,
      overduePendingCount: 1,
      avgTurnaroundMs: 7_200_000,
    } satisfies AdminAPI.ApprovalSummary)

    mockListOrgActiveSessions.mockResolvedValue({
      items: [
        {
          sessionId: 'sess-self',
          accountId: 'acc-admin',
          uid: 1,
          email: 'admin@kanri.local',
          userAgent: 'Chrome/130',
          maskedIp: '10.0.0.x',
          geoCountry: 'US',
          trusted: true,
          createdAt: '2026-12-11T08:00:00Z',
          lastSeenAt: '2026-12-11T09:55:00Z',
          expiresAt: '2026-12-18T08:00:00Z',
          current: true,
        },
        {
          sessionId: 'sess-bob',
          accountId: 'acc-bob',
          uid: 1002,
          email: 'bob@kanri.local',
          userAgent: 'Firefox/132',
          maskedIp: '198.51.100.x',
          geoCountry: 'JP',
          geoCity: 'Tokyo',
          trusted: false,
          createdAt: '2026-12-10T08:00:00Z',
          lastSeenAt: '2026-12-11T09:00:00Z',
          expiresAt: '2026-12-17T08:00:00Z',
          current: false,
        },
      ],
      page: { page: 1, pageSize: 20, total: 2, hasMore: false },
    })
  })

  it('renders enriched KPIs, analytics charts, top spaces/docs, and governs active sessions', async () => {
    mockRevokeOrgSession.mockResolvedValue({
      sessionId: 'sess-bob',
      accountId: 'acc-bob',
      revoked: true,
    })

    const screen = await renderDashboard()

    await expect.element(screen.getByTestId('kpi-public-shares')).toHaveTextContent('5')
    await expect.element(screen.getByTestId('kpi-mfa-coverage')).toHaveTextContent('85.7%')
    await expect.element(screen.getByTestId('kpi-active-sessions')).toHaveTextContent('29')
    await expect.element(screen.getByTestId('kpi-locked-accounts')).toHaveTextContent('2')
    await expect.element(screen.getByTestId('kpi-approvals-pending')).toHaveTextContent('7')
    await expect.element(screen.getByTestId('dashboard-mfa-compliance-badge')).toHaveTextContent('MFA 86%')
    await expect.element(screen.getByTestId('dashboard-top-analytics-card')).toHaveTextContent('Engineering Wiki')

    // Switch to Top Documents tab
    await userEvent.click(screen.getByTestId('top-tab-docs'))
    await expect.element(screen.getByTestId('dashboard-top-analytics-card')).toHaveTextContent('Architecture.md')

    // Open Active Sessions Governance sheet
    await userEvent.click(screen.getByTestId('dashboard-open-sessions-btn'))
    await expect.element(screen.getByTestId('active-sessions-sheet')).toBeVisible()

    // Caller's current session revoke button is disabled; Bob's is enabled
    await expect.element(screen.getByTestId('org-session-revoke-sess-self')).toBeDisabled()
    await expect.element(screen.getByTestId('org-session-revoke-sess-bob')).toBeEnabled()

    // Revoke Bob's session
    await userEvent.click(screen.getByTestId('org-session-revoke-sess-bob'))
    await userEvent.click(screen.getByRole('button', { name: 'Revoke' }).last())
    expect(mockRevokeOrgSession).toHaveBeenCalledWith('elevated-session-token', 'sess-bob')
  })
})
