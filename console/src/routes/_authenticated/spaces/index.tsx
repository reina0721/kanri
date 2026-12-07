import { createFileRoute } from '@tanstack/react-router'
import { SpacesPage } from '@/features/spaces'

export const Route = createFileRoute('/_authenticated/spaces/')({
  component: SpacesPage,
})
