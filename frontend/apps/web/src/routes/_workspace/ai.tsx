import { createFileRoute } from '@tanstack/react-router'
import { AiAndMcpWorkspaceView } from '@/features/efficiency-ai/AiAndMcpWorkspaceView'

export const Route = createFileRoute('/_workspace/ai')({
  component: AiAndMcpWorkspaceView,
})
