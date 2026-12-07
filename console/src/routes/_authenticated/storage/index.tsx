import { createFileRoute } from '@tanstack/react-router'
import { StorageTopologyPage } from '@/features/storage'

export const Route = createFileRoute('/_authenticated/storage/')({
  component: StorageTopologyPage,
})
