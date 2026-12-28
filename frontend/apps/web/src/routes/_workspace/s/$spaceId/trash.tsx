import { createFileRoute } from '@tanstack/react-router'
import { SpaceTrashView } from '@/features/spaces-drive/views/SpaceTrashView'

function SpaceTrashPage() {
  const { spaceId } = Route.useParams()
  return <SpaceTrashView spaceId={spaceId} />
}

export const Route = createFileRoute('/_workspace/s/$spaceId/trash')({
  component: SpaceTrashPage,
})
