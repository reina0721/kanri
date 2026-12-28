'use client'

import './i18n'
import { useEffect, useMemo, useState } from 'react'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  Check,
  CheckSquare,
  ChevronLeft,
  ChevronRight,
  Columns2,
  Copy,
  Download,
  FolderInput,
  GitPullRequestDraft,
  History,
  Info,
  Loader2,
  Lock,
  LockKeyhole,
  MessageSquare,
  MoreHorizontal,
  PanelLeftOpen,
  Pencil,
  Share2,
  Shield,
  ShieldAlert,
  SlidersHorizontal,
  Sparkles,
  Star,
  Trash2,
  X,
} from 'lucide-react'
import { FileSuiteIcon, inferSuiteKind } from '@/components/shell/FileSuiteIcon'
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
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { nodesAPI, workspaceAPI } from '@/lib/api'
import { resolveApiUrl } from '@/lib/api/client'
import { mapApiError } from '@/lib/api/errors'
import { cn, validateWindowsFilename } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { useWorkspaceTabsStore } from '@/features/shell-power/tabsStore'
import { useEffectiveTabStripMode } from '@/features/shell-power/tabStripMode'
import {
  createControlledDownloadSession,
  listNodeComments,
  listSpaceApprovals,
  patchNodeMetadata,
} from './api'
import { AclPermissionsDrawer } from './AclPermissionsDrawer'
import { ApprovalsPanel } from './ApprovalsPanel'
import { BacklinksAndPropertiesPanel } from './BacklinksAndPropertiesPanel'
import { CommentsPanel } from './CommentsPanel'
import { DocumentMetadataBar } from './DocumentMetadataBar'
import { FolderPickerDialog } from './FolderPickerDialog'
import { HistoryAndDiffPanel } from './HistoryAndDiffPanel'
import { LockBadgeBar } from './LockBadgeBar'
import { NodeAiCopilotPanel } from './NodeAiCopilotPanel'
import {
  NodeShellHeaderSlotProvider,
  useNodeShellHeaderSlot,
} from './NodeShellHeaderSlotContext'
import { RetentionBadges, useSpaceRetentionStatus } from './RetentionBadges'
import { ShareModal } from './ShareModal'
import { SubmitApprovalModal } from './SubmitApprovalModal'
import {
  getNodeVersionNo,
  hasCapability,
  type DockPanelTab,
  type NodeLock,
  type Space,
  type SpaceNode,
} from './types'

export interface NodeCollaborationShellProps {
  spaceId: string
  node: SpaceNode
  space?: Space
  onNodeUpdated?: (node: SpaceNode) => void
  onPreviewHistoricalVersion?: (versionNo: number) => void
  children: React.ReactNode
}

function useIsDesktopLg(): boolean {
  const [isDesktop, setIsDesktop] = useState(true)
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const mq = window.matchMedia('(min-width: 1024px)')
    const sync = () => setIsDesktop(mq.matches)
    sync()
    mq.addEventListener('change', sync)
    return () => mq.removeEventListener('change', sync)
  }, [])
  return isDesktop
}

export function NodeCollaborationShell(props: NodeCollaborationShellProps) {
  return (
    <NodeShellHeaderSlotProvider>
      <NodeCollaborationShellInner {...props} />
    </NodeShellHeaderSlotProvider>
  )
}

function NodeCollaborationShellInner({
  spaceId,
  node,
  space,
  onNodeUpdated,
  onPreviewHistoricalVersion,
  children,
}: NodeCollaborationShellProps) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()
  const isDesktop = useIsDesktopLg()
  const { stageActions, stageStatus } = useNodeShellHeaderSlot()

  const sidebarCollapsed = useWorkspaceUiStore((s) => s.sidebarCollapsed)
  const setSidebarCollapsed = useWorkspaceUiStore((s) => s.setSidebarCollapsed)
  const effectiveTabStripMode = useEffectiveTabStripMode(siteConfig?.portal?.workspaceTabStripMode)
  const showExpandSidebar = sidebarCollapsed && effectiveTabStripMode !== 'compact'

  const navIndex = useWorkspaceTabsStore((s) => s.navIndex)
  const navStackLen = useWorkspaceTabsStore((s) => s.navStack.length)
  const splitHref = useWorkspaceTabsStore((s) => s.splitHref)
  const canGoBack = navIndex > 0
  const canGoForward = navIndex >= 0 && navIndex < navStackLen - 1

  const [commentIdParam, setCommentIdParam] = useState<string | null>(null)
  const [activePanel, setActivePanel] = useState<DockPanelTab | null>(null)
  const [checkoutLockOpen, setCheckoutLockOpen] = useState(false)
  const [activeLock, setActiveLock] = useState<NodeLock | null>(null)
  const [showMetadataBar, setShowMetadataBar] = useState(false)

  useEffect(() => {
    if (typeof window === 'undefined') return
    const syncCommentParam = () => {
      const cid = new URLSearchParams(window.location.search).get('commentId')
      setCommentIdParam(cid)
      if (cid) setActivePanel('comments')
    }
    syncCommentParam()
    window.addEventListener('popstate', syncCommentParam)
    return () => window.removeEventListener('popstate', syncCommentParam)
  }, [node.nodeId])
  const [aclOpen, setAclOpen] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)
  const [moveOpen, setMoveOpen] = useState(false)
  const [copyOpen, setCopyOpen] = useState(false)
  const [approvalOpen, setApprovalOpen] = useState(false)
  const [trashOpen, setTrashOpen] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [downloading, setDownloading] = useState(false)

  // Inline rename state
  const [renaming, setRenaming] = useState(false)
  const [renameDraft, setRenameDraft] = useState(node.name)
  const [savingRename, setSavingRename] = useState(false)

  // Live badge counts
  const [openCommentsCount, setOpenCommentsCount] = useState(0)
  const [pendingApprovalsCount, setPendingApprovalsCount] = useState(0)

  useEffect(() => {
    setRenameDraft(node.name)
    setRenaming(false)
    setShowMetadataBar(false)
    setActiveLock(null)
  }, [node.nodeId, node.name])

  useEffect(() => {
    if (commentIdParam) {
      setActivePanel('comments')
    }
  }, [commentIdParam])

  const caps = node.effectiveCapabilities
  const unrestrictedFallback = !caps || caps.length === 0
  const canRenameMove = unrestrictedFallback || hasCapability(caps, 'rename_move')
  const canEdit = unrestrictedFallback || hasCapability(caps, 'edit')
  const canDownload = unrestrictedFallback || hasCapability(caps, 'download')
  const canShare = unrestrictedFallback || hasCapability(caps, 'share')
  const canManageAcl = unrestrictedFallback || hasCapability(caps, 'manage_acl')
  const canDelete = unrestrictedFallback || hasCapability(caps, 'delete')
  const canCreate = unrestrictedFallback || hasCapability(caps, 'create')

  const suiteKind = inferSuiteKind(node.name, node.kind, node.mimeType)
  const isDocumentLike =
    suiteKind === 'doc' ||
    suiteKind === 'bitable' ||
    suiteKind === 'sheet' ||
    suiteKind === 'form' ||
    suiteKind === 'whiteboard' ||
    suiteKind === 'mindnote'
  const locksEnabled = siteConfig.features.locksEnabled ?? true
  const rawVersionNo = getNodeVersionNo(node)
  const versionNo =
    node.kind === 'file' ? (rawVersionNo && rawVersionNo > 0 ? rawVersionNo : 1) : undefined

  // Parallel lightweight metadata queries
  const breadcrumbsQ = useQuery({
    queryKey: ['node', spaceId, node.nodeId, 'breadcrumbs'],
    queryFn: ({ signal }) => nodesAPI.getNodeBreadcrumbs(spaceId, node.nodeId, signal),
    enabled: Boolean(spaceId && node.nodeId),
    staleTime: 30_000,
  })

  const retentionQ = useSpaceRetentionStatus(spaceId)
  const retentionStatus = retentionQ.data ?? null
  const isRetentionProtected = Boolean(
    retentionStatus?.hasLegalHold || retentionStatus?.hasWorm,
  )

  const bookmarksQ = useQuery({
    queryKey: ['my-bookmarks'],
    queryFn: ({ signal }) => workspaceAPI.listBookmarks(signal),
    staleTime: 30_000,
    retry: false,
  })

  const isStarred = useMemo(
    () =>
      (bookmarksQ.data ?? []).some(
        (b) => b.spaceId === spaceId && b.nodeId === node.nodeId,
      ),
    [bookmarksQ.data, spaceId, node.nodeId],
  )
  const [togglingStar, setTogglingStar] = useState(false)

  // Preload unresolved comments count & pending approvals count for top-bar badges
  const commentsCountQ = useQuery({
    queryKey: ['node-comments', spaceId, node.nodeId],
    queryFn: ({ signal }) =>
      listNodeComments(spaceId, node.nodeId, { page: 1, pageSize: 100, signal }),
    enabled: Boolean(spaceId && node.nodeId && siteConfig.features.commentsEnabled),
    staleTime: 20_000,
    retry: false,
  })

  useEffect(() => {
    const list = commentsCountQ.data?.items ?? []
    setOpenCommentsCount(
      list.filter((c) => !c.parentCommentId && c.status !== 'resolved').length,
    )
  }, [commentsCountQ.data])

  const approvalsCountQ = useQuery({
    queryKey: ['space-approvals', spaceId, node.nodeId, ''],
    queryFn: ({ signal }) =>
      listSpaceApprovals(spaceId, { nodeId: node.nodeId, page: 1, pageSize: 30, signal }),
    enabled: Boolean(spaceId && node.nodeId && siteConfig.features.approvalsEnabled),
    staleTime: 20_000,
    retry: false,
  })

  useEffect(() => {
    const list = approvalsCountQ.data?.items ?? []
    setPendingApprovalsCount(list.filter((r) => r.status === 'pending').length)
  }, [approvalsCountQ.data])

  const togglePanel = (tab: DockPanelTab) => {
    setActivePanel((prev) => (prev === tab ? null : tab))
  }

  const handleToggleBookmark = async () => {
    if (togglingStar) return
    setTogglingStar(true)
    try {
      if (isStarred) {
        await workspaceAPI.removeBookmark(spaceId, node.nodeId)
        toast.success(t('collabShell.unstarredToast'))
      } else {
        await workspaceAPI.addBookmark(spaceId, node.nodeId)
        toast.success(t('collabShell.starredToast'))
      }
      await queryClient.invalidateQueries({ queryKey: ['my-bookmarks'] })
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setTogglingStar(false)
    }
  }

  const commitInlineRename = async () => {
    const trimmed = renameDraft.trim()
    if (!trimmed || trimmed === node.name) {
      setRenameDraft(node.name)
      setRenaming(false)
      return
    }
    const errKey = validateWindowsFilename(trimmed)
    if (errKey) {
      toast.error(t(`tree.filenameError.${errKey}`))
      return
    }
    setSavingRename(true)
    try {
      const updated = await patchNodeMetadata(spaceId, node.nodeId, { name: trimmed })
      setRenaming(false)
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId] })
      void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      void queryClient.invalidateQueries({ queryKey: ['my-bookmarks'] })
      onNodeUpdated?.(updated)
      toast.success(t('collabShell.renamedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      setRenameDraft(node.name)
    } finally {
      setSavingRename(false)
    }
  }

  const handleControlledDownload = async () => {
    if (downloading || node.kind !== 'file') return
    setDownloading(true)
    try {
      const session = await createControlledDownloadSession(spaceId, node.nodeId)
      const targetUrl = session.downloadUrl || session.url
      if (!targetUrl) {
        throw new Error(t('viewer.streamDenied'))
      }
      window.open(resolveApiUrl(targetUrl), '_blank', 'noopener,noreferrer')
      toast.success(t('collabShell.downloadStarted'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDownloading(false)
    }
  }

  const handleMoveConfirm = async (targetParentId: string) => {
    try {
      const updated = await patchNodeMetadata(spaceId, node.nodeId, {
        parentId: targetParentId,
      })
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId] })
      void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      onNodeUpdated?.(updated)
      toast.success(t('collabShell.movedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      throw err
    }
  }

  const handleCopyConfirm = async (targetParentId: string, copyName?: string) => {
    try {
      const created = await nodesAPI.copyNode(spaceId, node.nodeId, {
        targetParentId: targetParentId || undefined,
        name: copyName || undefined,
      })
      void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      toast.success(t('collabShell.copiedToast'))
      if (created?.nodeId) {
        router.push(`/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(created.nodeId)}`)
      }
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      throw err
    }
  }

  const handleMoveToTrash = async () => {
    if (deleting) return
    setDeleting(true)
    try {
      await nodesAPI.deleteNodeToTrash(spaceId, node.nodeId)
      setTrashOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['node', spaceId, node.nodeId] })
      void queryClient.invalidateQueries({ queryKey: ['tree', spaceId] })
      void queryClient.invalidateQueries({ queryKey: ['trash', spaceId] })
      void queryClient.invalidateQueries({ queryKey: ['space', spaceId, 'usage'] })
      void queryClient.invalidateQueries({ queryKey: ['my-bookmarks'] })
      toast.success(
        t('viewer.deletedWithRetention', {
          name: node.name,
          days: space?.trashRetentionDays || 30,
        }),
        {
          action: {
            label: t('viewer.viewTrash'),
            onClick: () => router.push(`/s/${encodeURIComponent(spaceId)}/trash`),
          },
        },
      )
      router.push(`/s/${encodeURIComponent(spaceId)}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setDeleting(false)
    }
  }

  const panelTabs: Array<{
    id: DockPanelTab
    label: string
    icon: React.ComponentType<{ className?: string }>
    badge?: number
    hidden?: boolean
  }> = [
    {
      id: 'comments',
      label: t('collabShell.panelComments'),
      icon: MessageSquare,
      badge: openCommentsCount > 0 ? openCommentsCount : undefined,
      hidden: !siteConfig.features.commentsEnabled,
    },
    {
      id: 'history',
      label: t('collabShell.panelHistory'),
      icon: History,
      hidden: node.kind !== 'file',
    },
    {
      id: 'approvals',
      label: t('collabShell.panelApprovals'),
      icon: CheckSquare,
      badge: pendingApprovalsCount > 0 ? pendingApprovalsCount : undefined,
      hidden: !siteConfig.features.approvalsEnabled,
    },
    {
      id: 'info',
      label: t('collabShell.panelInfo'),
      icon: Info,
    },
    {
      id: 'ai',
      label: t('collabShell.panelAi'),
      icon: Sparkles,
      hidden: !siteConfig.ai.enabled,
    },
  ]

  const visiblePanelTabs = panelTabs.filter((tab) => !tab.hidden)
  const activeTabMeta = visiblePanelTabs.find((tab) => tab.id === activePanel)

  const renderInspectorBody = () => {
    if (!activePanel) return null
    switch (activePanel) {
      case 'comments':
        return (
          <CommentsPanel
            spaceId={spaceId}
            node={node}
            highlightCommentId={commentIdParam}
            onOpenCountChange={setOpenCommentsCount}
          />
        )
      case 'history':
        return (
          <HistoryAndDiffPanel
            spaceId={spaceId}
            node={node}
            onPreviewHistoricalVersion={onPreviewHistoricalVersion}
            onNodeUpdated={onNodeUpdated}
          />
        )
      case 'approvals':
        return (
          <ApprovalsPanel
            spaceId={spaceId}
            node={node}
            onPendingCountChange={setPendingApprovalsCount}
          />
        )
      case 'info':
        return <BacklinksAndPropertiesPanel spaceId={spaceId} node={node} />
      case 'ai':
        return (
          <NodeAiCopilotPanel
            spaceId={spaceId}
            node={node}
            onNodeUpdated={onNodeUpdated}
          />
        )
      default:
        return null
    }
  }

  const handleGoBack = () => {
    const target = useWorkspaceTabsStore.getState().goBack()
    if (target) router.push(target)
  }

  const handleGoForward = () => {
    const target = useWorkspaceTabsStore.getState().goForward()
    if (target) router.push(target)
  }

  const handleToggleSplit = () => {
    const store = useWorkspaceTabsStore.getState()
    if (store.splitHref) {
      store.closeSplit()
    } else {
      const currentHref = `/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(node.nodeId)}`
      const otherTab = [...store.tabs]
        .filter((tb) => tb.canonicalPath !== currentHref)
        .sort((a, b) => b.lastVisitedAt - a.lastVisitedAt)[0]
      store.openInSplit(otherTab?.href ?? currentHref)
    }
  }

  const ancestorBreadcrumbs = useMemo(
    () => (breadcrumbsQ.data ?? []).filter((bc) => bc.nodeId !== node.nodeId),
    [breadcrumbsQ.data, node.nodeId],
  )

  return (
    <div
      className="flex h-full min-h-[calc(100dvh-3.5rem)] w-full flex-col bg-background"
      data-testid="node-collaboration-shell"
    >
      {/* Unified 48px (h-12) Feishu × Notion Single Topbar */}
      <header className="sticky top-0 z-20 flex h-12 shrink-0 items-center justify-between gap-2 border-b border-border/60 bg-background/95 px-3 backdrop-blur-sm sm:px-4 print:hidden">
        {/* Left Cluster: Expand Sidebar + Back/Forward + Single-line Breadcrumb & Title + Inline Status + Conditional Pills */}
        <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-hidden">
          {showExpandSidebar && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7 shrink-0 text-muted-foreground hover:text-foreground"
                  onClick={() => setSidebarCollapsed(false)}
                  aria-label={t('shellPower.tabs.expandSidebar')}
                  data-testid="topbar-expand-sidebar-btn"
                >
                  <PanelLeftOpen className="size-4" />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="bottom">{t('shellPower.tabs.expandSidebar')}</TooltipContent>
            </Tooltip>
          )}

          {/* Back / Forward navigation buttons */}
          <div className="flex shrink-0 items-center gap-0.5">
            <Button
              type="button"
              size="icon"
              variant="ghost"
              disabled={!canGoBack}
              onClick={handleGoBack}
              title={`${t('collabShell.navBack')} (Alt+←)`}
              aria-label={t('collabShell.navBack')}
              data-testid="topbar-nav-back-btn"
              className="size-7 text-muted-foreground hover:text-foreground disabled:opacity-30"
            >
              <ChevronLeft className="size-4" />
            </Button>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              disabled={!canGoForward}
              onClick={handleGoForward}
              title={`${t('collabShell.navForward')} (Alt+→)`}
              aria-label={t('collabShell.navForward')}
              data-testid="topbar-nav-forward-btn"
              className="size-7 text-muted-foreground hover:text-foreground disabled:opacity-30"
            >
              <ChevronRight className="size-4" />
            </Button>
          </div>

          {/* Single-line Breadcrumbs + Suite Icon + Inline-Editable Title */}
          <nav
            aria-label={t('collabShell.breadcrumbAria')}
            className="flex min-w-0 flex-1 items-center gap-1 overflow-hidden text-xs"
          >
            <Link
              href={`/s/${encodeURIComponent(spaceId)}`}
              className="hidden max-w-[110px] shrink truncate text-muted-foreground transition-colors hover:text-foreground xl:inline"
            >
              {space?.name || t('shell.quickLinks.overview')}
            </Link>
            {ancestorBreadcrumbs.map((bc) => (
              <span key={bc.nodeId} className="hidden items-center gap-1 xl:flex">
                <ChevronRight className="size-3 shrink-0 text-muted-foreground/50" />
                <Link
                  href={`/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(bc.nodeId)}`}
                  className="max-w-[100px] truncate text-muted-foreground transition-colors hover:text-foreground"
                >
                  {bc.name}
                </Link>
              </span>
            ))}
            <ChevronRight className="hidden size-3 shrink-0 text-muted-foreground/50 xl:inline" />

            <div className="flex min-w-0 items-center gap-1.5">
              <FileSuiteIcon
                name={node.name}
                kind={node.kind}
                mimeType={node.mimeType}
                className="size-4 shrink-0"
              />

              {renaming ? (
                <div className="flex items-center gap-1">
                  <Input
                    value={renameDraft}
                    disabled={savingRename}
                    onChange={(e) => setRenameDraft(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.nativeEvent.isComposing || e.keyCode === 229) return
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        void commitInlineRename()
                      } else if (e.key === 'Escape') {
                        setRenameDraft(node.name)
                        setRenaming(false)
                      }
                    }}
                    onBlur={() => void commitInlineRename()}
                    className="h-7 w-44 text-sm font-semibold sm:w-56"
                    autoFocus
                    data-testid="node-inline-rename-input"
                  />
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    className="size-7"
                    disabled={savingRename}
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => void commitInlineRename()}
                    aria-label={t('common.save')}
                  >
                    {savingRename ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Check className="size-3.5 text-emerald-600" />
                    )}
                  </Button>
                </div>
              ) : canRenameMove ? (
                <button
                  type="button"
                  onClick={() => {
                    setRenameDraft(node.name)
                    setRenaming(true)
                  }}
                  title={t('collabShell.renameHint')}
                  className="group inline-flex min-w-0 max-w-[260px] items-center gap-1 rounded-md px-1 py-0.5 text-left transition-colors hover:bg-muted/70 cursor-pointer"
                  data-testid="node-title-rename-btn"
                >
                  <h1 className="truncate text-sm font-semibold tracking-tight text-foreground">
                    {node.name}
                  </h1>
                  <Pencil className="size-3 shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100" />
                </button>
              ) : (
                <h1 className="max-w-[260px] truncate text-sm font-semibold tracking-tight text-foreground">
                  {node.name}
                </h1>
              )}
            </div>
          </nav>

          {/* Inline Stage Status (e.g. saved v10 / saving... / live collab avatars) */}
          {stageStatus && (
            <div className="hidden shrink-0 items-center 2xl:flex" data-testid="topbar-stage-status">
              {stageStatus}
            </div>
          )}

          {/* Conditional Status Pills (ONLY when active!) */}
          {node.kind === 'file' && locksEnabled && (
            <LockBadgeBar
              spaceId={spaceId}
              nodeId={node.nodeId}
              canEdit={canEdit}
              canManageAcl={canManageAcl}
              variant="topbar-pill"
              checkoutOpen={checkoutLockOpen}
              onCheckoutOpenChange={setCheckoutLockOpen}
              onLockChanged={setActiveLock}
            />
          )}

          {!canEdit && (
            <span
              className="inline-flex h-5 shrink-0 items-center gap-1 rounded-full bg-muted px-2 text-[11px] font-medium text-muted-foreground"
              data-testid="topbar-readonly-pill"
            >
              <Lock className="size-3" />
              <span>{t('collabShell.readOnlyBadge')}</span>
            </span>
          )}

          <RetentionBadges status={retentionStatus} compact />
        </div>

        {/* Right Cluster: Projected Stage Actions + Universal Actions */}
        <div className="flex shrink-0 items-center gap-1">
          {stageActions && (
            <>
              <div className="flex items-center gap-1" data-testid="topbar-stage-actions">
                {stageActions}
              </div>
              <div className="mx-1 hidden h-4 w-px bg-border/70 sm:block" />
            </>
          )}

          {/* Share */}
          {canShare && (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2.5 text-xs"
              onClick={() => setShareOpen(true)}
              data-testid="node-share-btn"
            >
              <Share2 className="size-3.5" />
              <span className="hidden sm:inline">{t('collabShell.shareBtn')}</span>
            </Button>
          )}

          {/* Bookmark / Star */}
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="size-7"
                disabled={togglingStar}
                onClick={() => void handleToggleBookmark()}
                aria-label={isStarred ? t('viewer.unstar') : t('viewer.star')}
                data-testid="node-bookmark-btn"
              >
                <Star
                  className={cn(
                    'size-4 transition-colors',
                    isStarred ? 'fill-amber-400 text-amber-500' : 'text-muted-foreground',
                  )}
                />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{isStarred ? t('viewer.unstar') : t('viewer.star')}</TooltipContent>
          </Tooltip>

          {/* Comments drawer toggle */}
          {siteConfig.features.commentsEnabled && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  type="button"
                  size="icon"
                  variant={activePanel === 'comments' ? 'secondary' : 'ghost'}
                  className="relative size-7"
                  onClick={() => togglePanel('comments')}
                  aria-label={t('collabShell.panelComments')}
                  aria-pressed={activePanel === 'comments'}
                  data-testid="dock-toggle-comments"
                >
                  <MessageSquare className="size-4" />
                  {openCommentsCount > 0 && (
                    <span className="tabular-nums absolute -right-0.5 -top-0.5 flex h-3.5 min-w-3.5 items-center justify-center rounded-full bg-primary px-1 text-[9px] font-semibold text-primary-foreground">
                      {openCommentsCount > 99 ? '99+' : openCommentsCount}
                    </span>
                  )}
                </Button>
              </TooltipTrigger>
              <TooltipContent>{t('collabShell.panelComments')}</TooltipContent>
            </Tooltip>
          )}

          {/* AI Copilot toggle */}
          {siteConfig.ai.enabled && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  type="button"
                  size="icon"
                  variant={activePanel === 'ai' ? 'secondary' : 'ghost'}
                  className="size-7"
                  onClick={() => togglePanel('ai')}
                  aria-label={t('collabShell.panelAi')}
                  aria-pressed={activePanel === 'ai'}
                  data-testid="dock-toggle-ai"
                >
                  <Sparkles className="size-4" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>{t('collabShell.panelAi')}</TooltipContent>
            </Tooltip>
          )}

          {/* More Menu (Secondary & Governance Actions) */}
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="relative size-7"
                aria-label={t('collabShell.moreActions')}
                data-testid="node-more-menu-btn"
              >
                <MoreHorizontal className="size-4" />
                {pendingApprovalsCount > 0 && (
                  <span
                    aria-hidden="true"
                    className="absolute right-1 top-1 size-1.5 rounded-full bg-amber-500"
                  />
                )}
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-56">
              {node.kind === 'file' && locksEnabled && !activeLock && canEdit && (
                <DropdownMenuItem
                  onClick={() => setCheckoutLockOpen(true)}
                  data-testid="node-action-checkout-lock"
                >
                  <LockKeyhole className="size-4" />
                  <span>{t('collabShell.checkoutLock')}</span>
                </DropdownMenuItem>
              )}

              {node.kind === 'file' && (
                <DropdownMenuItem
                  onClick={() => togglePanel('history')}
                  data-testid="dock-toggle-history"
                >
                  <History className="size-4" />
                  <span>{t('collabShell.panelHistory')}</span>
                  {versionNo !== undefined && (
                    <Badge variant="outline" className="ml-auto h-4 px-1 text-[10px] tabular-nums">
                      v{versionNo}
                    </Badge>
                  )}
                </DropdownMenuItem>
              )}

              {siteConfig.features.approvalsEnabled && (
                <DropdownMenuItem
                  onClick={() => togglePanel('approvals')}
                  data-testid="dock-toggle-approvals"
                >
                  <CheckSquare className="size-4" />
                  <span>{t('collabShell.panelApprovals')}</span>
                  {pendingApprovalsCount > 0 && (
                    <Badge variant="secondary" className="ml-auto h-4 px-1.5 text-[10px] tabular-nums">
                      {pendingApprovalsCount}
                    </Badge>
                  )}
                </DropdownMenuItem>
              )}

              {node.kind === 'file' && siteConfig.features.approvalsEnabled && (
                <DropdownMenuItem
                  onClick={() => setApprovalOpen(true)}
                  data-testid="node-action-submit-approval"
                >
                  <GitPullRequestDraft className="size-4" />
                  <span>{t('collabShell.submitApprovalBtn')}</span>
                </DropdownMenuItem>
              )}

              {canManageAcl && (
                <DropdownMenuItem
                  onClick={() => setAclOpen(true)}
                  data-testid="node-acl-btn"
                >
                  <Shield className="size-4" />
                  <span>{t('collabShell.permissionsBtn')}</span>
                </DropdownMenuItem>
              )}

              <DropdownMenuItem
                onClick={() => togglePanel('info')}
                data-testid="dock-toggle-info"
              >
                <Info className="size-4" />
                <span>{t('collabShell.panelInfo')}</span>
              </DropdownMenuItem>

              {isDocumentLike && (
                <DropdownMenuItem
                  onClick={() => setShowMetadataBar((prev) => !prev)}
                  data-testid="node-action-toggle-metadata"
                >
                  <SlidersHorizontal className="size-4" />
                  <span>
                    {showMetadataBar
                      ? t('collabShell.hideMetadataBar')
                      : t('collabShell.showMetadataBar')}
                  </span>
                </DropdownMenuItem>
              )}

              <DropdownMenuItem
                onClick={handleToggleSplit}
                data-testid="node-action-split"
              >
                <Columns2 className="size-4" />
                <span>
                  {splitHref
                    ? t('collabShell.closeSplitView')
                    : t('collabShell.toggleSplitView')}
                </span>
                <span className="ml-auto text-[10px] text-muted-foreground">Ctrl+\</span>
              </DropdownMenuItem>

              <DropdownMenuSeparator />

              {node.kind === 'file' && canDownload && (
                <DropdownMenuItem
                  disabled={downloading}
                  onClick={() => void handleControlledDownload()}
                  data-testid="node-action-download"
                >
                  <Download className="size-4" />
                  <span>{t('viewer.download')}</span>
                </DropdownMenuItem>
              )}

              {canCreate && (
                <DropdownMenuItem
                  onClick={() => setCopyOpen(true)}
                  data-testid="node-action-copy"
                >
                  <Copy className="size-4" />
                  <span>{t('collabShell.copyNode')}</span>
                </DropdownMenuItem>
              )}

              {canRenameMove && (
                <DropdownMenuItem
                  onClick={() => setMoveOpen(true)}
                  data-testid="node-action-move"
                >
                  <FolderInput className="size-4" />
                  <span>{t('collabShell.moveNode')}</span>
                </DropdownMenuItem>
              )}

              {canDelete && (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    className="text-destructive focus:text-destructive"
                    onClick={() => setTrashOpen(true)}
                    data-testid="node-action-trash"
                  >
                    <Trash2 className="size-4" />
                    <span>{t('collabShell.moveToTrash')}</span>
                  </DropdownMenuItem>
                </>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </header>

      {/* Main Workspace + Non-Modal Docked Right Inspector */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Primary Content Column */}
        <div className="flex min-w-0 flex-1 flex-col overflow-y-auto">
          {/* Progressive Disclosure: DocumentMetadataBar ONLY for document-like suites when toggled */}
          {isDocumentLike && showMetadataBar && (
            <div className="px-4 pt-3 sm:px-6">
              <DocumentMetadataBar
                spaceId={spaceId}
                node={node}
                canEdit={canEdit}
                onNodeUpdated={onNodeUpdated}
              />
            </div>
          )}

          {/* Slot for Editor / Viewer / Folder Grid */}
          <div className="min-h-0 flex-1">{children}</div>
        </div>

        {/* Desktop Non-Modal Docked Right Inspector (360px–420px) */}
        {isDesktop && activePanel && (
          <aside
            aria-label={activeTabMeta?.label}
            className="flex w-[380px] xl:w-[410px] shrink-0 flex-col border-l border-border/80 bg-card/40"
            data-testid="desktop-right-inspector"
          >
            <div className="flex items-center justify-between gap-2 border-b px-3.5 py-2.5">
              <div className="flex items-center gap-2 text-sm font-semibold text-foreground">
                {activeTabMeta && <activeTabMeta.icon className="size-4 text-primary" />}
                <span>{activeTabMeta?.label}</span>
              </div>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="size-7 text-muted-foreground hover:text-foreground"
                onClick={() => setActivePanel(null)}
                aria-label={t('collabShell.closeInspector')}
                data-testid="close-right-inspector"
              >
                <X className="size-4" />
              </Button>
            </div>
            <div className="min-h-0 flex-1 overflow-hidden">{renderInspectorBody()}</div>
          </aside>
        )}
      </div>

      {/* Mobile Sheet Inspector */}
      {!isDesktop && (
        <Sheet open={Boolean(activePanel)} onOpenChange={(o) => !o && setActivePanel(null)}>
          <SheetContent
            side="right"
            className="flex h-full w-[92vw] max-w-md flex-col p-0"
            data-testid="mobile-right-inspector"
          >
            <SheetHeader className="pr-10">
              <SheetTitle className="flex items-center gap-2">
                {activeTabMeta && <activeTabMeta.icon className="size-4 text-primary" />}
                <span>{activeTabMeta?.label}</span>
              </SheetTitle>
            </SheetHeader>
            <div className="min-h-0 flex-1 overflow-hidden">{renderInspectorBody()}</div>
          </SheetContent>
        </Sheet>
      )}

      {/* Three-Plane ACL Drawer */}
      <AclPermissionsDrawer
        spaceId={spaceId}
        nodeId={node.nodeId}
        targetName={node.name}
        open={aclOpen}
        onOpenChange={setAclOpen}
      />

      {/* Controlled Share Modal */}
      <ShareModal
        spaceId={spaceId}
        node={node}
        open={shareOpen}
        onOpenChange={setShareOpen}
      />

      {/* Submit Approval Modal */}
      <SubmitApprovalModal
        open={approvalOpen}
        onOpenChange={setApprovalOpen}
        spaceId={spaceId}
        nodeId={node.nodeId}
        targetName={node.name}
        baseVersionNo={versionNo}
        mimeType={node.mimeType}
      />

      {/* Move Node Folder Picker */}
      <FolderPickerDialog
        open={moveOpen}
        onOpenChange={setMoveOpen}
        spaceId={spaceId}
        spaceName={space?.name}
        title={t('collabShell.moveNodeTitle')}
        description={t('collabShell.moveNodeDesc')}
        confirmLabel={t('common.move')}
        excludeNodeId={node.kind === 'folder' ? node.nodeId : undefined}
        initialTargetParentId={node.parentId || ''}
        onConfirm={(parentId) => handleMoveConfirm(parentId)}
      />

      {/* Copy Node Folder Picker */}
      <FolderPickerDialog
        open={copyOpen}
        onOpenChange={setCopyOpen}
        spaceId={spaceId}
        spaceName={space?.name}
        title={t('collabShell.copyNodeTitle')}
        description={t('collabShell.copyNodeDesc')}
        confirmLabel={t('common.copy')}
        initialTargetParentId={node.parentId || ''}
        showNameInput
        initialName={`${node.name} (copy)`}
        onConfirm={(parentId, copyName) => handleCopyConfirm(parentId, copyName)}
      />

      {/* Move to Trash Confirmation with Retention Warning */}
      <AlertDialog open={trashOpen} onOpenChange={setTrashOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('collabShell.trashConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('collabShell.trashConfirmDesc', { name: node.name })}
            </AlertDialogDescription>
          </AlertDialogHeader>

          {isRetentionProtected && (
            <div className="flex items-start gap-2 rounded-lg border border-red-500/40 bg-red-500/10 p-3 text-xs text-red-800 dark:text-red-200">
              <ShieldAlert className="mt-0.5 size-4 shrink-0" />
              <span>{t('collabShell.retentionDeleteWarning')}</span>
            </div>
          )}

          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleting || isRetentionProtected}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={() => void handleMoveToTrash()}
              data-testid="confirm-trash-btn"
            >
              {deleting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
              {t('collabShell.moveToTrash')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
