import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { parseKanriNodeUri } from '@/lib/api/assets'
import { resolveApiUrl } from '@/lib/api/client'
import { createPreviewSession } from '@/lib/api/nodes'
import { versionAssetSrc } from '@/lib/assetSrc'
import { DIALOG_IMAGE_PREVIEW } from '@/lib/registries'
import { useDialogsStore } from '@/stores/dialogs'
import { useEffect, useMemo, useState } from 'react'

type MarkdownImageProps = React.ImgHTMLAttributes<HTMLImageElement> & {
  resolveAssetUrl?: (src: string) => string
}

const nodePreviewCache = new Map<string, { url: string; expiresAt: number }>()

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
  const kanriNodeRef = useMemo(() => parseKanriNodeUri(src), [src])
  const [dynamicUrl, setDynamicUrl] = useState<string>('')

  useEffect(() => {
    if (!kanriNodeRef) {
      setDynamicUrl('')
      return
    }
    const cacheKey = `${kanriNodeRef.spaceId}:${kanriNodeRef.nodeId}`
    const cached = nodePreviewCache.get(cacheKey)
    if (cached && cached.expiresAt > Date.now() + 15_000) {
      setDynamicUrl(cached.url)
      return
    }
    let cancelled = false
    createPreviewSession(kanriNodeRef.spaceId, kanriNodeRef.nodeId)
      .then((res) => {
        if (cancelled) return
        const url = resolveApiUrl(res.streamUrl)
        const exp = res.expiresAt ? Date.parse(res.expiresAt) : Date.now() + 240_000
        nodePreviewCache.set(cacheKey, {
          url,
          expiresAt: Number.isNaN(exp) ? Date.now() + 240_000 : exp,
        })
        setDynamicUrl(url)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [kanriNodeRef])

  const resolvedSrc = useMemo(() => {
    if (kanriNodeRef) return dynamicUrl
    return resolveAssetUrl?.(src) ?? src
  }, [kanriNodeRef, dynamicUrl, resolveAssetUrl, src])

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
