import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { AIAgentWorkspace } from '@kanri/domain-ai-agent'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/ai')({
  component: AIRoute,
})

function AIRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/ai" onNavigate={href => void router.navigate({ href })}>
      <AIAgentWorkspace />
    </FeishuWorkspaceShell>
  )
}
