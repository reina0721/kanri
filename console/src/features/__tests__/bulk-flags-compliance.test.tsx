import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { SpaceTreeBrowser } from '@/features/acl/space-tree-browser'
import { CompliancePage } from '@/features/compliance'
import { RbacPage } from '@/features/rbac'
import { SpacesPage } from '@/features/spaces'
import { SystemOpsPage } from '@/features/system'
import { RuntimeConfigPanel } from '@/features/system/runtime-config-panel'
import { UsersPage } from '@/features/users'

const mockListAdminUsers = vi.fn()
const mockListRbacRoles = vi.fn()
const mockListRbacRolesPaged = vi.fn()
const mockListRbacTemplates = vi.fn()
const mockListRbacPermissionsPaged = vi.fn()
const mockSetRolePermissions = vi.fn()
const mockCreateRbacRole = vi.fn()
const mockBulkAssignUserRoles = vi.fn()
const mockBulkRestrictUsers = vi.fn()
const mockBulkUnlockUsers = vi.fn()
const mockBulkRevokeOrgSessions = vi.fn()
const mockExportAdminUsersCsv = vi.fn()

const mockGetInfrastructureStatus = vi.fn()
const mockListFeatureFlagsPaged = vi.fn()
const mockCreateFeatureFlag = vi.fn()
const mockPatchFeatureFlag = vi.fn()
const mockToggleFeatureFlagKillSwitch = vi.fn()
const mockDeleteFeatureFlag = vi.fn()
const mockListRuntimeConfigSchemas = vi.fn()
const mockGetRuntimeConfigNamespace = vi.fn()
const mockListRuntimeConfigRevisions = vi.fn()
const mockRollbackRuntimeConfigNamespace = vi.fn()

const mockAdminListSpacesPaged = vi.fn()
const mockCreateSpace = vi.fn()
const mockListSpaceBlueprints = vi.fn()
const mockListGlobalDocTemplates = vi.fn()
const mockListSpaceTreePaged = vi.fn()

const mockListLegalHolds = vi.fn()
const mockListWORMPolicies = vi.fn()
const mockListAdminSensitivityLabels = vi.fn()
const mockCreateSensitivityLabel = vi.fn()
const mockUpdateSensitivityLabel = vi.fn()
const mockDeleteSensitivityLabel = vi.fn()
const mockGetCompliancePosture = vi.fn()
const mockExportComplianceReport = vi.fn()

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@tanstack/react-router', () => ({
  useSearch: () => ({}),
  Link: ({ children, to, ...props }: Record<string, unknown>) => (
    <a href={String(to ?? '#')} {...(props as Record<string, unknown>)}>
      {children as React.ReactNode}
    </a>
  ),
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminUsers: (...args: unknown[]) => mockListAdminUsers(...args),
    listRbacRoles: (...args: unknown[]) => mockListRbacRoles(...args),
    listRbacRolesPaged: (...args: unknown[]) => mockListRbacRolesPaged(...args),
    listRbacTemplates: () => mockListRbacTemplates(),
    listRbacPermissionsPaged: (...args: unknown[]) => mockListRbacPermissionsPaged(...args),
    setRolePermissions: (...args: unknown[]) => mockSetRolePermissions(...args),
    createRbacRole: (...args: unknown[]) => mockCreateRbacRole(...args),
    bulkAssignUserRoles: (...args: unknown[]) => mockBulkAssignUserRoles(...args),
    bulkRestrictUsers: (...args: unknown[]) => mockBulkRestrictUsers(...args),
    bulkUnlockUsers: (...args: unknown[]) => mockBulkUnlockUsers(...args),
    bulkRevokeOrgSessions: (...args: unknown[]) => mockBulkRevokeOrgSessions(...args),
    exportAdminUsersCsv: (...args: unknown[]) => mockExportAdminUsersCsv(...args),

    getInfrastructureStatus: (...args: unknown[]) => mockGetInfrastructureStatus(...args),
    listFeatureFlagsPaged: (...args: unknown[]) => mockListFeatureFlagsPaged(...args),
    createFeatureFlag: (...args: unknown[]) => mockCreateFeatureFlag(...args),
    patchFeatureFlag: (...args: unknown[]) => mockPatchFeatureFlag(...args),
    toggleFeatureFlagKillSwitch: (...args: unknown[]) => mockToggleFeatureFlagKillSwitch(...args),
    deleteFeatureFlag: (...args: unknown[]) => mockDeleteFeatureFlag(...args),
    listRuntimeConfigSchemas: (...args: unknown[]) => mockListRuntimeConfigSchemas(...args),
    getRuntimeConfigNamespace: (...args: unknown[]) => mockGetRuntimeConfigNamespace(...args),
    listRuntimeConfigRevisions: (...args: unknown[]) => mockListRuntimeConfigRevisions(...args),
    rollbackRuntimeConfigNamespace: (...args: unknown[]) =>
      mockRollbackRuntimeConfigNamespace(...args),

    adminListSpacesPaged: (...args: unknown[]) => mockAdminListSpacesPaged(...args),
    createSpace: (...args: unknown[]) => mockCreateSpace(...args),
    listSpaceBlueprints: (...args: unknown[]) => mockListSpaceBlueprints(...args),
    listGlobalDocTemplates: (...args: unknown[]) => mockListGlobalDocTemplates(...args),
    listSpaceTreePaged: (...args: unknown[]) => mockListSpaceTreePaged(...args),
    listTeamsPaged: async () => ({
      items: [],
      page: { page: 1, pageSize: 20, total: 0, hasMore: false },
    }),
    previewSpaceWatermark: async () => ({
      defaultTemplate: '{userName}',
      variables: ['{userName}'],
      text: 'Admin',
    }),

    listLegalHolds: (...args: unknown[]) => mockListLegalHolds(...args),
    listWORMPolicies: (...args: unknown[]) => mockListWORMPolicies(...args),
    listAdminSensitivityLabels: (...args: unknown[]) => mockListAdminSensitivityLabels(...args),
    createSensitivityLabel: (...args: unknown[]) => mockCreateSensitivityLabel(...args),
    updateSensitivityLabel: (...args: unknown[]) => mockUpdateSensitivityLabel(...args),
    deleteSensitivityLabel: (...args: unknown[]) => mockDeleteSensitivityLabel(...args),
    getCompliancePosture: (...args: unknown[]) => mockGetCompliancePosture(...args),
    exportComplianceReport: (...args: unknown[]) => mockExportComplianceReport(...args),
  }
})

function withQueryClient(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
}

describe('P1-2 & P2-1: Bulk Users, Feature Flag Targeting, ConfirmDialogs, Sensitivity Labels & Compliance Export', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
      bearerToken: 'sudo-bearer-token-2026',
      bearerExpiresAt: null,
    })

    mockListAdminUsers.mockResolvedValue({
      items: [
        {
          accountId: 'acc-1',
          uid: 1001,
          username: 'alice',
          nickname: 'Alice Chen',
          email: 'alice@kanri.local',
          roles: ['editor'],
          createdAt: '2026-10-01T00:00:00Z',
        },
        {
          accountId: 'acc-2',
          uid: 1002,
          username: 'bob',
          nickname: 'Bob Lee',
          email: 'bob@kanri.local',
          roles: ['viewer'],
          lockedUntil: '2026-12-31T00:00:00Z',
          createdAt: '2026-10-02T00:00:00Z',
        },
      ],
      page: { page: 1, pageSize: 20, total: 2, hasMore: false },
    })

    mockListRbacRoles.mockResolvedValue([
      {
        roleId: 'role-1',
        name: 'editor',
        permissions: ['admin.spaces.read'],
      },
      {
        roleId: 'role-2',
        name: 'intern',
        permissions: [],
      },
    ])

    mockListRbacTemplates.mockResolvedValue([
      {
        key: 'space_acl_admin',
        name: 'space_acl_admin',
        category: 'governance',
        permissions: [
          'admin.users.read',
          'admin.spaces.read',
          'admin.spaces.write',
          'admin.spaces.override-acl',
          'admin.acl.presets.write',
        ],
      },
    ])

    mockListRbacRolesPaged.mockResolvedValue({
      items: [
        {
          roleId: 'role-1',
          name: 'editor',
          permissions: ['admin.spaces.read'],
        },
        {
          roleId: 'role-2',
          name: 'intern',
          permissions: [],
        },
        {
          roleId: 'role-3',
          name: 'space_acl_admin',
          permissions: ['admin.users.read'],
        },
      ],
      page: { page: 1, pageSize: 20, total: 3, hasMore: false },
    })

    mockListRbacPermissionsPaged.mockResolvedValue({
      items: [
        { permissionId: 'p-1', code: 'admin.users.read', category: 'users' },
        { permissionId: 'p-2', code: 'admin.spaces.read', category: 'spaces' },
        { permissionId: 'p-3', code: 'admin.spaces.write', category: 'spaces' },
        { permissionId: 'p-4', code: 'admin.spaces.override-acl', category: 'acl' },
        { permissionId: 'p-5', code: 'admin.acl.presets.write', category: 'acl' },
      ],
      page: { page: 1, pageSize: 50, total: 5, hasMore: false },
    })

    mockGetInfrastructureStatus.mockResolvedValue({
      storageBackend: 's3',
      searchBackend: 'meilisearch',
      cacheBackend: 'redis',
      databaseBackend: 'mongo',
    })

    mockListRuntimeConfigSchemas.mockResolvedValue([
      {
        namespace: 'site',
        title: 'Site Identity',
        description: 'Site branding',
        fields: [
          {
            key: 'site_name',
            label: 'Site Name',
            type: 'string',
            required: false,
            defaultValue: 'Kanri',
          },
        ],
      },
    ])
    mockGetRuntimeConfigNamespace.mockResolvedValue({
      namespace: 'site',
      version: 2,
      values: { site_name: 'Kanri Enterprise' },
    })
    mockListRuntimeConfigRevisions.mockResolvedValue({
      items: [
        {
          namespace: 'site',
          version: 2,
          values: { site_name: 'Kanri Enterprise' },
          changeNote: 'v2',
          updatedBy: 'admin',
          createdAt: '2026-12-10T00:00:00Z',
        },
        {
          namespace: 'site',
          version: 1,
          values: { site_name: 'Kanri' },
          changeNote: 'v1',
          updatedBy: 'admin',
          createdAt: '2026-12-01T00:00:00Z',
        },
      ],
      page: { page: 1, pageSize: 10, total: 2, hasMore: false },
    })

    mockListLegalHolds.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
    mockListWORMPolicies.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 })
    mockListSpaceBlueprints.mockResolvedValue([])
    mockListGlobalDocTemplates.mockResolvedValue([])
  })

  it('executes /users bulk assign roles, bulk restrict/unlock, bulk logout, and verified CSV export', async () => {
    mockBulkAssignUserRoles.mockResolvedValue({ total: 2, succeeded: 2, failed: 0, errors: [] })
    mockBulkRestrictUsers.mockResolvedValue({ total: 2, succeeded: 2, failed: 0, errors: [] })
    mockBulkUnlockUsers.mockResolvedValue({ total: 2, succeeded: 2, failed: 0, errors: [] })
    mockBulkRevokeOrgSessions.mockResolvedValue({ revokedCount: 4 })
    mockExportAdminUsersCsv.mockResolvedValue({
      blob: new Blob(['accountId,username\nacc-1,alice\n'], { type: 'text/csv' }),
      filename: 'kanri-users-2026.csv',
      sha256: 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
      count: 2,
    })

    const screen = await withQueryClient(<UsersPage />)
    await expect.element(screen.getByTestId('user-row-alice')).toBeVisible()

    // Select all users on page
    await userEvent.click(screen.getByTestId('users-select-all'))
    await expect.element(screen.getByTestId('users-bulk-bar')).toBeVisible()

    // 1. Bulk Assign Roles
    await userEvent.click(screen.getByTestId('users-bulk-roles-btn'))
    await expect.element(screen.getByTestId('users-bulk-roles-dialog')).toBeVisible()
    await userEvent.click(screen.getByTestId('users-bulk-roles-mode'))
    await userEvent.click(screen.getByRole('option', { name: i18n.t('users.bulk.modes.replace') }))
    await userEvent.click(screen.getByTestId('users-bulk-roles-select'))
    await userEvent.click(screen.getByTestId('users-bulk-roles-select-option-editor'))
    await userEvent.click(screen.getByTestId('users-bulk-roles-submit'))

    expect(mockBulkAssignUserRoles).toHaveBeenCalledWith({
      uids: [1001, 1002],
      roleIds: ['editor'],
      mode: 'replace',
    })

    // 2. Bulk Restrict (requires ConfirmDialog with reason)
    await userEvent.click(screen.getByTestId('users-select-all'))
    await userEvent.click(screen.getByTestId('users-bulk-ban-btn'))
    expect(mockBulkRestrictUsers).not.toHaveBeenCalled()
    await userEvent.fill(screen.getByTestId('users-bulk-reason-input'), 'Policy violation')
    await userEvent.click(
      screen.getByRole('alertdialog').getByRole('button', { name: 'Confirm' }),
    )
    expect(mockBulkRestrictUsers).toHaveBeenCalledWith({
      uids: [1001, 1002],
      action: 'ban',
      reason: 'Policy violation',
    })

    // 3. Bulk Unlock (requires ConfirmDialog)
    await userEvent.click(screen.getByTestId('users-select-all'))
    await userEvent.click(screen.getByTestId('users-bulk-unlock-btn'))
    expect(mockBulkUnlockUsers).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('alertdialog').getByRole('button', { name: 'Confirm' }),
    )
    expect(mockBulkUnlockUsers).toHaveBeenCalledWith([1001, 1002])

    // 4. Bulk Force Logout (Sudo Bearer dialog)
    await userEvent.click(screen.getByTestId('users-select-all'))
    await userEvent.click(screen.getByTestId('users-bulk-logout-btn'))
    await expect.element(screen.getByTestId('users-bulk-logout-dialog')).toBeVisible()
    await userEvent.click(screen.getByTestId('users-bulk-logout-confirm'))
    expect(mockBulkRevokeOrgSessions).toHaveBeenCalledWith('sudo-bearer-token-2026', {
      accountIds: ['acc-1', 'acc-2'],
    })

    // 5. Verified Server CSV Export with SHA-256 display
    await userEvent.click(screen.getByTestId('users-export-csv-btn'))
    await expect.element(screen.getByTestId('users-export-dialog')).toBeVisible()
    await userEvent.click(screen.getByTestId('users-export-confirm-btn'))
    expect(mockExportAdminUsersCsv).toHaveBeenCalledWith('sudo-bearer-token-2026', {
      q: undefined,
      status: undefined,
    })
    await expect.element(screen.getByTestId('users-export-digest-banner')).toBeVisible()
    await expect
      .element(screen.getByTestId('users-export-digest-banner'))
      .toHaveTextContent('e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855')
  })

  it('requires ConfirmDialog with reason for Feature Flag Kill-Switch and edits user/role targeting', async () => {
    mockListFeatureFlagsPaged.mockResolvedValue({
      items: [
        {
          key: 'ai_search',
          description: 'Semantic search rollout',
          enabled: true,
          killSwitch: false,
          rolloutPercent: 50,
          variant: 'beta',
          allowUids: [1001],
          denyUids: [1002],
          allowRoles: ['editor'],
          denyRoles: ['intern'],
          version: 1,
          updatedAt: '2026-12-10T00:00:00Z',
        } satisfies AdminAPI.FeatureFlag,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockToggleFeatureFlagKillSwitch.mockResolvedValue({
      key: 'ai_search',
      enabled: true,
      killSwitch: true,
      rolloutPercent: 50,
    })
    mockCreateFeatureFlag.mockResolvedValue({
      key: 'new_editor',
      enabled: true,
      killSwitch: false,
      rolloutPercent: 100,
      allowUids: [1001],
      denyRoles: ['intern'],
    })

    const screen = await withQueryClient(<SystemOpsPage />)
    await userEvent.click(screen.getByTestId('system-tab-flags'))

    const flagRow = screen.getByTestId('flag-row-ai_search')
    await expect.element(flagRow).toBeVisible()
    await expect.element(flagRow).toHaveTextContent('+1 users')
    await expect.element(flagRow).toHaveTextContent('-1 users')
    await expect.element(flagRow).toHaveTextContent('+1 roles')
    await expect.element(flagRow).toHaveTextContent('-1 roles')

    // Click Kill-Switch -> must open ConfirmDialog and NOT fire immediately
    await userEvent.click(screen.getByTestId('flag-killswitch-ai_search'))
    expect(mockToggleFeatureFlagKillSwitch).not.toHaveBeenCalled()
    await expect.element(screen.getByTestId('flag-killswitch-reason-input')).toBeVisible()
    await userEvent.fill(screen.getByTestId('flag-killswitch-reason-input'), 'INC-2026-99')
    await userEvent.click(
      screen.getByRole('alertdialog').getByRole('button', { name: 'Confirm' }),
    )
    expect(mockToggleFeatureFlagKillSwitch).toHaveBeenCalledWith('ai_search', true, 'INC-2026-99')

    // Create Flag with User Whitelist (UID) and Role Blacklist via RemoteMultiSelect
    await userEvent.click(screen.getByTestId('flags-create-btn'))
    await expect.element(screen.getByTestId('flag-editor-dialog')).toBeVisible()
    await userEvent.fill(screen.getByTestId('flag-form-key'), 'new_editor')
    await userEvent.fill(screen.getByTestId('flag-form-variant'), 'v2')

    await userEvent.click(screen.getByTestId('flag-form-allow-uids'))
    await userEvent.click(screen.getByTestId('flag-form-allow-uids-option-1001'))
    // Close popover before opening next combobox
    await userEvent.click(screen.getByTestId('flag-form-allow-uids'))

    await userEvent.click(screen.getByTestId('flag-form-deny-roles'))
    await userEvent.click(screen.getByTestId('flag-form-deny-roles-option-intern'))
    await userEvent.click(screen.getByTestId('flag-form-deny-roles'))

    await userEvent.click(screen.getByTestId('flag-form-submit'))
    expect(mockCreateFeatureFlag).toHaveBeenCalledWith(
      expect.objectContaining({
        key: 'new_editor',
        variant: 'v2',
        allowUids: [1001],
        denyRoles: ['intern'],
      }),
    )
  })

  it('guards RBAC role template overwrite and Runtime Config rollback with ConfirmDialog', async () => {
    mockSetRolePermissions.mockResolvedValue({ roleId: 'role-3', name: 'space_acl_admin' })
    mockRollbackRuntimeConfigNamespace.mockResolvedValue({
      namespace: 'site',
      version: 3,
      values: { site_name: 'Kanri' },
    })

    // 1. RBAC Role Template Overwrite ConfirmDialog
    const rbacScreen = await withQueryClient(<RbacPage />)
    await expect.element(rbacScreen.getByTestId('rbac-template-space_acl_admin')).toBeVisible()
    await userEvent.click(rbacScreen.getByTestId('rbac-template-space_acl_admin'))
    expect(mockSetRolePermissions).not.toHaveBeenCalled()
    await userEvent.click(
      rbacScreen.getByRole('alertdialog').getByRole('button', { name: 'Confirm' }),
    )
    expect(mockSetRolePermissions).toHaveBeenCalledWith(
      'role-3',
      expect.arrayContaining(['admin.users.read', 'admin.spaces.read', 'admin.spaces.write']),
    )

    // 2. Runtime Config Rollback ConfirmDialog
    const rcScreen = await withQueryClient(<RuntimeConfigPanel initialNamespace='site' />)
    await expect.element(rcScreen.getByTestId('rc-rollback-v1')).toBeVisible()
    await userEvent.click(rcScreen.getByTestId('rc-rollback-v1'))
    expect(mockRollbackRuntimeConfigNamespace).not.toHaveBeenCalled()
    await userEvent.click(
      rcScreen.getByRole('alertdialog').getByRole('button', { name: 'Rollback to Here' }),
    )
    expect(mockRollbackRuntimeConfigNamespace).toHaveBeenCalledWith('site', 1, expect.any(String))
  })

  it('manages Sensitivity Labels CRUD, exports Compliance Posture reports (JSON/CSV), and binds default Space label', async () => {
    const sampleLabels: AdminAPI.SensitivityLabel[] = [
      {
        labelId: 'lbl-1',
        key: 'secret',
        name: 'Top Secret',
        description: 'Executive & M&A docs',
        color: '#dc2626',
        rank: 90,
        enabled: true,
        forceWatermark: true,
        forbidPublicShare: true,
        forbidAnyShare: false,
        requireStepUp2FA: true,
        disableDownload: true,
        allowedCidrs: ['10.0.0.0/8'],
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      },
    ]

    mockAdminListSpacesPaged.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-1',
          slug: 'handbook',
          name: 'Company Handbook',
          headRevision: 2,
          aclEpoch: 1,
          trashRetentionDays: 30,
          watermarkEnabled: true,
          defaultSensitivityLabelId: 'lbl-1',
          ownerAccountId: 'acc-1',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
          effectiveCapabilities: [],
        } satisfies AdminAPI.Space,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })

    mockListAdminSensitivityLabels.mockResolvedValue({ enabled: true, items: sampleLabels })
    mockCreateSensitivityLabel.mockResolvedValue({
      ...sampleLabels[0],
      labelId: 'lbl-2',
      key: 'restricted',
      name: 'Restricted',
    })
    mockDeleteSensitivityLabel.mockResolvedValue(undefined)
    mockGetCompliancePosture.mockResolvedValue({
      generatedAt: '2026-12-11T10:00:00Z',
      sections: [],
      summary: {
        totalAccounts: 40,
        mfaEnabledCount: 35,
        mfaCoveragePercent: 87.5,
        legalHoldsActive: 3,
        legalHoldsReleased: 1,
        wormPoliciesActive: 2,
        complianceModeWormPolicies: 1,
        governanceModeWormPolicies: 1,
        sensitivityLabelsTotal: 3,
        sensitivityLabelsEnabledCount: 2,
        protectedDirectoriesCount: 5,
        activeAclRulesCount: 28,
        activeSharesCount: 12,
        activePublicSharesCount: 4,
        activeInternalSharesCount: 8,
        overdueReviewsCount: 4,
        expiringRules30dCount: 2,
        restrictedAccountsCount: 1,
        currentlyLockedCount: 2,
        labeledSpacesCount: 3,
        labeledNodesCount: 19,
      },
    })
    mockExportComplianceReport.mockResolvedValueOnce({
      blob: new Blob(['{"generatedAt":"2026-12-11"}'], { type: 'application/json' }),
      filename: 'kanri-compliance-review.json',
      sha256: 'aaaa1111bbbb2222cccc3333dddd4444eeee5555ffff66667777888899990000',
      count: 42,
    })
    mockExportComplianceReport.mockResolvedValueOnce({
      blob: new Blob(['section,category\nretention,legal_hold\n'], { type: 'text/csv' }),
      filename: 'kanri-compliance-review.csv',
      sha256: '9999888877776666555544443333222211110000aaaabbbbccccddddeeeeffff',
      count: 42,
    })

    const compScreen = await withQueryClient(<CompliancePage />)

    // Tab 3: Sensitivity Labels CRUD + CIDR validation
    await userEvent.click(compScreen.getByTestId('compliance-tab-labels'))
    await expect.element(compScreen.getByTestId('sensitivity-label-row-secret')).toBeVisible()

    await userEvent.click(compScreen.getByTestId('sensitivity-label-create-btn'))
    await expect.element(compScreen.getByTestId('sensitivity-label-dialog')).toBeVisible()
    await userEvent.fill(compScreen.getByTestId('label-form-key'), 'restricted')
    await userEvent.fill(compScreen.getByTestId('label-form-name'), 'Restricted')

    // Invalid CIDR must show validation error and not add chip
    await userEvent.fill(compScreen.getByTestId('label-form-cidr-input'), '999.0.0.1/99')
    await userEvent.click(compScreen.getByTestId('label-form-cidr-add'))
    await expect.element(compScreen.getByTestId('label-form-cidr-error')).toBeVisible()

    // Valid CIDR adds chip cleanly
    await userEvent.clear(compScreen.getByTestId('label-form-cidr-input'))
    await userEvent.fill(compScreen.getByTestId('label-form-cidr-input'), '10.10.0.0/16')
    await userEvent.click(compScreen.getByTestId('label-form-cidr-add'))
    await expect.element(compScreen.getByTestId('label-form-cidr-chip-10.10.0.0/16')).toBeVisible()

    await userEvent.click(compScreen.getByTestId('label-form-force-watermark'))
    await userEvent.click(compScreen.getByTestId('label-form-forbid-public-share'))
    await userEvent.click(compScreen.getByTestId('label-form-submit'))

    expect(mockCreateSensitivityLabel).toHaveBeenCalledWith(
      expect.objectContaining({
        key: 'restricted',
        name: 'Restricted',
        forceWatermark: true,
        forbidPublicShare: true,
        allowedCidrs: ['10.10.0.0/16'],
      }),
    )

    // Delete Sensitivity Label requires ConfirmDialog
    await userEvent.click(compScreen.getByTestId('sensitivity-label-delete-secret'))
    expect(mockDeleteSensitivityLabel).not.toHaveBeenCalled()
    await userEvent.click(
      compScreen.getByRole('alertdialog').getByRole('button', { name: 'Delete' }),
    )
    expect(mockDeleteSensitivityLabel).toHaveBeenCalledWith('lbl-1')

    // Tab 4: Compliance Posture & Report Export (JSON & CSV with SHA-256)
    await userEvent.click(compScreen.getByTestId('compliance-tab-reports'))
    await expect.element(compScreen.getByTestId('posture-kpi-mfa')).toHaveTextContent('87.5%')
    await expect.element(compScreen.getByTestId('posture-kpi-holds')).toHaveTextContent('3')
    await expect.element(compScreen.getByTestId('posture-kpi-worm')).toHaveTextContent('2')
    await expect.element(compScreen.getByTestId('posture-kpi-labels')).toHaveTextContent('2 / 3')
    await expect.element(compScreen.getByTestId('posture-kpi-protected-dirs')).toHaveTextContent('5')
    await expect.element(compScreen.getByTestId('posture-kpi-shares')).toHaveTextContent('12')
    await expect.element(compScreen.getByTestId('posture-kpi-overdue')).toHaveTextContent('4')

    // Export JSON
    await userEvent.click(compScreen.getByTestId('compliance-export-submit'))
    expect(mockExportComplianceReport).toHaveBeenNthCalledWith(
      1,
      'sudo-bearer-token-2026',
      expect.objectContaining({
        format: 'json',
        sections: [
          'security_posture',
          'dlp_and_labels',
          'retention',
          'permission_review',
          'shares_and_reviews',
        ],
      }),
    )
    await expect
      .element(compScreen.getByTestId('compliance-export-sha256'))
      .toHaveTextContent('aaaa1111bbbb2222cccc3333dddd4444eeee5555ffff66667777888899990000')

    // Switch to CSV & export
    await userEvent.selectOptions(compScreen.getByTestId('compliance-export-format'), 'csv')
    await userEvent.click(compScreen.getByTestId('compliance-export-submit'))
    expect(mockExportComplianceReport).toHaveBeenNthCalledWith(
      2,
      'sudo-bearer-token-2026',
      expect.objectContaining({ format: 'csv' }),
    )
    await expect
      .element(compScreen.getByTestId('compliance-export-sha256'))
      .toHaveTextContent('9999888877776666555544443333222211110000aaaabbbbccccddddeeeeffff')

    // Spaces Page displays sensitivity badge and submits defaultSensitivityLabelId
    mockCreateSpace.mockResolvedValue({ spaceId: 'sp-2', slug: 'legal', name: 'Legal' })
    const spacesScreen = await withQueryClient(<SpacesPage />)
    await expect
      .element(spacesScreen.getByTestId('space-sensitivity-badge-handbook'))
      .toHaveTextContent('Top Secret')

    await userEvent.click(spacesScreen.getByTestId('spaces-create-btn'))
    await userEvent.fill(spacesScreen.getByTestId('space-form-name'), 'Legal')
    await userEvent.fill(spacesScreen.getByTestId('space-form-slug'), 'legal')
    await userEvent.selectOptions(spacesScreen.getByTestId('space-form-sensitivity-label'), 'lbl-1')
    await userEvent.click(spacesScreen.getByTestId('space-form-submit'))
    expect(mockCreateSpace).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Legal',
        slug: 'legal',
        defaultSensitivityLabelId: 'lbl-1',
      }),
    )
  })

  it('paginates SpaceTreeBrowser with Load more instead of truncating at 100 nodes', async () => {
    mockListSpaceTreePaged
      .mockResolvedValueOnce({
        items: [
          {
            nodeId: 'nd-1',
            spaceId: 'sp-1',
            ancestorIds: [],
            name: 'Folder Page 1',
            kind: 'folder',
            traverseOnly: false,
            effectiveCapabilities: ['browse'],
          } satisfies AdminAPI.SpaceNode,
        ],
        page: { page: 1, pageSize: 50, total: 120, hasMore: true },
      })
      .mockResolvedValueOnce({
        items: [
          {
            nodeId: 'nd-2',
            spaceId: 'sp-1',
            ancestorIds: [],
            name: 'Folder Page 2',
            kind: 'folder',
            traverseOnly: false,
            effectiveCapabilities: ['browse'],
          } satisfies AdminAPI.SpaceNode,
        ],
        page: { page: 2, pageSize: 50, total: 120, hasMore: false },
      })

    const onSelectNode = vi.fn()
    const screen = await withQueryClient(
      <SpaceTreeBrowser spaceId='sp-1' selectedNodeId='' onSelectNode={onSelectNode} />,
    )

    await expect.element(screen.getByTestId('acl-tree-node-nd-1')).toBeVisible()
    await expect.element(screen.getByTestId('acl-tree-load-more-root')).toBeVisible()

    await userEvent.click(screen.getByTestId('acl-tree-load-more-root'))
    await expect.element(screen.getByTestId('acl-tree-node-nd-2')).toBeVisible()
    expect(mockListSpaceTreePaged).toHaveBeenNthCalledWith(2, 'sp-1', {
      parentId: undefined,
      page: 2,
      pageSize: 50,
    })
  })
})
