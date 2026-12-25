import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { resolveApiUrl } from '@/lib/api/client'
import type { OutlineItem } from '@kanri/contracts-sdk'
import {
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  FileText,
  ListTree,
  Loader2,
  RotateCw,
  ScrollText,
  Search,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import * as pdfjsLib from 'pdfjs-dist'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ensurePdfWorkerConfigured } from './pdfWorker'

ensurePdfWorkerConfigured()

const PAGED_LRU_MAX_ENTRIES = 8

interface PdfOutlineNode {
  title: string
  dest: string | unknown[] | null
  items?: PdfOutlineNode[]
}

interface PdfSearchMatch {
  page: number
  matchIndexInPage: number
}

export interface PdfOutlineEntry {
  title: string
  level: 1 | 2 | 3
  page?: number
  onSelect: () => void
}

interface PdfCanvasViewerProps {
  /** Direct PDF URL (native PDF files) */
  src?: string
  /** Server-rendered single-page PDF stream mode (e.g., Office converted pages) */
  totalPagesOverride?: number
  getPageUrl?: (page: number) => string
  title?: string
  className?: string
  /** Explicitly disable text selection & copy overlay (auto-enforced when download is disabled) */
  disableTextSelection?: boolean
  /** True when the server serves rasterized watermarked page images instead of PDF streams */
  rasterMode?: boolean
  /** Optional initial in-document search query (e.g., forwarded from global search ?q=...) */
  initialSearchQuery?: string
  /** Optional document heading outline supplied by backend DocumentMeta */
  externalOutline?: OutlineItem[]
  /** Initial page display mode (defaults to 'single' for embedded viewers) */
  defaultViewMode?: 'single' | 'continuous'
  /** Notify host stage of resolved outline entries & page count for right-rail integration */
  onOutlineChange?: (entries: PdfOutlineEntry[], numPages: number) => void
}

function applySearchHighlight(
  container: HTMLElement | null,
  query: string,
  activeIndexInPage: number | null,
) {
  if (!container) return
  const needle = query.trim().toLowerCase()
  const spans = Array.from(container.querySelectorAll('span'))
  let hitCounter = 0
  for (const span of spans) {
    span.classList.remove('kanri-pdf-match', 'kanri-pdf-match--active')
    if (!needle) continue
    const txt = (span.textContent || '').toLowerCase()
    if (txt && txt.includes(needle)) {
      span.classList.add('kanri-pdf-match')
      if (activeIndexInPage !== null && hitCounter === activeIndexInPage) {
        span.classList.add('kanri-pdf-match--active')
      }
      hitCounter += 1
    }
  }
}

interface PageSurfaceProps {
  pageNo: number
  scale: number
  rotation: number
  disableTextSelection: boolean
  rasterMode?: boolean
  rasterUrl?: string
  searchQuery: string
  activeMatchIndexInPage: number | null
  loadPageDoc: (pageNo: number) => Promise<{ doc: pdfjsLib.PDFDocumentProxy; docPageNo: number } | null>
  lazy?: boolean
  forceVisible?: boolean
  onVisible?: (pageNo: number) => void
  onError?: (message: string) => void
  slotRef?: (el: HTMLDivElement | null) => void
}

function PdfPageSurface({
  pageNo,
  scale,
  rotation,
  disableTextSelection,
  rasterMode = false,
  rasterUrl,
  searchQuery,
  activeMatchIndexInPage,
  loadPageDoc,
  lazy = false,
  forceVisible = false,
  onVisible,
  onError,
  slotRef,
}: PageSurfaceProps) {
  const { t } = useTranslation('kanri')
  const wrapperRef = useRef<HTMLDivElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const textLayerRef = useRef<HTMLDivElement | null>(null)
  const renderTaskRef = useRef<pdfjsLib.RenderTask | null>(null)
  const textLayerTaskRef = useRef<{ cancel?: () => void } | null>(null)

  const [isVisible, setIsVisible] = useState(!lazy || forceVisible)
  const [rendering, setRendering] = useState(false)
  const [detectedRasterUrl, setDetectedRasterUrl] = useState<string | null>(null)
  const onVisibleRef = useRef(onVisible)
  const searchStateRef = useRef({ searchQuery, activeMatchIndexInPage })
  const slotRefCallbackRef = useRef(slotRef)
  useEffect(() => {
    onVisibleRef.current = onVisible
    searchStateRef.current = { searchQuery, activeMatchIndexInPage }
    slotRefCallbackRef.current = slotRef
  }, [onVisible, searchQuery, activeMatchIndexInPage, slotRef])

  const setWrapperRef = useCallback((el: HTMLDivElement | null) => {
    wrapperRef.current = el
    slotRefCallbackRef.current?.(el)
  }, [])

  useEffect(() => {
    setDetectedRasterUrl(null)
  }, [pageNo, rasterUrl, rasterMode])

  useEffect(() => {
    if (!lazy || forceVisible) {
      setIsVisible(true)
      return
    }
    const el = wrapperRef.current
    if (!el || typeof IntersectionObserver === 'undefined') {
      setIsVisible(true)
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            setIsVisible(true)
            onVisibleRef.current?.(pageNo)
          }
        }
      },
      { rootMargin: '250px 0px', threshold: 0.05 },
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [lazy, forceVisible, pageNo])

  useEffect(() => {
    if (!isVisible || rasterMode || detectedRasterUrl) return
    let cancelled = false

    const renderPage = async () => {
      setRendering(true)
      try {
        const resolved = await loadPageDoc(pageNo)
        if (!resolved || cancelled) {
          if (!cancelled && !resolved && rasterUrl) {
            // Fallback probe: backend may have enforced secure raster PNG dynamically
            try {
              const probe = await fetch(rasterUrl, { credentials: 'include' })
              const ct = (probe.headers.get('content-type') || '').toLowerCase()
              if (!cancelled && probe.ok && ct.startsWith('image/')) {
                setDetectedRasterUrl(rasterUrl)
                setRendering(false)
                return
              }
            } catch {
              // ignore probe error
            }
          }
          if (!cancelled) setRendering(false)
          return
        }
        const { doc, docPageNo } = resolved
        const page = await doc.getPage(Math.max(1, Math.min(doc.numPages, docPageNo)))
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
        if (cancelled) return
        renderTaskRef.current = null

        const textDiv = textLayerRef.current
        if (textDiv) {
          if (textLayerTaskRef.current) {
            try {
              textLayerTaskRef.current.cancel?.()
            } catch {
              // ignore
            }
            textLayerTaskRef.current = null
          }
          textDiv.replaceChildren()
          if (!disableTextSelection && typeof page.getTextContent === 'function' && typeof pdfjsLib.TextLayer === 'function') {
            textDiv.style.width = `${Math.floor(viewport.width)}px`
            textDiv.style.height = `${Math.floor(viewport.height)}px`
            textDiv.style.setProperty('--scale-factor', String(scale))
            try {
              const textContent = await page.getTextContent()
              if (cancelled) return
              const tl = new pdfjsLib.TextLayer({
                textContentSource: textContent,
                container: textDiv,
                viewport,
              })
              textLayerTaskRef.current = tl
              await tl.render()
              if (!cancelled) {
                applySearchHighlight(
                  textDiv,
                  searchStateRef.current.searchQuery,
                  searchStateRef.current.activeMatchIndexInPage,
                )
              }
            } catch {
              // Text layer is progressive enhancement; canvas remains usable
            }
          }
        }

        if (!cancelled) {
          setRendering(false)
        }
      } catch (err) {
        if (!cancelled) {
          const name = err && typeof err === 'object' && 'name' in err ? String(err.name) : ''
          if (name !== 'RenderingCancelledException') {
            onError?.(err instanceof Error ? err.message : t('common.unknownError'))
          }
          setRendering(false)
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
      if (textLayerTaskRef.current) {
        try {
          textLayerTaskRef.current.cancel?.()
        } catch {
          // ignore
        }
        textLayerTaskRef.current = null
      }
    }
  }, [
    isVisible,
    rasterMode,
    detectedRasterUrl,
    rasterUrl,
    pageNo,
    scale,
    rotation,
    disableTextSelection,
    loadPageDoc,
    onError,
    t,
  ])

  useEffect(() => {
    if (!disableTextSelection && !rasterMode && !detectedRasterUrl) {
      applySearchHighlight(textLayerRef.current, searchQuery, activeMatchIndexInPage)
    }
  }, [disableTextSelection, rasterMode, detectedRasterUrl, searchQuery, activeMatchIndexInPage])

  const effectiveRasterSrc = rasterMode ? rasterUrl : detectedRasterUrl

  return (
    <div
      ref={setWrapperRef}
      data-testid={`pdf-page-${pageNo}`}
      className={`relative inline-block min-h-[240px] min-w-[200px] shadow-md bg-white ${
        disableTextSelection || effectiveRasterSrc ? 'select-none' : ''
      }`}
    >
      {effectiveRasterSrc ? (
        <img
          src={effectiveRasterSrc}
          alt={`Page ${pageNo}`}
          crossOrigin="use-credentials"
          draggable={false}
          data-testid={`pdf-raster-page-${pageNo}`}
          style={{
            width: `${Math.round(720 * scale)}px`,
            transform: rotation ? `rotate(${rotation}deg)` : undefined,
          }}
          className="block max-w-none"
        />
      ) : (
        <>
          <canvas ref={canvasRef} className="block max-w-none" />
          {!disableTextSelection && (
            <div
              ref={textLayerRef}
              className="kanri-pdf-text-layer textLayer"
              data-testid={`pdf-text-layer-${pageNo}`}
            />
          )}
        </>
      )}
      {rendering && (
        <div className="absolute inset-0 z-10 flex items-center justify-center bg-background/40">
          <Loader2 className="size-5 animate-spin text-primary" />
        </div>
      )}
    </div>
  )
}

export function PdfCanvasViewer({
  src,
  totalPagesOverride,
  getPageUrl,
  title,
  className,
  disableTextSelection = false,
  rasterMode = false,
  initialSearchQuery = '',
  externalOutline,
  defaultViewMode = 'single',
  onOutlineChange,
}: PdfCanvasViewerProps) {
  const { t } = useTranslation('kanri')
  const protection = useWatermarkProtection()
  const textSelectionDisabled = disableTextSelection || protection.disableDownload || rasterMode

  const containerRef = useRef<HTMLDivElement | null>(null)
  const pdfDocRef = useRef<pdfjsLib.PDFDocumentProxy | null>(null)
  const pagedCacheRef = useRef<Map<number, pdfjsLib.PDFDocumentProxy>>(new Map())
  const pagedInFlightRef = useRef<Map<number, Promise<pdfjsLib.PDFDocumentProxy | null>>>(new Map())
  const pageTextCacheRef = useRef<Map<number, string[]>>(new Map())
  const pageSlotRefs = useRef<Map<number, HTMLDivElement>>(new Map())

  const [numPages, setNumPages] = useState(totalPagesOverride ?? 0)
  const [pageNumber, setPageNumber] = useState(1)
  const [pageInput, setPageInput] = useState('1')
  const [scale, setScale] = useState(1.15)
  const [rotation, setRotation] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [viewMode, setViewMode] = useState<'single' | 'continuous'>(defaultViewMode)

  // Outline / Bookmarks
  const [outline, setOutline] = useState<PdfOutlineNode[]>([])
  const [outlineOpen, setOutlineOpen] = useState(false)

  // In-PDF Full-Text Search
  const [searchOpen, setSearchOpen] = useState(Boolean(initialSearchQuery.trim()))
  const [searchQuery, setSearchQuery] = useState(initialSearchQuery)
  const [searching, setSearching] = useState(false)
  const [matches, setMatches] = useState<PdfSearchMatch[]>([])
  const [activeMatchIdx, setActiveMatchIdx] = useState(0)

  useEffect(() => {
    if (initialSearchQuery.trim()) {
      setSearchOpen(true)
      setSearchQuery(initialSearchQuery)
    }
  }, [initialSearchQuery])

  const isPagedStream = Boolean(!src && getPageUrl && totalPagesOverride && totalPagesOverride > 0)

  const clearPagedCache = useCallback(() => {
    for (const doc of pagedCacheRef.current.values()) {
      void doc.loadingTask?.destroy().catch(() => {})
      void doc.cleanup?.()
    }
    pagedCacheRef.current.clear()
    pagedInFlightRef.current.clear()
  }, [])

  // Load whole PDF when `src` is provided
  useEffect(() => {
    pageTextCacheRef.current.clear()
    setOutline([])
    setOutlineOpen(false)
    setMatches([])
    setActiveMatchIdx(0)

    if (isPagedStream) {
      setNumPages(totalPagesOverride ?? 1)
      setPageNumber(1)
      setPageInput('1')
      setLoading(false)
      setError(null)
      return () => {
        clearPagedCache()
      }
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
      withCredentials: true,
      disableAutoFetch: true,
      disableStream: false,
      rangeChunkSize: 65536,
    })

    loadingTask.promise
      .then(async (doc) => {
        if (cancelled) {
          void doc.loadingTask?.destroy().catch(() => {})
          return
        }
        void pdfDocRef.current?.loadingTask?.destroy().catch(() => {})
        pdfDocRef.current = doc
        setNumPages(doc.numPages)
        setLoading(false)
        if (typeof doc.getOutline === 'function') {
          try {
            const rawOutline = await doc.getOutline()
            if (!cancelled && Array.isArray(rawOutline)) {
              setOutline(rawOutline as PdfOutlineNode[])
            }
          } catch {
            // Outline is optional
          }
        }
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
  }, [src, isPagedStream, totalPagesOverride, t, clearPagedCache])

  const loadPagedDocument = useCallback(
    async (targetPage: number): Promise<pdfjsLib.PDFDocumentProxy | null> => {
      if (!getPageUrl || targetPage < 1 || (numPages > 0 && targetPage > numPages)) {
        return null
      }
      const cache = pagedCacheRef.current
      const existing = cache.get(targetPage)
      if (existing) {
        // Refresh LRU order
        cache.delete(targetPage)
        cache.set(targetPage, existing)
        return existing
      }

      const inflight = pagedInFlightRef.current.get(targetPage)
      if (inflight) return inflight

      const pageUrl = resolveApiUrl(getPageUrl(targetPage))
      const task = pdfjsLib.getDocument({
        url: pageUrl,
        withCredentials: true,
      })
      const promise = task.promise
        .then((doc) => {
          pagedInFlightRef.current.delete(targetPage)
          cache.set(targetPage, doc)
          while (cache.size > PAGED_LRU_MAX_ENTRIES) {
            const oldestKey = cache.keys().next().value
            if (oldestKey === undefined) break
            const oldest = cache.get(oldestKey)
            cache.delete(oldestKey)
            void oldest?.loadingTask?.destroy().catch(() => {})
            void oldest?.cleanup?.()
          }
          return doc
        })
        .catch(() => {
          pagedInFlightRef.current.delete(targetPage)
          return null
        })
      pagedInFlightRef.current.set(targetPage, promise)
      return promise
    },
    [getPageUrl, numPages],
  )

  const loadPageDoc = useCallback(
    async (
      targetPage: number,
    ): Promise<{ doc: pdfjsLib.PDFDocumentProxy; docPageNo: number } | null> => {
      if (isPagedStream) {
        const doc = await loadPagedDocument(targetPage)
        if (!doc) return null
        // Proactive next-page prefetch
        if (targetPage + 1 <= numPages) {
          void loadPagedDocument(targetPage + 1)
        }
        return { doc, docPageNo: 1 }
      }
      const doc = pdfDocRef.current
      if (!doc) return null
      return { doc, docPageNo: targetPage }
    },
    [isPagedStream, loadPagedDocument, numPages],
  )

  const goToPage = useCallback(
    (next: number) => {
      if (numPages <= 0) return
      const clamped = Math.max(1, Math.min(numPages, next))
      setPageNumber(clamped)
      setPageInput(String(clamped))
      if (viewMode === 'continuous') {
        const slot = pageSlotRefs.current.get(clamped)
        slot?.scrollIntoView?.({ behavior: 'smooth', block: 'start' })
      }
    },
    [numPages, viewMode],
  )

  // Full-text search across loaded PDF pages
  useEffect(() => {
    const trimmed = searchQuery.trim().toLowerCase()
    if (!trimmed || isPagedStream || !pdfDocRef.current || numPages <= 0) {
      setMatches([])
      setActiveMatchIdx(0)
      setSearching(false)
      return
    }
    let cancelled = false
    setSearching(true)

    const runSearch = async () => {
      const doc = pdfDocRef.current
      if (!doc) return
      const found: PdfSearchMatch[] = []
      for (let p = 1; p <= doc.numPages; p++) {
        if (cancelled) return
        let strings = pageTextCacheRef.current.get(p)
        if (!strings) {
          try {
            const page = await doc.getPage(p)
            const tc = await page.getTextContent()
            strings = (tc.items as Array<{ str?: string }>).map((it) => it.str ?? '')
            pageTextCacheRef.current.set(p, strings)
          } catch {
            strings = []
          }
        }
        let matchIdxInPage = 0
        for (const str of strings) {
          if (str.toLowerCase().includes(trimmed)) {
            found.push({ page: p, matchIndexInPage: matchIdxInPage })
            matchIdxInPage += 1
          }
        }
      }
      if (!cancelled) {
        setMatches(found)
        setActiveMatchIdx(0)
        setSearching(false)
        if (found.length > 0) {
          goToPage(found[0].page)
        }
      }
    }

    const timer = window.setTimeout(() => void runSearch(), 180)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [searchQuery, isPagedStream, numPages, goToPage])

  const jumpToMatch = useCallback(
    (nextIndex: number) => {
      if (matches.length === 0) return
      const wrapped = ((nextIndex % matches.length) + matches.length) % matches.length
      setActiveMatchIdx(wrapped)
      goToPage(matches[wrapped].page)
    },
    [matches, goToPage],
  )

  const handleOutlineClick = async (item: PdfOutlineNode) => {
    const doc = pdfDocRef.current
    if (!doc || !item.dest) return
    try {
      const dest =
        typeof item.dest === 'string' && typeof doc.getDestination === 'function'
          ? await doc.getDestination(item.dest)
          : item.dest
      if (Array.isArray(dest) && dest[0] && typeof doc.getPageIndex === 'function') {
        const pageIndex = await doc.getPageIndex(dest[0] as Parameters<typeof doc.getPageIndex>[0])
        goToPage(pageIndex + 1)
      }
    } catch {
      // Ignore malformed bookmark destination
    }
  }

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

  const activeMatch = matches[activeMatchIdx] ?? null
  const pageNumbers = useMemo(
    () => Array.from({ length: Math.max(0, numPages) }, (_, idx) => idx + 1),
    [numPages],
  )

  const renderOutlineItems = (nodes: PdfOutlineNode[], depth = 0) =>
    nodes.map((node, idx) => (
      <div key={`${depth}-${idx}-${node.title}`}>
        <button
          type="button"
          onClick={() => void handleOutlineClick(node)}
          style={{ paddingLeft: `${depth * 12 + 8}px` }}
          className="w-full truncate rounded px-2 py-1 text-left text-xs text-foreground/90 hover:bg-muted-surface hover:text-primary"
        >
          {node.title}
        </button>
        {node.items && node.items.length > 0 && renderOutlineItems(node.items, depth + 1)}
      </div>
    ))

  const hasExternalOutline = Boolean(externalOutline && externalOutline.length > 0)
  const hasAnyOutline = (!isPagedStream && outline.length > 0) || hasExternalOutline

  const handleOutlineClickRef = useRef(handleOutlineClick)
  useEffect(() => {
    handleOutlineClickRef.current = handleOutlineClick
  })

  useEffect(() => {
    if (!onOutlineChange) return
    const items: PdfOutlineEntry[] = []
    if (!isPagedStream && outline.length > 0) {
      const walk = (nodes: PdfOutlineNode[], depth: number) => {
        for (const n of nodes) {
          const lvl = Math.min(3, Math.max(1, depth + 1)) as 1 | 2 | 3
          items.push({
            title: n.title,
            level: lvl,
            onSelect: () => {
              void handleOutlineClickRef.current(n)
            },
          })
          if (n.items?.length) walk(n.items, depth + 1)
        }
      }
      walk(outline, 0)
    } else if (externalOutline && externalOutline.length > 0) {
      for (const it of externalOutline) {
        items.push({
          title: it.title,
          level: Math.min(3, Math.max(1, it.level || 1)) as 1 | 2 | 3,
          page: it.page,
          onSelect: () => {
            if (it.page) goToPage(it.page)
          },
        })
      }
    }
    onOutlineChange(items, numPages)
  }, [onOutlineChange, isPagedStream, outline, externalOutline, numPages, goToPage])

  return (
    <div
      className={`flex flex-col rounded-lg border border-border/60 bg-muted/20 ${className ?? ''}`}
      data-testid="pdf-canvas-viewer"
      onKeyDown={(e) => {
        if ((e.target as HTMLElement)?.tagName === 'INPUT') return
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
          {hasAnyOutline && (
            <Button
              type="button"
              variant={outlineOpen ? 'secondary' : 'outline'}
              size="icon"
              className="h-7 w-7"
              onClick={() => setOutlineOpen((o) => !o)}
              title={t('viewer.pdfOutline')}
              aria-label={t('viewer.pdfOutline')}
              data-testid="pdf-outline-toggle"
            >
              <ListTree className="size-3.5" />
            </Button>
          )}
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

        <div className="flex flex-wrap items-center gap-1.5">
          {!isPagedStream && numPages > 0 && (
            <Button
              type="button"
              variant={searchOpen ? 'secondary' : 'outline'}
              size="icon"
              className="h-7 w-7"
              onClick={() => setSearchOpen((v) => !v)}
              title={t('viewer.pdfSearchToggle')}
              aria-label={t('viewer.pdfSearchToggle')}
              data-testid="pdf-search-toggle"
            >
              <Search className="size-3.5" />
            </Button>
          )}
          {numPages > 1 && (
            <Button
              type="button"
              variant={viewMode === 'continuous' ? 'secondary' : 'outline'}
              size="sm"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setViewMode((m) => (m === 'single' ? 'continuous' : 'single'))}
              title={
                viewMode === 'continuous'
                  ? t('viewer.pdfSinglePage')
                  : t('viewer.pdfContinuousScroll')
              }
              data-testid="pdf-view-mode-toggle"
            >
              {viewMode === 'continuous' ? (
                <FileText className="size-3.5" />
              ) : (
                <ScrollText className="size-3.5" />
              )}
              <span className="hidden sm:inline">
                {viewMode === 'continuous'
                  ? t('viewer.pdfSinglePage')
                  : t('viewer.pdfContinuousScroll')}
              </span>
            </Button>
          )}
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

      {/* In-PDF Full-Text Search Bar */}
      {searchOpen && !isPagedStream && (
        <div
          className="flex flex-wrap items-center gap-2 border-b bg-muted/40 px-3 py-1.5 text-xs"
          data-testid="pdf-search-bar"
        >
          <div className="relative flex-1 min-w-[180px] max-w-xs">
            <Search className="pointer-events-none absolute left-2 top-2 size-3.5 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter') {
                  e.preventDefault()
                  jumpToMatch(e.shiftKey ? activeMatchIdx - 1 : activeMatchIdx + 1)
                }
              }}
              placeholder={t('viewer.pdfSearchPlaceholder')}
              className="h-7 pl-7 pr-7 text-xs"
              autoFocus
              data-testid="pdf-search-input"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                aria-label={t('common.close')}
                className="absolute right-2 top-1.5 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>
          <span className="tabular-nums text-muted-foreground" data-testid="pdf-search-counter">
            {searching ? (
              <Loader2 className="inline size-3.5 animate-spin" />
            ) : matches.length > 0 ? (
              `${activeMatchIdx + 1} / ${matches.length}`
            ) : (
              '0 / 0'
            )}
          </span>
          <div className="flex items-center gap-1">
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="h-7 w-7"
              disabled={matches.length === 0}
              onClick={() => jumpToMatch(activeMatchIdx - 1)}
              aria-label={t('viewer.prevMatch')}
              data-testid="pdf-search-prev"
            >
              <ChevronUp className="size-3.5" />
            </Button>
            <Button
              type="button"
              variant="outline"
              size="icon"
              className="h-7 w-7"
              disabled={matches.length === 0}
              onClick={() => jumpToMatch(activeMatchIdx + 1)}
              aria-label={t('viewer.nextMatch')}
              data-testid="pdf-search-next"
            >
              <ChevronDown className="size-3.5" />
            </Button>
          </div>
        </div>
      )}

      {/* Body: optional outline sidebar + page canvas viewport */}
      <div className="flex h-[calc(100dvh-11.5rem)] min-h-[520px] overflow-hidden bg-[#f2f3f5] dark:bg-[#111317]">
        {outlineOpen && hasAnyOutline && (
          <aside
            className="w-56 shrink-0 overflow-y-auto border-r bg-card/60 p-2 custom-scrollbar"
            data-testid="pdf-outline-sidebar"
          >
            <p className="mb-1.5 px-2 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
              {t('viewer.pdfOutline')}
            </p>
            <div className="space-y-0.5">
              {!isPagedStream && outline.length > 0
                ? renderOutlineItems(outline)
                : (externalOutline ?? []).map((item, idx) => (
                    <button
                      key={`ext-${idx}-${item.title}`}
                      type="button"
                      onClick={() => goToPage(item.page && item.page > 0 ? item.page : 1)}
                      style={{ paddingLeft: `${Math.max(0, (item.level || 1) - 1) * 12 + 8}px` }}
                      className="w-full truncate rounded px-2 py-1 text-left text-xs text-foreground/90 hover:bg-muted-surface hover:text-primary"
                    >
                      {item.title}
                    </button>
                  ))}
            </div>
          </aside>
        )}

        <div
          ref={containerRef}
          className="relative flex flex-1 justify-center overflow-auto p-4 custom-scrollbar"
        >
          {loading ? (
            <div className="flex items-center justify-center py-24 text-muted-foreground">
              <Loader2 className="size-6 animate-spin" />
            </div>
          ) : error ? (
            <div className="py-16 text-center text-sm text-destructive">{error}</div>
          ) : viewMode === 'continuous' ? (
            <div className="flex flex-col items-center gap-4" data-testid="pdf-continuous-stack">
              {pageNumbers.map((p) => (
                <PdfPageSurface
                  key={p}
                  pageNo={p}
                  scale={scale}
                  rotation={rotation}
                  disableTextSelection={textSelectionDisabled}
                  rasterMode={rasterMode}
                  rasterUrl={getPageUrl ? resolveApiUrl(getPageUrl(p)) : undefined}
                  searchQuery={searchQuery}
                  activeMatchIndexInPage={
                    activeMatch && activeMatch.page === p ? activeMatch.matchIndexInPage : null
                  }
                  loadPageDoc={loadPageDoc}
                  lazy
                  forceVisible={Math.abs(p - pageNumber) <= 1}
                  onVisible={(visiblePage) => {
                    setPageNumber(visiblePage)
                    setPageInput(String(visiblePage))
                  }}
                  onError={setError}
                  slotRef={(el) => {
                    if (el) pageSlotRefs.current.set(p, el)
                    else pageSlotRefs.current.delete(p)
                  }}
                />
              ))}
            </div>
          ) : (
            <PdfPageSurface
              key={pageNumber}
              pageNo={pageNumber}
              scale={scale}
              rotation={rotation}
              disableTextSelection={textSelectionDisabled}
              rasterMode={rasterMode}
              rasterUrl={getPageUrl ? resolveApiUrl(getPageUrl(pageNumber)) : undefined}
              searchQuery={searchQuery}
              activeMatchIndexInPage={
                activeMatch && activeMatch.page === pageNumber ? activeMatch.matchIndexInPage : null
              }
              loadPageDoc={loadPageDoc}
              onError={setError}
            />
          )}
        </div>
      </div>
    </div>
  )
}
