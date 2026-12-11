import { useStepUpStore } from '@/stores/stepUp'
import { WatermarkShield } from '@/components/WatermarkShield'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { SubmitApprovalModal } from '@/features/approvals/SubmitApprovalModal'
import { ConflictMergeModal } from '@/features/editor/ConflictMergeModal'
import type { MarkdownEditorRef } from '@/features/editor/MarkdownEditor'
import { useExternalUnloadBlocker } from '@/features/editor/useExternalUnloadBlocker'
import { BacklinksPanel } from '@/features/links/BacklinksPanel'
import { extractTocEntries } from '@/features/preview/extractTocEntries'
import MarkdownPreview from '@/features/preview/MarkdownPreview'
import { StructuredTextPreview } from '@/features/preview/StructuredTextPreview'
import { TocDropdownButton } from '@/features/preview/TocDropdownButton'
import { TocSidePanel } from '@/features/preview/TocSidePanel'
import { useHeadingsSection } from '@/features/preview/useHeadingsSection'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import { clearLocalDraft, loadLocalDraft, saveLocalDraft, type LocalDraftRecord } from '@/lib/draftStorage'
import { resolveApiUrl } from '@/lib/api/client'
import {
  isApprovalRequiredError,
  isConflictError,
  isStepUpRequiredError,
  mapApiError,
} from '@/lib/api/errors'
import * as linksAPI from '@/lib/api/links'
import * as nodesAPI from '@/lib/api/nodes'
import type { BreadcrumbItem, Space, SpaceNode, TextContentPayload } from '@/lib/api/types'
import { getCodeLanguage, hasCapability, isMarkdownFile } from '@/lib/capabilities'
import { sanitizeFilename } from '@/lib/windowsFilename'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useTreeStore } from '@/stores/tree'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CheckSquare,
  Download,
  Edit3,
  GitPullRequestDraft,
  History,
  Loader2,
  Save,
  Share2,
  Shield,
  Star,
  Tag,
  X,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { BreadcrumbsBar } from './BreadcrumbsBar'
import { DocumentMetadataBar } from './DocumentMetadataBar'

const MarkdownEditor = lazy(() => import('@/features/editor/MarkdownEditor'))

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
  const { t: tCommon } = useTranslation('common')
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const editorRef = useRef<MarkdownEditorRef | null>(null)

  const upsertNode = useTreeStore((s) => s.upsertNode)
  const openAcl = useDrawersStore((s) => s.openAcl)
  const openHistory = useDrawersStore((s) => s.openHistory)
  const openShare = useDrawersStore((s) => s.openShare)
  const openApprovals = useDrawersStore((s) => s.openApprovals)
  const isBookmarked = useFavoritesStore((s) => s.isBookmarked(space.spaceId, node.nodeId))
  const toggleBookmark = useFavoritesStore((s) => s.toggleBookmark)
  const tocPaneRoot = useLayoutPortalsStore((s) => s.tocPaneRoot)
  const promptStepUp = useStepUpStore((s) => s.promptStepUp)
  const approvalsEnabled = useSiteConfigStore((s) => s.config.features.approvalsEnabled)
  const retention = useSpaceRetentionStatus(space.spaceId)
  const queryClient = useQueryClient()

  const [loading, setLoading] = useState(true)
  const [doc, setDoc] = useState<TextContentPayload | null>(null)
  const [draft, setDraft] = useState('')
  const [changeNote, setChangeNote] = useState('')
  const [saving, setSaving] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)

  // Approval submission state (triggered manually or by spaces.approval_required)
  const [approvalModalOpen, setApprovalModalOpen] = useState(false)
  const [approvalTriggeredByPolicy, setApprovalTriggeredByPolicy] = useState(false)
  const [approvalProposedContent, setApprovalProposedContent] = useState('')

  // Conflict state
  const [conflictOpen, setConflictOpen] = useState(false)
  const [serverConflictContent, setServerConflictContent] = useState('')
  const [serverConflictVersion, setServerConflictVersion] = useState(1)

  // Unsaved leave guard & local draft recovery
  const [exitGuardOpen, setExitGuardOpen] = useState(false)
  const [recoverableDraft, setRecoverableDraft] = useState<LocalDraftRecord | null>(null)
  const [editorResetRev, setEditorResetRev] = useState(0)

  // Inline tags
  const [tags, setTags] = useState<string[]>(node.tags ?? [])
  const [tagDraft, setTagDraft] = useState('')
  const [savingTags, setSavingTags] = useState(false)

  const isEditing = searchParams.get('mode') === 'edit'
  const canEdit =
    doc !== null ? doc.canEdit : hasCapability(node.effectiveCapabilities, 'edit')
  const canDownload =
    doc !== null ? doc.canDownload : hasCapability(node.effectiveCapabilities, 'download')
  const canHistory = hasCapability(node.effectiveCapabilities, 'history_view')
  const canShare = hasCapability(node.effectiveCapabilities, 'share')
  const canManageAcl = hasCapability(node.effectiveCapabilities, 'manage_acl')
  const canCreateSibling = hasCapability(space.effectiveCapabilities, 'create')

  const backlinksQ = useQuery({
    queryKey: ['node-backlinks', space.spaceId, node.nodeId],
    queryFn: ({ signal }) => linksAPI.listNodeBacklinks(space.spaceId, node.nodeId, signal),
    enabled: Boolean(space.spaceId && node.nodeId),
    staleTime: 30_000,
    retry: false,
  })

  const outgoingLinksQ = useQuery({
    queryKey: ['node-outgoing-links', space.spaceId, node.nodeId],
    queryFn: ({ signal }) => linksAPI.listNodeOutgoingLinks(space.spaceId, node.nodeId, signal),
    enabled: Boolean(space.spaceId && node.nodeId),
    staleTime: 30_000,
    retry: false,
  })

  const backlinks = backlinksQ.data ?? []
  const outgoingLinks = outgoingLinksQ.data ?? []

  const isDirty = Boolean(isEditing && doc && draft !== doc.content)
  useExternalUnloadBlocker(isDirty)

  useEffect(() => {
    setTags(node.tags ?? [])
  }, [node.nodeId, node.tags])

  const loadContent = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true)
      setLoadError(null)
      try {
        const data = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId, { signal })
        if (signal?.aborted) return
        setDoc(data)
        setDraft(data.content)
        const saved = await loadLocalDraft(space.spaceId, node.nodeId)
        if (!signal?.aborted) {
          if (saved && saved.content !== data.content) {
            setRecoverableDraft(saved)
          } else {
            setRecoverableDraft(null)
          }
        }
      } catch (err) {
        if (signal?.aborted) return
        setLoadError(mapApiError(err, t('common.unknownError')).message)
      } finally {
        if (!signal?.aborted) {
          setLoading(false)
        }
      }
    },
    [space.spaceId, node.nodeId, t],
  )

  useEffect(() => {
    const controller = new AbortController()
    void loadContent(controller.signal)
    return () => controller.abort()
  }, [loadContent, node.currentVersionNo])

  const enterEdit = () => {
    if (!canEdit) return
    setSearchParams({ mode: 'edit' })
  }

  const requestExitEdit = () => {
    if (isDirty) {
      setExitGuardOpen(true)
      return
    }
    setSearchParams({})
  }

  // Autosave dirty draft locally to IndexedDB (with localStorage fallback)
  useEffect(() => {
    if (!isEditing || !doc || draft === doc.content) return
    const timer = window.setTimeout(() => {
      void saveLocalDraft(space.spaceId, node.nodeId, doc.versionNo, draft)
    }, 1000)
    return () => window.clearTimeout(timer)
  }, [isEditing, doc, draft, space.spaceId, node.nodeId])

  const restoreRecoveredDraft = () => {
    if (!recoverableDraft) return
    setDraft(recoverableDraft.content)
    setRecoverableDraft(null)
    setEditorResetRev((r) => r + 1)
    toast.success(t('viewer.draftRestored'))
  }

  const discardRecoveredDraft = () => {
    setRecoverableDraft(null)
    void clearLocalDraft(space.spaceId, node.nodeId)
  }

  const confirmExitEdit = () => {
    setExitGuardOpen(false)
    if (doc) setDraft(doc.content)
    setRecoverableDraft(null)
    void clearLocalDraft(space.spaceId, node.nodeId)
    setSearchParams({})
  }

  const handleSave = useCallback(
    async (forceOverwrite = false, overrideContent?: string) => {
      if (!doc) return
      const contentToSave = overrideContent ?? draft
      setSaving(true)
      try {
        let baseVersionNo = doc.versionNo
        if (forceOverwrite) {
          const fresh = await nodesAPI.getNode(space.spaceId, node.nodeId)
          baseVersionNo = fresh.currentVersionNo ?? doc.versionNo
        }
        const updated = await nodesAPI.updateFileContent(space.spaceId, node.nodeId, {
          baseVersionNo,
          content: contentToSave,
          mimeType: doc.mimeType,
          changeNote: changeNote.trim() || undefined,
        })
        upsertNode(updated)
        onNodeUpdated(updated)
        setDoc((prev) =>
          prev
            ? {
                ...prev,
                content: contentToSave,
                versionNo: updated.currentVersionNo ?? prev.versionNo + 1,
              }
            : prev,
        )
        setDraft(contentToSave)
        setChangeNote('')
        setConflictOpen(false)
        setRecoverableDraft(null)
        void clearLocalDraft(space.spaceId, node.nodeId)
        void queryClient.invalidateQueries({ queryKey: ['node-backlinks', space.spaceId] })
        void queryClient.invalidateQueries({
          queryKey: ['node-outgoing-links', space.spaceId, node.nodeId],
        })
        toast.success(
          t('viewer.savedToast', { version: updated.currentVersionNo ?? doc.versionNo + 1 }),
        )
        setSearchParams({})
      } catch (err) {
        if (isApprovalRequiredError(err)) {
          setApprovalProposedContent(contentToSave)
          setApprovalTriggeredByPolicy(true)
          setApprovalModalOpen(true)
          toast.info(mapApiError(err, t('errors.approvalRequired')).message)
        } else if (isConflictError(err)) {
          try {
            const latest = await nodesAPI.readNodeTextContent(space.spaceId, node.nodeId)
            setServerConflictContent(latest.content)
            setServerConflictVersion(latest.versionNo)
          } catch {
            setServerConflictContent(doc.content)
            setServerConflictVersion(doc.versionNo)
          }
          setConflictOpen(true)
        } else {
          toast.error(mapApiError(err, t('common.unknownError')).message)
        }
      } finally {
        setSaving(false)
      }
    },
    [
      doc,
      draft,
      space.spaceId,
      node.nodeId,
      changeNote,
      upsertNode,
      onNodeUpdated,
      setSearchParams,
      queryClient,
      t,
    ],
  )

  const handleCreateMissingPage = useCallback(
    async (rawTitle: string) => {
      const cleanTitle = rawTitle.trim()
      if (!cleanTitle) return
      const filename = sanitizeFilename(
        cleanTitle.includes('.') ? cleanTitle : `${cleanTitle}.md`,
      )
      try {
        const created = await nodesAPI.createFile(space.spaceId, {
          parentId: node.parentId || undefined,
          name: filename,
          content: `# ${cleanTitle}\n\n`,
          mimeType: 'text/markdown',
          changeNote: `Created from wikilink in ${node.name}`,
        })
        upsertNode(created)
        void queryClient.invalidateQueries({
          queryKey: ['node-outgoing-links', space.spaceId, node.nodeId],
        })
        toast.success(t('links.createdMissingPageToast', { name: created.name }))
        navigate(`/s/${space.spaceId}/node/${created.nodeId}?mode=edit`)
      } catch (err) {
        toast.error(mapApiError(err, t('common.unknownError')).message)
      }
    },
    [space.spaceId, node.parentId, node.name, node.nodeId, upsertNode, queryClient, navigate, t],
  )

  const handleSaveAsNewFile = async (newName: string, content: string) => {
    try {
      const created = await nodesAPI.createFile(space.spaceId, {
        parentId: node.parentId || undefined,
        name: newName,
        content,
        mimeType: doc?.mimeType,
        changeNote: changeNote.trim() || undefined,
      })
      upsertNode(created)
      toast.success(t('viewer.conflictSaveAsSuccess', { name: created.name }))
      navigate(`/s/${space.spaceId}/node/${created.nodeId}`)
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  // Ctrl+S / Cmd+S shortcut while editing
  useEffect(() => {
    if (!isEditing || !canEdit) return
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        if (!saving) {
          void handleSave(false)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [isEditing, canEdit, saving, handleSave])

  const handleDownload = async () => {
    try {
      const dl = await nodesAPI.createDownloadSession(space.spaceId, node.nodeId)
      window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
    } catch (err) {
      if (isStepUpRequiredError(err)) {
        const verified = await promptStepUp('download', node.nodeId)
        if (verified) {
          try {
            const dl = await nodesAPI.createDownloadSession(space.spaceId, node.nodeId)
            window.open(resolveApiUrl(dl.downloadUrl), '_blank', 'noopener,noreferrer')
          } catch (retryErr) {
            toast.error(mapApiError(retryErr).message)
          }
        }
        return
      }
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

  const persistTags = async (nextTags: string[]) => {
    setSavingTags(true)
    try {
      const updated = await nodesAPI.updateNode(space.spaceId, node.nodeId, { tags: nextTags })
      setTags(updated.tags ?? nextTags)
      upsertNode(updated)
      onNodeUpdated(updated)
      toast.success(t('viewer.tagsSaved'))
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSavingTags(false)
    }
  }

  const handleAddTag = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key !== 'Enter') return
    e.preventDefault()
    const clean = tagDraft.trim()
    if (!clean || tags.includes(clean)) {
      setTagDraft('')
      return
    }
    setTagDraft('')
    void persistTags([...tags, clean])
  }

  const isMd = doc ? isMarkdownFile(node.name, doc.mimeType) : false
  const tocEntries = useMemo(
    () => (isMd && !isEditing && doc ? extractTocEntries(doc.content) : []),
    [isMd, isEditing, doc],
  )
  const headingsSection = useHeadingsSection(tocEntries)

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

  const codeLang = getCodeLanguage(node.name, doc.mimeType)
  const editorLanguage: 'markdown' | 'json' | 'yaml' | 'plaintext' = isMd
    ? 'markdown'
    : codeLang === 'json'
      ? 'json'
      : codeLang === 'yaml'
        ? 'yaml'
        : 'plaintext'

  if (isEditing && canEdit) {
    return (
      <div className="flex h-[calc(100vh-4rem)] flex-col">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-background px-4 py-2.5">
          <div className="flex min-w-0 items-center gap-2">
            <span className="truncate font-semibold">{node.name}</span>
            <span className="rounded bg-muted-surface px-1.5 py-0.5 text-xs text-muted-foreground">
              {t('viewer.versionTag', { version: doc.versionNo })}
            </span>
            {isDirty && (
              <span className="h-2 w-2 rounded-full bg-amber-500" title="Unsaved changes" />
            )}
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
            {approvalsEnabled && (
              <Button
                size="sm"
                variant="outline"
                disabled={saving}
                onClick={() => {
                  setApprovalProposedContent(draft)
                  setApprovalTriggeredByPolicy(false)
                  setApprovalModalOpen(true)
                }}
                className="gap-1.5"
                data-testid="editor-submit-approval-btn"
              >
                <GitPullRequestDraft className="size-3.5" />
                <span>{t('approvals.submitForReviewBtn')}</span>
              </Button>
            )}
            <Button
              size="sm"
              variant="outline"
              onClick={requestExitEdit}
              className="gap-1"
              data-testid="editor-exit-btn"
            >
              <X className="size-3.5" />
              <span>{t('viewer.exitEdit')}</span>
            </Button>
          </div>
        </div>

        {recoverableDraft && (
          <div
            className="flex flex-wrap items-center justify-between gap-2 border-b bg-amber-500/10 px-4 py-2 text-xs text-amber-900 dark:text-amber-200"
            data-testid="editor-draft-recovery-banner"
          >
            <span>{t('viewer.draftFoundBanner')}</span>
            <div className="flex items-center gap-1.5">
              <Button size="sm" variant="secondary" className="h-7 text-xs" onClick={restoreRecoveredDraft}>
                {t('viewer.draftRestoreBtn')}
              </Button>
              <Button size="sm" variant="ghost" className="h-7 text-xs" onClick={discardRecoveredDraft}>
                {t('viewer.draftDiscardBtn')}
              </Button>
            </div>
          </div>
        )}

        <div className="min-h-0 flex-1 overflow-hidden">
          <Suspense
            fallback={
              <div className="flex h-full items-center justify-center text-muted-foreground">
                <Loader2 className="size-6 animate-spin" />
              </div>
            }
          >
            <MarkdownEditor
              ref={editorRef}
              key={`${node.nodeId}-${doc.versionNo}-${editorResetRev}`}
              initialValue={draft}
              onChange={setDraft}
              spaceId={space.spaceId}
              nodeId={node.nodeId}
              parentId={node.parentId}
              spaceFileLimit={space.maxFileSizeBytes}
              path={`s/${space.spaceId}/node/${node.nodeId}`}
              mode={isMd ? 'markdown' : 'code'}
              language={editorLanguage}
            />
          </Suspense>
        </div>

        <ConflictMergeModal
          open={conflictOpen}
          onOpenChange={setConflictOpen}
          filename={node.name}
          localDraft={draft}
          serverContent={serverConflictContent}
          serverVersionNo={serverConflictVersion}
          saving={saving}
          onDiscardAndReload={() => {
            setConflictOpen(false)
            void loadContent()
          }}
          onSaveMerged={async (mergedContent) => {
            await handleSave(true, mergedContent)
          }}
          onSaveAsNewFile={handleSaveAsNewFile}
        />

        <AlertDialog open={exitGuardOpen} onOpenChange={setExitGuardOpen}>
          <AlertDialogContent>
            <AlertDialogHeader>
              <AlertDialogTitle>{tCommon('unsavedChangesDialog.title')}</AlertDialogTitle>
              <AlertDialogDescription>
                {tCommon('unsavedChangesDialog.description')}
              </AlertDialogDescription>
            </AlertDialogHeader>
            <AlertDialogFooter>
              <AlertDialogCancel>{tCommon('unsavedChangesDialog.cancelButton')}</AlertDialogCancel>
              <AlertDialogAction onClick={confirmExitEdit}>
                {tCommon('unsavedChangesDialog.leaveAnywayButton')}
              </AlertDialogAction>
            </AlertDialogFooter>
          </AlertDialogContent>
        </AlertDialog>

        <SubmitApprovalModal
          open={approvalModalOpen}
          onOpenChange={setApprovalModalOpen}
          spaceId={space.spaceId}
          nodeId={node.nodeId}
          parentId={node.parentId}
          targetName={node.name}
          baseVersionNo={doc.versionNo}
          mimeType={doc.mimeType}
          proposedContent={approvalProposedContent || draft}
          initialChangeNote={changeNote}
          triggeredByPolicy={approvalTriggeredByPolicy}
          onSubmitted={() => {
            setChangeNote('')
            setRecoverableDraft(null)
            void clearLocalDraft(space.spaceId, node.nodeId)
            setSearchParams({})
          }}
        />
      </div>
    )
  }

  return (
    <div className="mx-auto w-full max-w-4xl space-y-5 px-4 py-6 sm:px-8">
      {tocPaneRoot &&
        createPortal(
          isMd && tocEntries.length > 0 ? (
            <div className="flex min-h-0 flex-1 flex-col">
              <TocSidePanel sections={[headingsSection]} />
              <BacklinksPanel
                currentSpaceId={space.spaceId}
                backlinks={backlinks}
                outgoingLinks={outgoingLinks}
                loading={backlinksQ.isLoading}
                onCreateMissingPage={canCreateSibling ? (title) => void handleCreateMissingPage(title) : undefined}
              />
            </div>
          ) : (
            <BacklinksPanel
              standalone
              currentSpaceId={space.spaceId}
              backlinks={backlinks}
              outgoingLinks={outgoingLinks}
              loading={backlinksQ.isLoading}
              onCreateMissingPage={canCreateSibling ? (title) => void handleCreateMissingPage(title) : undefined}
            />
          ),
          tocPaneRoot,
        )}

      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-4">
        <div className="space-y-1.5">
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
            <RetentionBadges status={retention.status} />
          </div>
          {(tags.length > 0 || canEdit) && (
            <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
              <Tag className="size-3.5 text-muted-foreground" />
              {tags.map((tag) => (
                <span
                  key={tag}
                  className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs"
                >
                  #{tag}
                  {canEdit && (
                    <button
                      type="button"
                      disabled={savingTags}
                      onClick={() => void persistTags(tags.filter((x) => x !== tag))}
                      className="text-muted-foreground hover:text-destructive"
                      aria-label={`Remove ${tag}`}
                    >
                      <X className="size-3" />
                    </button>
                  )}
                </span>
              ))}
              {canEdit && (
                <Input
                  value={tagDraft}
                  onChange={(e) => setTagDraft(e.target.value)}
                  onKeyDown={handleAddTag}
                  placeholder={t('viewer.addTagPlaceholder')}
                  disabled={savingTags}
                  className="h-6 w-36 text-xs px-2"
                />
              )}
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {isMd && tocEntries.length > 0 && (
            <div className="xl:hidden" data-testid="doc-mobile-toc">
              <TocDropdownButton sections={[headingsSection]} />
            </div>
          )}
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
          {approvalsEnabled && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => openApprovals(space.spaceId, 'space')}
              className="gap-1.5"
              data-testid="doc-approvals-btn"
            >
              <CheckSquare className="size-3.5" />
              <span>{t('nav.approvals')}</span>
            </Button>
          )}
        </div>
      </div>

      <DocumentMetadataBar
        spaceId={space.spaceId}
        node={node}
        canEdit={canEdit}
        onNodeUpdated={onNodeUpdated}
      />

      <WatermarkShield
        enabled={Boolean(doc.watermarkEnabled)}
        watermarkText={doc.watermarkText}
        disableDownload={!canDownload}
      >
        {isMd ? (
          <div className="page-viewer__content min-h-[300px] rounded-xl border bg-card/40 p-6 sm:p-8">
            <MarkdownPreview
              content={doc.content}
              path={`s/${space.spaceId}/node/${node.nodeId}`}
              showToc={false}
              enableHeadlineLinks={false}
              outgoingLinks={outgoingLinks}
              onCreateMissingPage={canCreateSibling ? (title) => void handleCreateMissingPage(title) : undefined}
            />
          </div>
        ) : (
          <StructuredTextPreview
            name={node.name}
            mimeType={doc.mimeType}
            content={doc.content}
          />
        )}
      </WatermarkShield>

      <BacklinksPanel
        inline
        currentSpaceId={space.spaceId}
        backlinks={backlinks}
        outgoingLinks={outgoingLinks}
        loading={backlinksQ.isLoading}
        onCreateMissingPage={canCreateSibling ? (title) => void handleCreateMissingPage(title) : undefined}
      />
    </div>
  )
}
