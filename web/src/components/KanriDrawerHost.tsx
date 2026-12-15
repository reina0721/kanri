import { AclDrawer } from '@/features/acl/AclDrawer'
import { AiAssistantDrawer } from '@/features/ai/AiAssistantDrawer'
import { ApprovalsDrawer } from '@/features/approvals/ApprovalsDrawer'
import { CommentsDrawer } from '@/features/comments/CommentsDrawer'
import { FeedbackDrawer } from '@/features/feedback/FeedbackDrawer'
import { HistoryDrawer } from '@/features/history/HistoryDrawer'
import { NotificationsDrawer } from '@/features/notifications/NotificationsDrawer'
import { ShareModal } from '@/features/shares/ShareModal'
import { useDrawersStore } from '@/stores/drawers'

export function KanriDrawerHost() {
  const active = useDrawersStore((s) => s.active)
  const close = useDrawersStore((s) => s.close)

  return (
    <>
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
        <ShareModal
          key={`${active.spaceId}/${active.node.nodeId}`}
          open
          spaceId={active.spaceId}
          node={active.node}
          onClose={close}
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
    </>
  )
}
