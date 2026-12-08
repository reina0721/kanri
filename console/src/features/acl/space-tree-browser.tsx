import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  ChevronDown,
  ChevronRight,
  FileText,
  Folder,
  FolderOpen,
  HardDrive,
  Loader2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { cn } from '@/lib/utils'

interface SpaceTreeBrowserProps {
  spaceId: string
  spaceName?: string
  selectedNodeId: string
  onSelectNode: (nodeId: string) => void
}

interface TreeBranchProps {
  spaceId: string
  parentId?: string
  depth: number
  selectedNodeId: string
  expandedIds: Record<string, boolean>
  onToggleExpand: (nodeId: string) => void
  onSelectNode: (nodeId: string) => void
}

function TreeBranch({
  spaceId,
  parentId,
  depth,
  selectedNodeId,
  expandedIds,
  onToggleExpand,
  onSelectNode,
}: TreeBranchProps) {
  const { t } = useTranslation()
  const childrenQ = useQuery({
    queryKey: ['space-tree-branch', spaceId, parentId ?? 'root'],
    queryFn: () => adminAPI.listSpaceTree(spaceId, parentId),
    enabled: Boolean(spaceId),
  })

  if (childrenQ.isLoading) {
    return (
      <div
        className='flex items-center gap-1.5 py-1 text-xs text-muted-foreground'
        style={{ paddingLeft: `${depth * 16 + 12}px` }}
      >
        <Loader2 className='size-3 animate-spin' />
        <span>{t('common.loading')}</span>
      </div>
    )
  }

  const items = childrenQ.data ?? []
  if (items.length === 0) {
    if (depth === 1) {
      return (
        <p
          className='py-2 text-xs text-muted-foreground'
          style={{ paddingLeft: `${depth * 16 + 12}px` }}
        >
          {t('acl.emptyFolder')}
        </p>
      )
    }
    return null
  }

  return (
    <>
      {items.map((node) => {
        const isFolder = node.kind === 'folder'
        const expanded = Boolean(expandedIds[node.nodeId])
        const selected = selectedNodeId === node.nodeId
        return (
          <div key={node.nodeId}>
            <div
              className={cn(
                'flex cursor-pointer items-center gap-1 rounded-md py-1.5 pr-2 text-xs transition-colors',
                selected ? 'bg-primary/10 font-medium text-primary' : 'hover:bg-muted',
              )}
              style={{ paddingLeft: `${depth * 16 + 6}px` }}
              onClick={() => onSelectNode(node.nodeId)}
              data-testid={`acl-tree-node-${node.nodeId}`}
            >
              {isFolder ? (
                <button
                  type='button'
                  className='flex size-5 shrink-0 items-center justify-center rounded hover:bg-muted-foreground/15'
                  onClick={(e) => {
                    e.stopPropagation()
                    onToggleExpand(node.nodeId)
                  }}
                  aria-label={expanded ? 'Collapse' : 'Expand'}
                >
                  {expanded ? (
                    <ChevronDown className='size-3.5' />
                  ) : (
                    <ChevronRight className='size-3.5' />
                  )}
                </button>
              ) : (
                <span className='size-5 shrink-0' />
              )}
              {isFolder ? (
                expanded ? (
                  <FolderOpen className='size-3.5 shrink-0 text-amber-600 dark:text-amber-400' />
                ) : (
                  <Folder className='size-3.5 shrink-0 text-amber-600 dark:text-amber-400' />
                )
              ) : (
                <FileText className='size-3.5 shrink-0 text-muted-foreground' />
              )}
              <span className='truncate'>{node.name}</span>
            </div>
            {isFolder && expanded && (
              <TreeBranch
                spaceId={spaceId}
                parentId={node.nodeId}
                depth={depth + 1}
                selectedNodeId={selectedNodeId}
                expandedIds={expandedIds}
                onToggleExpand={onToggleExpand}
                onSelectNode={onSelectNode}
              />
            )}
          </div>
        )
      })}
    </>
  )
}

export function SpaceTreeBrowser({
  spaceId,
  spaceName,
  selectedNodeId,
  onSelectNode,
}: SpaceTreeBrowserProps) {
  const { t } = useTranslation()
  const [expandedIds, setExpandedIds] = useState<Record<string, boolean>>({})

  const handleToggleExpand = (nodeId: string) => {
    setExpandedIds((prev) => ({ ...prev, [nodeId]: !prev[nodeId] }))
  }

  if (!spaceId) return null

  return (
    <div
      className='max-h-60 overflow-y-auto rounded-lg border bg-background p-1.5'
      data-testid='acl-space-tree-browser'
    >
      <div
        className={cn(
          'flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-xs font-medium transition-colors',
          selectedNodeId === '' ? 'bg-primary/10 text-primary' : 'hover:bg-muted',
        )}
        onClick={() => onSelectNode('')}
        data-testid='acl-tree-node-root'
      >
        <HardDrive className='size-3.5 shrink-0' />
        <span className='truncate'>
          {spaceName ? `${spaceName} (${t('acl.spaceRoot')})` : t('acl.spaceRoot')}
        </span>
      </div>
      <TreeBranch
        spaceId={spaceId}
        depth={1}
        selectedNodeId={selectedNodeId}
        expandedIds={expandedIds}
        onToggleExpand={handleToggleExpand}
        onSelectNode={onSelectNode}
      />
    </div>
  )
}
