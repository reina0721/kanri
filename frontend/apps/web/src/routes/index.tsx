import { FeishuWorkspaceShell, useAppShell, type PageTreeNode } from '@kanri/app-shell'
import { CloudDocStage } from '@kanri/domain-cloud-docs'
import { PresentationModeOverlay, type PresentationSlide } from '@kanri/domain-presentation'
import { createFileRoute, useRouter } from '@tanstack/react-router'
import { useState } from 'react'

export const Route = createFileRoute('/')({
  component: WorkspaceHomeRoute,
})

function WorkspaceHomeRoute() {
  const router = useRouter()
  const { t, ports } = useAppShell()
  const [nodes, setNodes] = useState<PageTreeNode[]>([
    { nodeId: 'welcome-doc', spaceId: 'default', title: t('shell.suite.doc'), suiteKind: 'doc' },
    { nodeId: 'product-form', spaceId: 'default', title: t('shell.suite.form'), suiteKind: 'form' },
    { nodeId: 'roadmap-base', spaceId: 'default', title: t('shell.suite.bitable'), suiteKind: 'bitable' },
    { nodeId: 'budget-sheet', spaceId: 'default', title: t('shell.suite.sheet'), suiteKind: 'sheet' },
    { nodeId: 'arch-board', spaceId: 'default', title: t('shell.suite.whiteboard'), suiteKind: 'whiteboard' },
    { nodeId: 'strategy-mind', spaceId: 'default', title: t('shell.suite.mindnote'), suiteKind: 'mindnote' },
  ])
  const [slides, setSlides] = useState<PresentationSlide[] | null>(null)

  const createZeroModalPage = () => {
    const newId = ports.localVault.generateUUIDv7()
    setNodes(prev => [...prev, { nodeId: newId, spaceId: 'default', title: t('shell.newPage'), suiteKind: 'doc' }])
    void router.navigate({ href: `/s/default/${newId}` })
  }

  return (
    <FeishuWorkspaceShell
      activePath="/"
      pageTree={nodes}
      onNavigate={href => void router.navigate({ href })}
      onCreatePage={createZeroModalPage}
    >
      <CloudDocStage
        spaceId="default"
        nodeId="welcome-doc"
        initialTitle={t('brand.name')}
        onStartPresentation={(heading, blocks) => {
          setSlides(
            blocks.map(b => ({
              id: b.blockId,
              heading,
              body: b.text,
            })),
          )
        }}
      />
      {slides ? <PresentationModeOverlay slides={slides} onExit={() => setSlides(null)} /> : null}
    </FeishuWorkspaceShell>
  )
}
