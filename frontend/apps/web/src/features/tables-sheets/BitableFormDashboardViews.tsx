'use client'

import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip as RechartsTooltip,
  XAxis,
  YAxis,
} from 'recharts'
import {
  BarChart3,
  CheckCircle2,
  Copy,
  ExternalLink,
  FileText,
  Layers,
  Link2,
  Loader2,
  PieChart as PieChartIcon,
  Rows3,
  Send,
  Star,
  Table2,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError } from '@/lib/api'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import type { BitableField, BitableRecord, BitableView } from './api'
import {
  computeLocalAggregation,
  getFieldOptions,
  getOptionDotHex,
  getOptionPillClass,
  getRecordFieldValue,
  isComputedFieldType,
  isNumericFieldType,
  parseStringArray,
} from './helpers'
import { FieldTypeIcon } from './BitableCells'

// ── 1. Collection Form View ──────────────────────────────────────────────────

export interface BitableFormViewProps {
  view: BitableView
  fields: BitableField[]
  canEdit: boolean
  onTogglePublic: (nextPublic: boolean) => Promise<void>
  onSubmitForm: (cells: Record<string, unknown>) => Promise<boolean | void>
}

export function BitableFormView({
  view,
  fields,
  canEdit,
  onTogglePublic,
  onSubmitForm,
}: BitableFormViewProps) {
  const { t } = useTranslation('kanri')
  const [values, setValues] = useState<Record<string, unknown>>({})
  const [submitting, setSubmitting] = useState(false)
  const [submitted, setSubmitted] = useState(false)
  const [togglingPublic, setTogglingPublic] = useState(false)
  const [initializingShare, setInitializingShare] = useState(false)

  useEffect(() => {
    setValues({})
    setSubmitted(false)
  }, [view.viewId])

  const handleTogglePublic = async (nextPublic: boolean) => {
    if (!canEdit || togglingPublic) return
    setTogglingPublic(true)
    try {
      await onTogglePublic(nextPublic)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setTogglingPublic(false)
    }
  }

  const handleInitializeShareLink = async () => {
    if (!canEdit || initializingShare) return
    setInitializingShare(true)
    try {
      await onTogglePublic(true)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setInitializingShare(false)
    }
  }

  const editableFields = useMemo(
    () => fields.filter((f) => !isComputedFieldType(f.type) && f.type !== 'attachment' && f.type !== 'relation'),
    [fields],
  )

  const shareUrl =
    typeof window !== 'undefined' && view.formToken
      ? `${window.location.origin}/form/${view.formToken}`
      : view.formToken
        ? `/form/${view.formToken}`
        : ''

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (submitting) return
    setSubmitting(true)
    try {
      const ok = await onSubmitForm(values)
      if (ok === false) return
      setValues({})
      setSubmitted(true)
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div
      className="min-h-0 flex-1 overflow-y-auto px-2 py-4"
      data-testid="bitable-form-view"
    >
      <div className="mx-auto max-w-xl space-y-4">
        {view.formToken ? (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border bg-muted/35 px-4 py-3 text-xs">
            <div className="flex items-center gap-2.5">
              <Switch
                id="form-public-toggle"
                checked={Boolean(view.formPublic)}
                disabled={!canEdit || togglingPublic}
                onCheckedChange={(v) => void handleTogglePublic(Boolean(v))}
              />
              <Label htmlFor="form-public-toggle" className="cursor-pointer text-xs font-medium">
                {t('tablesSheets.views.formPublicToggle')}
              </Label>
            </div>

            <div className="flex items-center gap-1.5">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1.5 text-xs"
                onClick={() => {
                  copyTextToClipboard(shareUrl)
                  toast.success(t('tablesSheets.common.copied'))
                }}
              >
                <Copy className="size-3.5" />
                {t('tablesSheets.views.formCopyLink')}
              </Button>
              <a
                href={shareUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex h-7 items-center gap-1 rounded-md border bg-background px-2.5 text-xs font-medium text-foreground hover:bg-muted"
              >
                <ExternalLink className="size-3.5" />
                {t('tablesSheets.views.formOpenPreview')}
              </a>
            </div>
          </div>
        ) : (
          <div
            className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-dashed bg-muted/20 px-4 py-3 text-xs"
            data-testid="bitable-form-init-share-banner"
          >
            <span className="text-muted-foreground">
              {t('tablesSheets.views.formNoToken')}
            </span>
            {canEdit && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 shrink-0 gap-1.5 text-xs"
                disabled={initializingShare}
                onClick={() => void handleInitializeShareLink()}
                data-testid="bitable-form-init-share-btn"
              >
                {initializingShare ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Link2 className="size-3.5" />
                )}
                <span>
                  {t('tablesSheets.views.formInitShareLink', 'Initialize & Enable Share Link')}
                </span>
              </Button>
            )}
          </div>
        )}

        <div className="rounded-2xl border bg-card p-6 shadow-xs">
          <h2 className="mb-5 text-lg font-semibold tracking-tight text-foreground">
            {view.name || t('tablesSheets.views.formTitle')}
          </h2>

          {submitted ? (
            <div className="flex flex-col items-center gap-3 py-10 text-center" data-testid="bitable-form-submitted">
              <CheckCircle2 className="size-10 text-emerald-500" />
              <p className="text-base font-semibold">{t('tablesSheets.views.formSubmittedTitle')}</p>
              <Button type="button" variant="outline" size="sm" onClick={() => setSubmitted(false)}>
                {t('tablesSheets.views.formSubmitAnother')}
              </Button>
            </div>
          ) : (
            <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
              {editableFields.map((f) => {
                const val = values[f.fieldId]
                return (
                  <div key={f.fieldId} className="space-y-1.5">
                    <Label className="flex items-center gap-1.5 text-xs font-medium">
                      <FieldTypeIcon type={f.type} className="size-3.5 text-muted-foreground" />
                      <span>{f.name}</span>
                    </Label>

                    {f.type === 'checkbox' ? (
                      <div className="flex items-center gap-2 pt-1">
                        <Checkbox
                          checked={Boolean(val)}
                          onCheckedChange={(c) =>
                            setValues((prev) => ({ ...prev, [f.fieldId]: Boolean(c) }))
                          }
                        />
                      </div>
                    ) : f.type === 'single_select' ? (
                      <Select
                        value={String(val ?? '__empty__')}
                        onValueChange={(v) =>
                          setValues((prev) => ({
                            ...prev,
                            [f.fieldId]: v === '__empty__' ? null : v,
                          }))
                        }
                      >
                        <SelectTrigger>
                          <SelectValue placeholder={t('tablesSheets.cells.selectPlaceholder')} />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="__empty__">{t('tablesSheets.common.none')}</SelectItem>
                          {getFieldOptions(f).map((o) => (
                            <SelectItem key={o.id} value={o.id}>
                              {o.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    ) : f.type === 'multi_select' ? (
                      <div className="flex flex-wrap gap-1.5 pt-0.5">
                        {getFieldOptions(f).map((o) => {
                          const current = parseStringArray(val)
                          const active = current.includes(o.id)
                          return (
                            <button
                              key={o.id}
                              type="button"
                              onClick={() => {
                                const next = active
                                  ? current.filter((id) => id !== o.id)
                                  : [...current, o.id]
                                setValues((prev) => ({ ...prev, [f.fieldId]: next }))
                              }}
                              className={cn(
                                'rounded-full border px-2.5 py-1 text-xs font-medium transition-all',
                                active
                                  ? cn(getOptionPillClass(o.color), 'border-transparent ring-2 ring-primary/30')
                                  : 'bg-background text-muted-foreground hover:bg-muted',
                              )}
                            >
                              {o.label}
                            </button>
                          )
                        })}
                      </div>
                    ) : f.type === 'rating' ? (
                      <div className="flex items-center gap-1 pt-0.5">
                        {Array.from({ length: Number(f.config?.max ?? 5) || 5 }, (_, idx) => {
                          const s = idx + 1
                          const active = s <= Number(val || 0)
                          return (
                            <button
                              key={s}
                              type="button"
                              onClick={() =>
                                setValues((prev) => ({
                                  ...prev,
                                  [f.fieldId]: s === Number(val || 0) ? 0 : s,
                                }))
                              }
                              className="p-0.5"
                            >
                              <Star
                                className={cn(
                                  'size-5',
                                  active ? 'fill-amber-400 text-amber-400' : 'text-muted-foreground/35',
                                )}
                              />
                            </button>
                          )
                        })}
                      </div>
                    ) : f.type === 'progress' ? (
                      <div className="flex items-center gap-3">
                        <input
                          type="range"
                          min={0}
                          max={100}
                          step={5}
                          value={Number(val || 0)}
                          onChange={(e) =>
                            setValues((prev) => ({ ...prev, [f.fieldId]: Number(e.target.value) }))
                          }
                          className="flex-1 accent-primary"
                        />
                        <span className="w-10 text-right font-mono tabular-nums text-xs">
                          {Number(val || 0)}%
                        </span>
                      </div>
                    ) : (
                      <Input
                        type={
                          f.type === 'number'
                            ? 'number'
                            : f.type === 'date'
                              ? 'date'
                              : f.type === 'email'
                                ? 'email'
                                : f.type === 'url'
                                  ? 'url'
                                  : 'text'
                        }
                        step={f.type === 'number' ? 'any' : undefined}
                        value={String(val ?? '')}
                        onChange={(e) =>
                          setValues((prev) => ({
                            ...prev,
                            [f.fieldId]:
                              f.type === 'number'
                                ? e.target.value === ''
                                  ? null
                                  : Number.isFinite(Number(e.target.value))
                                    ? Number(e.target.value)
                                    : null
                                : e.target.value,
                          }))
                        }
                      />
                    )}
                  </div>
                )
              })}

              <Button type="submit" disabled={submitting} className="w-full gap-1.5">
                {submitting ? <Loader2 className="size-4 animate-spin" /> : <Send className="size-4" />}
                {t('tablesSheets.views.formSubmitBtn')}
              </Button>
            </form>
          )}
        </div>
      </div>
    </div>
  )
}

// ── 2. Recharts Dashboard View ───────────────────────────────────────────────

export interface BitableDashboardViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  viewCount: number
}

export function BitableDashboardView({ fields, records, viewCount }: BitableDashboardViewProps) {
  const { t } = useTranslation('kanri')

  const groupableFields = useMemo(
    () => fields.filter((f) => f.type === 'single_select' || f.type === 'checkbox'),
    [fields],
  )
  const [selectedFieldId, setSelectedFieldId] = useState<string>('')
  const activeField = useMemo(
    () =>
      groupableFields.find((f) => f.fieldId === selectedFieldId) ?? groupableFields[0] ?? null,
    [groupableFields, selectedFieldId],
  )

  const numericFields = useMemo(
    () => fields.filter((f) => isNumericFieldType(f.type) && f.type !== 'auto_number'),
    [fields],
  )

  const docsCount = useMemo(() => records.filter((r) => Boolean(r.hasDocBody)).length, [records])

  const chartData = useMemo(() => {
    if (!activeField) return []
    if (activeField.type === 'checkbox') {
      let checked = 0
      let unchecked = 0
      for (const r of records) {
        if (getRecordFieldValue(r, activeField)) checked += 1
        else unchecked += 1
      }
      return [
        { name: '✓', count: checked, color: '#10b981' },
        { name: '—', count: unchecked, color: '#94a3b8' },
      ]
    }

    const opts = getFieldOptions(activeField)
    const counts = new Map<string, number>()
    for (const o of opts) counts.set(o.id, 0)
    let unassigned = 0
    for (const r of records) {
      const val = String(getRecordFieldValue(r, activeField) ?? '')
      const matched = opts.find((o) => o.id === val || o.label === val)
      if (matched) counts.set(matched.id, (counts.get(matched.id) ?? 0) + 1)
      else unassigned += 1
    }
    const items = opts.map((o, idx) => ({
      name: o.label,
      count: counts.get(o.id) ?? 0,
      color: getOptionDotHex(o.color, idx),
    }))
    if (unassigned > 0) {
      items.push({
        name: t('tablesSheets.views.unassigned'),
        count: unassigned,
        color: '#94a3b8',
      })
    }
    return items
  }, [activeField, records, t])

  return (
    <div
      className="min-h-0 flex-1 space-y-5 overflow-y-auto pb-6"
      data-testid="bitable-dashboard-view"
    >
      {/* KPI Cards */}
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <KpiCard
          icon={<Rows3 className="size-4 text-primary" />}
          label={t('tablesSheets.views.dashboardRecords')}
          value={records.length}
        />
        <KpiCard
          icon={<Table2 className="size-4 text-indigo-500" />}
          label={t('tablesSheets.views.dashboardFields')}
          value={fields.length}
        />
        <KpiCard
          icon={<Layers className="size-4 text-emerald-500" />}
          label={t('tablesSheets.views.dashboardViews')}
          value={viewCount}
        />
        <KpiCard
          icon={<FileText className="size-4 text-amber-500" />}
          label={t('tablesSheets.views.dashboardWithDoc')}
          value={docsCount}
        />
      </div>

      {/* Recharts Visualizations */}
      {activeField ? (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold text-foreground">
              {t('tablesSheets.views.dashboardGroupBy')}
            </h3>
            {groupableFields.length > 1 && (
              <Select value={activeField.fieldId} onValueChange={setSelectedFieldId}>
                <SelectTrigger className="h-8 w-48 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {groupableFields.map((gf) => (
                    <SelectItem key={gf.fieldId} value={gf.fieldId}>
                      {gf.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </div>

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div className="rounded-xl border bg-card p-4">
              <div className="mb-3 flex items-center gap-2 text-xs font-medium text-muted-foreground">
                <BarChart3 className="size-4 text-primary" />
                <span>
                  {activeField.name} · {t('tablesSheets.views.dashboardBarChart')}
                </span>
              </div>
              <div className="h-64 w-full">
                <ResponsiveContainer width="100%" height="100%">
                  <BarChart data={chartData} margin={{ top: 8, right: 12, left: -12, bottom: 4 }}>
                    <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                    <XAxis
                      dataKey="name"
                      tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                      axisLine={false}
                      tickLine={false}
                    />
                    <YAxis
                      allowDecimals={false}
                      tick={{ fontSize: 11, fill: 'var(--muted-foreground)' }}
                      axisLine={false}
                      tickLine={false}
                    />
                    <RechartsTooltip
                      contentStyle={{
                        backgroundColor: 'var(--popover)',
                        borderColor: 'var(--border)',
                        borderRadius: '0.625rem',
                        fontSize: '12px',
                      }}
                    />
                    <Bar dataKey="count" radius={[6, 6, 0, 0]} maxBarSize={44}>
                      {chartData.map((entry, idx) => (
                        <Cell key={idx} fill={entry.color} />
                      ))}
                    </Bar>
                  </BarChart>
                </ResponsiveContainer>
              </div>
            </div>

            <div className="rounded-xl border bg-card p-4">
              <div className="mb-3 flex items-center gap-2 text-xs font-medium text-muted-foreground">
                <PieChartIcon className="size-4 text-indigo-500" />
                <span>
                  {activeField.name} · {t('tablesSheets.views.dashboardPieChart')}
                </span>
              </div>
              <div className="h-64 w-full">
                <ResponsiveContainer width="100%" height="100%">
                  <PieChart>
                    <Pie
                      data={chartData.filter((d) => d.count > 0)}
                      dataKey="count"
                      nameKey="name"
                      cx="50%"
                      cy="50%"
                      innerRadius={48}
                      outerRadius={86}
                      paddingAngle={2}
                    >
                      {chartData
                        .filter((d) => d.count > 0)
                        .map((entry, idx) => (
                          <Cell key={idx} fill={entry.color} />
                        ))}
                    </Pie>
                    <RechartsTooltip
                      contentStyle={{
                        backgroundColor: 'var(--popover)',
                        borderColor: 'var(--border)',
                        borderRadius: '0.625rem',
                        fontSize: '12px',
                      }}
                    />
                  </PieChart>
                </ResponsiveContainer>
              </div>
              <div className="mt-2 flex flex-wrap justify-center gap-x-4 gap-y-1 text-xs">
                {chartData.map((d, idx) => (
                  <span key={idx} className="inline-flex items-center gap-1.5 text-muted-foreground">
                    <span className="size-2 rounded-full" style={{ backgroundColor: d.color }} />
                    <span>{d.name}</span>
                    <span className="font-mono tabular-nums font-medium text-foreground">{d.count}</span>
                  </span>
                ))}
              </div>
            </div>
          </div>
        </div>
      ) : null}

      {/* Numeric Summary Cards */}
      {numericFields.length > 0 ? (
        <div className="space-y-3">
          <h3 className="text-sm font-semibold text-foreground">
            {t('tablesSheets.views.dashboardNumericSummary')}
          </h3>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {numericFields.map((nf) => (
              <div key={nf.fieldId} className="rounded-xl border bg-card p-4">
                <div className="mb-3 flex items-center gap-2 text-xs font-medium text-foreground">
                  <FieldTypeIcon type={nf.type} className="size-3.5 text-primary" />
                  <span className="truncate">{nf.name}</span>
                </div>
                <div className="grid grid-cols-2 gap-2 text-xs">
                  <MetricMini
                    label={t('tablesSheets.aggregations.sum')}
                    value={computeLocalAggregation(records, nf, 'sum')}
                  />
                  <MetricMini
                    label={t('tablesSheets.aggregations.avg')}
                    value={computeLocalAggregation(records, nf, 'avg')}
                  />
                  <MetricMini
                    label={t('tablesSheets.aggregations.min')}
                    value={computeLocalAggregation(records, nf, 'min')}
                  />
                  <MetricMini
                    label={t('tablesSheets.aggregations.max')}
                    value={computeLocalAggregation(records, nf, 'max')}
                  />
                </div>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      {!activeField && numericFields.length === 0 && (
        <div className="rounded-xl border border-dashed py-14 text-center text-sm text-muted-foreground">
          {t('tablesSheets.views.dashboardNoCharts')}
        </div>
      )}
    </div>
  )
}

function KpiCard({ icon, label, value }: { icon: React.ReactNode; label: string; value: number }) {
  return (
    <div className="rounded-xl border bg-card p-4">
      <div className="flex items-center gap-2 text-xs text-muted-foreground">
        {icon}
        <span className="truncate">{label}</span>
      </div>
      <p className="mt-2 font-mono text-2xl font-semibold tabular-nums text-foreground">
        {value.toLocaleString()}
      </p>
    </div>
  )
}

function MetricMini({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg bg-muted/40 px-2.5 py-1.5">
      <p className="text-[10px] text-muted-foreground">{label}</p>
      <p className="font-mono text-sm font-semibold tabular-nums text-foreground">{value}</p>
    </div>
  )
}
