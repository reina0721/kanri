import { Button } from '@kanri/design-system/office'
import { resolveApiUrl } from '@/lib/api/client'
import { diagnoseStreamFailure, mapApiError } from '@/lib/api/errors'
import type { PreviewSessionPayload } from '@kanri/contracts-sdk'
import { formatBytes } from '@/lib/config'
import { Download, FileAudio, FileVideo, Gauge, PictureInPicture2, RotateCcw } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

export interface MediaMetadataSnapshot {
  durationSec?: number
  videoWidth?: number
  videoHeight?: number
}

interface MediaStudioPlayerProps {
  kind: 'audio' | 'video'
  title: string
  mimeType?: string
  sizeBytes?: number
  initialUrl: string
  initialExpiresAt: string
  canDownload: boolean
  renewSession: () => Promise<PreviewSessionPayload>
  onDownload?: () => void
  onMetadataLoaded?: (meta: MediaMetadataSnapshot) => void
}

const SPEED_OPTIONS = [0.75, 1, 1.25, 1.5, 2] as const

function formatDuration(sec?: number): string {
  if (!sec || !Number.isFinite(sec) || sec <= 0) return ''
  const total = Math.round(sec)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  if (h > 0) {
    return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
  }
  return `${m}:${String(s).padStart(2, '0')}`
}

export function MediaStudioPlayer({
  kind,
  title,
  mimeType,
  sizeBytes,
  initialUrl,
  initialExpiresAt,
  canDownload,
  renewSession,
  onDownload,
  onMetadataLoaded,
}: MediaStudioPlayerProps) {
  const { t } = useTranslation('kanri')
  const mediaRef = useRef<HTMLAudioElement | HTMLVideoElement | null>(null)
  const pendingResumeRef = useRef<{ time: number; shouldPlay: boolean } | null>(null)
  const renewingRef = useRef(false)
  const errorAttemptsRef = useRef(0)
  const probeAbortRef = useRef<AbortController | null>(null)

  const [streamUrl, setStreamUrl] = useState(initialUrl)
  const [expiresAt, setExpiresAt] = useState(initialExpiresAt)
  const [loadFailed, setLoadFailed] = useState(false)
  const [errorDetail, setErrorDetail] = useState<string | null>(null)
  const [playbackRate, setPlaybackRate] = useState<number>(1)
  const [meta, setMeta] = useState<MediaMetadataSnapshot>({})

  useEffect(() => {
    probeAbortRef.current?.abort()
    setStreamUrl(initialUrl)
    setExpiresAt(initialExpiresAt)
    setLoadFailed(false)
    setErrorDetail(null)
    setMeta({})
    errorAttemptsRef.current = 0
    return () => {
      probeAbortRef.current?.abort()
    }
  }, [initialUrl, initialExpiresAt])

  useEffect(() => {
    if (mediaRef.current) {
      mediaRef.current.playbackRate = playbackRate
    }
  }, [playbackRate])

  const performRenewal = useCallback(async () => {
    if (renewingRef.current) return
    renewingRef.current = true
    try {
      const el = mediaRef.current
      if (el) {
        pendingResumeRef.current = {
          time: Number.isFinite(el.currentTime) ? el.currentTime : 0,
          shouldPlay: !el.paused,
        }
      }
      const next = await renewSession()
      setLoadFailed(false)
      setErrorDetail(null)
      setStreamUrl(resolveApiUrl(next.streamUrl))
      setExpiresAt(next.expiresAt)
    } catch (err) {
      pendingResumeRef.current = null
      setLoadFailed(true)
      setErrorDetail(mapApiError(err).message)
    } finally {
      renewingRef.current = false
    }
  }, [renewSession])

  useEffect(() => {
    const expMs = Date.parse(expiresAt)
    if (!Number.isFinite(expMs)) return
    const delayMs = expMs - Date.now() - 60_000
    if (delayMs <= 0) return
    const timer = window.setTimeout(() => {
      void performRenewal()
    }, delayMs)
    return () => window.clearTimeout(timer)
  }, [expiresAt, performRenewal])

  const handleLoadedMetadata = () => {
    errorAttemptsRef.current = 0
    setLoadFailed(false)
    setErrorDetail(null)
    const el = mediaRef.current
    if (el) {
      el.playbackRate = playbackRate
      const snap: MediaMetadataSnapshot = {
        durationSec: Number.isFinite(el.duration) ? el.duration : undefined,
        videoWidth: el instanceof HTMLVideoElement && el.videoWidth ? el.videoWidth : undefined,
        videoHeight: el instanceof HTMLVideoElement && el.videoHeight ? el.videoHeight : undefined,
      }
      setMeta(snap)
      onMetadataLoaded?.(snap)
    }
    const pending = pendingResumeRef.current
    if (!pending || !el) return
    pendingResumeRef.current = null
    try {
      if (pending.time > 0) el.currentTime = pending.time
      if (pending.shouldPlay) void el.play().catch(() => {})
    } catch {
      // ignore seek errors on unbuffered streams
    }
  }

  const handleMediaError = () => {
    if (errorAttemptsRef.current < 2) {
      errorAttemptsRef.current += 1
      void performRenewal()
      return
    }
    setLoadFailed(true)
    probeAbortRef.current?.abort()
    const ctrl = new AbortController()
    probeAbortRef.current = ctrl
    void diagnoseStreamFailure(streamUrl, ctrl.signal).then((detail) => {
      if (!ctrl.signal.aborted && detail) {
        setErrorDetail(detail)
      }
    })
  }

  const handleManualRetry = () => {
    errorAttemptsRef.current = 0
    setLoadFailed(false)
    setErrorDetail(null)
    void performRenewal()
  }

  const cycleSpeed = () => {
    const idx = SPEED_OPTIONS.indexOf(playbackRate as (typeof SPEED_OPTIONS)[number])
    const next = SPEED_OPTIONS[(idx + 1) % SPEED_OPTIONS.length] ?? 1
    setPlaybackRate(next)
  }

  const togglePiP = async () => {
    const el = mediaRef.current
    if (!(el instanceof HTMLVideoElement)) return
    try {
      if (document.pictureInPictureElement) {
        await document.exitPictureInPicture()
      } else if (document.pictureInPictureEnabled) {
        await el.requestPictureInPicture()
      }
    } catch {
      // browser blocked PiP
    }
  }

  if (loadFailed) {
    return (
      <div
        role="alert"
        className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-muted/20 px-6 py-16 text-center text-sm"
        data-testid={`file-${kind}-error`}
      >
        <p className="font-medium">{t('viewer.previewLoadFailed')}</p>
        {errorDetail && (
          <p className="max-w-md text-xs leading-relaxed text-muted-foreground break-words">
            {errorDetail}
          </p>
        )}
        <div className="flex flex-wrap items-center justify-center gap-2">
          <Button variant="outline" size="sm" onClick={handleManualRetry} className="gap-1.5">
            <RotateCcw className="size-3.5" />
            <span>{t('upload.retry')}</span>
          </Button>
          {canDownload && onDownload && (
            <Button variant="secondary" size="sm" onClick={onDownload} className="gap-1.5">
              <Download className="size-3.5" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  const durationText = formatDuration(meta.durationSec)

  if (kind === 'audio') {
    return (
      <div className="mx-auto max-w-2xl rounded-2xl border border-border/70 bg-gradient-to-b from-muted/40 via-card to-card p-6 sm:p-8 shadow-xs">
        <div className="flex flex-col items-center gap-5 text-center sm:flex-row sm:text-left">
          <div className="flex h-20 w-20 shrink-0 items-center justify-center rounded-2xl bg-gradient-to-br from-pink-500/20 via-primary/15 to-violet-500/20 border border-border/60 text-pink-600 dark:text-pink-400">
            <FileAudio className="size-9" />
          </div>
          <div className="min-w-0 flex-1 space-y-1.5">
            <p className="truncate text-base font-semibold text-foreground" title={title}>
              {title}
            </p>
            <div className="flex flex-wrap items-center justify-center gap-2 text-xs text-muted-foreground sm:justify-start tabular-nums">
              {mimeType && <span className="font-mono">{mimeType}</span>}
              {sizeBytes !== undefined && <span>· {formatBytes(sizeBytes)}</span>}
              {durationText && <span>· {durationText}</span>}
            </div>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={cycleSpeed}
            className="h-8 gap-1 px-2.5 text-xs font-mono tabular-nums shrink-0"
            title={t('viewer.playbackSpeed')}
          >
            <Gauge className="size-3.5" />
            <span>{playbackRate}x</span>
          </Button>
        </div>

        <div className="mt-6">
          <audio
            ref={(el) => {
              mediaRef.current = el
            }}
            controls
            crossOrigin="use-credentials"
            controlsList={canDownload ? undefined : 'nodownload'}
            src={streamUrl}
            onLoadedMetadata={handleLoadedMetadata}
            onError={handleMediaError}
            className="w-full"
            data-testid="file-audio-player"
          />
        </div>
      </div>
    )
  }

  return (
    <div className="overflow-hidden rounded-xl border border-border/70 bg-neutral-950 shadow-sm">
      <div className="flex items-center justify-between gap-2 border-b border-white/10 bg-neutral-900/90 px-4 py-2 text-xs text-neutral-300">
        <div className="flex min-w-0 items-center gap-2">
          <FileVideo className="size-3.5 shrink-0 text-fuchsia-400" />
          <span className="truncate font-medium">{title}</span>
          {meta.videoWidth && meta.videoHeight ? (
            <span className="hidden sm:inline font-mono text-[11px] tabular-nums text-neutral-400">
              {meta.videoWidth} × {meta.videoHeight}
            </span>
          ) : null}
          {durationText && (
            <span className="hidden sm:inline font-mono text-[11px] tabular-nums text-neutral-400">
              · {durationText}
            </span>
          )}
        </div>
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={cycleSpeed}
            className="h-7 gap-1 px-2 text-xs font-mono tabular-nums text-neutral-200 hover:bg-white/10 hover:text-white"
            title={t('viewer.playbackSpeed')}
          >
            <Gauge className="size-3.5" />
            <span>{playbackRate}x</span>
          </Button>
          {typeof document !== 'undefined' && 'pictureInPictureEnabled' in document && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              onClick={() => void togglePiP()}
              className="h-7 w-7 text-neutral-200 hover:bg-white/10 hover:text-white"
              title={t('viewer.pictureInPicture')}
              aria-label={t('viewer.pictureInPicture')}
            >
              <PictureInPicture2 className="size-3.5" />
            </Button>
          )}
        </div>
      </div>
      <div className="flex aspect-video max-h-[78vh] w-full items-center justify-center bg-black">
        <video
          ref={(el) => {
            mediaRef.current = el
          }}
          controls
          crossOrigin="use-credentials"
          controlsList={canDownload ? undefined : 'nodownload'}
          src={streamUrl}
          onLoadedMetadata={handleLoadedMetadata}
          onError={handleMediaError}
          className="h-full w-full object-contain"
          data-testid="file-video-player"
        />
      </div>
    </div>
  )
}
