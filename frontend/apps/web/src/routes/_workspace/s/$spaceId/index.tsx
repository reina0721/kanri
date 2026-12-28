import { createFileRoute } from '@tanstack/react-router'
import { SpaceOverviewView } from '@/features/spaces-drive/views/SpaceOverviewView'

function SpaceOverviewPage() {
  const { spaceId } = Route.useParams()
  return <SpaceOverviewView spaceId={spaceId} />
}

export const Route = createFileRoute('/_workspace/s/$spaceId/')({
  component: SpaceOverviewPage,
})
