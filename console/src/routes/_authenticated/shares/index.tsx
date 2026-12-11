import { createFileRoute } from '@tanstack/react-router'
import { SharesPage } from '@/features/shares'

export const Route = createFileRoute('/_authenticated/shares/')({
  component: SharesPage,
})
