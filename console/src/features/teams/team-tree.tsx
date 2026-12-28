import { useState } from 'react'
import {
  DndContext,
  DragOverlay,
  PointerSensor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import { CSS } from '@dnd-kit/utilities'
import {
  Building2,
  ChevronDown,
  ChevronRight,
  Crown,
  GripVertical,
  Landmark,
  Pencil,
  ShieldBan,
  Trash2,
  Users,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type * as adminAPI from '@/lib/admin-api'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

export interface OrderedTeamNode {
  team: adminAPI.Team
  depth: number
  hasChildren: boolean
}

interface TeamTreeProps {
  nodes: OrderedTeamNode[]
  collapsedIds: Set<string>
  onToggleCollapse: (teamId: string) => void
  selectedTeamId: string | null
  canWrite?: boolean
  onSelect: (teamId: string) => void
  onEdit: (team: adminAPI.Team) => void
  onDelete: (team: adminAPI.Team) => void
  onReparent: (teamId: string, newParentTeamId: string) => void
}

interface DraggableTeamRowProps {
  node: OrderedTeamNode
  collapsed: boolean
  onToggleCollapse: () => void
  selected: boolean
  isDraggingAny: boolean
  canWrite: boolean
  onSelect: () => void
  onEdit: () => void
  onDelete: () => void
}

function DraggableTeamRow({
  node,
  collapsed,
  onToggleCollapse,
  selected,
  isDraggingAny,
  canWrite,
  onSelect,
  onEdit,
  onDelete,
}: DraggableTeamRowProps) {
  const { t } = useTranslation()
  const { team, depth, hasChildren } = node

  const {
    attributes,
    listeners,
    setNodeRef: setDragRef,
    transform,
    isDragging,
  } = useDraggable({
    id: team.teamId,
    data: { team },
    disabled: !canWrite,
  })

  const { setNodeRef: setDropRef, isOver } = useDroppable({
    id: `drop-${team.teamId}`,
    data: { targetTeamId: team.teamId },
  })

  const setRefs = (el: HTMLDivElement | null) => {
    setDragRef(el)
    setDropRef(el)
  }

  const scpCount = team.deniedRbacPermissions?.length ?? 0

  return (
    <div
      ref={setRefs}
      style={{
        paddingLeft: `${depth * 18 + 6}px`,
        transform: isDragging ? CSS.Translate.toString(transform) : undefined,
      }}
      onClick={onSelect}
      className={cn(
        'flex cursor-pointer items-center justify-between gap-2 rounded-md py-1.5 pr-2 text-sm transition-colors',
        selected ? 'bg-primary/10 font-medium text-primary' : 'hover:bg-muted',
        isDragging && 'opacity-40',
        isDraggingAny && isOver && 'bg-primary/15 ring-2 ring-primary/60',
      )}
      data-testid={`team-item-${team.slug}`}
    >
      <div className='flex min-w-0 items-center gap-1'>
        {hasChildren ? (
          <button
            type='button'
            className='rounded p-0.5 text-muted-foreground hover:bg-muted-foreground/10 hover:text-foreground'
            onClick={(e) => {
              e.stopPropagation()
              onToggleCollapse()
            }}
            aria-expanded={!collapsed}
            aria-label={`${collapsed ? t('teams.expandAll') : t('teams.collapseAll')} ${team.name}`}
            data-testid={`team-toggle-${team.slug}`}
          >
            {collapsed ? <ChevronRight className='size-3.5' /> : <ChevronDown className='size-3.5' />}
          </button>
        ) : (
          <span className='inline-block w-4 shrink-0' />
        )}
        {canWrite && (
          <button
            type='button'
            className='cursor-grab touch-none rounded p-0.5 text-muted-foreground/60 hover:text-foreground active:cursor-grabbing'
            aria-label={t('teams.dragHandle')}
            onClick={(e) => e.stopPropagation()}
            {...listeners}
            {...attributes}
          >
            <GripVertical className='size-3.5' />
          </button>
        )}
        {team.kind === 'organization' ? (
          <Landmark className='size-4 shrink-0 text-primary' />
        ) : team.kind === 'department' ? (
          <Building2 className='size-4 shrink-0' />
        ) : (
          <Users className='size-4 shrink-0' />
        )}
        <span className='truncate'>{team.name}</span>
        <Badge variant='outline' className='shrink-0 text-[10px]'>
          {team.kind === 'organization'
            ? t('teams.organization')
            : team.kind === 'department'
              ? t('teams.department')
              : t('teams.group')}
        </Badge>
        {team.leadAccountId && (
          <Crown
            className='size-3.5 shrink-0 text-amber-500'
            aria-label={t('teams.leadLabel')}
          />
        )}
        {scpCount > 0 && (
          <Badge
            variant='destructive'
            className='h-4 shrink-0 gap-0.5 px-1 text-[9px] font-normal'
            title={t('teams.scpTitle')}
          >
            <ShieldBan className='size-2.5' />
            {t('teams.scpBadge', { count: scpCount })}
          </Badge>
        )}
      </div>
      <div className='flex shrink-0 items-center gap-0.5'>
        <span className='mr-1 text-xs tabular-nums text-muted-foreground'>{team.memberCount}</span>
        {canWrite && (
          <>
            <Button
              size='icon'
              variant='ghost'
              className='h-6 w-6 text-muted-foreground hover:text-foreground'
              aria-label={t('common.edit')}
              title={t('common.edit')}
              onClick={(e) => {
                e.stopPropagation()
                onEdit()
              }}
              data-testid={`team-edit-${team.slug}`}
            >
              <Pencil className='size-3' />
            </Button>
            <Button
              size='icon'
              variant='ghost'
              className='h-6 w-6 text-muted-foreground hover:text-destructive'
              aria-label={t('common.delete')}
              title={t('common.delete')}
              onClick={(e) => {
                e.stopPropagation()
                onDelete()
              }}
              data-testid={`team-delete-${team.slug}`}
            >
              <Trash2 className='size-3.5' />
            </Button>
          </>
        )}
      </div>
    </div>
  )
}

function RootDropZone({ visible }: { visible: boolean }) {
  const { t } = useTranslation()
  const { setNodeRef, isOver } = useDroppable({
    id: 'drop-root',
    data: { targetTeamId: '' },
  })
  if (!visible) return null
  return (
    <div
      ref={setNodeRef}
      className={cn(
        'mb-2 rounded-md border border-dashed px-3 py-2 text-center text-xs transition-colors',
        isOver
          ? 'border-primary bg-primary/10 font-medium text-primary'
          : 'border-muted-foreground/30 text-muted-foreground',
      )}
      data-testid='team-drop-root'
    >
      {t('teams.dropToRoot')}
    </div>
  )
}

export function TeamTree({
  nodes,
  collapsedIds,
  onToggleCollapse,
  selectedTeamId,
  canWrite = true,
  onSelect,
  onEdit,
  onDelete,
  onReparent,
}: TeamTreeProps) {
  const { t } = useTranslation()
  const [activeTeam, setActiveTeam] = useState<adminAPI.Team | null>(null)

  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: 6 },
    }),
  )

  const handleDragStart = (event: DragStartEvent) => {
    const team = event.active.data.current?.team as adminAPI.Team | undefined
    setActiveTeam(team ?? null)
  }

  const handleDragEnd = (event: DragEndEvent) => {
    const dragged = activeTeam
    setActiveTeam(null)
    if (!dragged || !event.over) return
    const overId = String(event.over.id)
    const targetParentId = overId === 'drop-root' ? '' : overId.replace(/^drop-/, '')
    if (targetParentId === dragged.teamId) return
    if ((dragged.parentTeamId || '') === targetParentId) return
    onReparent(dragged.teamId, targetParentId)
  }

  return (
    <DndContext
      sensors={sensors}
      onDragStart={handleDragStart}
      onDragEnd={handleDragEnd}
      onDragCancel={() => setActiveTeam(null)}
    >
      <RootDropZone visible={Boolean(activeTeam?.parentTeamId)} />
      <div className='space-y-1'>
        {nodes.map((node) => (
          <DraggableTeamRow
            key={node.team.teamId}
            node={node}
            collapsed={collapsedIds.has(node.team.teamId)}
            onToggleCollapse={() => onToggleCollapse(node.team.teamId)}
            selected={selectedTeamId === node.team.teamId}
            isDraggingAny={activeTeam !== null}
            canWrite={canWrite}
            onSelect={() => onSelect(node.team.teamId)}
            onEdit={() => onEdit(node.team)}
            onDelete={() => onDelete(node.team)}
          />
        ))}
      </div>
      <DragOverlay>
        {activeTeam ? (
          <div className='flex items-center gap-2 rounded-md border bg-popover px-3 py-1.5 text-sm font-medium shadow-md'>
            {activeTeam.kind === 'organization' ? (
              <Landmark className='size-4 text-primary' />
            ) : activeTeam.kind === 'department' ? (
              <Building2 className='size-4 text-primary' />
            ) : (
              <Users className='size-4 text-primary' />
            )}
            <span>{activeTeam.name}</span>
          </div>
        ) : null}
      </DragOverlay>
      {canWrite && nodes.length > 1 && (
        <p className='mt-3 text-[11px] text-muted-foreground'>{t('teams.dragHint')}</p>
      )}
    </DndContext>
  )
}
