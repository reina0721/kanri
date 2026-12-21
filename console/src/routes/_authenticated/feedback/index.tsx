import { createFileRoute } from '@tanstack/react-router'
import { FeedbackPage } from '@/features/feedback'

export const Route = createFileRoute('/_authenticated/feedback/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): {
    status?: string
    category?: string
    priority?: string
    q?: string
    feedbackId?: string
  } => ({
    status: typeof search.status === 'string' && search.status ? search.status : undefined,
    category: typeof search.category === 'string' && search.category ? search.category : undefined,
    priority: typeof search.priority === 'string' && search.priority ? search.priority : undefined,
    q: typeof search.q === 'string' && search.q ? search.q : undefined,
    feedbackId:
      typeof search.feedbackId === 'string' && search.feedbackId ? search.feedbackId : undefined,
  }),
  component: function FeedbackRoute() {
    const search = Route.useSearch()
    const navigate = Route.useNavigate()
    return (
      <FeedbackPage
        initialStatus={search.status}
        initialCategory={search.category}
        initialPriority={search.priority}
        initialSearch={search.q}
        initialFeedbackId={search.feedbackId}
        onUrlStateChange={(patch) => {
          void navigate({
            search: (prev) => ({
              ...prev,
              ...patch,
            }),
            replace: true,
          })
        }}
      />
    )
  },
})
