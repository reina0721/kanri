'use client'

import { Link } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import { Megaphone, Pin } from 'lucide-react'
import type { Space } from '@/lib/api/types'
import { FileSuiteIcon, stripSuiteExtension } from '@/components/shell/FileSuiteIcon'
import { Button } from '@/components/ui/button'
import type { SpaceNodeExtended } from '../types'

export interface SpaceOverviewPortalProps {
  space: Space
  pinnedNodes: SpaceNodeExtended[]
  onUnpin?: (node: SpaceNodeExtended) => void
}

export function SpaceOverviewPortal({
  space,
  pinnedNodes,
  onUnpin,
}: SpaceOverviewPortalProps) {
  const { t } = useTranslation('kanri')
  const hasAnnouncement = Boolean(space.homeAnnouncement?.trim())
  const hasCover = Boolean(space.cover?.trim())

  if (!hasAnnouncement && !hasCover && pinnedNodes.length === 0) {
    return null
  }

  return (
    <section className="space-y-3" data-testid="space-overview-portal">
      {hasCover && (
        <div className="h-32 w-full overflow-hidden rounded-2xl border border-border/60 bg-gradient-to-r from-primary/15 via-primary/8 to-transparent">
          {space.cover?.startsWith('http') || space.cover?.startsWith('/') ? (
            <img src={space.cover} alt={space.name} className="h-full w-full object-cover" />
          ) : (
            <div className="h-full w-full" style={{ background: space.cover }} />
          )}
        </div>
      )}

      {hasAnnouncement && (
        <div className="flex items-start gap-2.5 rounded-xl border border-primary/20 bg-primary/[0.04] px-4 py-3 text-sm">
          <Megaphone className="mt-0.5 size-4 shrink-0 text-primary" />
          <div className="min-w-0">
            <p className="text-xs font-semibold uppercase tracking-wider text-primary">
              {t('feishu.spaceAnnouncement')}
            </p>
            <p className="mt-0.5 whitespace-pre-wrap text-sm text-foreground/90">
              {space.homeAnnouncement}
            </p>
          </div>
        </div>
      )}

      {pinnedNodes.length > 0 && (
        <div className="space-y-2">
          <div className="flex items-center gap-1.5 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            <Pin className="size-3.5 text-primary" />
            <span>{t('feishu.pinnedDocs')}</span>
          </div>
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
            {pinnedNodes.map((item) => (
              <article
                key={item.nodeId}
                className="group relative flex items-center justify-between gap-2 rounded-xl border bg-card px-3.5 py-2.5 transition-all hover:border-primary/40 hover:shadow-xs [&:has([data-sub-action]:hover)]:border-border"
                data-testid={`pinned-card-${item.nodeId}`}
              >
                <div className="flex min-w-0 items-center gap-2.5">
                  <FileSuiteIcon
                    name={item.name}
                    kind={item.kind}
                    mimeType={item.mimeType}
                    className="size-4 shrink-0"
                  />
                  <Link
                    href={`/s/${space.spaceId}/${item.nodeId}`}
                    className="truncate text-sm font-medium text-foreground after:absolute after:inset-0 after:z-0 group-hover:text-primary"
                  >
                    {stripSuiteExtension(item.name)}
                  </Link>
                </div>
                {onUnpin && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    data-sub-action="true"
                    onClick={(e) => {
                      e.stopPropagation()
                      onUnpin(item)
                    }}
                    title={t('feishu.unpin')}
                    aria-label={t('feishu.unpin')}
                    className="relative z-10 size-6 opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
                  >
                    <Pin className="size-3 text-primary" />
                  </Button>
                )}
              </article>
            ))}
          </div>
        </div>
      )}
    </section>
  )
}
