import { KanriApiError } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSpacesStore } from '@/stores/spaces'
import { act, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SpaceSwitcher } from '@/features/sidebar/SpaceSwitcher'
import { WorkbenchHomeView } from '@/features/workspace/WorkbenchHomeView'
import * as spacesAPI from '@/lib/api/spaces'
import { fireEvent } from '@testing-library/react'

vi.mock('@/lib/api/templates', () => ({
  listSpaceBlueprints: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/lib/api/activity', () => ({
  listMyActivity: vi.fn().mockResolvedValue([]),
}))

vi.mock('@/features/workspace/ReviewsDueWidget', () => ({
  ReviewsDueWidget: () => null,
}))

const initialSession = useSessionStore.getInitialState()
const initialSpaces = useSpacesStore.getInitialState()

describe('workspace RBAC space creation gating and error mapping', () => {
  beforeEach(() => {
    useSessionStore.setState({
      ...initialSession,
      initialized: true,
      systemState: 'ready',
      profile: {
        accountId: 'user-1',
        uid: 10,
        username: 'alice',
        roles: ['user'],
        createdAt: '2026-05-01T10:00:00Z',
      },
      roleNames: ['user'],
      permissions: [],
      isSuperAdmin: false,
    })
    useSpacesStore.setState({
      ...initialSpaces,
      spaces: [],
      loading: false,
    })
  })

  afterEach(() => {
    useSessionStore.setState(initialSession)
    useSpacesStore.setState(initialSpaces)
  })

  it('denies canCreateSpace by default for regular users and allows when spaces.create or admin.spaces.write is granted', () => {
    expect(useSessionStore.getState().canCreateSpace()).toBe(false)

    useSessionStore.setState({ permissions: ['spaces.create'] })
    expect(useSessionStore.getState().canCreateSpace()).toBe(true)

    useSessionStore.setState({ permissions: ['admin.spaces.write'] })
    expect(useSessionStore.getState().canCreateSpace()).toBe(true)

    useSessionStore.setState({ permissions: [], isSuperAdmin: true })
    expect(useSessionStore.getState().canCreateSpace()).toBe(true)
  })

  it('hides misleading create-space empty-state prompt when regular user lacks spaces.create', async () => {
    const { rerender } = render(
      <MemoryRouter>
        <WorkbenchHomeView />
      </MemoryRouter>,
    )
    await waitFor(() => {
      expect(screen.queryByText(/create a new knowledge space/i)).not.toBeInTheDocument()
    })

    act(() => {
      useSessionStore.setState({ permissions: ['spaces.create'] })
    })
    rerender(
      <MemoryRouter>
        <WorkbenchHomeView />
      </MemoryRouter>,
    )
    expect(await screen.findByText(/create a new knowledge space|创建一个新的资料空间/i)).toBeInTheDocument()
  })

  it('maps spaces.create_forbidden, spaces.user_quota_exceeded, and auth.account_deleted cleanly', () => {
    const forbidden = mapApiError(new KanriApiError(403, 'spaces.create_forbidden', 'raw'))
    expect(forbidden.code).toBe('spaces.create_forbidden')
    expect(forbidden.message.length).toBeGreaterThan(5)

    const quota = mapApiError(new KanriApiError(403, 'spaces.user_quota_exceeded', 'raw'))
    expect(quota.code).toBe('spaces.user_quota_exceeded')

    const deleted = mapApiError(new KanriApiError(403, 'auth.account_deleted', 'raw'))
    expect(deleted.code).toBe('auth.account_deleted')
  })

  it('lets super admin create cross-department co-governed space with orthogonal public access', async () => {
    const createSpy = vi.spyOn(spacesAPI, 'createSpace').mockResolvedValue({
      spaceId: 'sp-cross',
      slug: 'joint-ops',
      name: 'Joint Operations',
      headRevision: 1,
      aclEpoch: 1,
      trashRetentionDays: 30,
      watermarkEnabled: false,
      ownerAccountId: 'user-1',
      ownerTeamId: 'team-sup',
      ownerTeamName: 'Supervision Dept',
      coOwnerTeamIds: ['team-plan'],
      coOwnerTeamNames: ['Planning Dept'],
      publicAccessLevel: 'viewer',
      createdAt: '2026-12-16T00:00:00Z',
      updatedAt: '2026-12-16T00:00:00Z',
      effectiveCapabilities: ['browse', 'preview', 'manage_acl'],
    })

    useSessionStore.setState({ isSuperAdmin: true, permissions: [] })
    useSpacesStore.setState({
      ...initialSpaces,
      spaces: [],
      loading: false,
      createPolicy: {
        canCreateSpace: true,
        isAdminWriter: true,
        allowTeamOwnersCreateSpaces: true,
        allowCrossDepartmentSpaces: true,
        autoProvisionDepartmentSpaceRules: true,
        defaultDepartmentMemberPreset: 'editor',
        defaultPublicAccessPreset: 'none',
        managedTeams: [
          { teamId: 'team-sup', name: 'Supervision Dept', kind: 'department' },
          { teamId: 'team-plan', name: 'Planning Dept', kind: 'department' },
        ],
      },
    })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter>
          <SpaceSwitcher />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    fireEvent.pointerDown(screen.getByTestId('space-switcher-trigger'))
    fireEvent.click(await screen.findByTestId('create-space-trigger'))

    fireEvent.change(screen.getByLabelText(/Space Name|空间名称/i), {
      target: { value: 'Joint Operations' },
    })
    fireEvent.change(screen.getByLabelText(/Slug|标识/i), {
      target: { value: 'joint-ops' },
    })
    fireEvent.click(screen.getByTestId('space-ownership-mode-co_governed'))
    fireEvent.change(screen.getByTestId('space-owner-team-select'), {
      target: { value: 'team-sup' },
    })
    fireEvent.click(screen.getByTestId('space-co-owner-team-team-plan'))
    fireEvent.change(screen.getByTestId('space-public-access-select'), {
      target: { value: 'viewer' },
    })

    fireEvent.submit(screen.getByTestId('space-public-access-select').closest('form')!)

    await waitFor(() => {
      expect(createSpy).toHaveBeenCalledWith(
        expect.objectContaining({
          slug: 'joint-ops',
          ownerTeamId: 'team-sup',
          coOwnerTeamIds: ['team-plan'],
          publicAccessPreset: 'viewer',
        }),
      )
    })
    createSpy.mockRestore()
  })
})
