'use client'

import { ListTree } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { TocHeadingItem } from '../utils/frontmatter'

export interface MiniTocRailProps {
  headings: TocHeadingItem[]
  activeId?: string | null
  onJumpToHeading: (item: TocHeadingItem) => void
}

export function MiniTocRail({ headings, activeId, onJumpToHeading }: MiniTocRailProps) {
  const { t } = useTranslation('kanri')
  const [expanded, setExpanded] = useState(false)

  if (headings.length === 0) return null

  return (
    <aside
      onMouseEnter={() => setExpanded(true)}
      onMouseLeave={() => setExpanded(false)}
      className="fixed right-4 top-28 z-30 hidden xl:block print:hidden"
      data-testid="cloud-doc-mini-toc"
    >
      {/* Collapsed sleek indicator bars */}
      {!expanded ? (
        <div
          className="flex flex-col items-end gap-2 rounded-xl border border-transparent p-2 transition-colors hover:border-border/60 hover:bg-popover/80"
          aria-label={t('cloudDocs.toc.title')}
        >
          {headings.slice(0, 18).map((h) => {
            const isActive = activeId === h.id
            const widthClass =
              h.level === 1 ? 'w-5' : h.level === 2 ? 'w-3.5' : h.level === 3 ? 'w-2.5' : 'w-2'
            return (
              <span
                key={h.id}
                className={cn(
                  'h-[2.5px] rounded-full transition-colors',
                  widthClass,
                  isActive ? 'bg-primary' : 'bg-muted-foreground/35',
                )}
              />
            )
          })}
        </div>
      ) : (
        <div className="max-h-[70vh] w-60 overflow-y-auto rounded-2xl border border-border/80 bg-popover/95 p-3 text-xs shadow-xl backdrop-blur-md">
          <div className="mb-2 flex items-center gap-1.5 px-1.5 text-[11px] font-semibold text-muted-foreground">
            <ListTree className="size-3.5" />
            <span>{t('cloudDocs.toc.title')}</span>
          </div>
          <nav className="space-y-0.5">
            {headings.map((h) => {
              const isActive = activeId === h.id
              const indent =
                h.level === 1
                  ? 'pl-1.5'
                  : h.level === 2
                    ? 'pl-3.5'
                    : h.level === 3
                      ? 'pl-5.5'
                      : 'pl-7'
              return (
                <button
                  key={h.id}
                  type="button"
                  onClick={() => onJumpToHeading(h)}
                  className={cn(
                    'block w-full truncate rounded-md py-1 pr-2 text-left transition-colors',
                    indent,
                    isActive
                      ? 'bg-primary/10 font-medium text-primary'
                      : 'text-muted-foreground hover:bg-muted/70 hover:text-foreground',
                  )}
                >
                  {h.text}
                </button>
              )
            })}
          </nav>
        </div>
      )}
    </aside>
  )
}
