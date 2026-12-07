import { createFileRoute } from '@tanstack/react-router'
import { SyncClientsPage } from '@/features/sync-clients'

export const Route = createFileRoute('/_authenticated/sync-clients/')({
  component: SyncClientsPage,
})
