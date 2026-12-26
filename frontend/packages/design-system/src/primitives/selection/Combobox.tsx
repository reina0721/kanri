import { Combobox as BaseCombobox } from '@base-ui/react/combobox'
import { Check, ChevronDown, Loader2, Search, X } from 'lucide-react'
import { useMemo, useRef, useState, type ReactNode } from 'react'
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
import { InputShell } from '../forms/InputShell.tsx'
import { ScrollArea } from '../navigation/ScrollArea.tsx'

export interface ComboboxOption<T extends string = string> {
  readonly value: T
  readonly label: string
  readonly subtitle?: string
  readonly leading?: ReactNode
  readonly keywords?: readonly string[]
  readonly disabled?: boolean
}

export interface ComboboxOptionGroup<T extends string = string> {
  readonly id?: string
  readonly label: string
  readonly items: readonly ComboboxOption<T>[]
}

interface ComboboxBaseProps<T extends string = string> {
  readonly id?: string
  readonly items?: readonly ComboboxOption<T>[]
  readonly groups?: readonly ComboboxOptionGroup<T>[]
  readonly placeholder?: string
  readonly emptyText?: string
  readonly clearLabel?: string
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly loading?: boolean
  readonly disabled?: boolean
  readonly required?: boolean
  readonly inputValue?: string
  readonly onInputValueChange?: (query: string) => void
  readonly ariaLabel?: string
  readonly testId?: string
}

export interface SingleComboboxProps<T extends string = string> extends ComboboxBaseProps<T> {
  readonly multiple?: false
  readonly value: T | null
  readonly onValueChange: (next: T | null) => void
}

export interface MultiComboboxProps<T extends string = string> extends ComboboxBaseProps<T> {
  readonly multiple: true
  readonly value: readonly T[]
  readonly onValueChange: (next: T[]) => void
}

export type ComboboxProps<T extends string = string> =
  | SingleComboboxProps<T>
  | MultiComboboxProps<T>

function matchesOption<T extends string>(item: ComboboxOption<T>, rawQuery: string): boolean {
  const q = rawQuery.trim().toLowerCase()
  if (!q) return true
  if (item.label.toLowerCase().includes(q)) return true
  if (item.value.toLowerCase().includes(q)) return true
  if (item.subtitle?.toLowerCase().includes(q)) return true
  return item.keywords?.some(k => k.toLowerCase().includes(q)) ?? false
}

/**
 * Headless-accessible borderless Combobox powered by `@base-ui/react/combobox`:
 * - Unified `InputShell` surface, damped validation headshake, standard `xs` SoftIconButton clear/chevron
 *   triggers, O(1) delegated ripples on every option & chip remove button, and Flex-aware `ScrollArea`.
 */
export function Combobox<T extends string = string>(props: ComboboxProps<T>) {
  const {
    id: propId,
    items,
    groups,
    placeholder,
    emptyText,
    clearLabel,
    size = 'md',
    invalid: propInvalid,
    shakeTrigger = 0,
    loading = false,
    disabled: propDisabled,
    required: propRequired,
    inputValue,
    onInputValueChange,
    ariaLabel,
    testId = 'combobox',
  } = props

  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.comboboxLabel
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)
  const ime = useImeGuard()
  const anchorRef = useRef<HTMLDivElement>(null)
  const [popupOpen, setPopupOpen] = useState(false)

  const flatOptions = useMemo<readonly ComboboxOption<T>[]>(() => {
    if (groups && groups.length > 0) {
      return groups.flatMap(g => g.items)
    }
    return items ?? []
  }, [groups, items])

  const optionByValue = useMemo(() => {
    const map = new Map<T, ComboboxOption<T>>()
    for (const opt of flatOptions) {
      map.set(opt.value, opt)
    }
    return map
  }, [flatOptions])

  const baseItems = useMemo(() => {
    if (groups && groups.length > 0) {
      return groups.map(g => ({
        value: g.label,
        items: g.items.map(i => i.value),
      }))
    }
    return flatOptions.map(i => i.value)
  }, [flatOptions, groups])

  const filterFn = (itemValue: T, query: string) => {
    const opt = optionByValue.get(itemValue)
    return opt ? matchesOption(opt, query) : String(itemValue).toLowerCase().includes(query.toLowerCase())
  }

  const itemToStringLabel = (itemValue: T) => optionByValue.get(itemValue)?.label ?? String(itemValue)

  const { value: frozenPopup, clearRetained: clearFrozenPopup } = useRetainedOverlayValue(popupOpen, {
    baseItems,
    groups,
    loading,
    emptyText,
    optionByValue,
  })

  const renderFrozenOptionNode = (val: T) => {
    const item = frozenPopup.optionByValue.get(val)
    if (!item) return null
    return (
      <BaseCombobox.Item
        {...rippleProps({ disabled: item.disabled, tone: 'tinted' })}
        key={item.value}
        value={item.value}
        disabled={item.disabled}
        data-testid={`${testId}-option-${item.value}`}
        className="dkf-option-item"
      >
        <span className="dkf-option-item__lead" style={{ gap: '9px', flex: 1 }}>
          {item.leading ? <span style={{ flexShrink: 0, display: 'inline-flex' }}>{item.leading}</span> : null}
          <span style={{ display: 'flex', flexDirection: 'column', minWidth: 0 }}>
            <span className="dkf-option-item__label">{item.label}</span>
            {item.subtitle ? (
              <span className="dkf-option-item__subtitle">{item.subtitle}</span>
            ) : null}
          </span>
        </span>
        <BaseCombobox.ItemIndicator style={{ display: 'inline-flex', color: 'var(--dkf-accent-text)', flexShrink: 0 }}>
          <Check size={14} strokeWidth={2.6} />
        </BaseCombobox.ItemIndicator>
      </BaseCombobox.Item>
    )
  }

  const popupContent = (
    <BaseCombobox.Portal>
      <BaseCombobox.Positioner
        anchor={anchorRef}
        side="bottom"
        align="start"
        sideOffset={6}
        collisionPadding={16}
        style={{ zIndex: 'var(--dkf-z-popover)' }}
      >
        <BaseCombobox.Popup
          data-testid={`${testId}-popup`}
          className="dkf-acrylic dkf-acrylic--radius-md dkf-select-popup"
        >
          <ScrollArea maxHeight={256}>
            {frozenPopup.loading ? (
              <div className="dkf-combobox__empty" data-testid={`${testId}-loading`}>
                <Loader2 size={15} style={{ animation: 'dkf-spin 0.75s linear infinite', display: 'inline-block', marginInlineEnd: '6px', verticalAlign: '-2px' }} />
                <span>{messages.loading}</span>
              </div>
            ) : (
              <BaseCombobox.Empty className="dkf-combobox__empty">
                {frozenPopup.emptyText ?? messages.noMatches}
              </BaseCombobox.Empty>
            )}
            <BaseCombobox.List>
              {frozenPopup.groups && frozenPopup.groups.length > 0
                ? (group: { value: string; items: readonly T[] }) => (
                    <BaseCombobox.Group key={group.value} items={group.items}>
                      <BaseCombobox.GroupLabel className="dkf-option-group-label">
                        {group.value}
                      </BaseCombobox.GroupLabel>
                      <BaseCombobox.Collection>
                        {(val: T) => renderFrozenOptionNode(val)}
                      </BaseCombobox.Collection>
                    </BaseCombobox.Group>
                  )
                : (val: T) => renderFrozenOptionNode(val)}
            </BaseCombobox.List>
          </ScrollArea>
          <BaseCombobox.Status className="dkf-sr-only" />
        </BaseCombobox.Popup>
      </BaseCombobox.Positioner>
    </BaseCombobox.Portal>
  )

  if (props.multiple) {
    return (
      <BaseCombobox.Root
        multiple
        items={frozenPopup.baseItems as any}
        value={[...props.value]}
        disabled={fieldCtrl.disabled}
        required={fieldCtrl.required || undefined}
        autoHighlight
        filter={onInputValueChange ? null : (filterFn as any)}
        inputValue={inputValue}
        onInputValueChange={onInputValueChange ? next => onInputValueChange(next) : undefined}
        onOpenChange={next => setPopupOpen(next)}
        onOpenChangeComplete={next => {
          if (!next) clearFrozenPopup()
        }}
        itemToStringLabel={itemToStringLabel}
        onValueChange={next => props.onValueChange(next as T[])}
      >
        <InputShell
          ref={anchorRef}
          baseClass="dkf-combobox"
          size={size}
          invalid={fieldCtrl.invalid}
          disabled={fieldCtrl.disabled}
          shakeParity={shakeParity}
          testId={testId}
          className="dkf-combobox--multiple"
        >
          <Search size={15} style={{ color: 'var(--dkf-icon-color)', flexShrink: 0 }} />
          <BaseCombobox.Chips className="dkf-combobox__chips">
            {props.value.map(val => {
              const opt = optionByValue.get(val)
              return (
                <BaseCombobox.Chip
                  key={val}
                  data-testid={`${testId}-chip-${val}`}
                  className="dkf-tag"
                >
                  <span>{opt?.label ?? val}</span>
                  <BaseCombobox.ChipRemove
                    {...rippleProps({ centered: true, tone: 'neutral', disabled: fieldCtrl.disabled })}
                    aria-label={`${messages.removeTag} ${opt?.label ?? val}`}
                    className="dkf-tag__remove"
                  >
                    <X size={11} strokeWidth={2.6} />
                  </BaseCombobox.ChipRemove>
                </BaseCombobox.Chip>
              )
            })}
            <BaseCombobox.Input
              ref={el => fieldCtrl.bindFocusTarget(el)}
              id={fieldCtrl.id}
              aria-label={resolvedAriaLabel}
              aria-invalid={fieldCtrl.invalid || undefined}
              aria-required={fieldCtrl.required || undefined}
              aria-describedby={fieldCtrl.ariaDescribedBy}
              placeholder={props.value.length === 0 ? (placeholder ?? messages.searchPlaceholder) : ''}
              data-testid={`${testId}-input`}
              className="dkf-combobox__chip-input"
              onCompositionEnd={ime.onCompositionEnd}
              onKeyDown={e => {
                if (ime.isImeEvent(e) && (e.key === 'Enter' || e.key === 'Escape')) {
                  e.stopPropagation()
                }
              }}
            />
          </BaseCombobox.Chips>
          <BaseCombobox.Trigger
            render={
              <SoftIconButton size="xs" label={resolvedAriaLabel} tabIndex={-1}>
                <ChevronDown size={15} />
              </SoftIconButton>
            }
          />
        </InputShell>
        {popupContent}
      </BaseCombobox.Root>
    )
  }

  return (
    <BaseCombobox.Root
      items={frozenPopup.baseItems as any}
      value={props.value}
      disabled={fieldCtrl.disabled}
      required={fieldCtrl.required || undefined}
      autoHighlight
      filter={onInputValueChange ? null : (filterFn as any)}
      inputValue={inputValue}
      onInputValueChange={onInputValueChange ? next => onInputValueChange(next) : undefined}
      onOpenChange={next => setPopupOpen(next)}
      onOpenChangeComplete={next => {
        if (!next) clearFrozenPopup()
      }}
      itemToStringLabel={itemToStringLabel}
      onValueChange={next => props.onValueChange((next as T | null) ?? null)}
    >
      <InputShell
        ref={anchorRef}
        baseClass="dkf-combobox"
        size={size}
        invalid={fieldCtrl.invalid}
        disabled={fieldCtrl.disabled}
        shakeParity={shakeParity}
        testId={testId}
      >
        <Search size={15} style={{ color: 'var(--dkf-icon-color)', flexShrink: 0 }} />
        <BaseCombobox.Input
          ref={el => fieldCtrl.bindFocusTarget(el)}
          id={fieldCtrl.id}
          aria-label={resolvedAriaLabel}
          aria-invalid={fieldCtrl.invalid || undefined}
          aria-required={fieldCtrl.required || undefined}
          aria-describedby={fieldCtrl.ariaDescribedBy}
          placeholder={placeholder ?? messages.searchPlaceholder}
          data-testid={`${testId}-input`}
          className="dkf-field__input"
          onCompositionEnd={ime.onCompositionEnd}
          onKeyDown={e => {
            if (ime.isImeEvent(e) && (e.key === 'Enter' || e.key === 'Escape')) {
              e.stopPropagation()
            }
          }}
        />
        {loading ? (
          <Loader2
            size={14}
            aria-hidden="true"
            style={{ color: 'var(--dkf-accent-text)', animation: 'dkf-spin 0.75s linear infinite', flexShrink: 0 }}
          />
        ) : null}
        {props.value !== null && !fieldCtrl.disabled ? (
          <BaseCombobox.Clear
            render={
              <SoftIconButton
                size="xs"
                label={clearLabel ?? messages.clear}
                testId={`${testId}-clear`}
              >
                <X size={13} />
              </SoftIconButton>
            }
          />
        ) : null}
        <BaseCombobox.Trigger
          render={
            <SoftIconButton
              size="xs"
              label={resolvedAriaLabel}
              tabIndex={-1}
              className="dkf-select-trigger__chevron"
            >
              <ChevronDown size={15} />
            </SoftIconButton>
          }
        />
      </InputShell>
      {popupContent}
    </BaseCombobox.Root>
  )
}
