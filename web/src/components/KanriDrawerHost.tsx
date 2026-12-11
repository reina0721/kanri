import { AclDrawer } from '@/features/acl/AclDrawer'
import { ApprovalsDrawer } from '@/features/approvals/ApprovalsDrawer'
import { HistoryDrawer } from '@/features/history/HistoryDrawer'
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
        <ShareModal key={`${active.spaceId}/${active.node.nodeId}`} open spaceId={active.spaceId} node={active.node} onClose={close} />
      )}
      {active.type === 'approvals' && (
        <ApprovalsDrawer
          open
          spaceId={active.spaceId}
          initialTab={active.initialTab}
          onClose={close}
        />
      )}
    </>
  )
}
