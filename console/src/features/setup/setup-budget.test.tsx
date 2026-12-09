import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { http, KanriAdminError } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { SetupWizardPage } from './index'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (original) => ({
  ...await original<typeof import('@tanstack/react-router')>(),
  useNavigate: () => navigate,
}))
vi.mock('@/components/theme-switch', () => ({ ThemeSwitch: () => null }))

const adapter = http.defaults.adapter
const initial = useAuthStore.getInitialState()
const apply = vi.fn()
const bootstrap = vi.fn()
let configured = false

async function openReview() {
  const screen = await render(
    <QueryClientProvider client={new QueryClient()}><SetupWizardPage /></QueryClientProvider>
  )
  const next = screen.getByTestId('setup-next-step')
  await userEvent.click(next)
  await userEvent.click(next)
  await userEvent.fill(screen.getByTestId('setup-admin-email'), 'admin@example.test')
  await userEvent.fill(screen.getByTestId('setup-admin-password'), 'example passphrase')
  await userEvent.fill(screen.getByTestId('setup-admin-confirm'), 'example passphrase')
  await userEvent.click(next)
  return screen
}

describe('initialization wait policy', () => {
  beforeEach(async () => {
    configured = false
    vi.resetAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({ ...initial, auth: { ...initial.auth, bootstrap } })
    http.defaults.adapter = async (request) => {
      let data: unknown
      switch (request.url) {
        case '/api/v1/system/setup/status':
          data = { configured, timeoutPolicy: { probePerStoreSeconds: 15, startupSeconds: 300,
            finalizeSeconds: 30, maxTimeoutSeconds: 900, cleanupGraceSeconds: 30 } }
          break
        case '/api/v1/system/setup/drivers': data = []; break
        case '/api/v1/system/setup/apply': data = apply(JSON.parse(request.data)); break
        default: throw new Error(`Unexpected request ${request.url}`)
      }
      return { config: request, data: { data }, status: 200, statusText: 'OK', headers: {} }
    }
  })
  afterEach(async () => {
    await cleanup()
    http.defaults.adapter = adapter
    useAuthStore.setState(initial)
  })
  it('derives the automatic limit from stores, displays timeout details and retries with valid seconds', async () => {
    const screen = await openReview()
    await expect.element(screen.getByRole('option', { name: 'Automatic (420 seconds)' })).toBeInTheDocument()
    apply.mockImplementationOnce(() => {
      throw new KanriAdminError(504, 'setup.timeout', 'Timed out', 'request-42',
        { stage: 'probe', target: 'data-postgres', timeoutSeconds: 420 })
    })
    const submit = screen.getByTestId('setup-apply-submit')
    await userEvent.click(submit)
    expect(apply.mock.calls[0][0]).not.toHaveProperty('timeoutSeconds')
    for (const detail of ['Storage preflight', '420', 'data-postgres', 'request-42']) {
      await expect.element(screen.getByRole('alert')).toHaveTextContent(detail)
    }
    await userEvent.selectOptions(screen.getByLabelText('Initialization time limit'), 'custom')
    const field = screen.getByRole('spinbutton')
    await userEvent.fill(field, '901')
    await expect.element(submit).toBeDisabled()
    await userEvent.fill(field, '30')
    apply.mockReturnValueOnce({ alreadyBootstrapped: true })
    await userEvent.click(submit)
    expect(apply.mock.calls[1][0]).toMatchObject({ timeoutSeconds: 30, admin: { email: 'admin@example.test' } })
    expect(navigate).toHaveBeenCalledWith({ to: '/sign-in', replace: true })
  })
  it.each([
    [0, 'http.0'],
    [409, 'setup.already_configured'],
  ] as const)('checks running state after a lost response or a completed retry (%s, %s)', async (status, code) => {
    const screen = await openReview()
    apply.mockImplementationOnce(() => {
      configured = true
      throw new KanriAdminError(status, code, 'Activation response unavailable')
    })
    await userEvent.click(screen.getByTestId('setup-apply-submit'))
    await vi.waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/sign-in', replace: true }))
    expect(bootstrap).toHaveBeenCalledOnce()
    expect(apply).toHaveBeenCalledOnce()
  })
})
