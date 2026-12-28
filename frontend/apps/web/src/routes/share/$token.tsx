import { createFileRoute } from '@tanstack/react-router'
import '@/features/collaboration/i18n'
import { PublicShareLandingView } from '@/features/collaboration/PublicShareLandingView'
import { FilePreviewStage } from '@/features/preview/FilePreviewStage'

function PublicShareRoutePage() {
  const { token } = Route.useParams()

  return (
    <PublicShareLandingView
      token={token}
      renderPreview={(ctx) => (
        <FilePreviewStage
          spaceId={ctx.data.spaceId}
          node={{
            nodeId: ctx.nodeIdOverride ?? ctx.data.nodeId,
            spaceId: ctx.data.spaceId,
            name: ctx.data.name,
            kind: ctx.data.kind,
            mimeType: ctx.data.mimeType,
            sizeBytes: ctx.data.sizeBytes,
          }}
          shareContext={{
            token: ctx.token,
            password: ctx.password,
            viewToken: ctx.viewToken ?? ctx.data.viewToken,
            allowDownload: ctx.data.mode === 'preview_and_download',
            watermarkText: ctx.data.watermarkEnabled ? ctx.data.watermarkText : undefined,
          }}
        />
      )}
    />
  )
}

export const Route = createFileRoute('/share/$token')({
  component: PublicShareRoutePage,
})
