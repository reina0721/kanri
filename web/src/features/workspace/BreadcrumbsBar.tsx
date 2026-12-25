import type { BreadcrumbItem, Space } from '@kanri/contracts-sdk'
import { ChevronRight, FolderKanban, Lock } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'

interface Props {
  space: Space
  breadcrumbs: BreadcrumbItem[]
  draggedNodeId?: string | null
  canDropNode?: (sourceNodeId: string, targetParentId: string) => boolean
  onDropNode?: (sourceNodeId: string, targetParentId: string) => void | Promise<void>
}

export function BreadcrumbsBar({
  space,
  breadcrumbs,
  draggedNodeId,
  canDropNode,
  onDropNode,
}: Props) {
  const [dragOverTargetId, setDragOverTargetId] = useState<string | null>(null)

  const resolveDraggedId = (e: React.DragEvent): string => {
    return draggedNodeId || e.dataTransfer.getData('text/plain') || ''
  }

  const handleDragOverSegment = (
    e: React.DragEvent,
    targetParentId: string,
    segmentKey: string,
  ) => {
    if (!onDropNode || e.dataTransfer.types.includes('Files')) return
    const srcId = resolveDraggedId(e)
    // During dragover, dataTransfer.getData may be empty in some browsers; fall back to draggedNodeId
    const allowed = srcId
      ? canDropNode
        ? canDropNode(srcId, targetParentId)
        : true
      : Boolean(draggedNodeId)
    if (!allowed) return
    e.preventDefault()
    e.stopPropagation()
    e.dataTransfer.dropEffect = 'move'
    setDragOverTargetId(segmentKey)
  }

  const handleDropSegment = (e: React.DragEvent, targetParentId: string) => {
    setDragOverTargetId(null)
    if (!onDropNode || e.dataTransfer.types.includes('Files')) return
    const srcId = resolveDraggedId(e)
    if (!srcId) return
    if (canDropNode && !canDropNode(srcId, targetParentId)) return
    e.preventDefault()
    e.stopPropagation()
    void onDropNode(srcId, targetParentId)
  }

  return (
    <nav
      aria-label="Breadcrumb"
      className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground"
      data-testid="breadcrumbs-bar"
    >
      <Link
        to={`/s/${space.spaceId}`}
        data-testid="breadcrumb-root"
        onDragOver={(e) => handleDragOverSegment(e, '', '__root__')}
        onDragLeave={() => {
          if (dragOverTargetId === '__root__') setDragOverTargetId(null)
        }}
        onDrop={(e) => handleDropSegment(e, '')}
        className={`inline-flex items-center gap-1 rounded px-1.5 py-0.5 font-medium text-foreground/80 transition-colors hover:bg-muted-surface hover:text-foreground ${
          dragOverTargetId === '__root__' ? 'ring-2 ring-primary/60 bg-primary/10 text-primary' : ''
        }`}
      >
        <FolderKanban className="size-3.5 text-primary" />
        <span>{space.name}</span>
      </Link>
      {breadcrumbs.map((crumb, idx) => {
        const isLast = idx === breadcrumbs.length - 1
        const canAcceptDrop = !isLast && !crumb.traverseOnly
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
                data-testid={`breadcrumb-segment-${crumb.nodeId}`}
                onDragOver={
                  canAcceptDrop
                    ? (e) => handleDragOverSegment(e, crumb.nodeId, crumb.nodeId)
                    : undefined
                }
                onDragLeave={
                  canAcceptDrop
                    ? () => {
                        if (dragOverTargetId === crumb.nodeId) setDragOverTargetId(null)
                      }
                    : undefined
                }
                onDrop={canAcceptDrop ? (e) => handleDropSegment(e, crumb.nodeId) : undefined}
                className={`inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors hover:bg-muted-surface hover:text-foreground ${
                  dragOverTargetId === crumb.nodeId
                    ? 'ring-2 ring-primary/60 bg-primary/10 text-primary'
                    : ''
                }`}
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
