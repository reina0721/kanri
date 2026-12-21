import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { RbacPage } from '@/features/rbac'
import { TeamsPage } from './index'

const initialAuth = useAuthStore.getInitialState()

const mockListTeamsPaged = vi.fn()
const mockListTeamMembersPaged = vi.fn()
const mockGetTeamEffectiveRoles = vi.fn()
const mockGetTeamDeleteImpact = vi.fn()
const mockGetTeamACLSummary = vi.fn()
const mockUpdateTeam = vi.fn()
const mockListRbacRolesPaged = vi.fn()
const mockListRbacRoles = vi.fn()
const mockListRbacPermissionsPaged = vi.fn()
const mockListRbacTemplates = vi.fn()
const mockListRbacTeamBindingsPaged = vi.fn()
const mockExplainUserRbac = vi.fn()
const mockGetRuntimeConfigNamespace = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listTeamsPaged: (...args: unknown[]) => mockListTeamsPaged(...args),
    listTeamMembersPaged: (...args: unknown[]) => mockListTeamMembersPaged(...args),
    getTeamEffectiveRoles: (...args: unknown[]) => mockGetTeamEffectiveRoles(...args),
    getTeamDeleteImpact: (...args: unknown[]) => mockGetTeamDeleteImpact(...args),
    getTeamACLSummary: (...args: unknown[]) => mockGetTeamACLSummary(...args),
    updateTeam: (...args: unknown[]) => mockUpdateTeam(...args),
    listRbacRolesPaged: (...args: unknown[]) => mockListRbacRolesPaged(...args),
    listRbacRoles: () => mockListRbacRoles(),
    listRbacPermissionsPaged: (...args: unknown[]) => mockListRbacPermissionsPaged(...args),
    listRbacTemplates: () => mockListRbacTemplates(),
    listRbacTeamBindingsPaged: (...args: unknown[]) => mockListRbacTeamBindingsPaged(...args),
    explainUserRbac: (...args: unknown[]) => mockExplainUserRbac(...args),
    getRuntimeConfigNamespace: (...args: unknown[]) => mockGetRuntimeConfigNamespace(...args),
  }
})

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return <QueryClientProvider client={qc}>{ui}</QueryClientProvider>
}

describe('Teams & Unified RBAC Governance UI', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      ...initialAuth,
      isSuperAdmin: true,
      permissions: ['admin.teams.read', 'admin.teams.write', 'admin.rbac.roles.read', 'admin.rbac.users.write'],
    })
  })

  it('fixes organization kind badge, hydrates member identities, and renders RBAC SCP + Delete Impact', async () => {
    const orgTeam: AdminAPI.Team = {
      teamId: 'team-hq',
      slug: 'acme-hq',
      name: 'Acme HQ',
      kind: 'organization',
      ancestorTeamIds: [],
      leadAccountId: 'acc-alice',
      deniedRbacPermissions: ['admin.users.purge'],
      memberCount: 1,
      createdAt: '2026-12-01T00:00:00Z',
      updatedAt: '2026-12-01T00:00:00Z',
    }
    mockListTeamsPaged.mockResolvedValue({
      items: [orgTeam],
      page: { page: 1, pageSize: 50, total: 1, hasMore: false },
    })
    mockListTeamMembersPaged.mockResolvedValue({
      items: [
        {
          teamId: 'team-hq',
          accountId: 'acc-alice',
          role: 'owner',
          uid: 1001,
          username: 'alice',
          nickname: 'Alice Chen',
          email: 'alice@acme.test',
          addedAt: '2026-12-01T00:00:00Z',
        },
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockGetTeamEffectiveRoles.mockResolvedValue({
      teamId: 'team-hq',
      teamName: 'Acme HQ',
      roleBoundProtected: true,
      directBindings: [
        {
          bindingId: 'bind-1',
          teamId: 'team-hq',
          teamName: 'Acme HQ',
          roleId: 'role-dept',
          roleName: 'dept_delegated_admin',
          includeSubteams: true,
          memberRoles: ['owner', 'manager'],
          scopeKind: 'managed_teams',
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        },
      ],
      inheritedBindings: [],
    })
    mockGetTeamDeleteImpact.mockResolvedValue({
      teamId: 'team-hq',
      teamName: 'Acme HQ',
      childTeamCount: 2,
      memberCount: 1,
      rbacBindingsCount: 1,
      aclRuleCount: 3,
      canDelete: false,
      blocks: ['teams.has_children'],
    })
    mockGetTeamACLSummary.mockResolvedValue({
      teamId: 'team-hq',
      directRules: [],
      inheritedRules: [],
      spaceIds: [],
    })

    const screen = await render(wrap(<TeamsPage initialTeamId='team-hq' />))

    // 1. Organization kind badge must show "Organization", not "Group"
    await expect.element(screen.getByTestId('team-detail-kind-badge')).toHaveTextContent('Organization')
    // 2. Member row must render hydrated name & email instead of raw UUID
    await expect.element(screen.getByTestId('team-member-row-acc-alice')).toHaveTextContent('Alice Chen (@alice)')
    await expect.element(screen.getByTestId('team-member-row-acc-alice')).toHaveTextContent('alice@acme.test')

    // 3. Switch to RBAC tab and verify role-bound anti-escalation banner & SCP pattern
    await screen.getByTestId('team-tab-rbac').click()
    await expect.element(screen.getByTestId('team-role-bound-banner')).toBeVisible()
    await expect.element(screen.getByText('dept_delegated_admin')).toBeVisible()
    await expect.element(screen.getByText('admin.users.purge', { exact: true })).toBeVisible()

    // 4. Delete button opens Delete Impact dialog with blast-radius counts and disabled confirm button
    await screen.getByTestId('team-delete-acme-hq').click()
    await expect.element(screen.getByTestId('team-delete-confirm-btn')).toBeDisabled()
  })

  it('collapses child and grandchild teams cleanly instead of promoting them to root depth', async () => {
    const hq = {
      teamId: 'team-hq',
      name: 'Acme HQ',
      slug: 'acme-hq',
      kind: 'organization' as const,
      memberCount: 2,
      ancestorTeamIds: [],
    }
    const eng = {
      teamId: 'team-eng',
      name: 'Engineering',
      slug: 'eng',
      kind: 'department' as const,
      parentTeamId: 'team-hq',
      ancestorTeamIds: ['team-hq'],
      memberCount: 5,
    }
    const qa = {
      teamId: 'team-qa',
      name: 'QA Squad',
      slug: 'qa',
      kind: 'group' as const,
      parentTeamId: 'team-eng',
      ancestorTeamIds: ['team-hq', 'team-eng'],
      memberCount: 2,
    }
    mockListTeamsPaged.mockResolvedValue({
      items: [hq, eng, qa],
      page: { page: 1, pageSize: 50, total: 3, hasMore: false },
    })
    mockListTeamMembersPaged.mockResolvedValue({
      items: [],
      page: { page: 1, pageSize: 20, total: 0, hasMore: false },
    })

    const screen = await render(wrap(<TeamsPage />))

    await expect.element(screen.getByTestId('team-item-acme-hq')).toBeVisible()
    await expect.element(screen.getByTestId('team-item-eng')).toBeVisible()
    await expect.element(screen.getByTestId('team-item-qa')).toBeVisible()

    // Collapse HQ -> both Engineering and QA Squad must disappear completely
    await screen.getByTestId('team-toggle-acme-hq').click()
    await expect.element(screen.getByTestId('team-item-acme-hq')).toBeVisible()
    await expect.element(screen.getByTestId('team-item-eng')).not.toBeInTheDocument()
    await expect.element(screen.getByTestId('team-item-qa')).not.toBeInTheDocument()

    // Re-expand HQ -> both children return in hierarchy
    await screen.getByTestId('team-toggle-acme-hq').click()
    await expect.element(screen.getByTestId('team-item-eng')).toBeVisible()
    await expect.element(screen.getByTestId('team-item-qa')).toBeVisible()
  })

  it('renders RBAC backend templates, counts, Team Bindings, and Explain diagnostics with SCP deny', async () => {
    mockGetRuntimeConfigNamespace.mockResolvedValue({
      namespace: 'security.rbac',
      values: { requireElevatedBearerForRbacMutations: false },
    })
    mockListRbacTemplates.mockResolvedValue([
      {
        key: 'dept_delegated_admin',
        name: 'dept_delegated_admin',
        category: 'governance',
        permissions: ['admin.users.read', 'admin.teams.read'],
      },
    ])
    mockListRbacRolesPaged.mockResolvedValue({
      items: [
        {
          roleId: 'role-1',
          name: 'dept_delegated_admin',
          permissions: ['admin.users.read'],
          effectivePermissions: ['admin.users.read', 'admin.teams.read'],
          parentRoleIds: ['role-base'],
          assignedUserCount: 3,
          assignedTeamCount: 2,
          createdAt: '2026-12-01T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        },
      ],
      page: { page: 1, pageSize: 20, total: 1, hasMore: false },
    })
    mockListRbacRoles.mockResolvedValue([])
    mockListRbacPermissionsPaged.mockResolvedValue({
      items: [],
      page: { page: 1, pageSize: 50, total: 0, hasMore: false },
    })
    mockListRbacTeamBindingsPaged.mockResolvedValue({
      items: [],
      page: { page: 1, pageSize: 20, total: 0, hasMore: false },
    })
    mockExplainUserRbac.mockResolvedValue({
      accountId: 'acc-mgr',
      uid: 42,
      email: 'mgr@acme.test',
      isSuperAdmin: false,
      directRoles: [],
      inheritedTeamRoles: [
        {
          bindingId: 'bind-1',
          teamId: 'team-eng',
          teamName: 'Engineering',
          roleId: 'role-1',
          roleName: 'dept_delegated_admin',
          includeSubteams: true,
          memberRoles: ['owner'],
          scopeKind: 'managed_teams',
        },
      ],
      inheritedRoleChain: [{ childRoleName: 'dept_delegated_admin', parentRoleName: 'base_reader' }],
      effectiveRoleNames: ['dept_delegated_admin', 'base_reader'],
      effectivePermissions: [
        {
          code: 'admin.users.read',
          sources: [{ sourceKind: 'team', roleName: 'dept_delegated_admin', teamName: 'Engineering' }],
        },
      ],
      deniedByOrgCeiling: [
        {
          teamId: 'team-eng',
          teamName: 'Engineering',
          pattern: 'admin.users.purge',
          permission: 'admin.users.purge',
        },
      ],
      expiredGrants: [],
      sodConflicts: [{ roleA: 'auditor', roleB: 'operator' }],
      targetPermission: 'admin.users.purge',
      targetAllowed: false,
      targetSources: [],
      targetDeniedBy: [
        {
          teamId: 'team-eng',
          teamName: 'Engineering',
          pattern: 'admin.users.purge',
          permission: 'admin.users.purge',
        },
      ],
    })

    const screen = await render(
      wrap(<RbacPage initialTab='explain' initialExplainUid={42} initialExplainPerm='admin.users.purge' />),
    )

    await expect.element(screen.getByTestId('rbac-explain-verdict')).toHaveTextContent('DENIED')
    await expect.element(screen.getByTestId('rbac-explain-result')).toHaveTextContent('auditor ⚔ operator')
    await expect.element(screen.getByTestId('rbac-explain-result')).toHaveTextContent('dept_delegated_admin → base_reader')

    await screen.getByTestId('rbac-tab-roles').click()
    await expect.element(screen.getByTestId('rbac-template-dept_delegated_admin')).toBeVisible()
    await expect.element(screen.getByTestId('rbac-role-card-dept_delegated_admin')).toHaveTextContent('3 user(s)')
    await expect.element(screen.getByTestId('rbac-role-card-dept_delegated_admin')).toHaveTextContent('2 team(s)')
  })
})
