import { Check, Pencil, Sparkles, X } from 'lucide-react'
import {
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  renderDesignSystemLink,
  useDesignSystemLinkRenderer,
  useDesignSystemMessages,
  useImeGuard,
} from '../control-contract.ts'

export interface TagProps {
  readonly checked?: boolean
  readonly onCheckedChange?: (next: boolean) => void
  readonly editable?: boolean
  readonly placeholder?: string
  readonly editAriaLabel?: string
  readonly onEditCommit?: (next: string) => void
  readonly duplicate?: boolean
  readonly original?: boolean
  readonly removable?: boolean
  readonly removeLabel?: string
  readonly onRemove?: () => void
  readonly href?: string
  readonly disabled?: boolean
  readonly testId?: string
  readonly children: ReactNode
}

/**
 * KIRAKIRA `Tag.vue`-inspired borderless capsule Tag:
 * - Binds O(1) delegated ripples directly on interactive `.dkf-tag__action` & `.dkf-tag__remove`
 *   targets so removable editable/checkable tags never lose ripples to nested-button suppression.
 * - Routes internal `href` links via `renderDesignSystemLink` for zero-reload SPA continuity.
 */
export function Tag({
  checked = false,
  onCheckedChange,
  editable = false,
  placeholder,
  editAriaLabel,
  onEditCommit,
  duplicate = false,
  original = false,
  removable = false,
  removeLabel,
  onRemove,
  href,
  disabled = false,
  testId,
  children,
}: TagProps) {
  const messages = useDesignSystemMessages()
  const resolvedPlaceholder = placeholder ?? messages.tagDefaultPlaceholder
  const resolvedEditAriaLabel = editAriaLabel ?? messages.editTagLabel
  const resolvedRemoveLabel = removeLabel ?? messages.removeTag
  const linkRenderer = useDesignSystemLinkRenderer()
  const inputRef = useRef<HTMLInputElement>(null)
  const ime = useImeGuard()

  const textValue = typeof children === 'string' || typeof children === 'number' ? String(children) : ''
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(textValue)

  useEffect(() => {
    if (!editing) {
      setDraft(textValue)
    }
  }, [editing, textValue])

  useEffect(() => {
    if (editing) {
      inputRef.current?.focus()
      inputRef.current?.select()
    }
  }, [editing])

  const commitEdit = () => {
    const clean = draft.trim().replace(/\s+/g, ' ')
    setEditing(false)
    if (!clean) {
      setDraft(textValue)
      return
    }
    if (clean !== textValue) {
      onEditCommit?.(clean)
    }
  }

  const cancelEdit = () => {
    setEditing(false)
    setDraft(textValue)
  }

  const handleEditKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (ime.isImeEvent(event)) return

    if (event.key === 'Enter') {
      event.preventDefault()
      event.stopPropagation()
      commitEdit()
    } else if (event.key === 'Escape') {
      event.preventDefault()
      event.stopPropagation()
      cancelEdit()
    }
  }

  if (editable && editing) {
    return (
      <span
        data-editing="true"
        data-checked={checked ? 'true' : undefined}
        data-testid={testId}
        className="dkf-tag"
      >
        <span className="dkf-tag__edit-wrap">
          <span aria-hidden="true" className="dkf-tag__edit-sizer">
            {draft || resolvedPlaceholder}
          </span>
          <input
            ref={inputRef}
            type="text"
            value={draft}
            placeholder={resolvedPlaceholder}
            aria-label={resolvedEditAriaLabel}
            data-testid={testId ? `${testId}-input` : undefined}
            className="dkf-tag__edit-input"
            onChange={e => setDraft(e.target.value)}
            onCompositionEnd={ime.onCompositionEnd}
            onKeyDown={handleEditKeyDown}
            onBlur={commitEdit}
          />
        </span>
      </span>
    )
  }

  const hasRemoveBtn = Boolean(removable && onRemove)
  const mainRipple = rippleProps({
    disabled,
    tone: checked ? 'on-accent' : 'tinted',
  })

  const mainContent = (
    <>
      {checked ? <Check size={13} strokeWidth={2.8} aria-hidden="true" /> : null}
      <span>{children}</span>
      {editable && !disabled ? (
        <Pencil size={11} aria-hidden="true" style={{ opacity: 0.58 }} />
      ) : null}
      {original ? <Sparkles size={11} aria-hidden="true" style={{ opacity: 0.85 }} /> : null}
    </>
  )

  const removeButton = hasRemoveBtn ? (
    <button
      {...rippleProps({ disabled, centered: true, tone: checked ? 'on-accent' : 'neutral' })}
      type="button"
      aria-label={resolvedRemoveLabel}
      disabled={disabled}
      data-testid={testId ? `${testId}-remove` : undefined}
      className="dkf-tag__remove"
      onClick={e => {
        e.stopPropagation()
        if (!disabled) onRemove?.()
      }}
    >
      <X size={11} strokeWidth={2.6} />
    </button>
  ) : null

  if (href) {
    const disabledLinkStyle = disabled ? { opacity: 0.48, cursor: 'not-allowed' } : undefined
    if (hasRemoveBtn) {
      return (
        <span
          data-interactive="true"
          data-checked={checked ? 'true' : undefined}
          data-duplicate={duplicate ? 'true' : undefined}
          data-disabled={disabled ? 'true' : undefined}
          data-testid={testId}
          className="dkf-tag"
          style={disabledLinkStyle}
        >
          {renderDesignSystemLink(linkRenderer, {
            ...mainRipple,
            href,
            'aria-disabled': disabled || undefined,
            tabIndex: disabled ? -1 : undefined,
            onClick: disabled ? e => e.preventDefault() : undefined,
            'data-testid': testId ? `${testId}-action` : undefined,
            className: 'dkf-tag__action',
            children: mainContent,
          })}
          {removeButton}
        </span>
      )
    }
    return renderDesignSystemLink(linkRenderer, {
      ...mainRipple,
      href,
      'aria-disabled': disabled || undefined,
      tabIndex: disabled ? -1 : undefined,
      style: disabledLinkStyle,
      onClick: disabled ? e => e.preventDefault() : undefined,
      'data-interactive': 'true',
      'data-checked': checked ? 'true' : undefined,
      'data-duplicate': duplicate ? 'true' : undefined,
      'data-testid': testId,
      className: 'dkf-tag',
      children: mainContent,
    })
  }

  if (editable && onEditCommit) {
    const startEditing = () => {
      if (!disabled) {
        setDraft(textValue)
        setEditing(true)
      }
    }
    if (hasRemoveBtn) {
      return (
        <span
          data-interactive="true"
          data-editable="true"
          data-checked={checked ? 'true' : undefined}
          data-duplicate={duplicate ? 'true' : undefined}
          data-testid={testId}
          className="dkf-tag"
          style={disabled ? { opacity: 0.48, cursor: 'not-allowed' } : undefined}
        >
          <button
            {...mainRipple}
            type="button"
            disabled={disabled}
            data-testid={testId ? `${testId}-action` : undefined}
            className="dkf-tag__action"
            onClick={startEditing}
          >
            {mainContent}
          </button>
          {removeButton}
        </span>
      )
    }
    return (
      <button
        {...mainRipple}
        type="button"
        disabled={disabled}
        data-interactive="true"
        data-editable="true"
        data-checked={checked ? 'true' : undefined}
        data-duplicate={duplicate ? 'true' : undefined}
        data-testid={testId}
        className="dkf-tag"
        style={disabled ? { opacity: 0.48, cursor: 'not-allowed' } : undefined}
        onClick={startEditing}
      >
        {mainContent}
      </button>
    )
  }

  if (onCheckedChange) {
    const toggleCheck = () => {
      if (!disabled) onCheckedChange(!checked)
    }
    if (hasRemoveBtn) {
      return (
        <span
          data-interactive="true"
          data-checked={checked ? 'true' : 'false'}
          data-duplicate={duplicate ? 'true' : undefined}
          data-testid={testId}
          className="dkf-tag"
          style={disabled ? { opacity: 0.48, cursor: 'not-allowed' } : undefined}
        >
          <button
            {...mainRipple}
            type="button"
            disabled={disabled}
            aria-pressed={checked}
            data-testid={testId ? `${testId}-action` : undefined}
            className="dkf-tag__action"
            onClick={toggleCheck}
          >
            {mainContent}
          </button>
          {removeButton}
        </span>
      )
    }
    return (
      <button
        {...mainRipple}
        type="button"
        disabled={disabled}
        aria-pressed={checked}
        data-interactive="true"
        data-checked={checked ? 'true' : 'false'}
        data-duplicate={duplicate ? 'true' : undefined}
        data-testid={testId}
        className="dkf-tag"
        style={disabled ? { opacity: 0.48, cursor: 'not-allowed' } : undefined}
        onClick={toggleCheck}
      >
        {mainContent}
      </button>
    )
  }

  return (
    <span
      data-checked={checked ? 'true' : undefined}
      data-duplicate={duplicate ? 'true' : undefined}
      data-testid={testId}
      className="dkf-tag"
      style={disabled ? { opacity: 0.48 } : undefined}
    >
      {mainContent}
      {removeButton}
    </span>
  )
}
