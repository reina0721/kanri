import { Autocomplete as BaseAutocomplete } from '@base-ui/react/autocomplete'
import { Loader2, Search, X } from 'lucide-react'
import { useMemo, useRef, useState, type KeyboardEvent, type ReactNode, type Ref } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  useFieldControl,
  useImeGuard,
  useRetainedOverlayValue,
  useValidationShake,
  type ControlSize,
} from '../control-contract.ts'
import { Kbd } from '../display/Kbd.tsx'
import { InputClearButton, InputShell } from '../forms/InputShell.tsx'
import { ScrollArea } from '../navigation/ScrollArea.tsx'

export interface AutocompleteSuggestion {
  readonly id: string
  readonly value: string
  readonly label?: string
  readonly subtitle?: string
  readonly leading?: ReactNode
  readonly trailing?: ReactNode
  readonly onRemove?: () => void
  readonly removeLabel?: string
}

export interface AutocompleteSuggestionGroup {
  readonly id: string
  readonly label: string
  readonly action?: ReactNode
  readonly items: readonly AutocompleteSuggestion[]
}

export interface AutocompleteProps {
  readonly inputRef?: Ref<HTMLInputElement>
  readonly id?: string
  readonly value: string
  readonly onValueChange: (next: string) => void
  readonly onSubmit?: (query: string) => void
  readonly onSelectSuggestion?: (item: AutocompleteSuggestion) => void
  readonly suggestions?: readonly AutocompleteSuggestion[]
  readonly groups?: readonly AutocompleteSuggestionGroup[]
  readonly placeholder?: string
  readonly emptyText?: string
  readonly clearLabel?: string
  readonly shortcutHint?: string
  readonly leadingIcon?: ReactNode
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly loading?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaLabel?: string
  readonly testId?: string
}

function assignRef<T>(ref: Ref<T> | undefined, value: T | null): void {
  if (!ref) return
  if (typeof ref === 'function') ref(value)
  else (ref as { current: T | null }).current = value
}

/**
 * Free-text search & command Autocomplete powered by `@base-ui/react/autocomplete`:
 * - Unified `InputShell` surface, O(1) delegated ripples on every suggestion, standard `xs` SoftIconButton
 *   clear/remove controls, grouped instant suggestions, `<Kbd>` shortcut hint, and CJK IME safety.
 */
export function Autocomplete({
  inputRef: externalInputRef,
  id: propId,
  value,
  onValueChange,
  onSubmit,
  onSelectSuggestion,
  suggestions,
  groups,
  placeholder,
  emptyText,
  clearLabel,
  shortcutHint,
  leadingIcon,
  size = 'md',
  invalid: propInvalid,
  shakeTrigger = 0,
  loading = false,
  disabled: propDisabled,
  required: propRequired,
  ariaLabel,
  testId = 'autocomplete',
}: AutocompleteProps) {
  const messages = useDesignSystemMessages()
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)
  const anchorRef = useRef<HTMLDivElement>(null)
  const localInputRef = useRef<HTMLInputElement | null>(null)
  const ime = useImeGuard()
  const [popupOpen, setPopupOpen] = useState(false)

  const flatSuggestions = useMemo<readonly AutocompleteSuggestion[]>(() => {
    if (groups && groups.length > 0) {
      return groups.flatMap(g => g.items)
    }
    return suggestions ?? []
  }, [groups, suggestions])

  const groupHeaderActions = useMemo(() => {
    const map = new Map<string, ReactNode>()
    for (const g of groups ?? []) {
      if (g.action) map.set(g.label, g.action)
    }
    return map
  }, [groups])

  const baseItems = useMemo(() => {
    if (groups && groups.length > 0) {
      return groups
        .filter(g => g.items.length > 0)
        .map(g => ({
          value: g.label,
          items: g.items,
        }))
    }
    return flatSuggestions
  }, [flatSuggestions, groups])

  const { value: frozenPopup, clearRetained: clearFrozenPopup } = useRetainedOverlayValue(popupOpen, {
    baseItems,
    groups,
    loading,
    emptyText,
    groupHeaderActions,
  })

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter' && onSubmit) {
      if (ime.isImeEvent(event)) {
        return
      }
      if (!event.defaultPrevented) {
        onSubmit(value.trim())
      }
    }
  }

  const renderItem = (item: AutocompleteSuggestion) => (
    <BaseAutocomplete.Item
      {...rippleProps({ tone: 'tinted' })}
      key={item.id}
      value={item}
      data-testid={`${testId}-item-${item.id}`}
      className="dkf-option-item"
    >
      <span className="dkf-option-item__lead" style={{ gap: '9px', flex: 1 }}>
        {item.leading ? <span style={{ flexShrink: 0, display: 'inline-flex', color: 'var(--dkf-icon-color)' }}>{item.leading}</span> : null}
        <span style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
          <span className="dkf-option-item__label">{item.label ?? item.value}</span>
          {item.subtitle ? <span className="dkf-option-item__subtitle">{item.subtitle}</span> : null}
        </span>
      </span>
      {item.trailing ? <span style={{ flexShrink: 0 }}>{item.trailing}</span> : null}
      {item.onRemove ? (
        <SoftIconButton
          size="xs"
          label={item.removeLabel ?? messages.clear}
          testId={`${testId}-item-${item.id}-remove`}
          onMouseDown={e => {
            e.preventDefault()
            e.stopPropagation()
          }}
          onClick={e => {
            e.preventDefault()
            e.stopPropagation()
            item.onRemove?.()
          }}
        >
          <X size={12} />
        </SoftIconButton>
      ) : null}
    </BaseAutocomplete.Item>
  )

  return (
    <BaseAutocomplete.Root
      items={frozenPopup.baseItems as any}
      value={value}
      disabled={fieldCtrl.disabled}
      required={fieldCtrl.required || undefined}
      openOnInputClick
      itemToStringValue={(item: AutocompleteSuggestion) => item.value}
      filter={(item: AutocompleteSuggestion, query: string) => {
        const q = query.trim().toLowerCase()
        if (!q) return true
        return (
          item.value.toLowerCase().includes(q) ||
          (item.label?.toLowerCase().includes(q) ?? false) ||
          (item.subtitle?.toLowerCase().includes(q) ?? false)
        )
      }}
      onOpenChange={next => setPopupOpen(next)}
      onOpenChangeComplete={next => {
        if (!next) clearFrozenPopup()
      }}
      onValueChange={(next, eventDetails) => {
        onValueChange(next)
        if (eventDetails?.reason === 'item-press') {
          const matched = flatSuggestions.find(s => s.value === next)
          if (matched) {
            onSelectSuggestion?.(matched)
          }
          onSubmit?.(next)
        }
      }}
    >
      <InputShell
        ref={anchorRef}
        size={size}
        invalid={fieldCtrl.invalid}
        disabled={fieldCtrl.disabled}
        shakeParity={shakeParity}
      >
        <span className="dkf-field__icon" aria-hidden="true">
          {leadingIcon ?? <Search size={15} />}
        </span>
        <BaseAutocomplete.Input
          ref={node => {
            localInputRef.current = node
            fieldCtrl.bindFocusTarget(node)
            assignRef(externalInputRef, node)
          }}
          id={fieldCtrl.id}
          required={fieldCtrl.required || undefined}
          aria-label={ariaLabel ?? placeholder ?? messages.searchPlaceholder}
          aria-invalid={fieldCtrl.invalid || undefined}
          aria-required={fieldCtrl.required || undefined}
          aria-describedby={fieldCtrl.ariaDescribedBy}
          placeholder={placeholder ?? messages.searchPlaceholder}
          data-testid={testId}
          className="dkf-field__input"
          onCompositionEnd={ime.onCompositionEnd}
          onKeyDown={handleKeyDown}
        />
        {loading ? (
          <Loader2
            size={14}
            aria-hidden="true"
            style={{ color: 'var(--dkf-accent-text)', animation: 'dkf-spin 0.75s linear infinite', flexShrink: 0 }}
          />
        ) : null}
        {value.length > 0 && !fieldCtrl.disabled ? (
          <InputClearButton
            label={clearLabel ?? messages.clear}
            onClick={() => {
              onValueChange('')
              localInputRef.current?.focus()
            }}
          />
        ) : shortcutHint ? (
          <Kbd>{shortcutHint}</Kbd>
        ) : null}
      </InputShell>

      <BaseAutocomplete.Portal>
        <BaseAutocomplete.Positioner
          anchor={anchorRef}
          side="bottom"
          align="start"
          sideOffset={6}
          collisionPadding={16}
          style={{ zIndex: 'var(--dkf-z-popover)' }}
        >
          <BaseAutocomplete.Popup
            data-testid={`${testId}-popup`}
            className="dkf-acrylic dkf-acrylic--radius-md dkf-select-popup"
          >
            <ScrollArea maxHeight={280}>
              {frozenPopup.loading ? (
                <div className="dkf-combobox__empty" data-testid={`${testId}-loading`}>
                  <Loader2
                    size={15}
                    style={{
                      animation: 'dkf-spin 0.75s linear infinite',
                      display: 'inline-block',
                      marginInlineEnd: '6px',
                      verticalAlign: '-2px',
                    }}
                  />
                  <span>{messages.loading}</span>
                </div>
              ) : (
                <BaseAutocomplete.Empty className="dkf-combobox__empty">
                  {frozenPopup.emptyText ?? messages.noMatches}
                </BaseAutocomplete.Empty>
              )}
              <BaseAutocomplete.List>
                {frozenPopup.groups && frozenPopup.groups.some(g => g.items.length > 0)
                  ? (group: { value: string; items: readonly AutocompleteSuggestion[] }) => (
                      <BaseAutocomplete.Group key={group.value} items={group.items}>
                        <div className="dkf-option-group-header">
                          <BaseAutocomplete.GroupLabel className="dkf-option-group-label">
                            {group.value}
                          </BaseAutocomplete.GroupLabel>
                          {frozenPopup.groupHeaderActions.get(group.value)}
                        </div>
                        <BaseAutocomplete.Collection>
                          {(item: AutocompleteSuggestion) => renderItem(item)}
                        </BaseAutocomplete.Collection>
                      </BaseAutocomplete.Group>
                    )
                  : (item: AutocompleteSuggestion) => renderItem(item)}
              </BaseAutocomplete.List>
            </ScrollArea>
            <BaseAutocomplete.Status className="dkf-sr-only" />
          </BaseAutocomplete.Popup>
        </BaseAutocomplete.Positioner>
      </BaseAutocomplete.Portal>
    </BaseAutocomplete.Root>
  )
}
