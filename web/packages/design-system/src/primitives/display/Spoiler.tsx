import { useState, type ReactNode } from 'react'
import { useDesignSystemMessages } from '../control-contract.ts'

export interface SpoilerProps {
  readonly tone?: 'dark' | 'accent'
  readonly block?: boolean
  readonly title?: string
  readonly defaultRevealed?: boolean
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * Moegirl / KIRAKIRA `Spoiler.vue`-inspired inline & block spoiler mask:
 * - Reveals smoothly on pointer hover, keyboard focus, or touch/click toggle (`Enter` / `Space`).
 * - Fully preserves nested `<ruby><rt>` furigana annotations.
 */
export function Spoiler({
  tone = 'dark',
  block = false,
  title,
  defaultRevealed = false,
  testId,
  children,
}: SpoilerProps) {
  const messages = useDesignSystemMessages()
  const [revealed, setRevealed] = useState(defaultRevealed)

  return (
    <span
      role="button"
      tabIndex={0}
      title={revealed ? undefined : (title ?? messages.spoilerHint)}
      aria-expanded={revealed}
      data-revealed={revealed ? 'true' : 'false'}
      data-testid={testId}
      className={[
        'dkf-spoiler',
        tone === 'accent' ? 'dkf-spoiler--accent' : null,
        block ? 'dkf-spoiler--block' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      onClick={() => setRevealed(prev => !prev)}
      onKeyDown={e => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          setRevealed(prev => !prev)
        }
      }}
    >
      {children}
    </span>
  )
}
