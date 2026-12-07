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
})
