import { formatDateInputValue } from '@/features/workspace/metadataUtils'
import * as nodesAPI from '@/lib/api/nodes'
import { useFavoritesStore } from '@/stores/favorites'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery } from '@tanstack/react-query'
import { AlertCircle, CalendarClock, FileText, Folder, Star } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

export function FavoritesPanel() {
  const { t } = useTranslation('kanri')
  const items = useFavoritesStore((s) => s.items)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const navigate = useNavigate()

  const reviewsQ = useQuery({
    queryKey: ['my-reviews-due'],
    queryFn: ({ signal }) => nodesAPI.listMyDueReviews(14, signal),
    staleTime: 60_000,
    retry: false,
  })
  const dueReviews = reviewsQ.data ?? []

  return (
    <div className="space-y-4 p-2">
      <div>
        {items.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 p-6 text-center text-xs text-muted-foreground">
            <Star className="size-6 opacity-40" />
            <span>{t('common.empty')}</span>
          </div>
        ) : (
          <div className="space-y-1">
            {items.map((item) => (
              <button
                key={`${item.spaceId}-${item.nodeId}`}
                type="button"
                onClick={() => {
                  setActiveSpaceId(item.spaceId)
                  navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
                }}
                className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted-surface/70"
              >
                {item.nodeKind === 'folder' ? (
                  <Folder className="size-4 shrink-0 text-amber-500" />
                ) : (
                  <FileText className="size-4 shrink-0 text-primary" />
                )}
                <div className="min-w-0 flex-1">
                  <p className="truncate leading-tight">{item.nodeName || item.nodeId}</p>
                  {item.spaceName && (
                    <p className="truncate text-[11px] text-muted-foreground">{item.spaceName}</p>
                  )}
                </div>
              </button>
            ))}
          </div>
        )}
      </div>

      {dueReviews.length > 0 && (
        <div className="space-y-1.5 border-t pt-3" data-testid="sidebar-reviews-due">
          <div className="flex items-center justify-between px-2">
            <span className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
              <CalendarClock className="size-3.5 text-primary" />
              <span>{t('reviews.widgetTitle')}</span>
            </span>
            <span className="rounded-full bg-amber-500/15 px-1.5 py-0.2 text-[10px] font-medium text-amber-800 dark:text-amber-300">
              {dueReviews.length}
            </span>
          </div>
          <div className="space-y-0.5">
            {dueReviews.slice(0, 6).map((rev) => (
              <button
                key={`due-${rev.spaceId}-${rev.nodeId}`}
                type="button"
                onClick={() => {
                  setActiveSpaceId(rev.spaceId)
                  navigate(`/s/${rev.spaceId}/node/${rev.nodeId}`)
                }}
                className="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-xs hover:bg-muted-surface/70"
              >
                <FileText className="mt-0.5 size-3.5 shrink-0 text-primary" />
                <div className="min-w-0 flex-1">
                  <p className="truncate font-medium">{rev.name}</p>
                  <p
                    className={`flex items-center gap-1 text-[10px] ${
                      rev.overdue ? 'font-medium text-destructive' : 'text-muted-foreground'
                    }`}
                  >
                    {rev.overdue && <AlertCircle className="size-2.5 shrink-0" />}
                    <span className="truncate">
                      {rev.overdue
                        ? t('metadata.reviewOverdue', {
                            date: formatDateInputValue(rev.nextReviewAt),
                          })
                        : t('metadata.nextReview', {
                            date: formatDateInputValue(rev.nextReviewAt),
                          })}
                    </span>
                  </p>
                </div>
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
