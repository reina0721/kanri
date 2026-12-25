import { Button } from '@kanri/design-system/office'
import type { BitableField, BitableRecord } from '@/lib/api/bitable'
import { Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getFieldOptions } from './bitableHelpers'

interface BitableKanbanViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  groupByFieldId?: string
  canEdit: boolean
  onCreateRecord: (cells: Record<string, unknown>) => Promise<void>
  onPatchCell: (record: BitableRecord, fieldId: string, value: unknown) => Promise<void>
  onOpenRecordDetail: (record: BitableRecord) => void
}

export function BitableKanbanView({
  fields,
  records,
  groupByFieldId,
  canEdit,
  onCreateRecord,
  onPatchCell,
  onOpenRecordDetail,
}: BitableKanbanViewProps) {
  const { t } = useTranslation('kanri')
  const [draggedRecordId, setDraggedRecordId] = useState<string | null>(null)
  const [hoverColId, setHoverColId] = useState<string | null>(null)

  const groupField = useMemo(
    () =>
      fields.find((f) => f.fieldId === groupByFieldId) ??
      fields.find((f) => f.type === 'single_select') ??
      null,
    [fields, groupByFieldId],
  )
  const primaryField = useMemo(() => fields.find((f) => f.primary) ?? fields[0], [fields])

  if (!groupField) {
    return (
      <div className="rounded-xl border border-dashed py-14 text-center text-sm text-muted-foreground">
        {t('bitable.kanbanNeedsSelectField')}
      </div>
    )
  }

  const options = getFieldOptions(groupField)
  const columns = [
    { id: '__unassigned__', label: t('bitable.unassignedGroup') },
    ...options.map((o) => ({ id: o.id, label: o.label })),
  ]

  return (
    <div className="flex gap-4 overflow-x-auto pb-4" data-testid="bitable-kanban-view">
      {columns.map((col) => {
        const colRecords = records.filter((rec) => {
          const val = String(rec.cells[groupField.fieldId] ?? '')
          if (col.id === '__unassigned__') return val === '' || !options.some((o) => o.id === val)
          return val === col.id
        })
        return (
          <div
            key={col.id}
            onDragOver={(e) => {
              if (!canEdit || !draggedRecordId) return
              e.preventDefault()
              setHoverColId(col.id)
            }}
            onDragLeave={() => {
              if (hoverColId === col.id) setHoverColId(null)
            }}
            onDrop={(e) => {
              e.preventDefault()
              setHoverColId(null)
              const recId = draggedRecordId || e.dataTransfer.getData('text/plain')
              setDraggedRecordId(null)
              const targetRec = records.find((r) => r.recordId === recId)
              if (!targetRec || !canEdit) return
              const nextVal = col.id === '__unassigned__' ? null : col.id
              void onPatchCell(targetRec, groupField.fieldId, nextVal)
            }}
            className={`flex w-72 shrink-0 flex-col gap-2.5 rounded-xl border bg-muted/35 p-3 transition-colors ${
              hoverColId === col.id ? 'border-primary bg-primary/[0.04]' : 'border-border/70'
            }`}
          >
            <div className="flex items-center justify-between px-1">
              <span className="text-xs font-semibold text-foreground">{col.label}</span>
              <span className="rounded-full bg-background px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
                {colRecords.length}
              </span>
            </div>

            <div className="space-y-2">
              {colRecords.map((rec) => {
                const title = primaryField
                  ? String(rec.cells[primaryField.fieldId] ?? t('feishu.untitledDoc'))
                  : rec.recordId
                return (
                  <div
                    key={rec.recordId}
                    draggable={canEdit}
                    onDragStart={(e) => {
                      setDraggedRecordId(rec.recordId)
                      e.dataTransfer.setData('text/plain', rec.recordId)
                    }}
                    onDragEnd={() => {
                      setDraggedRecordId(null)
                      setHoverColId(null)
                    }}
                    onClick={() => onOpenRecordDetail(rec)}
                    className="cursor-pointer rounded-lg border bg-card p-3 shadow-xs transition-all hover:border-primary/50"
                    data-testid={`kanban-card-${rec.recordId}`}
                  >
                    <p className="text-sm font-medium text-foreground">{title || t('feishu.untitledDoc')}</p>
                    <div className="mt-2 flex flex-wrap gap-1.5 text-[11px] text-muted-foreground">
                      {fields
                        .filter((f) => f.fieldId !== primaryField?.fieldId && f.fieldId !== groupField.fieldId)
                        .slice(0, 3)
                        .map((f) => {
                          const v = rec.cells[f.fieldId]
                          if (v === null || v === undefined || v === '') return null
                          return (
                            <span key={f.fieldId} className="rounded bg-muted px-1.5 py-0.5">
                              {f.name}: {Array.isArray(v) ? v.join(', ') : String(v)}
                            </span>
                          )
                        })}
                    </div>
                  </div>
                )
              })}
            </div>

            {canEdit && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() =>
                  void onCreateRecord(
                    col.id === '__unassigned__' ? {} : { [groupField.fieldId]: col.id },
                  )
                }
                className="justify-start gap-1 text-xs text-muted-foreground hover:text-primary"
              >
                <Plus className="size-3.5" />
                {t('bitable.addRecord')}
              </Button>
            )}
          </div>
        )
      })}
    </div>
  )
}
