import { TooltipProvider } from '@kanri/design-system/office'
import ForgotPasswordPage from '@/features/auth/ForgotPasswordPage'
import LoginForm from '@/features/auth/LoginForm'
import RegisterPage from '@/features/auth/RegisterPage'
import { SettingsPage } from '@/features/settings/SettingsPage'
import ShareLandingPage from '@/features/shares/ShareLandingPage'
import { ShareModal } from '@/features/shares/ShareModal'
import { SpaceSettingsPage } from '@/features/spaces/SpaceSettingsPage'
import * as authAPI from '@/lib/api/auth'
import * as clientAPI from '@/lib/api/client'
import * as dlpAPI from '@/lib/api/dlp'
import * as nodesAPI from '@/lib/api/nodes'
import * as sharesAPI from '@/lib/api/shares'
import { DEFAULT_PUBLIC_SITE_CONFIG } from '@/lib/api/siteConfig'
import * as spacesAPI from '@/lib/api/spaces'
import * as syncClientsAPI from '@/lib/api/syncClients'
import type { Space, SpaceNode } from '@kanri/contracts-sdk'
import * as webhooksAPI from '@/lib/api/webhooks'
import '@/lib/i18n'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/lib/api/spaces', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/spaces')>()
  return {
    ...actual,
    getSpace: vi.fn(),
    updateSpace: vi.fn(),
    archiveSpace: vi.fn(),
    unarchiveSpace: vi.fn(),
    getSpaceUsage: vi.fn(),
  }
})

vi.mock('@/lib/api/webhooks', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/webhooks')>()
  return {
    ...actual,
    listSpaceWebhooks: vi.fn(),
    createSpaceWebhook: vi.fn(),
    updateSpaceWebhook: vi.fn(),
    deleteSpaceWebhook: vi.fn(),
    rotateSpaceWebhookSecret: vi.fn(),
    testSpaceWebhook: vi.fn(),
    listSpaceWebhookDeliveries: vi.fn(),
    redeliverSpaceWebhook: vi.fn(),
  }
})

vi.mock('@/lib/api/dlp', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/dlp')>()
  return {
    ...actual,
    getDLPStatus: vi.fn(),
    listSensitivityLabels: vi.fn(),
  }
})

vi.mock('@/lib/api/nodes', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/nodes')>()
  return {
    ...actual,
    getSpacePropertySchema: vi.fn(),
    putSpacePropertySchema: vi.fn(),
  }
})

vi.mock('@/lib/api/auth', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/auth')>()
  return {
    ...actual,
    getMe: vi.fn(),
    listMySessions: vi.fn(),
    listMyTeams: vi.fn(),
    trustSession: vi.fn(),
    untrustSession: vi.fn(),
    logoutAll: vi.fn(),
    changeMyEmail: vi.fn(),
    sendBoundEmailCode: vi.fn(),
    sendVerificationEmailCode: vi.fn(),
    getSessionStatus: vi.fn(),
    getRegistrationPolicy: vi.fn(),
    checkAccountAvailability: vi.fn(),
    getEntranceQuiz: vi.fn(),
    submitEntranceQuiz: vi.fn(),
    register: vi.fn(),
    resetPassword: vi.fn(),
    get2FAStatus: vi.fn().mockResolvedValue({
      enabled: false,
      method: 'none',
      enforcedByAdmin: false,
      email2faAvailable: true,
    }),
  }
})

vi.mock('@/lib/api/syncClients', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/syncClients')>()
  return {
    ...actual,
    listMyPATs: vi.fn().mockResolvedValue([]),
    listPATScopes: vi.fn().mockResolvedValue([]),
    listMySyncClients: vi.fn().mockResolvedValue([]),
    listOfflineSessions: vi.fn(),
    revokeOfflineSession: vi.fn(),
  }
})

vi.mock('@/lib/api/shares', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/api/shares')>()
  return {
    ...actual,
    listSpaceShares: vi.fn(),
    createShareLink: vi.fn(),
    revokeShareLink: vi.fn(),
    getShareAttachmentCandidates: vi.fn(),
    peekShareLink: vi.fn(),
    accessShareLink: vi.fn(),
    listShareTree: vi.fn(),
    accessShareNode: vi.fn(),
  }
})

function clickRadixTab(el: HTMLElement) {
  fireEvent.mouseDown(el, { button: 0, ctrlKey: false })
  fireEvent.click(el)
}

const mockSpace: Space = {
  spaceId: 'sp1',
  slug: 'eng',
  name: 'Engineering',
  description: 'Core team docs',
  icon: '🚀',
  headRevision: 1,
  ownerAccountId: 'acc-1',
  watermarkEnabled: false,
  watermarkOnDownload: false,
  trashRetentionDays: 30,
  maxFileSizeBytes: 50 * 1024 * 1024,
  quotaBytes: 1024 * 1024 * 1024,
  logicalUsedBytes: 256 * 1024 * 1024,
  aclEpoch: 1,
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  effectiveCapabilities: ['browse', 'preview', 'download', 'edit', 'manage_acl'],
}

describe('P1-4 Space Settings & Webhooks, Personal Self-Service, Auth Flows & Share Polish', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener() {},
      removeEventListener() {},
    }))
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    )
    const cfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    cfg.features.sensitivityLabelsEnabled = true
    cfg.features.mobileOfflineCacheEnabled = true
    cfg.auth.registrationMode = 'open'
    cfg.auth.allowPasswordReset = true
    useSiteConfigStore.setState({ config: cfg, loaded: true, loading: false })
    useSpacesStore.setState({
      spaces: [mockSpace],
      activeSpaceId: 'sp1',
      loading: false,
      error: null,
    })
    useSessionStore.setState({
      profile: {
        accountId: 'acc-1',
        uid: 1001,
        username: 'alice',
        nickname: 'Alice',
        email: 'alice@example.com',
        roles: ['member'],
        createdAt: '2026-01-01T00:00:00Z',
      },
      initialized: true,
    })
  })

  it('SpaceSettingsPage manages General/Archive, Storage Usage, Webhooks CRUD+Rotate+Deliveries, and Custom Property Schema', async () => {
    vi.mocked(spacesAPI.getSpace).mockResolvedValue(mockSpace)
    vi.mocked(dlpAPI.listSensitivityLabels).mockResolvedValue({
      enabled: true,
      items: [
        {
          labelId: 'lbl-conf',
          key: 'confidential',
          name: 'Confidential',
          color: '#dc2626',
          rank: 2,
          enabled: true,
          forceWatermark: true,
          forbidPublicShare: true,
          forbidAnyShare: false,
          requireStepUp2FA: false,
          disableDownload: false,
          allowedCidrs: [],
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
        },
      ],
    })
    vi.mocked(spacesAPI.updateSpace).mockResolvedValue({
      ...mockSpace,
      name: 'Engineering Renamed',
      watermarkOnDownload: true,
      defaultSensitivityLabelId: 'lbl-conf',
    })
    vi.mocked(spacesAPI.archiveSpace).mockResolvedValue(undefined)
    vi.mocked(spacesAPI.getSpaceUsage).mockResolvedValue({
      spaceId: 'sp1',
      slug: 'eng',
      name: 'Engineering',
      logicalUsedBytes: 200 * 1024 * 1024,
      trashUsedBytes: 16 * 1024 * 1024,
      historyUsedBytes: 40 * 1024 * 1024,
      uniquePhysicalBytes: 150 * 1024 * 1024,
      totalLogicalBytes: 256 * 1024 * 1024,
      quotaBytes: 1024 * 1024 * 1024,
      effectiveQuotaBytes: 1024 * 1024 * 1024,
      quotaWarningPercent: 80,
      usagePercent: 25,
      warningTriggered: false,
      usageReconciledAt: '2026-12-11T01:00:00Z',
    })
    const sampleWebhook = {
      webhookId: 'wh-1',
      scope: 'space',
      spaceId: 'sp1',
      name: 'CI Notifier',
      url: 'https://hooks.example.test/kanri',
      secretPrefix: 'whsec_12',
      events: ['node.*'],
      enabled: true,
      consecutiveFailures: 0,
      createdBy: 'acc-1',
      createdAt: '2026-12-01T00:00:00Z',
      updatedAt: '2026-12-01T00:00:00Z',
    }
    vi.mocked(webhooksAPI.listSpaceWebhooks).mockResolvedValue([sampleWebhook])
    vi.mocked(webhooksAPI.testSpaceWebhook).mockResolvedValue({
      deliveryId: 'del-test',
      webhookId: 'wh-1',
      eventId: 'evt-test',
      eventType: 'webhook.test',
      status: 'succeeded',
      statusCode: 200,
      attempts: 1,
      createdAt: '2026-12-11T02:00:00Z',
    })
    vi.mocked(webhooksAPI.rotateSpaceWebhookSecret).mockResolvedValue({
      ...sampleWebhook,
      secret: 'whsec_rotated_secret_xyz',
    })
    vi.mocked(webhooksAPI.listSpaceWebhookDeliveries).mockResolvedValue({
      deliveries: [
        {
          deliveryId: 'del-1',
          webhookId: 'wh-1',
          eventId: 'evt-1',
          eventType: 'node.updated',
          status: 'failed',
          statusCode: 502,
          attempts: 1,
          payloadJson: '{"event":"node.updated"}',
          createdAt: '2026-12-11T01:30:00Z',
        },
      ],
      total: 1,
    })
    vi.mocked(webhooksAPI.redeliverSpaceWebhook).mockResolvedValue({
      deliveryId: 'del-2',
      webhookId: 'wh-1',
      eventId: 'evt-1',
      eventType: 'node.updated',
      status: 'succeeded',
      statusCode: 200,
      attempts: 2,
      createdAt: '2026-12-11T02:05:00Z',
    })
    vi.mocked(webhooksAPI.deleteSpaceWebhook).mockResolvedValue(undefined)
    vi.mocked(nodesAPI.getSpacePropertySchema).mockResolvedValue({
      spaceId: 'sp1',
      fields: [],
    })
    vi.mocked(nodesAPI.putSpacePropertySchema).mockResolvedValue({
      spaceId: 'sp1',
      fields: [{ key: 'owner_team', label: 'Owner Team', type: 'text' }],
    })

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/s/sp1/settings']}>
          <Routes>
            <Route path="/s/:spaceId/settings" element={<SpaceSettingsPage />} />
            <Route path="/" element={<div data-testid="home-after-archive">Home</div>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )

    // Tab 1: General & Policies
    const nameInput = await screen.findByTestId('space-settings-name')
    fireEvent.change(nameInput, { target: { value: 'Engineering Renamed' } })
    fireEvent.click(screen.getByTestId('space-settings-watermark-download-switch'))
    const labelSelect = await screen.findByTestId('space-settings-sensitivity-select')
    fireEvent.change(labelSelect, { target: { value: 'lbl-conf' } })
    fireEvent.click(screen.getByTestId('space-settings-save'))

    await waitFor(() =>
      expect(spacesAPI.updateSpace).toHaveBeenCalledWith(
        'sp1',
        expect.objectContaining({
          name: 'Engineering Renamed',
          watermarkOnDownload: true,
          defaultSensitivityLabelId: 'lbl-conf',
        }),
      ),
    )

    // Tab 2: Storage Usage Breakdown
    clickRadixTab(screen.getByTestId('space-settings-tab-usage'))
    expect(await screen.findByTestId('space-usage-breakdown')).toBeVisible()

    // Tab 3: Space Webhooks
    clickRadixTab(screen.getByTestId('space-settings-tab-webhooks'))
    expect(await screen.findByTestId('webhook-item-wh-1')).toBeVisible()

    // Test webhook
    fireEvent.click(screen.getByTestId('webhook-test-wh-1'))
    await waitFor(() => expect(webhooksAPI.testSpaceWebhook).toHaveBeenCalledWith('sp1', 'wh-1'))

    // Rotate secret via Radix AlertDialog -> shows one-time secret dialog
    fireEvent.click(screen.getByTestId('webhook-rotate-wh-1'))
    const rotateAlert = await screen.findByRole('alertdialog')
    fireEvent.click(within(rotateAlert).getByTestId('webhook-rotate-confirm'))
    const secretDialog = await screen.findByTestId('webhook-secret-dialog')
    expect(within(secretDialog).getByDisplayValue('whsec_rotated_secret_xyz')).toBeVisible()
    fireEvent.click(within(secretDialog).getAllByRole('button', { name: /Close|关闭/i })[0])
    await waitFor(() => expect(screen.queryByTestId('webhook-secret-dialog')).toBeNull())

    // Deliveries & Redeliver
    fireEvent.click(screen.getByTestId('webhook-deliveries-wh-1'))
    const deliveryRow = await screen.findByTestId('webhook-delivery-del-1')
    expect(deliveryRow).toBeVisible()
    fireEvent.click(screen.getByTestId('webhook-redeliver-del-1'))
    await waitFor(() =>
      expect(webhooksAPI.redeliverSpaceWebhook).toHaveBeenCalledWith('sp1', 'wh-1', 'del-1'),
    )
    fireEvent.click(
      within(screen.getByRole('dialog')).getAllByRole('button', { name: /Close|关闭/i })[0],
    )
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())

    // Delete webhook via Radix AlertDialog
    fireEvent.click(screen.getByTestId('webhook-delete-wh-1'))
    const delAlert = await screen.findByRole('alertdialog')
    fireEvent.click(within(delAlert).getByTestId('webhook-delete-confirm'))
    await waitFor(() => expect(webhooksAPI.deleteSpaceWebhook).toHaveBeenCalledWith('sp1', 'wh-1'))

    // Tab 4: Custom Property Schema
    clickRadixTab(screen.getByTestId('space-settings-tab-schema'))
    fireEvent.click(await screen.findByTestId('schema-add-field-btn'))
    const row = screen.getByTestId('schema-field-row-0')
    const rowInputs = within(row).getAllByRole('textbox')
    fireEvent.change(rowInputs[0], { target: { value: 'owner_team' } })
    fireEvent.change(rowInputs[1], { target: { value: 'Owner Team' } })
    fireEvent.click(screen.getByTestId('schema-save-btn'))
    await waitFor(() =>
      expect(nodesAPI.putSpacePropertySchema).toHaveBeenCalledWith('sp1', [
        expect.objectContaining({ key: 'owner_team', label: 'Owner Team', type: 'text' }),
      ]),
    )

    // Back to Tab 1 -> Archive via Radix AlertDialog navigates home cleanly
    clickRadixTab(screen.getByTestId('space-settings-tab-general'))
    fireEvent.click(await screen.findByTestId('space-settings-archive-btn'))
    const archiveAlert = await screen.findByRole('alertdialog')
    fireEvent.click(within(archiveAlert).getByTestId('space-archive-confirm'))
    await waitFor(() => expect(spacesAPI.archiveSpace).toHaveBeenCalledWith('sp1'))
    expect(await screen.findByTestId('home-after-archive')).toBeVisible()
  })

  it('SettingsPage renders My Teams, Change Email dialog, DLP status, Trusted Device toggle, Logout All AlertDialog, and Mobile Offline Cache Leases', async () => {
    vi.mocked(authAPI.listMyTeams).mockResolvedValue([
      {
        team: {
          teamId: 'tm-1',
          slug: 'platform',
          name: 'Platform Engineering',
          kind: 'department',
          ancestorTeamIds: [],
          memberCount: 12,
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
        },
        role: 'lead',
      },
    ])
    vi.mocked(authAPI.listMySessions).mockResolvedValue([
      {
        sessionId: 'sess-1',
        maskedIp: '10.0.0.5',
        userAgent: 'Chrome',
        trusted: false,
        current: true,
        lastSeenAt: '2026-12-11T00:00:00Z',
        expiresAt: '2026-12-20T00:00:00Z',
        createdAt: '2026-12-01T00:00:00Z',
      },
    ])
    vi.mocked(authAPI.trustSession).mockResolvedValue({ sessionId: 'sess-1', trusted: true })
    vi.mocked(authAPI.logoutAll).mockResolvedValue(undefined)
    vi.mocked(authAPI.changeMyEmail).mockResolvedValue({ email: 'alice.new@example.com' })
    vi.mocked(dlpAPI.getDLPStatus).mockResolvedValue({
      clientIp: '10.0.0.5',
      downloadIpAllowed: true,
      syncIpAllowed: false,
      requireStepUpOnAclChange: false,
      requireStepUpOnSensitiveDownload: false,
      stepUpTtlMinutes: 15,
      activeGrants: [],
    })
    vi.mocked(syncClientsAPI.listOfflineSessions).mockResolvedValue([
      {
        sessionId: 'off-lease-1',
        clientId: 'ios-client-1',
        spaceId: 'sp1',
        nodeIds: ['n1', 'n2'],
        aclEpoch: 1,
        expiresAt: Date.now() + 86400_000,
        createdAt: Date.now() - 3600_000,
        lastHeartbeat: Date.now() - 1000,
      },
    ])
    vi.mocked(syncClientsAPI.revokeOfflineSession).mockResolvedValue(undefined)

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/settings']}>
          <SettingsPage />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    // Profile tab: My Teams + Timezone select + Change Email dialog
    const teamsSection = await screen.findByTestId('settings-my-teams')
    expect(teamsSection).toHaveTextContent('Platform Engineering')
    expect(screen.getByTestId('settings-timezone-select')).toBeVisible()

    fireEvent.click(screen.getByTestId('settings-change-email-btn'))
    const ceDialog = await screen.findByTestId('change-email-dialog')
    fireEvent.change(within(ceDialog).getByTestId('ce-old-code'), { target: { value: '111111' } })
    fireEvent.change(within(ceDialog).getByTestId('ce-new-email'), {
      target: { value: 'alice.new@example.com' },
    })
    fireEvent.change(within(ceDialog).getByTestId('ce-new-code'), { target: { value: '222222' } })
    fireEvent.change(within(ceDialog).getByTestId('ce-password'), { target: { value: 'Secret1!' } })
    fireEvent.click(within(ceDialog).getByTestId('ce-submit'))
    await waitFor(() =>
      expect(authAPI.changeMyEmail).toHaveBeenCalledWith({
        oldEmail: 'alice@example.com',
        newEmail: 'alice.new@example.com',
        password: 'Secret1!',
        oldVerificationCode: '111111',
        newVerificationCode: '222222',
      }),
    )

    // Security tab: DLP status + Trust Device + Logout All AlertDialog
    const tabs = screen.getAllByRole('tab')
    const securityTab = tabs.find((t) => /Security|安全|セキュリティ|보안/i.test(t.textContent || ''))
    expect(securityTab).toBeDefined()
    clickRadixTab(securityTab!)

    const dlpCard = await screen.findByTestId('settings-dlp-status-card')
    expect(dlpCard).toHaveTextContent('10.0.0.5')

    fireEvent.click(await screen.findByTestId('session-trust-toggle-sess-1'))
    await waitFor(() => expect(authAPI.trustSession).toHaveBeenCalledWith('sess-1'))

    fireEvent.click(screen.getByTestId('settings-logout-all-btn'))
    const logoutAlert = await screen.findByRole('alertdialog')
    fireEvent.click(within(logoutAlert).getByTestId('logout-all-confirm'))
    await waitFor(() => expect(authAPI.logoutAll).toHaveBeenCalledWith(true))

    // Devices tab: Mobile Offline Cache Leases + Revoke AlertDialog
    const devicesTab = tabs.find((t) =>
      /Devices|Sync|设备|裝置|デバイス|기기/i.test(t.textContent || ''),
    )
    expect(devicesTab).toBeDefined()
    clickRadixTab(devicesTab!)

    expect(await screen.findByTestId('offline-lease-off-lease-1')).toHaveTextContent('2')
    fireEvent.click(screen.getByTestId('offline-revoke-off-lease-1'))
    const offAlert = await screen.findByRole('alertdialog')
    fireEvent.click(within(offAlert).getByTestId('offline-revoke-confirm'))
    await waitFor(() =>
      expect(syncClientsAPI.revokeOfflineSession).toHaveBeenCalledWith('off-lease-1'),
    )
  })

  it('RegisterPage handles closed and quiz_pass flows, ForgotPasswordPage resets password, and LoginForm gates self-service links', async () => {
    useSessionStore.setState({ profile: null, initialized: true })
    // 1. RegisterPage closed state
    vi.mocked(authAPI.getRegistrationPolicy).mockResolvedValueOnce({
      mode: 'closed',
    })
    const { unmount: unmountClosed } = render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/register']}>
          <RegisterPage />
        </MemoryRouter>
      </TooltipProvider>,
    )
    expect(await screen.findByTestId('register-closed-notice')).toBeVisible()
    unmountClosed()

    // 2. RegisterPage quiz_pass -> unlock form -> register
    vi.mocked(authAPI.getRegistrationPolicy).mockResolvedValueOnce({
      mode: 'quiz_pass',
    })
    vi.mocked(authAPI.getEntranceQuiz).mockResolvedValue([
      {
        questionId: 'q1',
        prompt: 'Keep secrets private?',
        options: ['Yes', 'No'],
      },
    ])
    vi.mocked(authAPI.submitEntranceQuiz).mockResolvedValue({
      passed: true,
      score: 100,
      correct: 1,
      total: 1,
      quizPassToken: 'qpt_valid_123',
    })
    vi.mocked(authAPI.sendVerificationEmailCode).mockResolvedValue({ sent: true })
    vi.mocked(authAPI.register).mockResolvedValue({
      accountId: 'acc-new',
      uid: 1002,
      sessionId: 'sess-new',
      expiresAt: '2026-12-20T00:00:00Z',
    })

    const { unmount: unmountQuiz } = render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/register']}>
          <Routes>
            <Route path="/register" element={<RegisterPage />} />
            <Route path="/login" element={<div data-testid="login-hit">Login</div>} />
          </Routes>
        </MemoryRouter>
      </TooltipProvider>,
    )

    expect(await screen.findByTestId('register-quiz-form')).toBeVisible()
    fireEvent.click(screen.getByLabelText('Yes'))
    fireEvent.click(screen.getByTestId('register-quiz-submit'))
    await waitFor(() => expect(authAPI.submitEntranceQuiz).toHaveBeenCalled())

    const regForm = await screen.findByTestId('register-form')
    fireEvent.change(within(regForm).getByTestId('register-email-input'), {
      target: { value: 'bob@example.com' },
    })
    fireEvent.click(within(regForm).getByTestId('register-send-code-btn'))
    await waitFor(() =>
      expect(authAPI.sendVerificationEmailCode).toHaveBeenCalledWith({
        email: 'bob@example.com',
        purpose: 'registration',
      }),
    )
    fireEvent.change(within(regForm).getByTestId('register-code-input'), {
      target: { value: '654321' },
    })
    fireEvent.change(within(regForm).getByTestId('register-username-input'), {
      target: { value: 'bobuser' },
    })
    fireEvent.change(within(regForm).getByTestId('register-password-input'), {
      target: { value: 'StrongPass1!' },
    })
    fireEvent.change(within(regForm).getByTestId('register-confirm-password-input'), {
      target: { value: 'StrongPass1!' },
    })
    fireEvent.click(within(regForm).getByTestId('register-submit-btn'))
    await waitFor(() =>
      expect(authAPI.register).toHaveBeenCalledWith(
        expect.objectContaining({
          email: 'bob@example.com',
          username: 'bobuser',
          verificationCode: '654321',
          quizPassToken: 'qpt_valid_123',
        }),
      ),
    )
    unmountQuiz()

    // 3. ForgotPasswordPage
    vi.mocked(authAPI.sendVerificationEmailCode).mockResolvedValue({ sent: true })
    vi.mocked(authAPI.resetPassword).mockResolvedValue({ reset: true })
    const { unmount: unmountFp } = render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/forgot-password']}>
          <ForgotPasswordPage />
        </MemoryRouter>
      </TooltipProvider>,
    )
    fireEvent.change(screen.getByTestId('fp-email-input'), {
      target: { value: 'alice@example.com' },
    })
    fireEvent.click(screen.getByTestId('fp-send-code-btn'))
    await waitFor(() =>
      expect(authAPI.sendVerificationEmailCode).toHaveBeenCalledWith({
        email: 'alice@example.com',
        purpose: 'forgot-password',
      }),
    )
    fireEvent.change(screen.getByTestId('fp-code-input'), { target: { value: '999888' } })
    fireEvent.change(screen.getByTestId('fp-new-password-input'), {
      target: { value: 'NewStrong1!' },
    })
    fireEvent.change(screen.getByTestId('fp-confirm-password-input'), {
      target: { value: 'NewStrong1!' },
    })
    fireEvent.click(screen.getByTestId('fp-submit-btn'))
    expect(await screen.findByTestId('forgot-password-success')).toBeVisible()
    unmountFp()

    // 4. LoginForm conditional links
    const { rerender } = render(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/login']}>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )
    expect(screen.getByTestId('login-forgot-password-link')).toBeVisible()
    expect(screen.getByTestId('login-register-link')).toBeVisible()

    const closedCfg = structuredClone(DEFAULT_PUBLIC_SITE_CONFIG)
    closedCfg.auth.registrationMode = 'closed'
    closedCfg.auth.allowPasswordReset = false
    act(() => {
      useSiteConfigStore.setState({ config: closedCfg, loaded: true, loading: false })
    })
    rerender(
      <TooltipProvider>
        <MemoryRouter initialEntries={['/login']}>
          <LoginForm />
        </MemoryRouter>
      </TooltipProvider>,
    )
    expect(screen.queryByTestId('login-forgot-password-link')).toBeNull()
    expect(screen.queryByTestId('login-register-link')).toBeNull()
  })

  it('ShareModal renders QR SVG + download + passcode toggle, and ShareLandingPage shows expiry/remaining views, passcode toggle, folder pagination, media crossOrigin, and cross-origin cookie banner', async () => {
    const shareNode: SpaceNode = {
      nodeId: 'nd-share',
      spaceId: 'sp1',
      ancestorIds: [],
      name: 'Handbook.pdf',
      kind: 'file',
      tags: [],
      createdAt: '2026-01-01T00:00:00Z',
      updatedAt: '2026-01-01T00:00:00Z',
      traverseOnly: false,
      effectiveCapabilities: ['browse', 'preview', 'download', 'share'],
    }
    vi.mocked(sharesAPI.listSpaceShares).mockResolvedValue([])
    vi.mocked(sharesAPI.getShareAttachmentCandidates).mockResolvedValue({ versionNo: 1, items: [] })
    vi.mocked(sharesAPI.createShareLink).mockResolvedValue({
      shareId: 'shr-qr',
      token: 'tok-qr-123',
      spaceId: 'sp1',
      nodeId: 'nd-share',
      mode: 'preview_only',
      accessScope: 'public',
      hasPassword: true,
      viewCount: 0,
    })

    const createObjSpy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:qr-svg')
    const revokeSpy = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
    try {
      const { unmount: unmountModal } = render(
        <ShareModal open spaceId="sp1" node={shareNode} onClose={() => {}} />,
      )
      const pwdInput = await screen.findByTestId('share-password-input')
      expect(pwdInput).toHaveAttribute('type', 'password')
      fireEvent.click(screen.getByTestId('share-password-toggle'))
      expect(pwdInput).toHaveAttribute('type', 'text')

      fireEvent.click(screen.getByRole('button', { name: /Create Link|生成链接/i }))
      const qrPanel = await screen.findByTestId('share-qr-panel')
      expect(qrPanel.querySelector('svg')).not.toBeNull()
      fireEvent.click(screen.getByTestId('share-qr-download-btn'))
      expect(createObjSpy).toHaveBeenCalled()
      unmountModal()
    } finally {
      createObjSpy.mockRestore()
      revokeSpy.mockRestore()
    }

    // ShareLandingPage: expiry + remaining views + passcode toggle + >100 folder pagination
    useSessionStore.setState({ profile: null, initialized: true })
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shr-paged',
      kind: 'folder',
      name: 'Large Pack',
      mode: 'preview_and_download',
      accessScope: 'public',
      hasPassword: true,
      requiresAuth: false,
      expired: false,
      expiresAt: '2027-01-15T12:00:00Z',
      maxViews: 10,
      viewCount: 3,
    })
    vi.mocked(sharesAPI.accessShareLink).mockResolvedValue({
      shareId: 'shr-paged',
      spaceId: 'sp1',
      nodeId: 'fld-big',
      viewToken: 'vt-1',
      kind: 'folder',
      name: 'Large Pack',
      mode: 'preview_and_download',
      expiresAt: '2027-01-15T12:00:00Z',
    })
    vi.mocked(sharesAPI.listShareTree)
      .mockResolvedValueOnce({
        items: [
          {
            nodeId: 'item-1',
            name: 'clip.mp4',
            kind: 'file',
            mimeType: 'video/mp4',
            sizeBytes: 5000,
            updatedAt: '2026-12-01T00:00:00Z',
          },
        ],
        page: { page: 1, pageSize: 100, hasMore: true, total: 101 },
      })
      .mockResolvedValueOnce({
        items: [
          {
            nodeId: 'item-101',
            name: 'page2-file.txt',
            kind: 'file',
            mimeType: 'text/plain',
            sizeBytes: 120,
            updatedAt: '2026-12-02T00:00:00Z',
          },
        ],
        page: { page: 2, pageSize: 100, hasMore: false, total: 101 },
      })
    vi.mocked(sharesAPI.accessShareNode).mockResolvedValue({
      shareId: 'shr-paged',
      spaceId: 'sp1',
      nodeId: 'item-1',
      kind: 'file',
      name: 'clip.mp4',
      mimeType: 'video/mp4',
      mode: 'preview_only',
      previewUrl: '/api/v1/shares/tok/video',
    })

    const { unmount: unmountLanding } = render(
      <MemoryRouter initialEntries={['/share/tok-big']}>
        <Routes>
          <Route path="/share/:token" element={<ShareLandingPage />} />
        </Routes>
      </MemoryRouter>,
    )

    expect(await screen.findByTestId('share-meta-expiry')).toBeVisible()
    expect(screen.getByTestId('share-meta-remaining-views')).toHaveTextContent('7')

    const unlockPwd = screen.getByPlaceholderText(/password|passcode|提取码|密码/i)
    expect(unlockPwd).toHaveAttribute('type', 'password')
    fireEvent.click(screen.getByTestId('share-unlock-password-toggle'))
    expect(unlockPwd).toHaveAttribute('type', 'text')

    fireEvent.change(unlockPwd, { target: { value: 'pass123' } })
    fireEvent.click(screen.getByRole('button', { name: /Open|Unlock|查看|解锁/i }))

    expect(await screen.findByText('clip.mp4')).toBeVisible()
    const loadMoreBtn = screen.getByTestId('share-folder-load-more')
    fireEvent.click(loadMoreBtn)
    expect(await screen.findByText('page2-file.txt')).toBeVisible()

    // Click clip.mp4 -> video element has crossOrigin="use-credentials"
    fireEvent.click(screen.getByText('clip.mp4'))
    await waitFor(() => {
      const vid = document.querySelector('video')
      expect(vid).not.toBeNull()
      expect(vid).toHaveAttribute('crossorigin', 'use-credentials')
    })
    unmountLanding()

    // ShareLandingPage cross-origin third-party cookie diagnostic banner
    const resolveSpy = vi
      .spyOn(clientAPI, 'resolveApiUrl')
      .mockReturnValue('https://api.other-origin.test/api/v1/auth/session')
    vi.mocked(sharesAPI.peekShareLink).mockResolvedValue({
      shareId: 'shr-auth',
      kind: 'file',
      name: 'internal.pdf',
      mode: 'preview_only',
      accessScope: 'internal',
      hasPassword: false,
      requiresAuth: true,
      expired: false,
    })
    vi.mocked(authAPI.getSessionStatus).mockResolvedValue({ authenticated: false })

    try {
      render(
        <MemoryRouter initialEntries={['/share/tok-internal']}>
          <Routes>
            <Route path="/share/:token" element={<ShareLandingPage />} />
          </Routes>
        </MemoryRouter>,
      )
      expect(await screen.findByTestId('share-cross-origin-cookie-banner')).toBeVisible()
    } finally {
      resolveSpy.mockRestore()
    }
  })
})
