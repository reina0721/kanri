'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { TransformComponent, TransformWrapper } from 'react-zoom-pan-pinch'
import {
  AlertTriangle,
  ChevronLeft,
  ChevronRight,
  Loader2,
  Maximize2,
  RefreshCw,
  RotateCw,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import {
  MediaLightboxOverlay,
  type MediaLightboxStandaloneSlide,
} from './MediaLightboxOverlay'
import { diagnoseStreamFailure } from './previewApi'
import './i18n'

export interface ImageGalleryItem {
  src: string
  alt?: string
  sizeBytes?: number
  renewSource?: () => Promise<string | null>
}

export interface ImageZoomViewerProps {
  src: string
  alt?: string
  sizeBytes?: number
  allowFullscreen?: boolean
  renewSource?: () => Promise<string | null>
  onDownload?: () => void
  gallery?: ImageGalleryItem[]
  initialIndex?: number
  onActiveItemChange?: (item: ImageGalleryItem, index: number) => void
  onDimensionsChange?: (dims: { width: number; height: number } | null) => void
  className?: string
}

function ImageStageSurface({
  src,
  alt,
  allowFullscreen,
  onOpenFullscreen,
  renewSource,
  hasGallery,
  activeIndex,
  totalCount,
  onPrev,
  onNext,
  onDimensionsChange,
}: {
  src: string
  alt?: string
  allowFullscreen?: boolean
  onOpenFullscreen?: () => void
  renewSource?: () => Promise<string | null>
  hasGallery: boolean
  activeIndex: number
  totalCount: number
  onPrev?: () => void
  onNext?: () => void
  onDimensionsChange?: (dims: { width: number; height: number } | null) => void
}) {
  const { t } = useTranslation('kanri')
  const [scale, setScale] = useState(1)
  const [rotation, setRotation] = useState(0)
  const [backdrop, setBackdrop] = useState<'neutral' | 'checker' | 'dark'>('neutral')
  const [loadState, setLoadState] = useState<'loading' | 'ready' | 'error'>('loading')
  const [errorDetail, setErrorDetail] = useState<string | null>(null)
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

  useEffect(() => {
    const renew = renewSourceRef.current
    if (src || !renew) return
    let cancelled = false
    setLoadState('loading')
    renew()
      .then((resolved) => {
        if (cancelled) return
        if (resolved) setImage((p) => ({ src: resolved, attempt: p.attempt + 1 }))
        else setLoadState('error')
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
      setImage((p) => ({ src: next, attempt: p.attempt + 1 }))
    } catch {
      setLoadState('error')
    }
  }

  const handleImageError = () => {
    setLoadState('error')
    const failedSrc = image.src
    if (!failedSrc || failedSrc.startsWith('data:') || failedSrc.startsWith('blob:')) return
    probeAbortRef.current?.abort()
    const ctrl = new AbortController()
    probeAbortRef.current = ctrl
    void diagnoseStreamFailure(failedSrc, ctrl.signal).then((detail) => {
      if (!ctrl.signal.aborted && detail) setErrorDetail(detail)
    })
  }

  const backdropStyle =
    backdrop === 'checker'
      ? {
          backgroundImage:
            'linear-gradient(45deg, rgba(128,128,128,0.12) 25%, transparent 25%), linear-gradient(-45deg, rgba(128,128,128,0.12) 25%, transparent 25%), linear-gradient(45deg, transparent 75%, rgba(128,128,128,0.12) 75%), linear-gradient(-45deg, transparent 75%, rgba(128,128,128,0.12) 75%)',
          backgroundSize: '16px 16px',
          backgroundPosition: '0 0, 0 8px, 8px -8px, -8px 0px',
        }
      : undefined

  return (
    <TransformWrapper
      initialScale={1}
      minScale={0.25}
      maxScale={5}
      centerOnInit
      limitToBounds
      wheel={{
        step: 0.025,
        wheelDisabled: true,
        touchPadDisabled: false,
        activationKeys: [],
      }}
      pinch={{ step: 5 }}
      panning={{ disabled: scale <= 1.01, velocityDisabled: false }}
      doubleClick={{ mode: scale > 1.05 ? 'reset' : 'zoomIn', step: 1.0, animationTime: 200 }}
      onTransform={(_ref, state) => {
        setScale(state.scale)
      }}
    >
      {({ zoomIn, zoomOut, resetTransform }) => (
        <div
          style={backdropStyle}
          onWheelCapture={(e) => {
            if (e.metaKey && !e.ctrlKey) {
              e.preventDefault()
              if (e.deltaY < 0) zoomIn(0.2, 120)
              else zoomOut(0.2, 120)
            }
          }}
          className={cn(
            'relative flex min-h-[420px] items-center justify-center overflow-hidden rounded-xl border border-border/70 p-4 pb-16',
            backdrop === 'dark' ? 'bg-neutral-950' : 'bg-muted/25',
          )}
        >
          {hasGallery && totalCount > 1 && (
            <>
              <Button
                size="icon-sm"
                variant="secondary"
                className="absolute left-3 top-1/2 z-10 size-8 -translate-y-1/2 rounded-full opacity-85 hover:opacity-100"
                onClick={onPrev}
                aria-label={t('viewer.prevImage')}
              >
                <ChevronLeft className="size-4" />
              </Button>
              <Button
                size="icon-sm"
                variant="secondary"
                className="absolute right-3 top-1/2 z-10 size-8 -translate-y-1/2 rounded-full opacity-85 hover:opacity-100"
                onClick={onNext}
                aria-label={t('viewer.nextImage')}
              >
                <ChevronRight className="size-4" />
              </Button>
            </>
          )}

          {loadState === 'loading' && (
            <div className="absolute inset-0 z-10 flex items-center justify-center">
              <Loader2 className="size-6 animate-spin text-primary" />
            </div>
          )}

          {loadState === 'error' && (
            <div className="flex flex-col items-center gap-2 py-14 text-center">
              <AlertTriangle className="size-8 text-amber-500/80" />
              <p className="text-sm text-muted-foreground">
                {t('viewer.previewLoadFailed')}
                {errorDetail ? ` (${errorDetail})` : ''}
              </p>
              <Button size="sm" variant="outline" onClick={() => void retry()}>
                <RefreshCw className="size-3.5" />
                <span>{t('previewExt.retryLoad')}</span>
              </Button>
            </div>
          )}

          <TransformComponent
            wrapperClass={
              loadState === 'ready'
                ? '!w-full !h-[72vh] flex items-center justify-center'
                : '!absolute invisible'
            }
            contentClass="flex items-center justify-center"
          >
            {image.src && (
              <img
                key={image.attempt}
                src={image.src}
                crossOrigin={image.src.startsWith('/api/') ? 'use-credentials' : undefined}
                onLoad={(e) => {
                  const el = e.currentTarget
                  if (el.naturalWidth > 0 && el.naturalHeight > 0) {
                    const dims = { width: el.naturalWidth, height: el.naturalHeight }
                    onDimensionsChange?.(dims)
                  }
                  setErrorDetail(null)
                  setLoadState('ready')
                }}
                onError={handleImageError}
                alt={alt || ''}
                draggable={false}
                style={{ transform: `rotate(${rotation}deg)` }}
                className="max-h-[72vh] max-w-full rounded object-contain transition-transform duration-150"
              />
            )}
          </TransformComponent>

          {/* Floating Bottom Pill HUD */}
          <div
            data-testid="image-zoom-hud"
            className="absolute bottom-3.5 left-1/2 z-20 flex max-w-[calc(100%-1.5rem)] -translate-x-1/2 flex-wrap items-center justify-center gap-1 rounded-full border border-border/70 bg-background/85 px-2.5 py-1 text-xs shadow-lg backdrop-blur-md print:hidden"
          >
            {hasGallery && totalCount > 1 && (
              <>
                <span
                  className="px-1.5 text-[11px] font-medium tabular-nums text-muted-foreground"
                  data-testid="lightbox-index-pill"
                >
                  {activeIndex + 1} / {totalCount}
                </span>
                <span className="h-3.5 w-px bg-border/80" aria-hidden="true" />
              </>
            )}

            <div className="inline-flex rounded-full bg-muted/70 p-0.5 text-[11px]">
              {(['neutral', 'checker', 'dark'] as const).map((mode) => (
                <button
                  key={mode}
                  type="button"
                  onClick={() => setBackdrop(mode)}
                  className={cn(
                    'rounded-full px-2 py-0.5 transition-colors',
                    backdrop === mode
                      ? 'bg-background font-medium text-foreground shadow-xs'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  {mode === 'neutral'
                    ? t('viewer.backdropLight')
                    : mode === 'checker'
                      ? t('viewer.backdropGrid')
                      : t('viewer.backdropDark')}
                </button>
              ))}
            </div>

            <span className="h-3.5 w-px bg-border/80" aria-hidden="true" />

            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7 rounded-full"
              onClick={() => zoomOut(0.25, 160)}
              title={t('viewer.zoomOut')}
              aria-label={t('viewer.zoomOut')}
            >
              <ZoomOut className="size-3.5" />
            </Button>

            <button
              type="button"
              onClick={() => {
                resetTransform()
                setRotation(0)
                setScale(1)
              }}
              title={t('viewer.resetZoom')}
              aria-label={t('viewer.resetZoom')}
              className="min-w-[46px] rounded-full px-1.5 py-1 text-center text-[11px] font-medium tabular-nums text-foreground transition-colors hover:bg-muted"
            >
              {Math.round(scale * 100)}%
            </button>

            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7 rounded-full"
              onClick={() => zoomIn(0.25, 160)}
              title={t('viewer.zoomIn')}
              aria-label={t('viewer.zoomIn')}
            >
              <ZoomIn className="size-3.5" />
            </Button>

            <span className="h-3.5 w-px bg-border/80" aria-hidden="true" />

            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7 rounded-full"
              onClick={() => setRotation((r) => (r + 90) % 360)}
              title={t('viewer.rotate')}
              aria-label={t('viewer.rotate')}
            >
              <RotateCw className="size-3.5" />
            </Button>

            {allowFullscreen && onOpenFullscreen && (
              <Button
                size="icon-sm"
                variant="ghost"
                className="size-7 rounded-full"
                onClick={onOpenFullscreen}
                title={t('viewer.fullscreen')}
                aria-label={t('viewer.fullscreen')}
              >
                <Maximize2 className="size-3.5" />
              </Button>
            )}
          </div>
        </div>
      )}
    </TransformWrapper>
  )
}

export function ImageZoomViewer({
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
}: ImageZoomViewerProps) {
  const [fullscreenOpen, setFullscreenOpen] = useState(false)

  const items = useMemo<ImageGalleryItem[]>(() => {
    if (gallery && gallery.length > 0) return gallery
    return [{ src, alt, sizeBytes, renewSource }]
  }, [gallery, src, alt, sizeBytes, renewSource])

  const clampedInitial = Math.max(0, Math.min(items.length - 1, initialIndex))
  const [activeIndex, setActiveIndex] = useState(clampedInitial)

  useEffect(() => {
    setActiveIndex(Math.max(0, Math.min(items.length - 1, initialIndex)))
  }, [initialIndex, items.length, src])

  const hasGallery = items.length > 1
  const currentItem = items[activeIndex] ?? items[0]!

  useEffect(() => {
    onActiveItemChange?.(currentItem, activeIndex)
  }, [currentItem, activeIndex, onActiveItemChange])

  const handlePrev = useCallback(
    () => setActiveIndex((idx) => (idx - 1 + items.length) % items.length),
    [items.length],
  )
  const handleNext = useCallback(
    () => setActiveIndex((idx) => (idx + 1) % items.length),
    [items.length],
  )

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

  const lightboxSlides = useMemo<MediaLightboxStandaloneSlide[]>(
    () =>
      items.map((item) => ({
        src: item.src,
        alt: item.alt,
        title: item.alt,
        canDownload: Boolean(onDownload),
      })),
    [items, onDownload],
  )

  const stageKey = `${activeIndex}:${currentItem.src}:${currentItem.alt ?? ''}`

  return (
    <div className={className} data-testid="image-zoom-viewer">
      <ImageStageSurface
        key={stageKey}
        src={currentItem.src}
        alt={currentItem.alt}
        allowFullscreen={allowFullscreen}
        renewSource={currentItem.renewSource}
        hasGallery={hasGallery}
        activeIndex={activeIndex}
        totalCount={items.length}
        onPrev={handlePrev}
        onNext={handleNext}
        onDimensionsChange={onDimensionsChange}
        onOpenFullscreen={() => setFullscreenOpen(true)}
      />

      {allowFullscreen && (
        <MediaLightboxOverlay
          open={fullscreenOpen}
          onClose={() => setFullscreenOpen(false)}
          slides={lightboxSlides}
          initialIndex={activeIndex}
          onIndexChange={setActiveIndex}
        />
      )}
    </div>
  )
}
