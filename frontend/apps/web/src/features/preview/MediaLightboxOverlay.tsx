'use client'

import React, { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import {
  AlertTriangle,
  ExternalLink,
  FileAudio,
  Film,
  Loader2,
  RefreshCw,
  RotateCw,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import Lightbox, {
  type RenderSlideProps,
  type RenderThumbnailProps,
  type Slide,
} from 'yet-another-react-lightbox'
import Counter from 'yet-another-react-lightbox/plugins/counter'
import Download from 'yet-another-react-lightbox/plugins/download'
import Fullscreen from 'yet-another-react-lightbox/plugins/fullscreen'
import Thumbnails from 'yet-another-react-lightbox/plugins/thumbnails'
import Zoom from 'yet-another-react-lightbox/plugins/zoom'
import 'yet-another-react-lightbox/styles.css'
import 'yet-another-react-lightbox/plugins/counter.css'
import 'yet-another-react-lightbox/plugins/thumbnails.css'
import { Button } from '@/components/ui/button'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { isAudioFile, isVideoFile } from './fileCapabilities'
import { createNodeDownloadSession, createNodePreviewSession } from './previewApi'
import { usePreviewSiteConfig } from './usePreviewConfig'
import { useWatermarkProtection, WatermarkShield } from './WatermarkShield'
import './i18n'

export interface MediaLightboxNodeItem {
  nodeId: string
  spaceId: string
  name: string
  mimeType?: string
  sizeBytes?: number
  canDownload?: boolean
}

export interface MediaLightboxStandaloneSlide {
  src: string
  alt?: string
  title?: string
  canDownload?: boolean
  mimeType?: string
}

export interface MediaLightboxOverlayProps {
  open: boolean
  onClose: () => void
  initialIndex?: number
  nodes?: MediaLightboxNodeItem[]
  slides?: MediaLightboxStandaloneSlide[]
  onIndexChange?: (index: number) => void
}

interface ResolvedNodeSession {
  streamUrl: string
  mimeType: string
  previewKind?: string
  canDownload: boolean
  watermarkEnabled: boolean
  watermarkText?: string
}

interface CachedNodeSession {
  session: ResolvedNodeSession
  expiresAtMs: number
}

const NODE_SESSION_CACHE = new Map<string, CachedNodeSession>()

function getNodeCacheKey(spaceId: string, nodeId: string): string {
  return `${spaceId}:${nodeId}`
}

function readCachedSession(key: string): ResolvedNodeSession | null {
  const entry = NODE_SESSION_CACHE.get(key)
  if (!entry) return null
  if (Date.now() >= entry.expiresAtMs) {
    NODE_SESSION_CACHE.delete(key)
    return null
  }
  return entry.session
}

function writeCachedSession(key: string, session: ResolvedNodeSession, expiresAt?: string): void {
  const parsed = expiresAt ? Date.parse(expiresAt) : Number.NaN
  const expiresAtMs = Number.isFinite(parsed)
    ? Math.max(Date.now() + 10_000, parsed - 15_000)
    : Date.now() + 4 * 60_000
  NODE_SESSION_CACHE.set(key, { session, expiresAtMs })
}

type MediaKind = 'image' | 'video' | 'audio'

interface KanriLightboxSlide extends Slide {
  kanriKey: string
  mediaKind: MediaKind
  title?: string
  node?: MediaLightboxNodeItem
  canDownload: boolean
  watermarkEnabled: boolean
  watermarkText?: string
  isLoading?: boolean
  error?: string
}

function detectMediaKind(name: string, mimeType?: string, previewKind?: string): MediaKind {
  if (isVideoFile(name, mimeType, previewKind)) return 'video'
  if (isAudioFile(name, mimeType, previewKind)) return 'audio'
  return 'image'
}

export function MediaLightboxOverlay({
  open,
  onClose,
  initialIndex = 0,
  nodes,
  slides: standaloneSlides,
  onIndexChange,
}: MediaLightboxOverlayProps) {
  const { t, i18n } = useTranslation('kanri')
  const isZh = i18n.language.toLowerCase().startsWith('zh')
  const navigate = useNavigate()
  const previewCfg = usePreviewSiteConfig()
  const inheritedWatermark = useWatermarkProtection()

  const isNodeMode = Boolean(nodes && nodes.length > 0)
  const totalCount = isNodeMode ? (nodes?.length ?? 0) : (standaloneSlides?.length ?? 0)
  const clampedInitial = totalCount > 0 ? Math.max(0, Math.min(totalCount - 1, initialIndex)) : 0

  const [activeIndex, setActiveIndex] = useState(clampedInitial)
  const [rotation, setRotation] = useState(0)
  const [resolvedMap, setResolvedMap] = useState<Record<string, ResolvedNodeSession>>({})
  const [loadingMap, setLoadingMap] = useState<Record<string, boolean>>({})
  const [errorMap, setErrorMap] = useState<Record<string, string>>({})
  const [retryNonce, setRetryNonce] = useState(0)

  useEffect(() => {
    if (open) {
      setActiveIndex(clampedInitial)
      setRotation(0)
    }
  }, [open, clampedInitial])

  const resolveNode = useCallback(
    async (node: MediaLightboxNodeItem, signal: AbortSignal, force = false) => {
      const key = getNodeCacheKey(node.spaceId, node.nodeId)
      if (!force) {
        const cached = readCachedSession(key)
        if (cached) {
          setResolvedMap((prev) => (prev[key] ? prev : { ...prev, [key]: cached }))
          return
        }
      }

      setLoadingMap((prev) => ({ ...prev, [key]: true }))
      setErrorMap((prev) => {
        if (!prev[key]) return prev
        const next = { ...prev }
        delete next[key]
        return next
      })

      try {
        const payload = await createNodePreviewSession(node.spaceId, node.nodeId, {
          purpose: 'view',
          signal,
        })
        if (signal.aborted) return
        const resolved: ResolvedNodeSession = {
          streamUrl: payload.streamUrl ? resolveApiUrl(payload.streamUrl) : '',
          mimeType: payload.mimeType || node.mimeType || 'application/octet-stream',
          previewKind: payload.previewKind,
          canDownload:
            node.canDownload !== undefined
              ? node.canDownload && Boolean(payload.canDownload)
              : Boolean(payload.canDownload),
          watermarkEnabled: Boolean(payload.watermarkEnabled),
          watermarkText: payload.watermarkText,
        }
        writeCachedSession(key, resolved, payload.expiresAt)
        setResolvedMap((prev) => ({ ...prev, [key]: resolved }))
      } catch (err) {
        if (signal.aborted) return
        const msg = mapApiError(err, t('viewer.streamDenied')).message
        setErrorMap((prev) => ({ ...prev, [key]: msg }))
      } finally {
        if (!signal.aborted) {
          setLoadingMap((prev) => {
            if (!prev[key]) return prev
            const next = { ...prev }
            delete next[key]
            return next
          })
        }
      }
    },
    [t],
  )

  useEffect(() => {
    if (!open || !isNodeMode || !nodes || nodes.length === 0) return
    const ctrl = new AbortController()
    const indicesToResolve = new Set<number>([activeIndex])
    if (nodes.length > 1) {
      indicesToResolve.add((activeIndex - 1 + nodes.length) % nodes.length)
      indicesToResolve.add((activeIndex + 1) % nodes.length)
    }

    for (const idx of indicesToResolve) {
      const node = nodes[idx]
      if (!node) continue
      const key = getNodeCacheKey(node.spaceId, node.nodeId)
      if (!resolvedMap[key] && !errorMap[key]) {
        void resolveNode(node, ctrl.signal)
      }
    }

    return () => {
      ctrl.abort()
    }
  }, [open, isNodeMode, nodes, activeIndex, resolvedMap, errorMap, resolveNode, retryNonce])

  const computedSlides = useMemo<KanriLightboxSlide[]>(() => {
    if (isNodeMode && nodes) {
      return nodes.map((node) => {
        const key = getNodeCacheKey(node.spaceId, node.nodeId)
        const cached = resolvedMap[key] ?? readCachedSession(key) ?? undefined
        const mediaKind = detectMediaKind(
          node.name,
          cached?.mimeType || node.mimeType,
          cached?.previewKind,
        )
        const canDownload = cached?.canDownload ?? Boolean(node.canDownload)
        return {
          kanriKey: key,
          src: cached?.streamUrl ?? '',
          alt: node.name,
          title: node.name,
          mediaKind,
          node,
          canDownload,
          watermarkEnabled: cached?.watermarkEnabled ?? inheritedWatermark.active,
          watermarkText: cached?.watermarkText ?? inheritedWatermark.watermarkText,
          isLoading: Boolean(loadingMap[key]) || (!cached && !errorMap[key]),
          error: errorMap[key],
          download: canDownload && cached?.streamUrl ? { url: cached.streamUrl, filename: node.name } : false,
        }
      })
    }

    return (standaloneSlides ?? []).map((item, idx) => {
      const canDownload = item.canDownload ?? !inheritedWatermark.preventCopyDownload
      const mediaKind = detectMediaKind(item.title || item.alt || item.src, item.mimeType)
      return {
        kanriKey: `standalone:${idx}:${item.src}`,
        src: item.src,
        alt: item.alt || item.title || '',
        title: item.title || item.alt || '',
        mediaKind,
        canDownload,
        watermarkEnabled: inheritedWatermark.active,
        watermarkText: inheritedWatermark.watermarkText,
        download: canDownload && item.src ? { url: item.src, filename: item.title || item.alt || 'image' } : false,
      }
    })
  }, [
    isNodeMode,
    nodes,
    resolvedMap,
    loadingMap,
    errorMap,
    standaloneSlides,
    inheritedWatermark.active,
    inheritedWatermark.watermarkText,
    inheritedWatermark.preventCopyDownload,
  ])

  const activeSlide = computedSlides[activeIndex]

  const handleRetryNode = useCallback(
    (node: MediaLightboxNodeItem) => {
      const key = getNodeCacheKey(node.spaceId, node.nodeId)
      NODE_SESSION_CACHE.delete(key)
      setErrorMap((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
      setResolvedMap((prev) => {
        const next = { ...prev }
        delete next[key]
        return next
      })
      setRetryNonce((n) => n + 1)
    },
    [],
  )

  const handleDownloadSlide = useCallback(
    async ({ slide, saveAs }: { slide: Slide; saveAs: (source: string | Blob, name?: string) => void }) => {
      const ks = slide as KanriLightboxSlide
      if (!ks.canDownload) return
      if (ks.node) {
        try {
          const dl = await createNodeDownloadSession(ks.node.spaceId, ks.node.nodeId)
          if (dl.downloadUrl) {
            window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
          }
        } catch (err) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
        return
      }
      if (ks.src) {
        saveAs(ks.src, ks.title || ks.alt || 'download')
      }
    },
    [t],
  )

  const handleOpenDetails = useCallback(() => {
    const node = activeSlide?.node
    if (!node) return
    onClose()
    void navigate({
      to: '/s/$spaceId/$nodeId',
      params: { spaceId: node.spaceId, nodeId: node.nodeId },
    })
  }, [activeSlide, navigate, onClose])

  if (!open || computedSlides.length === 0) {
    return null
  }

  const openDetailsLabel = isZh ? '打开详情页' : 'Open details'

  const toolbarButtons: React.ReactNode[] = []
  if (!activeSlide || activeSlide.mediaKind === 'image') {
    toolbarButtons.push(
      <button
        key="kanri-rotate"
        type="button"
        className="yarl__button"
        title={t('viewer.rotate')}
        aria-label={t('viewer.rotate')}
        onClick={() => setRotation((r) => (r + 90) % 360)}
        data-testid="lightbox-rotate-btn"
      >
        <RotateCw className="size-5" />
      </button>,
    )
  }

  if (activeSlide?.node) {
    toolbarButtons.push(
      <button
        key="kanri-open-details"
        type="button"
        className="yarl__button inline-flex items-center gap-1.5 rounded-md px-2.5 text-xs font-medium text-white/90 hover:text-white"
        title={openDetailsLabel}
        aria-label={openDetailsLabel}
        onClick={handleOpenDetails}
        data-testid="lightbox-open-details-btn"
      >
        <ExternalLink className="size-4" />
        <span className="hidden sm:inline">{openDetailsLabel}</span>
      </button>,
    )
  }

  return (
    <Lightbox
      open={open}
      close={onClose}
      index={activeIndex}
      slides={computedSlides}
      plugins={[Zoom, Thumbnails, Fullscreen, Counter, Download]}
      zoom={{
        maxZoomPixelRatio: 5,
        scrollToZoom: false,
        doubleClickDelay: 250,
        doubleClickMaxStops: 1,
        wheelZoomDistanceFactor: 120,
        pinchZoomDistanceFactor: 120,
      }}
      carousel={{ preload: 2, finite: false }}
      thumbnails={{
        position: 'bottom',
        border: 0,
        vignette: true,
        showToggle: computedSlides.length > 1,
      }}
      counter={{
        container: { style: { top: 'unset', bottom: 0 } },
      }}
      download={{
        download: ({ slide, saveAs }) => {
          void handleDownloadSlide({ slide, saveAs })
        },
      }}
      toolbar={{
        buttons: [...toolbarButtons, 'download', 'fullscreen', 'close'],
      }}
      on={{
        view: ({ index }) => {
          setActiveIndex(index)
          setRotation(0)
          onIndexChange?.(index)
        },
      }}
      render={{
        slide: ({ slide, rect }: RenderSlideProps) => {
          const ks = slide as KanriLightboxSlide
          const isActive = activeSlide?.kanriKey === ks.kanriKey
          const slideRotation = isActive ? rotation : 0

          return (
            <WatermarkShield
              enabled={ks.watermarkEnabled}
              text={ks.watermarkText}
              opacity={previewCfg.watermarkOpacity}
              rotation={previewCfg.watermarkRotation}
              fontSize={previewCfg.watermarkFontSize}
              preventCopyDownload={!ks.canDownload}
              compact
              className="flex h-full w-full items-center justify-center"
            >
              {ks.isLoading ? (
                <div className="flex flex-col items-center justify-center gap-2 text-white/80">
                  <Loader2 className="size-7 animate-spin" />
                  <span className="text-xs">{ks.title || t('common.loading')}</span>
                </div>
              ) : ks.error ? (
                <div className="flex flex-col items-center justify-center gap-3 rounded-xl bg-black/60 px-6 py-8 text-center text-white">
                  <AlertTriangle className="size-8 text-amber-400" />
                  <p className="max-w-sm text-sm text-white/85">{ks.error}</p>
                  {ks.node && (
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => handleRetryNode(ks.node!)}
                    >
                      <RefreshCw className="size-3.5" />
                      <span>{t('previewExt.retryLoad')}</span>
                    </Button>
                  )}
                </div>
              ) : ks.mediaKind === 'video' ? (
                <video
                  key={ks.src}
                  src={ks.src}
                  controls
                  autoPlay={isActive}
                  playsInline
                  crossOrigin={ks.src.startsWith('/api/') ? 'use-credentials' : undefined}
                  controlsList={!ks.canDownload ? 'nodownload' : undefined}
                  className="max-h-[82vh] max-w-[90vw] rounded-lg bg-black shadow-2xl"
                />
              ) : ks.mediaKind === 'audio' ? (
                <div className="flex w-[min(90vw,440px)] flex-col items-center gap-4 rounded-2xl border border-white/15 bg-zinc-900/95 p-6 text-white shadow-2xl">
                  <div className="flex size-16 items-center justify-center rounded-2xl bg-white/10">
                    <FileAudio className="size-8 text-white/90" />
                  </div>
                  <p className="max-w-full truncate text-sm font-medium">{ks.title}</p>
                  <audio
                    key={ks.src}
                    src={ks.src}
                    controls
                    autoPlay={isActive}
                    crossOrigin={ks.src.startsWith('/api/') ? 'use-credentials' : undefined}
                    controlsList={!ks.canDownload ? 'nodownload' : undefined}
                    className="w-full"
                  />
                </div>
              ) : (
                <img
                  src={ks.src}
                  alt={ks.alt || ks.title || ''}
                  draggable={false}
                  crossOrigin={ks.src.startsWith('/api/') ? 'use-credentials' : undefined}
                  style={{
                    transform: slideRotation ? `rotate(${slideRotation}deg)` : undefined,
                    maxHeight: rect.height ? `${rect.height}px` : '85vh',
                    maxWidth: rect.width ? `${rect.width}px` : '90vw',
                  }}
                  className="select-none object-contain transition-transform duration-150"
                />
              )}
            </WatermarkShield>
          )
        },
        thumbnail: ({ slide }: RenderThumbnailProps) => {
          const ks = slide as KanriLightboxSlide
          if (ks.mediaKind === 'video') {
            return (
              <div className="flex h-full w-full items-center justify-center bg-zinc-900 text-white/80">
                <Film className="size-5" />
              </div>
            )
          }
          if (ks.mediaKind === 'audio') {
            return (
              <div className="flex h-full w-full items-center justify-center bg-zinc-900 text-white/80">
                <FileAudio className="size-5" />
              </div>
            )
          }
          if (!ks.src) {
            return (
              <div className="flex h-full w-full items-center justify-center bg-zinc-900 text-white/60">
                <Loader2 className="size-4 animate-spin" />
              </div>
            )
          }
          return (
            <img
              src={ks.src}
              alt={ks.alt || ''}
              crossOrigin={ks.src.startsWith('/api/') ? 'use-credentials' : undefined}
              className="h-full w-full object-cover"
            />
          )
        },
      }}
    />
  )
}
