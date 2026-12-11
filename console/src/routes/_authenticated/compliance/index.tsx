import { createFileRoute } from '@tanstack/react-router'
import { CompliancePage } from '@/features/compliance'

export const Route = createFileRoute('/_authenticated/compliance/')({
  component: CompliancePage,
})
