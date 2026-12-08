import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { WatermarkShield } from '@/components/WatermarkShield'
import { Maximize2, RotateCcw, RotateCw, ZoomIn, ZoomOut } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TransformComponent, TransformWrapper } from 'react-zoom-pan-pinch'

interface ImageLightboxProps {
  src: string
  alt?: string
  allowFullscreen?: boolean
  className?: string
}

function LightboxStage({
  src,
  alt,
  allowFullscreen,
  onOpenFullscreen,
}: {
  src: string
  alt?: string
  allowFullscreen?: boolean
  onOpenFullscreen?: () => void
}) {
  const { t } = useTranslation('kanri')
  const [rotation, setRotation] = useState(0)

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
            <span className="truncate font-medium text-muted-foreground max-w-[45%]">
              {alt || ''}
            </span>
            <div className="flex items-center gap-1">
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

          <div className="flex min-h-[320px] max-h-[72vh] items-center justify-center overflow-hidden bg-muted/30 p-4">
            <TransformComponent
              wrapperClass="!w-full !h-full flex items-center justify-center"
              contentClass="flex items-center justify-center"
            >
              <img
                src={src}
                alt={alt || ''}
                draggable={false}
                style={{ transform: `rotate(${rotation}deg)` }}
                className="max-h-[66vh] max-w-full rounded object-contain transition-transform duration-150"
              />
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
  allowFullscreen = true,
  className,
}: ImageLightboxProps) {
  const [fullscreenOpen, setFullscreenOpen] = useState(false)
  const protection = useWatermarkProtection()

  return (
    <div className={className} data-testid="image-lightbox">
      <LightboxStage
        src={src}
        alt={alt}
        allowFullscreen={allowFullscreen}
        onOpenFullscreen={() => setFullscreenOpen(true)}
      />

      {allowFullscreen && fullscreenOpen && (
        <Dialog open={fullscreenOpen} onOpenChange={setFullscreenOpen}>
          <DialogContent className="max-w-[95vw] w-[95vw] p-4">
            <DialogTitle className="sr-only">{alt || 'Image'}</DialogTitle>
            <WatermarkShield
              enabled={protection.active}
              disableDownload={protection.disableDownload}
              watermarkText={protection.watermarkText}
              compact
            >
              <LightboxStage src={src} alt={alt} allowFullscreen={false} />
            </WatermarkShield>
          </DialogContent>
        </Dialog>
      )}
    </div>
  )
}
