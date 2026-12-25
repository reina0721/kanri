import type { BitableField, BitableRecord } from '@/lib/api/bitable'
import { BarChart3, Layers, Rows3, Table2 } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { getFieldOptions } from './bitableHelpers'

interface BitableDashboardViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  viewCount: number
}

const CHART_COLORS = ['#3370ff', '#10b981', '#f59e0b', '#ec4899', '#8b5cf6', '#06b6d4']

export function BitableDashboardView({ fields, records, viewCount }: BitableDashboardViewProps) {
  const { t } = useTranslation('kanri')

  const selectField = useMemo(
    () => fields.find((f) => f.type === 'single_select') ?? null,
    [fields],
  )

  const distribution = useMemo(() => {
    if (!selectField) return []
    const options = getFieldOptions(selectField)
    const counts = new Map<string, number>()
    for (const o of options) counts.set(o.id, 0)
    let unassigned = 0
    for (const r of records) {
      const v = String(r.cells[selectField.fieldId] ?? '')
      if (counts.has(v)) counts.set(v, (counts.get(v) ?? 0) + 1)
      else unassigned += 1
    }
    const items = options.map((o, idx) => ({
      id: o.id,
      label: o.label,
      count: counts.get(o.id) ?? 0,
      color: CHART_COLORS[idx % CHART_COLORS.length]!,
    }))
    if (unassigned > 0) {
      items.push({
        id: '__unassigned__',
        label: t('bitable.unassignedGroup'),
        count: unassigned,
        color: '#94a3b8',
      })
    }
    return items
  }, [selectField, records, t])

  const maxCount = Math.max(1, ...distribution.map((d) => d.count))

  return (
    <div className="space-y-6" data-testid="bitable-dashboard-view">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <div className="rounded-xl border bg-card p-4">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Rows3 className="size-4 text-primary" />
            <span>{t('bitable.metricRecords')}</span>
          </div>
          <p className="mt-2 font-mono text-2xl font-semibold">{records.length}</p>
        </div>
        <div className="rounded-xl border bg-card p-4">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Table2 className="size-4 text-indigo-500" />
            <span>{t('bitable.metricFields')}</span>
          </div>
          <p className="mt-2 font-mono text-2xl font-semibold">{fields.length}</p>
        </div>
        <div className="rounded-xl border bg-card p-4">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <Layers className="size-4 text-emerald-500" />
            <span>{t('bitable.metricViews')}</span>
          </div>
          <p className="mt-2 font-mono text-2xl font-semibold">{viewCount}</p>
        </div>
      </div>

      {selectField && (
        <div className="rounded-xl border bg-card p-5 space-y-4">
          <div className="flex items-center gap-2">
            <BarChart3 className="size-4 text-primary" />
            <h3 className="text-sm font-semibold">{selectField.name}</h3>
          </div>
          <div className="space-y-3">
            {distribution.map((item) => {
              const pct = records.length > 0 ? Math.round((item.count / records.length) * 100) : 0
              const widthPct = Math.round((item.count / maxCount) * 100)
              return (
                <div key={item.id} className="space-y-1">
                  <div className="flex items-center justify-between text-xs">
                    <span className="font-medium text-foreground">{item.label}</span>
                    <span className="font-mono text-muted-foreground">
                      {item.count} ({pct}%)
                    </span>
                  </div>
                  <div className="h-2.5 w-full overflow-hidden rounded-full bg-muted">
                    <div
                      className="h-full rounded-full transition-all"
                      style={{ width: `${widthPct}%`, backgroundColor: item.color }}
                    />
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}
