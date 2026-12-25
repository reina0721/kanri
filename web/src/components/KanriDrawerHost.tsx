import { useDrawersStore } from '@/stores/drawers'
import { lazy, Suspense } from 'react'

const AclDrawer = lazy(() => import('@/features/acl/AclDrawer').then((m) => ({ default: m.AclDrawer })))
const AiAssistantDrawer = lazy(() =>
  import('@/features/ai/AiAssistantDrawer').then((m) => ({ default: m.AiAssistantDrawer })),
)
const ApprovalsDrawer = lazy(() =>
  import('@/features/approvals/ApprovalsDrawer').then((m) => ({ default: m.ApprovalsDrawer })),
)
const CommentsDrawer = lazy(() =>
  import('@/features/comments/CommentsDrawer').then((m) => ({ default: m.CommentsDrawer })),
)
const FeedbackDrawer = lazy(() =>
  import('@/features/feedback/FeedbackDrawer').then((m) => ({ default: m.FeedbackDrawer })),
)
const HistoryDrawer = lazy(() =>
  import('@/features/history/HistoryDrawer').then((m) => ({ default: m.HistoryDrawer })),
)
const NotificationsDrawer = lazy(() =>
  import('@/features/notifications/NotificationsDrawer').then((m) => ({
    default: m.NotificationsDrawer,
  })),
)
const UnifiedShareAndAccessModal = lazy(() =>
  import('@/features/shares/UnifiedShareAndAccessModal').then((m) => ({
    default: m.UnifiedShareAndAccessModal,
  })),
)

export function KanriDrawerHost() {
  const active = useDrawersStore((s) => s.active)
  const openAcl = useDrawersStore((s) => s.openAcl)
  const close = useDrawersStore((s) => s.close)

  if (active.type === null) return null

  return (
    <Suspense fallback={null}>
      {active.type === 'acl' && (
        <AclDrawer open spaceId={active.spaceId} node={active.node ?? null} onClose={close} />
      )}
      {active.type === 'history' && (
        <HistoryDrawer
          open
          spaceId={active.spaceId}
          node={active.node ?? null}
          initialTab={active.initialTab}
          onClose={close}
        />
      )}
      {active.type === 'share' && (
        <UnifiedShareAndAccessModal
          key={`${active.spaceId}/${active.node.nodeId}`}
          open
          spaceId={active.spaceId}
          node={active.node}
          onClose={close}
          onOpenAdvancedAcl={() => openAcl(active.spaceId, active.node)}
        />
      )}
      {active.type === 'approvals' && (
        <ApprovalsDrawer
          open
          spaceId={active.spaceId}
          initialTab={active.initialTab}
          onClose={close}
        />
      )}
      {active.type === 'comments' && (
        <CommentsDrawer
          key={`${active.spaceId}/${active.node.nodeId}`}
          open
          spaceId={active.spaceId}
          node={active.node}
          initialQuote={active.initialQuote}
          initialVersionNo={active.initialVersionNo}
          highlightCommentId={active.highlightCommentId}
          onClose={close}
        />
      )}
      {active.type === 'notifications' && (
        <NotificationsDrawer open onClose={close} />
      )}
      {active.type === 'ai' && (
        <AiAssistantDrawer open spaceId={active.spaceId} onClose={close} />
      )}
      {active.type === 'feedback' && (
        <FeedbackDrawer
          open
          initialTab={active.initialTab}
          initialFeedbackId={active.feedbackId}
          onClose={close}
        />
      )}
    </Suspense>
  )
}
