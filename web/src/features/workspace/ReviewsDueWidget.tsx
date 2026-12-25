import { Button } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import * as nodesAPI from '@/lib/api/nodes'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertCircle, CalendarClock, CheckCircle2, FileText, Loader2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { formatDateInputValue } from './metadataUtils'

export function ReviewsDueWidget() {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const [markingId, setMarkingId] = useState<string | null>(null)

  const reviewsQ = useQuery({
    queryKey: ['my-reviews-due'],
    queryFn: ({ signal }) => nodesAPI.listMyDueReviews(14, signal),
    staleTime: 60_000,
    retry: false,
  })

  const items = reviewsQ.data ?? []

  const handleQuickMarkReviewed = async (
    e: React.MouseEvent,
    spaceId: string,
    nodeId: string,
  ) => {
    e.stopPropagation()
    setMarkingId(nodeId)
    try {
      await nodesAPI.markNodeReviewed(spaceId, nodeId)
      void queryClient.invalidateQueries({ queryKey: ['my-reviews-due'] })
      toast.success(t('metadata.reviewedToast'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setMarkingId(null)
    }
  }

  return (
    <section
      className="rounded-xl border bg-card p-5 space-y-3"
      data-testid="reviews-due-widget"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 className="flex items-center gap-2 text-sm font-semibold">
          <CalendarClock className="size-4 text-primary" />
          <span>{t('reviews.widgetTitle')}</span>
        </h2>
        {items.length > 0 && (
          <span className="rounded-full bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:text-amber-300">
            {items.length}
          </span>
        )}
      </div>

      {reviewsQ.isLoading ? (
        <div className="flex items-center justify-center py-8 text-muted-foreground">
          <Loader2 className="size-4 animate-spin" />
        </div>
      ) : items.length === 0 ? (
        <p className="py-6 text-center text-xs text-muted-foreground">
          {t('reviews.empty')}
        </p>
      ) : (
        <div className="divide-y divide-border/60">
          {items.slice(0, 8).map((item) => (
            <div
              key={`${item.spaceId}:${item.nodeId}`}
              className="flex items-center justify-between gap-2 py-2.5"
              data-testid={`review-due-item-${item.nodeId}`}
            >
              <button
                type="button"
                onClick={() => {
                  setActiveSpaceId(item.spaceId)
                  navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
                }}
                className="flex min-w-0 flex-1 items-start gap-2.5 text-left hover:text-primary"
              >
                <FileText className="mt-0.5 size-4 shrink-0 text-primary" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{item.name}</span>
                  <span className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                    {item.spaceName && (
                      <span className="rounded bg-muted px-1.5 py-0.2">{item.spaceName}</span>
                    )}
                    <span
                      className={`inline-flex items-center gap-0.5 ${
                        item.overdue ? 'font-medium text-destructive' : ''
                      }`}
                    >
                      {item.overdue && <AlertCircle className="size-3" />}
                      {item.overdue
                        ? t('metadata.reviewOverdue', {
                            date: formatDateInputValue(item.nextReviewAt),
                          })
                        : t('metadata.nextReview', {
                            date: formatDateInputValue(item.nextReviewAt),
                          })}
                    </span>
                  </span>
                </span>
              </button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={markingId === item.nodeId}
                onClick={(e) => void handleQuickMarkReviewed(e, item.spaceId, item.nodeId)}
                className="h-7 shrink-0 gap-1 px-2 text-xs"
                title={t('metadata.markReviewed')}
              >
                {markingId === item.nodeId ? (
                  <Loader2 className="size-3 animate-spin" />
                ) : (
                  <CheckCircle2 className="size-3 text-emerald-600" />
                )}
                <span className="hidden sm:inline">{t('metadata.markReviewed')}</span>
              </Button>
            </div>
          ))}
        </div>
      )}
    </section>
  )
}
