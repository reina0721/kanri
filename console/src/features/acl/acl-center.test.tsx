import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { AclCenterPage } from './index'

const mockListACLPresets = vi.fn()
const mockAdminListSpacesPaged = vi.fn()
const mockListAdminUsers = vi.fn()
const mockListTeamsPaged = vi.fn()
const mockListSpaceTreePaged = vi.fn()
const mockGetSpaceACL = vi.fn()
const mockGetNodeACL = vi.fn()
const mockGetNodeACLPolicy = vi.fn()
const mockUpdateNodeACLPolicy = vi.fn()
const mockExplainACL = vi.fn()
const mockGetNodeBreadcrumbs = vi.fn()
const mockUpdateACLPreset = vi.fn()
const mockCreateACLRule = vi.fn()
const mockListRbacRoles = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listACLPresets: () => mockListACLPresets(),
    listRbacRoles: () => mockListRbacRoles(),
    createACLRule: (...args: unknown[]) => mockCreateACLRule(...args),
    adminListSpacesPaged: (...args: unknown[]) => mockAdminListSpacesPaged(...args),
    listAdminUsers: (...args: unknown[]) => mockListAdminUsers(...args),
    listTeamsPaged: (...args: unknown[]) => mockListTeamsPaged(...args),
    listSpaceTreePaged: (...args: unknown[]) => mockListSpaceTreePaged(...args),
    getSpaceACL: (...args: unknown[]) => mockGetSpaceACL(...args),
    getNodeACL: (...args: unknown[]) => mockGetNodeACL(...args),
    getNodeACLPolicy: (...args: unknown[]) => mockGetNodeACLPolicy(...args),
    updateNodeACLPolicy: (...args: unknown[]) => mockUpdateNodeACLPolicy(...args),
    explainACL: (...args: unknown[]) => mockExplainACL(...args),
    getNodeBreadcrumbs: (...args: unknown[]) => mockGetNodeBreadcrumbs(...args),
    updateACLPreset: (...args: unknown[]) => mockUpdateACLPreset(...args),
  }
})

function renderAclPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <AclCenterPage />
    </QueryClientProvider>,
  )
}

describe('AclCenterPage P1-1 & P1-2', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
    })
    mockListACLPresets.mockResolvedValue([
      {
        presetId: 'p-builtin',
        key: 'online_viewer',
        name: 'Online Viewer',
        builtin: true,
        allowCapabilities: ['browse', 'preview'],
        denyCapabilities: ['download'],
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
      },
      {
        presetId: 'p-custom',
        key: 'intern_upload',
        name: 'Intern Upload',
        builtin: false,
        allowCapabilities: ['browse', 'create'],
        denyCapabilities: ['delete'],
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
      },
    ] satisfies AdminAPI.ACLPreset[])
    mockAdminListSpacesPaged.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-1',
          slug: 'handbook',
          name: 'Engineering Handbook',
          headRevision: 5,
          aclEpoch: 2,
          trashRetentionDays: 30,
          watermarkEnabled: false,
          ownerAccountId: 'acc-1',
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
          effectiveCapabilities: ['browse', 'manage_acl'],
        } satisfies AdminAPI.Space,
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockListAdminUsers.mockResolvedValue({
      items: [
        {
          accountId: 'acc-1',
          uid: 1001,
          username: 'alice',
          nickname: 'Alice',
          email: 'alice@kanri.local',
        },
      ],
    })
    mockListTeamsPaged.mockResolvedValue({
      items: [],
      page: { page: 1, pageSize: 20, total: 0, hasMore: false },
    })
    mockListSpaceTreePaged.mockResolvedValue({
      items: [
        {
          nodeId: 'nd-folder-1',
          spaceId: 'sp-1',
          ancestorIds: [],
          name: 'Confidential Finance',
          kind: 'folder',
          traverseOnly: false,
          effectiveCapabilities: ['browse'],
        } satisfies AdminAPI.SpaceNode,
      ],
      page: { page: 1, pageSize: 50, total: 1, hasMore: false },
    })
    mockGetSpaceACL.mockResolvedValue({ spaceId: 'sp-1', aclEpoch: 2, rules: [] })
    mockGetNodeACL.mockResolvedValue({
      spaceId: 'sp-1',
      nodeId: 'nd-folder-1',
      inheritParent: false,
      rules: [],
    })
    mockGetNodeACLPolicy.mockResolvedValue({
      spaceId: 'sp-1',
      nodeId: 'nd-folder-1',
      inheritParent: false,
      requireStepUp2FA: true,
      approvalRequired: false,
      allowedCidrs: ['10.0.0.0/8'],
    } satisfies AdminAPI.NodeACLPolicy)
    mockGetNodeBreadcrumbs.mockResolvedValue([{ nodeId: 'nd-folder-1', name: 'Confidential Finance' }])
    mockListRbacRoles.mockResolvedValue([
      {
        roleId: 'role-auditor',
        name: 'compliance_auditor',
        category: 'governance',
        color: '#6366f1',
        description: 'Compliance auditor',
        permissions: ['admin.audit.read'],
        createdAt: '2026-01-01T00:00:00Z',
        updatedAt: '2026-01-01T00:00:00Z',
      },
    ])
    mockCreateACLRule.mockResolvedValue({ rules: [] })
    mockExplainACL.mockResolvedValue({
      spaceId: 'sp-1',
      nodeId: 'nd-folder-1',
      accountId: 'acc-1',
      effective: ['browse', 'preview'],
      traverseOnly: false,
      inheritParent: false,
      inheritanceBrokenAt: 'nd-folder-1',
      matchedAllowRules: [
        {
          ruleId: 'r-allow',
          targetKind: 'node',
          targetId: 'nd-folder-1',
          principalKind: 'user',
          principalId: 'acc-1',
          effect: 'allow',
          capabilities: ['browse', 'preview'],
          inheritToChildren: true,
        },
      ],
      matchedDenyRules: [
        {
          ruleId: 'r-deny',
          targetKind: 'node',
          targetId: 'nd-folder-1',
          principalKind: 'user',
          principalId: 'acc-1',
          effect: 'deny',
          capabilities: ['download'],
          inheritToChildren: true,
        },
      ],
      blockedAncestorRules: [],
    } satisfies AdminAPI.ACLExplainResponse)
  })

  it('navigates folder tree, edits node ACL policy, and renders Explain inheritance barrier', async () => {
    mockUpdateNodeACLPolicy.mockResolvedValue({
      spaceId: 'sp-1',
      nodeId: 'nd-folder-1',
      inheritParent: false,
      requireStepUp2FA: true,
      approvalRequired: true,
      allowedCidrs: ['10.0.0.0/8', '192.168.1.0/24'],
    })

    const screen = await renderAclPage()
    await expect.element(screen.getByTestId('acl-tree-node-nd-folder-1')).toBeVisible()

    // Click nested folder in SpaceTreeBrowser
    await userEvent.click(screen.getByTestId('acl-tree-node-nd-folder-1'))
    await expect.element(screen.getByTestId('acl-node-policy-card')).toBeVisible()

    // Toggle approvalRequired and update CIDRs
    await userEvent.click(screen.getByTestId('acl-policy-approval-switch'))
    const cidrsInput = screen.getByTestId('acl-policy-cidrs-input')
    await userEvent.clear(cidrsInput)
    await userEvent.fill(cidrsInput, '10.0.0.0/8, 192.168.1.0/24')
    await userEvent.click(screen.getByTestId('acl-policy-save-btn'))

    expect(mockUpdateNodeACLPolicy).toHaveBeenCalledWith('sp-1', 'nd-folder-1', {
      inheritParent: false,
      approvalRequired: true,
      requireStepUp2FA: true,
      allowedCidrs: ['10.0.0.0/8', '192.168.1.0/24'],
    })

    // Run Explain and verify Inheritance Barrier + winning deny rule
    await userEvent.click(screen.getByTestId('console-acl-explain-btn'))
    await expect
      .element(screen.getByTestId('console-acl-explain-result'))
      .toHaveTextContent('Inheritance Broken')
    await expect
      .element(screen.getByTestId('console-acl-explain-result'))
      .toHaveTextContent('Explicit Deny Wins')
  })

  it('protects built-in presets while allowing edits on custom presets', async () => {
    mockUpdateACLPreset.mockResolvedValue({
      presetId: 'p-custom',
      key: 'intern_upload',
      name: 'Intern Upload v2',
      builtin: false,
      allowCapabilities: ['browse', 'create'],
      denyCapabilities: ['delete'],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-02T00:00:00Z',
    })

    const screen = await renderAclPage()
    await userEvent.click(screen.getByTestId('acl-tab-presets'))

    // Built-in has no edit button; custom has edit button
    await expect.element(screen.getByTestId('acl-edit-preset-online_viewer')).not.toBeInTheDocument()
    await expect.element(screen.getByTestId('acl-edit-preset-intern_upload')).toBeVisible()

    await userEvent.click(screen.getByTestId('acl-edit-preset-intern_upload'))
    await expect.element(screen.getByTestId('acl-preset-key-input')).toBeDisabled()
    const nameInput = screen.getByTestId('acl-preset-name-input')
    await userEvent.clear(nameInput)
    await userEvent.fill(nameInput, 'Intern Upload v2')
    await userEvent.click(screen.getByTestId('acl-preset-save-btn'))

    expect(mockUpdateACLPreset).toHaveBeenCalledWith('p-custom', {
      name: 'Intern Upload v2',
      description: '',
      allowCapabilities: ['browse', 'create'],
      denyCapabilities: ['delete'],
    })
  })

  it('supports all_users, RBAC role principals, hydrated names, and Org SCP ceiling explain trace', async () => {
    mockGetSpaceACL.mockResolvedValue({
      spaceId: 'sp-1',
      aclEpoch: 3,
      rules: [
        {
          ruleId: 'r-team-mgr',
          spaceId: 'sp-1',
          targetKind: 'space',
          targetId: 'sp-1',
          principalKind: 'team',
          principalId: 'team-eng',
          principalName: 'Engineering',
          principalSubtitle: 'department',
          includeSubteams: false,
          teamRoleScope: 'manager_and_above',
          effect: 'allow',
          capabilities: ['browse', 'preview'],
          inheritToChildren: true,
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
        },
      ],
    })
    mockExplainACL.mockResolvedValue({
      spaceId: 'sp-1',
      accountId: 'acc-1',
      effective: ['browse', 'preview'],
      traverseOnly: false,
      inheritParent: true,
      ownerTeamImplicitManage: true,
      matchedAllowRules: [],
      matchedDenyRules: [],
      blockedAncestorRules: [],
      blockedByOrgCeilings: [
        {
          teamId: 'team-interns',
          teamName: 'Interns',
          pattern: 'acl:download',
          capabilities: ['download'],
        },
      ],
    } satisfies AdminAPI.ACLExplainResponse)

    const screen = await renderAclPage()
    await expect.element(screen.getByTestId('access-model-banner')).toBeVisible()
    await expect.element(screen.getByText('Engineering (Department)')).toBeVisible()
    await expect.element(screen.getByText('Direct members only')).toBeVisible()

    // Select all_users and submit (verifies P0 authenticated -> all_users fix)
    await userEvent.selectOptions(screen.getByTestId('console-acl-principal-kind'), 'all_users')
    await userEvent.click(screen.getByTestId('console-acl-add-submit'))
    expect(mockCreateACLRule).toHaveBeenCalledWith(
      'sp-1',
      null,
      expect.objectContaining({ principalKind: 'all_users', presetKey: 'online_viewer' }),
    )

    // Select RBAC role principal and submit
    await userEvent.selectOptions(screen.getByTestId('console-acl-principal-kind'), 'role')
    await expect.element(screen.getByTestId('console-acl-principal-role')).toBeVisible()
    await userEvent.selectOptions(
      screen.getByTestId('console-acl-principal-role'),
      'compliance_auditor',
    )
    await userEvent.click(screen.getByTestId('console-acl-add-submit'))
    expect(mockCreateACLRule).toHaveBeenCalledWith(
      'sp-1',
      null,
      expect.objectContaining({
        principalKind: 'role',
        principalId: 'compliance_auditor',
      }),
    )

    // Explain shows Org SCP ceiling trace + owning department leader governance badge
    await userEvent.click(screen.getByTestId('console-acl-explain-btn'))
    await expect.element(screen.getByTestId('acl-explain-org-ceilings')).toBeVisible()
    await expect.element(screen.getByTestId('acl-explain-org-ceilings')).toHaveTextContent('Interns')
    await expect.element(screen.getByTestId('acl-explain-owner-team-badge')).toBeVisible()
  })
})
