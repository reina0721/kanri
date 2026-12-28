'use client'

import React, { useCallback, useEffect, useRef, useState } from 'react'
import {
  AlertTriangle,
  Download,
  FileAudio,
  FileVideo,
  Gauge,
  PictureInPicture2,
  RotateCcw,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { formatBytes } from '@/lib/utils'
import { diagnoseStreamFailure } from './previewApi'
import type { PreviewSessionPayload } from './types'
import './i18n'

export interface MediaMetadataSnapshot {
  durationSec?: number
  videoWidth?: number
  videoHeight?: number
}

export interface MediaStudioPlayerProps {
  kind: 'audio' | 'video'
  title: string
  mimeType?: string
  sizeBytes?: number
  initialUrl: string
  initialExpiresAt?: string
  canDownload: boolean
  renewSession?: () => Promise<Pick<PreviewSessionPayload, 'streamUrl' | 'expiresAt'>>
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
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
  return `${m}:${String(s).padStart(2, '0')}`
}

export function MediaStudioPlayer({
  kind,
  title,
  mimeType,
  sizeBytes,
  initialUrl,
  initialExpiresAt = '',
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
    if (!renewSession || renewingRef.current) return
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
      setExpiresAt(next.expiresAt || '')
    } catch (err) {
      pendingResumeRef.current = null
      setLoadFailed(true)
      setErrorDetail(mapApiError(err).message)
    } finally {
      renewingRef.current = false
    }
  }, [renewSession])

  // Proactively renew short-lived stream grant 60s before TTL expiry preserving playback position
  useEffect(() => {
    if (!expiresAt || !renewSession) return
    const expMs = Date.parse(expiresAt)
    if (!Number.isFinite(expMs)) return
    const delayMs = expMs - Date.now() - 60_000
    if (delayMs <= 0) return
    const timer = window.setTimeout(() => {
      void performRenewal()
    }, delayMs)
    return () => window.clearTimeout(timer)
  }, [expiresAt, renewSession, performRenewal])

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
    if (renewSession && errorAttemptsRef.current < 2) {
      errorAttemptsRef.current += 1
      void performRenewal()
      return
    }
    setLoadFailed(true)
    probeAbortRef.current?.abort()
    const ctrl = new AbortController()
    probeAbortRef.current = ctrl
    void diagnoseStreamFailure(streamUrl, ctrl.signal).then((detail) => {
      if (!ctrl.signal.aborted && detail) setErrorDetail(detail)
    })
  }

  const handlePictureInPicture = async () => {
    const el = mediaRef.current
    if (!(el instanceof HTMLVideoElement)) return
    try {
      if (document.pictureInPictureElement) {
        await document.exitPictureInPicture()
      } else if (typeof el.requestPictureInPicture === 'function') {
        await el.requestPictureInPicture()
      }
    } catch {
      // ignore unsupported PiP
    }
  }

  const durationText = formatDuration(meta.durationSec)
  const resolutionText =
    meta.videoWidth && meta.videoHeight ? `${meta.videoWidth}×${meta.videoHeight}` : ''

  return (
    <div
      className="flex flex-col overflow-hidden rounded-xl border border-border/70 bg-card"
      data-testid="media-studio-player"
    >
      {/* Top Info & Speed Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3.5 py-2 text-xs">
        <div className="flex min-w-0 items-center gap-2">
          {kind === 'video' ? (
            <FileVideo className="size-4 shrink-0 text-primary" />
          ) : (
            <FileAudio className="size-4 shrink-0 text-primary" />
          )}
          <span className="truncate font-medium text-foreground">{title}</span>
          {durationText && (
            <Badge variant="secondary" className="font-mono text-[10px] tabular-nums">
              {durationText}
            </Badge>
          )}
          {resolutionText && (
            <Badge variant="outline" className="font-mono text-[10px] tabular-nums">
              {resolutionText}
            </Badge>
          )}
          {sizeBytes !== undefined && (
            <span className="hidden font-mono text-[11px] tabular-nums text-muted-foreground sm:inline">
              {formatBytes(sizeBytes)}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          <div className="inline-flex items-center gap-1 rounded-md border bg-background px-1.5 py-0.5">
            <Gauge className="size-3 text-muted-foreground" />
            {SPEED_OPTIONS.map((spd) => (
              <button
                key={spd}
                type="button"
                onClick={() => setPlaybackRate(spd)}
                className={
                  playbackRate === spd
                    ? 'rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] font-semibold text-foreground'
                    : 'rounded px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground hover:text-foreground'
                }
              >
                {spd}x
              </button>
            ))}
          </div>

          {kind === 'video' && canDownload && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7"
              onClick={() => void handlePictureInPicture()}
              title={t('viewer.pictureInPicture')}
              aria-label={t('viewer.pictureInPicture')}
            >
              <PictureInPicture2 className="size-3.5" />
            </Button>
          )}

          {canDownload && onDownload && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="size-7"
              onClick={onDownload}
              title={t('viewer.download')}
              aria-label={t('viewer.download')}
            >
              <Download className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {/* Player Viewport */}
      <div className="flex flex-col items-center justify-center p-4">
        {loadFailed ? (
          <div className="flex flex-col items-center gap-3 py-12 text-center">
            <AlertTriangle className="size-8 text-amber-500/80" />
            <p className="max-w-md text-sm text-muted-foreground">
              {errorDetail
                ? `${t('previewExt.mediaPlayFailed')} (${errorDetail})`
                : mimeType
                  ? t('viewer.unsupportedBrowserCodec', { contentType: mimeType })
                  : t('previewExt.mediaPlayFailed')}
            </p>
            <div className="flex flex-wrap justify-center gap-2">
              {renewSession && (
                <Button size="sm" variant="outline" onClick={() => void performRenewal()}>
                  <RotateCcw className="size-3.5" />
                  <span>{t('previewExt.retryLoad')}</span>
                </Button>
              )}
              {canDownload && onDownload && (
                <Button size="sm" onClick={onDownload}>
                  <Download className="size-4" />
                  <span>{t('viewer.download')}</span>
                </Button>
              )}
            </div>
          </div>
        ) : kind === 'video' ? (
          <video
            ref={(el) => {
              mediaRef.current = el
            }}
            src={streamUrl}
            controls
            controlsList={canDownload ? undefined : 'nodownload'}
            disablePictureInPicture={!canDownload}
            playsInline
            onLoadedMetadata={handleLoadedMetadata}
            onError={handleMediaError}
            className="max-h-[70vh] w-full rounded-lg bg-black"
            data-testid="media-video-element"
          />
        ) : (
          <div className="flex w-full max-w-2xl flex-col items-center gap-4 py-10">
            <div className="flex size-16 items-center justify-center rounded-2xl border bg-muted/40">
              <FileAudio className="size-8 text-primary" />
            </div>
            <audio
              ref={(el) => {
                mediaRef.current = el
              }}
              src={streamUrl}
              controls
              controlsList={canDownload ? undefined : 'nodownload'}
              onLoadedMetadata={handleLoadedMetadata}
              onError={handleMediaError}
              className="w-full"
              data-testid="media-audio-element"
            />
          </div>
        )}
      </div>
    </div>
  )
}
