import { AlertCircle, AlertTriangle, CheckCircle2, Info, Sparkles, X } from 'lucide-react'
import type { ReactNode } from 'react'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { useDesignSystemMessages } from '../control-contract.ts'

export type InlineAlertTone = 'accent' | 'info' | 'success' | 'warning' | 'danger'

export interface InlineAlertProps {
  readonly tone?: InlineAlertTone
  readonly title?: ReactNode
  readonly action?: ReactNode
  readonly onDismiss?: () => void
  readonly dismissLabel?: string
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * KIRAKIRA `InfoBar.vue`-inspired borderless soft-tinted inline status banner (`border: 0`).
 */
export function InlineAlert({
  tone = 'accent',
  title,
  action,
  onDismiss,
  dismissLabel,
  testId,
  children,
}: InlineAlertProps) {
  const messages = useDesignSystemMessages()
  const resolvedDismissLabel = dismissLabel ?? messages.close
  const classes = [
    'dkf-inline-alert',
    tone !== 'accent' ? `dkf-inline-alert--${tone}` : null,
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <div
      role={tone === 'danger' || tone === 'warning' ? 'alert' : 'status'}
      data-testid={testId}
      className={classes}
    >
      <span aria-hidden="true" className="dkf-inline-alert__icon">
        {tone === 'success' ? (
          <CheckCircle2 size={18} />
        ) : tone === 'warning' ? (
          <AlertTriangle size={18} />
        ) : tone === 'danger' ? (
          <AlertCircle size={18} />
        ) : tone === 'info' ? (
          <Info size={18} />
        ) : (
          <Sparkles size={18} />
        )}
      </span>
      <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: '3px' }}>
        {title ? (
          <div style={{ fontSize: '13.5px', fontWeight: 700, color: 'var(--dkf-text-1)' }}>
            {title}
          </div>
        ) : null}
        <div style={{ fontSize: '13px', lineHeight: 1.55, color: 'var(--dkf-text-2)' }}>
          {children}
        </div>
      </div>
      {action ? <div style={{ flexShrink: 0, alignSelf: 'center' }}>{action}</div> : null}
      {onDismiss ? (
        <SoftIconButton
          size="xs"
          label={resolvedDismissLabel}
          onClick={onDismiss}
        >
          <X size={14} />
        </SoftIconButton>
      ) : null}
    </div>
  )
}
