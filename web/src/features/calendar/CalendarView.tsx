import { Button } from '@kanri/design-system/office'
import { listWorkspaceCalendarEvents, type WorkspaceCalendarEvent } from '@/lib/api/bitable'
import { mapApiError } from '@/lib/api/errors'
import { cn } from '@/lib/utils'
import { Calendar as CalendarIcon, ChevronLeft, ChevronRight, Loader2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { toast } from 'sonner'

export function CalendarView() {
  const { t, i18n } = useTranslation('kanri')
  const [cursor, setCursor] = useState(() => {
    const d = new Date()
    return new Date(d.getFullYear(), d.getMonth(), 1)
  })
  const [events, setEvents] = useState<WorkspaceCalendarEvent[]>([])
  const [loading, setLoading] = useState(true)

  const year = cursor.getFullYear()
  const month = cursor.getMonth()
  const fromISO = `${year}-${String(month + 1).padStart(2, '0')}-01`
  const lastDay = new Date(year, month + 1, 0).getDate()
  const toISO = `${year}-${String(month + 1).padStart(2, '0')}-${String(lastDay).padStart(2, '0')}`

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    void listWorkspaceCalendarEvents({ from: fromISO, to: toISO })
      .then((items) => {
        if (!cancelled) setEvents(items)
      })
      .catch((err) => {
        if (!cancelled) toast.error(mapApiError(err, t('common.unknownError')).message)
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [fromISO, toISO, t])

  const byDay = useMemo(() => {
    const map = new Map<string, WorkspaceCalendarEvent[]>()
    for (const ev of events) {
      const iso = ev.startAt.slice(0, 10)
      const list = map.get(iso) ?? []
      list.push(ev)
      map.set(iso, list)
    }
    return map
  }, [events])

  const firstWeekday = new Date(year, month, 1).getDay()
  const cells = Array.from({ length: Math.ceil((firstWeekday + lastDay) / 7) * 7 }, (_, i) => {
    const dayNum = i - firstWeekday + 1
    if (dayNum < 1 || dayNum > lastDay) return null
    const iso = `${year}-${String(month + 1).padStart(2, '0')}-${String(dayNum).padStart(2, '0')}`
    return { dayNum, iso, items: byDay.get(iso) ?? [] }
  })

  return (
    <div className="mx-auto max-w-6xl space-y-4 p-4 sm:p-6" data-testid="workspace-calendar-view">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <CalendarIcon className="size-5 text-primary" />
          <h1 className="text-xl font-semibold tracking-tight">
            {t('suites.calendarTitle')} · {year}-{String(month + 1).padStart(2, '0')}
          </h1>
          {loading && <Loader2 className="size-4 animate-spin text-muted-foreground" />}
        </div>
        <div className="flex items-center gap-1.5">
          <Button type="button" size="icon" variant="outline" className="h-8 w-8" onClick={() => setCursor(new Date(year, month - 1, 1))}>
            <ChevronLeft className="size-4" />
          </Button>
          <Button type="button" size="sm" variant="outline" className="h-8 text-xs" onClick={() => { const n = new Date(); setCursor(new Date(n.getFullYear(), n.getMonth(), 1)) }}>
            {t('suites.today')}
          </Button>
          <Button type="button" size="icon" variant="outline" className="h-8 w-8" onClick={() => setCursor(new Date(year, month + 1, 1))}>
            <ChevronRight className="size-4" />
          </Button>
        </div>
      </div>

      <div className="overflow-hidden rounded-xl border bg-background shadow-xs">
        <div className="grid grid-cols-7 border-b bg-muted/30 text-center text-xs font-medium text-muted-foreground">
          {[0, 1, 2, 3, 4, 5, 6].map((dow) => (
            <div key={dow} className="py-2">
              {new Intl.DateTimeFormat(i18n.language || undefined, { weekday: 'short' }).format(new Date(2024, 0, 7 + dow))}
            </div>
          ))}
        </div>
        <div className="grid grid-cols-7 divide-x divide-y">
          {cells.map((cell, idx) => (
            <div key={idx} className={cn('min-h-[112px] p-2', !cell && 'bg-muted/20')}>
              {cell && (
                <>
                  <div className="mb-1.5 text-xs font-medium text-muted-foreground">{cell.dayNum}</div>
                  <div className="space-y-1">
                    {cell.items.slice(0, 4).map((ev) => (
                      <Link
                        key={ev.eventId}
                        to={`/s/${encodeURIComponent(ev.spaceId)}/node/${encodeURIComponent(ev.nodeId)}`}
                        className="block truncate rounded bg-primary/12 px-1.5 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/20"
                      >
                        {ev.title}
                      </Link>
                    ))}
                    {cell.items.length > 4 && (
                      <div className="text-[10px] text-muted-foreground">+{cell.items.length - 4}</div>
                    )}
                  </div>
                </>
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
