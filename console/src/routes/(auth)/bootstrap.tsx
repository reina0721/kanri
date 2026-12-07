import { createFileRoute } from '@tanstack/react-router'
import { BootstrapPage } from '@/features/auth/bootstrap'

export const Route = createFileRoute('/(auth)/bootstrap')({
  component: BootstrapPage,
})
