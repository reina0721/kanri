import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { getFileExtension } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import type { DocxScrollViewer } from '@silurus/ooxml/docx'
import {
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Download,
  FileText,
  GitCompareArrows,
  ListTree,
  Loader2,
  Lock,
  Maximize2,
  Printer,
  Search,
  Sparkles,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ClientPreviewSizeError,
  docxContainsMath,
  extractDocxHeadings,
  fetchBoundedArrayBuffer,
  handleOfficeHyperlinkClick,
  isInvalidPasswordOoxmlError,
  isPasswordRequiredOoxmlError,
  loadOptionalWordModelSources,
  resolveCjkFallback,
  type ExtractedDocxHeading,
} from './clientOfficeUtils'
import type { PdfOutlineEntry } from './PdfCanvasViewer'

export interface WordCanvasViewerProps {
  src: string
  filename: string
  sizeBytes?: number
  maxFileBytes: number
  canDownload?: boolean
  disableTextSelection?: boolean
  initialSearchQuery?: string
  onDownload?: () => void
  onFallbackLegacyDom?: () => void
  onFallbackToPdf?: () => void
  onOutlineChange?: (entries: PdfOutlineEntry[], numPages: number) => void
}

export function WordCanvasViewer({
  src,
  filename,
  sizeBytes,
  maxFileBytes,
  canDownload = true,
  disableTextSelection = false,
  initialSearchQuery = '',
  onDownload,
  onFallbackLegacyDom,
  onFallbackToPdf,
  onOutlineChange,
}: WordCanvasViewerProps) {
  const { t, i18n } = useTranslation('kanri')
  const protection = useWatermarkProtection()
  const textSelectionDisabled = disableTextSelection || protection.disableDownload

  const mountRef = useRef<HTMLDivElement | null>(null)
  const viewerRef = useRef<DocxScrollViewer | null>(null)
  const rawBufferRef = useRef<ArrayBuffer | null>(null)

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [oversized, setOversized] = useState<{ actual: number; max: number } | null>(null)
  const [passwordNeeded, setPasswordNeeded] = useState(false)
  const [passwordInput, setPasswordInput] = useState('')
  const [passwordError, setPasswordError] = useState<string | null>(null)
  const [appliedPassword, setAppliedPassword] = useState<string | undefined>(undefined)

  const [pageCount, setPageCount] = useState(0)
  const [currentPage, setCurrentPage] = useState(1)
  const [pageInput, setPageInput] = useState('1')
  const [scale, setScale] = useState(1)
  const [showTrackedChanges, setShowTrackedChanges] = useState(true)
  const [headings, setHeadings] = useState<ExtractedDocxHeading[]>([])
  const [outlineOpen, setOutlineOpen] = useState(false)

  const [searchOpen, setSearchOpen] = useState(Boolean(initialSearchQuery.trim()))
  const [searchQuery, setSearchQuery] = useState(initialSearchQuery)
  const [matchCount, setMatchCount] = useState(0)
  const [activeMatch, setActiveMatch] = useState(0)

  const ext = getFileExtension(filename)

  useEffect(() => {
    setAppliedPassword(undefined)
    setPasswordInput('')
    setPasswordNeeded(false)
    setPasswordError(null)
    rawBufferRef.current = null
  }, [src, filename])

  useEffect(() => {
    if (initialSearchQuery.trim()) {
      setSearchOpen(true)
      setSearchQuery(initialSearchQuery)
    }
  }, [initialSearchQuery])

  const jumpToHeading = useCallback(
    async (title: string) => {
      const v = viewerRef.current
      if (!v) return
      try {
        const matches = await v.findText(title)
        if (matches.length > 0) {
          await v.findNext()
        }
      } catch {
        // Ignore if search cannot locate heading text
      }
    },
    [],
  )

  useEffect(() => {
    if (!onOutlineChange) return
    const mapped: PdfOutlineEntry[] = headings.map((h) => ({
      title: h.title,
      level: h.level,
      onSelect: () => {
        void jumpToHeading(h.title)
      },
    }))
    onOutlineChange(mapped, pageCount)
  }, [headings, pageCount, onOutlineChange, jumpToHeading])

  useEffect(() => {
    let cancelled = false
    const ctrl = new AbortController()
    let activeViewer: DocxScrollViewer | null = null

    setLoading(true)
    setError(null)
    setOversized(null)
    setPageCount(0)
    setCurrentPage(1)
    setPageInput('1')

    async function mountDocument() {
      try {
        let buf = rawBufferRef.current
        if (!buf) {
          buf = await fetchBoundedArrayBuffer(src, maxFileBytes, ctrl.signal, sizeBytes)
          if (cancelled) return
          rawBufferRef.current = buf
        }

        const host = mountRef.current
        if (!host) return
        host.replaceChildren()

        const [docxMod, optionalSources] = await Promise.all([
          import('@silurus/ooxml/docx'),
          loadOptionalWordModelSources(ext),
        ])
        if (cancelled) return

        const mathRenderer =
          ext === 'docx' && docxContainsMath(buf)
            ? (await import('@silurus/ooxml/math')).math
            : undefined
        if (cancelled) return

        const viewer = new docxMod.DocxScrollViewer(host, {
          cjkFallback: resolveCjkFallback(i18n.language),
          password: appliedPassword,
          enableTextSelection: !textSelectionDisabled,
          enableHyperlinks: true,
          onHyperlinkClick: handleOfficeHyperlinkClick,
          comments: true,
          showTrackedChanges,
          progressiveLayout: true,
          enableZoom: true,
          refitOnResize: true,
          zoomMin: 0.5,
          zoomMax: 2.5,
          gap: 18,
          paddingTop: 20,
          paddingBottom: 28,
          paddingLeft: 16,
          paddingRight: 16,
          background: 'transparent',
          math: mathRenderer,
          ...optionalSources,
          onVisiblePageChange: (topIdx, total) => {
            if (cancelled) return
            setCurrentPage(topIdx + 1)
            setPageInput(String(topIdx + 1))
            if (total > 0) setPageCount(total)
          },
          onScaleChange: (nextScale) => {
            if (!cancelled) setScale(nextScale)
          },
          onError: (err) => {
            if (!cancelled) {
              setError(err.message || t('viewer.officeRenderFailed'))
            }
          },
        })
        activeViewer = viewer
        viewerRef.current = viewer

        // Pass a fresh slice copy so Worker transfer never detaches rawBufferRef for password retries.
        await viewer.load(buf.slice(0))
        if (cancelled) {
          viewer.destroy()
          return
        }
        setPasswordNeeded(false)
        setPasswordError(null)
        setPageCount(Math.max(1, viewer.pageCount))
        setScale(viewer.getScale() || 1)
        if (ext === 'docx' || ext === 'docm' || ext === 'dotx') {
          setHeadings(extractDocxHeadings(buf))
        } else {
          setHeadings([])
        }
        setLoading(false)
      } catch (err) {
        if (cancelled || (err instanceof DOMException && err.name === 'AbortError')) return
        if (err instanceof ClientPreviewSizeError) {
          setOversized({ actual: err.actualBytes, max: err.maxBytes })
          setLoading(false)
          return
        }
        if (isPasswordRequiredOoxmlError(err)) {
          setPasswordNeeded(true)
          setPasswordError(
            isInvalidPasswordOoxmlError(err) ? t('viewer.clientInvalidPassword') : null,
          )
          setLoading(false)
          return
        }
        setError(err instanceof Error ? err.message : t('viewer.officeRenderFailed'))
        setLoading(false)
      }
    }

    void mountDocument()
    return () => {
      cancelled = true
      ctrl.abort()
      if (activeViewer) {
        activeViewer.destroy()
      }
      if (viewerRef.current === activeViewer) {
        viewerRef.current = null
      }
    }
  }, [
    src,
    ext,
    sizeBytes,
    maxFileBytes,
    appliedPassword,
    textSelectionDisabled,
    showTrackedChanges,
    i18n.language,
    t,
  ])

  // Sync in-document search
  useEffect(() => {
    const v = viewerRef.current
    if (!v || loading || passwordNeeded || error || oversized) return
    const q = searchQuery.trim()
    if (!q) {
      v.clearFind()
      setMatchCount(0)
      setActiveMatch(0)
      return
    }
    let cancelled = false
    const timer = window.setTimeout(() => {
      void v
        .findText(q)
        .then(async (matches) => {
          if (cancelled) return
          setMatchCount(matches.length)
          if (matches.length > 0) {
            await v.findNext()
            if (!cancelled) setActiveMatch(1)
          } else {
            setActiveMatch(0)
          }
        })
        .catch(() => {
          if (!cancelled) {
            setMatchCount(0)
            setActiveMatch(0)
          }
        })
    }, 200)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [searchQuery, loading, passwordNeeded, error, oversized])

  const handleFindNext = async () => {
    const v = viewerRef.current
    if (!v || matchCount === 0) return
    await v.findNext()
    setActiveMatch((prev) => (prev >= matchCount ? 1 : prev + 1))
  }

  const handleFindPrev = async () => {
    const v = viewerRef.current
    if (!v || matchCount === 0) return
    await v.findPrev()
    setActiveMatch((prev) => (prev <= 1 ? matchCount : prev - 1))
  }

  const goToPage = (nextPage: number) => {
    const v = viewerRef.current
    if (!v || pageCount <= 0) return
    const clamped = Math.max(1, Math.min(pageCount, nextPage))
    setCurrentPage(clamped)
    setPageInput(String(clamped))
    v.scrollToPage(clamped - 1, { behavior: 'smooth' })
  }

  const handleToggleTrackedChanges = () => {
    const next = !showTrackedChanges
    setShowTrackedChanges(next)
    void viewerRef.current?.setShowTrackedChanges(next)
  }

  if (oversized) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 rounded-lg border bg-card px-6 py-16 text-center"
        data-testid="word-canvas-oversized"
      >
        <FileText className="size-10 text-amber-500/80" />
        <div className="max-w-md space-y-1">
          <p className="text-sm font-medium">{t('viewer.clientFileTooLargeTitle')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.clientFileTooLargeDesc', {
              size: formatBytes(oversized.actual),
              limit: formatBytes(oversized.max),
            })}
          </p>
        </div>
        <div className="flex flex-wrap justify-center gap-2">
          {onFallbackToPdf && (
            <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
              {t('viewer.switchToPdfView')}
            </Button>
          )}
          {canDownload && onDownload && (
            <Button type="button" size="sm" onClick={onDownload} className="gap-1.5">
              <Download className="size-4" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  if (passwordNeeded) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-4 rounded-lg border bg-card px-6 py-16 text-center"
        data-testid="word-canvas-password-prompt"
      >
        <Lock className="size-9 text-amber-500/80" />
        <div className="max-w-sm space-y-1">
          <p className="text-sm font-medium">{t('viewer.clientPasswordPromptTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('viewer.clientPasswordPromptDesc')}</p>
        </div>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!passwordInput) return
            setAppliedPassword(passwordInput)
          }}
          className="flex w-full max-w-xs items-center gap-2"
        >
          <Input
            type="password"
            value={passwordInput}
            onChange={(e) => setPasswordInput(e.target.value)}
            placeholder={t('viewer.clientPasswordPlaceholder')}
            className="h-8 text-xs"
            autoComplete="off"
          />
          <Button type="submit" size="sm" className="h-8 shrink-0">
            {t('viewer.clientUnlock')}
          </Button>
        </form>
        {passwordError && <p className="text-xs text-destructive">{passwordError}</p>}
      </div>
    )
  }

  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg border border-border/70 bg-background"
      data-testid="word-canvas-viewer"
      onKeyDown={(e) => {
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
          e.preventDefault()
          setSearchOpen(true)
        }
      }}
      tabIndex={0}
      aria-label={filename}
    >
      {/* Desktop Word / WPS style command bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-card/85 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-1.5">
          {headings.length > 0 && (
            <Button
              type="button"
              size="sm"
              variant={outlineOpen ? 'secondary' : 'ghost'}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setOutlineOpen((v) => !v)}
              data-testid="word-outline-toggle"
            >
              <ListTree className="size-3.5" />
              <span className="hidden sm:inline">{t('viewer.outline')}</span>
            </Button>
          )}
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            disabled={currentPage <= 1 || loading}
            onClick={() => goToPage(currentPage - 1)}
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
              className="h-7 w-12 px-1.5 text-center font-mono text-xs"
              aria-label={t('viewer.pageNumber')}
            />
            <span className="font-mono text-muted-foreground">/ {Math.max(1, pageCount)}</span>
          </form>
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-7 w-7"
            disabled={currentPage >= pageCount || loading}
            onClick={() => goToPage(currentPage + 1)}
            aria-label={t('viewer.nextPage')}
          >
            <ChevronRight className="size-3.5" />
          </Button>
        </div>

        <div className="flex flex-wrap items-center gap-1">
          {searchOpen ? (
            <div className="flex items-center gap-1 rounded-md border bg-background px-1.5 py-0.5">
              <Search className="size-3.5 text-muted-foreground" />
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    void (e.shiftKey ? handleFindPrev() : handleFindNext())
                  } else if (e.key === 'Escape') {
                    setSearchQuery('')
                    setSearchOpen(false)
                  }
                }}
                placeholder={t('viewer.searchInDocument')}
                className="h-6 w-36 border-0 px-1 text-xs shadow-none focus-visible:ring-0"
                autoFocus
              />
              {searchQuery.trim() && (
                <span className="font-mono text-[11px] text-muted-foreground">
                  {matchCount > 0 ? `${activeMatch}/${matchCount}` : '0'}
                </span>
              )}
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6"
                disabled={matchCount === 0}
                onClick={() => void handleFindPrev()}
              >
                <ChevronUp className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6"
                disabled={matchCount === 0}
                onClick={() => void handleFindNext()}
              >
                <ChevronDown className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6"
                onClick={() => {
                  setSearchQuery('')
                  setSearchOpen(false)
                }}
              >
                <X className="size-3.5" />
              </Button>
            </div>
          ) : (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setSearchOpen(true)}
            >
              <Search className="size-3.5" />
              <span className="hidden md:inline">{t('viewer.searchInDocument')}</span>
            </Button>
          )}

          <Button
            type="button"
            size="sm"
            variant={showTrackedChanges ? 'secondary' : 'ghost'}
            className="h-7 gap-1 px-2 text-xs"
            onClick={handleToggleTrackedChanges}
            title={t('viewer.wordTrackedChanges')}
          >
            <GitCompareArrows className="size-3.5" />
          </Button>

          <div className="mx-0.5 h-4 w-px bg-border" />

          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7"
            onClick={() => viewerRef.current?.zoomOut()}
            aria-label={t('viewer.zoomOut')}
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <span className="w-11 text-center font-mono text-[11px]">{Math.round(scale * 100)}%</span>
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7"
            onClick={() => viewerRef.current?.zoomIn()}
            aria-label={t('viewer.zoomIn')}
          >
            <ZoomIn className="size-3.5" />
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-7 px-2 text-xs"
            onClick={() => viewerRef.current?.fitWidth()}
            title={t('viewer.fitWidth')}
          >
            <Maximize2 className="size-3.5" />
          </Button>
          {!textSelectionDisabled && canDownload && (
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-7 w-7"
              onClick={() => window.print()}
              title={t('viewer.print')}
              aria-label={t('viewer.print')}
            >
              <Printer className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {/* Main Stage */}
      {error ? (
        <div
          className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center text-xs"
          data-testid="word-canvas-error"
        >
          <p className="max-w-md text-destructive">{error}</p>
          <div className="flex flex-wrap justify-center gap-2">
            {onFallbackLegacyDom && ext === 'docx' && (
              <Button type="button" size="sm" variant="outline" onClick={onFallbackLegacyDom}>
                <Sparkles className="mr-1.5 size-3.5" />
                {t('viewer.switchToCompatView')}
              </Button>
            )}
            {onFallbackToPdf && (
              <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
                {t('viewer.switchToPdfView')}
              </Button>
            )}
            {canDownload && onDownload && (
              <Button type="button" size="sm" onClick={onDownload}>
                <Download className="mr-1.5 size-3.5" />
                {t('viewer.download')}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div className="relative flex h-[calc(100dvh-11.5rem)] min-h-[520px] overflow-hidden bg-[#f2f3f5] dark:bg-[#111317]">
          {outlineOpen && headings.length > 0 && (
            <aside className="w-60 shrink-0 space-y-0.5 overflow-y-auto border-r bg-card/95 p-2 text-xs">
              <div className="px-2 py-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                {t('viewer.outline')}
              </div>
              {headings.map((h, idx) => (
                <button
                  key={`${idx}-${h.title}`}
                  type="button"
                  onClick={() => void jumpToHeading(h.title)}
                  style={{ paddingLeft: `${(h.level - 1) * 12 + 8}px` }}
                  className="block w-full truncate rounded px-2 py-1 text-left text-foreground/90 transition-colors hover:bg-muted"
                >
                  {h.title}
                </button>
              ))}
            </aside>
          )}
          <div
            className={`relative min-w-0 flex-1 overflow-hidden ${
              textSelectionDisabled ? 'select-none' : ''
            }`}
          >
            {loading && (
              <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 bg-background/60 text-xs text-muted-foreground backdrop-blur-[1px]">
                <Loader2 className="size-6 animate-spin text-primary" />
                <span>{t('viewer.clientRenderingDocument')}</span>
              </div>
            )}
            <div ref={mountRef} className="h-full w-full" />
          </div>
        </div>
      )}
    </div>
  )
}
