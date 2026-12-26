import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { CalendarWorkspaceView } from '@kanri/domain-calendar-tasks'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/calendar')({
  component: CalendarRoute,
})

function CalendarRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/calendar" onNavigate={href => void router.navigate({ href })}>
      <CalendarWorkspaceView />
    </FeishuWorkspaceShell>
  )
}
