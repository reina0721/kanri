'use client'

import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import { CSS } from '@dnd-kit/utilities'
import { FileText, GripVertical, Plus } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import type { BitableField, BitableRecord, DirectoryUserCard } from './api'
import {
  formatCellAsPlainText,
  getFieldOptions,
  getOptionDotHex,
  getOptionPillClass,
  getRecordFieldValue,
  getRecordTitle,
} from './helpers'

export interface BitableKanbanViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  groupByFieldId?: string
  canEdit: boolean
  usersById: Record<string, DirectoryUserCard>
  onChangeGroupField: (fieldId: string) => void
  onCreateRecord: (cells: Record<string, unknown>) => Promise<void>
  onPatchCell: (record: BitableRecord, fieldId: string, value: unknown) => Promise<void>
  onOpenSidePeek: (record: BitableRecord) => void
}

function KanbanCard({
  record,
  title,
  dragLabel,
  previewFields,
  usersById,
  canEdit,
  onOpenSidePeek,
  isOverlay,
}: {
  record: BitableRecord
  title: string
  dragLabel: string
  previewFields: BitableField[]
  usersById: Record<string, DirectoryUserCard>
  canEdit: boolean
  onOpenSidePeek: (rec: BitableRecord) => void
  isOverlay?: boolean
}) {
  const { attributes, listeners, setNodeRef, transform, isDragging } = useDraggable({
    id: record.recordId,
    disabled: !canEdit || isOverlay,
  })

  const style = transform ? { transform: CSS.Translate.toString(transform) } : undefined

  return (
    <div
      ref={isOverlay ? undefined : setNodeRef}
      style={style}
      onClick={() => onOpenSidePeek(record)}
      className={cn(
        'group rounded-xl border bg-card p-3 shadow-2xs transition-all hover:border-primary/50 hover:shadow-xs',
        isDragging && 'opacity-40',
        isOverlay && 'rotate-[1deg] shadow-lg ring-2 ring-primary/40',
      )}
      data-testid={`kanban-card-${record.recordId}`}
    >
      <div className="flex items-start justify-between gap-2">
        <p className="line-clamp-2 text-sm font-medium leading-snug text-foreground">{title}</p>
        <div className="flex shrink-0 items-center gap-1">
          {record.hasDocBody && (
            <FileText className="size-3.5 text-primary" />
          )}
          {canEdit && !isOverlay && (
            <button
              type="button"
              {...attributes}
              {...listeners}
              onClick={(e) => e.stopPropagation()}
              className="cursor-grab rounded p-0.5 text-muted-foreground opacity-0 transition-opacity hover:bg-muted group-hover:opacity-100 active:cursor-grabbing"
              aria-label={dragLabel}
            >
              <GripVertical className="size-3.5" />
            </button>
          )}
        </div>
      </div>

      {previewFields.length > 0 && (
        <div className="mt-2.5 flex flex-wrap gap-1.5">
          {previewFields.map((f) => {
            const raw = getRecordFieldValue(record, f)
            if (raw === null || raw === undefined || raw === '' || (Array.isArray(raw) && raw.length === 0)) {
              return null
            }
            if (f.type === 'single_select') {
              const opt = getFieldOptions(f).find((o) => o.id === String(raw) || o.label === String(raw))
              return (
                <span
                  key={f.fieldId}
                  className={cn(
                    'inline-flex items-center rounded-full px-2 py-0.5 text-[11px] font-medium',
                    getOptionPillClass(opt?.color),
                  )}
                >
                  {opt?.label ?? String(raw)}
                </span>
              )
            }
            const text = formatCellAsPlainText(record, f, usersById)
            if (!text) return null
            return (
              <span
                key={f.fieldId}
                className="inline-flex max-w-[180px] items-center gap-1 truncate rounded-md bg-muted px-1.5 py-0.5 text-[11px] text-muted-foreground"
              >
                <span className="opacity-75">{f.name}:</span>
                <span className="truncate font-medium text-foreground/85">{text}</span>
              </span>
            )
          })}
        </div>
      )}
    </div>
  )
}

function KanbanColumn({
  id,
  label,
  color,
  colorIdx,
  records,
  primaryField,
  previewFields,
  usersById,
  canEdit,
  onAddInColumn,
  onOpenSidePeek,
}: {
  id: string
  label: string
  color?: string
  colorIdx: number
  records: BitableRecord[]
  primaryField?: BitableField
  previewFields: BitableField[]
  usersById: Record<string, DirectoryUserCard>
  canEdit: boolean
  onAddInColumn: () => void
  onOpenSidePeek: (rec: BitableRecord) => void
}) {
  const { t } = useTranslation('kanri')
  const { setNodeRef, isOver } = useDroppable({ id })

  return (
    <div
      ref={setNodeRef}
      className={cn(
        'flex w-72 shrink-0 flex-col rounded-xl border bg-muted/30 p-3 transition-colors',
        isOver && 'border-primary bg-primary/[0.05]',
      )}
      data-testid={`kanban-col-${id}`}
    >
      <div className="mb-2.5 flex items-center justify-between px-0.5">
        <div className="flex min-w-0 items-center gap-2">
          <span
            className="size-2.5 shrink-0 rounded-full"
            style={{ backgroundColor: color ? getOptionDotHex(color, colorIdx) : '#94a3b8' }}
          />
          <span className="truncate text-xs font-semibold text-foreground">{label}</span>
        </div>
        <span className="rounded-full bg-background px-2 py-0.5 font-mono tabular-nums text-[11px] text-muted-foreground">
          {records.length}
        </span>
      </div>

      <div className="flex-1 space-y-2 overflow-y-auto">
        {records.map((rec) => (
          <KanbanCard
            key={rec.recordId}
            record={rec}
            title={
              primaryField
                ? getRecordTitle(rec, [primaryField], t('tablesSheets.common.untitled'))
                : rec.recordId.slice(0, 8)
            }
            dragLabel={t('tablesSheets.common.dragCard')}
            previewFields={previewFields}
            usersById={usersById}
            canEdit={canEdit}
            onOpenSidePeek={onOpenSidePeek}
          />
        ))}
      </div>

      {canEdit && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onAddInColumn}
          className="mt-2 h-8 justify-start gap-1.5 text-xs text-muted-foreground hover:text-primary"
        >
          <Plus className="size-3.5" />
          {t('tablesSheets.toolbar.addRecord')}
        </Button>
      )}
    </div>
  )
}

export function BitableKanbanView({
  fields,
  records,
  groupByFieldId,
  canEdit,
  usersById,
  onChangeGroupField,
  onCreateRecord,
  onPatchCell,
  onOpenSidePeek,
}: BitableKanbanViewProps) {
  const { t } = useTranslation('kanri')
  const [activeRecordId, setActiveRecordId] = useState<string | null>(null)

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor),
  )

  const selectFields = useMemo(
    () => fields.filter((f) => f.type === 'single_select'),
    [fields],
  )
  const groupField = useMemo(
    () => selectFields.find((f) => f.fieldId === groupByFieldId) ?? selectFields[0] ?? null,
    [selectFields, groupByFieldId],
  )
  const primaryField = useMemo(() => fields.find((f) => f.primary) ?? fields[0], [fields])
  const previewFields = useMemo(
    () =>
      fields
        .filter((f) => f.fieldId !== primaryField?.fieldId && f.fieldId !== groupField?.fieldId)
        .slice(0, 4),
    [fields, primaryField, groupField],
  )

  if (!groupField) {
    return (
      <div
        className="flex flex-1 items-center justify-center rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground"
        data-testid="bitable-kanban-view"
      >
        {t('tablesSheets.views.kanbanNeedsSelect')}
      </div>
    )
  }

  const options = getFieldOptions(groupField)
  const columns = [
    ...options.map((o) => ({ id: o.id, label: o.label, color: o.color })),
    { id: '__unassigned__', label: t('tablesSheets.views.unassigned'), color: undefined },
  ]

  const activeRecord = activeRecordId
    ? records.find((r) => r.recordId === activeRecordId) ?? null
    : null

  const handleDragStart = (event: DragStartEvent) => {
    setActiveRecordId(String(event.active.id))
  }

  const handleDragEnd = (event: DragEndEvent) => {
    setActiveRecordId(null)
    if (!canEdit || !event.over) return
    const recordId = String(event.active.id)
    const targetColId = String(event.over.id)
    const rec = records.find((r) => r.recordId === recordId)
    if (!rec) return
    const nextVal = targetColId === '__unassigned__' ? null : targetColId
    const curVal = rec.cells[groupField.fieldId] ?? null
    if (String(curVal ?? '') === String(nextVal ?? '')) return
    void onPatchCell(rec, groupField.fieldId, nextVal)
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3" data-testid="bitable-kanban-view">
      {selectFields.length > 1 && (
        <div className="flex items-center gap-2 text-xs">
          <span className="text-muted-foreground">{t('tablesSheets.views.kanbanGroupBy')}:</span>
          <Select value={groupField.fieldId} onValueChange={onChangeGroupField}>
            <SelectTrigger className="h-7 w-44 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {selectFields.map((sf) => (
                <SelectItem key={sf.fieldId} value={sf.fieldId}>
                  {sf.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      <DndContext sensors={sensors} onDragStart={handleDragStart} onDragEnd={handleDragEnd}>
        <div className="flex min-h-0 flex-1 gap-3.5 overflow-x-auto pb-2">
          {columns.map((col, idx) => {
            const colRecords = records.filter((rec) => {
              const raw = String(rec.cells[groupField.fieldId] ?? '')
              if (col.id === '__unassigned__') {
                return raw === '' || !options.some((o) => o.id === raw || o.label === raw)
              }
              return raw === col.id || raw === col.label
            })
            return (
              <KanbanColumn
                key={col.id}
                id={col.id}
                label={col.label}
                color={col.color}
                colorIdx={idx}
                records={colRecords}
                primaryField={primaryField}
                previewFields={previewFields}
                usersById={usersById}
                canEdit={canEdit}
                onAddInColumn={() =>
                  void onCreateRecord(
                    col.id === '__unassigned__' ? {} : { [groupField.fieldId]: col.id },
                  )
                }
                onOpenSidePeek={onOpenSidePeek}
              />
            )
          })}
        </div>

        <DragOverlay>
          {activeRecord ? (
            <KanbanCard
              record={activeRecord}
              title={
                primaryField
                  ? getRecordTitle(activeRecord, [primaryField], t('tablesSheets.common.untitled'))
                  : activeRecord.recordId.slice(0, 8)
              }
              dragLabel={t('tablesSheets.common.dragCard')}
              previewFields={previewFields}
              usersById={usersById}
              canEdit={canEdit}
              onOpenSidePeek={onOpenSidePeek}
              isOverlay
            />
          ) : null}
        </DragOverlay>
      </DndContext>
    </div>
  )
}
