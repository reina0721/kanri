import { useEffect, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, RefreshCw } from 'lucide-react'
import { lazyClient } from '@/lib/lazy'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { apiRequest, KanriApiError, mapApiError, nodesAPI, spacesAPI, type SpaceNode } from '@/lib/api'
import { syncCanonicalNodeCaches } from '@/lib/sync/saveCoordinator'
import { inferSuiteKind } from '@/components/shell/FileSuiteIcon'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/skeleton'
import '@/features/collaboration/i18n'
import { AccessRequestGateView } from '@/features/collaboration/AccessRequestGateView'
import { AclPermissionsDrawer } from '@/features/collaboration/AclPermissionsDrawer'
import { NodeCollaborationShell } from '@/features/collaboration/NodeCollaborationShell'
import { ShareModal } from '@/features/collaboration/ShareModal'
import { SubmitApprovalModal } from '@/features/collaboration/SubmitApprovalModal'
import { getNodeVersionNo, hasCapability } from '@/features/collaboration/types'

const SuiteStageFallback = () => (
  <div className="mx-auto max-w-5xl space-y-4 px-4 py-6 sm:px-8">
    <Skeleton className="h-8 w-64 rounded-lg" />
    <Skeleton className="h-[64dvh] w-full rounded-2xl" />
  </div>
)

const FolderWorkspaceView = lazyClient(
  () => import('@/features/spaces-drive/FolderWorkspaceView').then((m) => m.FolderWorkspaceView),
  { loading: SuiteStageFallback },
)
const CloudDocEditorView = lazyClient(
  () => import('@/features/cloud-docs/components/CloudDocEditorView').then((m) => m.CloudDocEditorView),
  { loading: SuiteStageFallback },
)
const BitableWorkspaceView = lazyClient(
  () => import('@/features/tables-sheets/BitableWorkspaceView').then((m) => m.BitableWorkspaceView),
  { loading: SuiteStageFallback },
)
const UniverSheetView = lazyClient(
  () => import('@/features/tables-sheets/UniverSheetView').then((m) => m.UniverSheetView),
  { loading: SuiteStageFallback },
)
const FormsStudioView = lazyClient(
  () => import('@/features/forms-board-mind/forms/FormsStudioView').then((m) => m.FormsStudioView),
  { loading: SuiteStageFallback },
)
const ExcalidrawBoardView = lazyClient(
  () => import('@/features/forms-board-mind/board/ExcalidrawBoardView').then((m) => m.ExcalidrawBoardView),
  { loading: SuiteStageFallback },
)
const MindNotesStudioView = lazyClient(
  () => import('@/features/forms-board-mind/mind/MindNotesStudioView').then((m) => m.MindNotesStudioView),
  { loading: SuiteStageFallback },
)
const FilePreviewStage = lazyClient(
  () => import('@/features/preview/FilePreviewStage').then((m) => m.FilePreviewStage),
  { loading: SuiteStageFallback },
)

function SpaceNodePage() {
  const { t } = useTranslation('kanri')
  const { spaceId, nodeId } = Route.useParams()
  const router = useRouter()
  const queryClient = useQueryClient()

  const [searchQ, setSearchQ] = useState<string | undefined>(undefined)
  const [previewVersionNo, setPreviewVersionNo] = useState<number | null>(null)
  const [shareTarget, setShareTarget] = useState<SpaceNode | null>(null)
  const [aclTarget, setAclTarget] = useState<{ nodeId?: string; name?: string } | null>(null)
  const [approvalDraft, setApprovalDraft] = useState<{
    content: string
    baseVersionNo?: number
  } | null>(null)

  useEffect(() => {
    if (typeof window === 'undefined') return
    const sp = new URLSearchParams(window.location.search)
    const q = sp.get('q')?.trim()
    setSearchQ(q || undefined)
  }, [nodeId])

  const spaceQuery = useQuery({
    queryKey: ['space', spaceId],
    queryFn: ({ signal }) => spacesAPI.getSpace(spaceId, signal),
    enabled: Boolean(spaceId),
    retry: (failureCount, err) =>
      err instanceof KanriApiError && (err.status === 403 || err.status === 404)
        ? false
        : failureCount < 1,
  })

  const nodeQuery = useQuery({
    queryKey: ['node', spaceId, nodeId],
    queryFn: ({ signal }) => nodesAPI.getNode(spaceId, nodeId, signal),
    enabled: Boolean(spaceId && nodeId),
    retry: (failureCount, err) =>
      err instanceof KanriApiError && (err.status === 403 || err.status === 404)
        ? false
        : failureCount < 1,
  })

  const node = nodeQuery.data ?? null

  // Record recent visit in background for non-folder nodes
  useEffect(() => {
    if (!spaceId || !nodeId || !node || node.kind === 'folder') return
    void apiRequest('/api/v1/me/recent', {
      method: 'POST',
      body: { spaceId, nodeId },
    }).catch(() => {})
  }, [spaceId, nodeId, node])

  // Auto-follow cross-space shortcuts
  useEffect(() => {
    if (node?.kind === 'shortcut' && node.targetSpaceId && node.targetNodeId) {
      router.replace(`/s/${node.targetSpaceId}/${node.targetNodeId}`)
    }
  }, [node, router])

  if (nodeQuery.isLoading) {
    return (
      <div className="mx-auto max-w-6xl space-y-4 px-4 py-6 sm:px-8" data-testid="node-stage-skeleton">
        <Skeleton className="h-10 w-full rounded-xl" />
        <Skeleton className="h-[68dvh] w-full rounded-2xl" />
      </div>
    )
  }

  if (nodeQuery.isError) {
    const err = nodeQuery.error
    const isForbidden =
      err instanceof KanriApiError &&
      (err.status === 403 || err.code.includes('forbidden') || err.code.includes('access_denied'))

    if (isForbidden) {
      return (
        <div className="mx-auto max-w-3xl px-4 py-12 sm:px-8">
          <AccessRequestGateView
            spaceId={spaceId}
            nodeId={nodeId}
            errorMessage={mapApiError(err).message}
            onApproved={() => {
              void spaceQuery.refetch()
              void nodeQuery.refetch()
              void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
            }}
          />
        </div>
      )
    }

    return (
      <div className="mx-auto max-w-lg px-4 py-16 text-center">
        <div className="space-y-4 rounded-2xl border bg-card p-8 shadow-xs">
          <AlertTriangle className="mx-auto size-9 text-amber-500" />
          <p className="text-sm font-medium">{mapApiError(err).message}</p>
          <Button size="sm" variant="outline" onClick={() => void nodeQuery.refetch()}>
            <RefreshCw className="size-3.5" />
            <span>{t('common.retry', 'Retry')}</span>
          </Button>
        </div>
      </div>
    )
  }

  if (!node) {
    return (
      <div className="mx-auto max-w-4xl p-10 text-center text-sm text-muted-foreground">
        {t('common.empty')}
      </div>
    )
  }

  const caps = node.effectiveCapabilities ?? spaceQuery.data?.effectiveCapabilities
  const canEdit = !caps || hasCapability(caps, 'edit')
  const suite = inferSuiteKind(node.name, node.kind, node.mimeType)

  const handleNodeUpdated = (updated: SpaceNode) => {
    const nextVer = getNodeVersionNo(updated)
    queryClient.setQueryData(['node', spaceId, nodeId], updated)
    syncCanonicalNodeCaches(queryClient, spaceId, nodeId, {
      currentVersionNo: nextVer,
      versionNo: nextVer,
      updatedAt: updated.updatedAt,
      sizeBytes: updated.sizeBytes,
      blobHash: updated.blobHash,
    })
  }

  const navigateToCreatedNode = (created: SpaceNode) => {
    void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
    router.push(`/s/${created.spaceId || spaceId}/${created.nodeId}`)
  }

  const renderNodeBody = () => {
    if (suite === 'folder') {
      return (
        <div className="px-4 py-5 sm:px-6">
          <FolderWorkspaceView
            spaceId={spaceId}
            folderId={node.nodeId}
            space={spaceQuery.data}
            onOpenShare={(target) => setShareTarget(target)}
            onOpenAcl={(target) =>
              setAclTarget({
                nodeId: target?.nodeId ?? node.nodeId,
                name: target?.name ?? node.name,
              })
            }
          />
        </div>
      )
    }

    if (suite === 'doc') {
      return (
        <CloudDocEditorView
          spaceId={spaceId}
          node={node}
          readOnly={!canEdit}
          initialSearchQuery={searchQ}
          onNodeSaved={handleNodeUpdated}
          onApprovalRequired={(content, baseVersionNo) =>
            setApprovalDraft({ content, baseVersionNo })
          }
        />
      )
    }

    if (suite === 'form') {
      return <FormsStudioView spaceId={spaceId} node={node} readOnly={!canEdit} />
    }

    if (suite === 'bitable') {
      return (
        <BitableWorkspaceView
          spaceId={spaceId}
          node={node}
          readOnly={!canEdit}
          onConvertedToSheet={navigateToCreatedNode}
        />
      )
    }

    if (suite === 'sheet') {
      return (
        <UniverSheetView
          spaceId={spaceId}
          node={node}
          readOnly={!canEdit}
          onConvertedToBase={navigateToCreatedNode}
        />
      )
    }

    if (suite === 'whiteboard') {
      return <ExcalidrawBoardView spaceId={spaceId} node={node} readOnly={!canEdit} />
    }

    if (suite === 'mindnote') {
      return (
        <MindNotesStudioView
          spaceId={spaceId}
          node={node}
          readOnly={!canEdit}
          onConvertedToDoc={navigateToCreatedNode}
        />
      )
    }

    return (
      <FilePreviewStage
        spaceId={spaceId}
        node={node}
        searchQuery={searchQ}
        onConvertedToSuite={navigateToCreatedNode}
        embeddedInNodeShell
      />
    )
  }

  return (
    <>
      <NodeCollaborationShell
        spaceId={spaceId}
        node={node}
        space={spaceQuery.data}
        onNodeUpdated={handleNodeUpdated}
        onPreviewHistoricalVersion={(v) => setPreviewVersionNo(v)}
      >
        {renderNodeBody()}
      </NodeCollaborationShell>

      {/* Folder item Share Modal */}
      {shareTarget && (
        <ShareModal
          spaceId={spaceId}
          node={shareTarget}
          open={Boolean(shareTarget)}
          onOpenChange={(open) => !open && setShareTarget(null)}
        />
      )}

      {/* Folder item Three-Plane ACL Drawer */}
      {aclTarget && (
        <AclPermissionsDrawer
          spaceId={spaceId}
          nodeId={aclTarget.nodeId}
          targetName={aclTarget.name}
          open={Boolean(aclTarget)}
          onOpenChange={(open) => !open && setAclTarget(null)}
        />
      )}

      {/* Approval Submission Modal when directory requires approval */}
      {approvalDraft && (
        <SubmitApprovalModal
          open={Boolean(approvalDraft)}
          onOpenChange={(open) => !open && setApprovalDraft(null)}
          spaceId={spaceId}
          nodeId={node.nodeId}
          parentId={node.parentId ?? undefined}
          targetName={node.name}
          baseVersionNo={approvalDraft.baseVersionNo ?? getNodeVersionNo(node)}
          mimeType={node.mimeType}
          proposedContent={approvalDraft.content}
          triggeredByPolicy
        />
      )}

      {/* Historical Version Read-Only Preview Dialog */}
      <Dialog
        open={previewVersionNo !== null}
        onOpenChange={(open) => !open && setPreviewVersionNo(null)}
      >
        <DialogContent className="flex h-[88dvh] max-w-6xl flex-col overflow-hidden p-0">
          <DialogHeader className="shrink-0 border-b px-5 py-3">
            <DialogTitle className="text-sm font-semibold">
              {node.name} · v{previewVersionNo}
            </DialogTitle>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-auto">
            {previewVersionNo !== null && (
              <FilePreviewStage
                spaceId={spaceId}
                node={node}
                versionNo={previewVersionNo}
              />
            )}
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

export const Route = createFileRoute('/_workspace/s/$spaceId/$nodeId')({
  component: SpaceNodePage,
})
