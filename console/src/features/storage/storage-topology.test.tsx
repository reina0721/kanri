import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type {
  BindingApplyResult,
  BindingPreviewResult,
  RedactedStoreSpec,
  StorageProbeResult,
  StoreSpec,
  TopologySnapshot,
} from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { TooltipProvider } from '@/components/ui/tooltip'
import { StorageTopologyPage } from './index'

const mockGetTopology = vi.fn<() => Promise<TopologySnapshot>>()
const mockProbeStore = vi.fn<
  (bearerToken: string, body: { storeId?: string; spec: StoreSpec }) => Promise<StorageProbeResult>
>()
const mockUpsertStore = vi.fn<
  (bearerToken: string, storeId: string, body: { spec: StoreSpec }) => Promise<RedactedStoreSpec>
>()
const mockPreviewBindings = vi.fn<
  (
    bearerToken: string,
    body: {
      roles: TopologySnapshot['roles']
      bindings: Record<string, { datastore?: string; cache?: string; blob?: string; pubsub?: string }>
    },
  ) => Promise<BindingPreviewResult>
>()
const mockApplyBindings = vi.fn<
  (
    bearerToken: string,
    body: {
      roles: TopologySnapshot['roles']
      bindings: Record<string, { datastore?: string; cache?: string; blob?: string; pubsub?: string }>
    },
  ) => Promise<BindingApplyResult>
>()
const mockGetStoreTelemetry = vi.fn()
const mockTriggerInventoryScan = vi.fn()
const mockListMobilityJobs = vi.fn()
const mockPreviewMobility = vi.fn()
const mockCreateMobilityJob = vi.fn()
const mockUpsertDatastoreGroup = vi.fn()
const mockDeleteDatastoreGroup = vi.fn()
const mockPromoteDatastoreStandby = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    getAdminStorageTopology: () => mockGetTopology(),
    probeAdminStorageStore: (
      bearerToken: string,
      body: Parameters<typeof actual.probeAdminStorageStore>[1],
    ) => mockProbeStore(bearerToken, body),
    upsertAdminStorageStore: (
      bearerToken: string,
      storeId: string,
      body: Parameters<typeof actual.upsertAdminStorageStore>[2],
    ) => mockUpsertStore(bearerToken, storeId, body),
    previewAdminStorageBindings: (
      bearerToken: string,
      body: Parameters<typeof actual.previewAdminStorageBindings>[1],
    ) => mockPreviewBindings(bearerToken, body),
    applyAdminStorageBindings: (
      bearerToken: string,
      body: Parameters<typeof actual.applyAdminStorageBindings>[1],
    ) => mockApplyBindings(bearerToken, body),
    getAdminStorageStoreTelemetry: (...args: unknown[]) => mockGetStoreTelemetry(...args),
    triggerAdminStorageInventoryScan: (...args: unknown[]) => mockTriggerInventoryScan(...args),
    listAdminStorageMobilityJobs: (...args: unknown[]) => mockListMobilityJobs(...args),
    previewAdminStorageMobility: (...args: unknown[]) => mockPreviewMobility(...args),
    createAdminStorageMobilityJob: (...args: unknown[]) => mockCreateMobilityJob(...args),
    upsertDatastoreGroup: (...args: unknown[]) => mockUpsertDatastoreGroup(...args),
    deleteDatastoreGroup: (...args: unknown[]) => mockDeleteDatastoreGroup(...args),
    promoteDatastoreStandby: (...args: unknown[]) => mockPromoteDatastoreStandby(...args),
  }
})

function buildMockSnapshot(): TopologySnapshot {
  return {
    version: 2,
    configuredAt: '2026-12-07T20:00:00Z',
    configPath: '/var/lib/kanri/topology.json',
    localKeys: ['stores.sqlite-config', 'roles.config', 'bindings.domains.audit'],
    envOverrides: ['KANRI_TOPOLOGY_LOCAL_KEYS'],
    roles: {
      config: 'sqlite-config',
      data: 'sqlite-data',
      audit: 'sqlite-audit',
      jobs: 'sqlite-data',
      cache: 'mem-cache',
      blob: 'local-blobs',
      pubsub: 'mem-pubsub',
    },
    roleLocks: {
      config: true,
    },
    stores: [
      {
        id: 'sqlite-config',
        kind: 'datastore',
        driver: 'sqlite',
        label: 'Control Plane Config',
        config: { path: '.data/config.db', busyTimeoutMs: 5000 },
        locked: true,
        lockReason: 'locked by localKeys: stores.sqlite-config',
        usedByRoles: ['config'],
        usedByOwners: ['domains.rbac'],
        health: {
          state: 'ready',
          message: 'connected',
          latencyMs: 2,
          engineVersion: 'SQLite 3.49.1',
        },
      },
      {
        id: 'sqlite-data',
        kind: 'datastore',
        driver: 'sqlite',
        label: 'Primary Business Data',
        config: { path: '.data/data.db', busyTimeoutMs: 5000 },
        locked: false,
        usedByRoles: ['data', 'jobs'],
        usedByOwners: ['domains.spaces', 'domains.acl'],
        health: {
          state: 'ready',
          message: 'connected',
          latencyMs: 3,
          engineVersion: 'SQLite 3.49.1',
        },
      },
      {
        id: 'sqlite-audit',
        kind: 'datastore',
        driver: 'sqlite',
        label: 'Compliance Audit Store',
        config: { path: '.data/audit.db' },
        locked: false,
        usedByRoles: ['audit'],
        usedByOwners: ['domains.audit'],
        health: {
          state: 'ready',
          message: 'connected',
          latencyMs: 2,
          engineVersion: 'SQLite 3.49.1',
        },
      },
      {
        id: 'pg-staging',
        kind: 'datastore',
        driver: 'postgres',
        label: 'Dedicated PostgreSQL Pool',
        config: { dsn: 'postgres://kanri@127.0.0.1:5432/spaces', schema: 'public' },
        hasSecrets: { password: true },
        locked: false,
        usedByRoles: [],
        usedByOwners: [],
        health: {
          state: 'idle',
          message: 'verified; not yet bound',
          latencyMs: 9,
          engineVersion: 'PostgreSQL 17.2',
        },
      },
      {
        id: 'mem-cache',
        kind: 'cache',
        driver: 'memory',
        label: 'In-Process Cache',
        config: {},
        locked: false,
        usedByRoles: ['cache'],
        health: { state: 'ready', message: 'connected', engineVersion: 'memory' },
      },
      {
        id: 'local-blobs',
        kind: 'blob',
        driver: 'local',
        label: 'Local Blobs',
        config: { root: '.data/blobs' },
        locked: false,
        usedByRoles: ['blob'],
        usedByOwners: ['domains.spaces'],
        health: { state: 'ready', message: 'writable', latencyMs: 1, engineVersion: 'localfs' },
      },
      {
        id: 'mem-pubsub',
        kind: 'pubsub',
        driver: 'memory',
        label: 'In-Process Event Bus',
        config: {},
        locked: false,
        usedByRoles: ['pubsub'],
        health: { state: 'ready', message: 'connected', engineVersion: 'memory' },
      },
    ],
    domains: [
      {
        ownerId: 'domains.rbac',
        group: 'control',
        defaultRole: 'config',
        needs: ['datastore'],
        collections: ['rbac_roles', 'rbac_permissions'],
        effective: { datastore: 'sqlite-config' },
        overridden: { datastore: false },
        locked: false,
        consistencyMode: 'standalone',
      },
      {
        ownerId: 'domains.spaces',
        group: 'library',
        defaultRole: 'data',
        needs: ['datastore', 'blob'],
        collections: ['spaces', 'space_nodes'],
        txPartners: ['domains.acl'],
        effective: { datastore: 'sqlite-data', blob: 'local-blobs' },
        overridden: { datastore: false, blob: false },
        locked: false,
        consistencyMode: 'native_acid',
      },
      {
        ownerId: 'domains.acl',
        group: 'library',
        defaultRole: 'data',
        needs: ['datastore'],
        collections: ['acl_rules', 'acl_presets'],
        txPartners: ['domains.spaces'],
        effective: { datastore: 'sqlite-data' },
        overridden: { datastore: false },
        locked: false,
        consistencyMode: 'native_acid',
      },
      {
        ownerId: 'domains.audit',
        group: 'system',
        defaultRole: 'audit',
        needs: ['datastore'],
        collections: ['audit_facts'],
        effective: { datastore: 'sqlite-audit' },
        overridden: { datastore: false },
        locked: true,
        consistencyMode: 'standalone',
      },
    ],
    drivers: [
      {
        driver: 'sqlite',
        kind: 'datastore',
        displayName: 'SQLite (Embedded)',
        fields: [
          { key: 'path', type: 'string', required: true },
          { key: 'busyTimeoutMs', type: 'int', default: 5000 },
        ],
      },
      {
        driver: 'postgres',
        kind: 'datastore',
        displayName: 'PostgreSQL',
        secretFields: ['password'],
        fields: [
          { key: 'dsn', type: 'string', required: true },
          { key: 'password', type: 'secret', sensitive: true },
        ],
      },
      { driver: 'memory', kind: 'cache', displayName: 'In-Process Memory', fields: [] },
      {
        driver: 'local',
        kind: 'blob',
        displayName: 'Local Filesystem',
        fields: [{ key: 'root', type: 'string', required: true }],
      },
      { driver: 'memory', kind: 'pubsub', displayName: 'In-Process Pub/Sub', fields: [] },
    ],
  }
}

function renderPage() {
  const qc = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
    },
  })
  return render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <StorageTopologyPage />
      </TooltipProvider>
    </QueryClientProvider>,
  )
}

describe('StorageTopologyPage', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['admin.storage.read', 'admin.storage.write'],
      bearerToken: 'test-elevated-bearer',
      bearerExpiresAt: null,
    })
    mockGetTopology.mockResolvedValue(buildMockSnapshot())
  })

  it('renders KPI summary, stores pool, redacted secrets, and lock indicators', async () => {
    const screen = await renderPage()

    await expect.element(screen.getByTestId('kpi-total-stores')).toHaveTextContent('7')
    await expect.element(screen.getByTestId('kpi-healthy-stores')).toHaveTextContent('6 / 7')
    await expect.element(screen.getByTestId('kpi-domains-bound')).toHaveTextContent('4')
    await expect.element(screen.getByTestId('kpi-custom-overrides')).toHaveTextContent('0')

    // Local keys & env overrides warning banners
    await expect.element(screen.getByTestId('storage-local-keys-banner')).toBeVisible()
    await expect.element(screen.getByTestId('storage-env-overrides-banner')).toBeVisible()

    // Store cards & lock states
    await expect.element(screen.getByTestId('store-card-sqlite-config')).toBeVisible()
    await expect.element(screen.getByTestId('store-locked-sqlite-config')).toBeVisible()
    await expect.element(screen.getByTestId('store-edit-sqlite-config')).toBeDisabled()
    await expect.element(screen.getByTestId('store-delete-sqlite-config')).toBeDisabled()

    // In-use store cannot be deleted; unused pg-staging can be deleted
    await expect.element(screen.getByTestId('store-delete-sqlite-data')).toBeDisabled()
    await expect.element(screen.getByTestId('store-delete-pg-staging')).toBeEnabled()

    // Redacted secret masked on pg-staging card
    await expect.element(screen.getByTestId('store-card-pg-staging')).toHaveTextContent('••••••')

    // Kind filtering hides non-matching stores
    await userEvent.click(screen.getByTestId('store-filter-cache'))
    await expect.element(screen.getByTestId('store-card-mem-cache')).toBeVisible()
    await expect.element(screen.getByTestId('store-card-sqlite-config')).not.toBeInTheDocument()
  })

  it('enforces role/domain locks and runs domain override -> preview -> confirm apply flow', async () => {
    const updatedSnapshot = buildMockSnapshot()
    updatedSnapshot.configuredAt = '2026-12-07T20:05:00Z'
    const spacesDomain = updatedSnapshot.domains.find((d) => d.ownerId === 'domains.spaces')
    if (spacesDomain) {
      spacesDomain.effective.datastore = 'pg-staging'
      spacesDomain.overridden.datastore = true
      spacesDomain.consistencyMode = 'split_saga'
      spacesDomain.splitPartners = ['domains.acl']
    }

    mockPreviewBindings.mockResolvedValue({
      allowed: true,
      requiresRestart: false,
      impacts: [
        {
          ownerId: 'domains.spaces',
          kind: 'datastore',
          fromStoreId: 'sqlite-data',
          toStoreId: 'pg-staging',
          targetProbe: {
            ok: true,
            code: 'postgres.ok',
            message: 'PostgreSQL store reachable',
            latencyMs: 11,
            engineVersion: 'PostgreSQL 17.2',
          },
          targetCollections: [
            { name: 'spaces', exists: true, estimatedCount: 42 },
            { name: 'space_nodes', exists: true, estimatedCount: 120 },
          ],
          targetHasData: true,
          consistencyBefore: 'native_acid',
          consistencyAfter: 'split_saga',
          splitPartners: ['domains.acl'],
          requiresRestart: false,
          locked: false,
        },
      ],
    })

    mockApplyBindings.mockResolvedValue({
      applied: true,
      hotSwapped: true,
      requiresRestart: false,
      switchedOwners: ['domains.spaces'],
      topology: updatedSnapshot,
    })

    const screen = await renderPage()

    // Switch to Roles & Domain Bindings tab
    await userEvent.click(screen.getByTestId('tab-bindings'))

    // Locked config role and locked audit domain are disabled
    await expect.element(screen.getByTestId('role-locked-config')).toBeVisible()
    await expect.element(screen.getByTestId('role-select-config')).toBeDisabled()
    await expect.element(screen.getByTestId('domain-locked-domains.audit')).toBeVisible()
    await expect.element(screen.getByTestId('domain-select-domains.audit-datastore')).toBeDisabled()

    // Override domains.spaces datastore -> pg-staging
    const spacesSelect = screen.getByTestId('domain-select-domains.spaces-datastore')
    await userEvent.selectOptions(spacesSelect, 'pg-staging')

    await expect
      .element(screen.getByTestId('domain-override-badge-domains.spaces-datastore'))
      .toBeVisible()
    await expect.element(screen.getByTestId('bindings-sticky-bar')).toHaveTextContent('1 pending')

    // Open Switch Preview Dialog
    await userEvent.click(screen.getByTestId('bindings-preview-btn'))

    await expect.element(screen.getByTestId('switch-preview-dialog')).toBeVisible()
    expect(mockPreviewBindings).toHaveBeenCalledWith('test-elevated-bearer', {
      roles: expect.objectContaining({ data: 'sqlite-data' }),
      bindings: {
        'domains.spaces': { datastore: 'pg-staging' },
      },
    })

    // Verify populated target collections warning and Native ACID -> Split Saga warning
    await expect
      .element(screen.getByTestId('preview-impact-domains.spaces-datastore'))
      .toHaveTextContent('PostgreSQL store reachable')
    await expect
      .element(screen.getByTestId('preview-collections-domains.spaces'))
      .toHaveTextContent('spaces: 42')
    await expect
      .element(screen.getByTestId('preview-saga-warning-domains.spaces'))
      .toHaveTextContent('domains.acl')

    // Confirm Apply
    await userEvent.click(screen.getByTestId('confirm-apply-bindings-btn'))

    expect(mockApplyBindings).toHaveBeenCalledWith('test-elevated-bearer', {
      roles: expect.objectContaining({ data: 'sqlite-data' }),
      bindings: {
        'domains.spaces': { datastore: 'pg-staging' },
      },
    })

    // KPI custom overrides updates to 1 after apply
    await expect.element(screen.getByTestId('kpi-custom-overrides')).toHaveTextContent('1')
  })

  it('renders interactive Visual Topology tab and highlights related nodes on click', async () => {
    const screen = await renderPage()

    await userEvent.click(screen.getByTestId('tab-topology'))
    await expect.element(screen.getByTestId('topology-graph')).toBeVisible()
    await expect.element(screen.getByTestId('topo-domain-domains.spaces')).toBeVisible()
    await expect.element(screen.getByTestId('topo-role-data')).toBeVisible()
    await expect.element(screen.getByTestId('topo-store-sqlite-data')).toBeVisible()

    // Click a physical store to pin highlight
    await userEvent.click(screen.getByTestId('topo-store-sqlite-data'))
    await expect.element(screen.getByTestId('topology-graph')).toHaveTextContent('Clear selection')
  })

  it('probes an edited store inline and preserves omitted secrets on save', async () => {
    const snap = buildMockSnapshot()
    const pgStore = snap.stores.find((s) => s.id === 'pg-staging')!

    mockProbeStore.mockResolvedValue({
      ok: true,
      code: 'postgres.ok',
      message: 'PostgreSQL store reachable',
      latencyMs: 7,
      engineVersion: 'PostgreSQL 17.2',
    })
    mockUpsertStore.mockResolvedValue(pgStore)

    const screen = await renderPage()
    await userEvent.click(screen.getByTestId('store-edit-pg-staging'))

    await expect.element(screen.getByTestId('store-id-input')).toBeDisabled()
    await expect.element(screen.getByText('Secret stored')).toBeVisible()

    // Inline probe test
    await userEvent.click(screen.getByTestId('store-probe-btn'))
    await expect.element(screen.getByTestId('store-probe-result')).toHaveTextContent('PostgreSQL 17.2')
    expect(mockProbeStore).toHaveBeenCalledWith('test-elevated-bearer', {
      storeId: 'pg-staging',
      spec: expect.objectContaining({
        kind: 'datastore',
        driver: 'postgres',
      }),
    })

    // Save without re-entering password — password should be omitted so backend preserves it
    await userEvent.click(screen.getByTestId('store-save-btn'))
    expect(mockUpsertStore).toHaveBeenCalledWith('test-elevated-bearer', 'pg-staging', {
      spec: expect.objectContaining({
        kind: 'datastore',
        driver: 'postgres',
        config: expect.not.objectContaining({ password: expect.anything() }),
      }),
    })
  })

  it('blocks confirmation when binding preview returns disallowed reasons', async () => {
    mockPreviewBindings.mockResolvedValue({
      allowed: false,
      requiresRestart: false,
      blockedReasons: ['target store "pg-staging" probe failed: connection refused'],
      impacts: [],
    })

    const screen = await renderPage()
    await userEvent.click(screen.getByTestId('tab-bindings'))
    await userEvent.selectOptions(
      screen.getByTestId('domain-select-domains.spaces-datastore'),
      'pg-staging',
    )
    await userEvent.click(screen.getByTestId('bindings-preview-btn'))

    await expect
      .element(screen.getByTestId('preview-blocked-banner'))
      .toHaveTextContent('connection refused')
    await expect.element(screen.getByTestId('confirm-apply-bindings-btn')).toBeDisabled()
  })

  it('opens store telemetry drawer and runs mobility dry-run preview & job start', async () => {
    mockGetStoreTelemetry.mockResolvedValue({
      storeId: 'local-blobs',
      kind: 'blob',
      driver: 'local',
      lifecycle: 'active',
      health: { state: 'ready', latencyMs: 1 },
      usedBytes: 12 * 1024 * 1024,
      budgetBytes: 100 * 1024 * 1024,
      utilizationPct: 12,
      composition: {
        casBytes: 10 * 1024 * 1024,
        casCount: 20,
        stagingBytes: 0,
        stagingCount: 0,
        avatarBytes: 1024 * 1024,
        avatarCount: 4,
        previewBytes: 1024 * 1024,
        previewCount: 2,
        orphanBytes: 0,
        orphanCount: 0,
        incompleteMultiparts: 0,
      },
      traffic: {
        ingressBytesTotal: 1024,
        egressBytesTotal: 2048,
        readOpsTotal: 10,
        writeOpsTotal: 5,
        deleteOpsTotal: 0,
        errorTotal: 0,
        ewmaLatencyMs: 2,
        circuitState: 'closed',
      },
      collectedAt: '2026-12-08T00:00:00Z',
    })
    mockTriggerInventoryScan.mockResolvedValue({ queued: false, storeId: 'local-blobs' })
    mockListMobilityJobs.mockResolvedValue({ items: [], total: 0 })
    mockPreviewMobility.mockResolvedValue({
      allowed: true,
      estimatedItems: 20,
      estimatedBytes: 12 * 1024 * 1024,
      recommendedMode: 'blob_bitrot_scrub',
    })
    mockCreateMobilityJob.mockResolvedValue({
      jobId: 'mob-1',
      kind: 'blob_bitrot_scrub',
      status: 'running',
      sourceStoreId: 'local-blobs',
      options: {},
      progress: {
        totalItems: 20,
        processedItems: 0,
        skippedItems: 0,
        failedItems: 0,
        totalBytes: 0,
        processedBytes: 0,
        verifiedItems: 0,
      },
      createdAt: Date.now(),
      updatedAt: Date.now(),
    })

    const screen = await renderPage()
    await userEvent.click(screen.getByTestId('store-telemetry-local-blobs'))
    await expect.element(screen.getByTestId('store-telemetry-drawer')).toBeVisible()
    await userEvent.click(screen.getByTestId('telemetry-scan-now-btn'))
    expect(mockTriggerInventoryScan).toHaveBeenCalledWith('test-elevated-bearer', 'local-blobs', true)

    await userEvent.keyboard('{Escape}')
    await userEvent.click(screen.getByTestId('tab-mobility'))
    await expect.element(screen.getByTestId('storage-mobility-panel')).toBeVisible()
    await userEvent.selectOptions(screen.getByTestId('mobility-kind-select'), 'blob_bitrot_scrub')
    await userEvent.click(screen.getByTestId('mobility-preview-btn'))
    await expect.element(screen.getByTestId('mobility-preview-result')).toBeVisible()
    await userEvent.click(screen.getByTestId('mobility-start-btn'))
    expect(mockCreateMobilityJob).toHaveBeenCalledWith(
      'test-elevated-bearer',
      expect.objectContaining({ kind: 'blob_bitrot_scrub', sourceStoreId: 'local-blobs' }),
    )
  })

  it('enforces FB-0006 mobility status/progress/rollback gating, detail dialog, and telemetry contracts', async () => {
    const snap = buildMockSnapshot()
    snap.blobGroups = {
      'grp-media': {
        mode: 'active_standby',
        primaryStoreId: 'local-blobs',
        replicaStoreIds: ['s3-dr'],
        fallbackStoreIds: [],
        readFailover: true,
        replicationMode: 'async',
        writeFenceTimeoutMs: 5000,
      },
    }
    mockGetTopology.mockResolvedValue(snap)

    const longErr =
      'datastore copy aborted: replica handshake timed out after 30s on collection space_nodes cursor #42'
    mockListMobilityJobs.mockResolvedValue({
      items: [
        {
          jobId: 'mob-scrub-done',
          kind: 'blob_bitrot_scrub',
          status: 'completed',
          sourceStoreId: 'local-blobs',
          options: {},
          progress: {
            totalItems: 0,
            processedItems: 4,
            skippedItems: 0,
            failedItems: 0,
            totalBytes: 0,
            processedBytes: 0,
            verifiedItems: 4,
          },
          createdAt: Date.now() - 5000,
          updatedAt: Date.now(),
        },
        {
          jobId: 'mob-failed-err',
          kind: 'datastore_online_migrate',
          status: 'failed',
          sourceStoreId: 'sqlite-data',
          targetStoreId: 'pg-staging',
          options: { maxMBps: 20 },
          progress: {
            totalItems: 100,
            processedItems: 42,
            skippedItems: 0,
            failedItems: 1,
            totalBytes: 1024,
            processedBytes: 512,
            verifiedItems: 41,
            currentPhase: 'copying',
            lastCursor: 'space_nodes:42',
            corruptKeys: ['sha256:deadbeef'],
          },
          errorMessage: longErr,
          createdAt: Date.now() - 10000,
          updatedAt: Date.now(),
        },
      ],
      total: 2,
    })

    mockGetStoreTelemetry.mockResolvedValue({
      storeId: 'mem-cache',
      kind: 'cache',
      driver: 'memory',
      lifecycle: 'active',
      health: { state: 'ready', latencyMs: 1 },
      usedBytes: 0,
      cacheStats: {
        usedBytes: 1024,
        keyCount: 12,
        hits: 0,
        misses: 0,
        evictions: 3,
      },
      collectedAt: '2026-12-08T00:00:00Z',
    })

    const screen = await renderPage()
    // Open Cache Telemetry drawer -> hits+misses === 0 renders em-dash hit rate, not 0%
    await userEvent.click(screen.getByTestId('store-telemetry-mem-cache'))
    await expect.element(screen.getByTestId('store-telemetry-drawer')).toHaveTextContent('Hit Rate')
    await expect.element(screen.getByTestId('store-telemetry-drawer')).toHaveTextContent('—')
    await userEvent.keyboard('{Escape}')

    // Open Mobility tab
    await userEvent.click(screen.getByTestId('tab-mobility'))
    await expect.element(screen.getByTestId('mobility-job-row-mob-scrub-done')).toHaveTextContent('4 items')
    expect(screen.getByTestId('mobility-job-row-mob-scrub-done').element().textContent).not.toContain('4 / 0')
    expect(screen.getByTestId('mobility-job-row-mob-scrub-done').element().textContent).not.toContain('Rollback')

    // Open Job Detail Dialog to see untruncated errorMessage and corruptKeys
    await userEvent.click(screen.getByTestId('mobility-detail-mob-failed-err'))
    await expect.element(screen.getByTestId('mobility-job-detail-dialog')).toHaveTextContent(longErr)
    await expect.element(screen.getByTestId('mobility-job-detail-dialog')).toHaveTextContent('sha256:deadbeef')
    await userEvent.keyboard('{Escape}')

    // Select blob_replica_sync -> shows Blob Group selector and hides source/target pickers
    await userEvent.selectOptions(screen.getByTestId('mobility-kind-select'), 'blob_replica_sync')
    await expect.element(screen.getByTestId('mobility-group-select')).toBeVisible()
    await expect.element(screen.getByTestId('mobility-source-select')).not.toBeInTheDocument()
    await expect.element(screen.getByTestId('mobility-target-select')).not.toBeInTheDocument()
  })

  it('supports binding BlobGroup and DatastoreGroup in BindingsPanel and renders them in TopologyGraph', async () => {
    const snap = buildMockSnapshot()
    snap.blobGroups = {
      'blob-ha': {
        mode: 'active_standby',
        primaryStoreId: 'local-blobs',
        replicaStoreIds: ['local-blobs-dr'],
      },
    }
    snap.datastoreGroups = {
      'ds-ha': {
        primaryStoreId: 'sqlite-data',
        readReplicaStoreIds: ['pg-staging'],
        standbyStoreId: 'pg-staging',
        readPreference: 'prefer_replica',
      },
    }
    mockGetTopology.mockResolvedValue(snap)

    const screen = await renderPage()
    await userEvent.click(screen.getByTestId('tab-bindings'))

    // Select BlobGroup for roles.blob and DatastoreGroup for roles.data
    await userEvent.selectOptions(screen.getByTestId('role-select-blob'), 'blob-ha')
    await userEvent.selectOptions(screen.getByTestId('role-select-data'), 'ds-ha')
    await expect.element(screen.getByTestId('bindings-sticky-bar')).toHaveTextContent('2 pending')

    // pubsub no longer requires restart
    expect(screen.getByTestId('role-binding-pubsub').element().textContent).not.toContain(
      'Requires Restart',
    )

    // Verify TopologyGraph renders group resolution cleanly
    snap.roles.data = 'ds-ha'
    snap.roles.blob = 'blob-ha'
    await userEvent.click(screen.getByTestId('tab-topology'))
    await expect.element(screen.getByTestId('topo-role-data')).toHaveTextContent('ds-ha')
    await expect.element(screen.getByTestId('topo-role-data')).toHaveTextContent('primary: sqlite-data')
    await expect.element(screen.getByTestId('topo-role-data')).toHaveTextContent('standby: pg-staging')
  })

  it('shows targetHasData warning + overwriteTarget checkbox and supports datastore_standby_sync + DatastoreGroups UI', async () => {
    const snap = buildMockSnapshot()
    snap.datastoreGroups = {
      'ds-dr-main': {
        primaryStoreId: 'sqlite-data',
        readReplicaStoreIds: [],
        standbyStoreId: 'pg-staging',
        readPreference: 'primary',
        standbySyncIntervalMins: 15,
      },
    }
    mockGetTopology.mockResolvedValue(snap)
    mockListMobilityJobs.mockResolvedValue({
      items: [
        {
          jobId: 'mob-verify-hash',
          kind: 'datastore_online_migrate',
          status: 'verifying',
          sourceStoreId: 'sqlite-data',
          targetStoreId: 'pg-staging',
          options: {},
          progress: {
            totalItems: 10,
            processedItems: 10,
            skippedItems: 0,
            failedItems: 0,
            totalBytes: 1024,
            processedBytes: 1024,
            verifiedItems: 10,
            currentPhase: 'awaiting_cutover',
            sourceHashes: { spaces: 'abc123', nodes: 'def456' },
            targetHashes: { spaces: 'abc123', nodes: 'mismatch999' },
          },
          createdAt: Date.now() - 2000,
          updatedAt: Date.now(),
        },
      ],
      total: 1,
    })
    mockPreviewMobility.mockResolvedValue({
      allowed: true,
      estimatedItems: 50,
      estimatedBytes: 2048,
      targetHasData: true,
      targetDocCount: 123,
      targetCollections: [{ name: 'spaces', exists: true, estimatedCount: 123 }],
    })
    mockUpsertDatastoreGroup.mockResolvedValue(snap)
    mockPromoteDatastoreStandby.mockResolvedValue(snap)

    const screen = await renderPage()
    await userEvent.click(screen.getByTestId('tab-mobility'))

    // Datastore DR groups card + promote standby flow
    await expect.element(screen.getByTestId('ds-group-card-ds-dr-main')).toBeVisible()
    await userEvent.click(screen.getByTestId('ds-group-promote-ds-dr-main'))
    await userEvent.click(screen.getByRole('button', { name: 'Promote Standby' }).last())
    expect(mockPromoteDatastoreStandby).toHaveBeenCalledWith('test-elevated-bearer', 'ds-dr-main')

    // Preview dirty target -> warning banner + overwriteTarget checkbox
    await userEvent.selectOptions(
      screen.getByTestId('mobility-kind-select'),
      'datastore_online_migrate',
    )
    await userEvent.click(screen.getByTestId('mobility-preview-btn'))
    await expect.element(screen.getByTestId('mobility-target-has-data-banner')).toHaveTextContent('123')
    await userEvent.click(screen.getByTestId('mobility-banner-overwrite-checkbox'))

    // Verify datastore_standby_sync shows Datastore Group selector and hides source/target
    await userEvent.selectOptions(
      screen.getByTestId('mobility-kind-select'),
      'datastore_standby_sync',
    )
    await expect.element(screen.getByTestId('mobility-ds-group-select')).toBeVisible()
    await expect.element(screen.getByTestId('mobility-source-select')).not.toBeInTheDocument()

    // Open Job Detail Dialog -> sourceHashes vs targetHashes table
    await userEvent.click(screen.getByTestId('mobility-detail-mob-verify-hash'))
    await expect.element(screen.getByTestId('mobility-job-detail-hashes')).toHaveTextContent('Match')
    await expect.element(screen.getByTestId('mobility-job-detail-hashes')).toHaveTextContent('Mismatch')
  })

  it('hides storage write controls for read-only admin.storage.read users', async () => {
    useAuthStore.setState({
      isSuperAdmin: false,
      permissions: ['admin.storage.read'],
      bearerToken: '',
      bearerExpiresAt: null,
    })

    const screen = await renderPage()
    await expect.element(screen.getByTestId('store-card-pg-staging')).toBeVisible()
    await expect.element(screen.getByTestId('store-edit-pg-staging')).not.toBeInTheDocument()
    await expect.element(screen.getByTestId('store-delete-pg-staging')).not.toBeInTheDocument()
  })
})
