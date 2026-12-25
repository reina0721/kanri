import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import type { NotificationItem } from '@kanri/contracts-sdk'
import { formatDateTime, formatRelativeTime } from '@/lib/dateLocale'
import { cn } from '@/lib/utils'
import { useDrawersStore } from '@/stores/drawers'
import { useNotificationsStore } from '@/stores/notifications'
import {
  AtSign,
  Bell,
  Check,
  CheckCheck,
  CheckSquare,
  Clock,
  Loader2,
  LockKeyhole,
  MessageSquare,
  MessageSquarePlus,
  RefreshCw,
  Shield,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

function NotificationKindIcon({ kind }: { kind: string }) {
  const lower = kind.toLowerCase()
  if (lower === 'comment.mention') {
    return <AtSign className="size-4 text-primary" />
  }
  if (lower.startsWith('comment.')) {
    return <MessageSquare className="size-4 text-blue-600 dark:text-blue-400" />
  }
  if (lower.startsWith('approval.')) {
    return <CheckSquare className="size-4 text-emerald-600 dark:text-emerald-400" />
  }
  if (lower.includes('acl') || lower.includes('permission')) {
    return <Shield className="size-4 text-violet-600 dark:text-violet-400" />
  }
  if (lower.includes('review')) {
    return <Clock className="size-4 text-amber-600 dark:text-amber-400" />
  }
  if (lower.startsWith('lock.')) {
    return <LockKeyhole className="size-4 text-destructive" />
  }
  if (lower.startsWith('feedback.')) {
    return <MessageSquarePlus className="size-4 text-indigo-600 dark:text-indigo-400" />
  }
  return <Bell className="size-4 text-muted-foreground" />
}

interface NotificationsDrawerProps {
  open: boolean
  onClose: () => void
}

export function NotificationsDrawer({ open, onClose }: NotificationsDrawerProps) {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const openApprovals = useDrawersStore((s) => s.openApprovals)
  const openFeedback = useDrawersStore((s) => s.openFeedback)

  const items = useNotificationsStore((s) => s.items)
  const total = useNotificationsStore((s) => s.total)
  const unreadCount = useNotificationsStore((s) => s.unreadCount)
  const page = useNotificationsStore((s) => s.page)
  const loading = useNotificationsStore((s) => s.loading)
  const loadNotifications = useNotificationsStore((s) => s.loadNotifications)
  const markRead = useNotificationsStore((s) => s.markRead)
  const markAllRead = useNotificationsStore((s) => s.markAllRead)

  const [tab, setTab] = useState<'all' | 'unread'>('all')

  useEffect(() => {
    if (!open) return
    void loadNotifications({ unreadOnly: tab === 'unread', page: 1, append: false })
  }, [open, tab, loadNotifications])

  const hasMore = items.length < total

  const handleOpenItem = (item: NotificationItem) => {
    if (!item.readAt) {
      void markRead(item.notificationId)
    }
    const lower = item.kind.toLowerCase()
    onClose()

    if (lower.startsWith('approval.')) {
      if (lower === 'approval.approved' && item.spaceId && item.nodeId) {
        navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
        return
      }
      openApprovals(item.spaceId || null, 'pending_my_review')
      return
    }

    if (lower.startsWith('feedback.')) {
      openFeedback('mine', item.resourceId || null)
      return
    }

    if (lower.startsWith('comment.') && item.spaceId && item.nodeId) {
      const qs = item.resourceId
        ? `?commentId=${encodeURIComponent(item.resourceId)}`
        : ''
      navigate(`/s/${item.spaceId}/node/${item.nodeId}${qs}`)
      return
    }

    if (item.spaceId && item.nodeId) {
      navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
      return
    }
    if (item.spaceId) {
      navigate(`/s/${item.spaceId}`)
    }
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        className="fixed inset-y-0 right-0 left-auto top-0 flex h-full w-full max-w-md translate-x-0 translate-y-0 flex-col gap-0 rounded-none border-l p-0 sm:max-w-lg sm:rounded-l-xl"
        data-testid="notifications-drawer"
      >
        <DialogHeader className="border-b px-5 py-4 pr-12 text-left">
          <DialogTitle className="flex items-center gap-2 text-base">
            <Bell className="size-4 text-primary" />
            <span>{t('notifications.drawerTitle')}</span>
            {unreadCount > 0 && (
              <span className="rounded-full bg-primary/15 px-2 py-0.5 text-xs font-semibold text-primary">
                {unreadCount}
              </span>
            )}
          </DialogTitle>
          <DialogDescription className="text-xs">
            {t('notifications.drawerSubtitle')}
          </DialogDescription>
        </DialogHeader>

        {/* Controls Bar */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/20 px-5 py-2.5">
          <div className="flex items-center gap-1 rounded-md border bg-background p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setTab('all')}
              data-testid="notifications-tab-all"
              className={cn(
                'rounded px-2.5 py-1 font-medium transition-colors',
                tab === 'all'
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {t('notifications.tabAll')}
            </button>
            <button
              type="button"
              onClick={() => setTab('unread')}
              data-testid="notifications-tab-unread"
              className={cn(
                'rounded px-2.5 py-1 font-medium transition-colors',
                tab === 'unread'
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {t('notifications.tabUnread')}
            </button>
          </div>

          <div className="flex items-center gap-1.5">
            {unreadCount > 0 && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 text-xs"
                onClick={() => void markAllRead()}
                data-testid="notifications-mark-all-read"
              >
                <CheckCheck className="size-3.5" />
                <span>{t('notifications.markAllRead')}</span>
              </Button>
            )}
            <Button
              type="button"
              size="icon"
              variant="outline"
              className="h-7 w-7"
              onClick={() =>
                void loadNotifications({
                  unreadOnly: tab === 'unread',
                  page: 1,
                  append: false,
                })
              }
              aria-label={t('common.refresh')}
            >
              <RefreshCw className={cn('size-3.5', loading && 'animate-spin')} />
            </Button>
          </div>
        </div>

        {/* List */}
        <div className="custom-scrollbar min-h-0 flex-1 space-y-2 overflow-y-auto px-5 py-4">
          {loading && items.length === 0 ? (
            <div className="flex justify-center py-12">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : items.length === 0 ? (
            <div className="rounded-xl border border-dashed py-12 text-center text-xs text-muted-foreground">
              {tab === 'unread'
                ? t('notifications.emptyUnread')
                : t('notifications.emptyAll')}
            </div>
          ) : (
            <>
              {items.map((item) => {
                const isUnread = !item.readAt
                const kindLabel = t(`notifications.kinds.${item.kind}`, {
                  nsSeparator: false,
                  defaultValue: item.kind,
                })
                return (
                  <div
                    key={item.notificationId}
                    data-testid={`notification-row-${item.notificationId}`}
                    className={cn(
                      'group flex items-start gap-3 rounded-xl border p-3 transition-colors',
                      isUnread
                        ? 'border-primary/30 bg-primary/5 hover:bg-primary/10'
                        : 'bg-card hover:bg-muted/40',
                    )}
                  >
                    <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-background border">
                      <NotificationKindIcon kind={item.kind} />
                    </div>
                    <button
                      type="button"
                      onClick={() => handleOpenItem(item)}
                      className="min-w-0 flex-1 text-left"
                    >
                      <div className="flex items-center gap-1.5">
                        {isUnread && (
                          <span
                            className="h-2 w-2 shrink-0 rounded-full bg-primary"
                            data-testid={`notification-unread-dot-${item.notificationId}`}
                          />
                        )}
                        <p className="truncate text-sm font-medium text-foreground">
                          {item.title || kindLabel}
                        </p>
                      </div>
                      {item.body && (
                        <p className="mt-0.5 line-clamp-2 text-xs text-muted-foreground">
                          {item.body}
                        </p>
                      )}
                      <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
                        <span className="rounded bg-muted px-1.5 py-0.5 text-[10px]">
                          {kindLabel}
                        </span>
                        <span title={formatDateTime(item.createdAt, i18n.language)}>
                          {formatRelativeTime(item.createdAt, i18n.language)}
                        </span>
                      </div>
                    </button>
                    {isUnread && (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="h-7 w-7 shrink-0 text-muted-foreground hover:text-primary"
                        title={t('notifications.markRead')}
                        aria-label={t('notifications.markRead')}
                        data-testid={`notification-mark-read-${item.notificationId}`}
                        onClick={(e) => {
                          e.stopPropagation()
                          void markRead(item.notificationId)
                        }}
                      >
                        <Check className="size-3.5" />
                      </Button>
                    )}
                  </div>
                )
              })}

              {hasMore && (
                <div className="flex justify-center pt-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={loading}
                    onClick={() =>
                      void loadNotifications({
                        unreadOnly: tab === 'unread',
                        page: page + 1,
                        append: true,
                      })
                    }
                    data-testid="notifications-load-more"
                  >
                    {loading && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                    {t('folder.loadMore')}
                  </Button>
                </div>
              )}
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
