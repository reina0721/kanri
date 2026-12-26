import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { TemplatesGalleryView } from '@kanri/domain-templates'
import { createFileRoute, useRouter } from '@tanstack/react-router'

export const Route = createFileRoute('/templates')({
  component: TemplatesRoute,
})

function TemplatesRoute() {
  const router = useRouter()
  return (
    <FeishuWorkspaceShell activePath="/templates" onNavigate={href => void router.navigate({ href })}>
      <TemplatesGalleryView />
    </FeishuWorkspaceShell>
  )
}
