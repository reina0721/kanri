import { Button } from '@/components/ui/button'
import type { OfficeEditFallbackReason } from '@/lib/api/officeEdit'
import { ArrowLeft, Loader2, Lock } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface DocsAPIInstance {
  destroyEditor?: () => void
}

interface DocsAPIGlobal {
  DocEditor: new (placeholderId: string, config: Record<string, unknown>) => DocsAPIInstance
}

declare global {
  interface Window {
    DocsAPI?: DocsAPIGlobal
  }
}

const SCRIPT_LOAD_TIMEOUT_MS = 10_000
const loadedScripts = new Map<string, Promise<void>>()

function loadExternalEditorScript(scriptUrl: string): Promise<void> {
  if (typeof window !== 'undefined' && window.DocsAPI?.DocEditor) {
    return Promise.resolve()
  }
  const existing = loadedScripts.get(scriptUrl)
  if (existing) return existing

  const promise = new Promise<void>((resolve, reject) => {
    const script = document.createElement('script')
    script.src = scriptUrl
    script.async = true

    const timer = window.setTimeout(() => {
      cleanup()
      loadedScripts.delete(scriptUrl)
      script.remove()
      reject(new Error('External Office editor SDK load timed out'))
    }, SCRIPT_LOAD_TIMEOUT_MS)

    const cleanup = () => {
      window.clearTimeout(timer)
      script.onload = null
      script.onerror = null
    }

    script.onload = () => {
      cleanup()
      if (window.DocsAPI?.DocEditor) {
        resolve()
      } else {
        loadedScripts.delete(scriptUrl)
        reject(new Error('External Office editor SDK did not expose DocsAPI'))
      }
    }

    script.onerror = () => {
      cleanup()
      loadedScripts.delete(scriptUrl)
      script.remove()
      reject(new Error('Failed to load external Office editor SDK'))
    }

    document.head.appendChild(script)
  })

  loadedScripts.set(scriptUrl, promise)
  return promise
}

export interface ExternalOfficeEditorFrameProps {
  filename: string
  providerId: string
  scriptUrl: string
  editorConfig: Record<string, unknown>
  lockAcquired?: boolean
  lockKind?: string
  onExit: () => void
  onFallbackToReadOnly: (reason: OfficeEditFallbackReason, detail?: string) => void
}

export function ExternalOfficeEditorFrame({
  filename,
  providerId,
  scriptUrl,
  editorConfig,
  lockAcquired,
  lockKind,
  onExit,
  onFallbackToReadOnly,
}: ExternalOfficeEditorFrameProps) {
  const { t } = useTranslation('kanri')
  const rawId = useId()
  const placeholderId = `kanri-office-editor-${rawId.replace(/[^a-zA-Z0-9_-]/g, '')}`
  const instanceRef = useRef<DocsAPIInstance | null>(null)
  const fallbackRef = useRef(onFallbackToReadOnly)
  const exitRef = useRef(onExit)
  const [ready, setReady] = useState(false)

  useEffect(() => {
    fallbackRef.current = onFallbackToReadOnly
    exitRef.current = onExit
  }, [onFallbackToReadOnly, onExit])

  useEffect(() => {
    let cancelled = false
    setReady(false)

    void loadExternalEditorScript(scriptUrl)
      .then(() => {
        if (cancelled) return
        const DocsAPI = window.DocsAPI
        if (!DocsAPI?.DocEditor) {
          fallbackRef.current('script_load_failed', 'DocsAPI unavailable')
          return
        }

        const existingEvents =
          editorConfig.events && typeof editorConfig.events === 'object'
            ? (editorConfig.events as Record<string, unknown>)
            : {}

        const mergedConfig: Record<string, unknown> = {
          ...editorConfig,
          events: {
            ...existingEvents,
            onDocumentReady: () => {
              if (!cancelled) setReady(true)
            },
            onRequestClose: () => {
              if (!cancelled) exitRef.current()
            },
            onError: (evt?: { data?: { errorDescription?: string } }) => {
              if (!cancelled) {
                fallbackRef.current(
                  'editor_runtime_error',
                  evt?.data?.errorDescription || 'External editor reported an error',
                )
              }
            },
          },
        }

        const editor = new DocsAPI.DocEditor(placeholderId, mergedConfig)
        instanceRef.current = editor
        // Some mocked/embedded builds mount synchronously without firing onDocumentReady
        if (!cancelled) {
          setReady(true)
        }
      })
      .catch((err) => {
        if (!cancelled) {
          fallbackRef.current(
            'script_load_failed',
            err instanceof Error ? err.message : 'External editor unavailable',
          )
        }
      })

    return () => {
      cancelled = true
      try {
        instanceRef.current?.destroyEditor?.()
      } catch {
        // Ignore teardown errors from third-party iframe SDK
      }
      instanceRef.current = null
    }
  }, [scriptUrl, editorConfig, placeholderId])

  return (
    <div
      className="flex flex-col overflow-hidden rounded-xl border border-border/70 bg-card"
      data-testid="external-office-editor-frame"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/35 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-7 gap-1.5 px-2.5 text-xs"
            onClick={onExit}
            data-testid="office-editor-exit-btn"
          >
            <ArrowLeft className="size-3.5" />
            <span>{t('viewer.exitEdit')}</span>
          </Button>
          <span className="font-medium text-foreground">{filename}</span>
          <span className="rounded-full border bg-background px-2 py-0.5 text-[11px] text-muted-foreground">
            {providerId}
          </span>
          {lockAcquired && (
            <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-800 dark:text-emerald-200">
              <Lock className="size-3" />
              <span>
                {lockKind === 'advisory'
                  ? t('viewer.officeEditAdvisoryLockBadge')
                  : t('viewer.officeEditExclusiveLockBadge')}
              </span>
            </span>
          )}
        </div>
        <span className="text-[11px] text-muted-foreground">
          {t('viewer.officeEditAutosaveHint')}
        </span>
      </div>

      <div className="relative h-[78vh] min-h-[560px] w-full bg-background">
        {!ready && (
          <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 bg-background/80 text-xs text-muted-foreground">
            <Loader2 className="size-6 animate-spin text-primary" />
            <span>{t('viewer.officeEditConnecting')}</span>
          </div>
        )}
        <div id={placeholderId} className="h-full w-full" />
      </div>
    </div>
  )
}
