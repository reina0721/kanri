import { createFileRoute } from '@tanstack/react-router'
import { SystemOpsPage } from '@/features/system'

export const Route = createFileRoute('/_authenticated/system/')({
  component: SystemOpsPage,
})
