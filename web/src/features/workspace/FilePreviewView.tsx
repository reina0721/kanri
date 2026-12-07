import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@/components/ui/button'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { BreadcrumbItem, PreviewSessionPayload, Space, SpaceNode } from '@/lib/api/types'
import {
  hasCapability,
  isAudioFile,
  isImageFile,
  isPdfFile,
  isVideoFile,
} from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import {
  Download,
  File as FileIcon,
  History,
  Loader2,
  Share2,
  Shield,
  Star,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'

interface FilePreviewViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
}

export function FilePreviewView({ space, node, breadcrumbs }: FilePreviewViewProps) {
  const { t } = useTranslation('kanri')
  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const isBookmarked = useFavoritesStore((s) => s.isBookmarked(space.spaceId, node.nodeId))
  const toggleBookmark = useFavoritesStore((s) => s.toggleBookmark)

  const [loading, setLoading] = useState(true)
  const [session, setSession] = useState<PreviewSessionPayload | null>(null)
  const [error, setError] = useState<string | null>(null)

  const canHistory = hasCapability(node.effectiveCapabilities, 'history_view')
  const canShare = hasCapability(node.effectiveCapabilities, 'share')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    setError(null)
    nodesAPI
      .createPreviewSession(space.spaceId, node.nodeId)
      .then((res) => {
        if (!cancelled) {
          setSession(res)
          setLoading(false)
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setError(mapApiError(err, t('common.unknownError')).message)
          setLoading(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [space.spaceId, node.nodeId, t])

  const handleDownload = async () => {
    try {
      const dl = await nodesAPI.createDownloadSession(space.spaceId, node.nodeId)
      window.open(dl.downloadUrl, '_blank', 'noopener,noreferrer')
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const canDownload = session?.canDownload ?? false

  return (
    <div className="mx-auto w-full max-w-5xl space-y-5 px-4 py-6 sm:px-8">
      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-semibold tracking-tight">{node.name}</h1>
            {node.currentVersionNo && (
              <span className="rounded-full bg-muted-surface px-2 py-0.5 text-xs font-medium text-muted-foreground">
                {t('viewer.versionTag', { version: node.currentVersionNo })}
              </span>
            )}
            {session && !session.canDownload && (
              <span
                className="rounded-full bg-amber-500/15 px-2 py-0.5 text-xs font-medium text-amber-800 dark:text-amber-200"
                data-testid="preview-only-badge"
              >
                {t('viewer.previewOnlyBadge')}
              </span>
            )}
          </div>
          {node.sizeBytes !== undefined && (
            <p className="text-xs text-muted-foreground">
              {formatBytes(node.sizeBytes)} · {node.mimeType || 'application/octet-stream'}
            </p>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            size="sm"
            variant="ghost"
            onClick={() => void toggleBookmark(space.spaceId, node.nodeId, node.name, node.kind)}
          >
            <Star
              className={`size-4 ${isBookmarked ? 'fill-amber-400 text-amber-400' : ''}`}
            />
          </Button>
          {canDownload && (
            <Button
              size="sm"
              onClick={() => void handleDownload()}
              className="gap-1.5"
              data-testid="file-download-btn"
            >
              <Download className="size-3.5" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
          {canHistory && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openHistory(space.spaceId, node, 'versions')}
              className="gap-1.5"
            >
              <History className="size-3.5" />
              <span>{t('tree.history')}</span>
            </Button>
          )}
          {canShare && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openShare(space.spaceId, node)}
              className="gap-1.5"
            >
              <Share2 className="size-3.5" />
              <span>{t('tree.share')}</span>
            </Button>
          )}
          {canManageAcl && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openAcl(space.spaceId, node)}
              className="gap-1.5"
            >
              <Shield className="size-3.5" />
              <span>{t('tree.permissions')}</span>
            </Button>
          )}
        </div>
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-20 text-muted-foreground">
          <Loader2 className="size-6 animate-spin" />
        </div>
      ) : error || !session ? (
        <div className="rounded-xl border p-12 text-center text-sm text-destructive">
          {error || t('common.unknownError')}
        </div>
      ) : (
        <WatermarkShield
          enabled={session.watermarkEnabled || space.watermarkEnabled}
          watermarkText={session.watermarkText}
          disableDownload={!session.canDownload}
        >
          <div className="overflow-hidden rounded-xl border bg-card p-4">
            {isImageFile(node.name, session.mimeType, session.previewKind) ? (
              <div className="flex justify-center bg-muted-surface/30 p-4">
                <img
                  src={session.streamUrl}
                  alt={node.name}
                  draggable={false}
                  className="max-h-[72vh] max-w-full rounded object-contain"
                />
              </div>
            ) : isPdfFile(node.name, session.mimeType, session.previewKind) ? (
              <iframe
                title={node.name}
                src={
                  session.canDownload
                    ? session.streamUrl
                    : `${session.streamUrl}#toolbar=0&navpanes=0`
                }
                className="h-[75vh] w-full rounded border-0 bg-white"
              />
            ) : isAudioFile(node.name, session.mimeType, session.previewKind) ? (
              <div className="flex justify-center py-12">
                <audio
                  controls
                  controlsList={session.canDownload ? undefined : 'nodownload'}
                  src={session.streamUrl}
                  className="w-full max-w-lg"
                />
              </div>
            ) : isVideoFile(node.name, session.mimeType, session.previewKind) ? (
              <div className="flex justify-center bg-black/90 p-2">
                <video
                  controls
                  controlsList={session.canDownload ? undefined : 'nodownload'}
                  src={session.streamUrl}
                  className="max-h-[72vh] max-w-full rounded"
                />
              </div>
            ) : (
              <div className="flex flex-col items-center justify-center gap-3 py-16 text-center">
                <FileIcon className="size-12 text-muted-foreground/50" />
                <p className="text-sm font-medium">{t('viewer.binaryPreviewHint')}</p>
                {session.canDownload && (
                  <Button size="sm" onClick={() => void handleDownload()} className="gap-1.5">
                    <Download className="size-4" />
                    <span>{t('viewer.download')}</span>
                  </Button>
                )}
              </div>
            )}
          </div>
        </WatermarkShield>
      )}
    </div>
  )
}
