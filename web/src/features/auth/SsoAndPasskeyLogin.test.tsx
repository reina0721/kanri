import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@kanri/design-system/office'
import * as passkeysAPI from '@/lib/api/passkeys'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import LoginForm from './LoginForm'

vi.mock('@/lib/api/passkeys', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/passkeys')>()
  return {
    ...actual,
    isPasskeySupported: vi.fn(() => true),
    loginWithPasskey: vi.fn(),
    loginWithLdap: vi.fn(),
  }
})

describe('LoginForm Enterprise SSO & Passkeys', () => {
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
      profile: null,
      refreshMe: vi.fn().mockResolvedValue(undefined),
    })
    useSiteConfigStore.setState((s) => ({
      config: {
        ...s.config,
        auth: {
          ...s.config.auth,
          ssoEnabled: true,
          forceSsoLogin: true,
          ldapEnabled: true,
          passkeysEnabled: true,
          ssoProviders: [
            { providerId: 'okta-prod', kind: 'oidc', preset: 'okta', name: 'Okta Enterprise' },
          ],
        },
      },
    }))
    vi.mocked(passkeysAPI.isPasskeySupported).mockReturnValue(true)
    vi.mocked(passkeysAPI.loginWithPasskey).mockResolvedValue({
      accountId: 'acc-1',
      uid: 1001,
      sessionId: 'sess-1',
      factor: 'passkey',
      expiresAt: new Date(Date.now() + 3600_000).toISOString(),
    })
  })

  it('renders SSO provider buttons, hides local form under forceSsoLogin until fallback toggle, and triggers Passkey sign-in', async () => {
    const user = userEvent.setup()
    render(
      <TooltipProvider>
        <MemoryRouter>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(screen.getByTestId('login-sso-okta-prod')).toBeInTheDocument()
    expect(screen.getByTestId('login-force-sso-banner')).toBeInTheDocument()
    expect(screen.queryByTestId('login-identifier')).not.toBeInTheDocument()

    // Trigger Passkey sign-in
    await user.click(screen.getByTestId('login-passkey-btn'))
    await waitFor(() => {
      expect(passkeysAPI.loginWithPasskey).toHaveBeenCalled()
    })

    // Reveal break-glass fallback + LDAP tab
    await user.click(screen.getByTestId('login-show-fallback-btn'))
    expect(screen.getByTestId('login-identifier')).toBeInTheDocument()
    expect(screen.getByTestId('login-ldap-tab')).toBeInTheDocument()
  })

  it('hides Passkey sign-in button when WebAuthn is unsupported', () => {
    vi.mocked(passkeysAPI.isPasskeySupported).mockReturnValue(false)
    render(
      <TooltipProvider>
        <MemoryRouter>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(screen.getByTestId('login-sso-okta-prod')).toBeInTheDocument()
    expect(screen.queryByTestId('login-passkey-btn')).not.toBeInTheDocument()
  })
})
