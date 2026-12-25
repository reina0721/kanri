import { Button } from '@kanri/design-system/office'
import * as recentAPI from '@/lib/api/recent'
import type { RecentNodeItem } from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Clock, Edit3, Eye, File, FileText, Folder, Loader2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

export function RecentFilesView() {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const [actionFilter, setActionFilter] = useState<'all' | 'view' | 'edit'>('all')

  const recentQ = useQuery<RecentNodeItem[]>({
    queryKey: ['my-recent-nodes', actionFilter],
    queryFn: ({ signal }) =>
      recentAPI.getMyRecent({
        action: actionFilter === 'all' ? undefined : actionFilter,
        limit: 50,
        signal,
      }),
    staleTime: 15_000,
  })

  const items = recentQ.data ?? []

  const openItem = (item: RecentNodeItem) => {
    setActiveSpaceId(item.spaceId)
    navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
  }

  return (
    <div className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8" data-testid="recent-files-view">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Clock className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">{t('recentView.title')}</h1>
          </div>
          <p className="text-sm text-muted-foreground">{t('recentView.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => navigate('/')} className="gap-1.5">
          <ArrowLeft className="size-3.5" />
          <span>{t('workbench.home')}</span>
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-1.5">
        {(['all', 'view', 'edit'] as const).map((kind) => (
          <Button
            key={kind}
            type="button"
            size="sm"
            variant={actionFilter === kind ? 'default' : 'outline'}
            className="h-8 text-xs"
            onClick={() => setActionFilter(kind)}
            data-testid={`recent-filter-${kind}`}
          >
            {kind === 'all'
              ? t('recentView.filterAll')
              : kind === 'view'
                ? t('recentView.filterViewed')
                : t('recentView.filterEdited')}
          </Button>
        ))}
      </div>

      {recentQ.isLoading ? (
        <div className="flex justify-center py-14 text-muted-foreground">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : items.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-dashed py-14 text-center">
          <Clock className="size-8 text-muted-foreground/40" />
          <p className="text-sm font-medium text-muted-foreground">{t('recentView.empty')}</p>
        </div>
      ) : (
        <div className="divide-y overflow-hidden rounded-xl border bg-card">
          {items.map((item) => (
            <button
              key={`${item.spaceId}:${item.nodeId}:${item.accessedAt}`}
              type="button"
              onClick={() => openItem(item)}
              data-testid={`recent-item-${item.nodeId}`}
              className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition-colors hover:bg-muted-surface/50"
            >
              <div className="flex min-w-0 items-center gap-3">
                {item.nodeKind === 'folder' ? (
                  <Folder className="size-4 shrink-0 text-amber-500" />
                ) : item.nodeName.toLowerCase().endsWith('.md') ? (
                  <FileText className="size-4 shrink-0 text-primary" />
                ) : (
                  <File className="size-4 shrink-0 text-muted-foreground" />
                )}
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="truncate text-sm font-medium">{item.nodeName}</span>
                    <span className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-[10px] text-muted-foreground">
                      {item.action === 'edit' ? (
                        <Edit3 className="size-2.5 text-primary" />
                      ) : (
                        <Eye className="size-2.5" />
                      )}
                      {item.action === 'edit'
                        ? t('recentView.actionEdited')
                        : t('recentView.actionViewed')}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                    {item.spaceName && (
                      <span className="rounded bg-muted/70 px-1.5 py-0.5 text-[11px]">
                        {item.spaceName}
                      </span>
                    )}
                    {item.path && <span className="truncate font-mono text-[11px]">{item.path}</span>}
                  </div>
                </div>
              </div>
              <span className="shrink-0 text-xs text-muted-foreground">
                {formatRelativeTime(item.accessedAt, i18n.language)}
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
