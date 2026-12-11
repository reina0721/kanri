import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { UsersPage } from './index'

const mockListAdminUsers = vi.fn()

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminUsers: (...args: unknown[]) => mockListAdminUsers(...args),
    listRbacRoles: async () => [],
  }
})

describe('UsersPage MFA column & status filters', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    mockListAdminUsers.mockResolvedValue({
      items: [
        {
          accountId: 'acc-1',
          uid: 1001,
          email: 'totp@kanri.local',
          username: 'totpuser',
          authenticatorType: 'totp',
          mfaEnabled: true,
        },
        {
          accountId: 'acc-2',
          uid: 1002,
          email: 'mail@kanri.local',
          username: 'mailuser',
          authenticatorType: 'email',
          mfaEnabled: true,
        },
        {
          accountId: 'acc-3',
          uid: 1003,
          email: 'nomfa@kanri.local',
          username: 'nomfauser',
          authenticatorType: 'none',
          mfaEnabled: false,
        },
      ] satisfies AdminAPI.UserProfile[],
      page: { page: 1, pageSize: 20, total: 3, hasMore: false },
    })
  })

  it('displays TOTP, Email, and Disabled MFA badges and queries mfa_enabled / mfa_disabled filters', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={qc}>
        <UsersPage />
      </QueryClientProvider>,
    )

    await expect.element(screen.getByTestId('user-mfa-totpuser')).toHaveTextContent('TOTP')
    await expect.element(screen.getByTestId('user-mfa-mailuser')).toHaveTextContent('Email')
    await expect.element(screen.getByTestId('user-mfa-nomfauser')).toHaveTextContent('Disabled')

    await userEvent.click(screen.getByRole('button', { name: 'MFA Enabled' }))
    expect(mockListAdminUsers).toHaveBeenLastCalledWith(
      expect.objectContaining({ status: 'mfa_enabled' }),
    )

    await userEvent.click(screen.getByRole('button', { name: 'MFA Disabled' }))
    expect(mockListAdminUsers).toHaveBeenLastCalledWith(
      expect.objectContaining({ status: 'mfa_disabled' }),
    )
  })
})
