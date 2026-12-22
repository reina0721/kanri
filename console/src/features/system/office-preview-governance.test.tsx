import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import type * as adminAPI from '@/lib/admin-api'
import i18n from '@/lib/i18n'
import { OfficeEditorPolicyCard } from './office-editor-policy-card'
import { OfficePreviewDiagnosticsExtras } from './office-preview-diagnostics'
import { OfficePreviewPolicyCard } from './office-preview-policy-card'

const mockListFailed = vi.fn()
const mockPurge = vi.fn()
const mockRetry = vi.fn()
const mockSmoke = vi.fn()
const mockProbeLO = vi.fn()
const mockProbeRaster = vi.fn()
const mockEditorStatus = vi.fn()
const mockEditorProbe = vi.fn()

vi.mock('sonner', () => ({
  toast: {
    success: vi.fn(),
    error: vi.fn(),
    warning: vi.fn(),
  },
}))

vi.mock('@/lib/admin-api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/admin-api')>()
  return {
    ...actual,
    listAdminPreviewFailed: (...args: unknown[]) => mockListFailed(...args),
    purgeAdminPreviewArtifacts: (...args: unknown[]) => mockPurge(...args),
    retryAdminPreviewFailed: (...args: unknown[]) => mockRetry(...args),
    runAdminPreviewSmokeTest: (...args: unknown[]) => mockSmoke(...args),
    probeAdminPreviewLibreOffice: (...args: unknown[]) => mockProbeLO(...args),
    probeAdminPreviewRasterizer: (...args: unknown[]) => mockProbeRaster(...args),
    getAdminOfficeEditorStatus: (...args: unknown[]) => mockEditorStatus(...args),
    probeAdminOfficeEditor: (...args: unknown[]) => mockEditorProbe(...args),
  }
})

function renderWithQuery(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
}

describe('OfficePreviewPolicyCard', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
  })

  it('shows risk warning only when officeClientViewerMode is always_with_overlay and toggles format matrix', async () => {
    const onChange = vi.fn()
    const screen = await render(
      <OfficePreviewPolicyCard
        values={{
          conversionStrategy: 'external_preferred',
          officeClientViewerMode: 'download_allowed_only',
          disabledFormats: '',
        }}
        onChange={onChange}
      />,
    )

    await expect.element(screen.getByTestId('office-policy-client-risk-warning')).not.toBeInTheDocument()

    await userEvent.click(screen.getByTestId('office-format-toggle-wps'))
    expect(onChange).toHaveBeenCalledWith('disabledFormats', 'wps')

    await screen.rerender(
      <OfficePreviewPolicyCard
        values={{
          conversionStrategy: 'external_preferred',
          officeClientViewerMode: 'always_with_overlay',
          disabledFormats: 'wps',
        }}
        onChange={onChange}
      />,
    )

    await expect.element(screen.getByTestId('office-policy-client-risk-warning')).toBeVisible()
  })
})

describe('OfficePreviewDiagnosticsExtras', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    mockListFailed.mockResolvedValue({
      total: 1,
      items: [
        {
          sourceSha256: 'abc123def456',
          status: 'failed',
          errorCode: 'password_protected',
          errorDetail: 'encrypted OOXML',
          sourceFilename: 'locked.docx',
          updatedAt: '2026-12-12T10:00:00Z',
        },
      ],
    })
    mockSmoke.mockResolvedValue({
      format: 'docx',
      filename: 'smoke-test.docx',
      healthy: true,
      engine: 'gotenberg',
      engineVersion: '9.1.0',
      latencyMs: 142,
      pageCount: 1,
      pdfSizeBytes: 24576,
      extractedTextSnippet: 'Kanri Office Preview Smoke Test',
    })
    mockPurge.mockResolvedValue({ deletedCount: 3 })
  })

  it('renders failed artifacts, runs smoke test, and guards purge behind confirm dialog', async () => {
    const onRefresh = vi.fn()
    const screen = await renderWithQuery(
      <OfficePreviewDiagnosticsExtras
        previewSt={{
          enabled: true,
          externalConfigured: true,
          externalEnabled: true,
          externalUrl: 'http://gotenberg:3000',
          conversionStrategy: 'external_preferred',
          officeClientViewerMode: 'download_allowed_only',
          secureRasterMode: 'sensitivity_driven',
          rasterizerDriver: 'pdftoppm_cli',
          cjkFontConfigured: true,
          watermarkEnabled: true,
          watermarkTiled: true,
          watermarkOpacity: 0.2,
          watermarkRotation: -30,
          watermarkFontSize: 24,
          ocrEnabled: false,
          ocrDriver: 'disabled',
          artifactCount: 10,
          artifactTotalBytes: 40960,
          failedCount: 1,
          byEngine: { gotenberg: 7, builtin: 3 },
          formatMatrix: [
            {
              extension: 'docx',
              group: 'word',
              enabled: true,
              extractText: true,
              builtinPdf: true,
              externalPdf: true,
              structuredViewer: false,
              clientNative: true,
              engines: ['builtin', 'gotenberg'],
            },
          ],
        } as adminAPI.AdminPreviewStatus}
        canWriteConfig
        onRefreshStatus={onRefresh}
      />,
    )

    await expect.element(screen.getByText('locked.docx')).toBeVisible()
    await expect.element(screen.getByText('password_protected')).toBeVisible()

    // Smoke test
    await userEvent.click(screen.getByTestId('diag-smoke-run-btn'))
    await expect.element(screen.getByTestId('diag-smoke-result')).toBeVisible()
    expect(mockSmoke).toHaveBeenCalledWith({ format: 'docx' })

    // Negative control: clicking Purge opens ConfirmDialog without immediately invoking purge API
    await userEvent.click(screen.getByTestId('diag-preview-purge-builtin-btn'))
    expect(mockPurge).not.toHaveBeenCalled()

    const confirmBtn = screen.getByRole('button', { name: /continue|confirm/i })
    await userEvent.click(confirmBtn)
    await vi.waitFor(() => expect(mockPurge).toHaveBeenCalledWith('builtin_only'))
  })
})

describe('OfficeEditorPolicyCard', () => {
  beforeEach(async () => {
    vi.clearAllMocks()
    await i18n.changeLanguage('en')
    mockEditorStatus.mockResolvedValue({
      enabled: true,
      provider: 'onlyoffice',
      editableFormats: ['docx', 'xlsx', 'pptx'],
      maxFileSizeMb: 50,
      autoLockMode: 'exclusive',
      conflictPolicy: 'save_conflict_copy',
      activeSessions: 0,
      health: {
        providerId: 'onlyoffice',
        configured: true,
        healthy: true,
        circuitState: 'closed',
        latencyMs: 18,
      },
    })
    mockEditorProbe.mockResolvedValue({
      providerId: 'onlyoffice',
      configured: true,
      reachable: true,
      circuitState: 'closed',
      latencyMs: 24,
      statusCode: 200,
      message: 'ok',
    })
  })

  it('displays live health badge and runs on-demand editor connectivity probe', async () => {
    const onChange = vi.fn()
    const screen = await renderWithQuery(
      <OfficeEditorPolicyCard
        values={{
          enabled: true,
          provider: 'onlyoffice',
          serverUrl: 'http://onlyoffice:80',
          publicUrl: 'https://office.example.com',
          autoLockMode: 'exclusive',
          conflictPolicy: 'save_conflict_copy',
          maxFileSizeMb: 50,
          circuitCooldownSeconds: 30,
        }}
        onChange={onChange}
      />,
    )

    await expect.element(screen.getByTestId('office-editor-policy-card')).toBeVisible()
    await userEvent.click(screen.getByTestId('office-editor-probe-btn'))
    await expect.element(screen.getByTestId('office-editor-probe-result')).toBeVisible()
    expect(mockEditorProbe).toHaveBeenCalledWith({ force: true })
  })
})
