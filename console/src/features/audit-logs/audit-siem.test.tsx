import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { AuditLogsPage } from './index'

const mockListAdminUsers = vi.fn()
const mockQueryAuditLogs = vi.fn()
const mockVerifyAuditChain = vi.fn()
const mockListAuditSIEMSinks = vi.fn()
const mockCreateAuditSIEMSink = vi.fn()
const mockTestAuditSIEMSink = vi.fn()
const mockListAuditSIEMDLQ = vi.fn()
const mockRetryAuditSIEMDLQ = vi.fn()

vi.mock('@/components/console-header', () => ({ ConsoleHeader: () => null }))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminUsers: (...args: unknown[]) => mockListAdminUsers(...args),
    queryAuditLogs: (...args: unknown[]) => mockQueryAuditLogs(...args),
    verifyAuditChain: (...args: unknown[]) => mockVerifyAuditChain(...args),
    listAuditSIEMSinks: (...args: unknown[]) => mockListAuditSIEMSinks(...args),
    createAuditSIEMSink: (...args: unknown[]) => mockCreateAuditSIEMSink(...args),
    testAuditSIEMSink: (...args: unknown[]) => mockTestAuditSIEMSink(...args),
    listAuditSIEMDLQ: (...args: unknown[]) => mockListAuditSIEMDLQ(...args),
    retryAuditSIEMDLQ: (...args: unknown[]) => mockRetryAuditSIEMDLQ(...args),
  }
})

function renderAuditPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <AuditLogsPage />
    </QueryClientProvider>,
  )
}

describe('AuditLogsPage Hash Chain Verification & SIEM Forwarding', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['*'],
      bearerToken: 'audit-elevated-token',
      bearerExpiresAt: null,
    })
    mockListAdminUsers.mockResolvedValue({ items: [] })
    mockQueryAuditLogs.mockResolvedValue({
      items: [
        {
          id: 'fact-001',
          correlationId: 'corr-abc',
          action: 'secrets.envelope.rotate',
          actor: 'uuid:acc-admin',
          object: 'secret:keyring',
          outcome: 'succeeded',
          occurredAt: '2026-12-11T12:00:00Z',
          chainStream: 'global',
          chainSeq: 42,
          prevHash: 'aaaa1111',
          entryHash: 'bbbb2222',
        } satisfies AdminAPI.AuditFact,
      ],
      page: { page: 1, pageSize: 50, total: 1, hasMore: false },
    })
    mockVerifyAuditChain.mockResolvedValue({
      stream: 'global',
      valid: true,
      checkedCount: 42,
      firstSeq: 1,
      lastSeq: 42,
      anchorSeq: 40,
      anchorHash: 'anchor-sha256-xyz',
      anomalies: [],
    } satisfies AdminAPI.AuditChainVerifyResult)
    mockListAuditSIEMSinks.mockResolvedValue([
      {
        sinkId: 'sink-wh-1',
        name: 'Primary Webhook',
        kind: 'webhook',
        enabled: true,
        endpoint: 'https://siem.example.com/hook',
        hasSecret: true,
        actionPrefixes: ['auth.', 'retention.'],
        lastSeq: 40,
        deliveredTotal: 40,
        failedTotal: 1,
        createdAt: '2026-12-10T00:00:00Z',
        updatedAt: '2026-12-11T00:00:00Z',
      } satisfies AdminAPI.AuditSIEMSink,
    ])
    mockListAuditSIEMDLQ.mockResolvedValue([
      {
        dlqId: 'dlq-1',
        sinkId: 'sink-wh-1',
        fromSeq: 41,
        toSeq: 42,
        eventCount: 2,
        lastError: 'connection timeout',
        attempts: 3,
        createdAt: '2026-12-11T10:00:00Z',
        updatedAt: '2026-12-11T10:05:00Z',
      } satisfies AdminAPI.AuditSIEMDLQEntry,
    ])
  })

  it('searches by arbitrary actor, inspects hash chain proof, verifies chain, and manages SIEM + DLQ', async () => {
    mockTestAuditSIEMSink.mockResolvedValue({ ok: true, sinkId: 'sink-wh-1' })
    mockRetryAuditSIEMDLQ.mockResolvedValue({ ok: true, dlqId: 'dlq-1' })
    mockCreateAuditSIEMSink.mockResolvedValue({
      sinkId: 'sink-syslog-2',
      name: 'SOC Syslog',
      kind: 'syslog_rfc5424',
      enabled: true,
      endpoint: 'soc.internal:6514',
      protocol: 'tcp+tls',
      hasSecret: false,
      actionPrefixes: [],
      lastSeq: 0,
      deliveredTotal: 0,
      failedTotal: 0,
      createdAt: '2026-12-11T12:00:00Z',
      updatedAt: '2026-12-11T12:00:00Z',
    })

    const screen = await renderAuditPage()

    // Arbitrary actor filter + search
    await userEvent.fill(screen.getByTestId('audit-filter-actor'), 'acc-custom-999')
    await userEvent.click(screen.getByTestId('audit-search-submit'))
    expect(mockQueryAuditLogs).toHaveBeenCalledWith(
      'audit-elevated-token',
      expect.objectContaining({ actor: 'uuid:acc-custom-999' }),
    )

    // Open Row Detail drawer and confirm hash chain fields render
    await userEvent.click(screen.getByTestId('audit-detail-btn-fact-001'))
    await expect.element(screen.getByTestId('audit-detail-hash-chain')).toHaveTextContent('bbbb2222')
    await expect.element(screen.getByTestId('audit-detail-hash-chain')).toHaveTextContent('#42')
    await userEvent.keyboard('{Escape}')

    // Verify Hash Chain dialog
    await userEvent.click(screen.getByTestId('audit-verify-open-btn'))
    await userEvent.click(screen.getByTestId('audit-verify-submit'))
    expect(mockVerifyAuditChain).toHaveBeenCalledWith('audit-elevated-token', expect.any(Object))
    await expect.element(screen.getByTestId('audit-verify-result')).toHaveTextContent('anchor-sha256-xyz')
    await userEvent.keyboard('{Escape}')

    // Switch to SIEM Forwarding tab
    await userEvent.click(screen.getByTestId('audit-tab-siem'))
    await expect.element(screen.getByTestId('siem-sink-row-sink-wh-1')).toBeVisible()

    // Test Sink connectivity
    await userEvent.click(screen.getByTestId('siem-sink-test-sink-wh-1'))
    expect(mockTestAuditSIEMSink).toHaveBeenCalledWith('audit-elevated-token', 'sink-wh-1')

    // Retry DLQ entry
    await userEvent.click(screen.getByTestId('siem-dlq-retry-dlq-1'))
    expect(mockRetryAuditSIEMDLQ).toHaveBeenCalledWith('audit-elevated-token', 'dlq-1')

    // Create a new Syslog sink
    await userEvent.click(screen.getByTestId('siem-create-sink-btn'))
    await userEvent.fill(screen.getByTestId('siem-form-name'), 'SOC Syslog')
    await userEvent.selectOptions(screen.getByTestId('siem-form-kind'), 'syslog_rfc5424')
    await userEvent.fill(screen.getByTestId('siem-form-endpoint'), 'soc.internal:6514')
    await userEvent.selectOptions(screen.getByTestId('siem-form-protocol'), 'tcp+tls')
    await userEvent.click(screen.getByTestId('siem-form-submit'))
    expect(mockCreateAuditSIEMSink).toHaveBeenCalledWith(
      'audit-elevated-token',
      expect.objectContaining({
        name: 'SOC Syslog',
        kind: 'syslog_rfc5424',
        endpoint: 'soc.internal:6514',
        protocol: 'tcp+tls',
      }),
    )
  })
})
