import type { BreadcrumbItem, Space } from '@/lib/api/types'
import { ChevronRight, FolderKanban, Lock } from 'lucide-react'
import { Link } from 'react-router'

interface Props {
  space: Space
  breadcrumbs: BreadcrumbItem[]
}

export function BreadcrumbsBar({ space, breadcrumbs }: Props) {
  return (
    <nav
      aria-label="Breadcrumb"
      className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground"
      data-testid="breadcrumbs-bar"
    >
      <Link
        to={`/s/${space.spaceId}`}
        className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-medium text-foreground/80 hover:bg-muted-surface hover:text-foreground"
      >
        <FolderKanban className="size-3.5 text-primary" />
        <span>{space.name}</span>
      </Link>
      {breadcrumbs.map((crumb, idx) => {
        const isLast = idx === breadcrumbs.length - 1
        return (
          <span key={crumb.nodeId} className="inline-flex items-center gap-1">
            <ChevronRight className="size-3 opacity-60" />
            {isLast ? (
              <span className="inline-flex items-center gap-1 px-1 font-medium text-foreground">
                {crumb.traverseOnly && <Lock className="size-3 text-muted-foreground" />}
                {crumb.name}
              </span>
            ) : (
              <Link
                to={`/s/${space.spaceId}/node/${crumb.nodeId}`}
                className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-muted-surface hover:text-foreground"
              >
                {crumb.traverseOnly && <Lock className="size-2.5 opacity-70" />}
                {crumb.name}
              </Link>
            )}
          </span>
        )
      })}
    </nav>
  )
}
