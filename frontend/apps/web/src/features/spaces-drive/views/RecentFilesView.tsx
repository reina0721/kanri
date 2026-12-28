'use client'

import '../i18n'
import { useState } from 'react'
import { Link, useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, Clock, Edit3, Eye, Loader2 } from 'lucide-react'
import { useWorkspaceUiStore } from '@/stores/ui'
import { formatRelativeTime } from '@/lib/utils'
import { FileSuiteIcon } from '@/components/shell/FileSuiteIcon'
import { Button } from '@/components/ui/button'
import { getMyRecentDetailed } from '../api'
import type { RecentNodeItemExtended } from '../types'

export function RecentFilesView() {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)
  const [actionFilter, setActionFilter] = useState<'all' | 'view' | 'edit'>('all')

  const recentQuery = useQuery<RecentNodeItemExtended[]>({
    queryKey: ['me', 'recent', actionFilter],
    queryFn: ({ signal }) =>
      getMyRecentDetailed({
        action: actionFilter === 'all' ? undefined : actionFilter,
        limit: 50,
        signal,
      }),
    staleTime: 15_000,
  })

  const items = recentQuery.data ?? []

  return (
    <div
      className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8"
      data-testid="recent-page"
    >
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Clock className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">{t('recentView.title')}</h1>
          </div>
          <p className="text-sm text-muted-foreground">{t('recentView.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" asChild>
          <Link href="/">
            <ArrowLeft className="size-3.5" />
            <span>{t('workbench.home')}</span>
          </Link>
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

      {recentQuery.isLoading ? (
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
          {items.map((item) => {
            const displayName = item.nodeName || item.name || item.nodeId
            const displayKind = item.nodeKind || item.kind || 'file'
            const timestamp = item.accessedAt || item.updatedAt
            return (
              <button
                key={`${item.spaceId}:${item.nodeId}:${timestamp ?? ''}`}
                type="button"
                onClick={() => {
                  setActiveSpaceId(item.spaceId)
                  router.push(`/s/${item.spaceId}/${item.nodeId}`)
                }}
                data-testid={`recent-item-${item.nodeId}`}
                className="flex w-full cursor-pointer items-center justify-between gap-3 px-4 py-3 text-left transition-colors hover:bg-muted/50"
              >
                <div className="flex min-w-0 items-center gap-3">
                  <FileSuiteIcon
                    name={displayName}
                    kind={displayKind}
                    mimeType={item.mimeType}
                  />
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="truncate text-sm font-medium">{displayName}</span>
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
                      {item.path && (
                        <span className="truncate font-mono text-[11px]">{item.path}</span>
                      )}
                    </div>
                  </div>
                </div>
                <span className="shrink-0 text-xs text-muted-foreground">
                  {formatRelativeTime(timestamp, i18n.language)}
                </span>
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}
