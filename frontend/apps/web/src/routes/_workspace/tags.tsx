import { createFileRoute } from '@tanstack/react-router'
import { TagsBrowserView } from '@/features/spaces-drive/views/TagsBrowserView'

export const Route = createFileRoute('/_workspace/tags')({
  component: TagsBrowserView,
})
