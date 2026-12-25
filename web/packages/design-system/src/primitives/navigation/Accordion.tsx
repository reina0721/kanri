import { Accordion as BaseAccordion } from '@base-ui/react/accordion'
import { Collapsible as BaseCollapsible } from '@base-ui/react/collapsible'
import { ChevronDown } from 'lucide-react'
import type { ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'

export interface AccordionEntry {
  readonly id: string
  readonly title: ReactNode
  readonly content: ReactNode
  readonly disabled?: boolean
}

export interface AccordionProps {
  readonly items: readonly AccordionEntry[]
  readonly value?: readonly string[]
  readonly defaultValue?: readonly string[]
  readonly onValueChange?: (next: string[]) => void
  readonly multiple?: boolean
  readonly variant?: 'unified' | 'separated'
  readonly chevronPlacement?: 'start' | 'end'
  readonly disabled?: boolean
  readonly testId?: string
}

/**
 * Borderless KIRAKIRA Accordion (`border: 0` across every item and header, zero 1px divider lines),
 * powered by O(1) document-delegated header water ripples.
 */
export function Accordion({
  items,
  value,
  defaultValue,
  onValueChange,
  multiple = false,
  variant = 'unified',
  chevronPlacement = 'start',
  disabled = false,
  testId,
}: AccordionProps) {
  return (
    <BaseAccordion.Root
      value={value ? [...value] : undefined}
      defaultValue={defaultValue ? [...defaultValue] : undefined}
      onValueChange={onValueChange ? next => onValueChange(next as string[]) : undefined}
      multiple={multiple}
      disabled={disabled}
      data-testid={testId}
      className={[
        'dkf-accordion',
        variant === 'unified' ? 'dkf-accordion--unified' : 'dkf-accordion--separated',
      ].join(' ')}
    >
      {items.map(item => (
        <BaseAccordion.Item
          key={item.id}
          value={item.id}
          disabled={item.disabled}
          className="dkf-accordion__item"
        >
          <BaseAccordion.Header className="dkf-accordion__header">
            <BaseAccordion.Trigger
              {...rippleProps({ disabled: disabled || item.disabled, tone: 'tinted' })}
              data-testid={testId ? `${testId}-trigger-${item.id}` : undefined}
              data-chevron={chevronPlacement}
              className="dkf-accordion__trigger"
            >
              {chevronPlacement === 'start' ? (
                <span aria-hidden="true" className="dkf-accordion__chevron">
                  <ChevronDown size={15} />
                </span>
              ) : null}
              <span style={{ flex: 1 }}>{item.title}</span>
              {chevronPlacement === 'end' ? (
                <span aria-hidden="true" className="dkf-accordion__chevron">
                  <ChevronDown size={16} />
                </span>
              ) : null}
            </BaseAccordion.Trigger>
          </BaseAccordion.Header>
          <BaseAccordion.Panel className="dkf-accordion__panel">
            <div className="dkf-accordion__content">{item.content}</div>
          </BaseAccordion.Panel>
        </BaseAccordion.Item>
      ))}
    </BaseAccordion.Root>
  )
}

export interface CollapsibleProps {
  readonly open?: boolean
  readonly defaultOpen?: boolean
  readonly onOpenChange?: (open: boolean) => void
  readonly title: ReactNode
  readonly disabled?: boolean
  readonly testId?: string
  readonly children: ReactNode
}

export function Collapsible({
  open,
  defaultOpen,
  onOpenChange,
  title,
  disabled = false,
  testId,
  children,
}: CollapsibleProps) {
  return (
    <BaseCollapsible.Root
      open={open}
      defaultOpen={defaultOpen}
      onOpenChange={onOpenChange ? next => onOpenChange(next) : undefined}
      disabled={disabled}
      data-testid={testId}
      className="dkf-accordion__item dkf-accordion__item--standalone"
    >
      <BaseCollapsible.Trigger
        {...rippleProps({ disabled, tone: 'tinted' })}
        className="dkf-accordion__trigger"
      >
        <span aria-hidden="true" className="dkf-accordion__chevron">
          <ChevronDown size={15} />
        </span>
        <span style={{ flex: 1 }}>{title}</span>
      </BaseCollapsible.Trigger>
      <BaseCollapsible.Panel className="dkf-accordion__panel">
        <div className="dkf-accordion__content">{children}</div>
      </BaseCollapsible.Panel>
    </BaseCollapsible.Root>
  )
}
