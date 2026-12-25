import { FileCategoryBadge, FileTypeIcon } from '@/components/FileTypeIcon'
import { Button } from '@kanri/design-system/office'
import { BacklinksPanel } from '@/features/links/BacklinksPanel'
import type { NodeLink, Space, SpaceNode } from '@kanri/contracts-sdk'
import { copyTextToClipboard } from '@/lib/clipboard'
import { formatBytes } from '@/lib/config'
import { contentWidthMaxClass, nextContentWidth, type ContentWidth } from '@/lib/contentWidth'
import { cn } from '@/lib/utils'
import { useLayoutPortalsStore } from '@/stores/layoutPortals'
import { useTocPanelStore } from '@/stores/tocPanel'
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronRight,
  Columns3,
  Copy,
  Files,
  Info,
  Maximize2,
  Minimize2,
  PanelRightClose,
  PanelRightOpen,
} from 'lucide-react'
import { type ReactNode, useMemo, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

export interface WikiRightRailOutlineItem {
  id: string
  label: string
  level?: 1 | 2 | 3
  badge?: string
  active?: boolean
  onSelect: () => void
}

export interface WikiInspectorSpec {
  label: string
  value: string
  mono?: boolean
  copyValue?: string
}

interface WikiWidthToggleProps {
  width: ContentWidth
  onChange: (next: ContentWidth) => void
}

export function WikiWidthToggle({ width, onChange }: WikiWidthToggleProps) {
  const { t } = useTranslation('kanri')
  const next = nextContentWidth(width)
  const label =
    width === 'reading'
      ? t('viewer.widthReading')
      : width === 'wide'
        ? t('viewer.widthWide')
        : t('viewer.widthFull')

  return (
    <Button
      type="button"
      size="sm"
      variant="ghost"
      onClick={() => onChange(next)}
      title={label}
      aria-label={label}
      className="h-8 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
      data-testid="doc-width-toggle-btn"
    >
      {width === 'full' ? (
        <Minimize2 className="size-3.5" />
      ) : width === 'wide' ? (
        <Maximize2 className="size-3.5" />
      ) : (
        <Columns3 className="size-3.5" />
      )}
      <span className="hidden lg:inline">{label}</span>
    </Button>
  )
}

interface WikiContextBarProps {
  space: Space
  node: SpaceNode
  summaryPills?: ReactNode
  siblings?: SpaceNode[]
  metadataContent?: ReactNode
  specs?: WikiInspectorSpec[]
}

/**
 * DeepWiki-inspired calm collapsible context strip right beneath the page title.
 * Keeps metadata, specs, and sibling navigation immediately discoverable without cluttering the header.
 */
export function WikiContextBar({
  space,
  node,
  summaryPills,
  siblings = [],
  metadataContent,
  specs = [],
}: WikiContextBarProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)

  const fileSiblings = useMemo(
    () => siblings.filter((s) => s.kind === 'file' && !s.traverseOnly && s.nodeId !== node.nodeId),
    [siblings, node.nodeId],
  )

  return (
    <div
      className="rounded-xl border border-border/70 bg-muted/20 transition-colors"
      data-testid="wiki-context-bar"
    >
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
        data-testid="wiki-context-bar-toggle"
        className="flex w-full flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-left text-xs hover:bg-muted/40 transition-colors rounded-xl"
      >
        <span className="flex items-center gap-2 font-medium text-foreground/90">
          {open ? (
            <ChevronDown className="size-3.5 text-muted-foreground" />
          ) : (
            <ChevronRight className="size-3.5 text-muted-foreground" />
          )}
          <span>{t('viewer.contextBarTitle')}</span>
          {summaryPills}
        </span>
        <span className="flex items-center gap-2 text-[11px] text-muted-foreground tabular-nums">
          {node.sizeBytes !== undefined && <span>{formatBytes(node.sizeBytes)}</span>}
          {fileSiblings.length > 0 && (
            <span className="inline-flex items-center gap-1 rounded-full bg-background/80 border border-border/60 px-2 py-0.5">
              <Files className="size-3" />
              <span>{t('viewer.contextSiblingsCount', { count: fileSiblings.length })}</span>
            </span>
          )}
        </span>
      </button>

      {open && (
        <div className="space-y-3 border-t border-border/60 px-3.5 py-3">
          {metadataContent}

          {specs.length > 0 && (
            <dl className="grid grid-cols-2 gap-2 text-xs sm:grid-cols-4">
              {specs.map((spec) => (
                <div key={spec.label} className="rounded-lg bg-background/70 border border-border/50 px-2.5 py-1.5">
                  <dt className="text-[10px] text-muted-foreground">{spec.label}</dt>
                  <dd
                    className={cn(
                      'mt-0.5 truncate text-xs text-foreground',
                      spec.mono && 'font-mono text-[11px]',
                    )}
                    title={spec.value}
                  >
                    {spec.value}
                  </dd>
                </div>
              ))}
            </dl>
          )}

          {fileSiblings.length > 0 && (
            <div className="space-y-1.5">
              <p className="text-[11px] font-medium text-muted-foreground">
                {t('viewer.relatedFolderFiles')}
              </p>
              <div className="flex flex-wrap gap-1.5">
                {fileSiblings.slice(0, 12).map((sib) => (
                  <button
                    key={sib.nodeId}
                    type="button"
                    onClick={() => navigate(`/s/${space.spaceId}/node/${sib.nodeId}`)}
                    className="inline-flex max-w-[220px] items-center gap-1.5 rounded-lg border border-border/60 bg-background px-2 py-1 text-xs text-foreground/90 transition-colors hover:border-primary/40 hover:text-primary"
                  >
                    <FileTypeIcon
                      name={sib.name}
                      mimeType={sib.mimeType}
                      previewKind={sib.previewKind}
                      className="size-3.5"
                    />
                    <span className="truncate">{sib.name}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

interface WikiRightRailPortalProps {
  spaceId: string
  outlineTitle?: string
  outlineItems?: WikiRightRailOutlineItem[]
  customOutlineNode?: ReactNode
  inspectorSpecs?: WikiInspectorSpec[]
  backlinks?: NodeLink[]
  outgoingLinks?: NodeLink[]
  backlinksLoading?: boolean
  onCreateMissingPage?: (title: string) => void
}

function InspectorSpecRow({ spec }: { spec: WikiInspectorSpec }) {
  const { t } = useTranslation('kanri')
  const [copied, setCopied] = useState(false)

  const handleCopy = async () => {
    if (!spec.copyValue) return
    const ok = await copyTextToClipboard(spec.copyValue)
    if (ok) {
      setCopied(true)
      toast.success(t('common.copied'))
      window.setTimeout(() => setCopied(false), 1500)
    }
  }

  return (
    <div className="flex w-full min-w-0 items-start justify-between gap-2 overflow-hidden text-[11px]">
      <span className="shrink-0 text-muted-foreground">{spec.label}</span>
      <span className="flex min-w-0 flex-1 items-center justify-end gap-1 overflow-hidden text-right">
        <span
          className={cn(
            'min-w-0 truncate text-foreground/90',
            spec.mono && 'font-mono text-[10px]',
          )}
          title={spec.value}
        >
          {spec.value}
        </span>
        {spec.copyValue && (
          <button
            type="button"
            onClick={() => void handleCopy()}
            aria-label={t('common.copy')}
            className="shrink-0 text-muted-foreground hover:text-foreground"
          >
            {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
          </button>
        )}
      </span>
    </div>
  )
}

export function WikiRightRailPortal({
  spaceId,
  outlineTitle,
  outlineItems = [],
  customOutlineNode,
  inspectorSpecs = [],
  backlinks = [],
  outgoingLinks = [],
  backlinksLoading = false,
  onCreateMissingPage,
}: WikiRightRailPortalProps) {
  const { t } = useTranslation('kanri')
  const tocPaneRoot = useLayoutPortalsStore((s) => s.tocPaneRoot)
  const collapsed = useTocPanelStore((s) => s.collapsed)
  const setCollapsed = useTocPanelStore((s) => s.setCollapsed)

  if (!tocPaneRoot) return null

  const hasCustomOutline = Boolean(customOutlineNode)
  const hasOutline = outlineItems.length > 0
  const hasInspector = inspectorSpecs.length > 0

  return createPortal(
    <div className="flex min-h-0 flex-1 flex-col" data-testid="wiki-right-rail">
      {hasCustomOutline ? (
        customOutlineNode
      ) : (
        <nav
          className={cn(
            'page-viewer__toc-panel',
            collapsed && 'page-viewer__toc-panel--collapsed',
          )}
          aria-label={outlineTitle || t('viewer.inspectorTitle')}
          data-testid="wiki-outline-panel"
        >
          <div className="page-viewer__toc-panel-header">
            <p
              className={cn(
                'page-viewer__toc-panel-title',
                collapsed && 'page-viewer__toc-panel-hidden',
              )}
              aria-hidden={collapsed}
            >
              {hasOutline ? outlineTitle || t('viewer.onThisPage') : t('viewer.inspectorTitle')}
            </p>
            <button
              type="button"
              className="page-viewer__toc-panel-toggle-button"
              onClick={() => setCollapsed(!collapsed)}
              title={collapsed ? t('viewer.expandRail') : t('viewer.collapseRail')}
              aria-label={collapsed ? t('viewer.expandRail') : t('viewer.collapseRail')}
              data-testid={collapsed ? 'toc-side-panel-expand' : 'toc-side-panel-collapse'}
            >
              {collapsed ? <PanelRightOpen size={14} /> : <PanelRightClose size={14} />}
            </button>
          </div>

          {!collapsed && (
            <div className="page-viewer__toc-panel-list custom-scrollbar space-y-4 pr-2">
              {hasOutline && (
                <ul className="space-y-0.5" data-testid="wiki-outline-list">
                  {outlineItems.map((item) => (
                    <li key={item.id}>
                      <button
                        type="button"
                        onClick={item.onSelect}
                        title={item.label}
                        className={cn(
                          'page-viewer__toc-panel-entry flex w-full items-center justify-between gap-1.5 text-left',
                          item.level === 2 && 'pl-3',
                          item.level === 3 && 'pl-6',
                          item.active && 'page-viewer__toc-panel-entry--active',
                        )}
                      >
                        <span className="truncate">{item.label}</span>
                        {item.badge && (
                          <span className="shrink-0 rounded bg-muted px-1 py-0.2 font-mono text-[9px] text-muted-foreground">
                            {item.badge}
                          </span>
                        )}
                      </button>
                    </li>
                  ))}
                </ul>
              )}

              {hasInspector && (
                <div
                  className={cn(
                    'min-w-0 space-y-2 overflow-x-hidden',
                    hasOutline && 'border-t border-border/60 pt-3',
                  )}
                  data-testid="wiki-file-inspector"
                >
                  {hasOutline && (
                    <p className="flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
                      <Info className="size-3 text-primary" />
                      <span>{t('viewer.inspectorTitle')}</span>
                    </p>
                  )}
                  <div className="space-y-1.5">
                    {inspectorSpecs.map((spec) => (
                      <InspectorSpecRow key={spec.label} spec={spec} />
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </nav>
      )}

      {hasCustomOutline && hasInspector && !collapsed && (
        <section
          className="mt-3 border-l border-border/70 pl-3 pr-2 space-y-1.5"
          data-testid="wiki-file-inspector"
        >
          <p className="flex items-center gap-1 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
            <Info className="size-3 text-primary" />
            <span>{t('viewer.inspectorTitle')}</span>
          </p>
          <div className="space-y-1.5">
            {inspectorSpecs.map((spec) => (
              <InspectorSpecRow key={spec.label} spec={spec} />
            ))}
          </div>
        </section>
      )}

      <BacklinksPanel
        currentSpaceId={spaceId}
        backlinks={backlinks}
        outgoingLinks={outgoingLinks}
        loading={backlinksLoading}
        onCreateMissingPage={onCreateMissingPage}
      />
    </div>,
    tocPaneRoot,
  )
}

interface WikiSiblingFooterProps {
  spaceId: string
  currentNodeId: string
  siblings: SpaceNode[]
}

export function WikiSiblingFooter({
  spaceId,
  currentNodeId,
  siblings,
}: WikiSiblingFooterProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()

  const { prev, next } = useMemo(() => {
    const files = siblings
      .filter((s) => s.kind === 'file' && !s.traverseOnly)
      .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
    const idx = files.findIndex((f) => f.nodeId === currentNodeId)
    if (idx < 0) return { prev: null, next: null }
    return {
      prev: idx > 0 ? files[idx - 1]! : null,
      next: idx < files.length - 1 ? files[idx + 1]! : null,
    }
  }, [siblings, currentNodeId])

  if (!prev && !next) return null

  return (
    <nav
      aria-label={t('viewer.siblingNavigation')}
      className="grid grid-cols-1 gap-3 border-t border-border/60 pt-5 sm:grid-cols-2 print:hidden"
      data-testid="wiki-sibling-footer"
    >
      {prev ? (
        <button
          type="button"
          onClick={() => navigate(`/s/${spaceId}/node/${prev.nodeId}`)}
          className="group flex items-center gap-3 rounded-xl border border-border/70 bg-card/40 px-4 py-3 text-left transition-colors hover:border-primary/40 hover:bg-muted/30"
        >
          <ArrowLeft className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:-translate-x-0.5 group-hover:text-primary" />
          <div className="min-w-0 flex-1">
            <p className="text-[11px] text-muted-foreground">{t('viewer.prevFile')}</p>
            <div className="mt-0.5 flex items-center gap-1.5">
              <FileTypeIcon
                name={prev.name}
                mimeType={prev.mimeType}
                previewKind={prev.previewKind}
                className="size-3.5"
              />
              <span className="truncate text-sm font-medium text-foreground group-hover:text-primary">
                {prev.name}
              </span>
            </div>
          </div>
        </button>
      ) : (
        <div className="hidden sm:block" />
      )}

      {next && (
        <button
          type="button"
          onClick={() => navigate(`/s/${spaceId}/node/${next.nodeId}`)}
          className="group flex items-center justify-end gap-3 rounded-xl border border-border/70 bg-card/40 px-4 py-3 text-right transition-colors hover:border-primary/40 hover:bg-muted/30"
        >
          <div className="min-w-0 flex-1">
            <p className="text-[11px] text-muted-foreground">{t('viewer.nextFile')}</p>
            <div className="mt-0.5 flex items-center justify-end gap-1.5">
              <span className="truncate text-sm font-medium text-foreground group-hover:text-primary">
                {next.name}
              </span>
              <FileTypeIcon
                name={next.name}
                mimeType={next.mimeType}
                previewKind={next.previewKind}
                className="size-3.5"
              />
            </div>
          </div>
          <ArrowRight className="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 group-hover:text-primary" />
        </button>
      )}
    </nav>
  )
}

interface WikiStageContainerProps {
  width: ContentWidth
  children: ReactNode
  className?: string
}

export function WikiStageContainer({ width, children, className }: WikiStageContainerProps) {
  return (
    <div
      className={cn(
        'page-viewer mx-auto w-full space-y-5 px-4 py-6 sm:px-8 transition-[max-width] duration-200',
        contentWidthMaxClass(width),
        className,
      )}
      data-content-width={width}
    >
      {children}
    </div>
  )
}

export { FileCategoryBadge, FileTypeIcon }
