import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as AdminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { useAuthStore } from '@/stores/auth-store'
import { DlpCenterPage } from './index'

const mockGetRC = vi.fn()
const mockPutRC = vi.fn()
const mockListProtectedNodes = vi.fn()
const mockListDlpScanEvents = vi.fn()
const mockProbeDlpAntivirus = vi.fn()
const mockListDlpQuarantine = vi.fn()
const mockReleaseQuarantine = vi.fn()

vi.mock('@/components/console-header', () => ({
  ConsoleHeader: () => <header data-testid='mock-console-header' />,
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => <a href={to}>{children}</a>,
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    getRuntimeConfigNamespace: (...args: unknown[]) => mockGetRC(...args),
    putRuntimeConfigNamespace: (...args: unknown[]) => mockPutRC(...args),
    listDlpProtectedNodes: (...args: unknown[]) => mockListProtectedNodes(...args),
    listDlpScanEvents: (...args: unknown[]) => mockListDlpScanEvents(...args),
    probeDlpAntivirus: (...args: unknown[]) => mockProbeDlpAntivirus(...args),
    listDlpQuarantine: (...args: unknown[]) => mockListDlpQuarantine(...args),
    releaseDlpQuarantineBlob: (...args: unknown[]) => mockReleaseQuarantine(...args),
  }
})

function renderDlpPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <DlpCenterPage />
    </QueryClientProvider>,
  )
}

describe('DlpCenterPage Content DLP & Antivirus', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    useAuthStore.setState({
      isSuperAdmin: true,
      permissions: ['admin.dlp.read', 'admin.dlp.write', 'admin.runtimeconfig.write'],
    })
    mockGetRC.mockResolvedValue({
      namespace: 'security.dlp',
      version: 3,
      values: {
        contentScanEnabled: true,
        contentScanMode: 'block',
        avScanEnabled: true,
        avProvider: 'clamav',
        avEndpoint: 'tcp://clamav:3310',
      },
      defaults: {},
      schema: { namespace: 'security.dlp', owner: 'domains.dlp', fields: [] },
    })
    mockPutRC.mockResolvedValue({
      namespace: 'security.dlp',
      version: 4,
      values: { contentScanEnabled: true },
      defaults: {},
      schema: { namespace: 'security.dlp', owner: 'domains.dlp', fields: [] },
    })
    mockListProtectedNodes.mockResolvedValue({ items: [], total: 0 })
    mockListDlpScanEvents.mockResolvedValue([
      {
        eventId: 'ev-1',
        scanner: 'content_dlp',
        sha256: 'abc1234567890def',
        filename: 'keys.env',
        mimeType: 'text/plain',
        sizeBytes: 120,
        action: 'block',
        summary: 'detected secret',
        findings: [{ rule: 'cloud_access_key', category: 'secret', severity: 'high', snippet: 'AKIA****' }],
        createdAt: Date.now(),
      } satisfies AdminAPI.DlpScanEvent,
    ])
    mockProbeDlpAntivirus.mockResolvedValue({
      ok: true,
      provider: 'clamav',
      endpoint: 'tcp://clamav:3310',
      version: 'ClamAV 1.4.0',
      latencyMs: 12,
    })
    mockListDlpQuarantine.mockResolvedValue([
      {
        sha256: 'deadbeef001122334455',
        sizeBytes: 2048,
        mimeType: 'application/octet-stream',
        reason: 'Eicar-Test-Signature',
        createdAt: Date.now(),
        updatedAt: Date.now(),
      } satisfies AdminAPI.DlpQuarantinedBlob,
    ])
    mockReleaseQuarantine.mockResolvedValue({ sha256: 'deadbeef001122334455', status: 'ready' })
  })

  it('displays content scan audit events, probes ClamAV, and displays quarantined blobs', async () => {
    const screen = await renderDlpPage()

    // Tab 4: Content DLP
    await userEvent.click(screen.getByTestId('dlp-tab-content-scan'))
    await expect.element(screen.getByTestId('dlp-scan-event-ev-1')).toBeVisible()

    // Tab 5: Antivirus & Quarantine
    await userEvent.click(screen.getByTestId('dlp-tab-antivirus'))
    await expect.element(screen.getByTestId('dlp-quarantine-row-deadbeef001122334455')).toBeVisible()

    await userEvent.click(screen.getByTestId('dlp-av-probe-btn'))
    expect(mockProbeDlpAntivirus).toHaveBeenCalled()
    await expect.element(screen.getByTestId('dlp-av-probe-result')).toBeVisible()
  })
})
