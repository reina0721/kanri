import { useEffect, useRef, useState, type ReactNode } from 'react'

export interface MorphSwapProps {
  /** Key identifying the currently displayed visual state; transitions trigger only when this changes. */
  readonly stateKey: string | number | boolean
  readonly className?: string
  readonly testId?: string
  readonly children: ReactNode
}

interface LayerSnapshot {
  readonly key: string
  readonly node: ReactNode
}

const MORPH_DURATION_MS = 175

/**
 * In-place optical micro-blur cross-morph container (`grid-area: 1 / 1`, zero layout jump):
 * - Initial mount renders cleanly at `0ms` with no ambient entrance.
 * - State changes synchronously freeze the outgoing snapshot on frame 0 before paint and stack
 *   outgoing/incoming layers briefly (`opacity` + `scale(0.88 <-> 1)` + transient `blur(1.5px) -> none`),
 *   leaving `filter: none` at rest so no GPU layer lingers.
 * - Under `reducedMotion`, CSS hides the outgoing layer immediately with a calm `110ms` transition.
 */
export function MorphSwap({ stateKey, className, testId, children }: MorphSwapProps) {
  const keyStr = String(stateKey)
  const [committed, setCommitted] = useState<LayerSnapshot>(() => ({ key: keyStr, node: children }))
  const [outgoing, setOutgoing] = useState<LayerSnapshot | null>(null)
  const [animating, setAnimating] = useState(false)
  const [morphSeq, setMorphSeq] = useState(0)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  // Synchronously capture outgoing snapshot during render so frame 0 commits with zero flash
  if (committed.key !== keyStr) {
    setOutgoing(committed)
    setCommitted({ key: keyStr, node: children })
    setAnimating(true)
    setMorphSeq(s => s + 1)
  } else if (committed.node !== children) {
    setCommitted({ key: keyStr, node: children })
  }

  useEffect(() => {
    if (morphSeq === 0) return undefined
    if (timerRef.current !== null) clearTimeout(timerRef.current)
    timerRef.current = setTimeout(() => {
      timerRef.current = null
      setOutgoing(null)
      setAnimating(false)
    }, MORPH_DURATION_MS)
    return () => {
      if (timerRef.current !== null) {
        clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
  }, [morphSeq])

  return (
    <span
      data-testid={testId}
      data-morph-state={keyStr}
      data-morphing={animating ? 'true' : undefined}
      className={['dkf-morph-swap', className].filter(Boolean).join(' ')}
    >
      {outgoing ? (
        <span
          key={`out-${outgoing.key}-${morphSeq}`}
          aria-hidden="true"
          className="dkf-morph-swap__layer dkf-morph-swap__layer--out"
        >
          {outgoing.node}
        </span>
      ) : null}
      <span
        key={`in-${keyStr}`}
        className={[
          'dkf-morph-swap__layer',
          animating ? 'dkf-morph-swap__layer--in' : null,
        ]
          .filter(Boolean)
          .join(' ')}
      >
        {children}
      </span>
    </span>
  )
}
