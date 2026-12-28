import { createFileRoute } from '@tanstack/react-router'
import { PublicFormRespondentView } from '@/features/forms-board-mind/forms/PublicFormRespondentView'

interface PublicFormSearch {
  preview?: boolean
}

function parsePreviewFlag(raw: unknown): boolean {
  if (raw === true || raw === 1) return true
  if (typeof raw === 'string') {
    const normalized = raw.trim().toLowerCase()
    return normalized === '1' || normalized === 'true'
  }
  return false
}

function PublicFormPage() {
  const { token } = Route.useParams()
  const search = Route.useSearch()
  return (
    <PublicFormRespondentView
      token={token}
      isPreviewRequested={Boolean(search.preview)}
    />
  )
}

export const Route = createFileRoute('/form/$token')({
  validateSearch: (search: Record<string, unknown>): PublicFormSearch => ({
    preview: parsePreviewFlag(search.preview) || undefined,
  }),
  component: PublicFormPage,
})
