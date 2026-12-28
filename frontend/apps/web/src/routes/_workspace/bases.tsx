import { createFileRoute } from '@tanstack/react-router'
import { BasesDirectoryView } from '@/features/tables-sheets/BasesDirectoryView'

export const Route = createFileRoute('/_workspace/bases')({
  component: BasesDirectoryView,
})
