import { createFileRoute } from '@tanstack/react-router'
import { ActionableInboxView } from '@/features/efficiency-ai/ActionableInboxView'

export const Route = createFileRoute('/_workspace/inbox')({
  component: ActionableInboxView,
})
