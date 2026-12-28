import { Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { Loader2 } from 'lucide-react'
import { SpaceSettingsView } from '@/features/spaces-drive/views/SpaceSettingsView'

function SpaceSettingsPage() {
  const { spaceId } = Route.useParams()
  return (
    <Suspense
      fallback={
        <div className="flex justify-center py-20 text-muted-foreground">
          <Loader2 className="size-6 animate-spin" />
        </div>
      }
    >
      <SpaceSettingsView spaceId={spaceId} />
    </Suspense>
  )
}

export const Route = createFileRoute('/_workspace/s/$spaceId/settings')({
  component: SpaceSettingsPage,
})
