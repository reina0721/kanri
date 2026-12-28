'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertTriangle,
  ChevronLeft,
  ChevronRight,
  Download,
  FileDown,
  FileText,
  Grid2x2,
  Loader2,
  Lock,
  Maximize2,
  Minimize2,
  PanelLeft,
  Presentation,
  RefreshCw,
  ShieldCheck,
  StickyNote,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { isFormatAllowedByPolicy } from './fileCapabilities'
import { formatConverterEngineLabel, mapOfficeErrorDiagnostic } from './officeDiagnostics'
import { PdfCanvasViewer } from './PdfCanvasViewer'
import {
  loadPdfjs,
  type PDFDocumentLoadingTask,
  type PDFDocumentProxy,
  type RenderTask,
} from './pdfRuntime'
import type { PreviewArtifactStatus, SlidesMeta } from './types'
import { useOfficeArtifactPoller } from './useOfficeArtifactPoller'
import { usePreviewSiteConfig } from './usePreviewConfig'
import { WatermarkShield } from './WatermarkShield'
import './i18n'

export interface PresentationSlideViewerProps {
  title: string
  sizeBytes?: number
  canDownload: boolean
  watermarkEnabled?: boolean
  watermarkText?: string
  initialSearchQuery?: string
  getStatus: (signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  triggerRender: (force?: boolean, signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  getDocumentUrl?: (cacheKey?: string) => string
  getPageUrl: (page: number) => string
  loadSlidesMeta?: (signal?: AbortSignal) => Promise<SlidesMeta>
  onDownload?: () => void
  onExportPdf?: () => void
  exportingPdf?: boolean
  onArtifactChange?: (artifact: PreviewArtifactStatus | null) => void
}

function SlidePageCanvas({
  sharedDoc,
  pageNumber,
  pageUrl,
  scale,
  alt,
  className = '',
  lazy = false,
}: {
  sharedDoc?: PDFDocumentProxy | null
  pageNumber: number
  pageUrl: string
  scale: number
  alt: string
  className?: string
  lazy?: boolean
}) {
  const hostRef = useRef<HTMLDivElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const renderTaskRef = useRef<RenderTask | null>(null)

  const [visible, setVisible] = useState(!lazy)
  const [loadedDoc, setLoadedDoc] = useState<PDFDocumentProxy | null>(null)
  const [imageUrl, setImageUrl] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!lazy || visible) return
    const el = hostRef.current
    if (!el || typeof IntersectionObserver === 'undefined') {
      setVisible(true)
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisible(true)
          observer.disconnect()
        }
      },
      { rootMargin: '160px' },
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [lazy, visible])

  // Fetch slide page bytes once per pageUrl (zero network refetches on zoom)
  useEffect(() => {
    if (!visible) return
    if (sharedDoc) {
      setLoadedDoc(null)
      setImageUrl(null)
      setFailed(false)
      return
    }
    let cancelled = false
    let objectUrl: string | null = null
    let ownedTask: PDFDocumentLoadingTask | null = null
    let ownedDoc: PDFDocumentProxy | null = null
    const ctrl = new AbortController()

    setLoading(true)
    setFailed(false)
    setImageUrl(null)
    setLoadedDoc(null)

    async function fetchSlide() {
      try {
        const res = await fetch(pageUrl, { credentials: 'include', signal: ctrl.signal })
        if (!res.ok) throw new Error(`HTTP ${res.status}`)
        const ct = (res.headers.get('content-type') || '').toLowerCase()
        if (ct.startsWith('image/')) {
          const blob = await res.blob()
          if (cancelled) return
          objectUrl = URL.createObjectURL(blob)
          setImageUrl(objectUrl)
          setLoading(false)
          return
        }
        const buf = await res.arrayBuffer()
        if (cancelled) return
        const pdfjsLib = await loadPdfjs()
        if (cancelled) return
        ownedTask = pdfjsLib.getDocument({ data: buf })
        const doc = await ownedTask.promise
        if (cancelled) {
          void ownedTask.destroy().catch(() => {})
          void doc.cleanup?.()
          return
        }
        ownedDoc = doc
        setLoadedDoc(doc)
      } catch {
        if (!cancelled) {
          setFailed(true)
          setLoading(false)
        }
      }
    }

    void fetchSlide()
    return () => {
      cancelled = true
      ctrl.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
      if (ownedTask) void ownedTask.destroy().catch(() => {})
      if (ownedDoc) void ownedDoc.cleanup?.()
    }
  }, [pageUrl, sharedDoc, visible])

  const activeDoc = sharedDoc ?? loadedDoc
  const targetPageNo = sharedDoc ? pageNumber : 1

  useEffect(() => {
    if (!visible || imageUrl || !activeDoc) return
    let cancelled = false
    setLoading(true)
    setFailed(false)

    async function renderCanvas() {
      try {
        renderTaskRef.current?.cancel()
        renderTaskRef.current = null
        const page = await activeDoc!.getPage(Math.max(1, Math.min(activeDoc!.numPages, targetPageNo)))
        if (cancelled) return
        const vp = page.getViewport({ scale })
        const canvas = canvasRef.current
        if (!canvas) return
        const dpr = Math.min(window.devicePixelRatio || 1, 2)
        canvas.width = Math.max(1, Math.floor(vp.width * dpr))
        canvas.height = Math.max(1, Math.floor(vp.height * dpr))
        canvas.style.width = `${Math.floor(vp.width)}px`
        canvas.style.height = `${Math.floor(vp.height)}px`
        const ctx = canvas.getContext('2d')
        if (ctx) {
          ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
          const task = page.render({ canvas, canvasContext: ctx, viewport: vp })
          renderTaskRef.current = task
          await task.promise
        }
        if (!cancelled) setLoading(false)
      } catch (err) {
        if (!cancelled && (err as { name?: string })?.name !== 'RenderingCancelledException') {
          setFailed(true)
          setLoading(false)
        }
      }
    }

    void renderCanvas()
    return () => {
      cancelled = true
      renderTaskRef.current?.cancel()
      renderTaskRef.current = null
    }
  }, [activeDoc, targetPageNo, scale, imageUrl, visible])

  return (
    <div ref={hostRef} className={cn('relative flex items-center justify-center', className)}>
      {loading && (
        <div className="absolute inset-0 flex items-center justify-center bg-muted/30">
          <Loader2 className="size-5 animate-spin text-muted-foreground" />
        </div>
      )}
      {failed ? (
        <div className="p-6 text-xs text-muted-foreground">—</div>
      ) : imageUrl ? (
        <img
          src={imageUrl}
          alt={alt}
          draggable={false}
          style={
            scale !== 1.25 && !lazy
              ? { transform: `scale(${(scale / 1.25).toFixed(3)})`, transformOrigin: 'center' }
              : undefined
          }
          className="max-h-full max-w-full rounded object-contain shadow-sm"
        />
      ) : (
        <canvas ref={canvasRef} className="max-h-full max-w-full rounded shadow-sm" />
      )}
    </div>
  )
}

export function PresentationSlideViewer({
  title,
  sizeBytes,
  canDownload,
  watermarkEnabled = false,
  watermarkText = '',
  initialSearchQuery = '',
  getStatus,
  triggerRender,
  getDocumentUrl,
  getPageUrl,
  loadSlidesMeta,
  onDownload,
  onExportPdf,
  exportingPdf = false,
  onArtifactChange,
}: PresentationSlideViewerProps) {
  const { t } = useTranslation('kanri')
  const previewCfg = usePreviewSiteConfig()
  const stageRootRef = useRef<HTMLDivElement | null>(null)

  const formatAllowed = useMemo(
    () => isFormatAllowedByPolicy(title, previewCfg.enabledFormats, previewCfg.disabledFormats),
    [title, previewCfg.enabledFormats, previewCfg.disabledFormats],
  )
  const serverRenderAvailable =
    previewCfg.enabled && previewCfg.officeServerRenderEnabled !== false

  const [viewMode, setViewMode] = useState<'slides' | 'pdf'>(
    previewCfg.defaultPresentationView === 'pdf' ? 'pdf' : 'slides',
  )
  const [currentSlide, setCurrentSlide] = useState(1)
  const [slidesMeta, setSlidesMeta] = useState<SlidesMeta | null>(null)
  const [sharedDoc, setSharedDoc] = useState<PDFDocumentProxy | null>(null)
  const [showFilmstrip, setShowFilmstrip] = useState(true)
  const [showNotes, setShowNotes] = useState(false)
  const [overviewOpen, setOverviewOpen] = useState(false)
  const [isFullscreen, setIsFullscreen] = useState(false)
  const [zoom, setZoom] = useState(1.2)

  const poller = useOfficeArtifactPoller({
    enabled: serverRenderAvailable && formatAllowed,
    triggerKey: `${title}:${sizeBytes ?? ''}:slides`,
    pollTimeoutSeconds: previewCfg.pollTimeoutSeconds,
    getStatus,
    triggerRender,
    onArtifactChange,
  })

  const totalPages = Math.max(1, poller.artifact?.pageCount ?? 1)
  const rangeDocumentUrl =
    poller.artifact?.status === 'ready' &&
    getDocumentUrl &&
    poller.artifact.deliveryMode === 'pdf_range' &&
    !poller.artifact.rasterEnforced
      ? getDocumentUrl(poller.artifact.pdfBlobHash || poller.artifact.sourceSha256)
      : undefined

  // Load ONE shared Range-streamed PDF when deliveryMode === 'pdf_range'
  useEffect(() => {
    if (!rangeDocumentUrl || viewMode !== 'slides') {
      setSharedDoc(null)
      return
    }
    let cancelled = false
    let activeTask: PDFDocumentLoadingTask | null = null
    let openedDoc: PDFDocumentProxy | null = null

    async function openShared() {
      try {
        const pdfjsLib = await loadPdfjs()
        if (cancelled) return
        activeTask = pdfjsLib.getDocument({
          url: rangeDocumentUrl,
          withCredentials: true,
          disableAutoFetch: true,
          disableStream: false,
          rangeChunkSize: 65536,
        })
        const doc = await activeTask.promise
        if (cancelled) {
          void activeTask.destroy().catch(() => {})
          void doc.cleanup?.()
          return
        }
        openedDoc = doc
        setSharedDoc(doc)
      } catch {
        if (!cancelled) setSharedDoc(null)
      }
    }

    void openShared()
    return () => {
      cancelled = true
      void activeTask?.destroy().catch(() => {})
      if (openedDoc) void openedDoc.cleanup?.()
    }
  }, [rangeDocumentUrl, viewMode])

  useEffect(() => {
    setCurrentSlide((prev) => Math.min(Math.max(1, prev), totalPages))
  }, [totalPages])

  useEffect(() => {
    if (!loadSlidesMeta) return
    const ctrl = new AbortController()
    loadSlidesMeta(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setSlidesMeta(res)
      })
      .catch(() => {
        // Optional speaker notes metadata
      })
    return () => ctrl.abort()
  }, [loadSlidesMeta])

  const goPrev = useCallback(() => setCurrentSlide((p) => Math.max(1, p - 1)), [])
  const goNext = useCallback(
    () => setCurrentSlide((p) => Math.min(totalPages, p + 1)),
    [totalPages],
  )

  const toggleFullscreen = useCallback(async () => {
    const el = stageRootRef.current
    if (!el) return
    try {
      if (document.fullscreenElement) {
        await document.exitFullscreen()
      } else if (el.requestFullscreen) {
        await el.requestFullscreen()
      }
    } catch {
      // ignore fullscreen rejection in sandboxed iframes
    }
  }, [])

  useEffect(() => {
    const onFsChange = () => setIsFullscreen(Boolean(document.fullscreenElement))
    document.addEventListener('fullscreenchange', onFsChange)
    return () => document.removeEventListener('fullscreenchange', onFsChange)
  }, [])

  useEffect(() => {
    if (viewMode !== 'slides') return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return
      const target = e.target instanceof HTMLElement ? e.target : null
      if (
        target &&
        (['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName) ||
          target.isContentEditable ||
          Boolean(target.closest('[role="dialog"]')))
      ) {
        return
      }
      if (e.key === 'ArrowRight' || e.key === 'PageDown' || e.key === ' ') {
        e.preventDefault()
        goNext()
      } else if (e.key === 'ArrowLeft' || e.key === 'PageUp') {
        e.preventDefault()
        goPrev()
      } else if (e.key === 'Home') {
        e.preventDefault()
        setCurrentSlide(1)
      } else if (e.key === 'End') {
        e.preventDefault()
        setCurrentSlide(totalPages)
      } else if (e.key.toLowerCase() === 'g') {
        setOverviewOpen((v) => !v)
      } else if (e.key.toLowerCase() === 'n') {
        setShowNotes((v) => !v)
      } else if (e.key.toLowerCase() === 'f') {
        void toggleFullscreen()
      } else if (e.key === 'Escape' && overviewOpen) {
        setOverviewOpen(false)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [viewMode, goNext, goPrev, totalPages, toggleFullscreen, overviewOpen])

  if (!formatAllowed) {
    return (
      <div className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-center">
        <Lock className="size-10 text-amber-500/70" />
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('viewer.officeErrorFormatDisabled')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.officeErrorFormatDisabledHint')}
          </p>
        </div>
        {canDownload && onDownload && (
          <Button size="sm" onClick={onDownload}>
            <Download className="size-4" />
            <span>{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }

  const engineLabel = formatConverterEngineLabel(poller.artifact?.converterEngine, t)
  const diag = mapOfficeErrorDiagnostic(
    poller.artifact?.errorCode,
    poller.timedOut,
    poller.renderError,
    t,
  )
  const currentMeta = slidesMeta?.slides.find((s) => s.index === currentSlide)
  const slideNumbers = Array.from({ length: totalPages }, (_, i) => i + 1)
  const aspectClass = slidesMeta?.aspectRatio === '4:3' ? 'aspect-[4/3]' : 'aspect-video'

  return (
    <div className="space-y-2.5" data-testid="presentation-slide-viewer">
      {/* Mode switcher & engine strip */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-1.5 text-xs print:hidden">
        <div className="flex flex-wrap items-center gap-1.5">
          <div className="inline-flex rounded-md border bg-background p-0.5">
            <button
              type="button"
              onClick={() => setViewMode('slides')}
              className={cn(
                'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                viewMode === 'slides'
                  ? 'bg-secondary text-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
              data-testid="slides-mode-deck"
            >
              <Presentation className="size-3" />
              <span>{t('viewer.officeModeSlides')}</span>
            </button>
            <button
              type="button"
              onClick={() => setViewMode('pdf')}
              className={cn(
                'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                viewMode === 'pdf'
                  ? 'bg-secondary text-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
              data-testid="slides-mode-pdf"
            >
              <FileText className="size-3" />
              <span>{t('viewer.officeModePdf')}</span>
            </button>
          </div>

          {engineLabel && (
            <Badge variant="outline" className="font-normal">
              {engineLabel}
            </Badge>
          )}
          {slidesMeta?.aspectRatio && (
            <Badge variant="secondary" className="font-mono text-[10px]">
              {slidesMeta.aspectRatio}
            </Badge>
          )}
          {poller.artifact?.rasterEnforced && (
            <Badge variant="warning" className="gap-1">
              <ShieldCheck className="size-3" />
              <span>{t('viewer.officeRasterProtectedBadge')}</span>
            </Badge>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          {canDownload && onExportPdf && (
            <Button
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2 text-xs"
              disabled={exportingPdf}
              onClick={onExportPdf}
            >
              {exportingPdf ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileDown className="size-3.5" />
              )}
              <span>{t('viewer.exportPdf')}</span>
            </Button>
          )}
        </div>
      </div>

      {/* Main Content */}
      {poller.artifact?.status === 'ready' && poller.artifact.pageCount > 0 ? (
        viewMode === 'pdf' ? (
          rangeDocumentUrl ? (
            <PdfCanvasViewer
              src={rangeDocumentUrl}
              title={title}
              disableTextSelection={!canDownload}
              initialSearchQuery={initialSearchQuery}
            />
          ) : (
            <PdfCanvasViewer
              title={title}
              totalPagesOverride={poller.artifact.pageCount}
              disableTextSelection={!canDownload || Boolean(poller.artifact.rasterEnforced)}
              rasterMode={Boolean(poller.artifact.rasterEnforced)}
              getPageUrl={getPageUrl}
              initialSearchQuery={initialSearchQuery}
            />
          )
        ) : (
          <div
            ref={stageRootRef}
            className="overflow-hidden rounded-xl border border-border/70 bg-background"
          >
            {/* Keep WatermarkShield mounted across fullscreen toggles so canvas never remounts */}
            <WatermarkShield
              enabled={isFullscreen && watermarkEnabled}
              text={watermarkText}
              opacity={previewCfg.watermarkOpacity}
              rotation={previewCfg.watermarkRotation}
              fontSize={previewCfg.watermarkFontSize}
              preventCopyDownload={isFullscreen && !canDownload}
            >
              <div className="flex h-full flex-col bg-background">
                {/* Slide Toolbar */}
                <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
                  <div className="flex items-center gap-1">
                    <Button
                      size="icon-sm"
                      variant={showFilmstrip ? 'secondary' : 'ghost'}
                      className="size-7"
                      onClick={() => setShowFilmstrip((v) => !v)}
                      title={t('viewer.slideFilmstrip')}
                      aria-label={t('viewer.slideFilmstrip')}
                    >
                      <PanelLeft className="size-3.5" />
                    </Button>
                    <Button
                      size="sm"
                      variant={overviewOpen ? 'secondary' : 'ghost'}
                      className="h-7 gap-1 px-2 text-xs"
                      onClick={() => setOverviewOpen((v) => !v)}
                      data-testid="slides-overview-toggle"
                    >
                      <Grid2x2 className="size-3.5" />
                      <span className="hidden sm:inline">{t('viewer.slideOverview')}</span>
                    </Button>
                    <Button
                      size="sm"
                      variant={showNotes ? 'secondary' : 'ghost'}
                      className="h-7 gap-1 px-2 text-xs"
                      onClick={() => setShowNotes((v) => !v)}
                      data-testid="slides-notes-toggle"
                    >
                      <StickyNote className="size-3.5" />
                      <span className="hidden sm:inline">{t('viewer.speakerNotes')}</span>
                    </Button>
                  </div>

                  {/* Navigation */}
                  <div className="flex items-center gap-1.5">
                    <Button
                      size="icon-sm"
                      variant="outline"
                      className="size-7"
                      disabled={currentSlide <= 1}
                      onClick={goPrev}
                      aria-label={t('viewer.prevPage')}
                      data-testid="slide-prev-btn"
                    >
                      <ChevronLeft className="size-3.5" />
                    </Button>
                    <span className="min-w-[64px] text-center font-mono text-xs tabular-nums">
                      {currentSlide} / {totalPages}
                    </span>
                    <Button
                      size="icon-sm"
                      variant="outline"
                      className="size-7"
                      disabled={currentSlide >= totalPages}
                      onClick={goNext}
                      aria-label={t('viewer.nextPage')}
                      data-testid="slide-next-btn"
                    >
                      <ChevronRight className="size-3.5" />
                    </Button>
                  </div>

                  {/* Zoom & Fullscreen */}
                  <div className="flex items-center gap-1">
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      className="size-7"
                      onClick={() => setZoom((z) => Math.max(0.6, Number((z - 0.15).toFixed(2))))}
                      aria-label={t('viewer.zoomOut')}
                    >
                      <ZoomOut className="size-3.5" />
                    </Button>
                    <span className="w-10 text-center font-mono text-[11px] tabular-nums">
                      {Math.round(zoom * 100)}%
                    </span>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      className="size-7"
                      onClick={() => setZoom((z) => Math.min(2.4, Number((z + 0.15).toFixed(2))))}
                      aria-label={t('viewer.zoomIn')}
                    >
                      <ZoomIn className="size-3.5" />
                    </Button>
                    <Button
                      size="icon-sm"
                      variant="outline"
                      className="size-7"
                      onClick={() => void toggleFullscreen()}
                      title={
                        isFullscreen
                          ? t('previewExt.fullscreenExit')
                          : t('viewer.slideFullscreen')
                      }
                      aria-label={
                        isFullscreen
                          ? t('previewExt.fullscreenExit')
                          : t('viewer.slideFullscreen')
                      }
                      data-testid="slide-fullscreen-btn"
                    >
                      {isFullscreen ? (
                        <Minimize2 className="size-3.5" />
                      ) : (
                        <Maximize2 className="size-3.5" />
                      )}
                    </Button>
                  </div>
                </div>

                {/* Overview Grid OR Filmstrip + Stage */}
                {overviewOpen ? (
                  <div
                    className="grid grid-cols-2 gap-3 overflow-y-auto p-4 sm:grid-cols-3 lg:grid-cols-4"
                    style={{ maxHeight: isFullscreen ? 'calc(100vh - 52px)' : '64vh' }}
                    data-testid="slides-overview-grid"
                  >
                    {slideNumbers.map((num) => {
                      const meta = slidesMeta?.slides.find((s) => s.index === num)
                      return (
                        <button
                          key={num}
                          type="button"
                          onClick={() => {
                            setCurrentSlide(num)
                            setOverviewOpen(false)
                          }}
                          className={cn(
                            'group flex flex-col gap-1.5 rounded-lg border p-2 text-left transition-all',
                            num === currentSlide
                              ? 'border-primary ring-2 ring-primary/30'
                              : 'hover:border-primary/40',
                          )}
                        >
                          <div className={cn('w-full overflow-hidden rounded bg-muted/40', aspectClass)}>
                            <SlidePageCanvas
                              sharedDoc={sharedDoc}
                              pageNumber={num}
                              pageUrl={getPageUrl(num)}
                              scale={0.4}
                              alt={`${title} - ${num}`}
                              className="h-full w-full"
                              lazy
                            />
                          </div>
                          <div className="flex items-center gap-1.5 text-[11px]">
                            <span className="font-mono font-semibold text-primary">{num}</span>
                            <span className="truncate text-muted-foreground">
                              {meta?.title || t('viewer.slideNumber', { num })}
                            </span>
                          </div>
                        </button>
                      )
                    })}
                  </div>
                ) : (
                  <div className="flex min-h-[440px] flex-1 overflow-hidden">
                    {showFilmstrip && (
                      <div
                        className="hidden w-48 shrink-0 space-y-2 overflow-y-auto border-r bg-muted/20 p-2 md:block"
                        style={{ maxHeight: isFullscreen ? 'calc(100vh - 52px)' : '64vh' }}
                        data-testid="slide-filmstrip"
                      >
                        {slideNumbers.map((num) => {
                          const meta = slidesMeta?.slides.find((s) => s.index === num)
                          const active = num === currentSlide
                          return (
                            <button
                              key={num}
                              type="button"
                              onClick={() => setCurrentSlide(num)}
                              className={cn(
                                'w-full rounded-md border p-2 text-left transition-colors',
                                active
                                  ? 'border-primary bg-primary/5 ring-1 ring-primary'
                                  : 'border-transparent bg-card hover:border-border',
                              )}
                              data-testid={`slide-thumb-${num}`}
                            >
                              <div className="mb-1 flex items-center justify-between text-[10px] text-muted-foreground">
                                <span className="font-mono font-semibold tabular-nums">{num}</span>
                                {meta?.notes && <StickyNote className="size-3 text-amber-500" />}
                              </div>
                              <div className="truncate text-[11px] font-medium">
                                {meta?.title || t('viewer.slideNumber', { num })}
                              </div>
                            </button>
                          )
                        })}
                      </div>
                    )}

                    <div className="flex min-w-0 flex-1 flex-col">
                      <div
                        className="flex flex-1 items-center justify-center overflow-auto bg-neutral-900/5 p-4 dark:bg-neutral-950/60"
                        style={{ maxHeight: isFullscreen ? 'calc(100vh - 120px)' : '64vh' }}
                      >
                        <div className={cn('flex w-full max-w-4xl items-center justify-center', aspectClass)}>
                          <SlidePageCanvas
                            sharedDoc={sharedDoc}
                            pageNumber={currentSlide}
                            pageUrl={getPageUrl(currentSlide)}
                            scale={zoom}
                            alt={`${title} - ${currentSlide}`}
                            className="max-h-full max-w-full"
                          />
                        </div>
                      </div>

                      {showNotes && (
                        <div
                          className="max-h-40 overflow-y-auto border-t bg-card px-4 py-3 text-xs"
                          data-testid="slide-speaker-notes-drawer"
                        >
                          <div className="mb-1 font-semibold text-muted-foreground">
                            {t('viewer.speakerNotes')} ·{' '}
                            {t('viewer.slideNumber', { num: currentSlide })}
                          </div>
                          <p className="whitespace-pre-wrap leading-relaxed">
                            {currentMeta?.notes?.trim() || t('viewer.noSpeakerNotes')}
                          </p>
                        </div>
                      )}

                      <div className="border-t bg-muted/20 px-3 py-1 text-center text-[11px] text-muted-foreground">
                        {t('previewExt.slideShortcutsHint')}
                      </div>
                    </div>
                  </div>
                )}
              </div>
            </WatermarkShield>
          </div>
        )
      ) : poller.renderLoading ||
        poller.artifact?.status === 'pending' ||
        poller.artifact?.status === 'processing' ? (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-muted-foreground"
          data-testid="slides-preview-loading"
        >
          <Loader2 className="size-6 animate-spin text-primary" />
          <p className="text-sm">{t('viewer.officeConverting')}</p>
        </div>
      ) : (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card px-6 py-16 text-center"
          data-testid="slides-preview-failed"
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
              <Button size="sm" variant="outline" onClick={() => void poller.startRender(true)}>
                <RefreshCw className="size-3.5" />
                <span>{t('viewer.officeRetryRender')}</span>
              </Button>
            )}
            {canDownload && onDownload && (
              <Button size="sm" onClick={onDownload}>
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
