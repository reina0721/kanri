import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import type {
  BitableAutomationRule,
  BitableAutomationRun,
  BitableField,
  BitableRecord,
} from '@/lib/api/bitable'
import * as bitableAPI from '@/lib/api/bitable'
import { mapApiError } from '@/lib/api/errors'
import { cn } from '@/lib/utils'
import {
  Calendar as CalendarIcon,
  ChevronLeft,
  ChevronRight,
  FileText,
  GanttChart,
  LayoutGrid,
  List,
  Plus,
  Trash2,
  Zap,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

function recordTitle(rec: BitableRecord, fields: BitableField[]): string {
  const primary = fields.find((f) => f.primary) ?? fields[0]
  const raw = primary ? (rec.cells[primary.fieldId] ?? rec.computed?.[primary.fieldId]) : undefined
  return raw ? String(raw) : rec.recordId.slice(0, 10)
}

function recordDateValue(rec: BitableRecord, fieldId?: string): string {
  if (!fieldId) return ''
  const raw = rec.cells[fieldId] ?? rec.computed?.[fieldId]
  return typeof raw === 'string' ? raw.slice(0, 10) : ''
}

// ── 1. Timeline / Gantt View ─────────────────────────────────────────────────

export function BitableTimelineView({
  fields,
  records,
  onSelectRecord,
}: {
  fields: BitableField[]
  records: BitableRecord[]
  onSelectRecord: (rec: BitableRecord) => void
}) {
  const dateFields = useMemo(() => fields.filter((f) => f.type === 'date'), [fields])
  const startField = dateFields[0]
  const endField = dateFields[1] ?? dateFields[0]

  const parsed = useMemo(() => {
    const today = new Date()
    today.setHours(0, 0, 0, 0)
    const items = records.map((rec) => {
      const sRaw = recordDateValue(rec, startField?.fieldId)
      const eRaw = recordDateValue(rec, endField?.fieldId) || sRaw
      const sDate = sRaw ? new Date(sRaw + 'T00:00:00') : null
      const eDate = eRaw ? new Date(eRaw + 'T00:00:00') : sDate
      return { rec, sDate, eDate, title: recordTitle(rec, fields) }
    })
    const validTimes = items
      .flatMap((it) => [it.sDate?.getTime(), it.eDate?.getTime()])
      .filter((n): n is number => typeof n === 'number' && Number.isFinite(n))
    const minMs = validTimes.length ? Math.min(...validTimes) : today.getTime()
    const maxMs = validTimes.length ? Math.max(...validTimes) : today.getTime() + 14 * 86400_000
    const spanDays = Math.max(14, Math.ceil((maxMs - minMs) / 86400_000) + 4)
    return { items, minMs, spanDays }
  }, [records, fields, startField, endField])

  return (
    <div className="overflow-x-auto rounded-lg border bg-background" data-testid="bitable-timeline-view">
      <div className="flex items-center justify-between border-b bg-muted/30 px-4 py-2 text-xs text-muted-foreground">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <GanttChart className="size-3.5 text-primary" />
          Timeline ({parsed.items.length})
        </span>
        <span>{startField ? `${startField.name} → ${endField?.name ?? startField.name}` : 'Add a Date column to plot timeline'}</span>
      </div>
      <div className="divide-y">
        {parsed.items.map(({ rec, sDate, eDate, title }) => {
          const leftPct = sDate
            ? Math.max(0, Math.min(92, (((sDate.getTime() - parsed.minMs) / 86400_000) / parsed.spanDays) * 100))
            : 0
          const durationDays =
            sDate && eDate ? Math.max(1, Math.ceil((eDate.getTime() - sDate.getTime()) / 86400_000) + 1) : 2
          const widthPct = Math.max(6, Math.min(100 - leftPct, (durationDays / parsed.spanDays) * 100))
          return (
            <div
              key={rec.recordId}
              className="grid grid-cols-[220px_1fr] items-center gap-2 px-3 py-2 hover:bg-muted/30"
            >
              <button
                type="button"
                onClick={() => onSelectRecord(rec)}
                className="flex items-center gap-1.5 truncate text-left text-xs font-medium hover:text-primary"
              >
                {rec.pageNodeId && <FileText className="size-3 shrink-0 text-primary" />}
                <span className="truncate">{title}</span>
              </button>
              <div className="relative h-7 rounded bg-muted/40">
                {sDate ? (
                  <button
                    type="button"
                    onClick={() => onSelectRecord(rec)}
                    style={{ left: `${leftPct}%`, width: `${widthPct}%` }}
                    className="absolute top-1 bottom-1 truncate rounded-md bg-primary/85 px-2 text-left text-[11px] font-medium text-primary-foreground shadow-xs hover:bg-primary"
                    title={`${title} (${sDate.toISOString().slice(0, 10)})`}
                  >
                    {title}
                  </button>
                ) : (
                  <span className="px-2 text-[11px] leading-7 text-muted-foreground/60">—</span>
                )}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

// ── 2. Calendar View ─────────────────────────────────────────────────────────

export function BitableCalendarView({
  fields,
  records,
  onSelectRecord,
}: {
  fields: BitableField[]
  records: BitableRecord[]
  onSelectRecord: (rec: BitableRecord) => void
}) {
  const [cursor, setCursor] = useState(() => {
    const d = new Date()
    return new Date(d.getFullYear(), d.getMonth(), 1)
  })
  const dateField = useMemo(() => fields.find((f) => f.type === 'date'), [fields])

  const byDay = useMemo(() => {
    const map = new Map<string, BitableRecord[]>()
    for (const rec of records) {
      const iso = recordDateValue(rec, dateField?.fieldId)
      if (!iso) continue
      const list = map.get(iso) ?? []
      list.push(rec)
      map.set(iso, list)
    }
    return map
  }, [records, dateField])

  const year = cursor.getFullYear()
  const month = cursor.getMonth()
  const firstWeekday = new Date(year, month, 1).getDay()
  const daysInMonth = new Date(year, month + 1, 0).getDate()
  const cells = Array.from({ length: Math.ceil((firstWeekday + daysInMonth) / 7) * 7 }, (_, i) => {
    const dayNum = i - firstWeekday + 1
    if (dayNum < 1 || dayNum > daysInMonth) return null
    const iso = `${year}-${String(month + 1).padStart(2, '0')}-${String(dayNum).padStart(2, '0')}`
    return { dayNum, iso, items: byDay.get(iso) ?? [] }
  })

  return (
    <div className="rounded-lg border bg-background" data-testid="bitable-calendar-view">
      <div className="flex items-center justify-between border-b px-4 py-2">
        <span className="inline-flex items-center gap-1.5 text-sm font-medium">
          <CalendarIcon className="size-4 text-primary" />
          {year}-{String(month + 1).padStart(2, '0')}
        </span>
        <div className="flex items-center gap-1">
          <Button type="button" size="icon" variant="ghost" className="h-7 w-7" onClick={() => setCursor(new Date(year, month - 1, 1))}>
            <ChevronLeft className="size-4" />
          </Button>
          <Button type="button" size="sm" variant="outline" className="h-7 text-xs" onClick={() => { const n = new Date(); setCursor(new Date(n.getFullYear(), n.getMonth(), 1)) }}>
            Today
          </Button>
          <Button type="button" size="icon" variant="ghost" className="h-7 w-7" onClick={() => setCursor(new Date(year, month + 1, 1))}>
            <ChevronRight className="size-4" />
          </Button>
        </div>
      </div>
      <div className="grid grid-cols-7 border-b bg-muted/30 text-center text-[11px] font-medium text-muted-foreground">
        {[0, 1, 2, 3, 4, 5, 6].map((dow) => (
          <div key={dow} className="py-1.5">
            {new Intl.DateTimeFormat(undefined, { weekday: 'short' }).format(new Date(2024, 0, 7 + dow))}
          </div>
        ))}
      </div>
      <div className="grid grid-cols-7 divide-x divide-y">
        {cells.map((cell, idx) => (
          <div key={idx} className={cn('min-h-[92px] p-1.5', !cell && 'bg-muted/20')}>
            {cell && (
              <>
                <div className="mb-1 text-[11px] font-medium text-muted-foreground">{cell.dayNum}</div>
                <div className="space-y-1">
                  {cell.items.slice(0, 3).map((rec) => (
                    <button
                      key={rec.recordId}
                      type="button"
                      onClick={() => onSelectRecord(rec)}
                      className="block w-full truncate rounded bg-primary/12 px-1.5 py-0.5 text-left text-[11px] font-medium text-primary hover:bg-primary/20"
                    >
                      {recordTitle(rec, fields)}
                    </button>
                  ))}
                  {cell.items.length > 3 && (
                    <div className="text-[10px] text-muted-foreground">+{cell.items.length - 3} more</div>
                  )}
                </div>
              </>
            )}
          </div>
        ))}
      </div>
    </div>
  )
}

// ── 3. Gallery Card View ─────────────────────────────────────────────────────

export function BitableGalleryView({
  fields,
  records,
  onSelectRecord,
}: {
  fields: BitableField[]
  records: BitableRecord[]
  onSelectRecord: (rec: BitableRecord) => void
}) {
  const previewFields = useMemo(() => fields.filter((f) => !f.primary).slice(0, 4), [fields])
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3" data-testid="bitable-gallery-view">
      {records.map((rec) => (
        <button
          key={rec.recordId}
          type="button"
          onClick={() => onSelectRecord(rec)}
          className="group flex flex-col gap-2 rounded-xl border bg-card p-4 text-left shadow-xs transition-all hover:border-primary/40 hover:shadow-md"
        >
          <div className="flex items-start justify-between gap-2">
            <span className="line-clamp-2 text-sm font-semibold group-hover:text-primary">
              {recordTitle(rec, fields)}
            </span>
            <LayoutGrid className="size-3.5 shrink-0 text-muted-foreground/50" />
          </div>
          <div className="space-y-1">
            {previewFields.map((f) => {
              const val = rec.cells[f.fieldId] ?? rec.computed?.[f.fieldId]
              if (val === undefined || val === null || val === '') return null
              return (
                <div key={f.fieldId} className="flex items-center justify-between gap-2 text-xs">
                  <span className="truncate text-muted-foreground">{f.name}</span>
                  <span className="truncate font-medium">{String(val)}</span>
                </div>
              )
            })}
          </div>
        </button>
      ))}
    </div>
  )
}

// ── 4. Compact List View ─────────────────────────────────────────────────────

export function BitableListView({
  fields,
  records,
  onSelectRecord,
}: {
  fields: BitableField[]
  records: BitableRecord[]
  onSelectRecord: (rec: BitableRecord) => void
}) {
  const metaFields = useMemo(() => fields.filter((f) => !f.primary).slice(0, 3), [fields])
  return (
    <div className="divide-y rounded-lg border bg-background" data-testid="bitable-list-view">
      {records.map((rec) => (
        <button
          key={rec.recordId}
          type="button"
          onClick={() => onSelectRecord(rec)}
          className="flex w-full items-center justify-between gap-4 px-3 py-2 text-left text-sm hover:bg-muted/40"
        >
          <span className="flex min-w-0 items-center gap-2 font-medium">
            {rec.pageNodeId ? (
              <FileText className="size-3.5 shrink-0 text-primary" />
            ) : (
              <List className="size-3.5 shrink-0 text-muted-foreground" />
            )}
            <span className="truncate">{recordTitle(rec, fields)}</span>
          </span>
          <span className="flex shrink-0 items-center gap-3 text-xs text-muted-foreground">
            {metaFields.map((f) => {
              const val = rec.cells[f.fieldId] ?? rec.computed?.[f.fieldId]
              if (val === undefined || val === null || val === '') return null
              return (
                <span key={f.fieldId} className="rounded bg-muted px-1.5 py-0.5 text-[11px]">
                  {String(val)}
                </span>
              )
            })}
          </span>
        </button>
      ))}
    </div>
  )
}

// ── 5. ⚡ Automations Drawer ──────────────────────────────────────────────────

export function BitableAutomationsDialog({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  tableId,
  fields,
  canEdit,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId: string
  tableId: string
  fields: BitableField[]
  canEdit: boolean
}) {
  const { t } = useTranslation('kanri')
  const [rules, setRules] = useState<BitableAutomationRule[]>([])
  const [runsByRule, setRunsByRule] = useState<Record<string, BitableAutomationRun[]>>({})
  const [name, setName] = useState('')
  const [triggerType, setTriggerType] = useState<'record.created' | 'record.updated' | 'field.equals'>('record.created')
  const [actionType, setActionType] = useState<'update_field' | 'notify_assignee'>('notify_assignee')
  const [targetFieldId, setTargetFieldId] = useState('')
  const [targetValue, setTargetValue] = useState('')
  const [saving, setSaving] = useState(false)

  const loadRules = useCallback(async () => {
    if (!open || !tableId) return
    try {
      const list = await bitableAPI.listBitableAutomations(spaceId, nodeId, tableId)
      setRules(list)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }, [open, spaceId, nodeId, tableId, t])

  useEffect(() => {
    void loadRules()
  }, [loadRules])

  const handleCreate = async () => {
    if (!name.trim()) return
    setSaving(true)
    try {
      await bitableAPI.createBitableAutomation(spaceId, nodeId, tableId, {
        name: name.trim(),
        enabled: true,
        triggerType,
        actionType,
        actionConfig:
          actionType === 'update_field'
            ? { fieldId: targetFieldId || fields[0]?.fieldId, value: targetValue }
            : { message: name.trim() },
      })
      setName('')
      setTargetValue('')
      await loadRules()
      toast.success(t('common.saved'))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async (ruleId: string) => {
    try {
      await bitableAPI.deleteBitableAutomation(spaceId, nodeId, ruleId)
      setRules((prev) => prev.filter((r) => r.ruleId !== ruleId))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleLoadRuns = async (ruleId: string) => {
    try {
      const runs = await bitableAPI.listBitableAutomationRuns(spaceId, nodeId, ruleId)
      setRunsByRule((prev) => ({ ...prev, [ruleId]: runs }))
    } catch {
      // ignore
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg" data-testid="bitable-automations-dialog">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Zap className="size-4 text-amber-500" />
            Automations (Cycle-Breaker Max Depth: 3)
          </DialogTitle>
        </DialogHeader>
        <div className="space-y-4">
          {canEdit && (
            <div className="space-y-2 rounded-lg border bg-muted/30 p-3">
              <Input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Rule name (e.g. Notify on new record)"
                className="h-8 text-xs"
              />
              <div className="grid grid-cols-2 gap-2">
                <select
                  value={triggerType}
                  onChange={(e) => setTriggerType(e.target.value as typeof triggerType)}
                  className="h-8 rounded-md border bg-background px-2 text-xs"
                >
                  <option value="record.created">When record created</option>
                  <option value="record.updated">When record updated</option>
                  <option value="field.equals">When field matches</option>
                </select>
                <select
                  value={actionType}
                  onChange={(e) => setActionType(e.target.value as typeof actionType)}
                  className="h-8 rounded-md border bg-background px-2 text-xs"
                >
                  <option value="notify_assignee">Notify room / assignee</option>
                  <option value="update_field">Update field value</option>
                </select>
              </div>
              {actionType === 'update_field' && (
                <div className="grid grid-cols-2 gap-2">
                  <select
                    value={targetFieldId}
                    onChange={(e) => setTargetFieldId(e.target.value)}
                    className="h-8 rounded-md border bg-background px-2 text-xs"
                  >
                    {fields.map((f) => (
                      <option key={f.fieldId} value={f.fieldId}>{f.name}</option>
                    ))}
                  </select>
                  <Input
                    value={targetValue}
                    onChange={(e) => setTargetValue(e.target.value)}
                    placeholder="Value"
                    className="h-8 text-xs"
                  />
                </div>
              )}
              <Button type="button" size="sm" className="h-7 gap-1 text-xs" disabled={saving || !name.trim()} onClick={() => void handleCreate()}>
                <Plus className="size-3" />
                Add Rule
              </Button>
            </div>
          )}

          <div className="max-h-64 space-y-2 overflow-y-auto">
            {rules.length === 0 ? (
              <p className="py-4 text-center text-xs text-muted-foreground">No automation rules yet.</p>
            ) : (
              rules.map((r) => (
                <div key={r.ruleId} className="rounded-lg border p-2.5 text-xs">
                  <div className="flex items-center justify-between gap-2">
                    <div>
                      <div className="font-medium">{r.name}</div>
                      <div className="text-[11px] text-muted-foreground">
                        {r.triggerType} → {r.actionType} · Runs: {r.runCount ?? 0}
                      </div>
                    </div>
                    <div className="flex items-center gap-1">
                      <Button type="button" size="sm" variant="ghost" className="h-6 text-[11px]" onClick={() => void handleLoadRuns(r.ruleId)}>
                        Logs
                      </Button>
                      {canEdit && (
                        <Button type="button" size="icon" variant="ghost" className="h-6 w-6 text-destructive" onClick={() => void handleDelete(r.ruleId)}>
                          <Trash2 className="size-3" />
                        </Button>
                      )}
                    </div>
                  </div>
                  {(runsByRule[r.ruleId] ?? []).length > 0 && (
                    <div className="mt-2 space-y-1 border-t pt-1.5 text-[11px] text-muted-foreground">
                      {runsByRule[r.ruleId]!.slice(0, 5).map((run) => (
                        <div key={run.runId} className="flex justify-between gap-2">
                          <span className="truncate">[{run.status}] d={run.depth} · {run.summary}</span>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))
            )}
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" size="sm" onClick={() => onOpenChange(false)}>
            {t('common.close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
