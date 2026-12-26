import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { InboxWorkspaceView } from '@kanri/domain-inbox'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/inbox')({
  component: InboxRoute,
})

function InboxRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/inbox" onNavigate={href => void router.navigate({ href })}>
      <InboxWorkspaceView />
    </FeishuWorkspaceShell>
  )
}
