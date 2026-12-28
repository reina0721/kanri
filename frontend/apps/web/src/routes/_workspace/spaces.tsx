import { createFileRoute } from '@tanstack/react-router'
import { SpacesDirectoryView } from '@/features/spaces-drive/views/SpacesDirectoryView'

export const Route = createFileRoute('/_workspace/spaces')({
  component: SpacesDirectoryView,
})
