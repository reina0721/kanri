import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@kanri/design-system/office'
import type { KanriYjsProvider } from '@/features/collab/yjsProvider'
import { BreadcrumbsBar } from '@/features/workspace/BreadcrumbsBar'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { BreadcrumbItem, Space, SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { useSessionStore } from '@/stores/session'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { Excalidraw } from '@excalidraw/excalidraw'
import '@excalidraw/excalidraw/index.css'
import { Loader2, PenTool, Radio, Save } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface BoardSnapshot {
  format: 'kanri.board.v1'
  elements: readonly Record<string, unknown>[]
  appState?: Record<string, unknown>
}

function parseBoardSnapshot(raw: string): BoardSnapshot {
  const trimmed = raw.trim()
  if (!trimmed) return { format: 'kanri.board.v1', elements: [] }
  try {
    const parsed = JSON.parse(trimmed) as Record<string, unknown>
    if (Array.isArray(parsed)) {
      return { format: 'kanri.board.v1', elements: parsed as Record<string, unknown>[] }
    }
    if (parsed && typeof parsed === 'object' && Array.isArray(parsed.elements)) {
      return {
        format: 'kanri.board.v1',
        elements: parsed.elements as Record<string, unknown>[],
        appState:
          parsed.appState && typeof parsed.appState === 'object'
            ? (parsed.appState as Record<string, unknown>)
            : undefined,
      }
    }
  } catch {
    // fallback empty canvas
  }
  return { format: 'kanri.board.v1', elements: [] }
}

interface ExcalidrawBoardViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
  onNodeUpdated?: (node: SpaceNode) => void
}

export function ExcalidrawBoardView({
  space,
  node,
  breadcrumbs,
  onNodeUpdated,
}: ExcalidrawBoardViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const designMode = useDesignModeStore((s) => s.mode)
  const isDark =
    designMode === 'dark' ||
    (designMode === 'system' &&
      typeof document !== 'undefined' &&
      (document.documentElement.dataset.theme === 'dark' || document.documentElement.classList.contains('dark')))
  const excalidrawLang = (() => {
    const l = (i18n.language || 'en').toLowerCase()
    if (l.startsWith('zh-hant') || l.startsWith('zh-tw')) return 'zh-TW'
    if (l.startsWith('zh')) return 'zh-CN'
    if (l.startsWith('ja')) return 'ja-JP'
    if (l.startsWith('ko')) return 'ko-KR'
    return 'en'
  })()
  const canEdit = hasCapability(node.effectiveCapabilities, 'edit')
  const canDownload = hasCapability(node.effectiveCapabilities, 'download')
  const collabEnabled = useSiteConfigStore((s) => s.config.features.collabEnabled)
  const profile = useSessionStore((s) => s.profile)

  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [versionNo, setVersionNo] = useState(node.currentVersionNo)
  const [initialElements, setInitialElements] = useState<readonly Record<string, unknown>[]>([])
  const [collabConnected, setCollabConnected] = useState(false)

  const latestElementsRef = useRef<readonly Record<string, unknown>[]>([])
  const excalidrawApiRef = useRef<{ updateScene?: (scene: Record<string, unknown>) => void } | null>(
    null,
  )
  const collabRef = useRef<KanriYjsProvider | null>(null)
  const applyingRemoteRef = useRef(false)
  const lastBroadcastJsonRef = useRef('')

  useEffect(() => {
    let cancelled = false
    let activeProvider: KanriYjsProvider | null = null

    async function boot() {
      setLoading(true)
      try {
        const res = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId)
        if (cancelled) return
        setVersionNo(res.versionNo)
        const snap = parseBoardSnapshot(res.content ?? '')
        setInitialElements(snap.elements)
        latestElementsRef.current = snap.elements
        lastBroadcastJsonRef.current = JSON.stringify(snap.elements)
      } catch (err) {
        if (!cancelled) {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      } finally {
        if (!cancelled) setLoading(false)
      }

      if (collabEnabled && !cancelled) {
        const { KanriYjsProvider: ProviderCtor } = await import('@/features/collab/yjsProvider')
        if (cancelled) return
        const provider = new ProviderCtor({
          spaceId: space.spaceId,
          nodeId: node.nodeId,
          mode: 'canvas',
          allowOfflineCache: canDownload,
          user: {
            accountId: profile?.accountId,
            name: profile?.nickname?.trim() || profile?.username || 'Designer',
            avatar: profile?.avatar,
          },
        })
        activeProvider = provider
        collabRef.current = provider

        provider.subscribeStatus((snap) => {
          if (!cancelled) setCollabConnected(snap.status === 'connected' && snap.synced)
        })

        const elMap = provider.doc.getMap<Record<string, unknown>>('boardElements')
        elMap.observe((_ev, tr) => {
          if (tr.origin === 'local-excalidraw' || cancelled) return
          const merged = Array.from(elMap.values())
          if (merged.length > 0) {
            applyingRemoteRef.current = true
            try {
              latestElementsRef.current = merged
              excalidrawApiRef.current?.updateScene?.({ elements: merged })
            } finally {
              applyingRemoteRef.current = false
            }
          }
        })
      }
    }

    void boot()
    return () => {
      cancelled = true
      activeProvider?.destroy()
      collabRef.current = null
    }
  }, [
    space.spaceId,
    node.nodeId,
    collabEnabled,
    canDownload,
    profile?.accountId,
    profile?.nickname,
    profile?.username,
    profile?.avatar,
    t,
  ])

  const handleSceneChange = useCallback(
    (elements: readonly Record<string, unknown>[]) => {
      latestElementsRef.current = elements
      if (!canEdit || applyingRemoteRef.current || !collabRef.current) return
      const elMap = collabRef.current.doc.getMap<Record<string, unknown>>('boardElements')
      collabRef.current.doc.transact(() => {
        for (const el of elements) {
          const id = typeof el.id === 'string' ? el.id : ''
          if (!id) continue
          const existing = elMap.get(id)
          if (!existing || existing.versionNonce !== el.versionNonce || existing.version !== el.version) {
            elMap.set(id, el)
          }
        }
      }, 'local-excalidraw')
    },
    [canEdit],
  )

  const handleSave = useCallback(async () => {
    if (!canEdit || saving) return
    setSaving(true)
    try {
      const payload = JSON.stringify({
        format: 'kanri.board.v1',
        elements: latestElementsRef.current,
      })
      const updated = await nodesAPI.updateFileContent(space.spaceId, node.nodeId, {
        content: payload,
        baseVersionNo: versionNo,
        changeNote: 'Updated Excalidraw whiteboard',
      })
      setVersionNo(updated.currentVersionNo)
      onNodeUpdated?.(updated)
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }, [canEdit, saving, space.spaceId, node.nodeId, versionNo, onNodeUpdated, t])

  return (
    <div
      className="relative flex h-[calc(100vh-3.5rem)] flex-col bg-background"
      data-testid="excalidraw-board-view"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2">
        <div className="flex min-w-0 items-center gap-2">
          <PenTool className="size-4 shrink-0 text-violet-600" />
          <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />
          {collabConnected && (
            <span className="inline-flex items-center gap-1 rounded-full bg-violet-500/15 px-2 py-0.5 text-[11px] font-medium text-violet-700 dark:text-violet-300">
              <Radio className="size-3 animate-pulse" />
              {t('suites.liveCollab')}
            </span>
          )}
        </div>
        {canEdit && (
          <Button
            type="button"
            size="sm"
            className="h-7 gap-1 text-xs"
            disabled={saving || loading}
            onClick={() => void handleSave()}
          >
            {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
            {t('common.save')}
          </Button>
        )}
      </div>

      <WatermarkShield
        enabled={!canDownload}
        watermarkText={profile?.username || profile?.accountId || 'Kanri'}
        disableDownload={!canDownload}
      >
        <div className="relative h-full flex-1 overflow-hidden">
          {loading ? (
            <div className="flex h-full items-center justify-center text-muted-foreground">
              <Loader2 className="size-6 animate-spin" />
            </div>
          ) : (
            <Excalidraw
              langCode={excalidrawLang}
              theme={isDark ? 'dark' : 'light'}
              excalidrawAPI={(api) => {
                excalidrawApiRef.current = api as unknown as {
                  updateScene?: (scene: Record<string, unknown>) => void
                }
              }}
              initialData={{
                elements: initialElements as unknown as never[],
              }}
              viewModeEnabled={!canEdit}
              onChange={(elements) =>
                handleSceneChange(elements as unknown as readonly Record<string, unknown>[])
              }
            />
          )}
        </div>
      </WatermarkShield>
    </div>
  )
}
