import { Separator as BaseSeparator } from '@base-ui/react/separator'
import type { ReactNode } from 'react'

export interface KbdProps {
  readonly children: ReactNode
}

/**
 * Tactile borderless keycap badge (e.g. `Space`, `⌘ K`, `Esc`).
 */
export function Kbd({ children }: KbdProps) {
  return <kbd className="dkf-kbd">{children}</kbd>
}

export interface DividerProps {
  readonly label?: ReactNode
  readonly testId?: string
}

/**
 * Ultra-soft luminance Divider (`--dkf-divider`), supporting optional centered milestone text
 * (e.g. `"上次看到这里"`).
 */
export function Divider({ label, testId }: DividerProps) {
  if (!label) {
    return (
      <BaseSeparator
        data-testid={testId}
        className="dkf-divider dkf-divider--plain"
      />
    )
  }

  return (
    <div role="separator" data-testid={testId} className="dkf-divider">
      <span>{label}</span>
    </div>
  )
}
