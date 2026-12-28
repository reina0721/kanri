import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { useAuthStore } from '@/stores/auth-store'
import { AuthenticatedLayout } from './authenticated-layout'

const navigate = vi.hoisted(() => vi.fn())
const mockLocation = vi.hoisted(() => ({
  pathname: '/users',
  searchStr: '?tab=active',
  hash: '',
}))

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
  useLocation: () => mockLocation,
  Outlet: () => null,
}))

const initialState = useAuthStore.getInitialState()

describe('AuthenticatedLayout redirect guard', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    useAuthStore.setState({
      ...initialState,
      initialized: true,
      bootstrapped: true,
      backendUnreachable: false,
      setupStatus: {
        configured: true,
        mode: 'running',
        isLoopbackRequest: true,
        requiresSetupToken: false,
      },
      profile: null,
    })
  })

  afterEach(async () => {
    await cleanup()
    useAuthStore.setState(initialState)
  })

  it('redirects unauthenticated users on protected routes to /sign-in with redirect param', async () => {
    mockLocation.pathname = '/users'
    mockLocation.searchStr = '?tab=active'
    mockLocation.hash = ''

    await render(<AuthenticatedLayout />)

    expect(navigate).toHaveBeenCalledTimes(1)
    expect(navigate).toHaveBeenCalledWith({
      to: '/sign-in',
      search: { redirect: '/users?tab=active' },
      replace: true,
    })
  })

  it('does not redirect or nest redirect params when location is already /sign-in', async () => {
    mockLocation.pathname = '/sign-in'
    mockLocation.searchStr = '?redirect=%2Fsign-in'
    mockLocation.hash = ''

    await render(<AuthenticatedLayout />)

    expect(navigate).not.toHaveBeenCalled()
  })

  it('renders the workspace layout skeleton while bootstrap has not initialized', async () => {
    useAuthStore.setState({
      ...initialState,
      initialized: false,
      loading: true,
      profile: null,
      auth: {
        ...initialState.auth,
        bootstrap: vi.fn().mockResolvedValue(undefined),
      },
    })

    const screen = await render(<AuthenticatedLayout />)

    await expect.element(screen.getByTestId('console-bootstrap-skeleton')).toBeVisible()
    expect(navigate).not.toHaveBeenCalled()
  })
})
