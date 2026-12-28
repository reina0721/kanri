'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  FileDown,
  FileText,
  ListTree,
  Loader2,
  Maximize,
  Printer,
  RotateCw,
  ScrollText,
  Search,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { resolveApiUrl } from '@/lib/api/client'
import { cn } from '@/lib/utils'
import { useWatermarkProtection } from './WatermarkShield'
import { loadPdfjs, type PDFDocumentProxy, type PdfjsLib, type RenderTask } from './pdfRuntime'
import type { OutlineItem, PreviewOutlineEntry } from './types'
import './i18n'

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

export interface PdfCanvasViewerProps {
  /** Range-streamable PDF URL (/preview/document or /preview-session stream) */
  src?: string
  /** Server-rendered per-page stream mode (/preview/pages/{page}) */
  totalPagesOverride?: number
  getPageUrl?: (page: number) => string
  title?: string
  className?: string
  /** Explicitly disable text selection & copy overlay (auto-enforced when preventCopyDownload or rasterMode) */
  disableTextSelection?: boolean
  /** True when the server serves rasterized watermarked page images instead of PDF streams */
  rasterMode?: boolean
  /** Optional initial in-document search query */
  initialSearchQuery?: string
  /** Optional heading outline supplied by backend DocumentMeta */
  externalOutline?: OutlineItem[]
  /** Initial page display mode */
  defaultViewMode?: 'single' | 'continuous'
  /** Controlled Export as PDF callback (POST .../export-pdf-session) */
  onExportPdf?: () => void
  exportingPdf?: boolean
  /** Notify host of resolved outline entries & page count */
  onOutlineChange?: (entries: PreviewOutlineEntry[], numPages: number) => void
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
    span.style.backgroundColor = ''
    span.style.borderRadius = ''
    if (!needle) continue
    const txt = (span.textContent || '').toLowerCase()
    if (txt && txt.includes(needle)) {
      const isActive = activeIndexInPage !== null && hitCounter === activeIndexInPage
      span.style.backgroundColor = isActive
        ? 'rgba(245, 158, 11, 0.55)'
        : 'rgba(250, 204, 21, 0.35)'
      span.style.borderRadius = '2px'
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
  pdfjsRef: React.RefObject<PdfjsLib | null>
  loadPageDoc: (pageNo: number) => Promise<{ doc: PDFDocumentProxy; docPageNo: number } | null>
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
  pdfjsRef,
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
  const renderTaskRef = useRef<RenderTask | null>(null)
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
      { rootMargin: '260px 0px', threshold: 0.05 },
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
            // Probe whether backend dynamically enforced secure raster image output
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
        canvas.width = Math.max(1, Math.floor(viewport.width * dpr))
        canvas.height = Math.max(1, Math.floor(viewport.height * dpr))
        canvas.style.width = `${Math.floor(viewport.width)}px`
        canvas.style.height = `${Math.floor(viewport.height)}px`

        ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
        const task = page.render({ canvasContext: ctx, viewport, canvas })
        renderTaskRef.current = task
        await task.promise
        if (cancelled) return
        renderTaskRef.current = null

        const textDiv = textLayerRef.current
        const pdfjsLib = pdfjsRef.current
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
          if (
            !disableTextSelection &&
            pdfjsLib &&
            typeof page.getTextContent === 'function' &&
            typeof pdfjsLib.TextLayer === 'function'
          ) {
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
    pdfjsRef,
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
      className={cn(
        'relative inline-block min-h-[240px] min-w-[200px] bg-white shadow-md',
        (disableTextSelection || effectiveRasterSrc) && 'select-none',
      )}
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
              className="pointer-events-auto absolute inset-0 overflow-hidden leading-none opacity-100 [&>span]:absolute [&>span]:origin-top-left [&>span]:whitespace-pre [&>span]:text-transparent"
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
  onExportPdf,
  exportingPdf = false,
  onOutlineChange,
}: PdfCanvasViewerProps) {
  const { t } = useTranslation('kanri')
  const protection = useWatermarkProtection()
  const textSelectionDisabled = disableTextSelection || protection.preventCopyDownload || rasterMode

  const containerRef = useRef<HTMLDivElement | null>(null)
  const pdfjsRef = useRef<PdfjsLib | null>(null)
  const pdfDocRef = useRef<PDFDocumentProxy | null>(null)
  const pagedCacheRef = useRef<Map<number, PDFDocumentProxy>>(new Map())
  const pagedInFlightRef = useRef<Map<number, Promise<PDFDocumentProxy | null>>>(new Map())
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

  const [outline, setOutline] = useState<PdfOutlineNode[]>([])
  const [outlineOpen, setOutlineOpen] = useState(false)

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

  // Load Range-streamed PDF when `src` is provided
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
    if (!src) {
      setLoading(false)
      return
    }

    let cancelled = false
    let activeTask: { destroy: () => Promise<void> } | null = null
    setLoading(true)
    setError(null)
    setPageNumber(1)
    setPageInput('1')

    const openDoc = async () => {
      try {
        const pdfjsLib = await loadPdfjs()
        if (cancelled) return
        pdfjsRef.current = pdfjsLib

        const url = resolveApiUrl(src)
        const loadingTask = pdfjsLib.getDocument({
          url,
          withCredentials: true,
          disableAutoFetch: true,
          disableStream: false,
          rangeChunkSize: 65536,
        })
        activeTask = loadingTask

        const doc = await loadingTask.promise
        if (cancelled) {
          void loadingTask.destroy().catch(() => {})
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
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('common.unknownError'))
          setLoading(false)
        }
      }
    }

    void openDoc()

    return () => {
      cancelled = true
      void activeTask?.destroy().catch(() => {})
      void pdfDocRef.current?.loadingTask?.destroy().catch(() => {})
      pdfDocRef.current = null
    }
  }, [src, isPagedStream, totalPagesOverride, t, clearPagedCache])

  const loadPagedDocument = useCallback(
    async (targetPage: number): Promise<PDFDocumentProxy | null> => {
      if (!getPageUrl || targetPage < 1 || (numPages > 0 && targetPage > numPages)) {
        return null
      }
      const cache = pagedCacheRef.current
      const existing = cache.get(targetPage)
      if (existing) {
        cache.delete(targetPage)
        cache.set(targetPage, existing)
        return existing
      }

      const inflight = pagedInFlightRef.current.get(targetPage)
      if (inflight) return inflight

      const promise = (async () => {
        try {
          const pdfjsLib = await loadPdfjs()
          pdfjsRef.current = pdfjsLib
          const pageUrl = resolveApiUrl(getPageUrl(targetPage))
          const task = pdfjsLib.getDocument({
            url: pageUrl,
            withCredentials: true,
          })
          const doc = await task.promise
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
        } catch {
          pagedInFlightRef.current.delete(targetPage)
          return null
        }
      })()

      pagedInFlightRef.current.set(targetPage, promise)
      return promise
    },
    [getPageUrl, numPages],
  )

  const loadPageDoc = useCallback(
    async (
      targetPage: number,
    ): Promise<{ doc: PDFDocumentProxy; docPageNo: number } | null> => {
      if (isPagedStream) {
        const doc = await loadPagedDocument(targetPage)
        if (!doc) return null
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
          goToPage(found[0]!.page)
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
      goToPage(matches[wrapped]!.page)
    },
    [matches, goToPage],
  )

  const handleOutlineClick = useCallback(
    async (item: PdfOutlineNode) => {
      const doc = pdfDocRef.current
      if (!doc || !item.dest) return
      try {
        const dest =
          typeof item.dest === 'string' ? await doc.getDestination(item.dest) : item.dest
        if (Array.isArray(dest) && dest[0]) {
          const idx = await doc.getPageIndex(dest[0] as Parameters<PDFDocumentProxy['getPageIndex']>[0])
          if (Number.isFinite(idx)) {
            goToPage(idx + 1)
          }
        }
      } catch {
        // ignore unresolvable outline destination
      }
    },
    [goToPage],
  )

  // Publish flattened outline to optional external host rail
  useEffect(() => {
    if (!onOutlineChange) return
    const entries: PreviewOutlineEntry[] = []
    if (!isPagedStream && outline.length > 0) {
      const walk = (nodes: PdfOutlineNode[], depth: number) => {
        for (const node of nodes) {
          const lvl = Math.min(3, Math.max(1, depth + 1)) as 1 | 2 | 3
          entries.push({
            title: node.title,
            level: lvl,
            onSelect: () => void handleOutlineClick(node),
          })
          if (node.items?.length) walk(node.items, depth + 1)
        }
      }
      walk(outline, 0)
    } else if (externalOutline?.length) {
      for (const item of externalOutline) {
        const lvl = Math.min(3, Math.max(1, item.level || 1)) as 1 | 2 | 3
        entries.push({
          title: item.title,
          level: lvl,
          page: item.page,
          onSelect: () => goToPage(item.page && item.page > 0 ? item.page : 1),
        })
      }
    }
    onOutlineChange(entries, numPages)
  }, [onOutlineChange, isPagedStream, outline, externalOutline, numPages, goToPage, handleOutlineClick])

  const handleFitWidth = useCallback(() => {
    const host = containerRef.current
    if (!host) return
    const availableWidth = Math.max(320, host.clientWidth - 48)
    const target = Math.max(0.5, Math.min(2.4, Number((availableWidth / 640).toFixed(2))))
    setScale(target)
  }, [])

  const handlePrint = useCallback(() => {
    if (protection.preventCopyDownload || rasterMode) return
    if (typeof window !== 'undefined' && typeof window.print === 'function') {
      window.print()
    }
  }, [protection.preventCopyDownload, rasterMode])

  const hasAnyOutline =
    (!isPagedStream && outline.length > 0) || Boolean(externalOutline && externalOutline.length > 0)

  const activeMatch = matches[activeMatchIdx] ?? null
  const pageNumbers = useMemo(
    () => Array.from({ length: Math.max(0, numPages) }, (_, i) => i + 1),
    [numPages],
  )

  const renderOutlineItems = (nodes: PdfOutlineNode[], depth = 0): React.ReactNode =>
    nodes.map((node, idx) => (
      <div key={`${depth}-${idx}-${node.title}`}>
        <button
          type="button"
          onClick={() => void handleOutlineClick(node)}
          style={{ paddingLeft: `${depth * 12 + 8}px` }}
          className="w-full truncate rounded px-2 py-1 text-left text-xs text-foreground/90 transition-colors hover:bg-muted hover:text-primary"
        >
          {node.title}
        </button>
        {node.items && node.items.length > 0 && renderOutlineItems(node.items, depth + 1)}
      </div>
    ))

  return (
    <div
      className={cn(
        'flex flex-col overflow-hidden rounded-xl border border-border/70 bg-background',
        className,
      )}
      data-testid="pdf-canvas-viewer"
      aria-label={title || 'PDF'}
    >
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs print:hidden">
        <div className="flex flex-wrap items-center gap-1.5">
          {hasAnyOutline && (
            <Button
              size="sm"
              variant={outlineOpen ? 'secondary' : 'outline'}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setOutlineOpen((v) => !v)}
              data-testid="pdf-outline-toggle"
            >
              <ListTree className="size-3.5" />
              <span className="hidden sm:inline">{t('viewer.pdfOutline')}</span>
            </Button>
          )}

          {!isPagedStream && !rasterMode && (
            <Button
              size="sm"
              variant={searchOpen ? 'secondary' : 'outline'}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setSearchOpen((v) => !v)}
              data-testid="pdf-search-toggle"
            >
              <Search className="size-3.5" />
              <span className="hidden sm:inline">{t('viewer.pdfSearchToggle')}</span>
            </Button>
          )}

          <div className="inline-flex rounded-md border bg-background p-0.5">
            <button
              type="button"
              onClick={() => setViewMode('single')}
              className={cn(
                'inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-colors',
                viewMode === 'single'
                  ? 'bg-secondary text-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
              title={t('viewer.pdfSinglePage')}
              data-testid="pdf-mode-single"
            >
              <FileText className="size-3" />
              <span className="hidden md:inline">{t('viewer.pdfSinglePage')}</span>
            </button>
            <button
              type="button"
              onClick={() => setViewMode('continuous')}
              className={cn(
                'inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-colors',
                viewMode === 'continuous'
                  ? 'bg-secondary text-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
              title={t('viewer.pdfContinuousScroll')}
              data-testid="pdf-mode-continuous"
            >
              <ScrollText className="size-3" />
              <span className="hidden md:inline">{t('viewer.pdfContinuousScroll')}</span>
            </button>
          </div>
        </div>

        {/* Page navigation */}
        <div className="flex items-center gap-1">
          <Button
            size="icon-sm"
            variant="outline"
            className="size-7"
            disabled={pageNumber <= 1 || loading}
            onClick={() => goToPage(pageNumber - 1)}
            aria-label={t('viewer.prevPage')}
            data-testid="pdf-prev-page"
          >
            <ChevronLeft className="size-3.5" />
          </Button>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              const parsed = Number.parseInt(pageInput, 10)
              if (Number.isFinite(parsed)) goToPage(parsed)
              else setPageInput(String(pageNumber))
            }}
            className="flex items-center gap-1"
          >
            <Input
              value={pageInput}
              onChange={(e) => setPageInput(e.target.value)}
              onBlur={() => {
                const parsed = Number.parseInt(pageInput, 10)
                if (Number.isFinite(parsed)) goToPage(parsed)
                else setPageInput(String(pageNumber))
              }}
              aria-label={t('previewExt.pdfPageJumpAria')}
              className="h-7 w-12 px-1.5 text-center font-mono text-xs tabular-nums"
              data-testid="pdf-page-input"
            />
            <span className="font-mono text-xs tabular-nums text-muted-foreground">
              / {numPages || '—'}
            </span>
          </form>
          <Button
            size="icon-sm"
            variant="outline"
            className="size-7"
            disabled={numPages === 0 || pageNumber >= numPages || loading}
            onClick={() => goToPage(pageNumber + 1)}
            aria-label={t('viewer.nextPage')}
            data-testid="pdf-next-page"
          >
            <ChevronRight className="size-3.5" />
          </Button>
        </div>

        {/* Zoom / Rotate / Print / Export */}
        <div className="flex items-center gap-1">
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setScale((s) => Math.max(0.5, Number((s - 0.15).toFixed(2))))}
            title={t('viewer.zoomOut')}
            aria-label={t('viewer.zoomOut')}
            data-testid="pdf-zoom-out"
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <span className="w-11 text-center font-mono text-[11px] tabular-nums">
            {Math.round(scale * 100)}%
          </span>
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setScale((s) => Math.min(3, Number((s + 0.15).toFixed(2))))}
            title={t('viewer.zoomIn')}
            aria-label={t('viewer.zoomIn')}
            data-testid="pdf-zoom-in"
          >
            <ZoomIn className="size-3.5" />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={handleFitWidth}
            title={t('previewExt.pdfFitWidth')}
            aria-label={t('previewExt.pdfFitWidth')}
          >
            <Maximize className="size-3.5" />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            className="size-7"
            onClick={() => setRotation((r) => (r + 90) % 360)}
            title={t('viewer.rotate')}
            aria-label={t('viewer.rotate')}
            data-testid="pdf-rotate"
          >
            <RotateCw className="size-3.5" />
          </Button>
          {!protection.preventCopyDownload && !rasterMode && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7"
              onClick={handlePrint}
              title={t('viewer.print')}
              aria-label={t('viewer.print')}
              data-testid="pdf-print-btn"
            >
              <Printer className="size-3.5" />
            </Button>
          )}
          {onExportPdf && !protection.preventCopyDownload && (
            <Button
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2 text-xs"
              disabled={exportingPdf}
              onClick={onExportPdf}
              data-testid="pdf-export-btn"
            >
              {exportingPdf ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileDown className="size-3.5" />
              )}
              <span className="hidden sm:inline">{t('viewer.exportPdf')}</span>
            </Button>
          )}
        </div>
      </div>

      {/* In-PDF Search Bar */}
      {searchOpen && !isPagedStream && !rasterMode && (
        <div
          className="flex flex-wrap items-center gap-2 border-b bg-muted/20 px-3 py-1.5 text-xs print:hidden"
          data-testid="pdf-search-bar"
        >
          <div className="relative flex-1 min-w-[180px] max-w-sm">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === 'Enter') {
                  e.preventDefault()
                  jumpToMatch(e.shiftKey ? activeMatchIdx - 1 : activeMatchIdx + 1)
                } else if (e.key === 'Escape') {
                  setSearchOpen(false)
                }
              }}
              placeholder={t('viewer.pdfSearchPlaceholder')}
              className="h-7 pl-8 pr-7 text-xs"
              data-testid="pdf-search-input"
            />
            {searchQuery && (
              <button
                type="button"
                onClick={() => setSearchQuery('')}
                className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                aria-label={t('common.clear')}
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>
          <span className="min-w-[48px] text-center font-mono text-[11px] tabular-nums text-muted-foreground">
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
              variant="outline"
              size="icon-sm"
              className="size-7"
              disabled={matches.length === 0}
              onClick={() => jumpToMatch(activeMatchIdx - 1)}
              aria-label={t('viewer.prevMatch')}
              data-testid="pdf-search-prev"
            >
              <ChevronUp className="size-3.5" />
            </Button>
            <Button
              variant="outline"
              size="icon-sm"
              className="size-7"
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

      {/* Body: Outline sidebar + Page Canvas Viewport */}
      <div className="flex h-[calc(100dvh-13rem)] min-h-[500px] overflow-hidden bg-[#f2f3f5] dark:bg-[#111317]">
        {outlineOpen && hasAnyOutline && (
          <aside
            className="w-56 shrink-0 overflow-y-auto border-r bg-card/80 p-2 print:hidden"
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
                      style={{
                        paddingLeft: `${Math.max(0, (item.level || 1) - 1) * 12 + 8}px`,
                      }}
                      className="w-full truncate rounded px-2 py-1 text-left text-xs text-foreground/90 transition-colors hover:bg-muted hover:text-primary"
                    >
                      {item.title}
                    </button>
                  ))}
            </div>
          </aside>
        )}

        <div
          ref={containerRef}
          className="relative flex flex-1 justify-center overflow-auto p-4"
        >
          {loading ? (
            <div className="flex items-center justify-center py-24 text-muted-foreground">
              <Loader2 className="size-6 animate-spin" />
            </div>
          ) : error ? (
            <div className="py-16 text-center text-sm text-destructive" role="alert">
              {error}
            </div>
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
                  pdfjsRef={pdfjsRef}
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
                activeMatch && activeMatch.page === pageNumber
                  ? activeMatch.matchIndexInPage
                  : null
              }
              pdfjsRef={pdfjsRef}
              loadPageDoc={loadPageDoc}
              onError={setError}
            />
          )}
        </div>
      </div>
    </div>
  )
}
