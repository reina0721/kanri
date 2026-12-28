'use client'

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronDown, ChevronRight, FolderTree, Loader2, PanelRightOpen, Plus } from 'lucide-react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { FileSuiteIcon, stripSuiteExtension } from '@/components/shell/FileSuiteIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { isSidePeekEnabled, openInSidePeekIfEnabled } from '@/features/shell-power/sidePeekStore'
import { mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import { createSuiteNodeInstant, isSuiteEnabled } from '@/lib/creation/zeroModalCreate'
import { cn, formatRelativeTime } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import '../i18n'

export interface ChildSubpagesSectionProps {
  spaceId: string
  parentNodeId: string
  canCreate?: boolean
  className?: string
}

export function ChildSubpagesSection({
  spaceId,
  parentNodeId,
  canCreate = false,
  className,
}: ChildSubpagesSectionProps) {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { siteConfig } = useBootstrap()

  const [collapsed, setCollapsed] = useState(false)
  const [creating, setCreating] = useState(false)

  const sidePeekAvailable = isSidePeekEnabled(siteConfig)
  const canCreateDoc =
    canCreate && isSuiteEnabled('doc', siteConfig?.portal?.workspaceEnabledSuites)

  const subpagesQ = useQuery({
    queryKey: ['tree', spaceId, parentNodeId, 'subpages'],
    queryFn: ({ signal }) =>
      nodesAPI.listTree(spaceId, {
        parentId: parentNodeId,
        pageSize: 100,
        signal,
      }),
    enabled: Boolean(spaceId && parentNodeId),
    staleTime: 20_000,
    retry: false,
  })

  const childNodes = useMemo<SpaceNode[]>(() => {
    const raw = subpagesQ.data?.items ?? []
    return raw.filter((item) => item.parentId === parentNodeId && item.nodeId !== parentNodeId)
  }, [parentNodeId, subpagesQ.data?.items])

  const handleCreateSubpage = async (openInPeek = false) => {
    if (!canCreateDoc || creating) return
    setCreating(true)
    try {
      const created = await createSuiteNodeInstant({
        spaceId,
        parentId: parentNodeId,
        suiteKind: 'doc',
        locale: i18n.language,
      })
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['tree', spaceId] }),
        queryClient.invalidateQueries({ queryKey: ['tree', spaceId, parentNodeId, 'subpages'] }),
      ])
      toast.success(
        t('cloudDocs.subpages.createdToast', {
          name: stripSuiteExtension(created.name),
          defaultValue: 'Created sub-page "{{name}}"',
        }),
      )
      if (openInPeek && sidePeekAvailable) {
        openInSidePeekIfEnabled({
          spaceId: created.spaceId,
          nodeId: created.nodeId,
          title: stripSuiteExtension(created.name),
          siteConfig,
          onFallbackNavigate: (href) => router.push(`${href}?focusTitle=1`),
        })
      } else {
        router.push(
          `/s/${encodeURIComponent(created.spaceId)}/${encodeURIComponent(created.nodeId)}?focusTitle=1`,
        )
      }
    } catch (err) {
      toast.error(
        mapApiError(
          err,
          t('cloudDocs.subpages.createError', { defaultValue: 'Failed to create sub-page' }),
        ).message,
      )
    } finally {
      setCreating(false)
    }
  }

  const handleOpenChild = (child: SpaceNode, shiftKey: boolean) => {
    const href = `/s/${encodeURIComponent(spaceId)}/${encodeURIComponent(child.nodeId)}`
    if (shiftKey && sidePeekAvailable) {
      openInSidePeekIfEnabled({
        spaceId,
        nodeId: child.nodeId,
        title: stripSuiteExtension(child.name),
        siteConfig,
        onFallbackNavigate: (fallback) => router.push(fallback),
      })
      return
    }
    router.push(href)
  }

  const handlePeekChild = (child: SpaceNode) => {
    openInSidePeekIfEnabled({
      spaceId,
      nodeId: child.nodeId,
      title: stripSuiteExtension(child.name),
      siteConfig,
      onFallbackNavigate: (fallback) => router.push(fallback),
    })
  }

  if (subpagesQ.isLoading) {
    return null
  }

  if (childNodes.length === 0 && !canCreateDoc) {
    return null
  }

  return (
    <section
      aria-label={t('cloudDocs.subpages.title', { defaultValue: 'Sub-pages' })}
      className={cn(
        'mt-10 rounded-2xl bg-muted/25 p-4 transition-colors print:hidden',
        className,
      )}
      data-testid="cloud-doc-child-subpages"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setCollapsed((prev) => !prev)}
          className="inline-flex items-center gap-1.5 text-xs font-semibold text-foreground/85 hover:text-foreground"
        >
          {collapsed ? (
            <ChevronRight className="size-3.5 text-muted-foreground" />
          ) : (
            <ChevronDown className="size-3.5 text-muted-foreground" />
          )}
          <FolderTree className="size-3.5 text-muted-foreground" />
          <span>{t('cloudDocs.subpages.title', { defaultValue: 'Sub-pages' })}</span>
          {childNodes.length > 0 && (
            <Badge variant="secondary" className="h-4 px-1.5 tabular-nums text-[10px]">
              {childNodes.length}
            </Badge>
          )}
        </button>

        {canCreateDoc && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={creating}
            onClick={(e) => void handleCreateSubpage(e.shiftKey)}
            className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
            data-testid="cloud-doc-new-subpage-btn"
          >
            {creating ? (
              <Loader2 className="size-3.5 animate-spin" />
            ) : (
              <Plus className="size-3.5" />
            )}
            <span>{t('cloudDocs.subpages.newSubpage', { defaultValue: 'New sub-page' })}</span>
          </Button>
        )}
      </div>

      {!collapsed && childNodes.length > 0 && (
        <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {childNodes.map((child) => {
            const displayTitle = stripSuiteExtension(child.name)
            return (
              <div
                key={child.nodeId}
                className="group relative flex items-center justify-between gap-2 rounded-xl bg-background/85 px-3 py-2.5 shadow-xs transition-all hover:bg-background hover:shadow-sm"
                data-testid="cloud-doc-subpage-card"
              >
                <button
                  type="button"
                  onClick={(e) => handleOpenChild(child, e.shiftKey)}
                  title={
                    sidePeekAvailable
                      ? t('cloudDocs.subpages.shiftClickHint', {
                          defaultValue: 'Click to open · Shift+Click to open in Side Peek',
                        })
                      : displayTitle
                  }
                  className="flex min-w-0 flex-1 items-center gap-2.5 text-left"
                >
                  <FileSuiteIcon
                    name={child.name}
                    kind={child.kind}
                    mimeType={child.mimeType}
                    className="size-4 shrink-0"
                  />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-xs font-medium text-foreground">
                      {displayTitle}
                    </p>
                    {child.updatedAt && (
                      <p className="mt-0.5 truncate text-[11px] text-muted-foreground">
                        {formatRelativeTime(child.updatedAt, i18n.language)}
                      </p>
                    )}
                  </div>
                </button>

                {sidePeekAvailable && (
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    onClick={() => handlePeekChild(child)}
                    className="size-7 shrink-0 text-muted-foreground opacity-0 transition-opacity hover:text-foreground focus-visible:opacity-100 group-hover:opacity-100"
                    title={t('cloudDocs.embed.openSidePeek', { defaultValue: 'Open in Side Peek' })}
                    aria-label={t('cloudDocs.embed.openSidePeek', {
                      defaultValue: 'Open in Side Peek',
                    })}
                    data-testid="cloud-doc-subpage-peek-btn"
                  >
                    <PanelRightOpen className="size-3.5" />
                  </Button>
                )}
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}
