import { OTPField as BaseOTPField } from '@base-ui/react/otp-field'
import { useEffect, useState } from 'react'
import { Button } from '../actions/Button.tsx'
import {
  useDesignSystemMessages,
  useFieldControl,
  useValidationShake,
  type ControlSize,
} from '../control-contract.ts'

export interface OtpInputProps {
  readonly id?: string
  readonly value: string
  readonly onValueChange: (next: string) => void
  readonly onValueComplete?: (code: string) => void
  readonly length?: number
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

/**
 * 6-digit / N-digit borderless recessed verification code grid powered by `@base-ui/react/otp-field`,
 * aligned to the `32 / 38 / 44px` control grid and integrated with `<Field>`
 * (`label` click focuses slot 0, `error` highlights all slots with 2px coral stripe).
 */
export function OtpInput({
  id: propId,
  value,
  onValueChange,
  onValueComplete,
  length = 6,
  size = 'md',
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId = 'otp-input',
}: OtpInputProps) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.verificationCodeLabel
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)

  return (
    <BaseOTPField.Root
      length={length}
      value={value}
      disabled={fieldCtrl.disabled}
      validationType="numeric"
      aria-label={resolvedAriaLabel}
      aria-required={fieldCtrl.required || undefined}
      aria-describedby={fieldCtrl.ariaDescribedBy}
      data-testid={testId}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-disabled={fieldCtrl.disabled ? 'true' : undefined}
      data-dkf-shake={shakeParity}
      className={[
        'dkf-otp-group',
        size === 'sm' ? 'dkf-otp-group--sm' : size === 'lg' ? 'dkf-otp-group--lg' : null,
      ]
        .filter(Boolean)
        .join(' ')}
      onValueChange={next => onValueChange(next)}
      onValueComplete={done => onValueComplete?.(done)}
    >
      {Array.from({ length }, (_, idx) => (
        <span key={idx} className="dkf-otp-slot-wrap">
          <BaseOTPField.Input
            ref={idx === 0 ? el => fieldCtrl.bindFocusTarget(el) : undefined}
            id={idx === 0 ? fieldCtrl.id : undefined}
            required={fieldCtrl.required || undefined}
            aria-label={idx === 0 ? undefined : `${resolvedAriaLabel} ${idx + 1}`}
            aria-invalid={fieldCtrl.invalid || undefined}
            data-testid={`${testId}-slot-${idx}`}
            className="dkf-otp-slot"
          />
          <span className="dkf-field__stripe" aria-hidden="true" />
        </span>
      ))}
    </BaseOTPField.Root>
  )
}

export interface CountdownCodeButtonProps {
  readonly cooldownSeconds?: number
  readonly sendLabel?: string
  readonly resendLabel?: string
  readonly size?: ControlSize
  readonly inline?: boolean
  readonly disabled?: boolean
  readonly testId?: string
  readonly onSendCode: () => Promise<boolean | void> | boolean | void
}

/**
 * Tabular-nums verification code sender button with cooldown countdown (KIRAKIRA `SendVerificationCode` pattern).
 * Supports both standalone capsule button and `inline` compact mode inside `TextField` `trailingAction`.
 */
export function CountdownCodeButton({
  cooldownSeconds = 60,
  sendLabel,
  resendLabel,
  size,
  inline = false,
  disabled = false,
  testId = 'countdown-code-btn',
  onSendCode,
}: CountdownCodeButtonProps) {
  const messages = useDesignSystemMessages()
  const resolvedSend = sendLabel ?? messages.sendCode
  const resolvedResend = resendLabel ?? messages.resendCode
  const resolvedSize: ControlSize = size ?? (inline ? 'sm' : 'md')
  const useInlineCompact = inline && size === undefined
  const [remaining, setRemaining] = useState(0)
  const [hasSentOnce, setHasSentOnce] = useState(false)

  useEffect(() => {
    if (remaining <= 0) return
    const timer = setInterval(() => {
      setRemaining(prev => (prev <= 1 ? 0 : prev - 1))
    }, 1000)
    return () => clearInterval(timer)
  }, [remaining])

  const handleSend = async () => {
    const result = await onSendCode()
    if (result === false) return
    setHasSentOnce(true)
    setRemaining(cooldownSeconds)
  }

  return (
    <Button
      size={resolvedSize}
      shape={inline ? 'rounded' : 'capsule'}
      variant="secondary"
      disabled={disabled || remaining > 0}
      testId={testId}
      className="dkf-tabular"
      style={useInlineCompact ? { minHeight: '28px', padding: '0 10px', fontSize: '12px' } : undefined}
      onAsyncClick={handleSend}
    >
      {remaining > 0
        ? `${hasSentOnce ? resolvedResend : resolvedSend} (${remaining}s)`
        : hasSentOnce
          ? resolvedResend
          : resolvedSend}
    </Button>
  )
}
