import { createFileRoute } from '@tanstack/react-router'
import { RecentFilesView } from '@/features/spaces-drive/views/RecentFilesView'

export const Route = createFileRoute('/_workspace/recent')({
  component: RecentFilesView,
})
