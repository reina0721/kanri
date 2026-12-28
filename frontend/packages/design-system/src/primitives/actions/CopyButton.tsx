import { Check, Copy } from 'lucide-react'
import { useEffect, useRef, useState, type ComponentPropsWithRef } from 'react'
import { MorphSwap } from '../choreography/MorphSwap.tsx'
import {
  resolveTestId,
  useDesignSystemMessages,
  type ControlSize,
} from '../control-contract.ts'
import { Button, type ButtonSeverity, type ButtonVariant } from './Button.tsx'

export interface CopyButtonProps
  extends Omit<ComponentPropsWithRef<'button'>, 'children' | 'onClick' | 'value'> {
  readonly text?: string
  readonly value?: string
  readonly label?: string
  readonly copiedLabel?: string
  readonly size?: ControlSize
  readonly variant?: ButtonVariant
  readonly disabled?: boolean
  readonly testId?: string
  readonly onCopied?: (text: string) => void
}

/**
 * Guaranteed `0.00px` CLS CopyButton:
 * Stacks `label` and `copiedLabel` in a shared `1 / 1` inline-grid cell so switching
 * between short (`"复制"`) and long (`"已复制短链"`) labels never shifts toolbar layout.
 */
export function CopyButton({
  text,
  value,
  label,
  copiedLabel,
  size = 'md',
  variant = 'secondary',
  disabled = false,
  testId,
  onCopied,
  ...rest
}: CopyButtonProps) {
  const payload = text ?? value ?? ''
  const messages = useDesignSystemMessages()
  const resolvedLabel = label ?? messages.copy
  const resolvedCopiedLabel = copiedLabel ?? messages.copied
  const resolvedTestId = resolveTestId(testId, rest as Record<string, unknown>)
  const [copied, setCopied] = useState(false)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current)
    }
  }, [])

  const handleCopy = async () => {
    try {
      if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(payload)
      }
    } catch {
      // Fallback ignored in restricted sandboxes; still surface UI confirmation callback
    }
    setCopied(true)
    onCopied?.(payload)
    if (timerRef.current) clearTimeout(timerRef.current)
    timerRef.current = setTimeout(() => {
      setCopied(false)
    }, 1600)
  }

  const severity: ButtonSeverity = copied ? 'success' : 'default'

  return (
    <Button
      {...rest}
      size={size}
      shape="capsule"
      variant={variant}
      severity={severity}
      disabled={disabled}
      testId={resolvedTestId}
      aria-label={rest['aria-label'] ?? (copied ? resolvedCopiedLabel : resolvedLabel)}
      leadingIcon={
        <MorphSwap stateKey={copied ? 'copied' : 'idle'}>
          {copied ? <Check size={14} strokeWidth={2.6} /> : <Copy size={14} />}
        </MorphSwap>
      }
      onClick={() => {
        void handleCopy()
      }}
    >
      <span className="dkf-copy-btn__stack">
        <span
          className="dkf-copy-btn__cell"
          data-visible={!copied ? 'true' : 'false'}
          aria-hidden={copied || undefined}
        >
          {resolvedLabel}
        </span>
        <span
          className="dkf-copy-btn__cell"
          data-visible={copied ? 'true' : 'false'}
          aria-hidden={!copied || undefined}
        >
          {resolvedCopiedLabel}
        </span>
      </span>
    </Button>
  )
}
