import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { DriveWorkspaceView } from '@kanri/domain-drive'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/drive')({
  component: DriveRoute,
})

function DriveRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/drive" onNavigate={href => void router.navigate({ href })}>
      <DriveWorkspaceView />
    </FeishuWorkspaceShell>
  )
}
