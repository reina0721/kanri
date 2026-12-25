import type { NodeLink } from '@kanri/contracts-sdk'
import { cn } from '@/lib/utils'
import { useSpacesStore } from '@/stores/spaces'
import { useTocPanelStore } from '@/stores/tocPanel'
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  FilePlus2,
  FileText,
  Link2,
  Loader2,
  PanelRightClose,
  PanelRightOpen,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

interface BacklinksPanelProps {
  currentSpaceId: string
  backlinks: NodeLink[]
  outgoingLinks?: NodeLink[]
  loading?: boolean
  standalone?: boolean
  inline?: boolean
  onCreateMissingPage?: (title: string) => void
}

export function BacklinksPanel({
  currentSpaceId,
  backlinks,
  outgoingLinks = [],
  loading = false,
  standalone = false,
  inline = false,
  onCreateMissingPage,
}: BacklinksPanelProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const spaces = useSpacesStore((s) => s.spaces)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const tocCollapsed = useTocPanelStore((s) => s.collapsed)
  const setTocCollapsed = useTocPanelStore((s) => s.setCollapsed)

  const [sectionOpen, setSectionOpen] = useState(true)

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  const brokenOutgoings = useMemo(
    () => outgoingLinks.filter((l) => l.broken && l.rawTarget),
    [outgoingLinks],
  )

  const openBacklink = (link: NodeLink) => {
    if (link.spaceId !== currentSpaceId) {
      setActiveSpaceId(link.spaceId)
    }
    navigate(`/s/${link.spaceId}/node/${link.sourceNodeId}`)
  }

  const contentBody = (
    <div className="space-y-2.5">
      {loading ? (
        <div className="flex items-center gap-1.5 py-2 text-xs text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin" />
          <span>{t('common.loading')}</span>
        </div>
      ) : backlinks.length === 0 ? (
        <p className="py-1 text-xs text-muted-foreground">{t('links.noBacklinks')}</p>
      ) : (
        <ul className="space-y-1">
          {backlinks.map((link) => {
            const isCrossSpace = link.spaceId !== currentSpaceId
            const spaceLabel = spacesById[link.spaceId]
            return (
              <li key={link.linkId}>
                <button
                  type="button"
                  onClick={() => openBacklink(link)}
                  className="group flex w-full flex-col gap-0.5 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-muted-surface/80"
                  data-testid={`backlink-item-${link.sourceNodeId}`}
                >
                  <span className="flex items-center gap-1.5 text-xs font-medium text-foreground group-hover:text-primary">
                    <FileText className="size-3.5 shrink-0 text-primary/80" />
                    <span className="truncate">
                      {link.sourceNodeName || link.sourcePath || link.sourceNodeId}
                    </span>
                  </span>
                  {(link.sourcePath || (isCrossSpace && spaceLabel)) && (
                    <span className="truncate pl-5 text-[10px] text-muted-foreground">
                      {isCrossSpace && spaceLabel ? `${spaceLabel} · ` : ''}
                      {link.sourcePath}
                    </span>
                  )}
                </button>
              </li>
            )
          })}
        </ul>
      )}

      {brokenOutgoings.length > 0 && (
        <div className="border-t pt-2 space-y-1">
          <p className="flex items-center gap-1 text-[11px] font-medium text-amber-700 dark:text-amber-300">
            <AlertTriangle className="size-3 shrink-0" />
            <span>{t('links.unresolvedLinksTitle', { count: brokenOutgoings.length })}</span>
          </p>
          <ul className="space-y-0.5">
            {brokenOutgoings.map((link) => (
              <li key={link.linkId} className="flex items-center justify-between gap-1 text-xs">
                <span className="truncate text-muted-foreground">{link.rawTarget}</span>
                {onCreateMissingPage && (
                  <button
                    type="button"
                    onClick={() => onCreateMissingPage(link.rawTarget)}
                    className="inline-flex shrink-0 items-center gap-0.5 rounded px-1 py-0.5 text-[11px] text-primary hover:bg-primary/10"
                    title={t('links.createMissingTooltip', { title: link.rawTarget })}
                  >
                    <FilePlus2 className="size-3" />
                    <span>{t('common.create')}</span>
                  </button>
                )}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )

  // Mobile/inline collapsible card beneath document
  if (inline) {
    return (
      <section
        className="rounded-xl border bg-card/50 p-4 xl:hidden"
        data-testid="backlinks-inline-panel"
      >
        <button
          type="button"
          onClick={() => setSectionOpen((v) => !v)}
          className="flex w-full items-center justify-between text-left"
        >
          <span className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            <Link2 className="size-3.5 text-primary" />
            <span>{t('links.backlinksTitle')}</span>
            <span className="rounded-full bg-muted px-1.5 py-0.2 text-[10px] font-medium">
              {backlinks.length}
            </span>
          </span>
          {sectionOpen ? (
            <ChevronDown className="size-4 text-muted-foreground" />
          ) : (
            <ChevronRight className="size-4 text-muted-foreground" />
          )}
        </button>
        {sectionOpen && <div className="mt-3">{contentBody}</div>}
      </section>
    )
  }

  // Standalone right-rail panel when document has no TOC headings
  if (standalone) {
    return (
      <nav
        className={cn(
          'page-viewer__toc-panel',
          tocCollapsed && 'page-viewer__toc-panel--collapsed',
        )}
        aria-label={t('links.backlinksTitle')}
        data-testid="backlinks-side-panel"
      >
        <div className="page-viewer__toc-panel-header">
          <p
            className={cn(
              'page-viewer__toc-panel-title flex items-center gap-1.5',
              tocCollapsed && 'page-viewer__toc-panel-hidden',
            )}
            aria-hidden={tocCollapsed}
          >
            <span>{t('links.backlinksTitle')}</span>
            <span className="rounded-full bg-muted px-1.5 text-[10px]">
              {backlinks.length}
            </span>
          </p>
          <button
            type="button"
            className="page-viewer__toc-panel-toggle-button"
            onClick={() => setTocCollapsed(!tocCollapsed)}
            title={tocCollapsed ? t('links.expandBacklinks') : t('links.collapseBacklinks')}
            aria-label={tocCollapsed ? t('links.expandBacklinks') : t('links.collapseBacklinks')}
          >
            {tocCollapsed ? <PanelRightOpen size={14} /> : <PanelRightClose size={14} />}
          </button>
        </div>
        <div
          className={cn(
            'page-viewer__toc-panel-list custom-scrollbar pr-2',
            tocCollapsed && 'page-viewer__toc-panel-hidden',
          )}
          aria-hidden={tocCollapsed}
        >
          {contentBody}
        </div>
      </nav>
    )
  }

  // Attached right-rail section underneath TocSidePanel (hides cleanly when right rail collapsed)
  if (tocCollapsed) return null
  return (
    <section
      className="mt-4 border-l border-border/70 pl-3 pr-2"
      aria-label={t('links.backlinksTitle')}
      data-testid="backlinks-side-panel"
    >
      <button
        type="button"
        onClick={() => setSectionOpen((v) => !v)}
        className="mb-2 flex w-full items-center justify-between text-left"
      >
        <span className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
          <Link2 className="size-3 text-primary" />
          <span>{t('links.backlinksTitle')}</span>
          <span className="rounded-full bg-muted px-1.5 text-[10px]">{backlinks.length}</span>
        </span>
        {sectionOpen ? (
          <ChevronDown className="size-3.5 text-muted-foreground" />
        ) : (
          <ChevronRight className="size-3.5 text-muted-foreground" />
        )}
      </button>
      {sectionOpen && <div className="max-h-64 overflow-y-auto custom-scrollbar">{contentBody}</div>}
    </section>
  )
}
