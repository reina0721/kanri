import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { TasksWorkspaceView } from '@kanri/domain-calendar-tasks'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/tasks')({
  component: TasksRoute,
})

function TasksRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/tasks" onNavigate={href => void router.navigate({ href })}>
      <TasksWorkspaceView />
    </FeishuWorkspaceShell>
  )
}
