'use client'

import { useEffect, useMemo, useState } from 'react'
import { Link } from '@/lib/navigation'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  AtSign,
  Bell,
  Check,
  CheckCheck,
  CheckCircle2,
  Clock,
  ExternalLink,
  FileCheck2,
  FileDiff,
  Inbox,
  KeyRound,
  Loader2,
  PanelRightOpen,
  RefreshCw,
  ShieldAlert,
  User,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn, formatDateTime, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import {
  isSidePeekEnabled,
  openInSidePeekIfEnabled,
} from '@/features/shell-power/sidePeekStore'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ScrollArea } from '@/components/ui/scroll-area'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import './i18n'
import {
  approveAccessRequest,
  approveDocApproval,
  fetchAccessRequestsInbox,
  fetchApprovalDiff,
  fetchNotifications,
  fetchPendingApprovals,
  markAllNotificationsRead,
  markNotificationRead,
  rejectAccessRequest,
  rejectDocApproval,
  resolveDirectoryUsers,
  type AccessRequestItem,
  type AccessRequestTier,
  type ApprovalRequestItem,
  type NormalizedNotification,
} from './api'

type InboxCategory = 'all' | 'unread' | 'mentions' | 'approvals' | 'access_requests'

type UnifiedInboxEntry =
  | {
      key: string
      entryType: 'approval'
      createdAt: string
      isActionable: true
      isUnread: true
      data: ApprovalRequestItem
    }
  | {
      key: string
      entryType: 'access_request'
      createdAt: string
      isActionable: true
      isUnread: true
      data: AccessRequestItem
    }
  | {
      key: string
      entryType: 'notification'
      createdAt: string
      isActionable: false
      isUnread: boolean
      isMention: boolean
      data: NormalizedNotification
    }

const ACCESS_TIERS: AccessRequestTier[] = ['viewer', 'commenter', 'download', 'editor', 'manager']

function isMentionKind(kind: string): boolean {
  const lower = (kind || '').toLowerCase()
  return lower.includes('mention') || lower.includes('comment') || lower.includes('reply')
}

function tierLabelKey(tier: AccessRequestTier): string {
  switch (tier) {
    case 'viewer':
      return 'effAi.inbox.tierViewer'
    case 'commenter':
      return 'effAi.inbox.tierCommenter'
    case 'download':
      return 'effAi.inbox.tierDownload'
    case 'editor':
      return 'effAi.inbox.tierEditor'
    case 'manager':
      return 'effAi.inbox.tierManager'
  }
}

function computeExpiryIso(preset: string): string | undefined {
  const days = preset === '7d' ? 7 : preset === '30d' ? 30 : preset === '90d' ? 90 : 0
  if (days <= 0) return undefined
  return new Date(Date.now() + days * 24 * 60 * 60 * 1000).toISOString()
}

export function ActionableInboxView() {
  const { t, i18n } = useTranslation('kanri')
  const queryClient = useQueryClient()
  const { profile, settings, siteConfig } = useBootstrap()
  const setUnreadNotifications = useWorkspaceUiStore((s) => s.setUnreadNotifications)

  const sidePeekEnabled = isSidePeekEnabled(siteConfig)
  const preferSidePeek = Boolean((settings as { openInSidePeek?: boolean } | null)?.openInSidePeek)

  const triggerNodeSidePeek = (spaceId: string, nodeId: string, title?: string) => {
    openInSidePeekIfEnabled({
      spaceId,
      nodeId,
      title,
      siteConfig,
    })
  }

  const [category, setCategory] = useState<InboxCategory>('all')
  const [selectedKey, setSelectedKey] = useState<string | null>(null)
  const [mobilePeekOpen, setMobilePeekOpen] = useState(false)

  // Per-item draft state for Inspector controls
  const [tierDrafts, setTierDrafts] = useState<Record<string, AccessRequestTier>>({})
  const [expiryDrafts, setExpiryDrafts] = useState<Record<string, string>>({})
  const [noteDrafts, setNoteDrafts] = useState<Record<string, string>>({})

  // Stream 1: Notifications
  const notificationsQ = useQuery({
    queryKey: ['notifications', 'inbox'],
    queryFn: ({ signal }) => fetchNotifications({ page: 1, pageSize: 50, signal }),
  })

  // Stream 2: Pending Document Approvals
  const approvalsQ = useQuery({
    queryKey: ['approvals', 'inbox', 'pending'],
    queryFn: ({ signal }) =>
      fetchPendingApprovals({ role: 'pending_my_review', status: 'pending', pageSize: 50, signal }),
  })

  // Stream 3: Incoming Access Requests
  const accessRequestsQ = useQuery({
    queryKey: ['access-requests', 'inbox', 'pending'],
    queryFn: ({ signal }) =>
      fetchAccessRequestsInbox({ scope: 'review', status: 'pending', pageSize: 50, signal }),
  })

  const notifications = notificationsQ.data?.items ?? []
  const approvals = approvalsQ.data?.items ?? []
  const accessRequests = accessRequestsQ.data?.items ?? []
  const notifUnreadCount = notificationsQ.data?.unreadCount ?? notifications.filter((n) => !n.read).length

  // Sync unread count to workspace shell badge
  useEffect(() => {
    if (notificationsQ.data) {
      setUnreadNotifications(notifUnreadCount)
    }
  }, [notificationsQ.data, notifUnreadCount, setUnreadNotifications])

  // Resolve submitter / actor display names
  const accountIdsToResolve = useMemo(() => {
    const ids = new Set<string>()
    for (const a of approvals) {
      if (a.submitterAccountId) ids.add(a.submitterAccountId)
    }
    for (const r of accessRequests) {
      if (r.requesterAccountId && !r.requester?.nickname && !r.requester?.username) {
        ids.add(r.requesterAccountId)
      }
    }
    for (const n of notifications) {
      if (n.actorAccountId) ids.add(n.actorAccountId)
    }
    return Array.from(ids).sort()
  }, [approvals, accessRequests, notifications])

  const usersQ = useQuery({
    queryKey: ['users', 'resolve', accountIdsToResolve],
    queryFn: ({ signal }) => resolveDirectoryUsers(accountIdsToResolve, signal),
    enabled: accountIdsToResolve.length > 0,
    staleTime: 120_000,
  })
  const usersMap = usersQ.data ?? {}

  const resolveActorName = (accountId?: string, embedded?: { nickname?: string; username?: string }) => {
    if (embedded?.nickname) return embedded.nickname
    if (embedded?.username) return `@${embedded.username}`
    if (accountId && usersMap[accountId]) {
      const card = usersMap[accountId]
      return card.nickname || (card.username ? `@${card.username}` : accountId)
    }
    return accountId || t('effAi.common.unknownUser')
  }

  // Merge all 3 streams into a unified, sorted feed (pending actions + notifications)
  const allEntries = useMemo<UnifiedInboxEntry[]>(() => {
    const list: UnifiedInboxEntry[] = [
      ...approvals.map(
        (data): UnifiedInboxEntry => ({
          key: `approval:${data.requestId}`,
          entryType: 'approval',
          createdAt: data.createdAt,
          isActionable: true,
          isUnread: true,
          data,
        }),
      ),
      ...accessRequests.map(
        (data): UnifiedInboxEntry => ({
          key: `access:${data.requestId}`,
          entryType: 'access_request',
          createdAt: data.createdAt,
          isActionable: true,
          isUnread: true,
          data,
        }),
      ),
      ...notifications.map(
        (data): UnifiedInboxEntry => ({
          key: `notif:${data.notificationId}`,
          entryType: 'notification',
          createdAt: data.createdAt,
          isActionable: false,
          isUnread: !data.read,
          isMention: isMentionKind(data.kind),
          data,
        }),
      ),
    ]
    return list.sort((a, b) => {
      const ta = Date.parse(a.createdAt || '') || 0
      const tb = Date.parse(b.createdAt || '') || 0
      return tb - ta
    })
  }, [approvals, accessRequests, notifications])

  const counts = useMemo(() => {
    const mentions = allEntries.filter(
      (e) => e.entryType === 'notification' && e.isMention,
    ).length
    const unread = allEntries.filter((e) => e.isUnread).length
    return {
      all: allEntries.length,
      unread,
      mentions,
      approvals: approvals.length,
      access_requests: accessRequests.length,
    }
  }, [allEntries, approvals.length, accessRequests.length])

  const filteredEntries = useMemo(() => {
    switch (category) {
      case 'unread':
        return allEntries.filter((e) => e.isUnread)
      case 'mentions':
        return allEntries.filter((e) => e.entryType === 'notification' && e.isMention)
      case 'approvals':
        return allEntries.filter((e) => e.entryType === 'approval')
      case 'access_requests':
        return allEntries.filter((e) => e.entryType === 'access_request')
      default:
        return allEntries
    }
  }, [allEntries, category])

  const selectedEntry = useMemo(
    () =>
      filteredEntries.find((e) => e.key === selectedKey) ??
      allEntries.find((e) => e.key === selectedKey) ??
      null,
    [allEntries, filteredEntries, selectedKey],
  )

  // Live diff query when inspecting a Document Approval
  const selectedApproval =
    selectedEntry?.entryType === 'approval' ? selectedEntry.data : null

  const approvalDiffQ = useQuery({
    queryKey: [
      'approvals',
      'diff',
      selectedApproval?.spaceId,
      selectedApproval?.requestId,
    ],
    queryFn: ({ signal }) =>
      fetchApprovalDiff(selectedApproval!.spaceId, selectedApproval!.requestId, signal),
    enabled: Boolean(selectedApproval?.spaceId && selectedApproval?.requestId),
    retry: false,
  })

  // Mutations
  const markReadMut = useMutation({
    mutationFn: (notificationId: string) => markNotificationRead(notificationId),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['notifications'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const markAllReadMut = useMutation({
    mutationFn: () => markAllNotificationsRead(),
    onSuccess: () => {
      setUnreadNotifications(0)
      toast.success(t('effAi.inbox.markedAllReadToast'))
      void queryClient.invalidateQueries({ queryKey: ['notifications'] })
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const decideApprovalMut = useMutation({
    mutationFn: async (vars: {
      item: ApprovalRequestItem
      decision: 'approve' | 'reject'
      reviewNote?: string
    }) => {
      if (vars.decision === 'approve') {
        return approveDocApproval(vars.item.spaceId, vars.item.requestId, vars.reviewNote)
      }
      return rejectDocApproval(vars.item.spaceId, vars.item.requestId, vars.reviewNote)
    },
    onSuccess: (_data, vars) => {
      toast.success(
        vars.decision === 'approve'
          ? t('effAi.inbox.approvedToast')
          : t('effAi.inbox.rejectedToast'),
      )
      setSelectedKey(null)
      setMobilePeekOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['approvals'] })
      void queryClient.invalidateQueries({ queryKey: ['notifications'] })
      if (vars.decision === 'approve') {
        void queryClient.invalidateQueries({ queryKey: ['tree', vars.item.spaceId] })
        if (vars.item.nodeId) {
          void queryClient.invalidateQueries({
            queryKey: ['node', vars.item.spaceId, vars.item.nodeId],
          })
          void queryClient.invalidateQueries({
            queryKey: ['node-versions', vars.item.spaceId, vars.item.nodeId],
          })
        }
      }
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const decideAccessMut = useMutation({
    mutationFn: async (vars: {
      item: AccessRequestItem
      decision: 'approve' | 'reject'
      grantedTier?: AccessRequestTier
      expiresAt?: string
      reviewNote?: string
    }) => {
      if (vars.decision === 'approve') {
        return approveAccessRequest(vars.item.requestId, {
          grantedTier: vars.grantedTier,
          expiresAt: vars.expiresAt,
          reviewNote: vars.reviewNote?.trim() || undefined,
        })
      }
      return rejectAccessRequest(vars.item.requestId, {
        reviewNote: vars.reviewNote?.trim() || undefined,
      })
    },
    onSuccess: (_data, vars) => {
      toast.success(
        vars.decision === 'approve'
          ? t('effAi.inbox.approvedToast')
          : t('effAi.inbox.rejectedToast'),
      )
      setSelectedKey(null)
      setMobilePeekOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['access-requests'] })
      void queryClient.invalidateQueries({ queryKey: ['notifications'] })
      if (vars.decision === 'approve') {
        void queryClient.invalidateQueries({ queryKey: ['space', vars.item.spaceId] })
        if (vars.item.targetKind === 'node' && vars.item.targetId) {
          void queryClient.invalidateQueries({
            queryKey: ['node', vars.item.spaceId, vars.item.targetId],
          })
        }
      }
    },
    onError: (err) => toast.error(mapApiError(err).message),
  })

  const handleSelectEntry = (entry: UnifiedInboxEntry) => {
    setSelectedKey(entry.key)
    setMobilePeekOpen(true)
    if (entry.entryType === 'notification' && !entry.data.read) {
      markReadMut.mutate(entry.data.notificationId)
    }
  }

  const handleRefreshAll = () => {
    void Promise.all([
      notificationsQ.refetch(),
      approvalsQ.refetch(),
      accessRequestsQ.refetch(),
    ])
  }

  const isInitialLoading =
    notificationsQ.isLoading && approvalsQ.isLoading && accessRequestsQ.isLoading
  const isFetchingAny =
    notificationsQ.isFetching || approvalsQ.isFetching || accessRequestsQ.isFetching

  const pendingActionTotal = approvals.length + accessRequests.length

  const tabs: Array<{ id: InboxCategory; label: string; count: number }> = [
    { id: 'all', label: t('effAi.inbox.tabAll'), count: counts.all },
    { id: 'unread', label: t('effAi.inbox.tabUnread'), count: counts.unread },
    { id: 'mentions', label: t('effAi.inbox.tabMentions'), count: counts.mentions },
    { id: 'approvals', label: t('effAi.inbox.tabApprovals'), count: counts.approvals },
    {
      id: 'access_requests',
      label: t('effAi.inbox.tabAccessRequests'),
      count: counts.access_requests,
    },
  ]

  const renderInspectorBody = () => {
    if (!selectedEntry) {
      return (
        <div className="flex h-full min-h-[360px] flex-col items-center justify-center gap-2.5 p-8 text-center">
          <span className="flex size-12 items-center justify-center rounded-2xl bg-muted text-muted-foreground">
            <Inbox className="size-6" />
          </span>
          <p className="text-sm font-medium text-foreground">
            {t('effAi.inbox.selectPromptTitle')}
          </p>
          <p className="max-w-xs text-xs leading-relaxed text-muted-foreground">
            {t('effAi.inbox.selectPromptDesc')}
          </p>
        </div>
      )
    }

    if (selectedEntry.entryType === 'approval') {
      const appr = selectedEntry.data
      const isSelf = Boolean(profile?.accountId && appr.submitterAccountId === profile.accountId)
      const note = noteDrafts[selectedEntry.key] ?? ''
      const busy = decideApprovalMut.isPending
      const totalStages = appr.stages?.length ?? 0
      const currentStage = (appr.currentStageIndex ?? 0) + 1
      const diffLines = approvalDiffQ.data?.lines ?? []

      return (
        <div className="flex h-full flex-col" data-testid="inbox-inspector-approval">
          <div className="space-y-3 border-b p-5">
            <div className="flex items-start justify-between gap-2">
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant="warning" className="gap-1">
                  <FileCheck2 className="size-3" />
                  {t('effAi.inbox.typeApproval')}
                </Badge>
                {totalStages > 0 && (
                  <Badge variant="secondary" className="tabular-nums">
                    {t('effAi.inbox.stageProgress', {
                      current: Math.min(currentStage, totalStages),
                      total: totalStages,
                    })}
                  </Badge>
                )}
              </div>
              <span className="shrink-0 text-xs text-muted-foreground">
                {formatRelativeTime(appr.createdAt, i18n.language)}
              </span>
            </div>

            <div>
              <h2 className="text-base font-semibold leading-snug text-foreground">
                {appr.title || appr.targetName || appr.nodeName || appr.requestId}
              </h2>
              <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
                <span className="inline-flex items-center gap-1">
                  <User className="size-3.5" />
                  {t('effAi.inbox.submitterLabel')}: {resolveActorName(appr.submitterAccountId)}
                </span>
                {appr.spaceName && <span>· {appr.spaceName}</span>}
              </div>
            </div>

            {appr.changeNote && (
              <div className="rounded-lg border bg-muted/40 px-3 py-2 text-xs text-foreground">
                <span className="font-medium text-muted-foreground">
                  {t('effAi.inbox.changeNoteLabel')}:{' '}
                </span>
                {appr.changeNote}
              </div>
            )}

            {appr.nodeId && (
              <div className="flex flex-wrap items-center gap-1.5">
                {sidePeekEnabled && (
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    className="h-7 gap-1.5 text-xs"
                    data-testid="inbox-approval-side-peek"
                    onClick={() =>
                      triggerNodeSidePeek(
                        appr.spaceId,
                        appr.nodeId!,
                        appr.title || appr.targetName || appr.nodeName,
                      )
                    }
                  >
                    <PanelRightOpen className="size-3.5" />
                    <span>{t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}</span>
                  </Button>
                )}
                <Button variant="outline" size="sm" asChild className="h-7 gap-1.5 text-xs">
                  <Link
                    href={`/s/${encodeURIComponent(appr.spaceId)}/${encodeURIComponent(appr.nodeId)}`}
                    onClick={(e) => {
                      if (sidePeekEnabled && (e.shiftKey || preferSidePeek)) {
                        e.preventDefault()
                        triggerNodeSidePeek(
                          appr.spaceId,
                          appr.nodeId!,
                          appr.title || appr.targetName || appr.nodeName,
                        )
                      }
                    }}
                  >
                    <ExternalLink className="size-3.5" />
                    {t('effAi.common.openDoc')}
                  </Link>
                </Button>
              </div>
            )}
          </div>

          <ScrollArea className="flex-1 p-5">
            <div className="space-y-4">
              {/* Diff Preview */}
              <div className="space-y-2">
                <div className="flex items-center justify-between">
                  <h3 className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                    <FileDiff className="size-3.5" />
                    {t('effAi.inbox.diffTitle')}
                  </h3>
                  {typeof approvalDiffQ.data?.baseVersionNo === 'number' &&
                    approvalDiffQ.data.baseVersionNo > 0 && (
                      <span className="font-mono text-[11px] text-muted-foreground">
                        {t('effAi.inbox.diffBaseVersion', {
                          version: approvalDiffQ.data.baseVersionNo,
                        })}
                      </span>
                    )}
                </div>

                {approvalDiffQ.isLoading ? (
                  <div className="flex items-center gap-2 rounded-xl border bg-muted/30 px-3.5 py-6 text-xs text-muted-foreground">
                    <Loader2 className="size-4 animate-spin" />
                    <span>{t('effAi.inbox.diffLoading')}</span>
                  </div>
                ) : approvalDiffQ.isError ? (
                  <div className="rounded-xl border border-dashed px-3.5 py-5 text-xs text-muted-foreground">
                    {t('effAi.inbox.diffUnavailable')}
                  </div>
                ) : diffLines.length === 0 ? (
                  <div className="rounded-xl border border-dashed px-3.5 py-5 text-xs text-muted-foreground">
                    {t('effAi.inbox.diffNoChanges')}
                  </div>
                ) : (
                  <div className="max-h-64 overflow-auto rounded-xl border bg-muted/20 font-mono text-[11px] leading-relaxed">
                    {diffLines.slice(0, 120).map((line, idx) => {
                      const isAdd = line.op === 'insert' || line.op === 'add'
                      const isDel = line.op === 'delete' || line.op === 'del'
                      return (
                        <div
                          key={idx}
                          className={cn(
                            'flex gap-2 px-2.5 py-0.5 whitespace-pre-wrap break-all',
                            isAdd && 'bg-emerald-500/12 text-emerald-800 dark:text-emerald-300',
                            isDel && 'bg-rose-500/12 text-rose-800 dark:text-rose-300',
                          )}
                        >
                          <span className="w-6 shrink-0 select-none text-right text-[10px] text-muted-foreground/70 tabular-nums">
                            {isAdd ? line.newLine ?? '' : line.oldLine ?? ''}
                          </span>
                          <span className="w-3 shrink-0 select-none font-bold">
                            {isAdd ? '+' : isDel ? '-' : ' '}
                          </span>
                          <span className="min-w-0 flex-1">{line.text}</span>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>

              <Separator />

              {/* Review Note & Action */}
              <div className="space-y-2">
                <label className="text-xs font-medium text-foreground">
                  {t('effAi.inbox.reviewNoteLabel')}
                </label>
                <Textarea
                  value={note}
                  onChange={(e) =>
                    setNoteDrafts((prev) => ({ ...prev, [selectedEntry.key]: e.target.value }))
                  }
                  rows={3}
                  placeholder={t('effAi.inbox.reviewNotePlaceholder')}
                  className="text-xs"
                />
              </div>

              {isSelf && (
                <div className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 p-3 text-xs text-amber-800 dark:text-amber-300">
                  <ShieldAlert className="mt-0.5 size-4 shrink-0" />
                  <span>{t('effAi.inbox.selfApprovalHint')}</span>
                </div>
              )}
            </div>
          </ScrollArea>

          <div className="flex items-center justify-end gap-2 border-t bg-muted/20 px-5 py-3.5">
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() =>
                decideApprovalMut.mutate({ item: appr, decision: 'reject', reviewNote: note })
              }
              data-testid="inbox-inspector-reject-approval"
            >
              {busy ? <Loader2 className="size-3.5 animate-spin" /> : <X className="size-3.5" />}
              <span>{t('effAi.inbox.rejectBtn')}</span>
            </Button>
            <Button
              size="sm"
              disabled={busy || isSelf}
              onClick={() =>
                decideApprovalMut.mutate({ item: appr, decision: 'approve', reviewNote: note })
              }
              data-testid="inbox-inspector-approve-approval"
            >
              {busy ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Check className="size-3.5" />
              )}
              <span>{t('effAi.inbox.approveBtn')}</span>
            </Button>
          </div>
        </div>
      )
    }

    if (selectedEntry.entryType === 'access_request') {
      const req = selectedEntry.data
      const grantedTier = tierDrafts[req.requestId] ?? req.requestedTier
      const expiryPreset = expiryDrafts[req.requestId] ?? 'never'
      const note = noteDrafts[selectedEntry.key] ?? ''
      const busy = decideAccessMut.isPending
      const targetHref =
        req.targetKind === 'node' && req.targetId
          ? `/s/${encodeURIComponent(req.spaceId)}/${encodeURIComponent(req.targetId)}`
          : `/s/${encodeURIComponent(req.spaceId)}`

      return (
        <div className="flex h-full flex-col" data-testid="inbox-inspector-access">
          <div className="space-y-3 border-b p-5">
            <div className="flex items-start justify-between gap-2">
              <Badge variant="default" className="gap-1">
                <KeyRound className="size-3" />
                {t('effAi.inbox.typeAccessRequest')}
              </Badge>
              <span className="shrink-0 text-xs text-muted-foreground">
                {formatRelativeTime(req.createdAt, i18n.language)}
              </span>
            </div>

            <div>
              <h2 className="text-base font-semibold leading-snug text-foreground">
                {req.targetName || req.spaceName || req.targetId}
              </h2>
              <p className="mt-1 text-xs text-muted-foreground">
                {t('effAi.inbox.requesterLabel')}:{' '}
                <span className="font-medium text-foreground">
                  {resolveActorName(req.requesterAccountId, req.requester)}
                </span>
                {req.requester?.department ? ` · ${req.requester.department}` : ''}
              </p>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="secondary">
                {t('effAi.inbox.requestedTier')}: {t(tierLabelKey(req.requestedTier))}
              </Badge>
              {sidePeekEnabled && req.targetKind === 'node' && req.targetId && (
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  className="h-7 gap-1.5 text-xs"
                  data-testid="inbox-access-side-peek"
                  onClick={() =>
                    triggerNodeSidePeek(req.spaceId, req.targetId, req.targetName || req.targetId)
                  }
                >
                  <PanelRightOpen className="size-3.5" />
                  <span>{t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}</span>
                </Button>
              )}
              <Button variant="outline" size="sm" asChild className="h-7 gap-1.5 text-xs">
                <Link
                  href={targetHref}
                  onClick={(e) => {
                    if (
                      sidePeekEnabled &&
                      req.targetKind === 'node' &&
                      req.targetId &&
                      (e.shiftKey || preferSidePeek)
                    ) {
                      e.preventDefault()
                      triggerNodeSidePeek(req.spaceId, req.targetId, req.targetName || req.targetId)
                    }
                  }}
                >
                  <ExternalLink className="size-3.5" />
                  {req.targetKind === 'node'
                    ? t('effAi.common.openDoc')
                    : t('effAi.common.openSpace')}
                </Link>
              </Button>
            </div>
          </div>

          <ScrollArea className="flex-1 p-5">
            <div className="space-y-4">
              {req.reason && (
                <div className="rounded-xl border bg-muted/35 p-3.5">
                  <p className="text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                    {t('effAi.inbox.reasonLabel')}
                  </p>
                  <p className="mt-1 whitespace-pre-wrap text-sm text-foreground">{req.reason}</p>
                </div>
              )}

              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">
                  {t('effAi.inbox.grantTierLabel')}
                </label>
                <Select
                  value={grantedTier}
                  onValueChange={(v) =>
                    setTierDrafts((prev) => ({
                      ...prev,
                      [req.requestId]: v as AccessRequestTier,
                    }))
                  }
                >
                  <SelectTrigger data-testid="inbox-access-tier-select">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {ACCESS_TIERS.map((tier) => (
                      <SelectItem key={tier} value={tier}>
                        {t(tierLabelKey(tier))}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">
                  {t('effAi.inbox.grantExpiryLabel')}
                </label>
                <Select
                  value={expiryPreset}
                  onValueChange={(v) =>
                    setExpiryDrafts((prev) => ({ ...prev, [req.requestId]: v }))
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="never">{t('effAi.inbox.expiryNever')}</SelectItem>
                    <SelectItem value="7d">{t('effAi.inbox.expiry7d')}</SelectItem>
                    <SelectItem value="30d">{t('effAi.inbox.expiry30d')}</SelectItem>
                    <SelectItem value="90d">{t('effAi.inbox.expiry90d')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">
                  {t('effAi.inbox.reviewNoteLabel')}
                </label>
                <Textarea
                  value={note}
                  onChange={(e) =>
                    setNoteDrafts((prev) => ({ ...prev, [selectedEntry.key]: e.target.value }))
                  }
                  rows={3}
                  placeholder={t('effAi.inbox.reviewNotePlaceholder')}
                  className="text-xs"
                />
              </div>
            </div>
          </ScrollArea>

          <div className="flex items-center justify-end gap-2 border-t bg-muted/20 px-5 py-3.5">
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() =>
                decideAccessMut.mutate({ item: req, decision: 'reject', reviewNote: note })
              }
              data-testid="inbox-inspector-reject-access"
            >
              {busy ? <Loader2 className="size-3.5 animate-spin" /> : <X className="size-3.5" />}
              <span>{t('effAi.inbox.rejectBtn')}</span>
            </Button>
            <Button
              size="sm"
              disabled={busy}
              onClick={() =>
                decideAccessMut.mutate({
                  item: req,
                  decision: 'approve',
                  grantedTier,
                  expiresAt: computeExpiryIso(expiryPreset),
                  reviewNote: note,
                })
              }
              data-testid="inbox-inspector-approve-access"
            >
              {busy ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Check className="size-3.5" />
              )}
              <span>{t('effAi.inbox.approveBtn')}</span>
            </Button>
          </div>
        </div>
      )
    }

    // Notification Inspector
    const notif = selectedEntry.data
    const linkHref =
      notif.linkPath && notif.linkPath.startsWith('/')
        ? notif.linkPath
        : notif.spaceId && notif.nodeId
          ? `/s/${encodeURIComponent(notif.spaceId)}/${encodeURIComponent(notif.nodeId)}`
          : notif.spaceId
            ? `/s/${encodeURIComponent(notif.spaceId)}`
            : null

    return (
      <div className="flex h-full flex-col" data-testid="inbox-inspector-notification">
        <div className="space-y-3 border-b p-5">
          <div className="flex items-center justify-between gap-2">
            <Badge variant={selectedEntry.isMention ? 'default' : 'secondary'} className="gap-1">
              {selectedEntry.isMention ? (
                <AtSign className="size-3" />
              ) : (
                <Bell className="size-3" />
              )}
              {selectedEntry.isMention
                ? t('effAi.inbox.typeMention')
                : t('effAi.inbox.typeNotification')}
            </Badge>
            <span className="text-xs text-muted-foreground">
              {formatDateTime(notif.createdAt, i18n.language)}
            </span>
          </div>
          <h2 className="text-base font-semibold leading-snug text-foreground">{notif.title}</h2>
          {notif.actorAccountId && (
            <p className="text-xs text-muted-foreground">
              {resolveActorName(notif.actorAccountId)}
            </p>
          )}
        </div>

        <ScrollArea className="flex-1 p-5">
          <div className="space-y-4">
            {notif.body && (
              <p className="whitespace-pre-wrap text-sm leading-relaxed text-foreground">
                {notif.body}
              </p>
            )}
            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Clock className="size-3.5" />
              <span>{formatRelativeTime(notif.createdAt, i18n.language)}</span>
            </div>
          </div>
        </ScrollArea>

        <div className="flex items-center justify-between gap-2 border-t bg-muted/20 px-5 py-3.5">
          {!notif.read ? (
            <Button
              variant="ghost"
              size="sm"
              disabled={markReadMut.isPending}
              onClick={() => markReadMut.mutate(notif.notificationId)}
            >
              <Check className="size-3.5" />
              <span>{t('effAi.inbox.markRead')}</span>
            </Button>
          ) : (
            <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
              <CheckCircle2 className="size-3.5 text-emerald-600" />
              {t('common.saved')}
            </span>
          )}
          {linkHref && (
            <div className="flex items-center gap-1.5">
              {sidePeekEnabled && notif.spaceId && notif.nodeId && (
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  data-testid="inbox-notification-side-peek"
                  onClick={() =>
                    triggerNodeSidePeek(notif.spaceId!, notif.nodeId!, notif.title)
                  }
                >
                  <PanelRightOpen className="size-3.5" />
                  <span>{t('shell.sidePeek.open', { defaultValue: 'Side Peek' })}</span>
                </Button>
              )}
              <Button size="sm" asChild>
                <Link
                  href={linkHref}
                  onClick={(e) => {
                    if (
                      sidePeekEnabled &&
                      notif.spaceId &&
                      notif.nodeId &&
                      (e.shiftKey || preferSidePeek)
                    ) {
                      e.preventDefault()
                      triggerNodeSidePeek(notif.spaceId, notif.nodeId, notif.title)
                    }
                  }}
                >
                  <span>
                    {notif.nodeId ? t('effAi.common.openDoc') : t('effAi.common.openSpace')}
                  </span>
                  <ExternalLink className="size-3.5" />
                </Link>
              </Button>
            </div>
          )}
        </div>
      </div>
    )
  }

  return (
    <div
      className="mx-auto flex h-full max-w-7xl flex-col gap-4 px-4 py-5 sm:px-6 lg:px-8"
      data-testid="inbox-page"
    >
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
              <Inbox className="size-5 text-primary" />
              <span>{t('effAi.inbox.title')}</span>
            </h1>
            {pendingActionTotal > 0 && (
              <Badge variant="warning" className="tabular-nums">
                {t('effAi.inbox.pendingActionsBadge', { count: pendingActionTotal })}
              </Badge>
            )}
            {notifUnreadCount > 0 && (
              <Badge variant="secondary" className="tabular-nums">
                {t('effAi.inbox.unreadBadge', { count: notifUnreadCount })}
              </Badge>
            )}
          </div>
          <p className="text-sm text-muted-foreground">{t('effAi.inbox.subtitle')}</p>
        </div>

        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={handleRefreshAll}
            disabled={isFetchingAny}
            aria-label={t('effAi.common.refresh')}
          >
            <RefreshCw className={cn('size-3.5', isFetchingAny && 'animate-spin')} />
            <span className="hidden sm:inline">{t('effAi.common.refresh')}</span>
          </Button>
          {notifUnreadCount > 0 && (
            <Button
              variant="outline"
              size="sm"
              disabled={markAllReadMut.isPending}
              onClick={() => markAllReadMut.mutate()}
              data-testid="inbox-mark-all-read"
            >
              {markAllReadMut.isPending ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <CheckCheck className="size-3.5" />
              )}
              <span>{t('effAi.inbox.markAllRead')}</span>
            </Button>
          )}
        </div>
      </div>

      {/* Category Filter Tabs */}
      <div
        className="flex flex-wrap items-center gap-1.5 border-b pb-3"
        role="tablist"
        aria-label={t('effAi.inbox.title')}
      >
        {tabs.map((tab) => {
          const active = category === tab.id
          return (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setCategory(tab.id)}
              data-testid={`inbox-tab-${tab.id}`}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition-colors cursor-pointer',
                active
                  ? 'bg-primary text-primary-foreground shadow-xs'
                  : 'bg-muted/60 text-muted-foreground hover:bg-muted hover:text-foreground',
              )}
            >
              <span>{tab.label}</span>
              <span
                className={cn(
                  'rounded-full px-1.5 py-0.2 text-[11px] tabular-nums',
                  active
                    ? 'bg-primary-foreground/20 text-primary-foreground'
                    : 'bg-background text-muted-foreground',
                )}
              >
                {tab.count}
              </span>
            </button>
          )
        })}
      </div>

      {/* Split Workspace: Triage List + Side Peek Inspector */}
      <div className="grid min-h-0 flex-1 gap-4 lg:grid-cols-[minmax(0,1fr)_420px]">
        {/* Left List */}
        <div className="min-h-0 overflow-hidden rounded-xl border bg-card">
          {isInitialLoading ? (
            <div className="space-y-3 p-4">
              <Skeleton className="h-16 w-full rounded-lg" />
              <Skeleton className="h-16 w-full rounded-lg" />
              <Skeleton className="h-16 w-full rounded-lg" />
              <Skeleton className="h-16 w-full rounded-lg" />
            </div>
          ) : filteredEntries.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2.5 px-6 py-20 text-center">
              <span className="flex size-12 items-center justify-center rounded-2xl bg-emerald-500/10 text-emerald-600 dark:text-emerald-400">
                <CheckCircle2 className="size-6" />
              </span>
              <p className="text-sm font-semibold text-foreground">{t('effAi.inbox.emptyTitle')}</p>
              <p className="max-w-sm text-xs text-muted-foreground">
                {category === 'all'
                  ? t('effAi.inbox.emptyDesc')
                  : t('effAi.inbox.emptyFilterDesc')}
              </p>
              {category !== 'all' && (
                <Button variant="outline" size="sm" onClick={() => setCategory('all')}>
                  {t('effAi.common.clearFilters')}
                </Button>
              )}
            </div>
          ) : (
            <ScrollArea className="h-full max-h-[calc(100dvh-240px)]">
              <div className="divide-y">
                {filteredEntries.map((entry) => {
                  const isSelected = selectedEntry?.key === entry.key

                  if (entry.entryType === 'approval') {
                    const appr = entry.data
                    const isSelf = Boolean(
                      profile?.accountId && appr.submitterAccountId === profile.accountId,
                    )
                    return (
                      <div
                        key={entry.key}
                        className={cn(
                          'relative flex items-start gap-3 px-4 py-3.5 transition-colors hover:bg-muted/40',
                          isSelected && 'bg-accent/60',
                          !isSelected && 'bg-amber-500/[0.03]',
                        )}
                        data-testid={`inbox-item-${entry.key}`}
                      >
                        <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-amber-500/15 text-amber-700 dark:text-amber-300">
                          <FileCheck2 className="size-4" />
                        </span>
                        <button
                          type="button"
                          onClick={() => handleSelectEntry(entry)}
                          className="min-w-0 flex-1 text-left cursor-pointer"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <p className="truncate text-sm font-semibold text-foreground">
                              {appr.title || appr.targetName || appr.nodeName || appr.requestId}
                            </p>
                            <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">
                              {formatRelativeTime(appr.createdAt, i18n.language)}
                            </span>
                          </div>
                          <p className="mt-0.5 line-clamp-1 text-xs text-muted-foreground">
                            {appr.changeNote ||
                              `${resolveActorName(appr.submitterAccountId)}${appr.spaceName ? ` · ${appr.spaceName}` : ''}`}
                          </p>
                        </button>
                        <div className="flex shrink-0 items-center gap-1 self-center">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 px-2 text-xs"
                            disabled={decideApprovalMut.isPending}
                            onClick={() =>
                              decideApprovalMut.mutate({ item: appr, decision: 'reject' })
                            }
                            aria-label={t('effAi.inbox.rejectBtn')}
                          >
                            <X className="size-3.5" />
                          </Button>
                          <Button
                            size="sm"
                            className="h-7 px-2.5 text-xs"
                            disabled={decideApprovalMut.isPending || isSelf}
                            onClick={() =>
                              decideApprovalMut.mutate({ item: appr, decision: 'approve' })
                            }
                          >
                            <Check className="size-3.5" />
                            <span className="hidden sm:inline">{t('effAi.inbox.approveBtn')}</span>
                          </Button>
                        </div>
                      </div>
                    )
                  }

                  if (entry.entryType === 'access_request') {
                    const req = entry.data
                    const tier = tierDrafts[req.requestId] ?? req.requestedTier
                    return (
                      <div
                        key={entry.key}
                        className={cn(
                          'relative flex items-start gap-3 px-4 py-3.5 transition-colors hover:bg-muted/40',
                          isSelected && 'bg-accent/60',
                          !isSelected && 'bg-primary/[0.03]',
                        )}
                        data-testid={`inbox-item-${entry.key}`}
                      >
                        <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary/12 text-primary">
                          <KeyRound className="size-4" />
                        </span>
                        <button
                          type="button"
                          onClick={() => handleSelectEntry(entry)}
                          className="min-w-0 flex-1 text-left cursor-pointer"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <p className="truncate text-sm font-semibold text-foreground">
                              {resolveActorName(req.requesterAccountId, req.requester)} →{' '}
                              {req.targetName || req.spaceName || req.targetId}
                            </p>
                            <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">
                              {formatRelativeTime(req.createdAt, i18n.language)}
                            </span>
                          </div>
                          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                            <Badge variant="outline" className="h-5 px-1.5 text-[10px]">
                              {t(tierLabelKey(tier))}
                            </Badge>
                            {req.reason && <span className="line-clamp-1">{req.reason}</span>}
                          </div>
                        </button>
                        <div className="flex shrink-0 items-center gap-1 self-center">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 px-2 text-xs"
                            disabled={decideAccessMut.isPending}
                            onClick={() =>
                              decideAccessMut.mutate({ item: req, decision: 'reject' })
                            }
                            aria-label={t('effAi.inbox.rejectBtn')}
                          >
                            <X className="size-3.5" />
                          </Button>
                          <Button
                            size="sm"
                            className="h-7 px-2.5 text-xs"
                            disabled={decideAccessMut.isPending}
                            onClick={() =>
                              decideAccessMut.mutate({
                                item: req,
                                decision: 'approve',
                                grantedTier: tier,
                              })
                            }
                          >
                            <Check className="size-3.5" />
                            <span className="hidden sm:inline">{t('effAi.inbox.approveBtn')}</span>
                          </Button>
                        </div>
                      </div>
                    )
                  }

                  // Notification row
                  const notif = entry.data
                  return (
                    <div
                      key={entry.key}
                      className={cn(
                        'relative flex items-start gap-3 px-4 py-3.5 transition-colors hover:bg-muted/40',
                        isSelected && 'bg-accent/60',
                        !isSelected && !notif.read && 'bg-primary/[0.03]',
                      )}
                      data-testid={`inbox-item-${entry.key}`}
                    >
                      <span
                        className={cn(
                          'mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg',
                          entry.isMention
                            ? 'bg-violet-500/12 text-violet-600 dark:text-violet-300'
                            : 'bg-muted text-muted-foreground',
                        )}
                      >
                        {entry.isMention ? (
                          <AtSign className="size-4" />
                        ) : (
                          <Bell className="size-4" />
                        )}
                      </span>
                      <button
                        type="button"
                        onClick={() => handleSelectEntry(entry)}
                        className="min-w-0 flex-1 text-left cursor-pointer"
                      >
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex min-w-0 items-center gap-1.5">
                            {!notif.read && (
                              <span className="size-2 shrink-0 rounded-full bg-primary" />
                            )}
                            <p
                              className={cn(
                                'truncate text-sm',
                                !notif.read ? 'font-semibold text-foreground' : 'text-foreground/85',
                              )}
                            >
                              {notif.title}
                            </p>
                          </div>
                          <span className="shrink-0 text-[11px] text-muted-foreground tabular-nums">
                            {formatRelativeTime(notif.createdAt, i18n.language)}
                          </span>
                        </div>
                        {notif.body && (
                          <p className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">
                            {notif.body}
                          </p>
                        )}
                      </button>
                    </div>
                  )
                })}
              </div>
            </ScrollArea>
          )}
        </div>

        {/* Desktop Side Peek Inspector */}
        <aside
          className="hidden min-h-0 flex-col overflow-hidden rounded-xl border bg-card lg:flex"
          aria-label={t('effAi.inbox.selectPromptTitle')}
          data-testid="inbox-side-peek"
        >
          {renderInspectorBody()}
        </aside>
      </div>

      {/* Mobile Side Peek Sheet (< lg) */}
      <div className="lg:hidden">
        <Sheet
          open={mobilePeekOpen && selectedEntry !== null}
          onOpenChange={(open) => setMobilePeekOpen(open)}
        >
          <SheetContent side="right" className="p-0">
            <SheetHeader className="sr-only">
              <SheetTitle>{t('effAi.inbox.title')}</SheetTitle>
            </SheetHeader>
            {renderInspectorBody()}
          </SheetContent>
        </Sheet>
      </div>
    </div>
  )
}
