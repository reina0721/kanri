import { createContext } from 'react'
import { createPreviewSession } from '@/lib/api/nodes'
import type { ShareAccessPayload } from '@/lib/api/types'
import type { NodeReference } from '@/lib/nodeUri'

export interface AttachmentAccess {
  name: string
  mimeType?: string
  previewKind?: string
  sizeBytes?: number
  previewUrl?: string
  rawStreamUrl?: string
  downloadUrl?: string
  watermarkEnabled?: boolean
  watermarkText?: string
  canDownload: boolean
}

export async function workspaceAttachment({
  spaceId,
  nodeId,
}: NodeReference): Promise<AttachmentAccess> {
  const session = await createPreviewSession(spaceId, nodeId)
  return {
    ...session,
    name: session.filename,
    previewUrl: session.streamUrl,
    rawStreamUrl: session.rawStreamUrl,
  }
}

export const SharedAttachmentContext = createContext<{
  open: (payload: ShareAccessPayload) => void
  load: (ref: NodeReference) => Promise<ShareAccessPayload>
} | null>(null)
