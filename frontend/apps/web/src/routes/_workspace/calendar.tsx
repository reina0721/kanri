import { createFileRoute } from '@tanstack/react-router'
import { SpaceCalendarView } from '@/features/efficiency-ai/SpaceCalendarView'

export const Route = createFileRoute('/_workspace/calendar')({
  component: SpaceCalendarView,
})
