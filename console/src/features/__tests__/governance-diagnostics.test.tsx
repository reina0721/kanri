import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import { KanriAdminError } from '@/lib/api-client'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { RemoteMultiSelect } from '@/components/remote-entity-combobox'
import { DlpCenterPage } from '@/features/dlp'
import { GovernancePage } from '@/features/governance'
import { SharesPage } from '@/features/shares'
import { DiagnosticsPanel } from '@/features/system/diagnostics-panel'
import { WebhooksPage } from '@/features/webhooks'

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a>,
}))
vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

const mocks = {
  adminListSpacesPaged: vi.fn(),
  listAdminUsers: vi.fn(),
  // Webhooks
  listAdminWebhooks: vi.fn(),
  createAdminWebhook: vi.fn(),
  updateAdminWebhook: vi.fn(),
  deleteAdminWebhook: vi.fn(),
  rotateAdminWebhookSecret: vi.fn(),
  testAdminWebhook: vi.fn(),
  listAdminWebhookDeliveries: vi.fn(),
  redeliverAdminWebhookDelivery: vi.fn(),
  listSpaceWebhooks: vi.fn(),
  createSpaceWebhook: vi.fn(),
  updateSpaceWebhook: vi.fn(),
  deleteSpaceWebhook: vi.fn(),
  rotateSpaceWebhookSecret: vi.fn(),
  testSpaceWebhook: vi.fn(),
  listSpaceWebhookDeliveries: vi.fn(),
  redeliverSpaceWebhookDelivery: vi.fn(),
  // Shares & Forms
  listAdminShares: vi.fn(),
  revokeAdminShare: vi.fn(),
  bulkRevokeAdminShares: vi.fn(),
  listAdminForms: vi.fn(),
  setAdminFormStatus: vi.fn(),
  // DLP
  getRuntimeConfigNamespace: vi.fn(),
  putRuntimeConfigNamespace: vi.fn(),
  testDlpIp: vi.fn(),
  listDlpProtectedNodes: vi.fn(),
  // Governance (Approvals & Locks)
  listAdminApprovals: vi.fn(),
  getAdminApprovalDiff: vi.fn(),
  remindAdminApproval: vi.fn(),
  delegateAdminApproval: vi.fn(),
  listAdminLocks: vi.fn(),
  forceUnlockAdminLock: vi.fn(),
  // Diagnostics (Search, Preview/OCR, Notifications/Push/IM)
  getAdminSearchStatus: vi.fn(),
  triggerAdminSearchReindex: vi.fn(),
  probeAdminSearch: vi.fn(),
  getAdminPreviewStatus: vi.fn(),
  probeAdminPreviewExternal: vi.fn(),
  probeAdminPreviewOcr: vi.fn(),
  generateAdminWatermarkSample: vi.fn(),
  getAdminNotificationsStatus: vi.fn(),
  generateAdminVapidKeys: vi.fn(),
  testAdminPush: vi.fn(),
  listAdminImChannels: vi.fn(),
  createAdminImChannel: vi.fn(),
  updateAdminImChannel: vi.fn(),
  deleteAdminImChannel: vi.fn(),
  testAdminImChannel: vi.fn(),
}

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    adminListSpacesPaged: (...args: unknown[]) => mocks.adminListSpacesPaged(...args),
    listAdminUsers: (...args: unknown[]) => mocks.listAdminUsers(...args),
    listAdminWebhooks: (...args: unknown[]) => mocks.listAdminWebhooks(...args),
    createAdminWebhook: (...args: unknown[]) => mocks.createAdminWebhook(...args),
    updateAdminWebhook: (...args: unknown[]) => mocks.updateAdminWebhook(...args),
    deleteAdminWebhook: (...args: unknown[]) => mocks.deleteAdminWebhook(...args),
    rotateAdminWebhookSecret: (...args: unknown[]) => mocks.rotateAdminWebhookSecret(...args),
    testAdminWebhook: (...args: unknown[]) => mocks.testAdminWebhook(...args),
    listAdminWebhookDeliveries: (...args: unknown[]) => mocks.listAdminWebhookDeliveries(...args),
    redeliverAdminWebhookDelivery: (...args: unknown[]) =>
      mocks.redeliverAdminWebhookDelivery(...args),
    listSpaceWebhooks: (...args: unknown[]) => mocks.listSpaceWebhooks(...args),
    createSpaceWebhook: (...args: unknown[]) => mocks.createSpaceWebhook(...args),
    updateSpaceWebhook: (...args: unknown[]) => mocks.updateSpaceWebhook(...args),
    deleteSpaceWebhook: (...args: unknown[]) => mocks.deleteSpaceWebhook(...args),
    rotateSpaceWebhookSecret: (...args: unknown[]) => mocks.rotateSpaceWebhookSecret(...args),
    testSpaceWebhook: (...args: unknown[]) => mocks.testSpaceWebhook(...args),
    listSpaceWebhookDeliveries: (...args: unknown[]) => mocks.listSpaceWebhookDeliveries(...args),
    redeliverSpaceWebhookDelivery: (...args: unknown[]) =>
      mocks.redeliverSpaceWebhookDelivery(...args),
    listAdminShares: (...args: unknown[]) => mocks.listAdminShares(...args),
    revokeAdminShare: (...args: unknown[]) => mocks.revokeAdminShare(...args),
    bulkRevokeAdminShares: (...args: unknown[]) => mocks.bulkRevokeAdminShares(...args),
    listAdminForms: (...args: unknown[]) => mocks.listAdminForms(...args),
    setAdminFormStatus: (...args: unknown[]) => mocks.setAdminFormStatus(...args),
    getRuntimeConfigNamespace: (...args: unknown[]) => mocks.getRuntimeConfigNamespace(...args),
    putRuntimeConfigNamespace: (...args: unknown[]) => mocks.putRuntimeConfigNamespace(...args),
    testDlpIp: (...args: unknown[]) => mocks.testDlpIp(...args),
    listDlpProtectedNodes: (...args: unknown[]) => mocks.listDlpProtectedNodes(...args),
    listAdminApprovals: (...args: unknown[]) => mocks.listAdminApprovals(...args),
    getAdminApprovalDiff: (...args: unknown[]) => mocks.getAdminApprovalDiff(...args),
    remindAdminApproval: (...args: unknown[]) => mocks.remindAdminApproval(...args),
    delegateAdminApproval: (...args: unknown[]) => mocks.delegateAdminApproval(...args),
    listAdminLocks: (...args: unknown[]) => mocks.listAdminLocks(...args),
    forceUnlockAdminLock: (...args: unknown[]) => mocks.forceUnlockAdminLock(...args),
    getAdminSearchStatus: (...args: unknown[]) => mocks.getAdminSearchStatus(...args),
    triggerAdminSearchReindex: (...args: unknown[]) => mocks.triggerAdminSearchReindex(...args),
    probeAdminSearch: (...args: unknown[]) => mocks.probeAdminSearch(...args),
    getAdminPreviewStatus: (...args: unknown[]) => mocks.getAdminPreviewStatus(...args),
    probeAdminPreviewExternal: (...args: unknown[]) => mocks.probeAdminPreviewExternal(...args),
    probeAdminPreviewOcr: (...args: unknown[]) => mocks.probeAdminPreviewOcr(...args),
    generateAdminWatermarkSample: (...args: unknown[]) =>
      mocks.generateAdminWatermarkSample(...args),
    getAdminNotificationsStatus: (...args: unknown[]) => mocks.getAdminNotificationsStatus(...args),
    generateAdminVapidKeys: (...args: unknown[]) => mocks.generateAdminVapidKeys(...args),
    testAdminPush: (...args: unknown[]) => mocks.testAdminPush(...args),
    listAdminImChannels: (...args: unknown[]) => mocks.listAdminImChannels(...args),
    createAdminImChannel: (...args: unknown[]) => mocks.createAdminImChannel(...args),
    updateAdminImChannel: (...args: unknown[]) => mocks.updateAdminImChannel(...args),
    deleteAdminImChannel: (...args: unknown[]) => mocks.deleteAdminImChannel(...args),
    testAdminImChannel: (...args: unknown[]) => mocks.testAdminImChannel(...args),
  }
})

function withQueryClient(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
}

const TINY_PNG_BASE64 =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='

describe('Governance, DLP, Webhooks, Shares & Diagnostics Console', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
      bearerToken: 'test-elevated-token',
      bearerExpiresAt: null,
    })

    mocks.adminListSpacesPaged.mockImplementation(async (params?: { page?: number }) => {
      const page = params?.page ?? 1
      if (page === 1) {
        return {
          items: [
            {
              spaceId: 'sp-eng',
              slug: 'engineering',
              name: 'Engineering Wiki',
              headRevision: 1,
              aclEpoch: 1,
              trashRetentionDays: 30,
              watermarkEnabled: false,
              ownerAccountId: 'acc-1',
              createdAt: '2026-12-01T00:00:00Z',
              updatedAt: '2026-12-01T00:00:00Z',
              effectiveCapabilities: [],
            },
          ],
          page: { page: 1, pageSize: 20, total: 2, hasMore: true },
        }
      }
      return {
        items: [
          {
            spaceId: 'sp-sec',
            slug: 'security',
            name: 'Security Vault',
            headRevision: 1,
            aclEpoch: 1,
            trashRetentionDays: 30,
            watermarkEnabled: true,
            ownerAccountId: 'acc-1',
            createdAt: '2026-12-01T00:00:00Z',
            updatedAt: '2026-12-01T00:00:00Z',
            effectiveCapabilities: [],
          },
        ],
        page: { page: 2, pageSize: 20, total: 2, hasMore: false },
      }
    })

    mocks.listAdminUsers.mockResolvedValue({
      items: [
        {
          accountId: 'acc-alice',
          uid: 101,
          username: 'alice',
          nickname: 'Alice Chen',
          email: 'alice@kanri.local',
        },
        {
          accountId: 'acc-bob',
          uid: 102,
          username: 'bob',
          nickname: 'Bob Tanaka',
          email: 'bob@kanri.local',
        },
      ],
      page: { page: 1, pageSize: 20, total: 2, hasMore: false },
    })
  })

  it('manages Global & Space Webhooks, reveals one-time secret, tests connectivity, and redelivers failed logs', async () => {
    const existingSub: AdminAPI.WebhookSubscription = {
      webhookId: 'wh-1',
      scope: 'global',
      name: 'SIEM Relay',
      url: 'https://siem.example.com/hook',
      secretPrefix: 'whsec_abcd12',
      events: ['node.*', 'share.*'],
      enabled: true,
      consecutiveFailures: 1,
      createdBy: 'acc-alice',
      createdAt: '2026-12-10T00:00:00Z',
      updatedAt: '2026-12-10T00:00:00Z',
    }
    mocks.listAdminWebhooks.mockResolvedValue([existingSub])
    mocks.createAdminWebhook.mockResolvedValue({
      ...existingSub,
      webhookId: 'wh-2',
      name: 'Audit Hook',
      url: 'https://audit.example.com/hook',
      secret: 'whsec_live_one_time_secret_999',
    })
    mocks.rotateAdminWebhookSecret.mockResolvedValue({
      ...existingSub,
      secret: 'whsec_rotated_secret_777',
    })
    mocks.testAdminWebhook.mockResolvedValue({
      deliveryId: 'del-test',
      webhookId: 'wh-1',
      eventId: 'evt-test',
      eventType: 'webhook.test',
      status: 'succeeded',
      attempts: 1,
      statusCode: 200,
      durationMs: 45,
      createdAt: '2026-12-11T10:00:00Z',
    })
    mocks.listAdminWebhookDeliveries.mockResolvedValue({
      items: [
        {
          deliveryId: 'del-fail-1',
          webhookId: 'wh-1',
          eventId: 'evt-1',
          eventType: 'node.updated',
          payloadJson: '{"event":"node.updated","nodeId":"nd-9"}',
          status: 'failed',
          attempts: 3,
          statusCode: 502,
          durationMs: 120,
          errorMessage: 'upstream timeout',
          createdAt: '2026-12-11T09:00:00Z',
        },
      ],
      total: 1,
    })
    mocks.redeliverAdminWebhookDelivery.mockResolvedValue({
      deliveryId: 'del-fail-1',
      webhookId: 'wh-1',
      eventId: 'evt-1',
      eventType: 'node.updated',
      status: 'succeeded',
      attempts: 4,
      statusCode: 200,
      durationMs: 30,
      createdAt: '2026-12-11T09:00:00Z',
    })
    mocks.listSpaceWebhooks.mockResolvedValue([
      {
        ...existingSub,
        webhookId: 'wh-sp-1',
        scope: 'space',
        spaceId: 'sp-sec',
        name: 'Vault Notifier',
      },
    ])

    const screen = await withQueryClient(<WebhooksPage />)
    await expect.element(screen.getByTestId('webhook-row-wh-1')).toHaveTextContent('SIEM Relay')

    // Create global webhook and verify one-time secret dialog
    await userEvent.click(screen.getByTestId('webhooks-create-btn'))
    await userEvent.fill(screen.getByTestId('webhook-name-input'), 'Audit Hook')
    await userEvent.fill(screen.getByTestId('webhook-url-input'), 'https://audit.example.com/hook')
    await userEvent.click(screen.getByTestId('webhook-save-btn'))
    expect(mocks.createAdminWebhook).toHaveBeenCalledWith({
      name: 'Audit Hook',
      url: 'https://audit.example.com/hook',
      events: ['node.*'],
      enabled: true,
    })
    await expect
      .element(screen.getByTestId('webhook-secret-value'))
      .toHaveTextContent('whsec_live_one_time_secret_999')
    await userEvent.click(screen.getByRole('button', { name: 'I have saved this secret' }))

    // Connectivity test
    await userEvent.click(screen.getByTestId('webhook-test-btn-wh-1'))
    expect(mocks.testAdminWebhook).toHaveBeenCalledWith('wh-1')

    // Rotate secret via ConfirmDialog
    await userEvent.click(screen.getByTestId('webhook-rotate-btn-wh-1'))
    await userEvent.click(screen.getByRole('button', { name: 'Rotate Secret' }).last())
    expect(mocks.rotateAdminWebhookSecret).toHaveBeenCalledWith('wh-1')
    await expect
      .element(screen.getByTestId('webhook-secret-value'))
      .toHaveTextContent('whsec_rotated_secret_777')
    await userEvent.click(screen.getByRole('button', { name: 'I have saved this secret' }))

    // Delivery logs drawer: expand payload JSON & redeliver failed item
    await userEvent.click(screen.getByTestId('webhook-deliveries-btn-wh-1'))
    await expect.element(screen.getByTestId('webhook-delivery-del-fail-1')).toBeVisible()
    await userEvent.click(screen.getByTestId('webhook-delivery-toggle-del-fail-1'))
    await expect
      .element(screen.getByTestId('webhook-delivery-payload-del-fail-1'))
      .toHaveTextContent('node.updated')
    await userEvent.click(screen.getByTestId('webhook-redeliver-btn-del-fail-1'))
    expect(mocks.redeliverAdminWebhookDelivery).toHaveBeenCalledWith('wh-1', 'del-fail-1')
    await userEvent.keyboard('{Escape}')

    // Space Webhooks tab with paginated RemoteEntityCombobox ("Load more" -> select page 2 space)
    await userEvent.click(screen.getByTestId('webhooks-tab-space'))
    await userEvent.click(screen.getByTestId('webhooks-space-combobox'))
    await expect
      .element(screen.getByTestId('webhooks-space-combobox-option-sp-eng'))
      .toHaveTextContent('Engineering Wiki')
    await userEvent.click(screen.getByTestId('webhooks-space-combobox-load-more'))
    await expect
      .element(screen.getByTestId('webhooks-space-combobox-option-sp-sec'))
      .toHaveTextContent('Security Vault')
    await userEvent.click(screen.getByTestId('webhooks-space-combobox-option-sp-sec'))

    expect(mocks.listSpaceWebhooks).toHaveBeenCalledWith('sp-sec')
    await expect
      .element(screen.getByTestId('webhook-row-wh-sp-1'))
      .toHaveTextContent('Vault Notifier')
  })

  it('supports RemoteMultiSelect paginated selection and chip removal without showing raw UUIDs', async () => {
    function Harness() {
      const [vals, setVals] = useState<string[]>([])
      return (
        <RemoteMultiSelect
          queryKeyPrefix='test-multi'
          fetchPage={async ({ page }) => ({
            items:
              page === 1
                ? [{ value: 'uuid-1', label: 'Platform Space' }]
                : [{ value: 'uuid-2', label: 'Finance Space' }],
            hasMore: page === 1,
          })}
          values={vals}
          onChange={(next) => setVals(next)}
          testId='multi-space-picker'
        />
      )
    }

    const screen = await withQueryClient(<Harness />)
    await userEvent.click(screen.getByTestId('multi-space-picker'))
    await userEvent.click(screen.getByTestId('multi-space-picker-option-uuid-1'))
    await userEvent.click(screen.getByTestId('multi-space-picker-load-more'))
    await userEvent.click(screen.getByTestId('multi-space-picker-option-uuid-2'))
    await userEvent.keyboard('{Escape}')

    await expect.element(screen.getByText('Platform Space')).toBeVisible()
    await expect.element(screen.getByText('Finance Space')).toBeVisible()
    await userEvent.click(screen.getByTestId('multi-space-picker-remove-uuid-1'))
    await expect.element(screen.getByText('2 selected')).not.toBeInTheDocument()
  })

  it('lists cross-space shares and executes bulk emergency revoke via ConfirmDialog', async () => {
    mocks.listAdminShares.mockResolvedValue({
      items: [
        {
          shareId: 'sh-1',
          spaceId: 'sp-eng',
          spaceName: 'Engineering Wiki',
          nodeId: 'nd-1',
          nodeName: 'Q4-Roadmap.md',
          nodeKind: 'file',
          mode: 'view',
          accessScope: 'public',
          hasPassword: false,
          active: true,
          viewCount: 42,
          maxViews: 100,
          createdBy: 'acc-alice',
          createdAt: '2026-12-10T00:00:00Z',
        },
        {
          shareId: 'sh-2',
          spaceId: 'sp-sec',
          spaceName: 'Security Vault',
          nodeId: 'nd-2',
          nodeName: 'Incident-Runbook.md',
          nodeKind: 'file',
          mode: 'download',
          accessScope: 'internal',
          hasPassword: true,
          active: true,
          viewCount: 5,
          createdBy: 'acc-bob',
          createdAt: '2026-12-10T01:00:00Z',
        },
      ] satisfies AdminAPI.AdminShareItem[],
      page: { page: 1, pageSize: 25, total: 2, hasMore: false },
    })
    mocks.bulkRevokeAdminShares.mockResolvedValue({ revokedCount: 2, failedIds: [] })

    const screen = await withQueryClient(<SharesPage />)
    await expect.element(screen.getByTestId('share-row-sh-1')).toHaveTextContent('Q4-Roadmap.md')
    await expect.element(screen.getByTestId('share-row-sh-1')).toHaveTextContent('Alice Chen')

    // Select both rows -> floating bulk revoke bar appears
    await userEvent.click(screen.getByTestId('share-select-sh-1'))
    await userEvent.click(screen.getByTestId('share-select-sh-2'))
    await expect.element(screen.getByTestId('shares-bulk-bar')).toBeVisible()

    // Confirm bulk emergency revoke
    await userEvent.click(screen.getByTestId('shares-bulk-revoke-btn'))
    await userEvent.click(screen.getByRole('button', { name: 'Revoke All Selected' }).last())
    expect(mocks.bulkRevokeAdminShares).toHaveBeenCalledWith(['sh-1', 'sh-2'])
  })

  it('governs standalone forms across spaces with tab sync, ConfirmDialog pause/close, resume, and RBAC gating', async () => {
    const onSearchChange = vi.fn()
    mocks.listAdminShares.mockResolvedValue({
      items: [],
      page: { page: 1, pageSize: 25, total: 0, hasMore: false },
    })
    mocks.listAdminForms.mockResolvedValue({
      items: [
        {
          formId: 'frm-1',
          spaceId: 'sp-eng',
          nodeId: 'nd-frm-1',
          title: 'Vendor Security Intake',
          mode: 'intake',
          status: 'collecting',
          accessScope: 'public_anonymous',
          submissionCount: 18,
          guestAttachmentCount: 4,
          guestAttachmentBytes: 2_097_152,
          updatedAt: 1766700000000,
        },
        {
          formId: 'frm-2',
          spaceId: 'sp-sec',
          nodeId: 'nd-frm-2',
          title: 'Quarterly Pulse Survey',
          mode: 'survey',
          status: 'paused',
          accessScope: 'org_authenticated',
          submissionCount: 0,
          updatedAt: 1766600000000,
        },
      ] satisfies AdminAPI.AdminFormSummary[],
      total: 2,
    })
    mocks.setAdminFormStatus.mockResolvedValue({
      formId: 'frm-1',
      spaceId: 'sp-eng',
      nodeId: 'nd-frm-1',
      shareToken: 'tok-1',
      status: 'paused',
      accessScope: 'public_anonymous',
      hasPassword: false,
      maxSubmissionsTotal: 0,
      maxSubmissionsPerUser: 0,
      allowSubmitterViewOwn: false,
      allowSubmitterEditOwn: false,
      recordSubmitterIdentity: false,
      updatedAt: 1766705000000,
    })

    const screen = await withQueryClient(
      <SharesPage initialSearch={{ tab: 'forms' }} onSearchChange={onSearchChange} />,
    )

    await expect.element(screen.getByTestId('form-row-frm-1')).toHaveTextContent('Vendor Security Intake')
    await expect.element(screen.getByTestId('form-row-frm-1')).toHaveTextContent('Engineering Wiki')
    await expect.element(screen.getByTestId('form-row-frm-1')).toHaveTextContent('Public Anonymous')
    await expect.element(screen.getByTestId('form-row-frm-1')).toHaveTextContent('2.0 MB')
    await expect.element(screen.getByTestId('form-row-frm-2')).toHaveTextContent('Quarterly Pulse Survey')
    expect(onSearchChange).toHaveBeenCalledWith(expect.objectContaining({ tab: 'forms' }))

    // Pause collecting form via ConfirmDialog
    await userEvent.click(screen.getByTestId('form-pause-btn-frm-1'))
    await userEvent.click(screen.getByRole('button', { name: 'Pause' }).last())
    expect(mocks.setAdminFormStatus).toHaveBeenCalledWith('frm-1', 'paused')

    // Close collecting form via destructive ConfirmDialog
    await userEvent.click(screen.getByTestId('form-close-btn-frm-1'))
    await userEvent.click(screen.getByRole('button', { name: 'Close' }).last())
    expect(mocks.setAdminFormStatus).toHaveBeenCalledWith('frm-1', 'closed')

    // Resume paused form directly
    await userEvent.click(screen.getByTestId('form-resume-btn-frm-2'))
    expect(mocks.setAdminFormStatus).toHaveBeenCalledWith('frm-2', 'collecting')

    // Read-only RBAC hides write controls while keeping audit table visible
    useAuthStore.setState({
      isSuperAdmin: false,
      permissions: ['admin.shares.read'],
    })
    await expect.element(screen.getByTestId('form-pause-btn-frm-1')).not.toBeInTheDocument()
    await expect.element(screen.getByTestId('form-close-btn-frm-1')).not.toBeInTheDocument()
  })

  it('validates CIDR syntax in real time, saves DLP policy, lists protected nodes, and runs live IP tester', async () => {
    const dlpView: AdminAPI.RuntimeConfigNamespaceView = {
      namespace: 'security.dlp',
      version: 3,
      values: {
        downloadAllowedCidrs: '10.0.0.0/8',
        downloadDeniedCidrs: ['198.51.100.0/24'],
        syncAllowedCidrs: '',
        syncDeniedCidrs: [],
        trustedInternalCidrs: '10.0.0.0/8',
        stepUpTtlMinutes: 15,
        requireStepUpOnAclChange: true,
        requireStepUpOnSensitiveDownload: true,
        sensitivityLabelsEnabled: true,
      },
      defaults: {},
      schema: {
        namespace: 'security.dlp',
        owner: 'domains.dlp',
        fields: [
          { key: 'downloadAllowedCidrs', type: 'string', hotReload: true },
          { key: 'downloadDeniedCidrs', type: 'string_list', hotReload: true },
          { key: 'syncAllowedCidrs', type: 'string', hotReload: true },
          { key: 'syncDeniedCidrs', type: 'string_list', hotReload: true },
          { key: 'trustedInternalCidrs', type: 'string', hotReload: true },
        ],
      },
    }
    mocks.getRuntimeConfigNamespace.mockResolvedValue(dlpView)
    mocks.putRuntimeConfigNamespace.mockResolvedValue({ ...dlpView, version: 4 })
    mocks.listDlpProtectedNodes.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-sec',
          spaceName: 'Security Vault',
          nodeId: 'nd-secret',
          nodeName: 'Board-Minutes',
          nodeKind: 'folder',
          inheritParent: false,
          requireStepUp2FA: true,
          approvalRequired: true,
          allowedCidrs: ['10.20.0.0/16'],
          updatedAt: '2026-12-11T08:00:00Z',
        },
      ] satisfies AdminAPI.DlpProtectedNode[],
      total: 1,
      page: 1,
      pageSize: 25,
    })
    mocks.testDlpIp.mockResolvedValue({
      clientIp: '198.51.100.77',
      scope: 'download',
      allowed: false,
      matchedRule: '198.51.100.0/24',
      matchKind: 'denylist',
      reason: 'Matched download denylist CIDR',
    } satisfies AdminAPI.DlpIpTestResult)

    const screen = await withQueryClient(<DlpCenterPage />)
    await expect
      .element(screen.getByTestId('dlp-cidr-download-allow-chip-10.0.0.0/8'))
      .toBeVisible()

    // Invalid CIDR triggers real-time validation error and disables Add
    await userEvent.fill(screen.getByTestId('dlp-cidr-download-allow-input'), '999.0.0.1/44')
    await expect.element(screen.getByTestId('dlp-cidr-download-allow-error')).toBeVisible()
    await expect.element(screen.getByTestId('dlp-cidr-download-allow-add')).toBeDisabled()

    // Valid CIDR clears error and adds chip, then saves policy
    await userEvent.fill(screen.getByTestId('dlp-cidr-download-allow-input'), '172.16.0.0/12')
    await expect.element(screen.getByTestId('dlp-cidr-download-allow-add')).toBeEnabled()
    await userEvent.click(screen.getByTestId('dlp-cidr-download-allow-add'))
    await expect
      .element(screen.getByTestId('dlp-cidr-download-allow-chip-172.16.0.0/12'))
      .toBeVisible()

    await userEvent.click(screen.getByTestId('dlp-save-policy-btn'))
    expect(mocks.putRuntimeConfigNamespace).toHaveBeenCalledWith(
      'security.dlp',
      expect.objectContaining({
        downloadAllowedCidrs: '10.0.0.0/8, 172.16.0.0/12',
        downloadDeniedCidrs: ['198.51.100.0/24'],
      }),
      expect.any(String),
    )

    // Protected Directories inventory tab
    await userEvent.click(screen.getByTestId('dlp-tab-protected-nodes'))
    await expect
      .element(screen.getByTestId('dlp-protected-node-nd-secret'))
      .toHaveTextContent('Board-Minutes')

    // Live IP Policy Tester tab
    await userEvent.click(screen.getByTestId('dlp-tab-ip-tester'))
    await userEvent.fill(screen.getByTestId('dlp-tester-ip-input'), '198.51.100.77')
    await userEvent.click(screen.getByTestId('dlp-tester-draft-switch'))
    await userEvent.click(screen.getByTestId('dlp-tester-run-btn'))

    expect(mocks.testDlpIp).toHaveBeenCalledWith(
      expect.objectContaining({
        clientIp: '198.51.100.77',
        scope: 'download',
      }),
    )
    await expect
      .element(screen.getByTestId('dlp-tester-verdict'))
      .toHaveTextContent('Access Denied')
    await expect
      .element(screen.getByTestId('dlp-tester-verdict'))
      .toHaveTextContent('198.51.100.0/24')
  })

  it('supervises cross-space approvals (diff, remind cooldown, delegate) and force-unlocks document locks', async () => {
    mocks.listAdminApprovals.mockResolvedValue({
      items: [
        {
          requestId: 'apr-1',
          spaceId: 'sp-eng',
          spaceName: 'Engineering Wiki',
          nodeId: 'nd-spec',
          nodeName: 'API-Spec.md',
          status: 'pending',
          submitterAccountId: 'acc-alice',
          currentStageIndex: 0,
          escalationCount: 1,
          remindCount: 2,
          stages: [
            {
              index: 0,
              name: 'Security Review',
              status: 'pending',
              reviewerAccountIds: ['acc-bob'],
              requiredApprovals: 1,
              approvals: [],
              dueAt: '2026-12-01T00:00:00Z',
            },
          ],
          createdAt: '2026-11-30T00:00:00Z',
          updatedAt: '2026-12-01T00:00:00Z',
        },
      ] satisfies AdminAPI.AdminApprovalItem[],
      summary: {
        pendingCount: 4,
        approvedCount: 12,
        rejectedCount: 1,
        withdrawnCount: 0,
        expiredCount: 0,
        escalatedPendingCount: 1,
        overduePendingCount: 2,
        avgTurnaroundMs: 3_600_000,
      },
      page: { page: 1, pageSize: 25, total: 1, hasMore: false },
    })
    mocks.getAdminApprovalDiff.mockResolvedValue({
      requestId: 'apr-1',
      nodeId: 'nd-spec',
      baseVersionNo: 3,
      lines: [
        { op: 'del', text: 'old-timeout: 10s', oldLine: 4 },
        { op: 'add', text: 'new-timeout: 30s', newLine: 4 },
      ],
    } satisfies AdminAPI.ApprovalDiff)
    mocks.remindAdminApproval.mockRejectedValueOnce(
      new KanriAdminError(429, 'approvals.remind_cooldown', 'Cooldown active', undefined, {
        retryAfterSeconds: 180,
      }),
    )
    mocks.delegateAdminApproval.mockResolvedValue({ requestId: 'apr-1', status: 'pending' })
    mocks.listAdminLocks.mockResolvedValue({
      items: [
        {
          spaceId: 'sp-eng',
          spaceName: 'Engineering Wiki',
          nodeId: 'nd-locked',
          nodeName: 'Release-Plan.md',
          holderId: 'acc-bob',
          kind: 'exclusive',
          reason: 'Editing Q4 milestones',
          acquiredAt: '2026-12-11T08:00:00Z',
          expiresAt: '2026-12-11T12:00:00Z',
        },
      ] satisfies AdminAPI.AdminLockItem[],
      page: { page: 1, pageSize: 25, total: 1, hasMore: false },
    })
    mocks.forceUnlockAdminLock.mockResolvedValue(undefined)

    const screen = await withQueryClient(<GovernancePage />)
    await expect.element(screen.getByTestId('governance-kpi-pending')).toHaveTextContent('4')
    await expect.element(screen.getByTestId('governance-kpi-overdue')).toHaveTextContent('2')
    await expect.element(screen.getByTestId('approval-row-apr-1')).toHaveTextContent('API-Spec.md')

    // Inspect Diff
    await userEvent.click(screen.getByTestId('approval-diff-btn-apr-1'))
    await expect
      .element(screen.getByTestId('approval-diff-dialog'))
      .toHaveTextContent('new-timeout: 30s')
    await userEvent.keyboard('{Escape}')

    // Remind (handles 429 cooldown without throwing)
    await userEvent.click(screen.getByTestId('approval-remind-btn-apr-1'))
    expect(mocks.remindAdminApproval).toHaveBeenCalledWith('apr-1')

    // Delegate reviewer via RemoteEntityCombobox
    await userEvent.click(screen.getByTestId('approval-delegate-btn-apr-1'))
    await userEvent.click(screen.getByTestId('approval-delegate-to-combobox'))
    await userEvent.click(screen.getByTestId('approval-delegate-to-combobox-option-acc-alice'))
    await userEvent.fill(screen.getByTestId('approval-delegate-reason-input'), 'Reviewer OOO')
    await userEvent.click(screen.getByTestId('approval-delegate-submit-btn'))
    expect(mocks.delegateAdminApproval).toHaveBeenCalledWith('apr-1', {
      fromAccountId: 'acc-bob',
      toAccountId: 'acc-alice',
      reason: 'Reviewer OOO',
    })

    // Active Document Locks tab + Force Unlock with reason
    await userEvent.click(screen.getByTestId('governance-tab-locks'))
    await expect
      .element(screen.getByTestId('lock-row-nd-locked'))
      .toHaveTextContent('Release-Plan.md')
    await userEvent.click(screen.getByTestId('lock-force-unlock-btn-nd-locked'))
    await userEvent.fill(
      screen.getByTestId('lock-force-unlock-reason-input'),
      'Session abandoned',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Force Unlock' }).last())
    expect(mocks.forceUnlockAdminLock).toHaveBeenCalledWith(
      'sp-eng',
      'nd-locked',
      'Session abandoned',
    )
  })

  it('runs Diagnostics Center tools: Search probe & reindex, Watermark PNG sample, VAPID generation, and IM channels', async () => {
    mocks.getAdminSearchStatus.mockResolvedValue({
      enabled: true,
      driver: 'meilisearch',
      ready: true,
      indexExists: true,
      docCount: 1280,
      serverVersion: '1.11.0',
      latencyMs: 12,
      lastReindexJob: 'job-reidx-7',
      lastReindexAt: '2026-12-11T05:00:00Z',
    } satisfies AdminAPI.AdminSearchStatus)
    mocks.probeAdminSearch.mockResolvedValue({
      driver: 'meilisearch',
      healthy: true,
      indexExists: true,
      docCount: 1280,
      serverVersion: '1.11.0',
      latencyMs: 9,
      message: 'Connected to Meilisearch',
    })
    mocks.triggerAdminSearchReindex.mockResolvedValue({ queued: true, jobId: 'job-99' })

    mocks.getAdminPreviewStatus.mockResolvedValue({
      enabled: true,
      externalConfigured: true,
      externalEnabled: true,
      externalUrl: 'http://gotenberg:3000',
      cjkFontConfigured: true,
      watermarkEnabled: true,
      watermarkTiled: true,
      watermarkOpacity: 0.2,
      watermarkRotation: -30,
      watermarkFontSize: 24,
      ocrEnabled: true,
      ocrDriver: 'http',
      artifactCount: 54,
      artifactTotalBytes: 8 * 1024 * 1024,
    } satisfies AdminAPI.AdminPreviewStatus)
    mocks.probeAdminPreviewExternal.mockResolvedValue({
      configured: true,
      healthy: true,
      statusCode: 200,
      latencyMs: 21,
      version: '8.14.0',
    })
    mocks.probeAdminPreviewOcr.mockResolvedValue({
      driver: 'http',
      healthy: true,
      latencyMs: 38,
      sampleOut: 'KANRI OK',
    })
    mocks.generateAdminWatermarkSample.mockResolvedValue({
      mimeType: 'image/png',
      dataBase64: TINY_PNG_BASE64,
      width: 640,
      height: 360,
      text: 'CONFIDENTIAL · Kanri Demo',
    })

    mocks.getAdminNotificationsStatus.mockResolvedValue({
      vapidConfigured: true,
      fcmConfigured: false,
      apnsConfigured: false,
      mobileGatewayConfigured: false,
      inAppEnabled: true,
      emailEnabled: true,
      pushEnabled: true,
      imEnabled: true,
      imChannelCount: 1,
      imEnabledChannelCount: 1,
      activePushDeviceCount: 7,
      digestPendingCount: 0,
    } satisfies AdminAPI.AdminNotificationsStatus)
    mocks.generateAdminVapidKeys.mockResolvedValue({
      vapidPublicKey: 'BPubKey123456',
      vapidPrivateKey: 'PrivKey987654',
      vapidSubject: 'mailto:admin@example.com',
      applied: true,
    })
    mocks.testAdminPush.mockResolvedValue({
      attempted: 1,
      delivered: 1,
      failed: 0,
      results: [{ channel: 'webpush', delivered: true, statusCode: 201, latencyMs: 65 }],
    })
    mocks.listAdminImChannels.mockResolvedValue([
      {
        channelId: 'im-1',
        name: 'SecOps Feishu',
        provider: 'feishu',
        webhookUrl: 'https://open.feishu.cn/open-apis/bot/v2/hook/abc',
        hasSecret: true,
        events: ['approval.*'],
        enabled: true,
        lastStatus: 'ok',
        createdAt: '2026-12-10T00:00:00Z',
        updatedAt: '2026-12-10T00:00:00Z',
      },
    ] satisfies AdminAPI.AdminImChannel[])
    mocks.createAdminImChannel.mockResolvedValue({
      channelId: 'im-2',
      name: 'Slack Alerts',
      provider: 'slack',
      webhookUrl: 'https://hooks.slack.com/services/T/B/X',
      hasSecret: false,
      events: ['approval.*'],
      enabled: true,
      createdAt: '2026-12-11T00:00:00Z',
      updatedAt: '2026-12-11T00:00:00Z',
    })
    mocks.testAdminImChannel.mockResolvedValue({
      channelId: 'im-1',
      channel: 'feishu',
      delivered: true,
      statusCode: 200,
      latencyMs: 88,
    })

    const screen = await withQueryClient(<DiagnosticsPanel />)

    // 1. Search status, probe & global reindex
    await expect.element(screen.getByTestId('diag-search-driver')).toHaveTextContent('meilisearch')
    await expect.element(screen.getByTestId('diag-search-doccount')).toHaveTextContent('1280')
    await userEvent.fill(screen.getByTestId('diag-search-probe-endpoint'), 'http://127.0.0.1:7700')
    await userEvent.click(screen.getByTestId('diag-search-probe-btn'))
    expect(mocks.probeAdminSearch).toHaveBeenCalledWith(
      expect.objectContaining({ driver: 'meilisearch', endpoint: 'http://127.0.0.1:7700' }),
    )
    await expect
      .element(screen.getByTestId('diag-search-probe-result'))
      .toHaveTextContent('Connected to Meilisearch')

    await userEvent.click(screen.getByTestId('diag-search-reindex-global-btn'))
    await userEvent.click(screen.getByRole('button', { name: 'Rebuild Full Index' }).last())
    expect(mocks.triggerAdminSearchReindex).toHaveBeenCalledWith(undefined)

    // 2. Preview, Gotenberg probe, OCR probe & Watermark PNG sample
    await userEvent.click(screen.getByTestId('diag-tab-preview'))
    await userEvent.click(screen.getByTestId('diag-ext-probe-btn'))
    expect(mocks.probeAdminPreviewExternal).toHaveBeenCalledTimes(1)
    await expect.element(screen.getByTestId('diag-ext-probe-result')).toHaveTextContent('8.14.0')

    await userEvent.click(screen.getByTestId('diag-ocr-probe-btn'))
    expect(mocks.probeAdminPreviewOcr).toHaveBeenCalledTimes(1)
    await expect.element(screen.getByTestId('diag-ocr-probe-result')).toHaveTextContent('KANRI OK')

    await userEvent.click(screen.getByTestId('diag-wm-generate-btn'))
    expect(mocks.generateAdminWatermarkSample).toHaveBeenCalledTimes(1)
    await expect.element(screen.getByTestId('diag-wm-sample-img')).toBeVisible()

    // 3. Notifications, VAPID generation, Test Push & IM Channels
    await userEvent.click(screen.getByTestId('diag-tab-notifications'))
    await expect.element(screen.getByTestId('diag-notif-devices')).toHaveTextContent('7')

    await userEvent.click(screen.getByTestId('diag-vapid-generate-btn'))
    await userEvent.click(screen.getByRole('button', { name: 'Generate VAPID Keypair' }).last())
    expect(mocks.generateAdminVapidKeys).toHaveBeenCalledWith({
      apply: true,
      subject: 'mailto:admin@example.com',
    })
    await expect.element(screen.getByTestId('diag-vapid-result')).toHaveTextContent('BPubKey123456')

    await userEvent.click(screen.getByTestId('diag-push-send-btn'))
    expect(mocks.testAdminPush).toHaveBeenCalledTimes(1)
    await expect.element(screen.getByTestId('diag-push-result')).toHaveTextContent('Delivered: 1')

    await expect.element(screen.getByTestId('diag-im-row-im-1')).toHaveTextContent('SecOps Feishu')
    await userEvent.click(screen.getByTestId('diag-im-test-im-1'))
    expect(mocks.testAdminImChannel).toHaveBeenCalledWith('im-1', expect.any(Object))

    await userEvent.click(screen.getByTestId('diag-im-create-btn'))
    await userEvent.fill(screen.getByTestId('diag-im-name-input'), 'Slack Alerts')
    await userEvent.selectOptions(screen.getByTestId('diag-im-provider-select'), 'slack')
    await userEvent.fill(
      screen.getByTestId('diag-im-url-input'),
      'https://hooks.slack.com/services/T/B/X',
    )
    await userEvent.click(screen.getByTestId('diag-im-save-btn'))
    expect(mocks.createAdminImChannel).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Slack Alerts',
        provider: 'slack',
        webhookUrl: 'https://hooks.slack.com/services/T/B/X',
      }),
    )
  })
})
