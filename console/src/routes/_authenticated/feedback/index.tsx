import { createFileRoute } from '@tanstack/react-router'
import { FeedbackPage } from '@/features/feedback'

export const Route = createFileRoute('/_authenticated/feedback/')({
  validateSearch: (search: Record<string, unknown>): { status?: string; feedbackId?: string } => ({
    status: typeof search.status === 'string' ? search.status : undefined,
    feedbackId: typeof search.feedbackId === 'string' ? search.feedbackId : undefined,
  }),
  component: function FeedbackRoute() {
    const { status, feedbackId } = Route.useSearch()
    return <FeedbackPage initialStatus={status} initialFeedbackId={feedbackId} />
  },
})
