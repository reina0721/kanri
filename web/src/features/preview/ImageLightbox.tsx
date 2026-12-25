import { Button } from '@kanri/design-system/office'
import { Dialog, DialogContent, DialogTitle } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { WatermarkShield } from '@/components/WatermarkShield'
import { diagnoseStreamFailure } from '@/lib/api/errors'
import { isKanriApiUrl } from '@/lib/assetSrc'
import { formatBytes } from '@/lib/config'
import {
  ChevronLeft,
  ChevronRight,
  Download,
  Maximize2,
  RotateCcw,
  RotateCw,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TransformComponent, TransformWrapper } from 'react-zoom-pan-pinch'

export interface LightboxGalleryItem {
  src: string
  alt?: string
  sizeBytes?: number
  renewSource?: () => Promise<string | null>
}

interface ImageLightboxProps {
  src: string
  alt?: string
  sizeBytes?: number
  allowFullscreen?: boolean
  renewSource?: () => Promise<string | null>
  onDownload?: () => void
  gallery?: LightboxGalleryItem[]
  initialIndex?: number
  onActiveItemChange?: (item: LightboxGalleryItem, index: number) => void
  onDimensionsChange?: (dims: { width: number; height: number } | null) => void
  className?: string
}

function LightboxStage({
  src,
  alt,
  sizeBytes,
  allowFullscreen,
  onOpenFullscreen,
  renewSource,
  onDownload,
  hasGallery,
  activeIndex,
  totalCount,
  onPrev,
  onNext,
  onDimensionsChange,
}: {
  src: string
  alt?: string
  sizeBytes?: number
  allowFullscreen?: boolean
  onOpenFullscreen?: () => void
  renewSource?: () => Promise<string | null>
  onDownload?: () => void
  hasGallery: boolean
  activeIndex: number
  totalCount: number
  onPrev?: () => void
  onNext?: () => void
  onDimensionsChange?: (dims: { width: number; height: number } | null) => void
}) {
  const { t } = useTranslation('kanri')
  const [rotation, setRotation] = useState(0)
  const [backdrop, setBackdrop] = useState<'neutral' | 'checker' | 'dark'>('neutral')
  const [loadState, setLoadState] = useState<'loading' | 'ready' | 'error'>('loading')
  const [errorDetail, setErrorDetail] = useState<string | null>(null)
  const [dimensions, setDimensions] = useState<{ width: number; height: number } | null>(null)
  const [image, setImage] = useState({ src, attempt: 0 })
  const probeAbortRef = useRef<AbortController | null>(null)
  const renewSourceRef = useRef(renewSource)
  useEffect(() => {
    renewSourceRef.current = renewSource
  }, [renewSource])

  useEffect(() => {
    return () => {
      probeAbortRef.current?.abort()
    }
  }, [])

  // Lazily resolve source if gallery item was deferred with empty src + renewSource
  useEffect(() => {
    const renew = renewSourceRef.current
    if (src || !renew) return
    let cancelled = false
    setLoadState('loading')
    renew()
      .then((resolved) => {
        if (cancelled) return
        if (resolved) {
          setImage((previous) => ({ src: resolved, attempt: previous.attempt + 1 }))
        } else {
          setLoadState('error')
        }
      })
      .catch(() => {
        if (!cancelled) setLoadState('error')
      })
    return () => {
      cancelled = true
    }
  }, [src])

  const retry = async () => {
    probeAbortRef.current?.abort()
    setErrorDetail(null)
    setLoadState('loading')
    try {
      const next = renewSource ? await renewSource() : src
      if (!next) {
        setLoadState('error')
        return
      }
      setImage((previous) => ({ src: next, attempt: previous.attempt + 1 }))
    } catch {
      setLoadState('error')
    }
  }

  const handleImageError = () => {
    setLoadState('error')
    const failedSrc = image.src
    if (!failedSrc || failedSrc.startsWith('data:') || failedSrc.startsWith('blob:')) {
      return
    }
    probeAbortRef.current?.abort()
    const ctrl = new AbortController()
    probeAbortRef.current = ctrl
    void diagnoseStreamFailure(failedSrc, ctrl.signal).then((detail) => {
      if (!ctrl.signal.aborted && detail) {
        setErrorDetail(detail)
      }
    })
  }

  return (
    <TransformWrapper
      initialScale={1}
      minScale={0.4}
      maxScale={6}
      centerOnInit
      wheel={{ step: 0.15 }}
    >
      {({ zoomIn, zoomOut, resetTransform }) => (
        <div className="flex flex-col rounded-lg border border-border/60 bg-muted/20 overflow-hidden">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-card/80 px-3 py-2 text-xs">
            <div className="flex min-w-0 items-center gap-2 max-w-[55%]">
              <span className="truncate font-medium text-muted-foreground">{alt || ''}</span>
              {hasGallery && totalCount > 1 && (
                <span
                  className="shrink-0 rounded-full bg-muted px-2 py-0.5 text-[11px] font-medium tabular-nums text-foreground"
                  data-testid="lightbox-index-pill"
                >
                  {activeIndex + 1} / {totalCount}
                </span>
              )}
              {(dimensions || sizeBytes !== undefined) && (
                <span
                  className="hidden sm:inline shrink-0 text-[11px] tabular-nums text-muted-foreground"
                  data-testid="lightbox-dimensions"
                >
                  {[
                    dimensions ? `${dimensions.width} × ${dimensions.height}` : '',
                    sizeBytes !== undefined ? formatBytes(sizeBytes) : '',
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
              )}
            </div>
            <div className="flex items-center gap-1">
              {hasGallery && totalCount > 1 && onPrev && onNext && (
                <>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    className="h-7 w-7"
                    onClick={onPrev}
                    title={t('viewer.prevImage')}
                    aria-label={t('viewer.prevImage')}
                    data-testid="lightbox-prev"
                  >
                    <ChevronLeft className="size-3.5" />
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    className="h-7 w-7"
                    onClick={onNext}
                    title={t('viewer.nextImage')}
                    aria-label={t('viewer.nextImage')}
                    data-testid="lightbox-next"
                  >
                    <ChevronRight className="size-3.5" />
                  </Button>
                </>
              )}
              <Button
                type="button"
                variant="outline"
                size="icon"
                className="h-7 w-7"
                onClick={() => zoomOut()}
                title={t('viewer.zoomOut')}
                aria-label={t('viewer.zoomOut')}
              >
                <ZoomOut className="size-3.5" />
              </Button>
              <Button
                type="button"
                variant="outline"
                size="icon"
                className="h-7 w-7"
                onClick={() => zoomIn()}
                title={t('viewer.zoomIn')}
                aria-label={t('viewer.zoomIn')}
              >
                <ZoomIn className="size-3.5" />
              </Button>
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
              <Button
                type="button"
                variant="outline"
                size="icon"
                className="h-7 w-7"
                onClick={() => {
                  resetTransform()
                  setRotation(0)
                }}
                title={t('viewer.resetZoom')}
                aria-label={t('viewer.resetZoom')}
              >
                <RotateCcw className="size-3.5" />
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-7 px-2 text-[11px]"
                onClick={() =>
                  setBackdrop((b) => (b === 'neutral' ? 'checker' : b === 'checker' ? 'dark' : 'neutral'))
                }
                title={t('viewer.backdropToggle')}
              >
                {backdrop === 'neutral'
                  ? t('viewer.backdropLight')
                  : backdrop === 'checker'
                    ? t('viewer.backdropGrid')
                    : t('viewer.backdropDark')}
              </Button>
              {allowFullscreen && onOpenFullscreen && (
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  className="h-7 w-7"
                  onClick={onOpenFullscreen}
                  title={t('viewer.fullscreen')}
                  aria-label={t('viewer.fullscreen')}
                >
                  <Maximize2 className="size-3.5" />
                </Button>
              )}
            </div>
          </div>

          <div
            className={`relative flex min-h-[420px] max-h-[82vh] items-center justify-center overflow-hidden p-5 ${
              backdrop === 'dark'
                ? 'bg-neutral-950'
                : backdrop === 'checker'
                  ? 'bg-[radial-gradient(hsl(var(--border))_1px,transparent_1px)] [background-size:16px_16px] bg-muted/20'
                  : 'bg-muted/30'
            }`}
          >
            {loadState === 'loading' && (
              <p role="status" className="absolute text-sm text-muted-foreground">
                {t('common.loading')}
              </p>
            )}
            {loadState === 'error' && (
              <div role="alert" className="z-10 max-w-md space-y-2.5 text-center text-sm">
                <p className="font-medium">{t('viewer.previewLoadFailed')}</p>
                {errorDetail && (
                  <p
                    className="text-xs leading-relaxed text-muted-foreground break-words"
                    data-testid="lightbox-error-detail"
                  >
                    {errorDetail}
                  </p>
                )}
                <div className="flex flex-wrap items-center justify-center gap-2">
                  <Button variant="outline" size="sm" onClick={() => void retry()}>
                    {t('upload.retry')}
                  </Button>
                  {onDownload && (
                    <Button variant="secondary" size="sm" onClick={onDownload} className="gap-1.5">
                      <Download className="size-3.5" />
                      <span>{t('viewer.download')}</span>
                    </Button>
                  )}
                </div>
              </div>
            )}
            <TransformComponent
              wrapperClass={
                loadState === 'ready'
                  ? '!w-full !h-full flex items-center justify-center'
                  : '!absolute invisible'
              }
              contentClass="flex items-center justify-center"
            >
              {image.src && (
                <img
                  key={image.attempt}
                  src={image.src}
                  crossOrigin={isKanriApiUrl(image.src) ? 'use-credentials' : undefined}
                  onLoad={(e) => {
                    const el = e.currentTarget
                    if (el.naturalWidth > 0 && el.naturalHeight > 0) {
                      const dims = { width: el.naturalWidth, height: el.naturalHeight }
                      setDimensions(dims)
                      onDimensionsChange?.(dims)
                    }
                    setErrorDetail(null)
                    setLoadState('ready')
                  }}
                  onError={handleImageError}
                  alt={alt || ''}
                  draggable={false}
                  style={{ transform: `rotate(${rotation}deg)` }}
                  className="max-h-[76vh] max-w-full rounded object-contain transition-transform duration-150"
                />
              )}
            </TransformComponent>
          </div>
        </div>
      )}
    </TransformWrapper>
  )
}

export function ImageLightbox({
  src,
  alt,
  sizeBytes,
  allowFullscreen = true,
  renewSource,
  onDownload,
  gallery,
  initialIndex = 0,
  onActiveItemChange,
  onDimensionsChange,
  className,
}: ImageLightboxProps) {
  const [fullscreenOpen, setFullscreenOpen] = useState(false)
  const protection = useWatermarkProtection()

  const items = useMemo<LightboxGalleryItem[]>(() => {
    if (gallery && gallery.length > 0) return gallery
    return [{ src, alt, sizeBytes, renewSource }]
  }, [gallery, src, alt, sizeBytes, renewSource])

  const clampedInitial = Math.max(0, Math.min(items.length - 1, initialIndex))
  const [activeIndex, setActiveIndex] = useState(clampedInitial)

  useEffect(() => {
    setActiveIndex(Math.max(0, Math.min(items.length - 1, initialIndex)))
  }, [initialIndex, items.length, src])

  const hasGallery = items.length > 1
  const currentItem = items[activeIndex] ?? items[0]

  useEffect(() => {
    if (currentItem) {
      onActiveItemChange?.(currentItem, activeIndex)
    }
  }, [currentItem, activeIndex, onActiveItemChange])

  const handlePrev = useCallback(() => {
    setActiveIndex((idx) => (idx - 1 + items.length) % items.length)
  }, [items.length])

  const handleNext = useCallback(() => {
    setActiveIndex((idx) => (idx + 1) % items.length)
  }, [items.length])

  useEffect(() => {
    if (!hasGallery) return
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA')) return
      if (e.key === 'ArrowLeft') {
        e.preventDefault()
        handlePrev()
      } else if (e.key === 'ArrowRight') {
        e.preventDefault()
        handleNext()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [hasGallery, handlePrev, handleNext])

  const stageKey = `${activeIndex}:${currentItem.src}:${currentItem.alt ?? ''}`

  return (
    <div className={className} data-testid="image-lightbox">
      <LightboxStage
        key={stageKey}
        src={currentItem.src}
        alt={currentItem.alt}
        sizeBytes={currentItem.sizeBytes}
        allowFullscreen={allowFullscreen}
        renewSource={currentItem.renewSource}
        onDownload={onDownload}
        hasGallery={hasGallery}
        activeIndex={activeIndex}
        totalCount={items.length}
        onPrev={handlePrev}
        onNext={handleNext}
        onDimensionsChange={onDimensionsChange}
        onOpenFullscreen={() => setFullscreenOpen(true)}
      />

      {allowFullscreen && fullscreenOpen && (
        <Dialog open={fullscreenOpen} onOpenChange={setFullscreenOpen}>
          <DialogContent className="max-w-[95vw] w-[95vw] p-4">
            <DialogTitle className="sr-only">{currentItem.alt || 'Image'}</DialogTitle>
            <WatermarkShield
              enabled={protection.active}
              disableDownload={protection.disableDownload}
              watermarkText={protection.watermarkText}
              compact
            >
              <LightboxStage
                key={stageKey}
                src={currentItem.src}
                alt={currentItem.alt}
                sizeBytes={currentItem.sizeBytes}
                allowFullscreen={false}
                renewSource={currentItem.renewSource}
                onDownload={onDownload}
                hasGallery={hasGallery}
                activeIndex={activeIndex}
                totalCount={items.length}
                onPrev={handlePrev}
                onNext={handleNext}
              />
            </WatermarkShield>
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
