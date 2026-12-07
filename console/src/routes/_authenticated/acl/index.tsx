import { createFileRoute } from '@tanstack/react-router'
import { AclCenterPage } from '@/features/acl'

export const Route = createFileRoute('/_authenticated/acl/')({
  component: AclCenterPage,
})
