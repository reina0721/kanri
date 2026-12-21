import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { SpacesPage } from './index'

const mockAdminListSpacesPaged = vi.fn()
const mockGetSpaceGovernanceSummary = vi.fn()
const mockCreateSpace = vi.fn()
const mockTransferSpaceOwnership = vi.fn()
const mockListSpaceBlueprints = vi.fn()
const mockCreateSpaceBlueprint = vi.fn()
const mockListGlobalDocTemplates = vi.fn()
const mockCreateGlobalDocTemplate = vi.fn()
const mockGetSpacePropertySchema = vi.fn()
const mockPutSpacePropertySchema = vi.fn()
const mockGetSpaceACL = vi.fn()
const mockListACLPresets = vi.fn()
const mockCreateACLRule = vi.fn()
const mockExplainACL = vi.fn()

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))
vi.mock('@tanstack/react-router', () => ({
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
    adminListSpacesPaged: (...args: unknown[]) => mockAdminListSpacesPaged(...args),
    getSpaceGovernanceSummary: (...args: unknown[]) => mockGetSpaceGovernanceSummary(...args),
    listTeamsPaged: async () => ({
      items: [
        { teamId: 'team-biz', name: 'Sales Dept', slug: 'sales', kind: 'department' },
        { teamId: 'team-sup', name: 'Supervision Dept', slug: 'supervision', kind: 'department' },
        { teamId: 'team-plan', name: 'Planning Dept', slug: 'planning', kind: 'department' },
      ],
      page: { page: 1, pageSize: 20, total: 3, hasMore: false },
    }),
    listAdminSensitivityLabels: async () => ({ enabled: true, items: [] }),
    listAdminUsers: async () => ({ items: [] }),
    listAdminUsersPaged: async () => ({
      items: [
        { uid: 1, accountId: 'acc-1', username: 'xiaolin', nickname: 'Xiaolin', email: 'xiaolin@example.com', status: 'active' },
        { uid: 2, accountId: 'acc-2', username: 'alice', nickname: 'Alice', email: 'alice@example.com', status: 'active' },
      ],
      page: { page: 1, pageSize: 20, total: 2, hasMore: false },
    }),
    previewSpaceWatermark: async () => ({
      defaultTemplate: '{userName}',
      variables: ['{userName}'],
      text: 'Admin',
    }),
    createSpace: (...args: unknown[]) => mockCreateSpace(...args),
    transferSpaceOwnership: (...args: unknown[]) => mockTransferSpaceOwnership(...args),
    listSpaceBlueprints: () => mockListSpaceBlueprints(),
    createSpaceBlueprint: (...args: unknown[]) => mockCreateSpaceBlueprint(...args),
    listGlobalDocTemplates: () => mockListGlobalDocTemplates(),
    createGlobalDocTemplate: (...args: unknown[]) => mockCreateGlobalDocTemplate(...args),
    getSpacePropertySchema: (...args: unknown[]) => mockGetSpacePropertySchema(...args),
    putSpacePropertySchema: (...args: unknown[]) => mockPutSpacePropertySchema(...args),
    getSpaceACL: (...args: unknown[]) => mockGetSpaceACL(...args),
    listACLPresets: () => mockListACLPresets(),
    createACLRule: (...args: unknown[]) => mockCreateACLRule(...args),
    explainACL: (...args: unknown[]) => mockExplainACL(...args),
  }
})

function renderSpaces() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <SpacesPage />
    </QueryClientProvider>,
  )
}

describe('SpacesPage Blueprints, Global Templates & Property Schema', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
    })
    mockGetSpaceGovernanceSummary.mockResolvedValue({
      totalActive: 1,
      departmentOwned: 1,
      coGoverned: 0,
      independent: 0,
      publicOpen: 0,
      orphanCount: 0,
      warningCount: 0,
      needsAttention: 0,
    } satisfies AdminAPI.SpaceGovernanceSummaryStats)
    mockTransferSpaceOwnership.mockResolvedValue({ spaceId: 'sp-1', ownerAccountId: 'acc-2' })
    mockAdminListSpacesPaged.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-1',
          slug: 'handbook',
          name: 'Company Handbook',
          headRevision: 3,
          aclEpoch: 1,
          trashRetentionDays: 30,
          watermarkEnabled: true,
          watermarkOnDownload: true,
          ownerAccountId: 'acc-1',
          ownerAccountName: 'Xiaolin',
          ownerAccountUsername: 'xiaolin',
          ownerTeamId: 'team-biz',
          ownerTeamName: 'Sales Dept',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
          effectiveCapabilities: [],
        } satisfies AdminAPI.Space,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockListSpaceBlueprints.mockResolvedValue([
      {
        blueprintId: 'bp-eng',
        name: 'Engineering Starter',
        description: 'Docs + runbooks',
        defaultTrashRetentionDays: 60,
        defaultQuotaBytes: 0,
        defaultWatermarkEnabled: true,
        defaultWatermarkOnDownload: true,
        folders: ['docs', 'runbooks'],
        seedDocs: [],
        propertyFields: [],
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      } satisfies AdminAPI.SpaceBlueprint,
    ])
    mockListGlobalDocTemplates.mockResolvedValue([
      {
        templateId: 'tpl-rfc',
        scope: 'global',
        name: 'RFC Proposal',
        category: 'Architecture',
        defaultFilename: '{{title}}.md',
        content: '# {{title}}\n',
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      } satisfies AdminAPI.GlobalDocTemplate,
    ])
    mockGetSpacePropertySchema.mockResolvedValue({
      spaceId: 'sp-1',
      fields: [],
    } satisfies AdminAPI.SpacePropertySchema)
    mockGetSpaceACL.mockResolvedValue({
      spaceId: 'sp-1',
      aclEpoch: 1,
      rules: [
        {
          ruleId: 'r-mgr',
          spaceId: 'sp-1',
          targetKind: 'space',
          targetId: 'sp-1',
          principalKind: 'user',
          principalId: 'acc-1',
          principalName: 'Xiaolin',
          effect: 'allow',
          capabilities: ['browse', 'preview', 'download', 'manage_acl'],
          presetKey: 'manager',
          inheritToChildren: true,
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        } satisfies AdminAPI.ACLRule,
      ],
    })
    mockListACLPresets.mockResolvedValue([
      {
        presetId: 'p-viewer',
        key: 'viewer',
        name: 'viewer',
        builtin: true,
        allowCapabilities: ['browse', 'preview'],
        denyCapabilities: [],
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      },
      {
        presetId: 'p-online',
        key: 'online_viewer',
        name: 'online_viewer',
        builtin: true,
        allowCapabilities: ['browse', 'preview'],
        denyCapabilities: ['download'],
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      },
      {
        presetId: 'p-mgr',
        key: 'manager',
        name: 'manager',
        builtin: true,
        allowCapabilities: ['browse', 'preview', 'download', 'manage_acl'],
        denyCapabilities: [],
        createdAt: '2026-12-01T00:00:00Z',
        updatedAt: '2026-12-01T00:00:00Z',
      },
    ] satisfies AdminAPI.ACLPreset[])
    mockCreateACLRule.mockResolvedValue([])
    mockExplainACL.mockResolvedValue({
      spaceId: 'sp-1',
      accountId: 'acc-1',
      effective: ['browse', 'preview', 'download', 'manage_acl'],
      traverseOnly: false,
      inheritParent: true,
      ownerTeamImplicitManage: true,
      matchedAllowRules: [],
      matchedDenyRules: [],
      blockedAncestorRules: [],
    } satisfies AdminAPI.ACLExplainResponse)
  })

  it('creates space from blueprint with download watermark, saves property schema, and creates blueprints & templates', async () => {
    mockCreateSpace.mockResolvedValue({ spaceId: 'sp-2', slug: 'platform', name: 'Platform' })
    mockPutSpacePropertySchema.mockResolvedValue({
      spaceId: 'sp-1',
      fields: [{ key: 'tier', label: 'Service Tier', type: 'select', required: false, options: ['p0', 'p1'] }],
    })
    mockCreateSpaceBlueprint.mockResolvedValue({ blueprintId: 'bp-2', name: 'Product Space' })
    mockCreateGlobalDocTemplate.mockResolvedValue({ templateId: 'tpl-2', name: 'Postmortem' })

    const screen = await renderSpaces()
    await expect.element(screen.getByTestId('space-row-handbook')).toBeVisible()

    // Create space selecting blueprint
    await userEvent.click(screen.getByTestId('spaces-create-btn'))
    await userEvent.selectOptions(screen.getByTestId('space-form-blueprint'), 'bp-eng')
    await userEvent.fill(screen.getByTestId('space-form-name'), 'Platform')
    await userEvent.fill(screen.getByTestId('space-form-slug'), 'platform')
    await userEvent.click(screen.getByTestId('space-form-submit'))
    expect(mockCreateSpace).toHaveBeenCalledWith(
      expect.objectContaining({
        blueprintId: 'bp-eng',
        watermarkOnDownload: true,
        trashRetentionDays: 60,
      }),
    )

    // Edit Property Schema on existing space
    await userEvent.click(screen.getByTestId('space-schema-handbook'))
    await expect.element(screen.getByTestId('space-property-schema-sheet')).toBeVisible()
    await userEvent.click(screen.getByTestId('space-schema-field-add-btn'))
    await userEvent.fill(screen.getByTestId('space-schema-field-key-0'), 'tier')
    await userEvent.fill(screen.getByTestId('space-schema-field-label-0'), 'Service Tier')
    await userEvent.selectOptions(screen.getByTestId('space-schema-field-type-0'), 'select')
    await userEvent.fill(screen.getByTestId('space-schema-field-options-0'), 'p0, p1')
    await userEvent.click(screen.getByTestId('space-schema-save-btn'))
    expect(mockPutSpacePropertySchema).toHaveBeenCalledWith('sp-1', [
      expect.objectContaining({
        key: 'tier',
        label: 'Service Tier',
        type: 'select',
        options: ['p0', 'p1'],
      }),
    ])

    // Switch to Space Blueprints tab and create one
    await userEvent.click(screen.getByTestId('spaces-tab-blueprints'))
    await expect.element(screen.getByTestId('blueprint-row-bp-eng')).toBeVisible()
    await userEvent.click(screen.getByTestId('blueprint-create-btn'))
    await userEvent.fill(screen.getByTestId('blueprint-form-name'), 'Product Space')
    await userEvent.click(screen.getByTestId('blueprint-form-submit'))
    expect(mockCreateSpaceBlueprint).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Product Space' }),
    )

    // Switch to Global Templates tab and create one
    await userEvent.click(screen.getByTestId('spaces-tab-templates'))
    await expect.element(screen.getByTestId('template-row-tpl-rfc')).toBeVisible()
    await userEvent.click(screen.getByTestId('template-create-btn'))
    await userEvent.fill(screen.getByTestId('template-form-name'), 'Postmortem')
    await userEvent.fill(screen.getByTestId('template-form-category'), 'SRE')
    await userEvent.click(screen.getByTestId('template-form-submit'))
    expect(mockCreateGlobalDocTemplate).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Postmortem', category: 'SRE' }),
    )
  })

  it('hydrates owner team & creator names without raw UUIDs and manages space access via SpaceAccessDrawer', async () => {
    const screen = await renderSpaces()
    const row = screen.getByTestId('space-row-handbook')
    await expect.element(row).toHaveTextContent('Sales Dept')
    await expect.element(row).toHaveTextContent('Xiaolin (@xiaolin)')

    // Open SpaceAccessDrawer
    await userEvent.click(screen.getByTestId('space-access-handbook'))
    await expect.element(screen.getByTestId('space-access-drawer')).toBeVisible()
    await expect.element(screen.getByTestId('space-access-rule-r-mgr')).toBeVisible()

    // Selecting all_users + online_viewer (which carries Deny download) triggers conflict warning!
    await userEvent.selectOptions(screen.getByTestId('space-access-principal-kind'), 'all_users')
    await userEvent.selectOptions(screen.getByTestId('space-access-preset-select'), 'online_viewer')
    await expect.element(screen.getByTestId('space-access-deny-conflict-warning')).toBeVisible()

    // Switching back to safe pure-allow viewer removes warning and grants cleanly
    await userEvent.selectOptions(screen.getByTestId('space-access-preset-select'), 'viewer')
    await userEvent.click(screen.getByTestId('space-access-add-submit'))
    expect(mockCreateACLRule).toHaveBeenCalledWith(
      'sp-1',
      null,
      expect.objectContaining({
        principalKind: 'all_users',
        presetKey: 'viewer',
      }),
    )

    // Inline 5-second Explain works inside the drawer
    await userEvent.click(screen.getByTestId('space-access-explain-toggle'))
    await userEvent.click(screen.getByTestId('space-access-explain-run'))
    await expect.element(screen.getByTestId('space-access-explain-result')).toBeVisible()
  })

  it('displays orphan governance health alert strip and filters needs_attention spaces', async () => {
    mockGetSpaceGovernanceSummary.mockResolvedValue({
      totalActive: 2,
      departmentOwned: 1,
      coGoverned: 0,
      independent: 1,
      publicOpen: 1,
      orphanCount: 1,
      warningCount: 0,
      needsAttention: 1,
    } satisfies AdminAPI.SpaceGovernanceSummaryStats)
    mockAdminListSpacesPaged.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-orphan',
          slug: 'legacy-public',
          name: 'Legacy Public Hub',
          headRevision: 1,
          aclEpoch: 1,
          trashRetentionDays: 30,
          watermarkEnabled: false,
          watermarkOnDownload: false,
          ownerAccountId: 'acc-gone',
          ownerAccountStatus: 'deleted',
          publicAccessLevel: 'viewer',
          governanceHealth: {
            status: 'orphan',
            issues: ['owner_account_deleted', 'no_active_manager'],
          },
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
          effectiveCapabilities: [],
        } satisfies AdminAPI.Space,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })

    const screen = await renderSpaces()
    await expect.element(screen.getByTestId('spaces-governance-alert-bar')).toBeVisible()
    const row = screen.getByTestId('space-row-legacy-public')
    await expect.element(row).toHaveTextContent('Orphan')
    await expect.element(row).toHaveTextContent('Public View')
    await expect.element(row).toHaveTextContent('Former Creator (Offboarded)')
    expect(row.element().textContent).not.toContain('acc-gone')

    await userEvent.click(screen.getByTestId('spaces-filter-needs-attention-btn'))
    expect(mockAdminListSpacesPaged).toHaveBeenCalledWith(
      expect.objectContaining({ health: 'needs_attention' }),
    )
  })
})
