import { FeishuWorkspaceShell } from '@kanri/app-shell'
import { BitableWorkspaceStage } from '@kanri/domain-bitable'
import { CloudDocStage } from '@kanri/domain-cloud-docs'
import { FormsStudioWorkbench } from '@kanri/domain-forms-studio'
import { MindNoteStudio } from '@kanri/domain-mindnotes'
import { OfficePreviewStage } from '@kanri/domain-office-preview'
import { PresentationModeOverlay, type PresentationSlide } from '@kanri/domain-presentation'
import { SheetsWorkspaceStage } from '@kanri/domain-sheets'
import { WhiteboardStage } from '@kanri/domain-whiteboard'
import { createFileRoute, useRouter } from '@tanstack/react-router'
import { useState } from 'react'

export const Route = createFileRoute('/s/$spaceId/$nodeId')({
  component: SpaceNodeWorkspaceRoute,
})

function SpaceNodeWorkspaceRoute() {
  const { spaceId, nodeId } = Route.useParams()
  const router = useRouter()
  const [slides, setSlides] = useState<PresentationSlide[] | null>(null)

  const renderSuite = () => {
    if (nodeId.includes('form')) {
      return <FormsStudioWorkbench formTitle={nodeId} mode="survey" />
    }
    if (nodeId.includes('base')) {
      return (
        <BitableWorkspaceStage
          baseName={nodeId}
          nodeId={nodeId}
          fields={[{ fieldId: 'title', name: nodeId, type: 'text' }]}
        />
      )
    }
    if (nodeId.includes('sheet')) {
      return <SheetsWorkspaceStage sheetTitle={nodeId} />
    }
    if (nodeId.includes('board')) {
      return (
        <WhiteboardStage
          boardTitle={nodeId}
          onStartPresentation={() => setSlides([{ id: nodeId, heading: nodeId, body: '' }])}
        />
      )
    }
    if (nodeId.includes('mind')) {
      return (
        <MindNoteStudio
          title={nodeId}
          onStartPresentation={nodes => setSlides(nodes.map(n => ({ id: n.id, heading: n.text, body: '' })))}
        />
      )
    }
    if (nodeId.endsWith('.docx') || nodeId.endsWith('.xlsx') || nodeId.endsWith('.pptx') || nodeId.endsWith('.pdf')) {
      const ext = nodeId.split('.').pop() as 'docx' | 'xlsx' | 'pptx' | 'pdf'
      return <OfficePreviewStage fileName={nodeId} format={ext} />
    }
    return (
      <CloudDocStage
        spaceId={spaceId}
        nodeId={nodeId}
        onStartPresentation={(heading, blocks) => setSlides(blocks.map(b => ({ id: b.blockId, heading, body: b.text })))}
      />
    )
  }

  return (
    <FeishuWorkspaceShell activePath={`/s/${spaceId}/${nodeId}`} onNavigate={href => void router.navigate({ href })}>
      {renderSuite()}
      {slides ? <PresentationModeOverlay slides={slides} onExit={() => setSlides(null)} /> : null}
    </FeishuWorkspaceShell>
  )
}
