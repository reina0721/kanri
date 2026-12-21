import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { isKanriApiUrl, versionAssetSrc } from '@/lib/assetSrc'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { useDialogsStore } from '@/stores/dialogs'
import { useMemo } from 'react'

type MarkdownImageProps = React.ImgHTMLAttributes<HTMLImageElement> & {
  resolveAssetUrl?: (src: string) => string
}


function shouldOpenPreview(e: React.MouseEvent<HTMLImageElement>) {
  if (e.button !== 0) return false
  if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return false
  return true
}

function shouldOpenInNewTab(e: React.MouseEvent<HTMLImageElement>) {
  return e.button === 0 && (e.metaKey || e.ctrlKey)
}

export function MarkdownImage({
  src = '',
  style,
  alt,
  width,
  resolveAssetUrl,
  ...rest
}: MarkdownImageProps) {
  const openDialog = useDialogsStore((s) => s.openDialog)
  const protection = useWatermarkProtection()
  const resolvedSrc = resolveAssetUrl?.(src) ?? src
  const versionedSrc = useMemo(
    () => (resolvedSrc ? versionAssetSrc(resolvedSrc) : ''),
    [resolvedSrc],
  )

  const imgEl = (
    <img
      src={versionedSrc || undefined}
      alt={alt}
      crossOrigin={isKanriApiUrl(versionedSrc) ? 'use-credentials' : undefined}
      data-lightbox-src={versionedSrc || undefined}
      data-lightbox-alt={alt || ''}
      className={`rounded-lg border border-border/50 transition-opacity ${rest.className ?? ''}`.trim()}
      style={{
        display: 'inline-block',
        marginTop: 0,
        marginBottom: 0,
        ...style,
        cursor: 'zoom-in',
        ...(width
          ? {
              width,
              height: 'auto',
            }
          : {}),
      }}
      draggable={false}
      {...rest}
      onClick={(e) => {
        rest.onClick?.(e)

        if (e.currentTarget.closest('a')) {
          return
        }

        if (!versionedSrc) return

        if (shouldOpenInNewTab(e)) {
          if (protection.disableDownload) {
            e.preventDefault()
            return
          }
          window.open(versionedSrc, '_blank', 'noopener,noreferrer')
          return
        }

        if (!shouldOpenPreview(e)) {
          return
        }

        e.preventDefault()
        const root = e.currentTarget.closest('[data-markdown-gallery-root]')
        let gallery: Array<{ src: string; alt?: string }> | undefined
        let initialIndex = 0
        if (root) {
          const imgs = Array.from(root.querySelectorAll<HTMLImageElement>('img[data-lightbox-src]'))
          const collected = imgs
            .map((img) => ({
              src: img.dataset.lightboxSrc || img.currentSrc || img.src,
              alt: img.dataset.lightboxAlt || img.alt || undefined,
            }))
            .filter((item) => Boolean(item.src))
          if (collected.length > 1) {
            gallery = collected
            const clickedIdx = imgs.indexOf(e.currentTarget)
            initialIndex = clickedIdx >= 0 ? clickedIdx : 0
          }
        }
        openDialog(DIALOG_IMAGE_PREVIEW, {
          src: versionedSrc,
          alt,
          gallery,
          initialIndex,
          protected: protection.active,
          disableDownload: protection.disableDownload,
          watermarkText: protection.watermarkText,
        })
      }}
    />
  )

  if (rest.title) {
    return (
      <figure className="my-5 flex flex-col items-center gap-2">
        {imgEl}
        <figcaption className="text-center text-xs text-muted-foreground">
          {rest.title}
        </figcaption>
      </figure>
    )
  }

  return imgEl
}
