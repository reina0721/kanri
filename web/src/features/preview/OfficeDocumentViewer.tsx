import { Button } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import type {
  PreviewArtifactStatus,
  SlidesMeta,
  SpreadsheetMeta,
  SpreadsheetRowsPage,
} from '@kanri/contracts-sdk'
import {
  getClientNativeOfficeEligibility,
  getFileExtension,
  isClientCanvasPresentationFormat,
  isClientCanvasSpreadsheetFormat,
  isClientCanvasWordFormat,
  isClientCompatWordFormat,
  isFormatAllowedByPolicy,
  isPresentationFile,
  isSpreadsheetFile,
  isWordFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { useSiteConfigStore } from '@/stores/siteConfig'
import {
  AlertTriangle,
  Download,
  FileDown,
  FileSpreadsheet,
  FileText,
  Info,
  Loader2,
  Lock,
  Presentation,
  RefreshCw,
  ShieldCheck,
  Sparkles,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

const PdfCanvasViewer = lazy(() =>
  import('@/features/preview/PdfCanvasViewer').then((m) => ({ default: m.PdfCanvasViewer })),
)
const SpreadsheetPreviewViewer = lazy(() =>
  import('@/features/preview/SpreadsheetPreviewViewer').then((m) => ({
    default: m.SpreadsheetPreviewViewer,
  })),
)
const PresentationSlideViewer = lazy(() =>
  import('@/features/preview/PresentationSlideViewer').then((m) => ({
    default: m.PresentationSlideViewer,
  })),
)
const DocxNativeViewer = lazy(() =>
  import('@/features/preview/DocxNativeViewer').then((m) => ({ default: m.DocxNativeViewer })),
)
const WordCanvasViewer = lazy(() =>
  import('@/features/preview/WordCanvasViewer').then((m) => ({ default: m.WordCanvasViewer })),
)
const ExcelCanvasViewer = lazy(() =>
  import('@/features/preview/ExcelCanvasViewer').then((m) => ({ default: m.ExcelCanvasViewer })),
)
const SlideCanvasViewer = lazy(() =>
  import('@/features/preview/SlideCanvasViewer').then((m) => ({ default: m.SlideCanvasViewer })),
)

export interface OfficeDocumentViewerProps {
  filename: string
  mimeType?: string
  sizeBytes?: number
  canDownload: boolean
  watermarkEnabled: boolean
  watermarkText?: string
  /** Raw source stream URL. Strictly gated by officeClientViewerMode & watermarkDeliveryMode before ever being passed to a client-side parser. */
  rawStreamUrl?: string
  initialSearchQuery?: string
  getStatus: (signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  triggerRender: (force?: boolean, signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  getDocumentUrl?: (cacheKey?: string) => string
  getPageUrl: (page: number) => string
  loadSpreadsheetMeta?: (signal?: AbortSignal) => Promise<SpreadsheetMeta>
  loadSpreadsheetRows?: (params: {
    sheetIndex: number
    offset: number
    limit: number
    q?: string
    filterCol?: number
    signal?: AbortSignal
  }) => Promise<SpreadsheetRowsPage>
  loadSlidesMeta?: (signal?: AbortSignal) => Promise<SlidesMeta>
  onDownload?: () => void
  onExportPdf?: () => void
  exportingPdf?: boolean
  onOpenDocInfo?: () => void
  onArtifactChange?: (artifact: PreviewArtifactStatus | null) => void
  onOutlineChange?: (
    entries: Array<{ title: string; level: 1 | 2 | 3; page?: number; onSelect: () => void }>,
    numPages: number,
  ) => void
}

type OfficeViewMode =
  | 'client_word'
  | 'client_excel'
  | 'client_slides'
  | 'pdf'
  | 'grid'
  | 'slides'
  | 'native'

function isClientViewMode(mode: OfficeViewMode): boolean {
  return (
    mode === 'client_word' ||
    mode === 'client_excel' ||
    mode === 'client_slides' ||
    mode === 'native'
  )
}

function mapOfficeErrorMessage(
  errorCode: string | undefined,
  timedOut: boolean,
  fallbackError: string | null,
  t: (key: string) => string,
): { title: string; hint?: string; retryable: boolean; icon: 'lock' | 'warn' } {
  const normalizedCode = errorCode?.replace(/^renderer\./, '')
  if (timedOut || normalizedCode === 'timeout') {
    return {
      title: t('viewer.officeTimeout'),
      hint: t('viewer.officeErrorTimeoutHint'),
      retryable: true,
      icon: 'warn',
    }
  }
  switch (normalizedCode) {
    case 'client_only':
      return {
        title: t('viewer.officeErrorClientOnly'),
        hint: t('viewer.officeErrorClientOnlyHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'password_protected':
      return {
        title: t('viewer.officeErrorPasswordProtected'),
        hint: t('viewer.officeErrorPasswordProtectedHint'),
        retryable: false,
        icon: 'lock',
      }
    case 'file_too_large':
      return {
        title: t('viewer.officeErrorFileTooLarge'),
        hint: t('viewer.officeErrorFileTooLargeHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'corrupted_archive':
      return {
        title: t('viewer.officeErrorCorrupted'),
        hint: t('viewer.officeErrorCorruptedHint'),
        retryable: false,
        icon: 'warn',
      }
    case 'format_disabled':
      return {
        title: t('viewer.officeErrorFormatDisabled'),
        hint: t('viewer.officeErrorFormatDisabledHint'),
        retryable: false,
        icon: 'lock',
      }
    case 'converter_unavailable':
      return {
        title: t('viewer.officeErrorConverterUnavailable'),
        hint: t('viewer.officeErrorConverterUnavailableHint'),
        retryable: true,
        icon: 'warn',
      }
    case 'conversion_failed':
      return {
        title: t('viewer.officeRenderFailed'),
        hint: t('viewer.officeErrorConversionFailedHint'),
        retryable: true,
        icon: 'warn',
      }
    case 'rasterizer_unavailable':
      return {
        title: t('viewer.officeErrorRasterizerUnavailable'),
        hint: t('viewer.officeErrorRasterizerUnavailableHint'),
        retryable: true,
        icon: 'warn',
      }
    default:
      return {
        title: fallbackError || t('viewer.officeRenderFailed'),
        retryable: true,
        icon: 'warn',
      }
  }
}

export function OfficeDocumentViewer({
  filename,
  mimeType,
  sizeBytes,
  canDownload,
  watermarkEnabled,
  watermarkText,
  rawStreamUrl,
  initialSearchQuery = '',
  getStatus,
  triggerRender,
  getDocumentUrl,
  getPageUrl,
  loadSpreadsheetMeta,
  loadSpreadsheetRows,
  loadSlidesMeta,
  onDownload,
  onExportPdf,
  exportingPdf = false,
  onOpenDocInfo,
  onArtifactChange,
  onOutlineChange,
}: OfficeDocumentViewerProps) {
  const { t } = useTranslation('kanri')
  const previewCfg = useSiteConfigStore((s) => s.config.preview)

  const ext = getFileExtension(filename)
  const isSheet = isSpreadsheetFile(filename, mimeType)
  const isDeck = isPresentationFile(filename, mimeType)
  const isWord = isWordFile(filename, mimeType)

  const formatAllowed = useMemo(
    () =>
      isFormatAllowedByPolicy(
        filename,
        previewCfg.enabledFormats,
        previewCfg.disabledFormats,
      ),
    [filename, previewCfg.enabledFormats, previewCfg.disabledFormats],
  )

  const supportsSpreadsheetGrid = Boolean(
    isSheet &&
      loadSpreadsheetMeta &&
      loadSpreadsheetRows &&
      ['xlsx', 'xlsm', 'xltx', 'xls', 'ods', 'et'].includes(ext),
  )

  const secureRasterForcedByConfig =
    previewCfg.secureRasterMode === 'always' ||
    (previewCfg.secureRasterMode === 'preview_only' && !canDownload)

  const serverRenderAvailable =
    previewCfg.enabled && previewCfg.officeServerRenderEnabled !== false
  const preferClient = Boolean(previewCfg.officeClientPrefer || !serverRenderAvailable)

  const clientEligibility = useMemo(
    () =>
      getClientNativeOfficeEligibility({
        mode: previewCfg.officeClientViewerMode,
        watermarkDeliveryMode: previewCfg.watermarkDeliveryMode,
        maxFileMb: previewCfg.officeClientMaxFileMb,
        canDownload,
        watermarkEnabled,
        secureRasterForced: secureRasterForcedByConfig,
        rawStreamUrl,
        sizeBytes,
      }),
    [
      previewCfg.officeClientViewerMode,
      previewCfg.watermarkDeliveryMode,
      previewCfg.officeClientMaxFileMb,
      canDownload,
      watermarkEnabled,
      secureRasterForcedByConfig,
      rawStreamUrl,
      sizeBytes,
    ],
  )

  const allowClientWord = clientEligibility.eligible && isWord && isClientCanvasWordFormat(filename)
  const allowClientExcel =
    clientEligibility.eligible && isSheet && isClientCanvasSpreadsheetFormat(filename)
  const allowClientSlides =
    clientEligibility.eligible && isDeck && isClientCanvasPresentationFormat(filename)
  const allowCompatDocx = clientEligibility.eligible && isWord && isClientCompatWordFormat(filename)

  const preferredClientMode: OfficeViewMode | null = useMemo(() => {
    if (allowClientWord) return 'client_word'
    if (allowClientExcel) return 'client_excel'
    if (allowClientSlides) return 'client_slides'
    if (allowCompatDocx) return 'native'
    return null
  }, [allowClientWord, allowClientExcel, allowClientSlides, allowCompatDocx])

  const defaultMode: OfficeViewMode = useMemo(() => {
    if (preferClient && preferredClientMode) {
      return preferredClientMode
    }
    if (supportsSpreadsheetGrid && !secureRasterForcedByConfig) {
      return previewCfg.defaultSpreadsheetView === 'pdf' && serverRenderAvailable ? 'pdf' : 'grid'
    }
    if (!serverRenderAvailable && preferredClientMode) {
      return preferredClientMode
    }
    if (isDeck && serverRenderAvailable) {
      return previewCfg.defaultPresentationView === 'pdf' ? 'pdf' : 'slides'
    }
    return 'pdf'
  }, [
    preferClient,
    preferredClientMode,
    supportsSpreadsheetGrid,
    secureRasterForcedByConfig,
    previewCfg.defaultSpreadsheetView,
    previewCfg.defaultPresentationView,
    serverRenderAvailable,
    isDeck,
  ])

  const [viewMode, setViewMode] = useState<OfficeViewMode>(defaultMode)
  const [artifact, setArtifact] = useState<PreviewArtifactStatus | null>(null)
  const [renderLoading, setRenderLoading] = useState(false)
  const [timedOut, setTimedOut] = useState(false)
  const [renderError, setRenderError] = useState<string | null>(null)

  const abortRef = useRef<AbortController | null>(null)
  const pollStartedAtRef = useRef<number>(0)
  const autoClientFallbackKeyRef = useRef<string | null>(null)

  useEffect(() => {
    setViewMode(defaultMode)
  }, [defaultMode, filename])

  // If policy downgrades client-native eligibility while active, immediately drop back to PDF/grid.
  useEffect(() => {
    if (isClientViewMode(viewMode) && !preferredClientMode) {
      setViewMode(supportsSpreadsheetGrid && !secureRasterForcedByConfig ? 'grid' : 'pdf')
    }
  }, [viewMode, preferredClientMode, supportsSpreadsheetGrid, secureRasterForcedByConfig])

  // Auto-fallback to Client Canvas viewer when server preview is unavailable, client_only, or fails.
  useEffect(() => {
    if (!preferredClientMode || (viewMode !== 'pdf' && viewMode !== 'slides')) return
    const fallbackKey = `${filename}:${sizeBytes ?? ''}`
    if (autoClientFallbackKeyRef.current === fallbackKey) return
    const normalizedErr = artifact?.errorCode?.replace(/^renderer\./, '')
    const nonFallbackErrors = new Set(['password_protected', 'format_disabled', 'file_too_large'])
    const shouldAutoFallback =
      !serverRenderAvailable ||
      artifact?.status === 'unsupported' ||
      normalizedErr === 'client_only' ||
      (artifact?.status === 'failed' && (!normalizedErr || !nonFallbackErrors.has(normalizedErr)))
    if (shouldAutoFallback) {
      autoClientFallbackKeyRef.current = fallbackKey
      setViewMode(preferredClientMode)
    }
  }, [preferredClientMode, viewMode, serverRenderAvailable, artifact, filename, sizeBytes])

  const needsServerPdfArtifact = viewMode === 'pdf' || viewMode === 'slides'

  const startRender = useCallback(
    async (force = false) => {
      if (!serverRenderAvailable || !formatAllowed) return
      abortRef.current?.abort()
      const ctrl = new AbortController()
      abortRef.current = ctrl
      pollStartedAtRef.current = Date.now()
      setRenderLoading(true)
      setTimedOut(false)
      setRenderError(null)
      try {
        const status = await triggerRender(force, ctrl.signal)
        if (!ctrl.signal.aborted) {
          setArtifact(status)
          onArtifactChange?.(status)
        }
      } catch (err) {
        if (!ctrl.signal.aborted) {
          const mapped = mapApiError(err, t('viewer.officeRenderFailed'))
          setRenderError(mapped.message)
          const derivedCode = mapped.code?.startsWith('renderer.')
            ? mapped.code
            : mapped.code?.includes('format')
              ? 'format_disabled'
              : undefined
          const failed: PreviewArtifactStatus = {
            sourceSha256: '',
            status: 'failed',
            pageCount: 0,
            errorCode: derivedCode,
          }
          setArtifact(failed)
          onArtifactChange?.(failed)
        }
      } finally {
        if (!ctrl.signal.aborted) {
          setRenderLoading(false)
        }
      }
    },
    [serverRenderAvailable, formatAllowed, triggerRender, onArtifactChange, t],
  )

  const autoTriggeredKeyRef = useRef<string | null>(null)
  const renderTriggerKey = `${filename}:${sizeBytes ?? ''}:${viewMode}`

  useEffect(() => {
    if (!needsServerPdfArtifact || !serverRenderAvailable || !formatAllowed) return
    if (artifact && artifact.status !== 'none') return
    if (autoTriggeredKeyRef.current === renderTriggerKey) return
    autoTriggeredKeyRef.current = renderTriggerKey
    void startRender(false)
    return () => {
      abortRef.current?.abort()
    }
  }, [
    needsServerPdfArtifact,
    serverRenderAvailable,
    formatAllowed,
    artifact,
    renderTriggerKey,
    startRender,
  ])

  // Poll pending/processing artifact status with dynamic pollTimeoutSeconds cap
  useEffect(() => {
    if (
      !needsServerPdfArtifact ||
      !artifact ||
      (artifact.status !== 'pending' && artifact.status !== 'processing')
    ) {
      return
    }
    const timeoutMs = Math.max(5, previewCfg.pollTimeoutSeconds || 120) * 1000
    const elapsed = Date.now() - (pollStartedAtRef.current || Date.now())
    if (elapsed >= timeoutMs) {
      setTimedOut(true)
      setArtifact((prev) => (prev ? { ...prev, status: 'failed', errorCode: 'timeout' } : prev))
      return
    }

    const ctrl = new AbortController()
    const timer = window.setTimeout(() => {
      const nowElapsed = Date.now() - (pollStartedAtRef.current || Date.now())
      if (nowElapsed >= timeoutMs) {
        setTimedOut(true)
        setArtifact((prev) =>
          prev ? { ...prev, status: 'failed', errorCode: 'timeout' } : prev,
        )
        return
      }
      void getStatus(ctrl.signal)
        .then((nextStatus) => {
          if (!ctrl.signal.aborted) {
            setArtifact(nextStatus)
            onArtifactChange?.(nextStatus)
          }
        })
        .catch((err) => {
          if (!ctrl.signal.aborted) {
            setRenderError(mapApiError(err, t('viewer.officeRenderFailed')).message)
            setArtifact({ sourceSha256: '', status: 'failed', pageCount: 0 })
          }
        })
    }, 2000)

    return () => {
      window.clearTimeout(timer)
      ctrl.abort()
    }
  }, [
    needsServerPdfArtifact,
    artifact,
    previewCfg.pollTimeoutSeconds,
    getStatus,
    onArtifactChange,
    t,
  ])

  const engineLabel = useMemo(() => {
    if (isClientViewMode(viewMode)) {
      return t('viewer.engineBrowserCanvas')
    }
    const engine = (artifact?.converterEngine || '').toLowerCase()
    if (!engine) return null
    if (engine === 'gotenberg') return t('viewer.engineGotenberg')
    if (engine === 'libreoffice_cli' || engine === 'libreoffice') {
      return t('viewer.engineLibreOffice')
    }
    if (engine === 'builtin') return t('viewer.engineBuiltin')
    return artifact?.converterEngine || null
  }, [viewMode, artifact?.converterEngine, t])

  // Format explicitly blocked by admin policy
  if (!formatAllowed) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 py-16 text-center"
        data-testid="office-format-disabled"
      >
        <Lock className="size-10 text-amber-500/70" />
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('viewer.officeErrorFormatDisabled')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.officeErrorFormatDisabledHint')}
          </p>
        </div>
        {canDownload && onDownload && (
          <Button size="sm" onClick={onDownload} className="gap-1.5">
            <Download className="size-4" />
            <span>{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }

  // Server conversion disabled/client-only AND client preview ineligible
  if (!serverRenderAvailable && !supportsSpreadsheetGrid && !preferredClientMode) {
    if (clientEligibility.reason === 'file_too_large' && sizeBytes !== undefined) {
      return (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-lg border bg-card px-6 py-16 text-center"
          data-testid="office-client-oversized"
        >
          <FileText className="size-10 text-amber-500/80" />
          <div className="max-w-md space-y-1">
            <p className="text-sm font-medium">{t('viewer.clientFileTooLargeTitle')}</p>
            <p className="text-xs text-muted-foreground">
              {t('viewer.clientFileTooLargeDesc', {
                size: formatBytes(sizeBytes),
                limit: formatBytes(clientEligibility.maxBytes),
              })}
            </p>
          </div>
          {canDownload && onDownload && (
            <Button size="sm" onClick={onDownload} className="gap-1.5">
              <Download className="size-4" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      )
    }

    const clientOnlyBlocked = previewCfg.enabled && previewCfg.officeServerRenderEnabled === false
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 py-16 text-center"
        data-testid="office-preview-unavailable"
      >
        <FileText className="size-12 text-muted-foreground/50" />
        <div className="max-w-md space-y-1">
          <p className="text-sm font-medium">
            {clientOnlyBlocked ? t('viewer.officeErrorClientOnly') : t('viewer.officeUnavailable')}
          </p>
          {clientOnlyBlocked && (
            <p className="text-xs text-muted-foreground">
              {t('viewer.officeErrorClientOnlyHint')}
            </p>
          )}
        </div>
        {canDownload && onDownload && (
          <Button size="sm" onClick={onDownload} className="gap-1.5">
            <Download className="size-4" />
            <span>{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }

  const availableTabCount =
    (preferredClientMode ? 1 : 0) +
    (supportsSpreadsheetGrid ? 1 : 0) +
    (isDeck && serverRenderAvailable ? 1 : 0) +
    (serverRenderAvailable ? 1 : 0)
  const showModeTabs = availableTabCount > 1

  const diag = mapOfficeErrorMessage(artifact?.errorCode, timedOut, renderError, t)
  const activeClientCanvas =
    viewMode === 'client_word' || viewMode === 'client_excel' || viewMode === 'client_slides'
  const showProvenanceBar =
    showModeTabs ||
    Boolean(artifact?.rasterEnforced && !activeClientCanvas) ||
    Boolean(needsServerPdfArtifact && serverRenderAvailable) ||
    Boolean(canDownload && onExportPdf && serverRenderAvailable)

  return (
    <div className="space-y-2" data-testid="office-document-viewer">
      {!showProvenanceBar && activeClientCanvas && engineLabel && (
        <span className="sr-only" data-testid="office-engine-badge">
          {engineLabel}
        </span>
      )}
      {/* Compact Read-Only Mode & Provenance Bar (hidden in single-kernel 1C1G canvas mode to eliminate double toolbars) */}
      {showProvenanceBar && (
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border/70 bg-surface/70 px-3 py-1.5 text-xs">
        <div className="flex flex-wrap items-center gap-1.5">
          {showModeTabs && (
            <div className="flex rounded-md border bg-background p-0.5" role="tablist">
              {preferredClientMode && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={isClientViewMode(viewMode)}
                  onClick={() => setViewMode(preferredClientMode)}
                  className={`inline-flex items-center gap-1 rounded px-2.5 py-1 text-xs transition-colors ${
                    isClientViewMode(viewMode)
                      ? 'bg-secondary font-medium text-secondary-foreground'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                  data-testid="office-mode-native"
                >
                  <Sparkles className="size-3.5" />
                  <span>
                    {preferredClientMode === 'native'
                      ? t('viewer.officeModeNative')
                      : t('viewer.officeModeCanvas')}
                  </span>
                </button>
              )}
              {supportsSpreadsheetGrid && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'grid'}
                  onClick={() => setViewMode('grid')}
                  className={`inline-flex items-center gap-1 rounded px-2.5 py-1 text-xs transition-colors ${
                    viewMode === 'grid'
                      ? 'bg-secondary font-medium text-secondary-foreground'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                  data-testid="office-mode-grid"
                >
                  <FileSpreadsheet className="size-3.5" />
                  <span>{t('viewer.officeModeGrid')}</span>
                </button>
              )}
              {isDeck && serverRenderAvailable && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'slides'}
                  onClick={() => setViewMode('slides')}
                  className={`inline-flex items-center gap-1 rounded px-2.5 py-1 text-xs transition-colors ${
                    viewMode === 'slides'
                      ? 'bg-secondary font-medium text-secondary-foreground'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                  data-testid="office-mode-slides"
                >
                  <Presentation className="size-3.5" />
                  <span>{t('viewer.officeModeSlides')}</span>
                </button>
              )}
              {serverRenderAvailable && (
                <button
                  type="button"
                  role="tab"
                  aria-selected={viewMode === 'pdf'}
                  onClick={() => setViewMode('pdf')}
                  className={`inline-flex items-center gap-1 rounded px-2.5 py-1 text-xs transition-colors ${
                    viewMode === 'pdf'
                      ? 'bg-secondary font-medium text-secondary-foreground'
                      : 'text-muted-foreground hover:text-foreground'
                  }`}
                  data-testid="office-mode-pdf"
                >
                  <FileText className="size-3.5" />
                  <span>{t('viewer.officeModePdf')}</span>
                </button>
              )}
            </div>
          )}

          {engineLabel && (needsServerPdfArtifact || isClientViewMode(viewMode)) && (
            <span
              className="inline-flex items-center gap-1 rounded-full border bg-background px-2 py-0.5 text-[11px] text-muted-foreground"
              data-testid="office-engine-badge"
            >
              <span>{engineLabel}</span>
            </span>
          )}

          {artifact?.rasterEnforced && !activeClientCanvas && (
            <span
              className="inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:text-amber-200"
              data-testid="office-rasterized-badge"
            >
              <ShieldCheck className="size-3" />
              <span>{t('viewer.officeRasterProtectedBadge')}</span>
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {needsServerPdfArtifact && serverRenderAvailable && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs"
              disabled={renderLoading}
              onClick={() => void startRender(true)}
              data-testid="office-rerender-btn"
            >
              <RefreshCw className={`size-3.5 ${renderLoading ? 'animate-spin' : ''}`} />
              <span className="hidden sm:inline">{t('viewer.officeRetryRender')}</span>
            </Button>
          )}
          {canDownload && onExportPdf && serverRenderAvailable && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2 text-xs"
              disabled={exportingPdf}
              onClick={onExportPdf}
              data-testid="office-export-pdf-btn"
            >
              {exportingPdf ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileDown className="size-3.5" />
              )}
              <span>{t('viewer.exportPdf')}</span>
            </Button>
          )}
          {onOpenDocInfo && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs"
              onClick={onOpenDocInfo}
              data-testid="office-doc-info-btn"
            >
              <Info className="size-3.5" />
              <span className="hidden sm:inline">{t('viewer.docInfo')}</span>
            </Button>
          )}
        </div>
      </div>
      )}

      {/* Active Viewer Surface */}
      {viewMode === 'client_word' && allowClientWord && rawStreamUrl ? (
        <Suspense
          fallback={
            <div className="flex justify-center py-14">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          }
        >
          <WordCanvasViewer
            src={rawStreamUrl}
            filename={filename}
            sizeBytes={sizeBytes}
            maxFileBytes={clientEligibility.maxBytes}
            canDownload={canDownload}
            disableTextSelection={!canDownload}
            initialSearchQuery={initialSearchQuery}
            onDownload={onDownload}
            onFallbackLegacyDom={allowCompatDocx ? () => setViewMode('native') : undefined}
            onFallbackToPdf={serverRenderAvailable ? () => setViewMode('pdf') : undefined}
            onOutlineChange={onOutlineChange}
          />
        </Suspense>
      ) : viewMode === 'client_excel' && allowClientExcel && rawStreamUrl ? (
        <Suspense
          fallback={
            <div className="flex justify-center py-14">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          }
        >
          <ExcelCanvasViewer
            src={rawStreamUrl}
            filename={filename}
            sizeBytes={sizeBytes}
            maxFileBytes={clientEligibility.maxBytes}
            canDownload={canDownload}
            initialSearchQuery={initialSearchQuery}
            onDownload={onDownload}
            onFallbackServerGrid={supportsSpreadsheetGrid ? () => setViewMode('grid') : undefined}
            onFallbackToPdf={serverRenderAvailable ? () => setViewMode('pdf') : undefined}
          />
        </Suspense>
      ) : viewMode === 'client_slides' && allowClientSlides && rawStreamUrl ? (
        <Suspense
          fallback={
            <div className="flex justify-center py-14">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          }
        >
          <SlideCanvasViewer
            src={rawStreamUrl}
            filename={filename}
            sizeBytes={sizeBytes}
            maxFileBytes={clientEligibility.maxBytes}
            canDownload={canDownload}
            watermarkEnabled={watermarkEnabled}
            watermarkText={watermarkText}
            initialSearchQuery={initialSearchQuery}
            onDownload={onDownload}
            onFallbackToPdf={serverRenderAvailable ? () => setViewMode('pdf') : undefined}
          />
        </Suspense>
      ) : viewMode === 'grid' && supportsSpreadsheetGrid && loadSpreadsheetMeta && loadSpreadsheetRows ? (
        <Suspense
          fallback={
            <div className="flex justify-center py-14">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          }
        >
          <SpreadsheetPreviewViewer
            title={filename}
            canDownload={canDownload}
            loadMeta={loadSpreadsheetMeta}
            loadRows={loadSpreadsheetRows}
            initialQuery={initialSearchQuery}
            onFallbackPdf={serverRenderAvailable ? () => setViewMode('pdf') : undefined}
            onDownload={onDownload}
          />
        </Suspense>
      ) : viewMode === 'native' && allowCompatDocx && rawStreamUrl ? (
        <Suspense
          fallback={
            <div className="flex justify-center py-14">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          }
        >
          <DocxNativeViewer
            src={rawStreamUrl}
            filename={filename}
            sizeBytes={sizeBytes}
            maxFileBytes={clientEligibility.maxBytes}
            canDownload={canDownload}
            disableTextSelection={!canDownload}
            onDownload={onDownload}
            onFallbackToPdf={serverRenderAvailable ? () => setViewMode('pdf') : undefined}
            onOutlineChange={onOutlineChange}
          />
        </Suspense>
      ) : artifact?.status === 'ready' && artifact.pageCount > 0 ? (
        <Suspense
          fallback={
            <div className="flex justify-center py-14">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          }
        >
          {viewMode === 'slides' && isDeck ? (
            <PresentationSlideViewer
              title={filename}
              totalPages={artifact.pageCount}
              documentUrl={
                getDocumentUrl &&
                artifact.deliveryMode === 'pdf_range' &&
                !artifact.rasterEnforced
                  ? getDocumentUrl(artifact.pdfBlobHash || artifact.sourceSha256)
                  : undefined
              }
              getPageUrl={getPageUrl}
              loadSlidesMeta={loadSlidesMeta}
              watermarkEnabled={watermarkEnabled}
              watermarkText={watermarkText}
              disableDownload={!canDownload}
            />
          ) : getDocumentUrl &&
            artifact.deliveryMode === 'pdf_range' &&
            !artifact.rasterEnforced ? (
            <PdfCanvasViewer
              src={getDocumentUrl(artifact.pdfBlobHash || artifact.sourceSha256)}
              title={filename}
              disableTextSelection={!canDownload}
              initialSearchQuery={initialSearchQuery}
              externalOutline={artifact.docMeta?.outline}
              onOutlineChange={onOutlineChange}
            />
          ) : (
            <PdfCanvasViewer
              title={filename}
              totalPagesOverride={artifact.pageCount}
              disableTextSelection={!canDownload || Boolean(artifact.rasterEnforced)}
              rasterMode={Boolean(artifact.rasterEnforced)}
              getPageUrl={getPageUrl}
              initialSearchQuery={initialSearchQuery}
              externalOutline={artifact.docMeta?.outline}
              onOutlineChange={onOutlineChange}
            />
          )}
        </Suspense>
      ) : renderLoading || artifact?.status === 'pending' || artifact?.status === 'processing' ? (
        <div
          className="flex flex-col items-center justify-center gap-3 py-16 text-muted-foreground"
          data-testid="office-preview-loading"
        >
          <Loader2 className="size-6 animate-spin text-primary" />
          <p className="text-sm">{t('viewer.officeConverting')}</p>
        </div>
      ) : (
        <div
          className="flex flex-col items-center justify-center gap-3 py-16 text-center"
          data-testid="office-preview-failed"
        >
          {diag.icon === 'lock' ? (
            <Lock className="size-10 text-amber-500/70" />
          ) : (
            <AlertTriangle className="size-10 text-muted-foreground/60" />
          )}
          <div className="max-w-md space-y-1">
            <p className="text-sm font-medium">{diag.title}</p>
            {diag.hint && <p className="text-xs text-muted-foreground">{diag.hint}</p>}
          </div>
          <div className="flex flex-wrap justify-center gap-2">
            {diag.retryable && serverRenderAvailable && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => void startRender(true)}
                className="gap-1.5"
                data-testid="office-preview-retry-btn"
              >
                <RefreshCw className="size-3.5" />
                {t('viewer.officeRetryRender')}
              </Button>
            )}
            {supportsSpreadsheetGrid && viewMode !== 'grid' && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => setViewMode('grid')}
                className="gap-1.5"
              >
                <FileSpreadsheet className="size-3.5" />
                {t('viewer.officeModeGrid')}
              </Button>
            )}
            {preferredClientMode && !isClientViewMode(viewMode) && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => setViewMode(preferredClientMode)}
                className="gap-1.5"
                data-testid="office-preview-fallback-native-btn"
              >
                <Sparkles className="size-3.5" />
                {t('viewer.officeModeCanvas')}
              </Button>
            )}
            {canDownload && onDownload && (
              <Button size="sm" onClick={onDownload} className="gap-1.5">
                <Download className="size-4" />
                <span>{t('viewer.download')}</span>
              </Button>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
