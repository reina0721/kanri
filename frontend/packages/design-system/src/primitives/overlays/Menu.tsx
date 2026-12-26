import { ContextMenu as BaseContextMenu } from '@base-ui/react/context-menu'
import { Menu as BaseMenu } from '@base-ui/react/menu'
import { Check, ChevronRight } from 'lucide-react'
import type { ReactElement, ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { Kbd } from '../display/Kbd.tsx'

export interface MenuRadioOption<T extends string = string> {
  readonly value: T
  readonly label: ReactNode
  readonly icon?: ReactNode
  readonly disabled?: boolean
}

export type MenuEntry =
  | {
      readonly type?: 'action'
      readonly id: string
      readonly label: ReactNode
      readonly icon?: ReactNode
      readonly shortcut?: string
      readonly danger?: boolean
      readonly disabled?: boolean
      readonly onSelect?: () => void
    }
  | {
      readonly type: 'checkbox'
      readonly id: string
      readonly label: ReactNode
      readonly icon?: ReactNode
      readonly checked: boolean
      readonly onCheckedChange: (checked: boolean) => void
      readonly disabled?: boolean
    }
  | {
      readonly type: 'radio-group'
      readonly id: string
      readonly label?: ReactNode
      readonly value: string
      readonly onValueChange: (next: string) => void
      readonly options: readonly MenuRadioOption[]
    }
  | {
      readonly type: 'group'
      readonly id: string
      readonly label: ReactNode
      readonly items: readonly MenuEntry[]
    }
  | {
      readonly type: 'separator'
      readonly id: string
    }
  | {
      readonly type: 'submenu'
      readonly id: string
      readonly label: ReactNode
      readonly icon?: ReactNode
      readonly items: readonly MenuEntry[]
    }

function renderMenuEntries(
  entries: readonly MenuEntry[],
  testIdPrefix?: string,
  cursor: { count: number } = { count: 0 },
  instant = false,
): ReactNode {
  return entries.map(entry => {
    if (entry.type === 'separator') {
      return <BaseMenu.Separator key={entry.id} className="dkf-menu-sep" />
    }
    if (entry.type === 'group') {
      return (
        <BaseMenu.Group key={entry.id}>
          <BaseMenu.GroupLabel className="dkf-option-group-label">
            {entry.label}
          </BaseMenu.GroupLabel>
          {renderMenuEntries(entry.items, testIdPrefix, cursor, instant)}
        </BaseMenu.Group>
      )
    }
    if (entry.type === 'radio-group') {
      return (
        <BaseMenu.Group key={entry.id}>
          {entry.label ? (
            <BaseMenu.GroupLabel className="dkf-option-group-label">
              {entry.label}
            </BaseMenu.GroupLabel>
          ) : null}
          <BaseMenu.RadioGroup
            value={entry.value}
            onValueChange={next => entry.onValueChange(String(next))}
          >
            {entry.options.map(opt => {
              const idx = cursor.count++
              return (
                <BaseMenu.RadioItem
                  {...rippleProps({ disabled: opt.disabled, tone: 'tinted' })}
                  key={opt.value}
                  value={opt.value}
                  disabled={opt.disabled}
                  closeOnClick
                  data-testid={testIdPrefix ? `${testIdPrefix}-${opt.value}` : undefined}
                  className="dkf-menu-item"
                  style={{ ['--dkf-menu-idx' as string]: Math.min(idx, 7) }}
                >
                  <span className="dkf-menu-item__lead">
                    {opt.icon}
                    <span>{opt.label}</span>
                  </span>
                  <BaseMenu.RadioItemIndicator style={{ display: 'inline-flex', color: 'var(--dkf-accent-text)' }}>
                    <Check size={14} strokeWidth={2.6} />
                  </BaseMenu.RadioItemIndicator>
                </BaseMenu.RadioItem>
              )
            })}
          </BaseMenu.RadioGroup>
        </BaseMenu.Group>
      )
    }
    if (entry.type === 'checkbox') {
      const idx = cursor.count++
      return (
        <BaseMenu.CheckboxItem
          {...rippleProps({ disabled: entry.disabled, tone: 'tinted' })}
          key={entry.id}
          checked={entry.checked}
          onCheckedChange={next => entry.onCheckedChange(next)}
          disabled={entry.disabled}
          data-testid={testIdPrefix ? `${testIdPrefix}-${entry.id}` : undefined}
          className="dkf-menu-item"
          style={{ ['--dkf-menu-idx' as string]: Math.min(idx, 7) }}
        >
          <span className="dkf-menu-item__lead">
            {entry.icon}
            <span>{entry.label}</span>
          </span>
          <BaseMenu.CheckboxItemIndicator style={{ display: 'inline-flex', color: 'var(--dkf-accent-text)' }}>
            <Check size={14} strokeWidth={2.6} />
          </BaseMenu.CheckboxItemIndicator>
        </BaseMenu.CheckboxItem>
      )
    }
    if (entry.type === 'submenu') {
      const idx = cursor.count++
      return (
        <BaseMenu.SubmenuRoot key={entry.id}>
          <BaseMenu.SubmenuTrigger
            {...rippleProps({ tone: 'tinted' })}
            data-testid={testIdPrefix ? `${testIdPrefix}-${entry.id}` : undefined}
            className="dkf-menu-item"
            style={{ ['--dkf-menu-idx' as string]: Math.min(idx, 7) }}
          >
            <span className="dkf-menu-item__lead">
              {entry.icon}
              <span>{entry.label}</span>
            </span>
            <ChevronRight size={14} style={{ color: 'var(--dkf-text-3)' }} />
          </BaseMenu.SubmenuTrigger>
          <BaseMenu.Portal>
            <BaseMenu.Positioner sideOffset={6} collisionPadding={16} style={{ zIndex: 'var(--dkf-z-popover)' }}>
              <BaseMenu.Popup
                data-testid={testIdPrefix ? `${testIdPrefix}-${entry.id}-popup` : undefined}
                data-instant={instant ? 'true' : undefined}
                className="dkf-acrylic dkf-acrylic--radius-md dkf-menu-popup"
              >
                {renderMenuEntries(entry.items, testIdPrefix, { count: 0 }, instant)}
              </BaseMenu.Popup>
            </BaseMenu.Positioner>
          </BaseMenu.Portal>
        </BaseMenu.SubmenuRoot>
      )
    }

    const idx = cursor.count++
    return (
      <BaseMenu.Item
        {...rippleProps({ disabled: entry.disabled, tone: entry.danger ? 'danger' : 'tinted' })}
        key={entry.id}
        disabled={entry.disabled}
        onClick={entry.onSelect}
        data-testid={testIdPrefix ? `${testIdPrefix}-${entry.id}` : undefined}
        className={['dkf-menu-item', entry.danger ? 'dkf-menu-item--danger' : null].filter(Boolean).join(' ')}
        style={{ ['--dkf-menu-idx' as string]: Math.min(idx, 7) }}
      >
        <span className="dkf-menu-item__lead">
          {entry.icon}
          <span>{entry.label}</span>
        </span>
        {entry.shortcut ? <Kbd>{entry.shortcut}</Kbd> : null}
      </BaseMenu.Item>
    )
  })
}

export interface DropdownMenuProps {
  readonly trigger: ReactElement
  readonly items: readonly MenuEntry[]
  readonly header?: ReactNode
  readonly side?: 'top' | 'bottom' | 'left' | 'right'
  readonly align?: 'start' | 'center' | 'end'
  readonly open?: boolean
  readonly onOpenChange?: (open: boolean) => void
  readonly testId?: string
}

/**
 * Tier 1 acrylic DropdownMenu (`150ms` origin scale-in, checkbox & radio-group items with 3px
 * KIRAKIRA accent bar, grouped sections, safe diagonal-pointer submenus, `--available-height`
 * viewport scroll containment, O(1) delegated ripples, and `<Kbd>` badges).
 */
export function DropdownMenu({
  trigger,
  items,
  header,
  side = 'bottom',
  align = 'start',
  open,
  onOpenChange,
  testId = 'dropdown-menu',
}: DropdownMenuProps) {
  return (
    <BaseMenu.Root open={open} onOpenChange={onOpenChange}>
      <BaseMenu.Trigger render={trigger} />
      <BaseMenu.Portal>
        <BaseMenu.Positioner
          side={side}
          align={align}
          sideOffset={6}
          collisionPadding={16}
          style={{ zIndex: 'var(--dkf-z-popover)' }}
        >
          <BaseMenu.Popup
            data-testid={testId}
            className="dkf-acrylic dkf-acrylic--radius-md dkf-menu-popup"
          >
            {header ? <div className="dkf-menu-header">{header}</div> : null}
            {renderMenuEntries(items, testId, { count: 0 }, false)}
          </BaseMenu.Popup>
        </BaseMenu.Positioner>
      </BaseMenu.Portal>
    </BaseMenu.Root>
  )
}

export interface ContextMenuProps {
  readonly children: ReactNode
  readonly items: readonly MenuEntry[]
  readonly open?: boolean
  readonly onOpenChange?: (open: boolean) => void
  readonly className?: string
  readonly testId?: string
}

/**
 * `0ms` instant-open right-click ContextMenu (`data-instant="true"`) respecting high-frequency
 * desktop/player pointer ergonomics while retaining Tier 1 specular acrylic optics.
 */
export function ContextMenu({
  children,
  items,
  open,
  onOpenChange,
  className,
  testId = 'context-menu',
}: ContextMenuProps) {
  return (
    <BaseContextMenu.Root open={open} onOpenChange={onOpenChange}>
      <BaseContextMenu.Trigger
        data-testid={`${testId}-trigger`}
        className={className}
      >
        {children}
      </BaseContextMenu.Trigger>
      <BaseContextMenu.Portal>
        <BaseContextMenu.Positioner collisionPadding={16} style={{ zIndex: 'var(--dkf-z-popover)' }}>
          <BaseContextMenu.Popup
            data-testid={testId}
            data-instant="true"
            className="dkf-acrylic dkf-acrylic--radius-md dkf-menu-popup"
          >
            {renderMenuEntries(items, testId, { count: 0 }, true)}
          </BaseContextMenu.Popup>
        </BaseContextMenu.Positioner>
      </BaseContextMenu.Portal>
    </BaseContextMenu.Root>
  )
}
