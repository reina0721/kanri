'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { mapApiError } from '@/lib/api/errors'
import type { PreviewArtifactStatus } from './types'

export interface UseOfficeArtifactPollerOptions {
  enabled: boolean
  triggerKey: string
  pollTimeoutSeconds?: number
  getStatus: (signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  triggerRender: (force?: boolean, signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  onArtifactChange?: (artifact: PreviewArtifactStatus | null) => void
}

export function useOfficeArtifactPoller({
  enabled,
  triggerKey,
  pollTimeoutSeconds = 120,
  getStatus,
  triggerRender,
  onArtifactChange,
}: UseOfficeArtifactPollerOptions) {
  const { t } = useTranslation('kanri')
  const [artifact, setArtifact] = useState<PreviewArtifactStatus | null>(null)
  const [renderLoading, setRenderLoading] = useState(false)
  const [timedOut, setTimedOut] = useState(false)
  const [renderError, setRenderError] = useState<string | null>(null)

  const abortRef = useRef<AbortController | null>(null)
  const pollStartedAtRef = useRef<number>(0)
  const autoTriggeredKeyRef = useRef<string | null>(null)

  const startRender = useCallback(
    async (force = false) => {
      if (!enabled) return
      abortRef.current?.abort()
      const ctrl = new AbortController()
      abortRef.current = ctrl
      pollStartedAtRef.current = Date.now()
      setRenderLoading(true)
      setTimedOut(false)
      setRenderError(null)
      try {
        const status = await triggerRender(force, ctrl.signal)
        if (!ctrl.signal.aborted) {
          setArtifact(status)
          onArtifactChange?.(status)
        }
      } catch (err) {
        if (!ctrl.signal.aborted) {
          const mapped = mapApiError(err, t('viewer.officeRenderFailed'))
          setRenderError(mapped.message)
          const derivedCode = mapped.code?.startsWith('renderer.')
            ? mapped.code
            : mapped.code?.includes('format')
              ? 'format_disabled'
              : undefined
          const failed: PreviewArtifactStatus = {
            sourceSha256: '',
            status: 'failed',
            pageCount: 0,
            errorCode: derivedCode,
          }
          setArtifact(failed)
          onArtifactChange?.(failed)
        }
      } finally {
        if (!ctrl.signal.aborted) {
          setRenderLoading(false)
        }
      }
    },
    [enabled, triggerRender, onArtifactChange, t],
  )

  useEffect(() => {
    setArtifact(null)
    setTimedOut(false)
    setRenderError(null)
    autoTriggeredKeyRef.current = null
  }, [triggerKey])

  useEffect(() => {
    if (!enabled) return
    if (artifact && artifact.status !== 'none') return
    if (autoTriggeredKeyRef.current === triggerKey) return
    autoTriggeredKeyRef.current = triggerKey
    void startRender(false)
    return () => {
      abortRef.current?.abort()
    }
  }, [enabled, artifact, triggerKey, startRender])

  useEffect(() => {
    if (
      !enabled ||
      !artifact ||
      (artifact.status !== 'pending' && artifact.status !== 'processing')
    ) {
      return
    }

    const timeoutMs = Math.max(5, pollTimeoutSeconds) * 1000
    const elapsed = Date.now() - (pollStartedAtRef.current || Date.now())
    if (elapsed >= timeoutMs) {
      setTimedOut(true)
      setArtifact((prev) => (prev ? { ...prev, status: 'failed', errorCode: 'timeout' } : prev))
      return
    }

    const ctrl = new AbortController()
    const timer = window.setTimeout(() => {
      const nowElapsed = Date.now() - (pollStartedAtRef.current || Date.now())
      if (nowElapsed >= timeoutMs) {
        setTimedOut(true)
        setArtifact((prev) =>
          prev ? { ...prev, status: 'failed', errorCode: 'timeout' } : prev,
        )
        return
      }
      void getStatus(ctrl.signal)
        .then((nextStatus) => {
          if (!ctrl.signal.aborted) {
            setArtifact(nextStatus)
            onArtifactChange?.(nextStatus)
          }
        })
        .catch((err) => {
          if (!ctrl.signal.aborted) {
            setRenderError(mapApiError(err, t('viewer.officeRenderFailed')).message)
            setArtifact({ sourceSha256: '', status: 'failed', pageCount: 0 })
          }
        })
    }, 2000)

    return () => {
      window.clearTimeout(timer)
      ctrl.abort()
    }
  }, [enabled, artifact, pollTimeoutSeconds, getStatus, onArtifactChange, t])

  return {
    artifact,
    renderLoading,
    timedOut,
    renderError,
    startRender,
  }
}
