import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { SettingsWorkspaceView } from '@kanri/domain-auth-settings'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/settings')({
  component: SettingsRoute,
})

function SettingsRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/settings" onNavigate={href => void router.navigate({ href })}>
      <SettingsWorkspaceView />
    </FeishuWorkspaceShell>
  )
}
