import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { getFileExtension } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import type { PptxPresentation, PptxViewer } from '@silurus/ooxml/pptx'
import {
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  Download,
  Grid2x2,
  Loader2,
  Lock,
  Maximize2,
  Minimize2,
  PanelLeft,
  Presentation,
  Search,
  StickyNote,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ClientPreviewSizeError,
  fetchBoundedArrayBuffer,
  handleOfficeHyperlinkClick,
  isInvalidPasswordOoxmlError,
  isPasswordRequiredOoxmlError,
  loadOptionalPresentationModelSources,
  resolveCjkFallback,
} from './clientOfficeUtils'

export interface SlideCanvasViewerProps {
  src: string
  filename: string
  sizeBytes?: number
  maxFileBytes: number
  canDownload?: boolean
  watermarkEnabled?: boolean
  watermarkText?: string
  initialSearchQuery?: string
  onDownload?: () => void
  onFallbackToPdf?: () => void
}

function LazySlideThumb({
  presentation,
  slideIndex,
  width,
}: {
  presentation: PptxPresentation
  slideIndex: number
  width: number
}) {
  const hostRef = useRef<HTMLDivElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const [visible, setVisible] = useState(slideIndex < 6)
  const [rendered, setRendered] = useState(false)

  useEffect(() => {
    if (visible) return
    const el = hostRef.current
    if (!el || typeof IntersectionObserver === 'undefined') {
      setVisible(true)
      return
    }
    const obs = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisible(true)
          obs.disconnect()
        }
      },
      { rootMargin: '160px' },
    )
    obs.observe(el)
    return () => obs.disconnect()
  }, [visible])

  useEffect(() => {
    if (!visible || !canvasRef.current) return
    let cancelled = false
    void presentation
      .renderSlide(canvasRef.current, slideIndex, { width, dpr: Math.min(window.devicePixelRatio || 1, 2) })
      .then(() => {
        if (!cancelled) setRendered(true)
      })
      .catch(() => {
        // Ignore individual thumbnail failure
      })
    return () => {
      cancelled = true
    }
  }, [visible, presentation, slideIndex, width])

  return (
    <div
      ref={hostRef}
      className="relative flex aspect-video w-full items-center justify-center overflow-hidden rounded bg-neutral-900/10"
    >
      <canvas ref={canvasRef} className="max-h-full max-w-full object-contain" />
      {!rendered && (
        <div className="absolute inset-0 flex items-center justify-center">
          <Loader2 className="size-3.5 animate-spin text-muted-foreground" />
        </div>
      )}
    </div>
  )
}

export function SlideCanvasViewer({
  src,
  filename,
  sizeBytes,
  maxFileBytes,
  canDownload = true,
  watermarkEnabled = false,
  watermarkText = '',
  initialSearchQuery = '',
  onDownload,
  onFallbackToPdf,
}: SlideCanvasViewerProps) {
  const { t, i18n } = useTranslation('kanri')
  const protection = useWatermarkProtection()
  const effectiveCanDownload = canDownload && !protection.disableDownload

  const stageRootRef = useRef<HTMLDivElement | null>(null)
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const viewerRef = useRef<Omit<PptxViewer, 'load'> | null>(null)
  const rawBufferRef = useRef<ArrayBuffer | null>(null)

  const [presentation, setPresentation] = useState<PptxPresentation | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [oversized, setOversized] = useState<{ actual: number; max: number } | null>(null)
  const [passwordNeeded, setPasswordNeeded] = useState(false)
  const [passwordInput, setPasswordInput] = useState('')
  const [passwordError, setPasswordError] = useState<string | null>(null)
  const [appliedPassword, setAppliedPassword] = useState<string | undefined>(undefined)

  const [slideCount, setSlideCount] = useState(0)
  const [slideNotes, setSlideNotes] = useState<string[]>([])
  const [currentSlide, setCurrentSlide] = useState(1)
  const [scale, setScale] = useState(1)
  const [showFilmstrip, setShowFilmstrip] = useState(true)
  const [showNotes, setShowNotes] = useState(false)
  const [overviewOpen, setOverviewOpen] = useState(false)
  const [isFullscreen, setIsFullscreen] = useState(false)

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

  useEffect(() => {
    let cancelled = false
    const ctrl = new AbortController()
    let activeViewer: Omit<PptxViewer, 'load'> | null = null
    let activePres: PptxPresentation | null = null

    setLoading(true)
    setError(null)
    setOversized(null)
    setPresentation(null)
    setSlideCount(0)
    setSlideNotes([])
    setCurrentSlide(1)

    async function mountDeck() {
      try {
        let buf = rawBufferRef.current
        if (!buf) {
          buf = await fetchBoundedArrayBuffer(src, maxFileBytes, ctrl.signal, sizeBytes)
          if (cancelled) return
          rawBufferRef.current = buf
        }

        const [pptxMod, optionalSources] = await Promise.all([
          import('@silurus/ooxml/pptx'),
          loadOptionalPresentationModelSources(ext),
        ])
        if (cancelled) return

        const pres = await pptxMod.PptxPresentation.load(buf.slice(0), {
          cjkFallback: resolveCjkFallback(i18n.language),
          password: appliedPassword,
          ...optionalSources,
        })
        if (cancelled) return
        activePres = pres

        const canvas = canvasRef.current
        if (!canvas) return
        const viewer = pptxMod.PptxViewer.fromPresentation(canvas, pres, {
          width: 960,
          enableTextSelection: effectiveCanDownload,
          enableMediaPlayback: true,
          enableHyperlinks: true,
          onHyperlinkClick: handleOfficeHyperlinkClick,
          zoomMin: 0.5,
          zoomMax: 2.25,
          onSlideChange: (idx, total) => {
            if (!cancelled) {
              setCurrentSlide(idx + 1)
              if (total > 0) setSlideCount(total)
            }
          },
          onScaleChange: (s) => {
            if (!cancelled) setScale(s)
          },
          onError: (err) => {
            if (!cancelled) setError(err.message || t('viewer.officeRenderFailed'))
          },
        })
        activeViewer = viewer
        viewerRef.current = viewer
        setPresentation(pres)
        setPasswordNeeded(false)
        setPasswordError(null)
        setSlideCount(Math.max(1, pres.slideCount))
        setSlideNotes(
          Array.from({ length: Math.max(0, pres.slideCount) }, (_, idx) =>
            viewer.getNotes(idx)?.trim() || '',
          ),
        )
        await viewer.goToSlide(0)
        if (!cancelled) {
          setScale(viewer.getScale() || 1)
          setLoading(false)
        }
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

    void mountDeck()
    return () => {
      cancelled = true
      ctrl.abort()
      if (activeViewer) {
        activeViewer.destroy()
      }
      if (viewerRef.current === activeViewer) {
        viewerRef.current = null
      }
      if (activePres && typeof (activePres as { destroy?: () => void }).destroy === 'function') {
        ;(activePres as { destroy: () => void }).destroy()
      }
    }
  }, [src, ext, sizeBytes, maxFileBytes, appliedPassword, effectiveCanDownload, i18n.language, t])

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

  const goToSlide = useCallback((num: number) => {
    const v = viewerRef.current
    if (!v || slideCount <= 0) return
    const clamped = Math.max(1, Math.min(slideCount, num))
    setCurrentSlide(clamped)
    void v.goToSlide(clamped - 1)
  }, [slideCount])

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
      // Ignore fullscreen rejection in headless environments
    }
  }, [])

  useEffect(() => {
    const onFs = () => setIsFullscreen(Boolean(document.fullscreenElement))
    document.addEventListener('fullscreenchange', onFs)
    return () => document.removeEventListener('fullscreenchange', onFs)
  }, [])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
        e.preventDefault()
        setSearchOpen(true)
        return
      }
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
        goToSlide(currentSlide + 1)
      } else if (e.key === 'ArrowLeft' || e.key === 'PageUp') {
        e.preventDefault()
        goToSlide(currentSlide - 1)
      } else if (e.key === 'Home') {
        e.preventDefault()
        goToSlide(1)
      } else if (e.key === 'End') {
        e.preventDefault()
        goToSlide(slideCount)
      } else if (e.key.toLowerCase() === 'g') {
        setOverviewOpen((v) => !v)
      } else if (e.key.toLowerCase() === 'n') {
        setShowNotes((v) => !v)
      } else if (e.key.toLowerCase() === 'f' || e.key === 'F5') {
        e.preventDefault()
        void toggleFullscreen()
      } else if (e.key === 'Escape' && overviewOpen) {
        setOverviewOpen(false)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [currentSlide, slideCount, goToSlide, toggleFullscreen, overviewOpen])

  const notes = slideNotes[Math.max(0, currentSlide - 1)] || ''
  const slideNumbers = Array.from({ length: Math.max(0, slideCount) }, (_, i) => i + 1)

  if (oversized) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 rounded-lg border bg-card px-6 py-16 text-center"
        data-testid="slide-canvas-oversized"
      >
        <Presentation className="size-10 text-amber-500/80" />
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
          {effectiveCanDownload && onDownload && (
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
        data-testid="slide-canvas-password-prompt"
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
      ref={stageRootRef}
      className="overflow-hidden rounded-lg border border-border/70 bg-background"
      data-testid="slide-canvas-viewer"
    >
      <WatermarkShield
        enabled={isFullscreen && watermarkEnabled}
        watermarkText={watermarkText}
        disableDownload={isFullscreen && !effectiveCanDownload}
      >
        <div className="flex h-full flex-col bg-background">
          {/* Presentation Toolbar */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
            <div className="flex items-center gap-1.5">
              <Button
                type="button"
                size="sm"
                variant={showFilmstrip ? 'secondary' : 'ghost'}
                className="h-7 px-2"
                onClick={() => setShowFilmstrip((v) => !v)}
                title={t('viewer.slideFilmstrip')}
              >
                <PanelLeft className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="outline"
                className="h-7 w-7"
                disabled={currentSlide <= 1 || loading}
                onClick={() => goToSlide(currentSlide - 1)}
              >
                <ChevronLeft className="size-3.5" />
              </Button>
              <span className="min-w-14 text-center font-mono text-xs font-medium">
                {currentSlide} / {Math.max(1, slideCount)}
              </span>
              <Button
                type="button"
                size="icon"
                variant="outline"
                className="h-7 w-7"
                disabled={currentSlide >= slideCount || loading}
                onClick={() => goToSlide(currentSlide + 1)}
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
                        void (e.shiftKey ? viewerRef.current?.findPrev() : viewerRef.current?.findNext())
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
                    onClick={() => {
                      void viewerRef.current?.findPrev()
                      setActiveMatch((p) => (p <= 1 ? matchCount : p - 1))
                    }}
                  >
                    <ChevronUp className="size-3.5" />
                  </Button>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    className="h-6 w-6"
                    disabled={matchCount === 0}
                    onClick={() => {
                      void viewerRef.current?.findNext()
                      setActiveMatch((p) => (p >= matchCount ? 1 : p + 1))
                    }}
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
                  size="icon"
                  variant="ghost"
                  className="h-7 w-7"
                  onClick={() => setSearchOpen(true)}
                  title={t('viewer.searchInDocument')}
                >
                  <Search className="size-3.5" />
                </Button>
              )}

              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                onClick={() => void viewerRef.current?.zoomOut()}
              >
                <ZoomOut className="size-3.5" />
              </Button>
              <span className="w-11 text-center font-mono text-[11px]">
                {Math.round(scale * 100)}%
              </span>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                onClick={() => void viewerRef.current?.zoomIn()}
              >
                <ZoomIn className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="sm"
                variant={overviewOpen ? 'secondary' : 'ghost'}
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => setOverviewOpen((v) => !v)}
              >
                <Grid2x2 className="size-3.5" />
                <span className="hidden sm:inline">{t('viewer.slideOverview')}</span>
              </Button>
              <Button
                type="button"
                size="sm"
                variant={showNotes ? 'secondary' : 'ghost'}
                className="h-7 gap-1 px-2 text-xs"
                onClick={() => setShowNotes((v) => !v)}
              >
                <StickyNote className="size-3.5" />
                <span className="hidden sm:inline">{t('viewer.speakerNotes')}</span>
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-7 w-7"
                onClick={() => void toggleFullscreen()}
                title={t('viewer.slideFullscreen')}
              >
                {isFullscreen ? (
                  <Minimize2 className="size-3.5" />
                ) : (
                  <Maximize2 className="size-3.5" />
                )}
              </Button>
            </div>
          </div>

          {/* Body */}
          {error ? (
            <div
              className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center text-xs"
              data-testid="slide-canvas-error"
            >
              <p className="max-w-md text-destructive">{error}</p>
              <div className="flex flex-wrap justify-center gap-2">
                {onFallbackToPdf && (
                  <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
                    {t('viewer.switchToPdfView')}
                  </Button>
                )}
                {effectiveCanDownload && onDownload && (
                  <Button type="button" size="sm" onClick={onDownload}>
                    <Download className="mr-1.5 size-3.5" />
                    {t('viewer.download')}
                  </Button>
                )}
              </div>
            </div>
          ) : overviewOpen && presentation ? (
            <div className="grid max-h-[68vh] grid-cols-2 gap-3 overflow-y-auto p-4 sm:grid-cols-3 md:grid-cols-4">
              {slideNumbers.map((num) => (
                <button
                  key={num}
                  type="button"
                  onClick={() => {
                    goToSlide(num)
                    setOverviewOpen(false)
                  }}
                  className={`flex flex-col gap-1.5 rounded-lg border p-2 text-left transition-all ${
                    num === currentSlide
                      ? 'border-primary ring-2 ring-primary/30'
                      : 'hover:border-primary/40'
                  }`}
                >
                  <LazySlideThumb presentation={presentation} slideIndex={num - 1} width={220} />
                  <span className="font-mono text-[11px] font-semibold text-primary">
                    {t('viewer.slideNumber', { num })}
                  </span>
                </button>
              ))}
            </div>
          ) : (
            <div className="flex min-h-[440px] flex-1 overflow-hidden">
              {showFilmstrip && presentation && (
                <div
                  className="hidden w-48 shrink-0 space-y-2 overflow-y-auto border-r bg-surface/60 p-2 md:block"
                  style={{ maxHeight: isFullscreen ? 'calc(100vh - 52px)' : 'calc(100dvh - 12rem)' }}
                >
                  {slideNumbers.map((num) => (
                    <button
                      key={num}
                      type="button"
                      onClick={() => goToSlide(num)}
                      className={`w-full rounded-md border p-1.5 text-left transition-colors ${
                        num === currentSlide
                          ? 'border-primary bg-primary/5 ring-1 ring-primary'
                          : 'border-transparent bg-card hover:border-border'
                      }`}
                    >
                      <LazySlideThumb
                        presentation={presentation}
                        slideIndex={num - 1}
                        width={156}
                      />
                      <div className="mt-1 flex items-center justify-between text-[10px] text-muted-foreground">
                        <span className="font-mono font-semibold">{num}</span>
                        {Boolean(slideNotes[num - 1]) && (
                          <StickyNote className="size-3 text-amber-500" />
                        )}
                      </div>
                    </button>
                  ))}
                </div>
              )}

              <div className="flex min-w-0 flex-1 flex-col">
                <div
                  className={`relative flex flex-1 items-center justify-center overflow-auto p-4 ${
                    isFullscreen ? 'bg-black' : 'bg-[#f2f3f5] dark:bg-[#111317]'
                  } ${effectiveCanDownload ? '' : 'select-none'}`}
                  style={{ maxHeight: isFullscreen ? 'calc(100vh - 110px)' : 'calc(100dvh - 12rem)' }}
                >
                  {loading && (
                    <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 bg-background/60 text-xs text-muted-foreground">
                      <Loader2 className="size-6 animate-spin text-primary" />
                      <span>{t('viewer.clientRenderingDocument')}</span>
                    </div>
                  )}
                  <canvas
                    ref={canvasRef}
                    className="max-h-full max-w-full rounded shadow-md"
                  />
                </div>

                {showNotes && (
                  <div className="max-h-36 overflow-y-auto border-t bg-card px-4 py-3 text-xs">
                    <div className="mb-1 font-semibold text-muted-foreground">
                      {t('viewer.speakerNotes')} · {t('viewer.slideNumber', { num: currentSlide })}
                    </div>
                    <p className="whitespace-pre-wrap leading-relaxed">
                      {notes || t('viewer.noSpeakerNotes')}
                    </p>
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </WatermarkShield>
    </div>
  )
}
