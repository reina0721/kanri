import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { userEvent } from 'vitest/browser'
import { cleanup, render } from 'vitest-browser-react'
import { http, KanriAdminError } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { UserDetailSheet } from './user-detail-sheet'

const adapter = http.defaults.adapter
const initial = useAuthStore.getInitialState()
const employee = { accountId: 'employee', uid: 22, username: 'employee' }
const elevated = vi.fn()
const sendCode = vi.fn()
const resetFactor = vi.fn()
const updated = vi.fn()

async function openSecurity() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const screen = await render(
    <QueryClientProvider client={client}>
      <UserDetailSheet user={employee} open onOpenChange={vi.fn()} onUpdated={updated} />
    </QueryClientProvider>,
  )
  await userEvent.click(screen.getByRole('tab', { name: i18n.t('users.detail.securityTab') }))
  return screen
}

describe('employee two-step verification reset', () => {
  beforeEach(async () => {
    vi.resetAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({ ...initial, isSuperAdmin: true, profile: { accountId: 'admin', uid: 11, username: 'admin' } })
    http.defaults.adapter = async (request) => {
      const body = request.data && JSON.parse(request.data)
      let data: unknown
      switch (request.url) {
        case '/api/v1/admin/runtime-config/security.login': data = { values: {} }; break
        case '/api/v1/admin/users/22/sessions': data = { items: [] }; break
        case '/api/v1/auth/elevated-bearer': data = elevated(body); break
        case '/api/v1/me/2fa': data = { enabled: true, method: 'email' }; break
        case '/api/v1/me/2fa/email-codes': data = sendCode(body); break
        case '/api/v1/admin/users/22/2fa/reset': data = resetFactor(request.headers.Authorization, body); break
        default: throw new Error(`Unexpected request ${request.url}`)
      }
      return { data: { data }, status: 200, statusText: 'OK', headers: {}, config: request }
    }
  })
  afterEach(async () => {
    await cleanup()
    http.defaults.adapter = adapter
    useAuthStore.setState(initial)
  })

  it('requires elevation and explicit confirmation for the selected employee', async () => {
    resetFactor.mockImplementationOnce(() => { throw new KanriAdminError(503, 'unavailable', 'Retry') })
      .mockReturnValue({ reset: true })
    elevated.mockImplementationOnce(() => { throw new KanriAdminError(403, 'accounts.mfa_code_required', 'Verification required') })
      .mockReturnValue({ token: 'test-elevated', expiresAt: new Date(Date.now() + 900000).toISOString() })
    const screen = await openSecurity()
    const reset = screen.getByRole('button', { name: i18n.t('factorRecovery.reset'), exact: true })
    await expect.element(reset).toBeDisabled()
    await userEvent.click(screen.getByTestId('elevated-unlock-trigger'))
    await userEvent.fill(screen.getByTestId('elevated-password-input'), 'test password')
    await userEvent.click(screen.getByTestId('elevated-submit-btn'))
    await userEvent.click(screen.getByRole('button', { name: i18n.t('factorRecovery.send') }))
    expect(sendCode).toHaveBeenCalledWith({ purpose: 'step-up' })
    await userEvent.fill(screen.getByLabelText(i18n.t('factorRecovery.code')), '012345')
    await userEvent.click(screen.getByTestId('elevated-submit-btn'))
    expect(elevated).toHaveBeenLastCalledWith({ password: 'test password', verificationCode: '012345' })
    await userEvent.click(reset)
    const dialog = screen.getByRole('alertdialog')
    await expect.element(dialog).toHaveTextContent(employee.username)
    await userEvent.click(dialog.getByRole('button', { name: i18n.t('common.cancel') }))
    expect(resetFactor).not.toHaveBeenCalled()
    await userEvent.click(reset)
    await userEvent.click(dialog.getByRole('button', { name: i18n.t('common.confirm') }))
    expect(resetFactor).toHaveBeenCalledExactlyOnceWith('Bearer test-elevated', { requestId: expect.stringMatching(/^[\da-f-]{36}$/i) })
    await userEvent.click(dialog.getByRole('button', { name: i18n.t('common.confirm') }))
    expect(resetFactor.mock.calls[1]).toEqual(resetFactor.mock.calls[0])
    await expect.poll(() => updated.mock.calls.length).toBe(1)
  })

  it.each(['own account', 'regular administrator'])('hides reset for %s', async (reason) => {
    if (reason === 'own account') useAuthStore.setState({ profile: employee })
    else useAuthStore.setState({ isSuperAdmin: false })
    const screen = await openSecurity()
    await expect.element(screen.getByRole('button', { name: i18n.t('factorRecovery.reset') })).not.toBeInTheDocument()
    expect(resetFactor).not.toHaveBeenCalled()
  })
})
