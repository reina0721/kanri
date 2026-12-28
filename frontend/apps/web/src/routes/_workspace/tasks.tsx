import { createFileRoute } from '@tanstack/react-router'
import { TasksCenterView } from '@/features/efficiency-ai/TasksCenterView'

export const Route = createFileRoute('/_workspace/tasks')({
  component: TasksCenterView,
})
