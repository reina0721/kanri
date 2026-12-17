import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@/components/ui/button'
import type { SlidesMeta } from '@/lib/api/types'
import {
  ChevronLeft,
  ChevronRight,
  Grid2x2,
  Loader2,
  Maximize2,
  Minimize2,
  PanelLeft,
  StickyNote,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import * as pdfjsLib from 'pdfjs-dist'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc

export interface PresentationSlideViewerProps {
  title: string
  totalPages: number
  /** Optional Range-streamable full PDF URL (deliveryMode === 'pdf_range'). Avoids per-slide HTTP fetches. */
  documentUrl?: string
  getPageUrl: (page: number) => string
  loadSlidesMeta?: (signal?: AbortSignal) => Promise<SlidesMeta>
  watermarkEnabled?: boolean
  watermarkText?: string
  disableDownload?: boolean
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
  sharedDoc?: pdfjsLib.PDFDocumentProxy | null
  pageNumber: number
  pageUrl: string
  scale: number
  alt: string
  className?: string
  lazy?: boolean
}) {
  const hostRef = useRef<HTMLDivElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const renderTaskRef = useRef<pdfjsLib.RenderTask | null>(null)

  const [visible, setVisible] = useState(!lazy)
  const [loadedDoc, setLoadedDoc] = useState<pdfjsLib.PDFDocumentProxy | null>(null)
  const [imageUrl, setImageUrl] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)

  // Lazy-mount overview thumbnails via IntersectionObserver to eliminate N-way request storms.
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

  // Step 1: Fetch page bytes ONCE per pageUrl (completely decoupled from zoom/scale).
  // Skipped entirely when rendering from a shared Range-streamed PDFDocumentProxy.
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
    let ownedTask: pdfjsLib.PDFDocumentLoadingTask | null = null
    let ownedDoc: pdfjsLib.PDFDocumentProxy | null = null
    const ctrl = new AbortController()
    setLoading(true)
    setFailed(false)
    setImageUrl(null)
    setLoadedDoc(null)

    async function fetchPage() {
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

    void fetchPage()
    return () => {
      cancelled = true
      ctrl.abort()
      if (objectUrl) URL.revokeObjectURL(objectUrl)
      if (ownedTask) void ownedTask.destroy().catch(() => {})
      if (ownedDoc) void ownedDoc.cleanup?.()
    }
  }, [pageUrl, sharedDoc, visible])

  // Step 2: Render PDF page to canvas locally whenever activeDoc or scale changes (0 network fetches on zoom!).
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
        const page = await activeDoc!.getPage(targetPageNo)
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
    <div ref={hostRef} className={`relative flex items-center justify-center ${className}`}>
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
          style={scale !== 1.25 && !lazy ? { transform: `scale(${(scale / 1.25).toFixed(3)})`, transformOrigin: 'center' } : undefined}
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
  totalPages,
  documentUrl,
  getPageUrl,
  loadSlidesMeta,
  watermarkEnabled = false,
  watermarkText = '',
  disableDownload = false,
}: PresentationSlideViewerProps) {
  const { t } = useTranslation('kanri')
  const stageRootRef = useRef<HTMLDivElement | null>(null)

  const [currentSlide, setCurrentSlide] = useState(1)
  const [slidesMeta, setSlidesMeta] = useState<SlidesMeta | null>(null)
  const [sharedDoc, setSharedDoc] = useState<pdfjsLib.PDFDocumentProxy | null>(null)
  const [showFilmstrip, setShowFilmstrip] = useState(true)
  const [showNotes, setShowNotes] = useState(false)
  const [overviewOpen, setOverviewOpen] = useState(false)
  const [isFullscreen, setIsFullscreen] = useState(false)
  const [zoom, setZoom] = useState(1.25)

  const safeTotal = Math.max(1, totalPages)

  // Load ONE shared Range-streamed PDF document when deliveryMode === 'pdf_range'.
  useEffect(() => {
    if (!documentUrl) {
      setSharedDoc(null)
      return
    }
    let cancelled = false
    const loadingTask = pdfjsLib.getDocument({
      url: documentUrl,
      withCredentials: true,
      disableAutoFetch: true,
      disableStream: false,
      rangeChunkSize: 65536,
    })
    let openedDoc: pdfjsLib.PDFDocumentProxy | null = null
    loadingTask.promise
      .then((doc) => {
        if (cancelled) {
          void loadingTask.destroy().catch(() => {})
          void doc.cleanup?.()
          return
        }
        openedDoc = doc
        setSharedDoc(doc)
      })
      .catch(() => {
        if (!cancelled) setSharedDoc(null)
      })
    return () => {
      cancelled = true
      void loadingTask.destroy().catch(() => {})
      if (openedDoc) void openedDoc.cleanup?.()
    }
  }, [documentUrl])

  useEffect(() => {
    setCurrentSlide((prev) => Math.min(Math.max(1, prev), safeTotal))
  }, [safeTotal])

  useEffect(() => {
    if (!loadSlidesMeta) return
    const ctrl = new AbortController()
    loadSlidesMeta(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setSlidesMeta(res)
        }
      })
      .catch(() => {
        // Optional speaker notes metadata; slide stage still works via rendered PDF pages.
      })
    return () => ctrl.abort()
  }, [loadSlidesMeta])

  const goPrev = useCallback(() => {
    setCurrentSlide((p) => Math.max(1, p - 1))
  }, [])

  const goNext = useCallback(() => {
    setCurrentSlide((p) => Math.min(safeTotal, p + 1))
  }, [safeTotal])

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
      // ignore fullscreen rejection in headless/sandbox environments
    }
  }, [])

  useEffect(() => {
    const onFsChange = () => {
      setIsFullscreen(Boolean(document.fullscreenElement))
    }
    document.addEventListener('fullscreenchange', onFsChange)
    return () => document.removeEventListener('fullscreenchange', onFsChange)
  }, [])

  useEffect(() => {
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
        setCurrentSlide(safeTotal)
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
  }, [goNext, goPrev, safeTotal, toggleFullscreen, overviewOpen])

  const currentMeta = slidesMeta?.slides.find((s) => s.index === currentSlide)
  const slideNumbers = Array.from({ length: safeTotal }, (_, i) => i + 1)
  const aspectClass =
    slidesMeta?.aspectRatio === '4:3' ? 'aspect-[4/3]' : 'aspect-video'

  const stageContent = (
    <div className="flex h-full flex-col bg-background">
      {/* Top Presentation Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            size="sm"
            variant={showFilmstrip ? 'secondary' : 'ghost'}
            onClick={() => setShowFilmstrip((v) => !v)}
            title={t('viewer.slideFilmstrip')}
          >
            <PanelLeft className="size-4" />
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={currentSlide <= 1}
            onClick={goPrev}
            data-testid="slide-prev-btn"
          >
            <ChevronLeft className="size-4" />
          </Button>
          <span
            className="min-w-16 text-center font-mono text-xs font-medium"
            data-testid="slide-counter"
          >
            {currentSlide} / {safeTotal}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={currentSlide >= safeTotal}
            onClick={goNext}
            data-testid="slide-next-btn"
          >
            <ChevronRight className="size-4" />
          </Button>
          {currentMeta?.title && (
            <span className="hidden max-w-64 truncate text-xs text-muted-foreground sm:inline">
              · {currentMeta.title}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1">
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setZoom((z) => Math.max(0.75, Number((z - 0.25).toFixed(2))))}
            data-testid="slide-zoom-out-btn"
          >
            <ZoomOut className="size-4" />
          </Button>
          <span className="w-11 text-center font-mono text-[11px]">{Math.round(zoom * 80)}%</span>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setZoom((z) => Math.min(2.25, Number((z + 0.25).toFixed(2))))}
            data-testid="slide-zoom-in-btn"
          >
            <ZoomIn className="size-4" />
          </Button>
          <Button
            type="button"
            size="sm"
            variant={overviewOpen ? 'secondary' : 'ghost'}
            onClick={() => setOverviewOpen((v) => !v)}
            data-testid="slide-overview-btn"
            title={t('viewer.slideOverview')}
          >
            <Grid2x2 className="mr-1 size-3.5" />
            <span className="hidden sm:inline text-xs">{t('viewer.slideOverview')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant={showNotes ? 'secondary' : 'ghost'}
            onClick={() => setShowNotes((v) => !v)}
            data-testid="slide-notes-btn"
            title={t('viewer.speakerNotes')}
          >
            <StickyNote className="mr-1 size-3.5" />
            <span className="hidden sm:inline text-xs">{t('viewer.speakerNotes')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => void toggleFullscreen()}
            data-testid="slide-fullscreen-btn"
            title={t('viewer.slideFullscreen')}
          >
            {isFullscreen ? <Minimize2 className="size-4" /> : <Maximize2 className="size-4" />}
          </Button>
        </div>
      </div>

      {/* Main Body */}
      {overviewOpen ? (
        <div
          className="grid max-h-[65vh] grid-cols-2 gap-3 overflow-y-auto p-4 sm:grid-cols-3 md:grid-cols-4"
          data-testid="slide-overview-grid"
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
                className={`group flex flex-col gap-1.5 rounded-lg border p-2 text-left transition-all ${
                  num === currentSlide
                    ? 'border-primary ring-2 ring-primary/30'
                    : 'hover:border-primary/40'
                }`}
              >
                <div className={`w-full overflow-hidden rounded bg-muted/40 ${aspectClass}`}>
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
        <div className="flex min-h-[420px] flex-1 overflow-hidden">
          {/* Left Filmstrip */}
          {showFilmstrip && (
            <div
              className="hidden w-44 shrink-0 space-y-2 overflow-y-auto border-r bg-muted/20 p-2 md:block"
              style={{ maxHeight: isFullscreen ? 'calc(100vh - 52px)' : '62vh' }}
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
                    className={`w-full rounded-md border p-1.5 text-left transition-colors ${
                      active
                        ? 'border-primary bg-primary/5 ring-1 ring-primary'
                        : 'border-transparent bg-card hover:border-border'
                    }`}
                    data-testid={`slide-thumb-${num}`}
                  >
                    <div className="mb-1 flex items-center justify-between text-[10px] text-muted-foreground">
                      <span className="font-mono font-semibold">{num}</span>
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

          {/* Center Slide Stage + Optional Speaker Notes Drawer */}
          <div className="flex min-w-0 flex-1 flex-col">
            <div
              className="flex flex-1 items-center justify-center overflow-auto bg-neutral-900/5 p-4 dark:bg-neutral-950/60"
              style={{ maxHeight: isFullscreen ? 'calc(100vh - 120px)' : '62vh' }}
            >
              <SlidePageCanvas
                sharedDoc={sharedDoc}
                pageNumber={currentSlide}
                pageUrl={getPageUrl(currentSlide)}
                scale={zoom}
                alt={`${title} - ${currentSlide}`}
                className="max-w-full"
              />
            </div>

            {showNotes && (
              <div
                className="max-h-40 overflow-y-auto border-t bg-card px-4 py-3 text-xs"
                data-testid="slide-speaker-notes-drawer"
              >
                <div className="mb-1 font-semibold text-muted-foreground">
                  {t('viewer.speakerNotes')} · {t('viewer.slideNumber', { num: currentSlide })}
                </div>
                <p className="whitespace-pre-wrap leading-relaxed">
                  {currentMeta?.notes?.trim() || t('viewer.noSpeakerNotes')}
                </p>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )

  return (
    <div
      ref={stageRootRef}
      className="overflow-hidden rounded-lg border bg-background"
      data-testid="presentation-slide-viewer"
    >
      {/* Always keep WatermarkShield mounted so toggling fullscreen never unmounts SlidePageCanvas */}
      <WatermarkShield
        enabled={isFullscreen && watermarkEnabled}
        watermarkText={watermarkText}
        disableDownload={isFullscreen && disableDownload}
      >
        {stageContent}
      </WatermarkShield>
    </div>
  )
}
