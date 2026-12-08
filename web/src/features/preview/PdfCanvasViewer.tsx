import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { resolveApiUrl } from '@/lib/api/client'
import {
  ChevronLeft,
  ChevronRight,
  Loader2,
  RotateCw,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import * as pdfjsLib from 'pdfjs-dist'
import workerSrc from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

pdfjsLib.GlobalWorkerOptions.workerSrc = workerSrc

interface PdfCanvasViewerProps {
  /** Direct PDF URL (native PDF files) */
  src?: string
  /** Server-rendered single-page PDF stream mode (e.g., Office converted pages) */
  totalPagesOverride?: number
  getPageUrl?: (page: number) => string
  title?: string
  className?: string
}

export function PdfCanvasViewer({
  src,
  totalPagesOverride,
  getPageUrl,
  title,
  className,
}: PdfCanvasViewerProps) {
  const { t } = useTranslation('kanri')

  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const containerRef = useRef<HTMLDivElement | null>(null)
  const pdfDocRef = useRef<pdfjsLib.PDFDocumentProxy | null>(null)
  const renderTaskRef = useRef<pdfjsLib.RenderTask | null>(null)

  const [numPages, setNumPages] = useState(totalPagesOverride ?? 0)
  const [pageNumber, setPageNumber] = useState(1)
  const [pageInput, setPageInput] = useState('1')
  const [scale, setScale] = useState(1.15)
  const [rotation, setRotation] = useState(0)
  const [loading, setLoading] = useState(true)
  const [rendering, setRendering] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const isPagedStream = Boolean(getPageUrl && totalPagesOverride && totalPagesOverride > 0)

  // Load whole PDF when `src` is provided
  useEffect(() => {
    if (isPagedStream) {
      setNumPages(totalPagesOverride ?? 1)
      setPageNumber(1)
      setPageInput('1')
      setLoading(false)
      setError(null)
      return
    }
    if (!src) return
    let cancelled = false
    setLoading(true)
    setError(null)
    setPageNumber(1)
    setPageInput('1')

    const url = resolveApiUrl(src)
    const loadingTask = pdfjsLib.getDocument({
      url,
      withCredentials: url.startsWith('/') || url.startsWith(window.location.origin),
    })

    loadingTask.promise
      .then((doc) => {
        if (cancelled) {
          void doc.loadingTask?.destroy().catch(() => {})
          return
        }
        void pdfDocRef.current?.loadingTask?.destroy().catch(() => {})
        pdfDocRef.current = doc
        setNumPages(doc.numPages)
        setLoading(false)
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('common.unknownError'))
          setLoading(false)
        }
      })

    return () => {
      cancelled = true
      void loadingTask.destroy().catch(() => {})
      void pdfDocRef.current?.loadingTask?.destroy().catch(() => {})
      pdfDocRef.current = null
    }
  }, [src, isPagedStream, totalPagesOverride, t])

  // Render active page onto canvas
  useEffect(() => {
    if (loading || error) return
    let cancelled = false
    let pageTaskToClean: pdfjsLib.PDFDocumentLoadingTask | null = null

    const renderPage = async () => {
      setRendering(true)
      try {
        let doc = pdfDocRef.current
        let targetPageNo = pageNumber

        if (isPagedStream && getPageUrl) {
          const pageUrl = resolveApiUrl(getPageUrl(pageNumber))
          const task = pdfjsLib.getDocument({
            url: pageUrl,
            withCredentials: pageUrl.startsWith('/') || pageUrl.startsWith(window.location.origin),
          })
          pageTaskToClean = task
          doc = await task.promise
          targetPageNo = 1
        }

        if (!doc || cancelled) return

        const page = await doc.getPage(Math.max(1, Math.min(doc.numPages, targetPageNo)))
        if (cancelled) return

        const canvas = canvasRef.current
        if (!canvas) return
        const ctx = canvas.getContext('2d')
        if (!ctx) return

        if (renderTaskRef.current) {
          try {
            renderTaskRef.current.cancel()
          } catch {
            // ignore
          }
          renderTaskRef.current = null
        }

        const dpr = Math.min(window.devicePixelRatio || 1, 2)
        const viewport = page.getViewport({ scale, rotation })
        canvas.width = Math.floor(viewport.width * dpr)
        canvas.height = Math.floor(viewport.height * dpr)
        canvas.style.width = `${Math.floor(viewport.width)}px`
        canvas.style.height = `${Math.floor(viewport.height)}px`

        ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
        const task = page.render({ canvasContext: ctx, viewport, canvas })
        renderTaskRef.current = task
        await task.promise
        if (!cancelled) {
          renderTaskRef.current = null
          setRendering(false)
        }
      } catch (err) {
        if (!cancelled) {
          const name = err && typeof err === 'object' && 'name' in err ? String(err.name) : ''
          if (name !== 'RenderingCancelledException') {
            setError(err instanceof Error ? err.message : t('common.unknownError'))
          }
          setRendering(false)
        }
      } finally {
        if (pageTaskToClean) {
          void pageTaskToClean.destroy().catch(() => {})
        }
      }
    }

    void renderPage()

    return () => {
      cancelled = true
      if (renderTaskRef.current) {
        try {
          renderTaskRef.current.cancel()
        } catch {
          // ignore
        }
        renderTaskRef.current = null
      }
    }
  }, [loading, error, pageNumber, scale, rotation, isPagedStream, getPageUrl, t])

  const goToPage = useCallback(
    (next: number) => {
      if (numPages <= 0) return
      const clamped = Math.max(1, Math.min(numPages, next))
      setPageNumber(clamped)
      setPageInput(String(clamped))
    },
    [numPages],
  )

  const handleFitWidth = async () => {
    const container = containerRef.current
    const doc = pdfDocRef.current
    if (!container || !doc) {
      setScale(1.15)
      return
    }
    try {
      const page = await doc.getPage(pageNumber)
      const base = page.getViewport({ scale: 1, rotation })
      const available = Math.max(320, container.clientWidth - 48)
      setScale(Math.max(0.5, Math.min(3, Number((available / base.width).toFixed(2)))))
    } catch {
      setScale(1.15)
    }
  }

  return (
    <div
      className={`flex flex-col rounded-lg border border-border/60 bg-muted/20 ${className ?? ''}`}
      data-testid="pdf-canvas-viewer"
      onKeyDown={(e) => {
        if (e.key === 'ArrowLeft' || e.key === 'PageUp') {
          e.preventDefault()
          goToPage(pageNumber - 1)
        } else if (e.key === 'ArrowRight' || e.key === 'PageDown') {
          e.preventDefault()
          goToPage(pageNumber + 1)
        }
      }}
      tabIndex={0}
      aria-label={title || 'PDF'}
    >
      {/* Controls bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-card/80 px-3 py-2 text-xs">
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            disabled={pageNumber <= 1 || loading}
            onClick={() => goToPage(pageNumber - 1)}
            title={t('viewer.prevPage')}
            aria-label={t('viewer.prevPage')}
          >
            <ChevronLeft className="size-3.5" />
          </Button>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              const parsed = Number.parseInt(pageInput, 10)
              if (!Number.isNaN(parsed)) goToPage(parsed)
            }}
            className="flex items-center gap-1"
          >
            <Input
              value={pageInput}
              onChange={(e) => setPageInput(e.target.value)}
              onBlur={() => {
                const parsed = Number.parseInt(pageInput, 10)
                if (!Number.isNaN(parsed)) goToPage(parsed)
                else setPageInput(String(pageNumber))
              }}
              className="h-7 w-12 text-center text-xs px-1"
              aria-label="Page number"
            />
            <span className="text-muted-foreground">/ {numPages || '—'}</span>
          </form>
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            disabled={pageNumber >= numPages || loading}
            onClick={() => goToPage(pageNumber + 1)}
            title={t('viewer.nextPage')}
            aria-label={t('viewer.nextPage')}
          >
            <ChevronRight className="size-3.5" />
          </Button>
        </div>

        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            onClick={() => setScale((s) => Math.max(0.5, Number((s - 0.15).toFixed(2))))}
            title={t('viewer.zoomOut')}
            aria-label={t('viewer.zoomOut')}
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <span className="min-w-11 text-center font-medium tabular-nums">
            {Math.round(scale * 100)}%
          </span>
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            onClick={() => setScale((s) => Math.min(3, Number((s + 0.15).toFixed(2))))}
            title={t('viewer.zoomIn')}
            aria-label={t('viewer.zoomIn')}
          >
            <ZoomIn className="size-3.5" />
          </Button>
          {!isPagedStream && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 px-2 text-xs"
              onClick={() => void handleFitWidth()}
            >
              {t('viewer.fitWidth')}
            </Button>
          )}
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            onClick={() => setRotation((r) => (r + 90) % 360)}
            title={t('viewer.rotate')}
            aria-label={t('viewer.rotate')}
          >
            <RotateCw className="size-3.5" />
          </Button>
        </div>
      </div>

      {/* Canvas viewport */}
      <div
        ref={containerRef}
        className="relative flex min-h-[420px] max-h-[75vh] justify-center overflow-auto p-4 custom-scrollbar"
      >
        {loading ? (
          <div className="flex items-center justify-center py-24 text-muted-foreground">
            <Loader2 className="size-6 animate-spin" />
          </div>
        ) : error ? (
          <div className="py-16 text-center text-sm text-destructive">{error}</div>
        ) : (
          <div className="relative inline-block shadow-md bg-white">
            <canvas ref={canvasRef} className="block max-w-none" />
            {rendering && (
              <div className="absolute inset-0 flex items-center justify-center bg-background/40">
                <Loader2 className="size-5 animate-spin text-primary" />
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
