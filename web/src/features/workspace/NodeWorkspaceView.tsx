import { AccessRequestGateView } from '@/features/access/AccessRequestGateView'
import { Button } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import * as spacesAPI from '@/lib/api/spaces'
import type { BreadcrumbItem, Space, SpaceNode } from '@kanri/contracts-sdk'
import { isEditableTextFile } from '@/lib/capabilities'
import { useDrawersStore } from '@/stores/drawers'
import { useRealtimeStore } from '@/stores/realtime'
import { useSessionStore } from '@/stores/session'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import { FolderKanban, Link2, Loader2 } from 'lucide-react'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams, useSearchParams } from 'react-router'
import { DocumentView } from './DocumentView'
import { FilePreviewView } from './FilePreviewView'
import { FolderView } from './FolderView'
import { WorkbenchHomeView } from './WorkbenchHomeView'

const BitableWorkspaceView = lazy(() =>
  import('@/features/bitable/BitableWorkspaceView').then((m) => ({
    default: m.BitableWorkspaceView,
  })),
)
const OnlineSpreadsheetView = lazy(() =>
  import('@/features/sheets/OnlineSpreadsheetView').then((m) => ({
    default: m.OnlineSpreadsheetView,
  })),
)
const ExcalidrawBoardView = lazy(() =>
  import('@/features/whiteboard/ExcalidrawBoardView').then((m) => ({
    default: m.ExcalidrawBoardView,
  })),
)

export function SpaceHomeView() {
  const { t } = useTranslation('kanri')
  const { spaceId } = useParams()
  const spaces = useSpacesStore((s) => s.spaces)
  const spacesLoading = useSpacesStore((s) => s.loading)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const upsertSpace = useSpacesStore((s) => s.upsertSpace)
  const canCreateSpace = useSessionStore((s) => s.canCreateSpace())

  const [fetchedSpace, setFetchedSpace] = useState<Space | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [accessDenied, setAccessDenied] = useState(false)
  const [reloadNonce, setReloadNonce] = useState(0)

  const spaceFromStore = spaceId
    ? (spaces.find((s) => s.spaceId === spaceId) ?? null)
    : null
  const space = spaceFromStore ?? fetchedSpace

  useEffect(() => {
    if (!spaceId) return
    setActiveSpaceId(spaceId)
    setError(null)
    setAccessDenied(false)
    if (!spaceFromStore) {
      spacesAPI
        .getSpace(spaceId)
        .then((sp) => {
          setFetchedSpace(sp)
          upsertSpace(sp)
        })
        .catch((err) => {
          const mapped = mapApiError(err, t('common.unknownError'))
          if (mapped.status === 401 || mapped.status === 403) {
            setAccessDenied(true)
          }
          setError(mapped.message)
        })
    }
  }, [spaceId, spaceFromStore, reloadNonce, setActiveSpaceId, upsertSpace, t])

  // Root "/" renders the Personal Workbench!
  if (!spaceId) {
    return <WorkbenchHomeView />
  }

  if (spacesLoading && !space) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (accessDenied && spaceId) {
    return (
      <AccessRequestGateView
        spaceId={spaceId}
        errorMessage={error}
        onAccessGranted={() => setReloadNonce((n) => n + 1)}
      />
    )
  }

  if (error) {
    return <div className="p-8 text-center text-sm text-destructive">{error}</div>
  }

  if (!space) {
    return (
      <div className="mx-auto flex max-w-md flex-col items-center justify-center gap-3 px-6 py-24 text-center">
        <FolderKanban className="size-12 text-muted-foreground/40" />
        <h2 className="text-lg font-semibold">{t('nav.noSpaces')}</h2>
        <p className="text-sm text-muted-foreground">
          {canCreateSpace ? t('nav.noSpacesDesc') : t('nav.noSpacesDescNoCreate')}
        </p>
      </div>
    )
  }

  return <FolderView space={space} folder={null} breadcrumbs={[]} />
}

export function NodeWorkspaceView() {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const { spaceId, nodeId } = useParams()
  const [searchParams, setSearchParams] = useSearchParams()
  const openHistory = useDrawersStore((s) => s.openHistory)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const upsertSpace = useSpacesStore((s) => s.upsertSpace)
  const ensureExpanded = useTreeStore((s) => s.ensureExpanded)
  const refreshNonce = useRealtimeStore((s) => s.refreshNonce)

  const [space, setSpace] = useState<Space | null>(null)
  const [node, setNode] = useState<SpaceNode | null>(null)
  const [breadcrumbs, setBreadcrumbs] = useState<BreadcrumbItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [accessDenied, setAccessDenied] = useState(false)
  const [retryNonce, setRetryNonce] = useState(0)
  const loadedKeyRef = useRef<string>('')

  useEffect(() => {
    if (!spaceId || !nodeId) return
    const controller = new AbortController()
    const targetKey = `${spaceId}:${nodeId}`
    const isSameNodeBackgroundRefresh = loadedKeyRef.current === targetKey
    setActiveSpaceId(spaceId)
    if (!isSameNodeBackgroundRefresh) {
      setLoading(true)
    }
    setError(null)
    setAccessDenied(false)

    const existingSpace =
      useSpacesStore.getState().spaces.find((s) => s.spaceId === spaceId) ?? null
    const spacePromise = existingSpace ? Promise.resolve(existingSpace) : spacesAPI.getSpace(spaceId)

    Promise.all([
      spacePromise,
      nodesAPI.getNode(spaceId, nodeId, controller.signal),
      nodesAPI.getNodeBreadcrumbs(spaceId, nodeId, controller.signal).catch(() => []),
    ])
      .then(([sp, nd, crumbs]) => {
        if (controller.signal.aborted) return
        loadedKeyRef.current = targetKey
        setSpace(sp)
        if (!existingSpace) upsertSpace(sp)
        setNode(nd)
        setBreadcrumbs(crumbs)
        setLoading(false)
        void ensureExpanded(spaceId, nd.ancestorIds ?? [])
      })
      .catch((err) => {
        if (controller.signal.aborted) return
        if (!isSameNodeBackgroundRefresh) {
          const mapped = mapApiError(err, t('common.unknownError'))
          if (mapped.status === 401 || mapped.status === 403) {
            setAccessDenied(true)
          }
          setError(mapped.message)
        }
        setLoading(false)
      })

    return () => {
      controller.abort()
    }
  }, [spaceId, nodeId, refreshNonce, retryNonce, setActiveSpaceId, upsertSpace, ensureExpanded, t])

  useEffect(() => {
    if (loading || !space || !node) return
    if (searchParams.get('drawer') !== 'history') return
    openHistory(space.spaceId, node, node.kind === 'folder' ? 'activity' : 'versions')
    const next = new URLSearchParams(searchParams)
    next.delete('drawer')
    setSearchParams(next, { replace: true })
  }, [loading, space, node, searchParams, setSearchParams, openHistory])

  if (loading) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (accessDenied && spaceId && nodeId) {
    return (
      <AccessRequestGateView
        spaceId={spaceId}
        nodeId={nodeId}
        errorMessage={error}
        onAccessGranted={() => setRetryNonce((n) => n + 1)}
      />
    )
  }

  if (error || !space || !node) {
    return (
      <div className="mx-auto max-w-lg px-6 py-20 text-center">
        <p className="text-sm text-destructive">{error || t('common.unknownError')}</p>
        <Button
          variant="outline"
          size="sm"
          className="mt-4"
          onClick={() => window.location.reload()}
        >
          {t('common.refresh')}
        </Button>
      </div>
    )
  }

  // Handle shortcut nodes: jump directly to live target or render missing/ACL prompt
  if (node.kind === 'shortcut') {
    if (!node.targetMissing && node.targetSpaceId && node.targetNodeId) {
      return (
        <div className="mx-auto flex max-w-md flex-col items-center justify-center gap-3 px-6 py-20 text-center" data-testid="shortcut-redirect-view">
          <Link2 className="size-8 text-primary" />
          <h2 className="text-base font-semibold">{node.name}</h2>
          <Button
            type="button"
            onClick={() => navigate(`/s/${node.targetSpaceId}/node/${node.targetNodeId}`, { replace: true })}
          >
            {t('common.open')}
          </Button>
        </div>
      )
    }
    if (node.targetSpaceId && node.targetNodeId) {
      return (
        <AccessRequestGateView
          spaceId={node.targetSpaceId}
          nodeId={node.targetNodeId}
          errorMessage={t('feishu.shortcutTargetMissing')}
          onAccessGranted={() => navigate(`/s/${node.targetSpaceId}/node/${node.targetNodeId}`)}
        />
      )
    }
    return (
      <div className="mx-auto flex max-w-md flex-col items-center justify-center gap-3 px-6 py-20 text-center">
        <Link2 className="size-8 text-muted-foreground/50" />
        <p className="text-sm text-muted-foreground">{t('feishu.shortcutTargetMissing')}</p>
      </div>
    )
  }

  // Smooth traverse-only guidance: show accessible children directly in FolderView
  if (node.kind === 'folder') {
    return <FolderView key={node.nodeId} space={space} folder={node} breadcrumbs={breadcrumbs} />
  }

  const lowerName = node.name.toLowerCase()
  if (lowerName.endsWith('.kbase') || node.previewKind === 'bitable') {
    return (
      <Suspense
        fallback={
          <div className="flex min-h-[45vh] items-center justify-center text-muted-foreground">
            <Loader2 className="size-6 animate-spin" />
          </div>
        }
      >
        <BitableWorkspaceView
          key={node.nodeId}
          space={space}
          node={node}
          breadcrumbs={breadcrumbs}
        />
      </Suspense>
    )
  }

  if (lowerName.endsWith('.ksheet') || node.previewKind === 'sheet') {
    return (
      <Suspense
        fallback={
          <div className="flex min-h-[45vh] items-center justify-center text-muted-foreground">
            <Loader2 className="size-6 animate-spin" />
          </div>
        }
      >
        <OnlineSpreadsheetView
          key={node.nodeId}
          space={space}
          node={node}
          breadcrumbs={breadcrumbs}
          onNodeUpdated={(updated) => setNode(updated)}
        />
      </Suspense>
    )
  }

  if (lowerName.endsWith('.kboard') || node.previewKind === 'whiteboard') {
    return (
      <Suspense
        fallback={
          <div className="flex min-h-[45vh] items-center justify-center text-muted-foreground">
            <Loader2 className="size-6 animate-spin" />
          </div>
        }
      >
        <ExcalidrawBoardView
          key={node.nodeId}
          space={space}
          node={node}
          breadcrumbs={breadcrumbs}
          onNodeUpdated={(updated) => setNode(updated)}
        />
      </Suspense>
    )
  }

  if (isEditableTextFile(node.name, node.mimeType, node.previewKind)) {
    return (
      <DocumentView
        key={node.nodeId}
        space={space}
        node={node}
        breadcrumbs={breadcrumbs}
        onNodeUpdated={(updated) => setNode(updated)}
      />
    )
  }

  return (
    <FilePreviewView
      key={node.nodeId}
      space={space}
      node={node}
      breadcrumbs={breadcrumbs}
      onNodeUpdated={(updated) => setNode(updated)}
    />
  )
}
