import { createFileRoute } from '@tanstack/react-router'
import { SharesHubView } from '@/features/spaces-drive/views/SharesHubView'

export const Route = createFileRoute('/_workspace/shares')({
  component: SharesHubView,
})
