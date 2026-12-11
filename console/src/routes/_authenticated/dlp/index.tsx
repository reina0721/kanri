import { createFileRoute } from '@tanstack/react-router'
import { DlpCenterPage } from '@/features/dlp'

export const Route = createFileRoute('/_authenticated/dlp/')({
  component: DlpCenterPage,
})
