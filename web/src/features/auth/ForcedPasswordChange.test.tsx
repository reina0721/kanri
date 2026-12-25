import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@kanri/design-system/office'
import * as authAPI from '@/lib/api/auth'
import { KanriApiError } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import LoginForm from './LoginForm'

vi.mock('@/lib/api/auth', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/auth')>()
  return {
    ...actual,
    login: vi.fn(),
    completeForcedPasswordChange: vi.fn(),
    get2FAStatusByEmail: vi.fn().mockResolvedValue({ enabled: false }),
  }
})

describe('LoginForm forced password change & account-status errors', () => {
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
          ssoEnabled: false,
          forceSsoLogin: false,
          passwordMinLength: 8,
        },
      },
    }))
  })

  it('transitions to inline password-change view on 403 accounts.password_change_required and submits new password', async () => {
    vi.mocked(authAPI.login).mockRejectedValueOnce(
      new KanriApiError(
        403,
        'accounts.password_change_required',
        'Password change required',
        { changeToken: 'pwd_test_tok_123' },
      ),
    )
    vi.mocked(authAPI.completeForcedPasswordChange).mockResolvedValueOnce({ changed: true })

    const user = userEvent.setup()
    render(
      <TooltipProvider>
        <MemoryRouter>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )

    await user.type(screen.getByTestId('login-identifier'), 'alice@kanri.test')
    await user.type(screen.getByTestId('login-password'), 'TempPass123!')
    await user.click(screen.getByTestId('login-submit'))

    await waitFor(() => {
      expect(screen.getByTestId('web-force-pwd-change-form')).toBeInTheDocument()
    })

    await user.type(screen.getByTestId('web-force-new-password'), 'NewStrongPass999!')
    await user.type(screen.getByTestId('web-force-confirm-password'), 'NewStrongPass999!')
    await user.click(screen.getByTestId('web-force-pwd-submit'))

    await waitFor(() => {
      expect(authAPI.completeForcedPasswordChange).toHaveBeenCalledWith({
        changeToken: 'pwd_test_tok_123',
        newPassword: 'NewStrongPass999!',
      })
    })
    await waitFor(() => {
      expect(screen.queryByTestId('web-force-pwd-change-form')).not.toBeInTheDocument()
    })
  })

  it('maps account governance error codes cleanly', () => {
    const codes = [
      'accounts.account_banned',
      'accounts.account_locked',
      'accounts.account_deactivating',
      'accounts.account_memorialized',
      'accounts.password_change_required',
      'accounts.password_unchanged',
    ]
    for (const code of codes) {
      const mapped = mapApiError(new KanriApiError(403, code, 'fallback'))
      expect(mapped.code).toBe(code)
      expect(mapped.message.length).toBeGreaterThan(0)
    }
  })
})
