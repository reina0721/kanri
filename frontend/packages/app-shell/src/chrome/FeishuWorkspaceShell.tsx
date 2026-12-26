import {
  Button,
  Calendar,
  CheckSquare,
  Columns2,
  FileText,
  FolderOpen,
  HardDrive,
  Home,
  Inbox,
  LayoutTemplate,
  Maximize2,
  Minimize2,
  PanelLeftClose,
  PanelLeftOpen,
  Pin,
  Plus,
  RollingNumber,
  Settings,
  Sparkles,
  X,
} from '@kanri/design-system'
import { useState, type ReactNode } from 'react'
import { useAppShell, type PageTreeNode } from '../workspace/AppShellProvider.tsx'

export interface FeishuWorkspaceShellProps {
  readonly activePath?: string
  readonly onNavigate?: (href: string) => void
  readonly pageTree?: readonly PageTreeNode[]
  readonly onCreatePage?: (parentId?: string) => void
  readonly splitContent?: ReactNode
  readonly sidePeekContent?: ReactNode
  readonly children: ReactNode
}

export function FeishuWorkspaceShell({
  activePath = '/',
  onNavigate,
  pageTree = [],
  onCreatePage,
  splitContent,
  sidePeekContent,
  children,
}: FeishuWorkspaceShellProps) {
  const {
    ports,
    t,
    tabs,
    activeTabId,
    activateTab,
    closeTab,
    togglePinTab,
    splitTabId,
    splitRatio,
    setSplitRatio,
    closeSplit,
    sidePeek,
    closeSidePeek,
    openTab,
    unreadInboxCount,
  } = useAppShell()

  const [treeCollapsed, setTreeCollapsed] = useState(false)
  const chromeMetrics = ports.viewport.getWindowChromeMetrics()

  const navItems = [
    { href: '/', key: 'nav.home', icon: Home },
    { href: '/inbox', key: 'nav.inbox', icon: Inbox, badge: unreadInboxCount },
    { href: '/tasks', key: 'nav.tasks', icon: CheckSquare },
    { href: '/calendar', key: 'nav.calendar', icon: Calendar },
    { href: '/spaces', key: 'nav.spaces', icon: FolderOpen },
    { href: '/drive', key: 'nav.drive', icon: HardDrive },
    { href: '/templates', key: 'nav.templates', icon: LayoutTemplate },
    { href: '/ai', key: 'nav.ai', icon: Sparkles, isAI: true },
  ] as const

  const handleNav = (href: string, label: string) => {
    onNavigate?.(href)
    openTab({
      id: `tab:${href}`,
      title: label,
      href,
      suiteKind: href === '/ai' ? 'ai' : href === '/drive' ? 'drive' : 'home',
    })
  }

  return (
    <div
      className="kanri-shell"
      style={
        {
          '--dkf-window-controls-inset': `${chromeMetrics.trailingControlsInset}px`,
        } as React.CSSProperties
      }
    >
      {/* Left Narrow Floating Acrylic App Rail */}
      <nav className="kanri-app-rail" aria-label={t('brand.name')}>
        <div className="kanri-app-rail__group">
          {navItems.map(item => {
            const Icon = item.icon
            const label = t(item.key)
            const isActive = activePath === item.href || (item.href !== '/' && activePath.startsWith(item.href))
            return (
              <button
                key={item.href}
                type="button"
                className="kanri-rail-btn"
                data-active={isActive ? 'true' : 'false'}
                data-ai={'isAI' in item && item.isAI ? 'true' : 'false'}
                title={label}
                aria-label={label}
                onClick={() => handleNav(item.href, label)}
              >
                <Icon size={18} />
                {'badge' in item && item.badge > 0 ? (
                  <span style={{ position: 'absolute', top: 3, right: 3, fontSize: 10 }}>
                    <RollingNumber value={item.badge} />
                  </span>
                ) : null}
              </button>
            )
          })}
        </div>
        <div className="kanri-app-rail__group">
          <button
            type="button"
            className="kanri-rail-btn"
            title={t('nav.settings')}
            aria-label={t('nav.settings')}
            data-active={activePath.startsWith('/settings') ? 'true' : 'false'}
            onClick={() => handleNav('/settings', t('nav.settings'))}
          >
            <Settings size={18} />
          </button>
        </div>
      </nav>

      {/* Collapsible Infinite Suffixless Knowledge Space Page Tree */}
      <aside
        className="kanri-page-tree"
        data-collapsed={treeCollapsed ? 'true' : 'false'}
        aria-label={t('shell.spacesTree')}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', padding: '4px 6px' }}>
          <span style={{ fontSize: 13, fontWeight: 700 }}>{t('shell.spacesTree')}</span>
          <Button
            variant="tertiary"
            size="sm"
            aria-label={t('shell.newPage')}
            onClick={() => onCreatePage?.()}
          >
            <Plus size={15} />
          </Button>
        </div>
        <div style={{ display: 'flex', flexDirection: 'column', gap: 2 }}>
          {pageTree.map(node => (
            <button
              key={node.nodeId}
              type="button"
              className="kanri-tab-pill"
              style={{ justifyContent: 'space-between', width: '100%' }}
              onClick={() => {
                const href = `/s/${node.spaceId}/${node.nodeId}`
                onNavigate?.(href)
                openTab({
                  id: `node:${node.nodeId}`,
                  title: node.title,
                  href,
                  suiteKind: node.suiteKind,
                  spaceId: node.spaceId,
                  nodeId: node.nodeId,
                  offlineDraft: node.offlineDraft,
                })
              }}
            >
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6, overflow: 'hidden' }}>
                <FileText size={14} />
                <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{node.title}</span>
              </span>
              {node.offlineDraft ? <span className="kanri-tab-pill__offline-dot" title={t('shell.offlineDraft')} /> : null}
            </button>
          ))}
        </div>
      </aside>

      {/* Main Stage Column: Elastic Multi-Tab Strip + Split Panes + Acrylic Side Peek */}
      <div className="kanri-stage-column">
        <header className="kanri-tab-strip">
          <button
            type="button"
            className="kanri-rail-btn"
            style={{ width: 30, height: 30 }}
            aria-label={treeCollapsed ? t('shell.expandTree') : t('shell.collapseTree')}
            onClick={() => setTreeCollapsed(v => !v)}
          >
            {treeCollapsed ? <PanelLeftOpen size={15} /> : <PanelLeftClose size={15} />}
          </button>

          <div className="kanri-tab-strip__list" role="tablist">
            {tabs.map(tab => {
              const active = tab.id === activeTabId
              return (
                <div
                  key={tab.id}
                  className="kanri-tab-pill"
                  data-active={active ? 'true' : 'false'}
                  onAuxClick={e => {
                    if (e.button === 1 && !tab.pinned) closeTab(tab.id)
                  }}
                >
                  <button
                    type="button"
                    role="tab"
                    tabIndex={active ? 0 : -1}
                    aria-selected={active}
                    style={{ border: 0, background: 'transparent', color: 'inherit', font: 'inherit', cursor: 'pointer', display: 'inline-flex', alignItems: 'center', gap: 6, padding: 0 }}
                    onClick={() => {
                      activateTab(tab.id)
                      onNavigate?.(tab.href)
                    }}
                  >
                    {tab.pinned ? <Pin size={12} /> : null}
                    {tab.offlineDraft ? <span className="kanri-tab-pill__offline-dot" /> : null}
                    <span>{tab.title}</span>
                  </button>
                  {!tab.pinned ? (
                    <button
                      type="button"
                      aria-label={t('shell.closeTab')}
                      style={{ border: 0, background: 'transparent', color: 'inherit', cursor: 'pointer', display: 'inline-flex', padding: 2 }}
                      onClick={() => closeTab(tab.id)}
                    >
                      <X size={12} />
                    </button>
                  ) : null}
                </div>
              )
            })}
          </div>

          <Button
            variant="tertiary"
            size="sm"
            aria-label={splitTabId ? t('shell.closeSplit') : t('shell.splitView')}
            onClick={() => {
              if (splitTabId) {
                closeSplit()
              } else if (tabs[0]) {
                openTab(tabs[0], { inSplit: true })
              }
            }}
          >
            <Columns2 size={15} />
          </Button>

          {ports.windowChrome.isDesktopHost ? (
            <div style={{ display: 'inline-flex', gap: 4 }}>
              <Button variant="tertiary" size="sm" aria-label={t('common.minimize')} onClick={() => void ports.windowChrome.minimize()}>
                <Minimize2 size={14} />
              </Button>
              <Button variant="tertiary" size="sm" aria-label={t('common.maximize')} onClick={() => void ports.windowChrome.toggleMaximize()}>
                <Maximize2 size={14} />
              </Button>
              <Button variant="tertiary" size="sm" aria-label={t('common.close')} onClick={() => void ports.windowChrome.closeToTray()}>
                <X size={14} />
              </Button>
            </div>
          ) : null}
        </header>

        <div className="kanri-panes">
          <main className="kanri-pane" style={{ flex: splitTabId ? splitRatio : 1 }}>
            {children}
          </main>

          {splitTabId ? (
            <>
              <button
                type="button"
                className="kanri-split-handle"
                aria-label={t('shell.splitView')}
                onDoubleClick={() => setSplitRatio(0.5)}
              />
              <section className="kanri-pane" style={{ flex: 1 - splitRatio }}>
                {splitContent ?? children}
              </section>
            </>
          ) : null}

          {sidePeek?.open ? (
            <aside className="kanri-side-peek" aria-label={sidePeek.title}>
              <div className="kanri-side-peek__header">
                <span style={{ fontWeight: 700, fontSize: 14 }}>{sidePeek.title}</span>
                <div style={{ display: 'inline-flex', gap: 4 }}>
                  <Button
                    variant="tertiary"
                    size="sm"
                    aria-label={t('shell.sidePeek.openInSplit')}
                    onClick={() => {
                      openTab(
                        {
                          id: `peek:${sidePeek.href}`,
                          title: sidePeek.title,
                          href: sidePeek.href,
                          suiteKind: sidePeek.suiteKind,
                          spaceId: sidePeek.spaceId,
                          nodeId: sidePeek.nodeId,
                        },
                        { inSplit: true },
                      )
                      closeSidePeek()
                    }}
                  >
                    <Columns2 size={14} />
                  </Button>
                  <Button
                    variant="tertiary"
                    size="sm"
                    aria-label={t('shell.sidePeek.close')}
                    onClick={closeSidePeek}
                  >
                    <X size={14} />
                  </Button>
                </div>
              </div>
              <div className="kanri-side-peek__body">{sidePeekContent}</div>
            </aside>
          ) : null}
        </div>
      </div>
    </div>
  )
}
