import { FeishuWorkspaceShell, useAppShell, type PageTreeNode } from '@kanri/app-shell'
import {
  Badge,
  Button,
  ProgressBar,
  Segmented,
} from '@kanri/design-system'
import { AIAgentWorkspace } from '@kanri/domain-ai-agent'
import { SettingsWorkspaceView } from '@kanri/domain-auth-settings'
import { CalendarWorkspaceView, TasksWorkspaceView } from '@kanri/domain-calendar-tasks'
import { CloudDocStage } from '@kanri/domain-cloud-docs'
import { DriveWorkspaceView } from '@kanri/domain-drive'
import { InboxWorkspaceView } from '@kanri/domain-inbox'
import { TemplatesGalleryView } from '@kanri/domain-templates'
import { useEffect, useMemo, useState } from 'react'
import { desktopBridge } from '../lib/bridge.ts'
import { useDesktopStore, type DesktopTab } from '../stores/desktopStore.tsx'
import type { SpaceView } from '../types.ts'
import { HistoryView } from './HistoryView.tsx'
import { OnboardingView } from './OnboardingView.tsx'
import { PendingDiffView } from './PendingDiffView.tsx'
import { SettingsView } from './SettingsView.tsx'
import { SpacesDashboard } from './SpacesDashboard.tsx'
import { TrayHeader } from './TrayHeader.tsx'

function parseKanriDeepLink(rawUri: string): { spaceId: string; nodeId: string } | null {
  try {
    const parsed = new URL(rawUri)
    const parts = [parsed.hostname, ...parsed.pathname.split('/')]
      .map(s => s.trim())
      .filter(Boolean)
    if (parts[0] === 's' && parts[1]) {
      return { spaceId: parts[1], nodeId: parts[2] ?? 'index' }
    }
    if (parts[0] === 'space' && parts[1]) {
      return { spaceId: parts[1], nodeId: parts[2] ?? 'index' }
    }
    if (parts[0] && parts[1]) {
      return { spaceId: parts[0], nodeId: parts[1] }
    }
  } catch {
    // ignore malformed URI
  }
  return null
}

export function DesktopWorkspaceView() {
  const { ports, t: shellT, openTab } = useAppShell()
  const {
    snapshot,
    loading,
    activeTab,
    setActiveTab,
    setSelectedSpaceId,
    t,
  } = useDesktopStore()

  const [activePath, setActivePath] = useState<string>('/spaces')
  const [offlineNodes, setOfflineNodes] = useState<PageTreeNode[]>([])
  const [activeDoc, setActiveDoc] = useState<{ spaceId: string; nodeId: string }>({
    spaceId: 'default',
    nodeId: 'welcome-local',
  })
  const [offlineModeAccepted, setOfflineModeAccepted] = useState(false)

  useEffect(() => {
    const unsubHost = ports.windowChrome.subscribeDeepLinks(ev => {
      setActiveDoc({ spaceId: ev.spaceId, nodeId: ev.nodeId })
      const href = `/s/${ev.spaceId}/${ev.nodeId}`
      setActivePath(href)
      openTab(
        {
          id: `node:${ev.nodeId}`,
          title: ev.nodeId,
          href,
          suiteKind: 'doc',
          spaceId: ev.spaceId,
          nodeId: ev.nodeId,
        },
        { inSplit: ev.openInSplit },
      )
    })

    const unsubWails = desktopBridge.subscribeDeepLinks(uri => {
      const target = parseKanriDeepLink(uri)
      if (!target) return
      setActiveDoc(target)
      const href = `/s/${target.spaceId}/${target.nodeId}`
      setActivePath(href)
      openTab({
        id: `node:${target.nodeId}`,
        title: target.nodeId,
        href,
        suiteKind: 'doc',
        spaceId: target.spaceId,
        nodeId: target.nodeId,
      })
    })

    return () => {
      unsubHost()
      unsubWails()
    }
  }, [openTab, ports.windowChrome])

  const pageTree = useMemo<PageTreeNode[]>(() => {
    const mountedNodes: PageTreeNode[] = (snapshot?.spaces ?? []).map(sp => ({
      nodeId: `space-root-${sp.spaceId}`,
      spaceId: sp.spaceId,
      title: sp.spaceName,
      suiteKind: 'doc',
    }))
    return [...mountedNodes, ...offlineNodes]
  }, [snapshot?.spaces, offlineNodes])

  const createLocalFirstOfflineDoc = async () => {
    const clientNodeId = ports.localVault.generateUUIDv7()
    const spaceId = snapshot?.spaces[0]?.spaceId ?? 'default'
    const now = Date.now()
    await ports.localVault.enqueueOfflineNode({
      clientNodeId,
      spaceId,
      kind: 'file',
      name: `${shellT('shell.newPage')}.kdoc`,
      suiteKind: 'doc',
      inlineText: '',
      createdAt: now,
      updatedAt: now,
    })
    setOfflineNodes(prev => [
      ...prev,
      {
        nodeId: clientNodeId,
        spaceId,
        title: shellT('shell.newPage'),
        suiteKind: 'doc',
        offlineDraft: true,
      },
    ])
    const href = `/s/${spaceId}/${clientNodeId}`
    setActiveDoc({ spaceId, nodeId: clientNodeId })
    setActivePath(href)
    openTab({
      id: `node:${clientNodeId}`,
      title: shellT('shell.newPage'),
      href,
      suiteKind: 'doc',
      spaceId,
      nodeId: clientNodeId,
      offlineDraft: true,
    })
  }

  const handleOpenSpaceInWorkspace = (sp: SpaceView) => {
    setSelectedSpaceId(sp.spaceId)
    const nodeId = `space-root-${sp.spaceId}`
    const href = `/s/${sp.spaceId}/${nodeId}`
    setActiveDoc({ spaceId: sp.spaceId, nodeId })
    setActivePath(href)
    openTab({
      id: `node:${nodeId}`,
      title: sp.spaceName,
      href,
      suiteKind: 'doc',
      spaceId: sp.spaceId,
      nodeId,
    })
  }

  const handleNavigate = (href: string) => {
    setActivePath(href)
    if (href.startsWith('/s/')) {
      const parts = href.slice(3).split('/')
      const spaceId = parts[0]
      const nodeId = parts[1]
      if (spaceId && nodeId) {
        setActiveDoc({ spaceId, nodeId })
      }
    }
  }

  const totalPending = snapshot
    ? snapshot.spaces.reduce(
        (acc, sp) => acc + sp.pendingCount + sp.conflictCount + sp.deniedCount + sp.invalidCount,
        0,
      )
    : 0

  const renderMainContent = () => {
    if (activePath.startsWith('/s/')) {
      return <CloudDocStage spaceId={activeDoc.spaceId} nodeId={activeDoc.nodeId} />
    }
    if (activePath === '/drive') {
      return (
        <DriveWorkspaceView
          onRevealLocalFolder={() => void desktopBridge.openWorkspace()}
        />
      )
    }
    if (activePath === '/inbox') {
      return <InboxWorkspaceView />
    }
    if (activePath === '/tasks') {
      return <TasksWorkspaceView />
    }
    if (activePath === '/calendar') {
      return <CalendarWorkspaceView />
    }
    if (activePath === '/templates') {
      return <TemplatesGalleryView onUseTemplate={() => void createLocalFirstOfflineDoc()} />
    }
    if (activePath === '/ai') {
      return (
        <AIAgentWorkspace
          consoleUrl={
            snapshot?.account?.serverUrl
              ? `${snapshot.account.serverUrl}/console`
              : '/console'
          }
        />
      )
    }
    if (activePath.startsWith('/settings')) {
      return (
        <div className="kdesk-workspace-sync">
          {snapshot?.signedIn ? <SettingsView snapshot={snapshot} wideLayout /> : null}
          <SettingsWorkspaceView />
        </div>
      )
    }

    // Default / & /spaces: Full Windows Sync Center inside the Main Workspace Window
    if (loading && !snapshot) {
      return (
        <div className="kdesk-workspace-sync">
          <ProgressBar value={null} ariaLabel={t('common.loading')} />
        </div>
      )
    }

    if (!snapshot || !snapshot.signedIn) {
      if (offlineModeAccepted) {
        return (
          <div className="kdesk-workspace-sync">
            <div className="kdesk-workspace-banner">
              <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                <Badge tone="soft">{t('workspace.localDraftMode')}</Badge>
              </div>
              <Button
                size="sm"
                variant="primary"
                shape="capsule"
                onClick={() => setOfflineModeAccepted(false)}
              >
                {t('workspace.connectServerBtn')}
              </Button>
            </div>
            <CloudDocStage spaceId={activeDoc.spaceId} nodeId={activeDoc.nodeId} />
          </div>
        )
      }
      return (
        <OnboardingView
          workspaceMode
          onContinueOffline={() => setOfflineModeAccepted(true)}
        />
      )
    }

    return (
      <div className="kdesk-workspace-sync" data-testid="desktop-workspace-sync-center">
        <div style={{ borderRadius: 'var(--dkf-radius-lg)', overflow: 'hidden', boxShadow: 'var(--dkf-shadow-air)' }}>
          <TrayHeader snapshot={snapshot} showWorkspaceLaunch={false} />
        </div>

        <div className="kdesk-inline-row" style={{ justifyContent: 'space-between', flexWrap: 'wrap' }}>
          <h1 style={{ margin: 0, fontSize: 18, fontWeight: 750 }}>
            {t('workspace.syncCenterTitle')}
          </h1>
          <Segmented
            ariaLabel={t('workspace.syncCenterTitle')}
            size="sm"
            value={activeTab}
            onValueChange={val => setActiveTab(val as DesktopTab)}
            options={[
              { id: 'spaces', label: t('nav.spaces') },
              {
                id: 'changes',
                label:
                  totalPending > 0 ? `${t('nav.changes')} (${totalPending})` : t('nav.changes'),
              },
              { id: 'history', label: t('nav.history') },
              { id: 'settings', label: t('nav.settings') },
            ]}
          />
        </div>

        {activeTab === 'spaces' ? (
          <SpacesDashboard
            snapshot={snapshot}
            wideLayout
            onOpenSpaceInWorkspace={handleOpenSpaceInWorkspace}
          />
        ) : null}
        {activeTab === 'changes' ? <PendingDiffView snapshot={snapshot} wideLayout /> : null}
        {activeTab === 'history' ? <HistoryView snapshot={snapshot} wideLayout /> : null}
        {activeTab === 'settings' ? <SettingsView snapshot={snapshot} wideLayout /> : null}
      </div>
    )
  }

  return (
    <FeishuWorkspaceShell
      activePath={activePath}
      onNavigate={handleNavigate}
      pageTree={pageTree}
      onCreatePage={() => void createLocalFirstOfflineDoc()}
    >
      {renderMainContent()}
    </FeishuWorkspaceShell>
  )
}
