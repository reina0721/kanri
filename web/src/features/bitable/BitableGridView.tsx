import { Button } from '@kanri/design-system/office'
import { Checkbox } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import type {
  BitableField,
  BitableFieldType,
  BitableRecord,
} from '@/lib/api/bitable'
import { cn } from '@/lib/utils'
import { getFieldOptions, safeEvalArithmetic } from './bitableHelpers'
import {
  CheckSquare,
  ExternalLink,
  FileText,
  MessageSquare,
  Plus,
  Star,
  Trash2,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

const FIELD_TYPES: BitableFieldType[] = [
  'text',
  'number',
  'single_select',
  'multi_select',
  'date',
  'checkbox',
  'person',
  'url',
  'email',
  'phone',
  'attachment',
  'rating',
  'progress',
  'formula',
  'relation',
  'rollup',
  'lookup',
]

const PILL_COLORS: Record<string, string> = {
  slate: 'bg-slate-500/12 text-slate-700 dark:text-slate-300',
  blue: 'bg-blue-500/12 text-blue-700 dark:text-blue-300',
  emerald: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300',
  amber: 'bg-amber-500/12 text-amber-700 dark:text-amber-300',
  rose: 'bg-rose-500/12 text-rose-700 dark:text-rose-300',
  violet: 'bg-violet-500/12 text-violet-700 dark:text-violet-300',
}

function evaluateSimpleFormula(expr: string, fields: BitableField[], cells: Record<string, unknown>): string {
  const trimmed = expr.trim()
  if (!trimmed) return ''
  let resolved = trimmed
  for (const f of fields) {
    const val = cells[f.fieldId]
    const num = typeof val === 'number' ? val : Number(val ?? 0)
    resolved = resolved.replaceAll(`{${f.name}}`, Number.isFinite(num) ? String(num) : '0')
  }
  const out = safeEvalArithmetic(resolved)
  if (out !== null) {
    return Number.isInteger(out) ? String(out) : out.toFixed(2)
  }
  return resolved
}

interface BitableGridViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  canEdit: boolean
  searchQuery: string
  onCreateRecord: (cells?: Record<string, unknown>) => Promise<void>
  onPatchCell: (record: BitableRecord, fieldId: string, value: unknown) => Promise<void>
  onDeleteRecord: (recordId: string) => Promise<void>
  onCreateField: (payload: {
    name: string
    type: BitableFieldType
    config?: Record<string, unknown>
  }) => Promise<void>
  onDeleteField: (fieldId: string) => Promise<void>
  onOpenRecordDetail: (record: BitableRecord) => void
}

export function BitableGridView({
  fields,
  records,
  canEdit,
  searchQuery,
  onCreateRecord,
  onPatchCell,
  onDeleteRecord,
  onCreateField,
  onDeleteField,
  onOpenRecordDetail,
}: BitableGridViewProps) {
  const { t } = useTranslation('kanri')
  const [addFieldOpen, setAddFieldOpen] = useState(false)
  const [newFieldName, setNewFieldName] = useState('')
  const [newFieldType, setNewFieldType] = useState<BitableFieldType>('text')
  const [newFieldOptionsText, setNewFieldOptionsText] = useState('To Do, In Progress, Done')
  const [newFieldFormula, setNewFieldFormula] = useState('')
  const [editingCell, setEditingCell] = useState<{ recordId: string; fieldId: string } | null>(null)
  const [draftVal, setDraftVal] = useState('')

  const filteredRecords = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return records
    return records.filter((rec) =>
      Object.values(rec.cells).some((v) => String(v ?? '').toLowerCase().includes(q)),
    )
  }, [records, searchQuery])

  const commitTextEdit = async (rec: BitableRecord, field: BitableField) => {
    setEditingCell(null)
    let nextVal: unknown = draftVal
    if (field.type === 'number' || field.type === 'progress') {
      const parsed = draftVal.trim() === '' ? null : Number(draftVal)
      nextVal = parsed !== null && Number.isFinite(parsed) ? parsed : null
    }
    if (rec.cells[field.fieldId] === nextVal) return
    await onPatchCell(rec, field.fieldId, nextVal)
  }

  const handleAddFieldSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    const name = newFieldName.trim()
    if (!name) return
    const config: Record<string, unknown> = {}
    if (newFieldType === 'single_select' || newFieldType === 'multi_select') {
      const palette = ['blue', 'emerald', 'amber', 'rose', 'violet', 'slate']
      config.options = newFieldOptionsText
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
        .map((label, idx) => ({
          id: label.toLowerCase().replace(/\s+/g, '_'),
          label,
          color: palette[idx % palette.length],
        }))
    }
    if (newFieldType === 'formula' && newFieldFormula.trim()) {
      config.expression = newFieldFormula.trim()
    }
    await onCreateField({ name, type: newFieldType, config })
    setNewFieldName('')
    setAddFieldOpen(false)
  }

  const renderCell = (rec: BitableRecord, field: BitableField) => {
    const val = rec.cells[field.fieldId]
    const isEditing =
      editingCell?.recordId === rec.recordId && editingCell?.fieldId === field.fieldId

    if (field.type === 'checkbox') {
      return (
        <div className="flex items-center justify-center">
          <Checkbox
            checked={Boolean(val)}
            disabled={!canEdit}
            onCheckedChange={(checked) => void onPatchCell(rec, field.fieldId, Boolean(checked))}
          />
        </div>
      )
    }

    if (field.type === 'single_select') {
      const options = getFieldOptions(field)
      const current = options.find((o) => o.id === String(val ?? '') || o.label === String(val ?? ''))
      if (!canEdit) {
        return current ? (
          <span className={cn('inline-flex rounded-full px-2 py-0.5 text-xs font-medium', PILL_COLORS[current.color || 'blue'])}>
            {current.label}
          </span>
        ) : null
      }
      return (
        <select
          value={current?.id ?? ''}
          onChange={(e) => void onPatchCell(rec, field.fieldId, e.target.value || null)}
          className={cn(
            'h-7 max-w-full rounded-full border-0 px-2 text-xs font-medium focus:outline-none focus:ring-1 focus:ring-ring',
            current ? PILL_COLORS[current.color || 'blue'] : 'bg-transparent text-muted-foreground',
          )}
        >
          <option value="">—</option>
          {options.map((o) => (
            <option key={o.id} value={o.id}>
              {o.label}
            </option>
          ))}
        </select>
      )
    }

    if (field.type === 'multi_select') {
      const options = getFieldOptions(field)
      const selected = Array.isArray(val) ? val.map(String) : []
      return (
        <div className="flex flex-wrap items-center gap-1">
          {options.map((o) => {
            const active = selected.includes(o.id)
            if (!active && !canEdit) return null
            return (
              <button
                key={o.id}
                type="button"
                disabled={!canEdit}
                onClick={() => {
                  const next = active ? selected.filter((id) => id !== o.id) : [...selected, o.id]
                  void onPatchCell(rec, field.fieldId, next)
                }}
                className={cn(
                  'rounded-full px-2 py-0.5 text-[11px] font-medium transition-opacity',
                  active
                    ? PILL_COLORS[o.color || 'blue']
                    : 'border border-dashed border-border/80 text-muted-foreground/60 opacity-45 hover:opacity-100',
                )}
              >
                {o.label}
              </button>
            )
          })}
        </div>
      )
    }

    if (field.type === 'rating') {
      const stars = typeof val === 'number' ? val : Number(val ?? 0)
      return (
        <div className="flex items-center gap-0.5">
          {[1, 2, 3, 4, 5].map((n) => (
            <button
              key={n}
              type="button"
              disabled={!canEdit}
              onClick={() => void onPatchCell(rec, field.fieldId, n === stars ? 0 : n)}
              className="p-0.5 text-amber-500 disabled:cursor-default"
              aria-label={`${n} stars`}
            >
              <Star className={cn('size-3.5', n <= stars ? 'fill-amber-400' : 'text-muted-foreground/30')} />
            </button>
          ))}
        </div>
      )
    }

    if (field.type === 'progress') {
      const pct = Math.max(0, Math.min(100, Number(val ?? 0) || 0))
      if (isEditing && canEdit) {
        return (
          <Input
            type="number"
            min={0}
            max={100}
            value={draftVal}
            autoFocus
            onChange={(e) => setDraftVal(e.target.value)}
            onBlur={() => void commitTextEdit(rec, field)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return
              if (e.key === 'Enter') void commitTextEdit(rec, field)
              if (e.key === 'Escape') setEditingCell(null)
            }}
            className="h-7 px-1.5 text-xs"
          />
        )
      }
      return (
        <button
          type="button"
          disabled={!canEdit}
          onClick={() => {
            setDraftVal(String(pct))
            setEditingCell({ recordId: rec.recordId, fieldId: field.fieldId })
          }}
          className="flex w-full items-center gap-2 text-left"
        >
          <div className="h-2 flex-1 overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-primary transition-all" style={{ width: `${pct}%` }} />
          </div>
          <span className="w-8 text-right font-mono text-[11px] text-muted-foreground">{pct}%</span>
        </button>
      )
    }

    if (field.type === 'date') {
      return (
        <input
          type="date"
          disabled={!canEdit}
          value={typeof val === 'string' ? val.slice(0, 10) : ''}
          onChange={(e) => void onPatchCell(rec, field.fieldId, e.target.value || null)}
          className="h-7 w-full bg-transparent text-xs focus:outline-none"
        />
      )
    }

    if (field.type === 'formula' || field.type === 'rollup' || field.type === 'lookup') {
      const serverVal = rec.computed?.[field.fieldId]
      if (serverVal !== undefined && serverVal !== null && serverVal !== '') {
        return (
          <span className="font-mono text-xs text-primary">
            {Array.isArray(serverVal) ? serverVal.join(', ') : String(serverVal)}
          </span>
        )
      }
      const expr = typeof field.config?.expression === 'string' ? field.config.expression : ''
      return (
        <span className="font-mono text-xs text-primary">
          {field.type === 'formula' ? evaluateSimpleFormula(expr, fields, rec.cells) : '—'}
        </span>
      )
    }

    if (isEditing && canEdit) {
      return (
        <Input
          type={field.type === 'number' ? 'number' : 'text'}
          value={draftVal}
          autoFocus
          onChange={(e) => setDraftVal(e.target.value)}
          onBlur={() => void commitTextEdit(rec, field)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return
            if (e.key === 'Enter') void commitTextEdit(rec, field)
            if (e.key === 'Escape') setEditingCell(null)
          }}
          className="h-7 px-1.5 text-xs"
        />
      )
    }

    const display = val === null || val === undefined ? '' : String(val)
    return (
      <div
        onClick={() => {
          if (!canEdit) return
          setDraftVal(display)
          setEditingCell({ recordId: rec.recordId, fieldId: field.fieldId })
        }}
        className={cn(
          'flex min-h-[26px] w-full items-center justify-between gap-1 truncate text-xs',
          canEdit && 'cursor-text',
          field.primary && 'font-medium text-foreground',
        )}
      >
        <span className="flex min-w-0 items-center gap-1.5 truncate">
          {field.primary && rec.pageNodeId && (
            <FileText className="size-3 shrink-0 text-primary" />
          )}
          <span className="truncate">{display || <span className="text-muted-foreground/40">—</span>}</span>
        </span>
        {field.type === 'url' && display && /^https?:\/\//i.test(display) && (
          <a
            href={display}
            target="_blank"
            rel="noopener noreferrer"
            onClick={(e) => e.stopPropagation()}
            className="shrink-0 text-primary hover:underline"
          >
            <ExternalLink className="size-3" />
          </a>
        )}
      </div>
    )
  }

  return (
    <div className="space-y-2" data-testid="bitable-grid-view">
      <div className="overflow-x-auto rounded-xl border bg-card">
        <table className="w-full border-collapse text-left text-xs">
          <thead>
            <tr className="border-b bg-muted/40 text-muted-foreground">
              <th className="w-10 border-r px-2 py-2 text-center font-mono text-[11px]">#</th>
              {fields.map((f) => (
                <th
                  key={f.fieldId}
                  style={{ minWidth: `${Math.max(110, f.width || 160)}px` }}
                  className="group border-r px-3 py-2 font-medium"
                >
                  <div className="flex items-center justify-between gap-1">
                    <span className="truncate text-foreground">{f.name}</span>
                    {canEdit && !f.primary && (
                      <button
                        type="button"
                        onClick={() => void onDeleteField(f.fieldId)}
                        title={t('common.delete')}
                        className="opacity-0 transition-opacity hover:text-destructive group-hover:opacity-100"
                      >
                        <Trash2 className="size-3" />
                      </button>
                    )}
                  </div>
                </th>
              ))}
              {canEdit && (
                <th className="w-28 px-2 py-2">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-6 gap-1 px-2 text-xs text-muted-foreground hover:text-primary"
                    onClick={() => setAddFieldOpen(true)}
                    data-testid="bitable-add-field-btn"
                  >
                    <Plus className="size-3.5" />
                    {t('bitable.addField')}
                  </Button>
                </th>
              )}
              <th className="w-16 px-2 py-2" />
            </tr>
          </thead>
          <tbody className="divide-y">
            {filteredRecords.map((rec, idx) => (
              <tr
                key={rec.recordId}
                className="group hover:bg-muted/30 transition-colors"
                data-testid={`bitable-row-${rec.recordId}`}
              >
                <td className="border-r px-2 py-1.5 text-center font-mono text-[11px] text-muted-foreground">
                  {idx + 1}
                </td>
                {fields.map((f) => (
                  <td key={f.fieldId} className="border-r px-3 py-1.5 align-middle">
                    {renderCell(rec, f)}
                  </td>
                ))}
                {canEdit && <td />}
                <td className="px-2 py-1.5">
                  <div className="flex items-center justify-end gap-0.5 opacity-0 transition-opacity group-hover:opacity-100">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="h-6 w-6"
                      onClick={() => onOpenRecordDetail(rec)}
                      title={t('bitable.recordDetail')}
                      data-testid={`bitable-detail-${rec.recordId}`}
                    >
                      <MessageSquare className="size-3.5" />
                    </Button>
                    {canEdit && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon"
                        className="h-6 w-6 text-destructive hover:text-destructive"
                        onClick={() => void onDeleteRecord(rec.recordId)}
                        title={t('common.delete')}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
          <tfoot>
            <tr className="border-t bg-muted/25 text-[11px] text-muted-foreground">
              <td className="border-r px-2 py-1.5 text-center font-mono">{filteredRecords.length}</td>
              {fields.map((f) => {
                if (f.type === 'number' || f.type === 'progress') {
                  const nums = filteredRecords
                    .map((r) => Number(r.cells[f.fieldId]))
                    .filter((n) => Number.isFinite(n))
                  const sum = nums.reduce((a, b) => a + b, 0)
                  const avg = nums.length > 0 ? sum / nums.length : 0
                  return (
                    <td key={f.fieldId} className="border-r px-3 py-1.5 font-mono">
                      {f.type === 'progress'
                        ? `Avg ${Math.round(avg)}%`
                        : `Sum ${Number.isInteger(sum) ? sum : sum.toFixed(1)}`}
                    </td>
                  )
                }
                if (f.type === 'checkbox') {
                  const checked = filteredRecords.filter((r) => Boolean(r.cells[f.fieldId])).length
                  return (
                    <td key={f.fieldId} className="border-r px-3 py-1.5 font-mono">
                      <span className="inline-flex items-center gap-1">
                        <CheckSquare className="size-3" /> {checked}/{filteredRecords.length}
                      </span>
                    </td>
                  )
                }
                return <td key={f.fieldId} className="border-r px-3 py-1.5" />
              })}
              {canEdit && <td />}
              <td />
            </tr>
          </tfoot>
        </table>
      </div>

      {canEdit && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void onCreateRecord({})}
          className="gap-1.5"
          data-testid="bitable-add-record-btn"
        >
          <Plus className="size-3.5" />
          {t('bitable.addRecord')}
        </Button>
      )}

      <Dialog open={addFieldOpen} onOpenChange={setAddFieldOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('bitable.addField')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleAddFieldSubmit(e)} className="space-y-3.5">
            <div className="space-y-1">
              <Label>{t('bitable.fieldName')}</Label>
              <Input
                value={newFieldName}
                onChange={(e) => setNewFieldName(e.target.value)}
                required
                autoFocus
              />
            </div>
            <div className="space-y-1">
              <Label>{t('bitable.fieldType')}</Label>
              <select
                value={newFieldType}
                onChange={(e) => setNewFieldType(e.target.value as BitableFieldType)}
                className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm"
              >
                {FIELD_TYPES.map((ft) => (
                  <option key={ft} value={ft}>
                    {ft}
                  </option>
                ))}
              </select>
            </div>
            {(newFieldType === 'single_select' || newFieldType === 'multi_select') && (
              <div className="space-y-1">
                <Label>{t('bitable.selectOptionsHint')}</Label>
                <Input
                  value={newFieldOptionsText}
                  onChange={(e) => setNewFieldOptionsText(e.target.value)}
                />
              </div>
            )}
            {newFieldType === 'formula' && (
              <div className="space-y-1">
                <Label>{t('bitable.formulaHint')}</Label>
                <Input
                  value={newFieldFormula}
                  onChange={(e) => setNewFieldFormula(e.target.value)}
                  placeholder="{Price} * {Qty}"
                />
              </div>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setAddFieldOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit">{t('common.create')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
