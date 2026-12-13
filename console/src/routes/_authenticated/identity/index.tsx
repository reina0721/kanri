import { createFileRoute } from '@tanstack/react-router'
import { IdentityConsolePage } from '@/features/identity'

export const Route = createFileRoute('/_authenticated/identity/')({
  component: IdentityConsolePage,
})
