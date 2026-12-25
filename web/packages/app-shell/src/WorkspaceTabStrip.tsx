import * as React from 'react'
import { Columns2, FileText, Pin, Plus, X } from 'lucide-react'
import { useWorkspaceTabsStore, type WorkspaceTab } from './tabsStore.ts'

export interface WorkspaceTabStripProps {
  onNavigateTab: (tab: WorkspaceTab) => void
  onCreateQuickDoc?: () => void
  labels: {
    newDocTooltip: string
    pinTab: string
    unpinTab: string
    openInSplit: string
    closeTab: string
  }
}

export function WorkspaceTabStrip({ onNavigateTab, onCreateQuickDoc, labels }: WorkspaceTabStripProps) {
  const tabs = useWorkspaceTabsStore((s) => s.tabs)
  const primaryTabId = useWorkspaceTabsStore((s) => s.primaryTabId)
  const splitTabId = useWorkspaceTabsStore((s) => s.splitTabId)
  const activateTab = useWorkspaceTabsStore((s) => s.activateTab)
  const closeTab = useWorkspaceTabsStore((s) => s.closeTab)
  const togglePinTab = useWorkspaceTabsStore((s) => s.togglePinTab)
  const reorderTab = useWorkspaceTabsStore((s) => s.reorderTab)
  const setSplitTab = useWorkspaceTabsStore((s) => s.setSplitTab)

  const [dragIndex, setDragIndex] = React.useState<number | null>(null)

  React.useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.altKey && e.key >= '1' && e.key <= '9') {
        const idx = Number(e.key) - 1
        const target = tabs[idx]
        if (target) {
          e.preventDefault()
          activateTab(target.id)
          onNavigateTab(target)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [tabs, activateTab, onNavigateTab])

  if (tabs.length === 0 && !onCreateQuickDoc) return null

  return (
    <div
      role="tablist"
      className="kanri-acrylic flex h-10 shrink-0 items-center gap-1 overflow-x-auto px-2 border-b border-[var(--border)] select-none"
    >
      {tabs.map((tab, idx) => {
        const isPrimary = tab.id === primaryTabId
        const isSplit = tab.id === splitTabId
        return (
          <div
            key={tab.id}
            role="tab"
            aria-selected={isPrimary}
            draggable
            onDragStart={() => setDragIndex(idx)}
            onDragOver={(e) => e.preventDefault()}
            onDrop={() => {
              if (dragIndex !== null && dragIndex !== idx) {
                reorderTab(dragIndex, idx)
              }
              setDragIndex(null)
            }}
            onDragEnd={() => setDragIndex(null)}
            onMouseDown={(e) => {
              if (e.button === 1 && !tab.pinned) {
                e.preventDefault()
                closeTab(tab.id)
              }
            }}
            onClick={(e) => {
              if (e.altKey) {
                setSplitTab(tab.id)
                return
              }
              activateTab(tab.id)
              onNavigateTab(tab)
            }}
            className={[
              'group relative flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3 text-xs font-medium transition-all duration-150',
              tab.pinned ? 'max-w-[110px]' : 'max-w-[200px]',
              isPrimary
                ? 'bg-[var(--card)] text-[var(--foreground)] shadow-sm ring-1 ring-[var(--primary)]/30'
                : isSplit
                  ? 'bg-[var(--accent)] text-[var(--accent-foreground)]'
                  : 'text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]',
            ].join(' ')}
          >
            {tab.icon ? (
              <span className="shrink-0 text-sm leading-none">{tab.icon}</span>
            ) : (
              <FileText className="h-3.5 w-3.5 shrink-0 opacity-75" />
            )}
            <span className="truncate">{tab.title}</span>
            {tab.dirty && (
              <span
                className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--primary)] animate-pulse"
                aria-hidden="true"
              />
            )}
            <div className="ml-0.5 flex items-center gap-0.5 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100">
              <button
                type="button"
                title={tab.pinned ? labels.unpinTab : labels.pinTab}
                aria-label={tab.pinned ? labels.unpinTab : labels.pinTab}
                onClick={(e) => {
                  e.stopPropagation()
                  togglePinTab(tab.id)
                }}
                className="inline-flex h-4 w-4 items-center justify-center rounded-full hover:bg-[var(--secondary)]"
              >
                <Pin className={tab.pinned ? 'h-2.5 w-2.5 text-[var(--primary)]' : 'h-2.5 w-2.5'} />
              </button>
              {!isPrimary && (
                <button
                  type="button"
                  title={labels.openInSplit}
                  aria-label={labels.openInSplit}
                  onClick={(e) => {
                    e.stopPropagation()
                    setSplitTab(tab.id)
                  }}
                  className="inline-flex h-4 w-4 items-center justify-center rounded-full hover:bg-[var(--secondary)]"
                >
                  <Columns2 className="h-2.5 w-2.5" />
                </button>
              )}
              {!tab.pinned && (
                <button
                  type="button"
                  title={labels.closeTab}
                  aria-label={labels.closeTab}
                  onClick={(e) => {
                    e.stopPropagation()
                    closeTab(tab.id)
                  }}
                  className="inline-flex h-4 w-4 items-center justify-center rounded-full hover:bg-[var(--secondary)]"
                >
                  <X className="h-2.5 w-2.5" />
                </button>
              )}
            </div>
          </div>
        )
      })}
      {onCreateQuickDoc && (
        <button
          type="button"
          onClick={onCreateQuickDoc}
          title={labels.newDocTooltip}
          aria-label={labels.newDocTooltip}
          className="kanri-tactile ml-1 inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
        >
          <Plus className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  )
}
