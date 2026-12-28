import { createFileRoute } from '@tanstack/react-router'
import { PersonalDriveView } from '@/features/spaces-drive/views/PersonalDriveView'

export const Route = createFileRoute('/_workspace/drive')({
  component: PersonalDriveView,
})
