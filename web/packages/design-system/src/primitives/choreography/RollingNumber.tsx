import { useState } from 'react'

export interface RollingNumberProps {
  /**
   * Numeric value used to determine vertical flip direction (`up` when increasing, `down` when decreasing).
   */
  readonly value: number
  /**
   * Optional pre-formatted display string (e.g. compact counts `"12.8万"`, timecodes `"04:18"`,
   * or locale-grouped integers `"1,284"`). Defaults to `String(value)`.
   */
  readonly formatted?: string
  /** Optional explicit direction override (`'up' | 'down'`); otherwise derived from `value` delta. */
  readonly direction?: 'up' | 'down'
  readonly prefix?: string
  readonly suffix?: string
  readonly className?: string
  readonly testId?: string
}

interface SlotRecord {
  readonly rightIndex: number
  readonly char: string
  readonly prevChar: string | null
  readonly rollSeq: number
  readonly direction: 'up' | 'down'
}

interface RollingSnapshot {
  readonly value: number
  readonly display: string
  readonly seq: number
  readonly direction: 'up' | 'down'
  readonly slots: readonly SlotRecord[]
}

const DIGIT_RE = /^[0-9]$/

function buildInitialSnapshot(value: number, display: string): RollingSnapshot {
  const chars = Array.from(display)
  const slots: SlotRecord[] = chars.map((char, idx) => ({
    rightIndex: chars.length - 1 - idx,
    char,
    prevChar: null,
    rollSeq: 0,
    direction: 'up',
  }))
  return {
    value,
    display,
    seq: 0,
    direction: 'up',
    slots,
  }
}

function advanceSnapshot(
  prev: RollingSnapshot,
  nextValue: number,
  nextDisplay: string,
  explicitDirection?: 'up' | 'down',
): RollingSnapshot {
  const dir: 'up' | 'down' =
    explicitDirection ?? (nextValue >= prev.value ? 'up' : 'down')
  const prevByRight = new Map<number, SlotRecord>()
  for (const slot of prev.slots) {
    prevByRight.set(slot.rightIndex, slot)
  }

  const chars = Array.from(nextDisplay)
  const nextSeq = prev.seq + 1
  const slots: SlotRecord[] = chars.map((char, idx) => {
    const rightIndex = chars.length - 1 - idx
    const prior = prevByRight.get(rightIndex)
    const isDigit = DIGIT_RE.test(char)
    if (isDigit && (!prior || prior.char !== char)) {
      return {
        rightIndex,
        char,
        prevChar: prior && DIGIT_RE.test(prior.char) ? prior.char : '',
        rollSeq: (prior?.rollSeq ?? 0) + 1,
        direction: dir,
      }
    }
    return {
      rightIndex,
      char,
      prevChar: null,
      rollSeq: prior?.rollSeq ?? 0,
      direction: prior?.direction ?? dir,
    }
  })

  return {
    value: nextValue,
    display: nextDisplay,
    seq: nextSeq,
    direction: dir,
    slots,
  }
}

/**
 * Lightweight zero-dependency odometer number primitive (`PatternedNumberFlow` counterpart):
 * - Anchors digits with `tabular-nums` inside clipped `1.25em` slots while static units & punctuation
 *   (`万`, `,`, `.`, `:`) remain steady.
 * - Rolls only changed numeric columns vertically by increment (`up`) or decrement (`down`) direction,
 *   using a CSS `::before` outgoing-digit strip so DOM `textContent` stays clean and un-duplicated.
 * - Mounts statically (`0ms`) and degrades to instant calm updates under `reduced-motion`.
 */
export function RollingNumber({
  value,
  formatted,
  direction,
  prefix,
  suffix,
  className,
  testId,
}: RollingNumberProps) {
  const display = formatted ?? String(value)
  const [snapshot, setSnapshot] = useState<RollingSnapshot>(() =>
    buildInitialSnapshot(value, display),
  )

  if (snapshot.display !== display || snapshot.value !== value) {
    setSnapshot(advanceSnapshot(snapshot, value, display, direction))
  }

  return (
    <span
      data-testid={testId}
      data-roll-direction={snapshot.seq > 0 ? snapshot.direction : undefined}
      data-roll-seq={String(snapshot.seq)}
      className={['dkf-rolling-num', 'dkf-tabular', className].filter(Boolean).join(' ')}
    >
      {prefix ? <span className="dkf-rolling-num__affix">{prefix}</span> : null}
      {snapshot.slots.map(slot => {
        if (!DIGIT_RE.test(slot.char)) {
          return (
            <span key={`static-${slot.rightIndex}`} className="dkf-rolling-num__static">
              {slot.char}
            </span>
          )
        }
        const parity = slot.rollSeq > 0 ? (slot.rollSeq % 2 === 1 ? 'odd' : 'even') : undefined
        return (
          <span key={`digit-${slot.rightIndex}`} className="dkf-rolling-num__slot">
            <span
              className="dkf-rolling-num__digit"
              data-prev={slot.prevChar !== null ? slot.prevChar : undefined}
              data-roll={slot.rollSeq > 0 ? slot.direction : undefined}
              data-roll-parity={parity}
            >
              {slot.char}
            </span>
          </span>
        )
      })}
      {suffix ? <span className="dkf-rolling-num__affix">{suffix}</span> : null}
    </span>
  )
}
