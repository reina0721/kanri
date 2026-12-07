import { createFileRoute } from '@tanstack/react-router'
import { SetupWizardPage } from '@/features/setup'

export const Route = createFileRoute('/(auth)/setup')({
  component: SetupWizardPage,
})
