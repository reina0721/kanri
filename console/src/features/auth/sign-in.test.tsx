import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { userEvent } from 'vitest/browser'
import { cleanup, render } from 'vitest-browser-react'
import { http, KanriAdminError } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { SignInPage } from './sign-in'

const insecureContextMock = vi.hoisted(() => ({ value: false }))
vi.mock('@/lib/session-transport', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/session-transport')>()
  return {
    ...actual,
    isBrowserInsecureForSecureCookie: () => insecureContextMock.value,
    shouldWarnInsecureHttpSession: (secure?: boolean) =>
      secure !== false && insecureContextMock.value,
  }
})

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...await importOriginal<typeof import('@tanstack/react-router')>(),
  useNavigate: () => navigate,
}))

const adapter = http.defaults.adapter
const state = useAuthStore.getInitialState()
const refresh = vi.fn()
const login = vi.fn()
const sendEmail = vi.fn()
const prepare = vi.fn()
const confirm = vi.fn()
let mailAvailable = true

async function openSignIn() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const screen = await render(<QueryClientProvider client={client}><SignInPage /></QueryClientProvider>)
  await userEvent.fill(screen.getByTestId('console-login-identifier'), 'employee')
  await userEvent.fill(screen.getByTestId('console-login-password'), 'test password')
  await userEvent.click(screen.getByTestId('console-login-submit'))
  return screen
}

describe('two-step sign-in', () => {
  beforeEach(async () => {
    vi.resetAllMocks()
    insecureContextMock.value = false
    mailAvailable = true
    prepare.mockReturnValue({ sent: true, cooldownSeconds: 30, expiresInSeconds: 180 })
    await i18n.changeLanguage('en')
    useAuthStore.setState({ ...state, bootstrapped: true, initialized: true, auth: { ...state.auth, refresh } })
    http.defaults.adapter = async (request) => {
      const payload = request.data && JSON.parse(request.data)
      let data: unknown
      switch (request.url) {
        case '/api/v1/site/config': data = { auth: { mailDeliveryEnabled: mailAvailable } }; break
        case '/api/v1/auth/login': data = login(payload); break
        case '/api/v1/verification/email-codes': data = sendEmail(payload); break
        case '/api/v1/me/2fa/email/prepare': data = prepare(request.headers.Authorization, payload); break
        case '/api/v1/me/2fa/email/confirm': data = confirm(request.headers.Authorization, payload); break
        default: throw new Error(`Unexpected request ${request.url}`)
      }
      return { data: { data }, status: 200, statusText: 'OK', headers: {}, config: request }
    }
  })
  afterEach(async () => {
    await cleanup()
    http.defaults.adapter = adapter
    useAuthStore.setState(state)
  })

  it('uses the login purpose and submits the email code after a username challenge', async () => {
    login.mockImplementationOnce(() => { throw new KanriAdminError(403, 'accounts.email_code_required', 'Email code required') })
    const screen = await openSignIn()
    const send = screen.getByRole('button', { name: i18n.t('factorRecovery.send') })
    await expect.element(send).toBeDisabled()
    await userEvent.fill(screen.getByRole('textbox', { name: i18n.t('users.email') }), 'employee@example.test')
    await userEvent.click(send)
    expect(sendEmail).toHaveBeenCalledWith({ email: 'employee@example.test', purpose: 'login' })
    expect(refresh).not.toHaveBeenCalled()
    await userEvent.fill(screen.getByLabelText(i18n.t('auth.twoFactorCode')), '012345')
    await userEvent.click(screen.getByTestId('console-login-submit'))
    expect(login).toHaveBeenLastCalledWith({ identifier: 'employee', password: 'test password', verificationCode: '012345' })
    expect(refresh).toHaveBeenCalledOnce()
    expect(navigate).toHaveBeenCalledWith({ to: '/', replace: true })
  })

  it('uses the authenticator code field for a TOTP challenge', async () => {
    login.mockImplementationOnce(() => { throw new KanriAdminError(403, 'accounts.totp_required', 'Authenticator code required') })
    const screen = await openSignIn()
    await userEvent.fill(screen.getByLabelText(i18n.t('auth.twoFactorCode')), '012345')
    await userEvent.click(screen.getByTestId('console-login-submit'))
    expect(login).toHaveBeenLastCalledWith({ identifier: 'employee', password: 'test password', totpCode: '012345' })
    expect(sendEmail).not.toHaveBeenCalled()
  })

  it('completes required email enrollment using its grant and returns to sign-in', async () => {
    login.mockImplementation(() => { throw new KanriAdminError(403, 'accounts.mfa_enrollment_required', 'Enroll', undefined, { enrollmentToken: 'test-enrollment' }) })
    const screen = await openSignIn()
    await userEvent.click(screen.getByRole('button', { name: i18n.t('factorRecovery.useEmail') }))
    await userEvent.fill(screen.getByLabelText(i18n.t('elevated.passwordLabel')), 'test password')
    await userEvent.click(screen.getByRole('button', { name: i18n.t('factorRecovery.send') }))
    await expect.element(screen.getByRole('button', { name: i18n.t('factorRecovery.resend') })).toBeDisabled()
    expect(prepare).toHaveBeenCalledWith('Enrollment test-enrollment', { password: 'test password' })
    await userEvent.fill(screen.getByLabelText(i18n.t('factorRecovery.code')), '012345')
    await userEvent.click(screen.getByRole('button', { name: i18n.t('common.confirm') }))
    expect(confirm).toHaveBeenCalledWith('Enrollment test-enrollment', { verificationCode: '012345' })
    await expect.element(screen.getByTestId('console-login-password')).toHaveValue('')
    expect(refresh).not.toHaveBeenCalled()
    expect(navigate).not.toHaveBeenCalled()
  })

  it('offers the authenticator when delivery is unavailable during required enrollment', async () => {
    mailAvailable = false
    login.mockImplementation(() => { throw new KanriAdminError(403, 'accounts.mfa_enrollment_required', 'Enroll', undefined, { enrollmentToken: 'test-enrollment' }) })
    const screen = await openSignIn()
    await expect.element(screen.getByRole('button', { name: i18n.t('factorRecovery.useEmail') })).toBeDisabled()
    await expect.element(screen.getByRole('button', { name: i18n.t('factorRecovery.useApp') })).toBeEnabled()
    expect(refresh).not.toHaveBeenCalled()
  })

  it('diagnoses session cookie rejection when login succeeds but refresh returns 401 auth.unauthenticated', async () => {
    insecureContextMock.value = true
    const errorSpy = vi.spyOn(toast, 'error')
    login.mockReturnValueOnce({ accountId: 'a1', uid: 1, sessionId: 's1', expiresAt: '2026-12-31T00:00:00Z' })
    refresh.mockRejectedValueOnce(
      new KanriAdminError(401, 'auth.unauthenticated', 'Authentication is required to access this resource.'),
    )
    useAuthStore.setState({
      ...state,
      bootstrapped: true,
      initialized: true,
      setupStatus: {
        configured: true,
        mode: 'running',
        isLoopbackRequest: false,
        requiresSetupToken: false,
        sessionCookieSecure: true,
      },
      auth: { ...state.auth, refresh },
    })

    const screen = await openSignIn()
    await expect.element(screen.getByTestId('insecure-http-session-alert')).toBeVisible()
    expect(refresh).toHaveBeenCalledOnce()
    expect(navigate).not.toHaveBeenCalled()
    expect(errorSpy).toHaveBeenCalledWith(i18n.t('auth.sessionCookieRejectedInsecureHttp'))
    expect(errorSpy).not.toHaveBeenCalledWith('Authentication is required to access this resource.')
  })

  it('hides the insecure HTTP alert when backend reports sessionCookieSecure=false', async () => {
    insecureContextMock.value = true
    useAuthStore.setState({
      ...state,
      bootstrapped: true,
      initialized: true,
      setupStatus: {
        configured: true,
        mode: 'running',
        isLoopbackRequest: false,
        requiresSetupToken: false,
        sessionCookieSecure: false,
      },
      auth: { ...state.auth, refresh },
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(<QueryClientProvider client={client}><SignInPage /></QueryClientProvider>)
    await expect.element(screen.getByTestId('insecure-http-session-alert')).not.toBeInTheDocument()
  })

  it('falls back to / when redirectTo points back to /sign-in', async () => {
    login.mockReturnValueOnce({ accountId: 'a1', uid: 1, sessionId: 's1', expiresAt: '2026-12-31T00:00:00Z' })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={client}>
        <SignInPage redirectTo='/sign-in?redirect=%2Fsign-in%3Fredirect%3D%252Fsign-in' />
      </QueryClientProvider>,
    )
    await userEvent.fill(screen.getByTestId('console-login-identifier'), 'admin')
    await userEvent.fill(screen.getByTestId('console-login-password'), 'test password')
    await userEvent.click(screen.getByTestId('console-login-submit'))
    expect(refresh).toHaveBeenCalledOnce()
    expect(navigate).toHaveBeenCalledWith({ to: '/', replace: true })
  })

  it('preserves pathname and query params when redirectTo is a protected route', async () => {
    login.mockReturnValueOnce({ accountId: 'a1', uid: 1, sessionId: 's1', expiresAt: '2026-12-31T00:00:00Z' })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const screen = await render(
      <QueryClientProvider client={client}>
        <SignInPage redirectTo='/users?page=2' />
      </QueryClientProvider>,
    )
    await userEvent.fill(screen.getByTestId('console-login-identifier'), 'admin')
    await userEvent.fill(screen.getByTestId('console-login-password'), 'test password')
    await userEvent.click(screen.getByTestId('console-login-submit'))
    expect(refresh).toHaveBeenCalledOnce()
    expect(navigate).toHaveBeenCalledWith({
      to: '/users',
      search: { page: '2' },
      replace: true,
    })
  })

  it('redirects away immediately when profile is already authenticated', async () => {
    useAuthStore.setState({
      ...state,
      bootstrapped: true,
      initialized: true,
      profile: {
        accountId: 'a1',
        uid: 1,
        email: 'admin@example.test',
        username: 'admin',
        displayName: 'Admin',
        roles: ['super_admin'],
      } as never,
      auth: { ...state.auth, refresh },
    })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    await render(
      <QueryClientProvider client={client}>
        <SignInPage redirectTo='/sign-in?redirect=%2Fsign-in' />
      </QueryClientProvider>,
    )
    expect(navigate).toHaveBeenCalledWith({ to: '/', replace: true })
  })
})
