import * as React from 'react'
import { ArrowLeftRight, Columns2, Maximize2, X } from 'lucide-react'
import { useWorkspaceTabsStore, type WorkspaceTab } from './tabsStore.ts'

export interface SplitWorkspaceStageProps {
  primaryContent: React.ReactNode
  renderSplitTab?: (tab: WorkspaceTab) => React.ReactNode
  renderSidePeek?: (routePath: string, spaceId?: string, nodeId?: string) => React.ReactNode
  labels: {
    swapPanes: string
    closeSplit: string
    pinToSplit: string
    openFullTab: string
    closePeek: string
  }
}

export function SplitWorkspaceStage({
  primaryContent,
  renderSplitTab,
  renderSidePeek,
  labels,
}: SplitWorkspaceStageProps) {
  const tabs = useWorkspaceTabsStore((s) => s.tabs)
  const splitTabId = useWorkspaceTabsStore((s) => s.splitTabId)
  const splitRatio = useWorkspaceTabsStore((s) => s.splitRatio)
  const setSplitRatio = useWorkspaceTabsStore((s) => s.setSplitRatio)
  const setSplitTab = useWorkspaceTabsStore((s) => s.setSplitTab)
  const swapSplitPanes = useWorkspaceTabsStore((s) => s.swapSplitPanes)
  const sidePeek = useWorkspaceTabsStore((s) => s.sidePeek)
  const closeSidePeek = useWorkspaceTabsStore((s) => s.closeSidePeek)
  const pinSidePeekToSplit = useWorkspaceTabsStore((s) => s.pinSidePeekToSplit)
  const promoteSidePeekToTab = useWorkspaceTabsStore((s) => s.promoteSidePeekToTab)

  const containerRef = React.useRef<HTMLDivElement>(null)
  const splitTab = splitTabId ? tabs.find((t) => t.id === splitTabId) ?? null : null

  React.useEffect(() => {
    if (!sidePeek?.open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeSidePeek()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [sidePeek?.open, closeSidePeek])

  const onSplitterPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    const container = containerRef.current
    if (!container) return
    e.currentTarget.setPointerCapture(e.pointerId)
    const rect = container.getBoundingClientRect()
    const onMove = (ev: PointerEvent) => {
      if (rect.width <= 0) return
      const next = (ev.clientX - rect.left) / rect.width
      setSplitRatio(next)
    }
    const onUp = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }

  return (
    <div ref={containerRef} className="relative flex min-h-0 flex-1 overflow-hidden">
      <div
        className="min-w-0 min-h-0 flex flex-col overflow-hidden"
        style={{ flexBasis: splitTab && renderSplitTab ? `${splitRatio * 100}%` : '100%', flexGrow: 1 }}
      >
        {primaryContent}
      </div>

      {splitTab && renderSplitTab && (
        <>
          <div
            role="separator"
            aria-orientation="vertical"
            aria-valuenow={Math.round(splitRatio * 100)}
            aria-valuemin={25}
            aria-valuemax={75}
            tabIndex={0}
            onPointerDown={onSplitterPointerDown}
            onDoubleClick={() => setSplitRatio(0.5)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowLeft') setSplitRatio(splitRatio - 0.05)
              if (e.key === 'ArrowRight') setSplitRatio(splitRatio + 0.05)
            }}
            className="group relative z-10 flex w-2 shrink-0 cursor-col-resize items-center justify-center bg-transparent hover:bg-[var(--accent)] transition-colors"
          >
            <div className="h-10 w-1 rounded-full bg-[var(--border)] group-hover:bg-[var(--primary)] transition-colors" />
          </div>

          <section
            className="min-w-0 min-h-0 flex flex-col overflow-hidden border-l border-[var(--border)] bg-[var(--background)]"
            style={{ flexBasis: `${(1 - splitRatio) * 100}%`, flexGrow: 1 }}
          >
            <header className="kanri-acrylic flex h-9 shrink-0 items-center justify-between gap-2 px-3 border-b border-[var(--border)]">
              <div className="flex min-w-0 items-center gap-1.5 text-xs font-medium">
                {splitTab.icon && <span>{splitTab.icon}</span>}
                <span className="truncate">{splitTab.title}</span>
              </div>
              <div className="flex items-center gap-1">
                <button
                  type="button"
                  title={labels.swapPanes}
                  aria-label={labels.swapPanes}
                  onClick={swapSplitPanes}
                  className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
                >
                  <ArrowLeftRight className="h-3.5 w-3.5" />
                </button>
                <button
                  type="button"
                  title={labels.closeSplit}
                  aria-label={labels.closeSplit}
                  onClick={() => setSplitTab(null)}
                  className="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            </header>
            <div className="min-h-0 flex-1 overflow-auto">{renderSplitTab(splitTab)}</div>
          </section>
        </>
      )}

      {sidePeek?.open && renderSidePeek && (
        <aside
          aria-label={sidePeek.title}
          className="kanri-acrylic absolute right-3 top-3 bottom-3 z-30 flex w-[min(560px,92vw)] flex-col overflow-hidden rounded-2xl"
        >
          <header className="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-[var(--border)] px-4">
            <span className="truncate text-sm font-semibold">{sidePeek.title}</span>
            <div className="flex items-center gap-1">
              <button
                type="button"
                title={labels.pinToSplit}
                aria-label={labels.pinToSplit}
                onClick={pinSidePeekToSplit}
                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
              >
                <Columns2 className="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                title={labels.openFullTab}
                aria-label={labels.openFullTab}
                onClick={promoteSidePeekToTab}
                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
              >
                <Maximize2 className="h-3.5 w-3.5" />
              </button>
              <button
                type="button"
                title={labels.closePeek}
                aria-label={labels.closePeek}
                onClick={closeSidePeek}
                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </header>
          <div className="min-h-0 flex-1 overflow-auto">
            {renderSidePeek(sidePeek.routePath, sidePeek.spaceId, sidePeek.nodeId)}
          </div>
        </aside>
      )}
    </div>
  )
}
