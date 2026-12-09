import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { cleanup, render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type { StoreSpec } from '@/lib/admin-api'
import { http } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { SetupWizardPage } from './index'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
}))
vi.mock('@/components/theme-switch', () => ({ ThemeSwitch: () => null }))
const originalAdapter = http.defaults.adapter

afterEach(async () => {
  http.defaults.adapter = originalAdapter
  await cleanup()
})

it('probes and submits each database slot independently and discards results from an edited draft', async () => {
  await i18n.changeLanguage('en')
  const probes: StoreSpec[] = []
  let submitted: { topology: { stores: Record<string, StoreSpec> } } | undefined
  let finishProbe: (() => void) | undefined
  http.defaults.adapter = async (request) => {
    let data: unknown
    switch (request.url) {
      case '/api/v1/system/setup/status':
        data = { configured: false }
        break
      case '/api/v1/system/setup/drivers':
        data = []
        break
      case '/api/v1/system/setup/probe-store':
        probes.push(JSON.parse(request.data).spec)
        if (probes.length === 1)
          await new Promise<void>((resolve) => {
            finishProbe = resolve
          })
        data = {
          ok: true,
          code: 'postgres.ok',
          message: 'Probe completed',
          latencyMs: 2,
        }
        break
      case '/api/v1/system/setup/apply':
        submitted = JSON.parse(request.data)
        throw new Error('Stop after inspecting the submitted topology')
      default:
        throw new Error('Unexpected request')
    }
    return {
      config: request,
      data: { data },
      status: 200,
      statusText: 'OK',
      headers: {},
    }
  }
  const screen = await render(
    <QueryClientProvider client={new QueryClient()}>
      <SetupWizardPage />
    </QueryClientProvider>
  )
  await userEvent.click(screen.getByTestId('setup-mode-custom'))
  const config = screen.getByTestId('setup-slot-config')
  const data = screen.getByTestId('setup-slot-data')
  const audit = screen.getByTestId('setup-slot-audit')
  await userEvent.selectOptions(
    screen.getByTestId('setup-driver-config'),
    'postgres'
  )
  await userEvent.selectOptions(
    screen.getByTestId('setup-driver-data'),
    'mongodb'
  )
  await userEvent.selectOptions(
    screen.getByTestId('setup-driver-audit'),
    'postgres'
  )
  for (const slot of [config, data, audit]) {
    await userEvent.click(slot.getByRole('button', { name: 'Use a template' }))
  }
  // A pasted PostgreSQL role or database may include whitespace from a copied label.
  const password = '  test:@/%+  '
  await userEvent.fill(config.getByLabelText('Username'), ' config-reader ')
  await userEvent.fill(config.getByLabelText('Database'), ' library config ')
  await userEvent.fill(config.getByLabelText('Password'), password)
  await userEvent.selectOptions(config.getByLabelText('TLS mode'), 'disable')
  await userEvent.click(config.getByTestId('setup-probe-config'))
  await vi.waitFor(() => expect(finishProbe).toBeDefined())
  await userEvent.fill(
    config.getByLabelText('Host', { exact: true }),
    'config.example.test'
  )
  finishProbe!()
  await expect.element(config.getByTestId('setup-probe-config')).toBeEnabled()
  await expect
    .element(config.getByTestId('setup-probe-result'))
    .not.toBeInTheDocument()
  await userEvent.click(config.getByTestId('setup-probe-config'))
  await expect.element(config.getByTestId('setup-probe-result')).toBeVisible()
  expect(probes[1].config).toMatchObject({
    dsn: 'postgresql://config-reader@config.example.test:5432/library%20config?sslmode=disable',
    password,
  })
  await userEvent.fill(
    data.getByLabelText(/^Database\s*\*?$/),
    'business'
  )
  await userEvent.click(data.getByTestId('setup-probe-data'))
  await expect.element(data.getByTestId('setup-probe-result')).toBeVisible()
  await expect
    .element(audit.getByTestId('setup-probe-result'))
    .not.toBeInTheDocument()
  await userEvent.click(
    audit.getByRole('button', { name: 'Connection string' })
  )
  await userEvent.fill(
    audit.getByLabelText('DSN'),
    'postgres://audit:hidden-password@audit.example.test/auditdb?application_name=private-option'
  )
  const next = screen.getByTestId('setup-next-step')
  await userEvent.click(next)
  await userEvent.click(next)
  await userEvent.fill(
    screen.getByTestId('setup-admin-email'),
    'admin@example.test'
  )
  await userEvent.fill(
    screen.getByTestId('setup-admin-password'),
    'example passphrase'
  )
  await userEvent.fill(
    screen.getByTestId('setup-admin-confirm'),
    'example passphrase'
  )
  await userEvent.click(next)
  await expect
    .element(screen.getByText('audit.example.test / auditdb'))
    .toBeVisible()
  await expect
    .element(
      screen.getByText(
        'db1.example.com:27017, db2.example.com:27017 / business'
      )
    )
    .toBeVisible()
  expect(document.body.textContent).not.toContain('hidden-password')
  expect(document.body.textContent).not.toContain('private-option')
  await userEvent.click(screen.getByTestId('setup-apply-submit'))
  await vi.waitFor(() => expect(submitted).toBeDefined())
  const stores = submitted!.topology.stores
  expect(stores['config-postgres']).toEqual(probes[1])
  expect(stores['data-mongodb']).toEqual(probes[2])
  expect(stores['audit-postgres'].config?.dsn).toContain(
    'application_name=private-option'
  )
})
