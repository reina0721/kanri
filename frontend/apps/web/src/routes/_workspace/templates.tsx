import { createFileRoute } from '@tanstack/react-router'
import { TemplatesCenterView } from '@/features/forms-board-mind/templates/TemplatesCenterView'

export const Route = createFileRoute('/_workspace/templates')({
  component: TemplatesCenterView,
})
