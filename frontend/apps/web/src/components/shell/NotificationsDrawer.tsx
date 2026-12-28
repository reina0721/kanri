'use client'

import { useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Bell, CheckCheck, Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, notificationsAPI, type NotificationItem } from '@/lib/api'
import { useWorkspaceUiStore } from '@/stores/ui'
import { cn, formatRelativeTime } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { ScrollArea } from '@/components/ui/scroll-area'
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet'

export function NotificationsDrawer() {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const open = useWorkspaceUiStore((s) => s.notificationsOpen)
  const setOpen = useWorkspaceUiStore((s) => s.setNotificationsOpen)
  const setUnreadNotifications = useWorkspaceUiStore((s) => s.setUnreadNotifications)

  const query = useQuery({
    queryKey: ['notifications', 'drawer'],
    queryFn: async ({ signal }) => {
      const res = await notificationsAPI.listNotifications({ pageSize: 40, signal })
      setUnreadNotifications(res.unreadCount)
      return res
    },
    enabled: open,
  })

  const items = query.data?.items ?? []

  const handleMarkAllRead = async () => {
    try {
      await notificationsAPI.markAllNotificationsRead()
      setUnreadNotifications(0)
      await queryClient.invalidateQueries({ queryKey: ['notifications'] })
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleItemClick = async (item: NotificationItem) => {
    if (!item.read) {
      try {
        await notificationsAPI.markNotificationRead(item.notificationId)
        const nextUnread = Math.max(0, (query.data?.unreadCount ?? 1) - 1)
        setUnreadNotifications(nextUnread)
        await queryClient.invalidateQueries({ queryKey: ['notifications'] })
      } catch {
        // ignore read error
      }
    }
    setOpen(false)
    if (item.linkPath && item.linkPath.startsWith('/')) {
      router.push(item.linkPath)
    } else if (item.spaceId && item.nodeId) {
      router.push(`/s/${item.spaceId}/${item.nodeId}`)
    } else if (item.spaceId) {
      router.push(`/s/${item.spaceId}`)
    }
  }

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetContent side="right" className="p-0" data-testid="notifications-drawer">
        <SheetHeader className="flex-row items-center justify-between pr-12">
          <SheetTitle className="flex items-center gap-2">
            <Bell className="size-4 text-primary" />
            <span>{t('shell.rail.notifications')}</span>
          </SheetTitle>
          {items.some((i) => !i.read) && (
            <Button variant="ghost" size="sm" onClick={() => void handleMarkAllRead()}>
              <CheckCheck className="size-3.5" />
              <span>{t('notifications.markAllRead')}</span>
            </Button>
          )}
        </SheetHeader>

        <ScrollArea className="flex-1">
          {query.isLoading ? (
            <div className="flex justify-center py-12">
              <Loader2 className="size-5 animate-spin text-muted-foreground" />
            </div>
          ) : items.length === 0 ? (
            <div className="py-16 text-center text-sm text-muted-foreground">
              {t('shell.workspace.noNotifications')}
            </div>
          ) : (
            <div className="divide-y">
              {items.map((item) => (
                <button
                  key={item.notificationId}
                  type="button"
                  onClick={() => void handleItemClick(item)}
                  className={cn(
                    'flex w-full flex-col gap-1 px-5 py-3.5 text-left transition-colors hover:bg-muted/50 cursor-pointer',
                    !item.read && 'bg-primary/[0.04]',
                  )}
                >
                  <div className="flex items-start justify-between gap-2">
                    <span className={cn('text-sm', !item.read && 'font-semibold')}>
                      {item.title}
                    </span>
                    {!item.read && (
                      <span className="mt-1.5 size-2 shrink-0 rounded-full bg-primary" />
                    )}
                  </div>
                  {item.body && (
                    <p className="line-clamp-2 text-xs text-muted-foreground">{item.body}</p>
                  )}
                  <span className="text-[11px] text-muted-foreground">
                    {formatRelativeTime(item.createdAt, i18n.language)}
                  </span>
                </button>
              ))}
            </div>
          )}
        </ScrollArea>
      </SheetContent>
    </Sheet>
  )
}
