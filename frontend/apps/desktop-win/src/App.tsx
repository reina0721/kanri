import { AppShellProvider, FeishuWorkspaceShell, useAppShell, type PageTreeNode } from '@kanri/app-shell'
import { Button, RollingNumber, Segmented, Switch } from '@kanri/design-system'
import { CloudDocStage } from '@kanri/domain-cloud-docs'
import { createDesktopWinHostPorts } from '@kanri/host-ports'
import { useEffect, useMemo, useState } from 'react'

function DesktopTrayPopoverView() {
  const { t, ports } = useAppShell()
  const [syncEnabled, setSyncEnabled] = useState(true)
  const [trayTab, setTrayTab] = useState<'spaces' | 'conflicts' | 'history' | 'settings'>('spaces')

  return (
    <main
      data-testid="desktop-tray-popover"
      style={{
        width: '100%',
        height: '100dvh',
        padding: 16,
        display: 'flex',
        flexDirection: 'column',
        gap: 14,
        background: 'var(--dkf-acrylic-bg-1, rgb(255 255 255 / 0.88))',
      }}
    >
      <header style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <strong style={{ fontSize: 16 }}>{t('brand.name')}</strong>
        <Switch checked={syncEnabled} onCheckedChange={setSyncEnabled} />
      </header>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: 12, borderRadius: 14, background: 'var(--dkf-inset-bg, rgb(0 0 0 / 0.034))' }}>
        <RollingNumber value={syncEnabled ? 128 : 0} />
        <Button variant="primary" shape="capsule" size="sm" onClick={() => void ports.windowChrome.openWorkspaceWindow()}>
          {t('nav.spaces')}
        </Button>
      </div>

      <Segmented
        ariaLabel={t('brand.name')}
        value={trayTab}
        onValueChange={v => setTrayTab(v as 'spaces' | 'conflicts' | 'history' | 'settings')}
        options={[
          { id: 'spaces', label: t('nav.spaces') },
          { id: 'conflicts', label: t('nav.inbox') },
          { id: 'history', label: t('nav.tasks') },
          { id: 'settings', label: t('nav.settings') },
        ]}
      />
    </main>
  )
}

function DesktopMainWorkspaceView() {
  const { ports, t, openTab } = useAppShell()
  const [nodes, setNodes] = useState<PageTreeNode[]>([])
  const [activeNodeId, setActiveNodeId] = useState<string>('welcome-local')

  useEffect(() => {
    return ports.windowChrome.subscribeDeepLinks(ev => {
      setActiveNodeId(ev.nodeId)
      openTab(
        {
          id: `node:${ev.nodeId}`,
          title: ev.nodeId,
          href: `/s/${ev.spaceId}/${ev.nodeId}`,
          suiteKind: 'doc',
          spaceId: ev.spaceId,
          nodeId: ev.nodeId,
        },
        { inSplit: ev.openInSplit },
      )
    })
  }, [openTab, ports.windowChrome])

  const createLocalFirstOfflineDoc = async () => {
    const clientNodeId = ports.localVault.generateUUIDv7()
    const now = Date.now()
    await ports.localVault.enqueueOfflineNode({
      clientNodeId,
      spaceId: 'default',
      kind: 'file',
      name: `${t('shell.newPage')}.kdoc`,
      suiteKind: 'doc',
      inlineText: '',
      createdAt: now,
      updatedAt: now,
    })
    setNodes(prev => [
      ...prev,
      {
        nodeId: clientNodeId,
        spaceId: 'default',
        title: t('shell.newPage'),
        suiteKind: 'doc',
        offlineDraft: true,
      },
    ])
    setActiveNodeId(clientNodeId)
  }

  return (
    <FeishuWorkspaceShell
      pageTree={nodes}
      onCreatePage={() => void createLocalFirstOfflineDoc()}
    >
      <CloudDocStage spaceId="default" nodeId={activeNodeId} />
    </FeishuWorkspaceShell>
  )
}

export function DesktopDualWindowApp() {
  const windowRole = useMemo<'workspace' | 'tray'>(() => {
    if (typeof window === 'undefined') return 'workspace'
    return new URLSearchParams(window.location.search).get('window') === 'tray' ? 'tray' : 'workspace'
  }, [])
  const [ports] = useState(() => createDesktopWinHostPorts({ windowRole }))

  return (
    <AppShellProvider ports={ports} initialLocale="zh-Hans">
      {windowRole === 'tray' ? <DesktopTrayPopoverView /> : <DesktopMainWorkspaceView />}
    </AppShellProvider>
  )
}
