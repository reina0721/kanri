import { WatermarkShield } from '@/components/WatermarkShield'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import MarkdownEditor, { type MarkdownEditorRef } from '@/features/editor/MarkdownEditor'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { isConflictError, mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import type { BreadcrumbItem, Space, SpaceNode, TextContentPayload } from '@/lib/api/types'
import { hasCapability, isMarkdownFile } from '@/lib/capabilities'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import { useSessionStore } from '@/stores/session'
import { useTreeStore } from '@/stores/tree'
import {
  Download,
  Edit3,
  History,
  Loader2,
  Save,
  Share2,
  Shield,
  Star,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'

interface DocumentViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
  onNodeUpdated: (updated: SpaceNode) => void
}

export function DocumentView({
  space,
  node,
  breadcrumbs,
  onNodeUpdated,
}: DocumentViewProps) {
  const { t } = useTranslation('kanri')
  const [searchParams, setSearchParams] = useSearchParams()
  const editorRef = useRef<MarkdownEditorRef | null>(null)

  const profile = useSessionStore((s) => s.profile)
  const upsertNode = useTreeStore((s) => s.upsertNode)
  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const isBookmarked = useFavoritesStore((s) => s.isBookmarked(space.spaceId, node.nodeId))
  const toggleBookmark = useFavoritesStore((s) => s.toggleBookmark)

  const [loading, setLoading] = useState(true)
  const [doc, setDoc] = useState<TextContentPayload | null>(null)
  const [draft, setDraft] = useState('')
  const [changeNote, setChangeNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [conflictOpen, setConflictOpen] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)

  const isEditing = searchParams.get('mode') === 'edit'
  const canEdit = Boolean(doc?.canEdit) || hasCapability(node.effectiveCapabilities, 'edit')
  const canDownload =
    doc !== null ? doc.canDownload : hasCapability(node.effectiveCapabilities, 'download')
  const canHistory = hasCapability(node.effectiveCapabilities, 'history_view')
  const canShare = hasCapability(node.effectiveCapabilities, 'share')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')

  const loadContent = useCallback(async () => {
    setLoading(true)
    setLoadError(null)
    try {
      const data = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId)
      setDoc(data)
      setDraft(data.content)
    } catch (err) {
      setLoadError(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [space.spaceId, node.nodeId, t])

  useEffect(() => {
    void loadContent()
  }, [loadContent])

  const enterEdit = () => {
    if (!canEdit) return
    setSearchParams({ mode: 'edit' })
  }

  const exitEdit = () => {
    setSearchParams({})
  }

  const handleSave = async (forceOverwrite = false) => {
    if (!doc) return
    setSaving(true)
    try {
      let baseVersionNo = doc.versionNo
      if (forceOverwrite) {
        const fresh = await nodesAPI.getNode(space.spaceId, node.nodeId)
        baseVersionNo = fresh.currentVersionNo ?? doc.versionNo
      }
      const updated = await nodesAPI.updateFileContent(space.spaceId, node.nodeId, {
        baseVersionNo,
        content: draft,
        mimeType: doc.mimeType,
        changeNote: changeNote.trim() || undefined,
      })
      upsertNode(updated)
      onNodeUpdated(updated)
      setDoc((prev) =>
        prev
          ? {
              ...prev,
              content: draft,
              versionNo: updated.currentVersionNo ?? prev.versionNo + 1,
            }
          : prev,
      )
      setChangeNote('')
      setConflictOpen(false)
      toast.success(
        t('viewer.savedToast', { version: updated.currentVersionNo ?? doc.versionNo + 1 }),
      )
      setSearchParams({})
    } catch (err) {
      if (isConflictError(err)) {
        setConflictOpen(true)
      } else {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      }
    } finally {
      setSaving(false)
    }
  }

  const handleDownload = async () => {
    try {
      const dl = await nodesAPI.createDownloadSession(space.spaceId, node.nodeId)
      window.open(dl.downloadUrl, '_blank', 'noopener,noreferrer')
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleToggleStar = async () => {
    try {
      await toggleBookmark(space.spaceId, node.nodeId, node.name, node.kind)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center py-20 text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  if (loadError || !doc) {
    return (
      <div className="mx-auto max-w-2xl px-6 py-16 text-center">
        <p className="text-sm text-destructive">{loadError || t('common.unknownError')}</p>
        <Button variant="outline" size="sm" className="mt-4" onClick={() => void loadContent()}>
          {t('common.refresh')}
        </Button>
      </div>
    )
  }

  const isMd = isMarkdownFile(node.name, doc.mimeType)
  const watermarkText = `${profile?.nickname || profile?.username || ''} (${profile?.email || `uid:${profile?.uid ?? ''}`})`

  if (isEditing && canEdit) {
    return (
      <div className="flex h-[calc(100vh-4rem)] flex-col">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-background px-4 py-2.5">
          <div className="flex min-w-0 items-center gap-2">
            <span className="truncate font-semibold">{node.name}</span>
            <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs text-muted-foreground">
              {t('viewer.versionTag', { version: doc.versionNo })}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={changeNote}
              onChange={(e) => setChangeNote(e.target.value)}
              placeholder={t('viewer.changeNotePlaceholder')}
              className="h-8 w-52 text-xs sm:w-64"
              data-testid="editor-change-note"
            />
            <Button
              size="sm"
              onClick={() => void handleSave(false)}
              disabled={saving}
              className="gap-1.5"
              data-testid="editor-save-btn"
            >
              <Save className="size-3.5" />
              <span>{saving ? t('common.saving') : t('viewer.saveDoc')}</span>
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={exitEdit}
              className="gap-1"
              data-testid="editor-exit-btn"
            >
              <X className="size-3.5" />
              <span>{t('viewer.exitEdit')}</span>
            </Button>
          </div>
        </div>

        <div className="min-h-0 flex-1 overflow-hidden">
          <MarkdownEditor
            ref={editorRef}
            key={`${node.nodeId}-${doc.versionNo}`}
            initialValue={draft}
            onChange={setDraft}
            pageId={node.parentId || ''}
            path={`s/${space.spaceId}/node/${node.nodeId}`}
          />
        </div>

        <Dialog open={conflictOpen} onOpenChange={setConflictOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t('viewer.conflictTitle')}</DialogTitle>
              <DialogDescription>{t('viewer.conflictDesc')}</DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button
                variant="outline"
                onClick={() => {
                  setConflictOpen(false)
                  void loadContent()
                }}
              >
                {t('viewer.conflictRefresh')}
              </Button>
              <Button onClick={() => void handleSave(true)} disabled={saving}>
                {t('viewer.conflictOverwrite')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </div>
    )
  }

  return (
    <div className="mx-auto w-full max-w-4xl space-y-5 px-4 py-6 sm:px-8">
      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-2xl font-semibold tracking-tight" data-testid="doc-title">
              {node.name}
            </h1>
            <span className="rounded-full bg-muted-surface px-2 py-0.5 text-xs font-medium text-muted-foreground">
              {t('viewer.versionTag', { version: doc.versionNo })}
            </span>
            {!canDownload && (
              <span
                className="rounded-full bg-amber-500/15 px-2 py-0.5 text-xs font-medium text-amber-800 dark:text-amber-200"
                data-testid="preview-only-badge"
              >
                {t('viewer.previewOnlyBadge')}
              </span>
            )}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            size="sm"
            variant="ghost"
            onClick={() => void handleToggleStar()}
            title={isBookmarked ? t('viewer.unstar') : t('viewer.star')}
            data-testid="doc-star-btn"
          >
            <Star
              className={`size-4 ${isBookmarked ? 'fill-amber-400 text-amber-400' : ''}`}
            />
          </Button>
          {canEdit && (
            <Button
              size="sm"
              onClick={enterEdit}
              className="gap-1.5"
              data-testid="doc-edit-btn"
            >
              <Edit3 className="size-3.5" />
              <span>{t('viewer.editDoc')}</span>
            </Button>
          )}
          {canDownload && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => void handleDownload()}
              className="gap-1.5"
              data-testid="doc-download-btn"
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
              data-testid="doc-history-btn"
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
              data-testid="doc-share-btn"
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
              data-testid="doc-acl-btn"
            >
              <Shield className="size-3.5" />
              <span>{t('tree.permissions')}</span>
            </Button>
          )}
        </div>
      </div>

      <WatermarkShield
        enabled={space.watermarkEnabled}
        watermarkText={watermarkText}
        disableDownload={!canDownload}
      >
        <div className="page-viewer__content min-h-[300px] rounded-xl border bg-card/40 p-6 sm:p-8">
          {isMd ? (
            <MarkdownPreview
              content={doc.content}
              path={`s/${space.spaceId}/node/${node.nodeId}`}
              showToc={true}
              enableHeadlineLinks={false}
            />
          ) : (
            <pre className="overflow-x-auto whitespace-pre-wrap font-mono text-sm leading-relaxed">
              {doc.content}
            </pre>
          )}
        </div>
      </WatermarkShield>
    </div>
  )
}
