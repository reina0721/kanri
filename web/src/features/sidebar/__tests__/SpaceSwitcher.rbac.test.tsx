import { KanriApiError } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSpacesStore } from '@/stores/spaces'
import { act, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { WorkbenchHomeView } from '@/features/workspace/WorkbenchHomeView'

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
})
