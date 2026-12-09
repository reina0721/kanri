import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { versionAssetSrc } from '@/lib/assetSrc'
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

  return (
    <img
      src={versionedSrc || undefined}
      alt={alt}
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
        openDialog(DIALOG_IMAGE_PREVIEW, {
          src: versionedSrc,
          alt,
          protected: protection.active,
          disableDownload: protection.disableDownload,
          watermarkText: protection.watermarkText,
        })
      }}
    />
  )
}
