import { Button } from '@kanri/design-system/office'
import {
  approveAccessRequest,
  listAccessRequestInbox,
  rejectAccessRequest,
  type AccessRequestItem,
  type AccessRequestTier,
} from '@/lib/api/accessRequests'
import {
  approveDocumentApproval,
  listMyApprovals,
  rejectDocumentApproval,
} from '@/lib/api/approvals'
import { mapApiError } from '@/lib/api/errors'
import {
  listNotifications,
  markAllNotificationsRead,
  markNotificationRead,
} from '@/lib/api/notifications'
import type { ApprovalRequest, NotificationItem } from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useNotificationsStore } from '@/stores/notifications'
import {
  AtSign,
  Bell,
  Check,
  CheckCheck,
  CheckCircle2,
  FileCheck2,
  Inbox,
  KeyRound,
  Loader2,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

type InboxTab = 'all' | 'mentions' | 'access_requests' | 'approvals' | 'system'

const TIER_OPTIONS: AccessRequestTier[] = ['viewer', 'commenter', 'download', 'editor', 'manager']

export function ActionableInboxView() {
  const { t, i18n } = useTranslation('kanri')
  const [tab, setTab] = useState<InboxTab>('all')
  const [loading, setLoading] = useState(true)
  const [notifications, setNotifications] = useState<NotificationItem[]>([])
  const [accessRequests, setAccessRequests] = useState<AccessRequestItem[]>([])
  const [approvals, setApprovals] = useState<ApprovalRequest[]>([])
  const [tierDraft, setTierDraft] = useState<Record<string, AccessRequestTier>>({})
  const [busyId, setBusyId] = useState<string | null>(null)
  const fetchUnreadCount = useNotificationsStore((s) => s.fetchUnreadCount)

  const loadAll = useCallback(async () => {
    setLoading(true)
    try {
      const [notifRes, accessRes, apprRes] = await Promise.allSettled([
        listNotifications({ page: 1, pageSize: 50 }),
        listAccessRequestInbox({ scope: 'review', status: 'pending', page: 1, pageSize: 50 }),
        listMyApprovals({ role: 'pending_my_review', status: 'pending', page: 1, pageSize: 50 }),
      ])
      if (notifRes.status === 'fulfilled') setNotifications(notifRes.value.items)
      if (accessRes.status === 'fulfilled') {
        setAccessRequests(accessRes.value.items)
        const drafts: Record<string, AccessRequestTier> = {}
        for (const item of accessRes.value.items) {
          drafts[item.requestId] = item.requestedTier
        }
        setTierDraft(drafts)
      }
      if (apprRes.status === 'fulfilled') setApprovals(apprRes.value.items)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  const handleApproveAccess = async (item: AccessRequestItem) => {
    setBusyId(item.requestId)
    try {
      const tier = tierDraft[item.requestId] ?? item.requestedTier
      await approveAccessRequest(item.requestId, { grantedTier: tier })
      setAccessRequests((prev) => prev.filter((r) => r.requestId !== item.requestId))
      toast.success(t('feishu.inbox.approvedToast'))
      void fetchUnreadCount()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusyId(null)
    }
  }

  const handleRejectAccess = async (item: AccessRequestItem) => {
    setBusyId(item.requestId)
    try {
      await rejectAccessRequest(item.requestId, {})
      setAccessRequests((prev) => prev.filter((r) => r.requestId !== item.requestId))
      toast.success(t('feishu.inbox.rejectedToast'))
      void fetchUnreadCount()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusyId(null)
    }
  }

  const handleDocApproval = async (item: ApprovalRequest, decision: 'approve' | 'reject') => {
    setBusyId(item.requestId)
    try {
      if (decision === 'approve') {
        await approveDocumentApproval(item.spaceId, item.requestId)
        toast.success(t('feishu.inbox.approvedToast'))
      } else {
        await rejectDocumentApproval(item.spaceId, item.requestId)
        toast.success(t('feishu.inbox.rejectedToast'))
      }
      setApprovals((prev) => prev.filter((a) => a.requestId !== item.requestId))
      void fetchUnreadCount()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setBusyId(null)
    }
  }

  const handleMarkRead = async (id: string) => {
    try {
      await markNotificationRead(id)
      setNotifications((prev) =>
        prev.map((n) => (n.notificationId === id ? { ...n, readAt: new Date().toISOString() } : n)),
      )
      void fetchUnreadCount()
    } catch {
      // ignore
    }
  }

  const handleMarkAllRead = async () => {
    try {
      await markAllNotificationsRead()
      const now = new Date().toISOString()
      setNotifications((prev) => prev.map((n) => ({ ...n, readAt: n.readAt || now })))
      void fetchUnreadCount()
      toast.success(t('notifications.markAllRead'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const mentionNotifications = notifications.filter(
    (n) => n.kind?.includes('mention') || n.kind?.includes('comment'),
  )
  const systemNotifications = notifications.filter(
    (n) => !n.kind?.includes('mention') && !n.kind?.includes('comment'),
  )

  const tabs: Array<{ id: InboxTab; label: string; count: number; icon: typeof Inbox }> = [
    {
      id: 'all',
      label: t('feishu.inbox.tabAll'),
      count: accessRequests.length + approvals.length + notifications.filter((n) => !n.readAt).length,
      icon: Inbox,
    },
    {
      id: 'access_requests',
      label: t('feishu.inbox.tabAccessRequests'),
      count: accessRequests.length,
      icon: KeyRound,
    },
    {
      id: 'approvals',
      label: t('feishu.inbox.tabApprovals'),
      count: approvals.length,
      icon: FileCheck2,
    },
    {
      id: 'mentions',
      label: t('feishu.inbox.tabMentions'),
      count: mentionNotifications.filter((n) => !n.readAt).length,
      icon: AtSign,
    },
    {
      id: 'system',
      label: t('feishu.inbox.tabSystem'),
      count: systemNotifications.filter((n) => !n.readAt).length,
      icon: Bell,
    },
  ]

  const showAccess = tab === 'all' || tab === 'access_requests'
  const showApprovals = tab === 'all' || tab === 'approvals'
  const visibleNotifs =
    tab === 'mentions'
      ? mentionNotifications
      : tab === 'system'
        ? systemNotifications
        : tab === 'all'
          ? notifications
          : []

  const isEmpty =
    (!showAccess || accessRequests.length === 0) &&
    (!showApprovals || approvals.length === 0) &&
    visibleNotifs.length === 0

  return (
    <div className="mx-auto w-full max-w-4xl space-y-6 px-4 py-6 sm:px-8" data-testid="actionable-inbox-view">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">{t('feishu.inbox.title')}</h1>
          <p className="text-sm text-muted-foreground">{t('feishu.inbox.subtitle')}</p>
        </div>
        <Button type="button" variant="outline" size="sm" onClick={handleMarkAllRead} className="gap-1.5">
          <CheckCheck className="size-3.5" />
          {t('notifications.markAllRead')}
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        {tabs.map((item) => {
          const Icon = item.icon
          const active = tab === item.id
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => setTab(item.id)}
              data-testid={`inbox-tab-${item.id}`}
              className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors ${
                active
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/70 text-muted-foreground hover:bg-muted hover:text-foreground'
              }`}
            >
              <Icon className="size-3.5" />
              <span>{item.label}</span>
              {item.count > 0 && (
                <span
                  className={`rounded-full px-1.5 py-0.2 text-[10px] font-semibold ${
                    active ? 'bg-primary-foreground/20 text-primary-foreground' : 'bg-background text-foreground'
                  }`}
                >
                  {item.count}
                </span>
              )}
            </button>
          )
        })}
      </div>

      {loading ? (
        <div className="flex items-center justify-center py-16 text-muted-foreground">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : isEmpty ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-2xl border border-dashed py-16 text-center">
          <CheckCircle2 className="size-9 text-primary/40" />
          <p className="text-sm font-medium text-foreground">{t('feishu.inbox.emptyTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('feishu.inbox.emptyDesc')}</p>
        </div>
      ) : (
        <div className="space-y-4">
          {showAccess && accessRequests.length > 0 && (
            <section className="space-y-2.5" data-testid="inbox-access-requests-section">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                {t('feishu.inbox.tabAccessRequests')} ({accessRequests.length})
              </h2>
              {accessRequests.map((req) => {
                const requesterName =
                  req.requester?.nickname || req.requester?.username || req.requesterAccountId
                const busy = busyId === req.requestId
                return (
                  <div
                    key={req.requestId}
                    data-testid={`inbox-access-card-${req.requestId}`}
                    className="flex flex-col gap-3 rounded-xl border bg-card p-4 shadow-xs sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="inline-flex items-center gap-1 rounded-full bg-primary/10 px-2 py-0.5 text-[11px] font-medium text-primary">
                          <KeyRound className="size-3" />
                          {t(`accessRequest.tiers.${req.requestedTier}`)}
                        </span>
                        <span className="text-sm font-semibold text-foreground">{requesterName}</span>
                        <span className="text-xs text-muted-foreground">
                          {formatRelativeTime(req.createdAt, i18n.language)}
                        </span>
                      </div>
                      <p className="truncate text-sm text-foreground/90">
                        {req.spaceName || req.spaceId}
                        {req.targetName ? ` / ${req.targetName}` : ''}
                      </p>
                      {req.reason && (
                        <p className="text-xs text-muted-foreground">&ldquo;{req.reason}&rdquo;</p>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 shrink-0">
                      <select
                        value={tierDraft[req.requestId] ?? req.requestedTier}
                        onChange={(e) =>
                          setTierDraft((prev) => ({
                            ...prev,
                            [req.requestId]: e.target.value as AccessRequestTier,
                          }))
                        }
                        aria-label={t('accessRequest.selectTierLabel')}
                        className="h-8 rounded-md border border-input bg-background px-2 text-xs"
                      >
                        {TIER_OPTIONS.map((tier) => (
                          <option key={tier} value={tier}>
                            {t(`accessRequest.tiers.${tier}`)}
                          </option>
                        ))}
                      </select>
                      <Button
                        type="button"
                        size="sm"
                        disabled={busy}
                        onClick={() => void handleApproveAccess(req)}
                        className="h-8 gap-1"
                        data-testid={`inbox-approve-access-${req.requestId}`}
                      >
                        {busy ? <Loader2 className="size-3.5 animate-spin" /> : <Check className="size-3.5" />}
                        {t('feishu.inbox.approve')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        onClick={() => void handleRejectAccess(req)}
                        className="h-8 gap-1"
                        data-testid={`inbox-reject-access-${req.requestId}`}
                      >
                        <X className="size-3.5" />
                        {t('feishu.inbox.reject')}
                      </Button>
                    </div>
                  </div>
                )
              })}
            </section>
          )}

          {showApprovals && approvals.length > 0 && (
            <section className="space-y-2.5" data-testid="inbox-approvals-section">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                {t('feishu.inbox.tabApprovals')} ({approvals.length})
              </h2>
              {approvals.map((appr) => {
                const busy = busyId === appr.requestId
                return (
                  <div
                    key={appr.requestId}
                    className="flex flex-col gap-3 rounded-xl border bg-card p-4 shadow-xs sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0 space-y-1">
                      <p className="truncate text-sm font-semibold text-foreground">
                        {appr.title || appr.targetName || appr.requestId}
                      </p>
                      {appr.changeNote && (
                        <p className="text-xs text-muted-foreground">{appr.changeNote}</p>
                      )}
                      <p className="text-xs text-muted-foreground">
                        {formatRelativeTime(appr.createdAt, i18n.language)}
                      </p>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      {appr.nodeId && (
                        <Link
                          to={`/s/${appr.spaceId}/node/${appr.nodeId}`}
                          className="inline-flex h-8 items-center rounded-md border px-2.5 text-xs font-medium hover:bg-muted"
                        >
                          {t('common.open')}
                        </Link>
                      )}
                      <Button
                        type="button"
                        size="sm"
                        disabled={busy}
                        onClick={() => void handleDocApproval(appr, 'approve')}
                        className="h-8 gap-1"
                      >
                        <Check className="size-3.5" />
                        {t('feishu.inbox.approve')}
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={busy}
                        onClick={() => void handleDocApproval(appr, 'reject')}
                        className="h-8 gap-1"
                      >
                        <X className="size-3.5" />
                        {t('feishu.inbox.reject')}
                      </Button>
                    </div>
                  </div>
                )
              })}
            </section>
          )}

          {visibleNotifs.length > 0 && (
            <section className="space-y-2" data-testid="inbox-notifications-section">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                {t('notifications.drawerTitle')}
              </h2>
              <div className="divide-y rounded-xl border bg-card">
                {visibleNotifs.map((n) => {
                  const linkUrl =
                    n.spaceId && n.nodeId
                      ? `/s/${n.spaceId}/node/${n.nodeId}`
                      : n.spaceId
                        ? `/s/${n.spaceId}`
                        : null
                  return (
                  <div
                    key={n.notificationId}
                    className={`flex items-start justify-between gap-3 px-4 py-3 ${
                      n.readAt ? 'opacity-70' : 'bg-primary/[0.03]'
                    }`}
                  >
                    <div className="min-w-0 space-y-0.5">
                      <p className="text-sm font-medium text-foreground">{n.title}</p>
                      {n.body && <p className="text-xs text-muted-foreground">{n.body}</p>}
                      <p className="text-[11px] text-muted-foreground">
                        {formatRelativeTime(n.createdAt, i18n.language)}
                      </p>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      {linkUrl && (
                        <Link
                          to={linkUrl}
                          onClick={() => void handleMarkRead(n.notificationId)}
                          className="inline-flex h-7 items-center rounded-md border px-2 text-xs font-medium hover:bg-muted"
                        >
                          {t('common.open')}
                        </Link>
                      )}
                      {!n.readAt && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="h-7 px-2 text-xs"
                          onClick={() => void handleMarkRead(n.notificationId)}
                        >
                          {t('notifications.markRead')}
                        </Button>
                      )}
                    </div>
                  </div>
                  )
                })}
              </div>
            </section>
          )}
        </div>
      )}
    </div>
  )
}
