import { Button } from '@/components/ui/button'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import * as spacesAPI from '@/lib/api/spaces'
import type { BreadcrumbItem, Space, SpaceNode } from '@/lib/api/types'
import { isEditableTextFile } from '@/lib/capabilities'
import { useSpacesStore } from '@/stores/spaces'
import { useTreeStore } from '@/stores/tree'
import { FolderKanban, Loader2, Lock } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { DocumentView } from './DocumentView'
import { FilePreviewView } from './FilePreviewView'
import { FolderView } from './FolderView'

export function SpaceHomeView() {
  const { t } = useTranslation('kanri')
  const { spaceId } = useParams()
  const spaces = useSpacesStore((s) => s.spaces)
  const spacesLoading = useSpacesStore((s) => s.loading)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const upsertSpace = useSpacesStore((s) => s.upsertSpace)
  const navigate = useNavigate()

  const [fetchedSpace, setFetchedSpace] = useState<Space | null>(null)
  const [error, setError] = useState<string | null>(null)

  const targetSpaceId = spaceId || spaces[0]?.spaceId || null
  const spaceFromStore = spaces.find((s) => s.spaceId === targetSpaceId) ?? null
  const space = spaceFromStore ?? fetchedSpace

  useEffect(() => {
    if (!spaceId && spaces.length > 0) {
      navigate(`/s/${spaces[0].spaceId}`, { replace: true })
    }
  }, [spaceId, spaces, navigate])

  useEffect(() => {
    if (!targetSpaceId) return
    setActiveSpaceId(targetSpaceId)
    if (!spaceFromStore) {
      spacesAPI
        .getSpace(targetSpaceId)
        .then((sp) => {
          setFetchedSpace(sp)
          upsertSpace(sp)
        })
        .catch((err) => setError(mapApiError(err, t('common.unknownError')).message))
    }
  }, [targetSpaceId, spaceFromStore, setActiveSpaceId, upsertSpace, t])

  if (spacesLoading && !space) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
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
        <p className="text-sm text-muted-foreground">{t('nav.noSpacesDesc')}</p>
      </div>
    )
  }

  return <FolderView space={space} folder={null} breadcrumbs={[]} />
}

export function NodeWorkspaceView() {
  const { t } = useTranslation('kanri')
  const { spaceId, nodeId } = useParams()
  const spaces = useSpacesStore((s) => s.spaces)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const upsertSpace = useSpacesStore((s) => s.upsertSpace)
  const ensureExpanded = useTreeStore((s) => s.ensureExpanded)

  const [space, setSpace] = useState<Space | null>(null)
  const [node, setNode] = useState<SpaceNode | null>(null)
  const [breadcrumbs, setBreadcrumbs] = useState<BreadcrumbItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!spaceId || !nodeId) return
    let cancelled = false
    setActiveSpaceId(spaceId)
    setLoading(true)
    setError(null)

    const existingSpace = spaces.find((s) => s.spaceId === spaceId) ?? null
    const spacePromise = existingSpace ? Promise.resolve(existingSpace) : spacesAPI.getSpace(spaceId)

    Promise.all([
      spacePromise,
      nodesAPI.getNode(spaceId, nodeId),
      nodesAPI.getNodeBreadcrumbs(spaceId, nodeId).catch(() => []),
    ])
      .then(([sp, nd, crumbs]) => {
        if (cancelled) return
        setSpace(sp)
        if (!existingSpace) upsertSpace(sp)
        setNode(nd)
        setBreadcrumbs(crumbs)
        setLoading(false)
        void ensureExpanded(spaceId, nd.ancestorIds ?? [])
      })
      .catch((err) => {
        if (cancelled) return
        setError(mapApiError(err, t('common.unknownError')).message)
        setLoading(false)
      })

    return () => {
      cancelled = true
    }
  }, [spaceId, nodeId, spaces, setActiveSpaceId, upsertSpace, ensureExpanded, t])

  if (loading) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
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

  if (node.traverseOnly) {
    return (
      <div className="mx-auto flex max-w-md flex-col items-center justify-center gap-3 px-6 py-24 text-center">
        <Lock className="size-10 text-muted-foreground/50" />
        <h2 className="text-lg font-semibold">{t('viewer.traverseBlockedTitle')}</h2>
        <p className="text-sm text-muted-foreground">{t('viewer.traverseBlockedDesc')}</p>
      </div>
    )
  }

  if (node.kind === 'folder') {
    return <FolderView space={space} folder={node} breadcrumbs={breadcrumbs} />
  }

  if (isEditableTextFile(node.name, node.mimeType, node.previewKind)) {
    return (
      <DocumentView
        space={space}
        node={node}
        breadcrumbs={breadcrumbs}
        onNodeUpdated={(updated) => setNode(updated)}
      />
    )
  }

  return <FilePreviewView space={space} node={node} breadcrumbs={breadcrumbs} />
}
