import { TooltipProvider } from '@/components/ui/tooltip'
import LoginForm from '@/features/auth/LoginForm'
import * as authAPI from '@/lib/api/auth'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/auth', () => ({
  login: vi.fn(),
  get2FAStatusByEmail: vi.fn().mockResolvedValue({ enabled: false }),
  sendEmailVerificationCode: vi.fn(),
  requestMagicLink: vi.fn(),
}))

describe('LoginForm dynamic config & auth modes', () => {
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
    useSessionStore.setState({ profile: null })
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
})
