'use client'

import {
  Calendar,
  CheckSquare,
  Clock,
  FolderKanban,
  HardDrive,
  Home,
  Inbox,
  LayoutTemplate,
  Settings,
  Settings2,
  Share2,
  Sparkles,
  Table2,
  Tag,
  Trash2,
} from 'lucide-react'
import { FileSuiteIcon } from '@/components/shell/FileSuiteIcon'
import { cn } from '@/lib/utils'
import type { SystemRouteId, WorkspaceTabKind } from './routeMeta'

const SYSTEM_ICON_MAP: Record<SystemRouteId, React.ComponentType<{ className?: string }>> = {
  home: Home,
  inbox: Inbox,
  spaces: FolderKanban,
  drive: HardDrive,
  bases: Table2,
  tasks: CheckSquare,
  calendar: Calendar,
  templates: LayoutTemplate,
  ai: Sparkles,
  recent: Clock,
  shares: Share2,
  tags: Tag,
  settings: Settings,
}

export function WorkspaceRouteIcon({
  kind,
  systemRouteId,
  nodeName,
  nodeKind,
  mimeType,
  className,
}: {
  kind: WorkspaceTabKind
  systemRouteId?: SystemRouteId
  nodeName?: string
  nodeKind?: string
  mimeType?: string
  className?: string
}) {
  if (kind === 'node') {
    return (
      <FileSuiteIcon
        name={nodeName || 'document'}
        kind={nodeKind}
        mimeType={mimeType}
        className={cn('size-3.5 shrink-0', className)}
      />
    )
  }

  if (kind === 'space') {
    return <FolderKanban className={cn('size-3.5 shrink-0 text-primary', className)} />
  }

  if (kind === 'space-settings') {
    return <Settings2 className={cn('size-3.5 shrink-0 text-muted-foreground', className)} />
  }

  if (kind === 'space-trash') {
    return <Trash2 className={cn('size-3.5 shrink-0 text-muted-foreground', className)} />
  }

  const Icon = (systemRouteId && SYSTEM_ICON_MAP[systemRouteId]) || Home
  return <Icon className={cn('size-3.5 shrink-0', className)} />
}
