import { Calendar, ChevronLeft, ChevronRight, Clock, Film } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { Button } from '../actions/Button.tsx'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  useFieldControl,
  useValidationShake,
  type ControlSize,
} from '../control-contract.ts'
import { ScrollArea } from '../navigation/ScrollArea.tsx'
import { Segmented } from '../navigation/Segmented.tsx'
import { Flyout } from '../overlays/Popover.tsx'

function pad2(n: number): string {
  return String(Math.max(0, Math.floor(n))).padStart(2, '0')
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v))
}

export function formatTimecode(totalSeconds: number, includeHours = true): string {
  const safe = Math.max(0, Math.floor(Number.isFinite(totalSeconds) ? totalSeconds : 0))
  const hours = Math.floor(safe / 3600)
  const minutes = Math.floor((safe % 3600) / 60)
  const seconds = safe % 60
  if (!includeHours && hours === 0) {
    return `${pad2(minutes)}:${pad2(seconds)}`
  }
  return `${pad2(hours)}:${pad2(minutes)}:${pad2(seconds)}`
}

export function parseTimecode(raw: string): number {
  const parts = raw
    .trim()
    .split(':')
    .map(p => Number.parseInt(p.trim(), 10))
    .filter(n => Number.isFinite(n) && n >= 0)
  if (parts.length === 3) {
    return parts[0]! * 3600 + parts[1]! * 60 + parts[2]!
  }
  if (parts.length === 2) {
    return parts[0]! * 60 + parts[1]!
  }
  if (parts.length === 1) {
    return parts[0]!
  }
  return 0
}

interface WheelColumnProps {
  readonly label: string
  readonly values: readonly number[]
  readonly selected: number
  readonly formatOption?: (val: number) => string
  readonly onSelect: (val: number) => void
  readonly testId?: string
}

function WheelColumn({
  label,
  values,
  selected,
  formatOption = pad2,
  onSelect,
  testId,
}: WheelColumnProps) {
  const activeBtnRef = useRef<HTMLButtonElement | null>(null)

  useEffect(() => {
    if (activeBtnRef.current && typeof activeBtnRef.current.scrollIntoView === 'function') {
      activeBtnRef.current.scrollIntoView({ block: 'nearest' })
    }
  }, [selected])

  return (
    <div className="dkf-wheel-col" data-testid={testId}>
      <div className="dkf-wheel-col__label">{label}</div>
      <ScrollArea maxHeight={184} className="dkf-wheel-col__scroll">
        <div role="listbox" aria-label={label} className="dkf-wheel-col__list">
          {values.map(v => {
            const active = v === selected
            return (
              <button
                {...rippleProps({ tone: active ? 'on-accent' : 'tinted' })}
                key={v}
                ref={active ? activeBtnRef : undefined}
                type="button"
                role="option"
                aria-selected={active}
                data-selected={active ? 'true' : undefined}
                data-testid={testId ? `${testId}-${v}` : undefined}
                className="dkf-wheel-col__item dkf-tabular"
                onClick={() => onSelect(v)}
              >
                {formatOption(v)}
              </button>
            )
          })}
        </div>
      </ScrollArea>
    </div>
  )
}

export interface TimecodePickerProps {
  readonly id?: string
  /** Timecode offset in integer seconds (`0` -> `00 : 00 : 00`). */
  readonly valueSeconds: number
  readonly onValueSecondsChange: (nextSeconds: number) => void
  readonly includeHours?: boolean
  readonly maxHours?: number
  readonly mode?: 'timecode' | 'clock'
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

/**
 * KIRAKIRA `BaseDateTimePicker` (`时间码 00 : 00 : 00` & `时间 10 : 38 : 38`) borderless wheel picker:
 * - Unified `InputShell` trigger with O(1) delegated ripples & validation headshake.
 * - 3-column Tier 1 acrylic wheel flyout (`Hours / Minutes / Seconds`) with direct keyboard `ArrowUp/Down`.
 */
export function TimecodePicker({
  id: propId,
  valueSeconds,
  onValueSecondsChange,
  includeHours = true,
  maxHours = 23,
  mode = 'timecode',
  size = 'md',
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId = 'timecode-picker',
}: TimecodePickerProps) {
  const messages = useDesignSystemMessages()
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)
  const [open, setOpen] = useState(false)

  const maxTotal = (maxHours + 1) * 3600 - 1
  const safeSeconds = clamp(Math.floor(valueSeconds || 0), 0, maxTotal)
  const hours = Math.floor(safeSeconds / 3600)
  const minutes = Math.floor((safeSeconds % 3600) / 60)
  const seconds = safeSeconds % 60

  const hourValues = useMemo(() => Array.from({ length: maxHours + 1 }, (_, i) => i), [maxHours])
  const sixtyValues = useMemo(() => Array.from({ length: 60 }, (_, i) => i), [])

  const updateParts = (h: number, m: number, s: number) => {
    onValueSecondsChange(clamp(h * 3600 + m * 60 + s, 0, maxTotal))
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLButtonElement>) => {
    if (fieldCtrl.disabled) return
    const delta = e.shiftKey ? 10 : 1
    if (e.key === 'ArrowUp') {
      e.preventDefault()
      onValueSecondsChange(clamp(safeSeconds + delta, 0, maxTotal))
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      onValueSecondsChange(clamp(safeSeconds - delta, 0, maxTotal))
    } else if (e.key === 'Home') {
      e.preventDefault()
      onValueSecondsChange(0)
    }
  }

  const displaySegments = includeHours
    ? `${pad2(hours)} : ${pad2(minutes)} : ${pad2(seconds)}`
    : `${pad2(minutes)} : ${pad2(seconds)}`

  return (
    <Flyout
      open={open}
      onOpenChange={next => {
        if (!fieldCtrl.disabled) setOpen(next)
      }}
      side="auto"
      align="start"
      testId={`${testId}-popup`}
      trigger={
        <button
          {...rippleProps({ disabled: fieldCtrl.disabled, tone: 'tinted' })}
          ref={node => fieldCtrl.bindFocusTarget(node)}
          id={fieldCtrl.id}
          type="button"
          disabled={fieldCtrl.disabled}
          aria-label={ariaLabel ?? (mode === 'clock' ? messages.clockTimeLabel : messages.mediaTimecodeLabel)}
          aria-invalid={fieldCtrl.invalid || undefined}
          aria-required={fieldCtrl.required || undefined}
          aria-describedby={fieldCtrl.ariaDescribedBy}
          data-invalid={fieldCtrl.invalid ? 'true' : undefined}
          data-dkf-shake={shakeParity}
          data-testid={testId}
          onKeyDown={handleKeyDown}
          className={[
            'dkf-input-shell',
            'dkf-datetime-trigger',
            size === 'sm' ? 'dkf-datetime-trigger--sm' : size === 'lg' ? 'dkf-datetime-trigger--lg' : null,
          ]
            .filter(Boolean)
            .join(' ')}
        >
          <span className="dkf-field__icon" aria-hidden="true">
            {mode === 'clock' ? <Clock size={15} /> : <Film size={15} />}
          </span>
          <span className="dkf-tabular" style={{ fontWeight: 700, letterSpacing: '0.02em' }}>
            {displaySegments}
          </span>
          <span className="dkf-field__stripe" aria-hidden="true" />
        </button>
      }
    >
      <div className="dkf-datetime-flyout">
        <div className="dkf-wheel-grid">
          {includeHours ? (
            <WheelColumn
              label={messages.hours}
              values={hourValues}
              selected={hours}
              testId={`${testId}-hours`}
              onSelect={h => updateParts(h, minutes, seconds)}
            />
          ) : null}
          <WheelColumn
            label={messages.minutes}
            values={sixtyValues}
            selected={minutes}
            testId={`${testId}-minutes`}
            onSelect={m => updateParts(hours, m, seconds)}
          />
          <WheelColumn
            label={messages.seconds}
            values={sixtyValues}
            selected={seconds}
            testId={`${testId}-seconds`}
            onSelect={s => updateParts(hours, minutes, s)}
          />
        </div>
        <div className="dkf-datetime-flyout__footer">
          {mode === 'clock' ? (
            <Button
              size="sm"
              variant="tertiary"
              onClick={() => {
                const now = new Date()
                updateParts(now.getHours(), now.getMinutes(), now.getSeconds())
              }}
            >
              {messages.now}
            </Button>
          ) : (
            <Button size="sm" variant="tertiary" onClick={() => onValueSecondsChange(0)}>
              00:00:00
            </Button>
          )}
          <Button size="sm" variant="primary" shape="capsule" onClick={() => setOpen(false)}>
            {messages.confirm}
          </Button>
        </div>
      </div>
    </Flyout>
  )
}

export const TimePicker = (props: Omit<TimecodePickerProps, 'mode'>) => (
  <TimecodePicker {...props} mode="clock" maxHours={23} />
)

export interface DatePickerProps {
  readonly id?: string
  /** ISO date string `YYYY-MM-DD` (or `YYYY-MM-DDTHH:mm` when `enableTime` is true). */
  readonly value: string
  readonly onValueChange: (nextIso: string) => void
  readonly locale?: string
  readonly enableTime?: boolean
  readonly minYear?: number
  readonly maxYear?: number
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

interface ParsedCalendarDate {
  readonly year: number
  readonly month: number // 1..12
  readonly day: number // 1..31
  readonly hour: number
  readonly minute: number
}

function daysInMonth(year: number, month1Based: number): number {
  return new Date(year, month1Based, 0).getDate()
}

function parseIsoDateString(raw: string): ParsedCalendarDate {
  const m = /^(\d{4})-(\d{2})-(\d{2})(?:[T\s](\d{2}):(\d{2}))?/.exec(raw.trim())
  if (m) {
    const year = Number(m[1])
    const month = clamp(Number(m[2]), 1, 12)
    const maxD = daysInMonth(year, month)
    const day = clamp(Number(m[3]), 1, maxD)
    const hour = m[4] ? clamp(Number(m[4]), 0, 23) : 12
    const minute = m[5] ? clamp(Number(m[5]), 0, 59) : 0
    return { year, month, day, hour, minute }
  }
  const fallback = new Date(2026, 11, 22, 12, 0)
  return {
    year: fallback.getFullYear(),
    month: fallback.getMonth() + 1,
    day: fallback.getDate(),
    hour: 12,
    minute: 0,
  }
}

function formatIsoOutput(d: ParsedCalendarDate, enableTime: boolean): string {
  const datePart = `${String(d.year).padStart(4, '0')}-${pad2(d.month)}-${pad2(d.day)}`
  if (!enableTime) return datePart
  return `${datePart}T${pad2(d.hour)}:${pad2(d.minute)}`
}

/**
 * KIRAKIRA `BaseDateTimePicker` (`日期 2026 / 12 / 22 · 周二`)-inspired borderless Date & DateTime picker:
 * - Zero heavy third-party date library bloat; formats weekday & month headers natively via `Intl.DateTimeFormat`.
 * - Switchable between a 7-column borderless Month Calendar grid (with O(1) delegated ripples on every day cell)
 *   and KIRAKIRA's 3-column `Year / Month / Day` scroll wheel.
 */
export function DatePicker({
  id: propId,
  value,
  onValueChange,
  locale = 'zh-Hans',
  enableTime = false,
  minYear = 2016,
  maxYear = 2036,
  size = 'md',
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId = 'date-picker',
}: DatePickerProps) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.datePickerLabel
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)
  const [open, setOpen] = useState(false)
  const [pickerView, setPickerView] = useState<'calendar' | 'wheel'>('calendar')

  const parsed = useMemo(() => parseIsoDateString(value), [value])
  const [browseYear, setBrowseYear] = useState(parsed.year)
  const [browseMonth, setBrowseMonth] = useState(parsed.month)

  useEffect(() => {
    setBrowseYear(parsed.year)
    setBrowseMonth(parsed.month)
  }, [parsed.month, parsed.year])

  const weekdayShort = useMemo(() => {
    try {
      const dt = new Date(parsed.year, parsed.month - 1, parsed.day)
      return new Intl.DateTimeFormat(locale, { weekday: 'short' }).format(dt)
    } catch {
      return ''
    }
  }, [locale, parsed.day, parsed.month, parsed.year])

  const weekdayHeaders = useMemo(() => {
    return Array.from({ length: 7 }, (_, i) => {
      try {
        return new Intl.DateTimeFormat(locale, { weekday: 'narrow' }).format(new Date(2026, 0, 4 + i))
      } catch {
        return ['S', 'M', 'T', 'W', 'T', 'F', 'S'][i]!
      }
    })
  }, [locale])

  const commitDate = (next: Partial<ParsedCalendarDate>) => {
    const year = clamp(next.year ?? parsed.year, minYear, maxYear)
    const month = clamp(next.month ?? parsed.month, 1, 12)
    const maxD = daysInMonth(year, month)
    const day = clamp(next.day ?? parsed.day, 1, maxD)
    const hour = clamp(next.hour ?? parsed.hour, 0, 23)
    const minute = clamp(next.minute ?? parsed.minute, 0, 59)
    onValueChange(formatIsoOutput({ year, month, day, hour, minute }, enableTime))
  }

  const calendarCells = useMemo(() => {
    const firstWeekday = new Date(browseYear, browseMonth - 1, 1).getDay()
    const totalDays = daysInMonth(browseYear, browseMonth)
    const cells: Array<number | null> = Array.from({ length: firstWeekday }, () => null)
    for (let d = 1; d <= totalDays; d++) cells.push(d)
    return cells
  }, [browseMonth, browseYear])

  const stepMonth = (delta: number) => {
    const d = new Date(browseYear, browseMonth - 1 + delta, 1)
    setBrowseYear(clamp(d.getFullYear(), minYear, maxYear))
    setBrowseMonth(d.getMonth() + 1)
  }

  const yearValues = useMemo(
    () => Array.from({ length: Math.max(1, maxYear - minYear + 1) }, (_, i) => minYear + i),
    [maxYear, minYear],
  )
  const monthValues = useMemo(() => Array.from({ length: 12 }, (_, i) => i + 1), [])
  const dayValues = useMemo(
    () => Array.from({ length: daysInMonth(parsed.year, parsed.month) }, (_, i) => i + 1),
    [parsed.month, parsed.year],
  )
  const hourValues = useMemo(() => Array.from({ length: 24 }, (_, i) => i), [])
  const minuteValues = useMemo(() => Array.from({ length: 60 }, (_, i) => i), [])

  const triggerText = enableTime
    ? `${parsed.year} / ${pad2(parsed.month)} / ${pad2(parsed.day)} · ${pad2(parsed.hour)}:${pad2(parsed.minute)}`
    : `${parsed.year} / ${pad2(parsed.month)} / ${pad2(parsed.day)}${weekdayShort ? ` · ${weekdayShort}` : ''}`

  return (
    <Flyout
      open={open}
      onOpenChange={next => {
        if (!fieldCtrl.disabled) setOpen(next)
      }}
      side="auto"
      align="start"
      testId={`${testId}-popup`}
      trigger={
        <button
          {...rippleProps({ disabled: fieldCtrl.disabled, tone: 'tinted' })}
          ref={node => fieldCtrl.bindFocusTarget(node)}
          id={fieldCtrl.id}
          type="button"
          disabled={fieldCtrl.disabled}
          aria-label={resolvedAriaLabel}
          aria-invalid={fieldCtrl.invalid || undefined}
          aria-required={fieldCtrl.required || undefined}
          aria-describedby={fieldCtrl.ariaDescribedBy}
          data-invalid={fieldCtrl.invalid ? 'true' : undefined}
          data-dkf-shake={shakeParity}
          data-testid={testId}
          className={[
            'dkf-input-shell',
            'dkf-datetime-trigger',
            size === 'sm' ? 'dkf-datetime-trigger--sm' : size === 'lg' ? 'dkf-datetime-trigger--lg' : null,
          ]
            .filter(Boolean)
            .join(' ')}
        >
          <span className="dkf-field__icon" aria-hidden="true">
            <Calendar size={15} />
          </span>
          <span className="dkf-tabular" style={{ fontWeight: 650 }}>
            {triggerText}
          </span>
          <span className="dkf-field__stripe" aria-hidden="true" />
        </button>
      }
    >
      <div className="dkf-datetime-flyout" style={{ minWidth: '276px' }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: '8px' }}>
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: '4px' }}>
            {pickerView === 'calendar' ? (
              <>
                <SoftIconButton size="sm" label={messages.prevPage} onClick={() => stepMonth(-1)}>
                  <ChevronLeft size={15} />
                </SoftIconButton>
                <span className="dkf-tabular" style={{ fontSize: '13.5px', fontWeight: 750, padding: '0 4px' }}>
                  {browseYear} / {pad2(browseMonth)}
                </span>
                <SoftIconButton size="sm" label={messages.nextPage} onClick={() => stepMonth(1)}>
                  <ChevronRight size={15} />
                </SoftIconButton>
              </>
            ) : (
              <span className="dkf-tabular" style={{ fontSize: '13.5px', fontWeight: 750, padding: '0 6px' }}>
                {parsed.year} / {pad2(parsed.month)} / {pad2(parsed.day)}
              </span>
            )}
          </div>

          <Segmented
            variant="surface"
            size="sm"
            ariaLabel={messages.datePickerModeLabel}
            value={pickerView}
            onValueChange={setPickerView}
            testId={`${testId}-view-mode`}
            options={[
              { id: 'calendar', label: messages.calendarView },
              { id: 'wheel', label: messages.wheelView },
            ]}
          />
        </div>

        {pickerView === 'calendar' ? (
          <div className="dkf-calendar-grid" data-testid={`${testId}-calendar`}>
            {weekdayHeaders.map((w, i) => (
              <span key={i} className="dkf-calendar-grid__weekday">
                {w}
              </span>
            ))}
            {calendarCells.map((day, idx) => {
              if (day === null) {
                return <span key={`blank-${idx}`} />
              }
              const selected =
                browseYear === parsed.year && browseMonth === parsed.month && day === parsed.day
              return (
                <button
                  {...rippleProps({ centered: true, tone: selected ? 'on-accent' : 'tinted' })}
                  key={`day-${day}`}
                  type="button"
                  data-selected={selected ? 'true' : undefined}
                  data-testid={`${testId}-day-${day}`}
                  className="dkf-calendar-grid__day dkf-tabular"
                  onClick={() => {
                    commitDate({ year: browseYear, month: browseMonth, day })
                    if (!enableTime) setOpen(false)
                  }}
                >
                  {day}
                </button>
              )
            })}
          </div>
        ) : (
          <div className="dkf-wheel-grid" data-testid={`${testId}-wheels`}>
            <WheelColumn
              label="YYYY"
              values={yearValues}
              selected={parsed.year}
              formatOption={String}
              testId={`${testId}-year`}
              onSelect={y => commitDate({ year: y })}
            />
            <WheelColumn
              label="MM"
              values={monthValues}
              selected={parsed.month}
              testId={`${testId}-month`}
              onSelect={m => commitDate({ month: m })}
            />
            <WheelColumn
              label="DD"
              values={dayValues}
              selected={parsed.day}
              testId={`${testId}-day-wheel`}
              onSelect={d => commitDate({ day: d })}
            />
          </div>
        )}

        {enableTime ? (
          <div className="dkf-wheel-grid" style={{ paddingTop: '6px' }}>
            <WheelColumn
              label={messages.hours}
              values={hourValues}
              selected={parsed.hour}
              testId={`${testId}-hour`}
              onSelect={h => commitDate({ hour: h })}
            />
            <WheelColumn
              label={messages.minutes}
              values={minuteValues}
              selected={parsed.minute}
              testId={`${testId}-minute`}
              onSelect={m => commitDate({ minute: m })}
            />
          </div>
        ) : null}

        <div className="dkf-datetime-flyout__footer">
          <Button
            size="sm"
            variant="tertiary"
            onClick={() => {
              const now = new Date()
              const nextY = clamp(now.getFullYear(), minYear, maxYear)
              const nextM = now.getMonth() + 1
              setBrowseYear(nextY)
              setBrowseMonth(nextM)
              commitDate({
                year: nextY,
                month: nextM,
                day: now.getDate(),
                hour: now.getHours(),
                minute: now.getMinutes(),
              })
            }}
          >
            {messages.today}
          </Button>
          <Button size="sm" variant="primary" shape="capsule" onClick={() => setOpen(false)}>
            {messages.confirm}
          </Button>
        </div>
      </div>
    </Flyout>
  )
}

export const DateTimePicker = (props: Omit<DatePickerProps, 'enableTime'>) => (
  <DatePicker {...props} enableTime />
)
