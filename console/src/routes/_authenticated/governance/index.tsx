import { createFileRoute } from '@tanstack/react-router'
import { GovernancePage } from '@/features/governance'

export const Route = createFileRoute('/_authenticated/governance/')({
  component: GovernancePage,
})
