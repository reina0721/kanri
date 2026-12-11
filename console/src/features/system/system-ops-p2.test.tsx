import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { CapacityGcPanel } from '@/features/storage/capacity-gc-panel'
import { ClusterHealthPanel } from './cluster-health-panel'
import { MaintenancePanel } from './maintenance-panel'
import { SecretsPanel } from './secrets-panel'

const mockGetGlobalStorageUsage = vi.fn()
const mockGetStorageUsageHistory = vi.fn()
const mockGetDepartmentStorageUsage = vi.fn()
const mockGetStorageGCStats = vi.fn()
const mockAdminListSpaces = vi.fn()
const mockListJobSchedules = vi.fn()
const mockListAdminJobs = vi.fn()
const mockTriggerJobSchedule = vi.fn()
const mockReconcileStorageUsage = vi.fn()
const mockListMaintenanceTargets = vi.fn()
const mockListMaintenanceReports = vi.fn()
const mockRunMaintenanceAction = vi.fn()
const mockGetClusterHealth = vi.fn()
const mockListClusterNodes = vi.fn()
const mockGetAdminSecretsOverview = vi.fn()
const mockRotateAdminSecretEnvelopes = vi.fn()
const mockListMaintenanceBackups = vi.fn()
const mockCreateMaintenanceBackup = vi.fn()
const mockVerifyMaintenanceRestore = vi.fn()
const mockCancelAdminJob = vi.fn()
const mockRetryAdminJob = vi.fn()

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    getGlobalStorageUsage: () => mockGetGlobalStorageUsage(),
    getStorageUsageHistory: (...args: unknown[]) => mockGetStorageUsageHistory(...args),
    getDepartmentStorageUsage: () => mockGetDepartmentStorageUsage(),
    getStorageGCStats: () => mockGetStorageGCStats(),
    adminListSpaces: (...args: unknown[]) => mockAdminListSpaces(...args),
    listJobSchedules: () => mockListJobSchedules(),
    listAdminJobs: (...args: unknown[]) => mockListAdminJobs(...args),
    triggerJobSchedule: (...args: unknown[]) => mockTriggerJobSchedule(...args),
    reconcileStorageUsage: () => mockReconcileStorageUsage(),
    listMaintenanceTargets: () => mockListMaintenanceTargets(),
    listMaintenanceReports: (...args: unknown[]) => mockListMaintenanceReports(...args),
    runMaintenanceAction: (...args: unknown[]) => mockRunMaintenanceAction(...args),
    getClusterHealth: () => mockGetClusterHealth(),
    listClusterNodes: () => mockListClusterNodes(),
    getAdminSecretsOverview: (...args: unknown[]) => mockGetAdminSecretsOverview(...args),
    rotateAdminSecretEnvelopes: (...args: unknown[]) => mockRotateAdminSecretEnvelopes(...args),
    listMaintenanceBackups: (...args: unknown[]) => mockListMaintenanceBackups(...args),
    createMaintenanceBackup: (...args: unknown[]) => mockCreateMaintenanceBackup(...args),
    verifyMaintenanceRestore: (...args: unknown[]) => mockVerifyMaintenanceRestore(...args),
    cancelAdminJob: (...args: unknown[]) => mockCancelAdminJob(...args),
    retryAdminJob: (...args: unknown[]) => mockRetryAdminJob(...args),
  }
})

function withQueryClient(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
}

describe('P2 Ops Panels (Capacity & GC, Maintenance, Cluster, Secrets)', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({ bearerToken: '', bearerExpiresAt: null, isSuperAdmin: true, permissions: ['*'] })
    mockListMaintenanceBackups.mockResolvedValue({ items: [], total: 0 })
    mockGetStorageUsageHistory.mockResolvedValue([
      {
        date: '2026-12-08',
        totalSpaces: 3,
        logicalUsedBytes: 10 * 1024 * 1024,
        trashUsedBytes: 1024 * 1024,
        historyUsedBytes: 2 * 1024 * 1024,
        uniquePhysicalBytes: 5 * 1024 * 1024,
        blobCount: 42,
        recordedAt: '2026-12-08T00:00:00Z',
      },
    ])
  })

  it('renders Storage Capacity & GC metrics and triggers scheduled jobs & usage reconcile', async () => {
    mockGetGlobalStorageUsage.mockResolvedValue({
      totalSpaces: 3,
      logicalUsedBytes: 10 * 1024 * 1024,
      trashUsedBytes: 1024 * 1024,
      historyUsedBytes: 2 * 1024 * 1024,
      uniquePhysicalBytes: 5 * 1024 * 1024,
      blobCount: 42,
      globalQuotaBytes: 100 * 1024 * 1024,
      warningPercent: 80,
      usagePercent: 5,
      warningTriggered: false,
      deduplicationRatio: 2.6,
    } satisfies AdminAPI.GlobalStorageUsage)
    mockGetDepartmentStorageUsage.mockResolvedValue([])
    mockGetStorageGCStats.mockResolvedValue({
      readyBlobCount: 40,
      readyBytes: 5 * 1024 * 1024,
      pendingGcCount: 7,
      pendingGcBytes: 512 * 1024,
      gcGraceHours: 24,
      gcSweepIntervalHours: 6,
    } satisfies AdminAPI.StorageGCStats)
    mockAdminListSpaces.mockResolvedValue([])
    mockListJobSchedules.mockResolvedValue([
      {
        scheduleId: 'blobs.gc-sweep',
        queue: 'storage',
        kind: 'blobs.gc_sweep',
        intervalMs: 6 * 3600 * 1000,
        nextRunAt: '2026-12-09T00:00:00Z',
        updatedAt: '2026-12-08T00:00:00Z',
      },
    ])
    mockListAdminJobs.mockResolvedValue({
      items: [
        {
          id: 'job-1',
          queue: 'storage',
          kind: 'blobs.gc_sweep',
          state: 'succeeded',
          attempts: 1,
          maxAttempts: 3,
          progressPct: 100,
          result: { deleted: 5, reclaimedBytes: 2048 },
          runAt: '2026-12-08T00:00:00Z',
          createdAt: '2026-12-08T00:00:00Z',
          updatedAt: '2026-12-08T00:00:01Z',
          finishedAt: '2026-12-08T00:00:01Z',
        },
      ],
    })
    mockTriggerJobSchedule.mockResolvedValue({
      scheduleId: 'blobs.gc-sweep',
      jobId: 'job-2',
      queued: true,
    })
    mockReconcileStorageUsage.mockResolvedValue({ reconciledSpaces: 3 })

    const screen = await withQueryClient(<CapacityGcPanel />)
    await expect.element(screen.getByTestId('capacity-gc-pending')).toHaveTextContent('7')
    await expect.element(screen.getByTestId('capacity-physical-bytes')).toHaveTextContent('5.0 MB')

    await userEvent.click(screen.getByTestId('storage-reconcile-btn'))
    expect(mockReconcileStorageUsage).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('alertdialog').getByRole('button', { name: 'Reconcile Usage' }),
    )
    expect(mockReconcileStorageUsage).toHaveBeenCalledTimes(1)

    await userEvent.click(screen.getByTestId('trigger-schedule-blobs.gc-sweep'))
    expect(mockTriggerJobSchedule).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('alertdialog').getByRole('button', { name: 'Run Now' }),
    )
    expect(mockTriggerJobSchedule).toHaveBeenCalledWith('blobs.gc-sweep')
  })

  it('gates Data Maintenance Apply behind Sudo Mode while running Inspect & Plan directly', async () => {
    mockListMaintenanceTargets.mockResolvedValue({
      inspections: [{ id: 'spaces.integrity', version: 1 }],
      repairs: [{ id: 'spaces.repair-tree', version: 1 }],
      retentions: [{ id: 'audit.retention', version: 1 }],
      checkpoints: [],
    } satisfies AdminAPI.MaintenanceTargetsCatalog)
    mockListMaintenanceReports.mockResolvedValue({
      items: [
        {
          reportId: 'rep-cli-1',
          mode: 'inspect',
          source: 'cli',
          durationMs: 42,
          createdAt: '2026-12-08T12:00:00Z',
        },
      ],
    })
    mockRunMaintenanceAction.mockResolvedValue({
      reportId: 'rep-console-1',
      mode: 'plan',
      source: 'console',
      durationMs: 18,
      repairs: [
        {
          id: 'spaces.repair-tree',
          version: 1,
          state: 'planned',
          checked: 100,
          pending: 2,
          changed: 0,
          invalid: 0,
        },
      ],
      createdAt: '2026-12-08T13:00:00Z',
    } satisfies AdminAPI.MaintenanceReportRecord)

    const screen = await withQueryClient(<MaintenancePanel />)
    await expect.element(screen.getByTestId('system-maintenance-panel')).toBeVisible()

    // Apply button is disabled when Sudo Mode bearer token is locked
    await expect.element(screen.getByTestId('maintenance-run-apply')).toBeDisabled()

    // Plan runs directly without Sudo Mode
    await userEvent.click(screen.getByTestId('maintenance-run-plan'))
    expect(mockRunMaintenanceAction).toHaveBeenCalledWith('plan', { repair: undefined }, undefined)
    await expect
      .element(screen.getByTestId('maintenance-latest-report'))
      .toHaveTextContent('pending=2')
  })

  it('displays Cluster probes/nodes and Secrets local-mode graceful fallback', async () => {
    mockGetClusterHealth.mockResolvedValue({
      live: true,
      ready: true,
      checkedAt: '2026-12-08T13:00:00Z',
      probes: [{ id: 'datastore.data', owner: 'system.storage', ok: true, latencyMs: 3 }],
    } satisfies AdminAPI.ClusterHealthOverview)
    mockListClusterNodes.mockResolvedValue({
      onlineCount: 1,
      staleCount: 0,
      offlineCount: 0,
      totalCount: 1,
      staleThresholdSeconds: 45,
      heartbeatIntervalSeconds: 15,
      nodes: [
        {
          nodeId: 'server-1',
          role: 'server',
          hostname: 'kanri-node-01',
          pid: 4242,
          goVersion: 'go1.26',
          os: 'linux',
          arch: 'amd64',
          status: 'online',
          startedAt: '2026-12-08T10:00:00Z',
          lastHeartbeatAt: '2026-12-08T13:00:00Z',
        },
      ],
    } satisfies AdminAPI.ClusterNodesOverview)

    const clusterScreen = await withQueryClient(<ClusterHealthPanel />)
    await expect.element(clusterScreen.getByTestId('system-cluster-panel')).toHaveTextContent('kanri-node-01')
    await expect.element(clusterScreen.getByTestId('system-cluster-panel')).toHaveTextContent('3 ms')

    // Secrets local mode fallback when elevated bearer is unlocked
    useAuthStore.setState({ bearerToken: 'elevated-test-token', bearerExpiresAt: null })
    mockGetAdminSecretsOverview.mockResolvedValue({
      configured: false,
      provider: 'local',
      resources: [],
      localSigningSecret: { configured: true, source: 'STORAGE_SIGNING_SECRET' },
    } satisfies AdminAPI.AdminSecretsOverview)

    const secretsScreen = await withQueryClient(<SecretsPanel />)
    await expect.element(secretsScreen.getByTestId('secrets-local-mode-notice')).toBeVisible()
  })

  it('creates and verifies coordinated backups and cancels/retries background jobs', async () => {
    useAuthStore.setState({ bearerToken: 'elevated-test-token', bearerExpiresAt: null })
    mockListMaintenanceTargets.mockResolvedValue({
      inspections: [],
      repairs: [],
      retentions: [],
      checkpoints: [],
    })
    mockListMaintenanceReports.mockResolvedValue({ items: [] })
    mockListMaintenanceBackups.mockResolvedValue({
      items: [
        {
          backupId: 'bk-1',
          status: 'completed',
          targetBlobStoreId: 'local-blobs',
          includeBlobs: false,
          artifacts: [],
          manifestKey: 'backups/bk-1/manifest.json',
          manifestSha256: 'abc',
          totalBytes: 4096,
          createdAt: '2026-12-08T12:00:00Z',
        },
      ],
      total: 1,
    })
    mockCreateMaintenanceBackup.mockResolvedValue({
      backupId: 'bk-2',
      status: 'completed',
      targetBlobStoreId: 'local-blobs',
      includeBlobs: false,
      artifacts: [],
      manifestKey: 'backups/bk-2/manifest.json',
      manifestSha256: 'def',
      totalBytes: 2048,
      createdAt: '2026-12-08T13:00:00Z',
    })
    mockVerifyMaintenanceRestore.mockResolvedValue({
      backupId: 'bk-1',
      valid: true,
      verifiedArtifacts: 2,
      checkedAt: '2026-12-08T13:05:00Z',
    })

    const mScreen = await withQueryClient(<MaintenancePanel />)
    await userEvent.click(mScreen.getByTestId('maintenance-create-backup-btn'))
    expect(mockCreateMaintenanceBackup).toHaveBeenCalledWith('elevated-test-token', {
      targetBlobStoreId: undefined,
      includeBlobs: false,
    })
    await userEvent.click(mScreen.getByTestId('maintenance-verify-backup-bk-1'))
    expect(mockVerifyMaintenanceRestore).toHaveBeenCalledWith('elevated-test-token', 'bk-1')
    await expect.element(mScreen.getByTestId('maintenance-backup-verify-result')).toBeVisible()

    // Job Cancel & Retry
    mockGetGlobalStorageUsage.mockResolvedValue({
      totalSpaces: 1,
      logicalUsedBytes: 0,
      trashUsedBytes: 0,
      historyUsedBytes: 0,
      uniquePhysicalBytes: 0,
      blobCount: 0,
      globalQuotaBytes: 0,
      warningPercent: 80,
      usagePercent: 0,
      warningTriggered: false,
      deduplicationRatio: 1,
    })
    mockGetDepartmentStorageUsage.mockResolvedValue([])
    mockGetStorageGCStats.mockResolvedValue({
      readyBlobCount: 0,
      readyBytes: 0,
      pendingGcCount: 0,
      pendingGcBytes: 0,
      gcGraceHours: 24,
      gcSweepIntervalHours: 6,
    })
    mockAdminListSpaces.mockResolvedValue([])
    mockListJobSchedules.mockResolvedValue([])
    mockListAdminJobs.mockResolvedValue({
      items: [
        {
          id: 'job-run',
          queue: 'heavy',
          kind: 'blobs.inventory-scan',
          state: 'running',
          attempts: 1,
          maxAttempts: 3,
          progressPct: 40,
          runAt: '2026-12-08T00:00:00Z',
          createdAt: '2026-12-08T00:00:00Z',
          updatedAt: '2026-12-08T00:00:00Z',
        },
        {
          id: 'job-fail',
          queue: 'heavy',
          kind: 'blobs.inventory-scan',
          state: 'failed',
          attempts: 3,
          maxAttempts: 3,
          progressPct: 10,
          lastError: 'timeout',
          runAt: '2026-12-08T00:00:00Z',
          createdAt: '2026-12-08T00:00:00Z',
          updatedAt: '2026-12-08T00:00:00Z',
        },
      ],
    })
    mockCancelAdminJob.mockResolvedValue({ id: 'job-run', state: 'canceled' })
    mockRetryAdminJob.mockResolvedValue({ id: 'job-fail', state: 'pending' })

    const capScreen = await withQueryClient(<CapacityGcPanel />)
    await expect.element(capScreen.getByTestId('storage-capacity-history-card')).toBeVisible()
    await userEvent.click(capScreen.getByTestId('job-cancel-job-run'))
    expect(mockCancelAdminJob).not.toHaveBeenCalled()
    await userEvent.click(
      capScreen.getByRole('alertdialog').getByRole('button', { name: 'Cancel' }).last(),
    )
    expect(mockCancelAdminJob).toHaveBeenCalledWith('job-run')
    await userEvent.click(capScreen.getByTestId('job-retry-job-fail'))
    expect(mockRetryAdminJob).toHaveBeenCalledWith('job-fail', true)
  })

  it('displays keyring encryption status and executes envelope rotation with per-domain summary', async () => {
    useAuthStore.setState({
      bearerToken: 'elevated-rotate-token',
      bearerExpiresAt: null,
      isSuperAdmin: true,
      permissions: ['*'],
    })
    mockGetAdminSecretsOverview.mockResolvedValue({
      configured: false,
      provider: 'local',
      resources: [],
      localSigningSecret: { configured: true, source: 'STORAGE_SIGNING_SECRET' },
      encryption: {
        enabled: true,
        activeKeyId: 'kek-2026-q4',
        keyCount: 2,
        source: 'env:KANRI_ENVELOPE_KEYRING',
        rotators: ['accounts.totp', 'auditquery.siem'],
      },
    } satisfies AdminAPI.AdminSecretsOverview)
    mockRotateAdminSecretEnvelopes.mockResolvedValue({
      activeKeyId: 'kek-2026-q4',
      totalScanned: 15,
      totalRotated: 11,
      totalFailed: 0,
      results: [
        { target: 'accounts.totp', scanned: 10, rotated: 8, failed: 0 },
        { target: 'auditquery.siem', scanned: 5, rotated: 3, failed: 0 },
      ],
    } satisfies AdminAPI.RotateEnvelopesResult)

    const screen = await withQueryClient(<SecretsPanel />)
    await expect.element(screen.getByTestId('secrets-encryption-card')).toBeVisible()
    await expect.element(screen.getByTestId('secrets-active-key-id')).toHaveTextContent('kek-2026-q4')

    await userEvent.click(screen.getByTestId('secrets-rotate-envelopes-btn'))
    await userEvent.click(screen.getByRole('button', { name: 'Rotate Encryption Envelopes' }).last())

    expect(mockRotateAdminSecretEnvelopes).toHaveBeenCalledWith('elevated-rotate-token')
    await expect.element(screen.getByTestId('secrets-rotation-result')).toHaveTextContent('accounts.totp')
    await expect.element(screen.getByTestId('secrets-rotation-result')).toHaveTextContent('11 rotated')
  })
})
