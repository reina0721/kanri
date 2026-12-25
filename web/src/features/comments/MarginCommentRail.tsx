import { EmployeeProfileCard } from '@/components/EmployeeProfileCard'
import { Button } from '@kanri/design-system/office'
import * as commentsAPI from '@/lib/api/comments'
import { mapApiError } from '@/lib/api/errors'
import type { NodeComment } from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { subscribeRealtimeEventType } from '@/lib/realtime/realtimeClient'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import { Check, MessageSquareText } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface MarginCommentRailProps {
  spaceId: string
  nodeId: string
  onOpenFullDrawer?: (commentId?: string) => void
}

/**
 * Feishu-style right-margin inline comment cards for wide desktop viewports (>= 1280px).
 * Displays open anchored comments alongside the document without blocking reading flow.
 */
export function MarginCommentRail({
  spaceId,
  nodeId,
  onOpenFullDrawer,
}: MarginCommentRailProps) {
  const { t, i18n } = useTranslation('kanri')
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const [comments, setComments] = useState<NodeComment[]>([])

  const load = useCallback(async () => {
    try {
      const res = await commentsAPI.listNodeComments(spaceId, nodeId, {
        status: 'open',
        page: 1,
        pageSize: 30,
      })
      const roots = res.items.filter((c) => !c.parentCommentId)
      setComments(roots)
      const ids = Array.from(new Set(roots.map((c) => c.authorAccountId).filter(Boolean)))
      if (ids.length > 0) void resolveIds(ids)
    } catch {
      setComments([])
    }
  }, [spaceId, nodeId, resolveIds])

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    return subscribeRealtimeEventType(/^comment\./i, (evt) => {
      if (evt.spaceId === spaceId && evt.nodeId === nodeId) {
        void load()
      }
    })
  }, [spaceId, nodeId, load])

  const handleResolve = async (commentId: string) => {
    try {
      await commentsAPI.resolveNodeComment(spaceId, nodeId, commentId)
      setComments((prev) => prev.filter((c) => c.commentId !== commentId))
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  if (comments.length === 0) return null

  return (
    <aside
      className="hidden w-64 shrink-0 space-y-2.5 xl:block"
      aria-label={t('comments.title')}
      data-testid="margin-comment-rail"
    >
      <div className="flex items-center justify-between px-1 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
        <span className="inline-flex items-center gap-1.5">
          <MessageSquareText className="size-3.5 text-primary" />
          {t('comments.title')} ({comments.length})
        </span>
      </div>
      <div className="space-y-2">
        {comments.slice(0, 8).map((c) => (
          <div
            key={c.commentId}
            className="group rounded-xl border border-border/80 bg-card/90 p-2.5 text-xs shadow-xs transition-colors hover:border-primary/40"
          >
            <div className="flex items-center justify-between gap-1 text-[11px] text-muted-foreground">
              <EmployeeProfileCard accountId={c.authorAccountId}>
                <span className="truncate font-medium text-foreground hover:text-primary">
                  {usersById[c.authorAccountId]?.nickname ||
                    usersById[c.authorAccountId]?.username ||
                    c.authorAccountId.slice(0, 8)}
                </span>
              </EmployeeProfileCard>
              <div className="flex items-center gap-1">
                <span>{formatRelativeTime(c.createdAt, i18n.language)}</span>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="h-5 w-5 opacity-0 transition-opacity group-hover:opacity-100"
                  onClick={() => void handleResolve(c.commentId)}
                  title={t('comments.resolve')}
                >
                  <Check className="size-3 text-emerald-600" />
                </Button>
              </div>
            </div>
            {c.anchorRef && (
              <p className="mt-1 truncate border-l-2 border-amber-400/80 pl-1.5 text-[11px] italic text-muted-foreground">
                {c.anchorRef}
              </p>
            )}
            <button
              type="button"
              onClick={() => onOpenFullDrawer?.(c.commentId)}
              className="mt-1.5 block w-full text-left text-xs text-foreground/90 line-clamp-3 hover:text-foreground"
            >
              {c.body}
            </button>
          </div>
        ))}
      </div>
    </aside>
  )
}
