import { createFileRoute } from '@tanstack/react-router'
import { WorkbenchHomeView } from '@/features/efficiency-ai/WorkbenchHomeView'

export const Route = createFileRoute('/_workspace/')({
  component: WorkbenchHomeView,
})
