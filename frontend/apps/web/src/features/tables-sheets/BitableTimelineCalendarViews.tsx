'use client'

import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Calendar as CalendarIcon,
  ChevronLeft,
  ChevronRight,
  FileText,
  GanttChart,
  Image as ImageIcon,
  Plus,
  Trash2,
} from 'lucide-react'
import { cn, formatRelativeTime } from '@/lib/utils'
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
  getOptionPillClass,
  getRecordFieldValue,
  getRecordTitle,
  normalizeAttachments,
} from './helpers'

function isoDateOnly(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  return raw.trim().slice(0, 10)
}

function parseIsoDate(iso: string): Date | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(iso)) return null
  const d = new Date(`${iso}T00:00:00`)
  return Number.isNaN(d.getTime()) ? null : d
}

// ── 1. Timeline / Gantt View ─────────────────────────────────────────────────

export interface BitableTimelineViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  startFieldId?: string
  endFieldId?: string
  onChangeDateFields: (startId: string, endId: string) => void
  onOpenSidePeek: (rec: BitableRecord) => void
}

export function BitableTimelineView({
  fields,
  records,
  startFieldId,
  endFieldId,
  onChangeDateFields,
  onOpenSidePeek,
}: BitableTimelineViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const [zoom, setZoom] = useState<'day' | 'week' | 'month'>('week')

  const dateFields = useMemo(
    () => fields.filter((f) => f.type === 'date' || f.type === 'created_at' || f.type === 'updated_at'),
    [fields],
  )
  const startField = useMemo(
    () => dateFields.find((f) => f.fieldId === startFieldId) ?? dateFields[0] ?? null,
    [dateFields, startFieldId],
  )
  const endField = useMemo(
    () =>
      dateFields.find((f) => f.fieldId === endFieldId) ??
      dateFields.find((f) => f.fieldId !== startField?.fieldId) ??
      startField,
    [dateFields, endFieldId, startField],
  )

  const timeline = useMemo(() => {
    const today = new Date()
    today.setHours(0, 0, 0, 0)
    const rows = records.map((rec) => {
      const sRaw = startField ? isoDateOnly(getRecordFieldValue(rec, startField)) : ''
      const eRaw = endField ? isoDateOnly(getRecordFieldValue(rec, endField)) || sRaw : sRaw
      const sDate = parseIsoDate(sRaw)
      const eDate = parseIsoDate(eRaw) ?? sDate
      const title = getRecordTitle(rec, fields, t('tablesSheets.common.untitled'))
      return { rec, sDate, eDate, sRaw, eRaw, title }
    })

    const validTimes = rows
      .flatMap((r) => [r.sDate?.getTime(), r.eDate?.getTime()])
      .filter((n): n is number => typeof n === 'number' && Number.isFinite(n))

    const padDays = zoom === 'day' ? 3 : zoom === 'week' ? 7 : 14
    const minMs = validTimes.length
      ? Math.min(...validTimes) - padDays * 86_400_000
      : today.getTime() - 3 * 86_400_000
    const maxMs = validTimes.length
      ? Math.max(...validTimes) + padDays * 86_400_000
      : today.getTime() + 21 * 86_400_000
    const spanDays = Math.max(14, Math.ceil((maxMs - minMs) / 86_400_000) + 1)

    const tickCount = zoom === 'day' ? 10 : zoom === 'week' ? 7 : 6
    const ticks: Array<{ pct: number; label: string }> = []
    const fmt = new Intl.DateTimeFormat(i18n.language, { month: 'short', day: 'numeric' })
    for (let i = 0; i < tickCount; i += 1) {
      const ratio = i / Math.max(1, tickCount - 1)
      const ms = minMs + ratio * spanDays * 86_400_000
      ticks.push({ pct: ratio * 100, label: fmt.format(new Date(ms)) })
    }

    const todayPct = ((today.getTime() - minMs) / (spanDays * 86_400_000)) * 100

    return { rows, minMs, spanDays, ticks, todayPct }
  }, [records, fields, startField, endField, zoom, i18n.language, t])

  if (!startField) {
    return (
      <div
        className="flex flex-1 items-center justify-center rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground"
        data-testid="bitable-timeline-view"
      >
        {t('tablesSheets.views.timelineNeedsDate')}
      </div>
    )
  }

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border bg-background"
      data-testid="bitable-timeline-view"
    >
      {/* Timeline Controls */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/35 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-2">
          <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
            <GanttChart className="size-3.5 text-primary" />
            {t('tablesSheets.viewTypes.timeline')}
          </span>
          <Select
            value={startField.fieldId}
            onValueChange={(v) => onChangeDateFields(v, endField?.fieldId ?? v)}
          >
            <SelectTrigger className="h-7 w-36 text-xs">
              <SelectValue placeholder={t('tablesSheets.views.timelineStartField')} />
            </SelectTrigger>
            <SelectContent>
              {dateFields.map((df) => (
                <SelectItem key={df.fieldId} value={df.fieldId}>
                  {df.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <span className="text-muted-foreground">→</span>
          <Select
            value={endField?.fieldId ?? startField.fieldId}
            onValueChange={(v) => onChangeDateFields(startField.fieldId, v)}
          >
            <SelectTrigger className="h-7 w-36 text-xs">
              <SelectValue placeholder={t('tablesSheets.views.timelineEndField')} />
            </SelectTrigger>
            <SelectContent>
              {dateFields.map((df) => (
                <SelectItem key={df.fieldId} value={df.fieldId}>
                  {df.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="inline-flex rounded-lg border bg-background p-0.5">
          {(['day', 'week', 'month'] as const).map((z) => (
            <button
              key={z}
              type="button"
              onClick={() => setZoom(z)}
              className={cn(
                'rounded-md px-2.5 py-1 text-[11px] font-medium transition-colors',
                zoom === z
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {z === 'day'
                ? t('tablesSheets.views.timelineZoomDay')
                : z === 'week'
                  ? t('tablesSheets.views.timelineZoomWeek')
                  : t('tablesSheets.views.timelineZoomMonth')}
            </button>
          ))}
        </div>
      </div>

      {/* Tick Scale Header */}
      <div className="grid grid-cols-[220px_1fr] border-b bg-muted/20 text-[11px] text-muted-foreground">
        <div className="border-r px-3 py-1.5 font-medium">{startField.name}</div>
        <div className="relative h-7 overflow-hidden">
          {timeline.ticks.map((tk, idx) => (
            <span
              key={idx}
              style={{ left: `${tk.pct}%` }}
              className="absolute top-1.5 -translate-x-1/2 whitespace-nowrap tabular-nums"
            >
              {tk.label}
            </span>
          ))}
        </div>
      </div>

      {/* Rows */}
      <div className="min-h-0 flex-1 divide-y overflow-y-auto">
        {timeline.rows.length === 0 ? (
          <p className="py-14 text-center text-sm text-muted-foreground">
            {t('tablesSheets.views.timelineNoDated')}
          </p>
        ) : (
          timeline.rows.map(({ rec, sDate, eDate, sRaw, eRaw, title }) => {
            const startMs = sDate?.getTime()
            const endMs = eDate && sDate ? Math.max(eDate.getTime(), sDate.getTime()) : startMs
            const leftPct =
              startMs !== undefined
                ? Math.max(
                    0,
                    Math.min(95, ((startMs - timeline.minMs) / (timeline.spanDays * 86_400_000)) * 100),
                  )
                : 0
            const durationDays =
              startMs !== undefined && endMs !== undefined
                ? Math.max(1, Math.ceil((endMs - startMs) / 86_400_000) + 1)
                : 0
            const widthPct =
              durationDays > 0
                ? Math.max(4, Math.min(100 - leftPct, (durationDays / timeline.spanDays) * 100))
                : 0

            return (
              <div
                key={rec.recordId}
                className="grid grid-cols-[220px_1fr] items-center hover:bg-muted/25"
              >
                <button
                  type="button"
                  onClick={() => onOpenSidePeek(rec)}
                  className="flex h-10 items-center gap-1.5 truncate border-r px-3 text-left text-xs font-medium text-foreground hover:text-primary"
                >
                  {rec.hasDocBody && <FileText className="size-3.5 shrink-0 text-primary" />}
                  <span className="truncate">{title}</span>
                </button>
                <div className="relative h-10">
                  {timeline.todayPct >= 0 && timeline.todayPct <= 100 && (
                    <div
                      style={{ left: `${timeline.todayPct}%` }}
                      className="pointer-events-none absolute top-0 bottom-0 w-px bg-rose-500/60"
                    />
                  )}
                  {durationDays > 0 && (
                    <button
                      type="button"
                      onClick={() => onOpenSidePeek(rec)}
                      style={{ left: `${leftPct}%`, width: `${widthPct}%` }}
                      title={`${title} (${sRaw}${eRaw && eRaw !== sRaw ? ` → ${eRaw}` : ''})`}
                      className="absolute top-2 bottom-2 truncate rounded-md bg-primary/85 px-2 text-left text-[11px] font-medium text-primary-foreground shadow-2xs transition-colors hover:bg-primary"
                    >
                      {title}
                    </button>
                  )}
                </div>
              </div>
            )
          })
        )}
      </div>
    </div>
  )
}

// ── 2. Calendar View (100% 5-Locale Localized — Zero Raw English!) ───────────

export interface BitableCalendarViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  dateFieldId?: string
  canEdit: boolean
  onChangeDateField: (fieldId: string) => void
  onCreateRecord: (cells: Record<string, unknown>) => Promise<void>
  onOpenSidePeek: (rec: BitableRecord) => void
}

export function BitableCalendarView({
  fields,
  records,
  dateFieldId,
  canEdit,
  onChangeDateField,
  onCreateRecord,
  onOpenSidePeek,
}: BitableCalendarViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const [cursor, setCursor] = useState(() => {
    const now = new Date()
    return new Date(now.getFullYear(), now.getMonth(), 1)
  })

  const dateFields = useMemo(
    () => fields.filter((f) => f.type === 'date' || f.type === 'created_at' || f.type === 'updated_at'),
    [fields],
  )
  const activeDateField = useMemo(
    () => dateFields.find((f) => f.fieldId === dateFieldId) ?? dateFields[0] ?? null,
    [dateFields, dateFieldId],
  )

  const monthTitle = useMemo(() => {
    try {
      return new Intl.DateTimeFormat(i18n.language, { year: 'numeric', month: 'long' }).format(cursor)
    } catch {
      return `${cursor.getFullYear()}-${String(cursor.getMonth() + 1).padStart(2, '0')}`
    }
  }, [cursor, i18n.language])

  const weekdays = useMemo(() => {
    const raw = t('tablesSheets.views.weekdaysShort', { returnObjects: true })
    if (Array.isArray(raw) && raw.length === 7) return raw.map(String)
    return ['1', '2', '3', '4', '5', '6', '7']
  }, [t])

  const cells = useMemo(() => {
    const year = cursor.getFullYear()
    const month = cursor.getMonth()
    const firstDay = new Date(year, month, 1)
    // Monday-first grid offset (0..6)
    const offset = (firstDay.getDay() + 6) % 7
    const startDate = new Date(year, month, 1 - offset)
    const out: Array<{ iso: string; day: number; inMonth: boolean; isToday: boolean }> = []
    const todayIso = new Date().toISOString().slice(0, 10)
    for (let i = 0; i < 42; i += 1) {
      const d = new Date(startDate.getFullYear(), startDate.getMonth(), startDate.getDate() + i)
      const iso = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
      out.push({
        iso,
        day: d.getDate(),
        inMonth: d.getMonth() === month,
        isToday: iso === todayIso,
      })
    }
    return out
  }, [cursor])

  const recordsByDay = useMemo(() => {
    const map = new Map<string, BitableRecord[]>()
    if (!activeDateField) return map
    for (const rec of records) {
      const day = isoDateOnly(getRecordFieldValue(rec, activeDateField))
      if (!day) continue
      const list = map.get(day)
      if (list) list.push(rec)
      else map.set(day, [rec])
    }
    return map
  }, [records, activeDateField])

  if (!activeDateField) {
    return (
      <div
        className="flex flex-1 items-center justify-center rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground"
        data-testid="bitable-calendar-view"
      >
        {t('tablesSheets.views.calendarNeedsDate')}
      </div>
    )
  }

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border bg-background"
      data-testid="bitable-calendar-view"
    >
      {/* Calendar Header */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/35 px-3 py-2">
        <div className="flex items-center gap-2">
          <CalendarIcon className="size-4 text-primary" />
          <span className="text-sm font-semibold text-foreground">{monthTitle}</span>
          <div className="ml-1 inline-flex items-center gap-1">
            <Button
              type="button"
              size="icon"
              variant="outline"
              className="size-7"
              onClick={() => setCursor((c) => new Date(c.getFullYear(), c.getMonth() - 1, 1))}
              aria-label={t('tablesSheets.views.calendarPrevMonth')}
            >
              <ChevronLeft className="size-3.5" />
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 px-2.5 text-xs"
              onClick={() => {
                const now = new Date()
                setCursor(new Date(now.getFullYear(), now.getMonth(), 1))
              }}
            >
              {t('tablesSheets.common.today')}
            </Button>
            <Button
              type="button"
              size="icon"
              variant="outline"
              className="size-7"
              onClick={() => setCursor((c) => new Date(c.getFullYear(), c.getMonth() + 1, 1))}
              aria-label={t('tablesSheets.views.calendarNextMonth')}
            >
              <ChevronRight className="size-3.5" />
            </Button>
          </div>
        </div>

        <div className="flex items-center gap-2 text-xs">
          <span className="text-muted-foreground">{t('tablesSheets.views.calendarDateField')}:</span>
          <Select value={activeDateField.fieldId} onValueChange={onChangeDateField}>
            <SelectTrigger className="h-7 w-40 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {dateFields.map((df) => (
                <SelectItem key={df.fieldId} value={df.fieldId}>
                  {df.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      {/* Localized Weekday Row */}
      <div className="grid grid-cols-7 border-b bg-muted/20 text-center text-xs font-medium text-muted-foreground">
        {weekdays.map((wd, idx) => (
          <div key={idx} className="border-r py-1.5 last:border-r-0">
            {wd}
          </div>
        ))}
      </div>

      {/* 6-Week Calendar Grid */}
      <div className="grid min-h-0 flex-1 grid-cols-7 grid-rows-6 overflow-y-auto">
        {cells.map((cell) => {
          const dayRecs = recordsByDay.get(cell.iso) ?? []
          return (
            <div
              key={cell.iso}
              className={cn(
                'group flex min-h-[92px] flex-col border-r border-b p-1.5 transition-colors last:border-r-0',
                !cell.inMonth && 'bg-muted/20 text-muted-foreground',
              )}
            >
              <div className="mb-1 flex items-center justify-between">
                <span
                  className={cn(
                    'inline-flex size-6 items-center justify-center rounded-full font-mono tabular-nums text-xs',
                    cell.isToday && 'bg-primary font-semibold text-primary-foreground',
                  )}
                >
                  {cell.day}
                </span>
                {canEdit && activeDateField.type === 'date' && (
                  <button
                    type="button"
                    onClick={() => void onCreateRecord({ [activeDateField.fieldId]: cell.iso })}
                    title={t('tablesSheets.views.calendarAddOnDay')}
                    className="rounded p-0.5 text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-primary group-hover:opacity-100"
                  >
                    <Plus className="size-3.5" />
                  </button>
                )}
              </div>

              <div className="space-y-1 overflow-hidden">
                {dayRecs.slice(0, 3).map((rec) => {
                  const title = getRecordTitle(rec, fields, t('tablesSheets.common.untitled'))
                  return (
                    <button
                      key={rec.recordId}
                      type="button"
                      onClick={() => onOpenSidePeek(rec)}
                      className="flex w-full items-center gap-1 truncate rounded-md bg-primary/10 px-1.5 py-0.5 text-left text-[11px] font-medium text-primary hover:bg-primary/20"
                    >
                      {rec.hasDocBody && <FileText className="size-3 shrink-0" />}
                      <span className="truncate">{title}</span>
                    </button>
                  )
                })}
                {dayRecs.length > 3 && (
                  <span className="block px-1 tabular-nums text-[10px] text-muted-foreground">
                    {t('tablesSheets.views.calendarMore', { count: dayRecs.length - 3 })}
                  </span>
                )}
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

// ── 3. Gallery View ──────────────────────────────────────────────────────────

export interface BitableGalleryViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  coverFieldId?: string
  usersById: Record<string, DirectoryUserCard>
  onChangeCoverField: (fieldId: string) => void
  onOpenSidePeek: (rec: BitableRecord) => void
}

const GALLERY_ACCENTS = [
  'from-indigo-500/15 to-blue-500/10',
  'from-emerald-500/15 to-teal-500/10',
  'from-amber-500/15 to-orange-500/10',
  'from-rose-500/15 to-pink-500/10',
  'from-violet-500/15 to-purple-500/10',
]

export function BitableGalleryView({
  fields,
  records,
  coverFieldId,
  usersById,
  onChangeCoverField,
  onOpenSidePeek,
}: BitableGalleryViewProps) {
  const { t } = useTranslation('kanri')
  const attachmentFields = useMemo(
    () => fields.filter((f) => f.type === 'attachment'),
    [fields],
  )
  const activeCoverField = useMemo(
    () => attachmentFields.find((f) => f.fieldId === coverFieldId) ?? attachmentFields[0] ?? null,
    [attachmentFields, coverFieldId],
  )
  const primaryField = useMemo(() => fields.find((f) => f.primary) ?? fields[0], [fields])
  const previewFields = useMemo(
    () =>
      fields
        .filter((f) => f.fieldId !== primaryField?.fieldId && f.fieldId !== activeCoverField?.fieldId)
        .slice(0, 4),
    [fields, primaryField, activeCoverField],
  )

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto" data-testid="bitable-gallery-view">
      {attachmentFields.length > 0 && (
        <div className="flex items-center gap-2 text-xs">
          <span className="text-muted-foreground">{t('tablesSheets.views.galleryCoverField')}:</span>
          <Select
            value={activeCoverField?.fieldId ?? '__none__'}
            onValueChange={(v) => onChangeCoverField(v === '__none__' ? '' : v)}
          >
            <SelectTrigger className="h-7 w-44 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__none__">{t('tablesSheets.views.galleryNoCover')}</SelectItem>
              {attachmentFields.map((af) => (
                <SelectItem key={af.fieldId} value={af.fieldId}>
                  {af.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      )}

      {records.length === 0 ? (
        <div className="flex flex-1 items-center justify-center rounded-xl border border-dashed py-16 text-center text-sm text-muted-foreground">
          {t('tablesSheets.views.galleryEmpty')}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 pb-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
          {records.map((rec, idx) => {
            const title = getRecordTitle(rec, fields, t('tablesSheets.common.untitled'))
            const attachments = activeCoverField
              ? normalizeAttachments(getRecordFieldValue(rec, activeCoverField))
              : []
            const firstImg = attachments.find((a) => a.url && a.mimeType?.startsWith('image/'))
            return (
              <article
                key={rec.recordId}
                onClick={() => onOpenSidePeek(rec)}
                className="group cursor-pointer overflow-hidden rounded-xl border bg-card transition-all hover:border-primary/50 hover:shadow-sm"
              >
                <div
                  className={cn(
                    'relative flex h-28 items-center justify-center bg-gradient-to-br',
                    GALLERY_ACCENTS[idx % GALLERY_ACCENTS.length],
                  )}
                >
                  {firstImg?.url ? (
                    <img
                      src={firstImg.url}
                      alt={firstImg.name}
                      className="size-full object-cover"
                    />
                  ) : (
                    <ImageIcon className="size-7 text-muted-foreground/30" />
                  )}
                  {rec.hasDocBody && (
                    <span className="absolute top-2 right-2 inline-flex size-6 items-center justify-center rounded-md bg-background/90 text-primary shadow-xs">
                      <FileText className="size-3.5" />
                    </span>
                  )}
                </div>

                <div className="space-y-2.5 p-3.5">
                  <h3 className="line-clamp-2 text-sm font-semibold text-foreground group-hover:text-primary">
                    {title}
                  </h3>
                  <div className="space-y-1.5">
                    {previewFields.map((f) => {
                      const raw = getRecordFieldValue(rec, f)
                      if (raw === null || raw === undefined || raw === '') return null
                      if (f.type === 'single_select') {
                        const opt = getFieldOptions(f).find(
                          (o) => o.id === String(raw) || o.label === String(raw),
                        )
                        return (
                          <div key={f.fieldId} className="flex items-center justify-between gap-2 text-xs">
                            <span className="truncate text-muted-foreground">{f.name}</span>
                            <span
                              className={cn(
                                'rounded-full px-2 py-0.5 text-[11px] font-medium',
                                getOptionPillClass(opt?.color),
                              )}
                            >
                              {opt?.label ?? String(raw)}
                            </span>
                          </div>
                        )
                      }
                      const text = formatCellAsPlainText(rec, f, usersById)
                      if (!text) return null
                      return (
                        <div key={f.fieldId} className="flex items-center justify-between gap-2 text-xs">
                          <span className="truncate text-muted-foreground">{f.name}</span>
                          <span className="truncate font-medium text-foreground">{text}</span>
                        </div>
                      )
                    })}
                  </div>
                </div>
              </article>
            )
          })}
        </div>
      )}
    </div>
  )
}

// ── 4. List View ─────────────────────────────────────────────────────────────

export interface BitableListViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  canEdit: boolean
  usersById: Record<string, DirectoryUserCard>
  onOpenSidePeek: (rec: BitableRecord) => void
  onDeleteRecord: (rec: BitableRecord) => Promise<void>
}

export function BitableListView({
  fields,
  records,
  canEdit,
  usersById,
  onOpenSidePeek,
  onDeleteRecord,
}: BitableListViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const primaryField = useMemo(() => fields.find((f) => f.primary) ?? fields[0], [fields])
  const inlineFields = useMemo(
    () => fields.filter((f) => f.fieldId !== primaryField?.fieldId).slice(0, 4),
    [fields, primaryField],
  )

  if (records.length === 0) {
    return (
      <div
        className="flex flex-1 items-center justify-center rounded-xl border border-dashed py-16 text-sm text-muted-foreground"
        data-testid="bitable-list-view"
      >
        {t('tablesSheets.views.listEmpty')}
      </div>
    )
  }

  return (
    <div
      className="min-h-0 flex-1 divide-y overflow-y-auto rounded-xl border bg-card"
      data-testid="bitable-list-view"
    >
      {records.map((rec) => {
        const title = getRecordTitle(rec, fields, t('tablesSheets.common.untitled'))
        return (
          <div
            key={rec.recordId}
            onClick={() => onOpenSidePeek(rec)}
            className="group flex cursor-pointer items-center gap-3 px-4 py-2.5 transition-colors hover:bg-muted/40"
          >
            <div className="flex min-w-0 flex-1 items-center gap-2">
              {rec.hasDocBody && <FileText className="size-3.5 shrink-0 text-primary" />}
              <span className="truncate text-sm font-medium text-foreground group-hover:text-primary">
                {title}
              </span>
            </div>

            <div className="hidden items-center gap-2 md:flex">
              {inlineFields.map((f) => {
                const raw = getRecordFieldValue(rec, f)
                if (raw === null || raw === undefined || raw === '') return null
                if (f.type === 'single_select') {
                  const opt = getFieldOptions(f).find(
                    (o) => o.id === String(raw) || o.label === String(raw),
                  )
                  return (
                    <span
                      key={f.fieldId}
                      className={cn(
                        'rounded-full px-2 py-0.5 text-[11px] font-medium',
                        getOptionPillClass(opt?.color),
                      )}
                    >
                      {opt?.label ?? String(raw)}
                    </span>
                  )
                }
                const text = formatCellAsPlainText(rec, f, usersById)
                if (!text) return null
                return (
                  <span
                    key={f.fieldId}
                    className="max-w-[140px] truncate rounded bg-muted px-2 py-0.5 text-xs text-muted-foreground"
                  >
                    {text}
                  </span>
                )
              })}
            </div>

            <span className="shrink-0 tabular-nums text-xs text-muted-foreground">
              {formatRelativeTime(rec.updatedAt, i18n.language)}
            </span>

            {canEdit && (
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation()
                  void onDeleteRecord(rec)
                }}
                className="rounded p-1 text-muted-foreground opacity-0 transition-opacity hover:bg-destructive/10 hover:text-destructive group-hover:opacity-100"
                aria-label={t('tablesSheets.common.delete')}
              >
                <Trash2 className="size-3.5" />
              </button>
            )}
          </div>
        )
      })}
    </div>
  )
}
