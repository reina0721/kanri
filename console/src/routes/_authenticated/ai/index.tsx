import { createFileRoute } from '@tanstack/react-router'
import { AiConsolePage } from '@/features/ai'

export const Route = createFileRoute('/_authenticated/ai/')({
  component: AiConsolePage,
})
