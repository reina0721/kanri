import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { IdentityConsolePage } from './index'

const mockGetRC = vi.fn()
const mockPutRC = vi.fn()
const mockListPresets = vi.fn()
const mockListProviders = vi.fn()
const mockCreateProvider = vi.fn()
const mockTestProvider = vi.fn()
const mockListSCIMTokens = vi.fn()
const mockCreateSCIMToken = vi.fn()
const mockListSyncLogs = vi.fn()
const mockListGuests = vi.fn()
const mockCreateGuest = vi.fn()
const mockListSAs = vi.fn()
const mockCreateSA = vi.fn()
const mockGetRegPolicy = vi.fn()
const mockUpdateRegPolicy = vi.fn()
const mockGetQuiz = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    getRuntimeConfigNamespace: (...args: unknown[]) => mockGetRC(...args),
    putRuntimeConfigNamespace: (...args: unknown[]) => mockPutRC(...args),
    listIdentityPresets: () => mockListPresets(),
    listIdentityProviders: () => mockListProviders(),
    createIdentityProvider: (...args: unknown[]) => mockCreateProvider(...args),
    testIdentityProvider: (...args: unknown[]) => mockTestProvider(...args),
    listSCIMTokens: () => mockListSCIMTokens(),
    createSCIMToken: (...args: unknown[]) => mockCreateSCIMToken(...args),
    listIdentitySyncLogs: () => mockListSyncLogs(),
    listExternalGuests: () => mockListGuests(),
    createExternalGuest: (...args: unknown[]) => mockCreateGuest(...args),
    listServiceAccounts: () => mockListSAs(),
    createServiceAccount: (...args: unknown[]) => mockCreateSA(...args),
    getRegistrationPolicy: () => mockGetRegPolicy(),
    updateRegistrationPolicy: (...args: unknown[]) => mockUpdateRegPolicy(...args),
    getEntranceQuiz: () => mockGetQuiz(),
  }
})

function renderIdentityPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <IdentityConsolePage />
    </QueryClientProvider>,
  )
}

describe('IdentityConsolePage', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['admin.identity.read', 'admin.identity.write', 'admin.runtimeconfig.write'],
    })
    mockGetRC.mockImplementation((ns: string) =>
      Promise.resolve({
        namespace: ns,
        version: 1,
        values: ns === 'identity.federation' ? { ssoEnabled: true, scimEnabled: true } : { enabled: true },
        defaults: {},
        schema: { namespace: ns, owner: 'domains.federation', fields: [] },
      }),
    )
    mockPutRC.mockResolvedValue({
      namespace: 'identity.federation',
      version: 2,
      values: { ssoEnabled: true },
      defaults: {},
      schema: { namespace: 'identity.federation', owner: 'domains.federation', fields: [] },
    })
    mockListPresets.mockResolvedValue([
      {
        preset: 'okta',
        label: 'Okta',
        kind: 'oidc',
        defaultIssuer: 'https://example.okta.com',
        scopes: ['openid', 'email'],
        emailClaim: 'email',
        nameClaim: 'name',
        groupsClaim: 'groups',
      } satisfies AdminAPI.IdentityVendorPreset,
    ])
    mockListProviders.mockResolvedValue([
      {
        providerId: 'idp-1',
        kind: 'oidc',
        preset: 'okta',
        name: 'Okta Prod',
        enabled: true,
        issuerUrl: 'https://example.okta.com',
        autoProvision: true,
      } satisfies AdminAPI.IdentityProvider,
    ])
    mockTestProvider.mockResolvedValue({ ok: true })
    mockListSCIMTokens.mockResolvedValue([])
    mockCreateSCIMToken.mockResolvedValue({
      tokenId: 'scim-1',
      name: 'Okta SCIM',
      tokenPrefix: 'kr_scim_abcd',
      token: 'kr_scim_secret_once_token',
      createdAt: Date.now(),
    })
    mockListSyncLogs.mockResolvedValue([])
    mockListGuests.mockResolvedValue([])
    mockListSAs.mockResolvedValue([])
    mockCreateSA.mockResolvedValue({
      serviceAccountId: 'sa-1',
      name: 'CI Bot',
      clientId: 'sa_123',
      secretPrefix: 'kr_sec_1234',
      clientSecret: 'kr_sec_secret_once',
      scopes: ['spaces:read'],
      enabled: true,
      createdAt: Date.now(),
    })
    mockGetRegPolicy.mockResolvedValue({ mode: 'invite_only' })
    mockUpdateRegPolicy.mockResolvedValue({ mode: 'quiz_pass' })
    mockGetQuiz.mockResolvedValue([])
  })

  it('renders providers, probes connectivity, issues SCIM token, creates service account, and updates registration policy', async () => {
    const screen = await renderIdentityPage()
    await expect.element(screen.getByTestId('identity-provider-idp-1')).toBeVisible()

    // Test provider connectivity
    await userEvent.click(screen.getByTestId('identity-test-provider-idp-1'))
    expect(mockTestProvider).toHaveBeenCalledWith('idp-1')

    // SCIM tab -> issue token and reveal one-time secret
    await userEvent.click(screen.getByTestId('identity-tab-directory'))
    await userEvent.fill(screen.getByTestId('identity-scim-token-name-input'), 'Okta SCIM')
    await userEvent.click(screen.getByTestId('identity-scim-token-create-btn'))
    expect(mockCreateSCIMToken).toHaveBeenCalledWith('Okta SCIM')
    await expect.element(screen.getByTestId('identity-scim-issued-secret')).toBeVisible()

    // Service Accounts tab -> create SA
    await userEvent.click(screen.getByTestId('identity-tab-sa'))
    await userEvent.click(screen.getByTestId('identity-create-sa-btn'))
    await userEvent.fill(screen.getByTestId('identity-sa-name-input'), 'CI Bot')
    await userEvent.click(screen.getByTestId('identity-sa-submit-btn'))
    expect(mockCreateSA).toHaveBeenCalled()
    await expect.element(screen.getByTestId('identity-sa-revealed-secret')).toBeVisible()

    // Registration tab -> change policy mode
    await userEvent.click(screen.getByTestId('identity-tab-registration'))
    await userEvent.click(screen.getByTestId('identity-reg-mode-quiz_pass'))
    await userEvent.click(screen.getByTestId('identity-save-reg-policy-btn'))
    expect(mockUpdateRegPolicy).toHaveBeenCalledWith('quiz_pass')
  })
})
