import { TooltipProvider } from '@kanri/design-system/office'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import DesktopAuthorizePage from '../DesktopAuthorizePage'
import * as desktopAuthAPI from '@/lib/api/desktopAuth'
import * as syncClientsAPI from '@/lib/api/syncClients'
import { useSessionStore } from '@/stores/session'

vi.mock('@/lib/api/desktopAuth')
vi.mock('@/lib/api/syncClients')

function renderAt(path: string) {
  return render(
    <TooltipProvider>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/auth/desktop" element={<DesktopAuthorizePage />} />
          <Route path="/" element={<div data-testid="workspace-home">Home</div>} />
        </Routes>
      </MemoryRouter>
    </TooltipProvider>,
  )
}

describe('DesktopAuthorizePage', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    Object.defineProperty(window, 'matchMedia', {
      writable: true,
      value: vi.fn().mockImplementation((query: string) => ({
        matches: false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    })
    useSessionStore.setState({
      initialized: true,
      profile: {
        accountId: 'acc-1',
        uid: 10001,
        username: 'alice',
        nickname: 'Alice',
        email: 'alice@example.com',
        role: 'member',
      } as never,
    })
    vi.mocked(syncClientsAPI.listPATScopes).mockResolvedValue([
      { scope: 'sync:pull', description: 'Desktop Sync Pull' },
      { scope: 'sync:push', description: 'Desktop Sync Push' },
    ])
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('shows missing session error when query param is absent (negative control)', async () => {
    renderAt('/auth/desktop')
    expect(await screen.findByTestId('desktop-auth-error')).toBeTruthy()
    expect(desktopAuthAPI.getDesktopAuthSession).not.toHaveBeenCalled()
  })

  it('renders device metadata and scopes and completes approval with manual code fallback', async () => {
    vi.mocked(desktopAuthAPI.getDesktopAuthSession).mockResolvedValue({
      sessionId: 'sess-123',
      deviceName: 'Alice-ThinkPad',
      platform: 'windows',
      osVersion: 'Windows 11 24H2',
      arch: 'amd64',
      appVersion: '0.1.0',
      scopes: ['sync:pull', 'sync:push'],
      status: 'pending',
      hasCallback: false,
      expiresAt: Date.now() + 300_000,
    })
    vi.mocked(desktopAuthAPI.approveDesktopAuthSession).mockResolvedValue({
      sessionId: 'sess-123',
      status: 'approved',
      manualCode: 'one-time-code-xyz',
      expiresAt: Date.now() + 300_000,
    })

    const user = userEvent.setup()
    renderAt('/auth/desktop?session=sess-123')

    expect(await screen.findByText('Alice-ThinkPad')).toBeTruthy()
    expect(screen.getByText('sync:pull')).toBeTruthy()
    expect(screen.getByText('sync:push')).toBeTruthy()

    await user.click(screen.getByTestId('desktop-auth-approve'))

    await waitFor(() => {
      expect(desktopAuthAPI.approveDesktopAuthSession).toHaveBeenCalledWith('sess-123')
    })
    expect(await screen.findByTestId('desktop-auth-manual-code')).toHaveTextContent(
      'one-time-code-xyz',
    )
  })

  it('handles explicit denial cleanly', async () => {
    vi.mocked(desktopAuthAPI.getDesktopAuthSession).mockResolvedValue({
      sessionId: 'sess-456',
      deviceName: 'Workstation-02',
      platform: 'windows',
      scopes: ['sync:pull'],
      status: 'pending',
      hasCallback: true,
      expiresAt: Date.now() + 300_000,
    })
    vi.mocked(desktopAuthAPI.denyDesktopAuthSession).mockResolvedValue({
      sessionId: 'sess-456',
      status: 'denied',
    })

    const user = userEvent.setup()
    renderAt('/auth/desktop?session=sess-456')

    expect(await screen.findByText('Workstation-02')).toBeTruthy()
    await user.click(screen.getByTestId('desktop-auth-deny'))

    await waitFor(() => {
      expect(desktopAuthAPI.denyDesktopAuthSession).toHaveBeenCalledWith('sess-456')
    })
    expect(screen.queryByTestId('desktop-auth-approve')).toBeNull()
  })
})
