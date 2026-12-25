import { TooltipProvider } from '@kanri/design-system/office'
import LoginForm from '@/features/auth/LoginForm'
import * as authAPI from '@/lib/api/auth'
import { KanriApiError } from '@/lib/api/client'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import i18n from '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { toast } from 'sonner'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const insecureContextMock = vi.hoisted(() => ({ value: false }))
vi.mock('@/lib/sessionTransport', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/sessionTransport')>()
  return {
    ...actual,
    isBrowserInsecureForSecureCookie: () => insecureContextMock.value,
    shouldWarnInsecureHttpSession: (secure?: boolean) =>
      secure !== false && insecureContextMock.value,
  }
})

vi.mock('@/lib/api/auth', () => ({
  login: vi.fn(),
  getMe: vi.fn(),
  getMyPermissions: vi.fn().mockResolvedValue({ roleNames: ['user'], permissions: [], isSuperAdmin: false }),
  get2FAStatusByEmail: vi.fn().mockResolvedValue({ enabled: false }),
  sendEmailVerificationCode: vi.fn(),
  requestMagicLink: vi.fn(),
}))

describe('LoginForm dynamic config & auth modes', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    insecureContextMock.value = false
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
    useSessionStore.setState({ profile: null, sessionCookieSecure: true })
    useSiteConfigStore.setState({
      config: structuredClone(DEFAULT_PUBLIC_SITE_CONFIG),
      loaded: true,
      loading: false,
    })
  })

  it('renders dynamic site branding and hides Magic Link tab when disabled', () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.siteName = 'Acme Knowledge Hub'
    cfg.siteTagline = 'Working together'
    cfg.customFooterText = 'Member services'
    cfg.logoUrl = '/brand.svg'
    cfg.supportEmail = 'member@example.test'
    cfg.auth.allowMagicLinkLogin = false
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    render(
      <TooltipProvider>
        <MemoryRouter>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(screen.getByRole('heading', { name: /Acme Knowledge Hub/ })).toBeInTheDocument()
    expect(screen.getByRole('img', { name: cfg.siteName })).toHaveAttribute('src', cfg.logoUrl)
    expect(screen.getByText(cfg.siteTagline)).toBeVisible()
    expect(screen.getByText(cfg.customFooterText)).toBeVisible()
    expect(screen.getByRole('link', { name: cfg.supportEmail })).toHaveAttribute('href', 'mailto:' + cfg.supportEmail)
    expect(screen.queryByRole('tab', { name: /Email Link|邮箱快捷登录/i })).not.toBeInTheDocument()
  })

  it('shows Magic Link tab when siteConfig.auth.allowMagicLinkLogin is true', () => {
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.auth.allowMagicLinkLogin = true
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })

    render(
      <TooltipProvider>
        <MemoryRouter>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(screen.getByRole('tab', { name: /Email Login Link|邮箱快捷登录/i })).toBeInTheDocument()
    expect(authAPI.login).not.toHaveBeenCalled()
  })

  it('surfaces cookie-rejection diagnosis without redirecting when login succeeds but getMe returns 401', async () => {
    await i18n.changeLanguage('en')
    insecureContextMock.value = true
    const errorSpy = vi.spyOn(toast, 'error').mockImplementation(() => '')
    vi.mocked(authAPI.login).mockResolvedValueOnce({
      accountId: 'a1',
      uid: 1,
      sessionId: 's1',
      expiresAt: '2026-12-31T00:00:00Z',
    })
    vi.mocked(authAPI.getMe).mockRejectedValueOnce(
      new KanriApiError(401, 'auth.unauthenticated', 'Authentication is required to access this resource.'),
    )

    const user = userEvent.setup()
    render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/login']}>
          <Routes>
            <Route path="/login" element={<LoginForm />} />
            <Route path="/" element={<div data-testid="home-route">Home</div>} />
          </Routes>
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(screen.getByTestId('insecure-http-session-alert')).toBeInTheDocument()
    await user.type(screen.getByTestId('login-identifier'), 'employee')
    await user.type(screen.getByTestId('login-password'), 'StrongPass123!')
    await user.click(screen.getByTestId('login-submit'))

    expect(authAPI.login).toHaveBeenCalledOnce()
    expect(authAPI.getMe).toHaveBeenCalledOnce()
    expect(screen.queryByTestId('home-route')).not.toBeInTheDocument()
    expect(errorSpy).toHaveBeenCalledWith(i18n.t('auth.sessionCookieRejectedInsecureHttp', { ns: 'kanri' }))
    errorSpy.mockRestore()
  })

  it('hides the insecure HTTP alert when backend reports sessionCookieSecure=false', () => {
    insecureContextMock.value = true
    useSessionStore.setState({ profile: null, sessionCookieSecure: false })

    render(
      <TooltipProvider>
        <MemoryRouter>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(screen.queryByTestId('insecure-http-session-alert')).not.toBeInTheDocument()
  })
})
