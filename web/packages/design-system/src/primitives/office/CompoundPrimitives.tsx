/**
 * Zero-Radix, 100% @base-ui/react + dokidoki optical acrylic compound primitives
 * for Kanri workspace surfaces. Replaces legacy shadcn/Radix components.
 */
import * as React from 'react'
import { Dialog as BaseDialog } from '@base-ui/react/dialog'
import { Menu as BaseMenu } from '@base-ui/react/menu'
import { Select as BaseSelect } from '@base-ui/react/select'
import { Tabs as BaseTabs } from '@base-ui/react/tabs'
import { Tooltip as BaseTooltip } from '@base-ui/react/tooltip'
import { Accordion as BaseAccordion } from '@base-ui/react/accordion'
import { Checkbox as BaseCheckbox } from '@base-ui/react/checkbox'
import { Switch as BaseSwitch } from '@base-ui/react/switch'
import { Check, ChevronDown, X } from 'lucide-react'

function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ')
}

// ---------------------------------------------------------------------------
// Button (dokidoki active shadow-collapse tactile physics)
// ---------------------------------------------------------------------------
export interface KanriButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'default' | 'primary' | 'destructive' | 'outline' | 'secondary' | 'ghost' | 'link' | 'soft'
  size?: 'default' | 'sm' | 'md' | 'lg' | 'icon' | 'xs'
  asChild?: boolean
  loading?: boolean
}

export function buttonVariants(opts?: { variant?: KanriButtonProps['variant']; size?: KanriButtonProps['size']; className?: string }): string {
  const variant = opts?.variant ?? 'default'
  const size = opts?.size ?? 'default'
  const vClass =
    variant === 'destructive'
      ? 'bg-[var(--destructive)] text-white shadow-[0_4px_12px_-2px_rgba(229,72,77,0.35)] hover:brightness-105'
      : variant === 'outline'
        ? 'bg-[var(--card)] text-[var(--foreground)] ring-1 ring-inset ring-[var(--border)] hover:bg-[var(--secondary)]'
        : variant === 'secondary' || variant === 'soft'
          ? 'bg-[var(--secondary)] text-[var(--foreground)] hover:bg-[var(--accent)] hover:text-[var(--accent-foreground)]'
          : variant === 'ghost'
            ? 'bg-transparent text-[var(--foreground)] hover:bg-[var(--secondary)]'
            : variant === 'link'
              ? 'bg-transparent text-[var(--primary)] underline-offset-4 hover:underline shadow-none'
              : 'bg-[var(--primary)] text-[var(--primary-foreground)] shadow-[var(--dkf-shadow-accent)] hover:bg-[var(--dkf-accent-hover)] hover:shadow-[var(--dkf-shadow-accent-hover)]'

  const sClass =
    size === 'xs'
      ? 'h-7 px-2 text-xs rounded-lg gap-1'
      : size === 'sm'
        ? 'h-8 px-3 text-xs rounded-lg gap-1.5'
        : size === 'lg'
          ? 'h-11 px-6 text-sm rounded-xl gap-2'
          : size === 'icon'
            ? 'h-9 w-9 p-0 rounded-xl'
            : 'h-9 px-4 text-sm rounded-xl gap-2'

  return cx(
    'kanri-tactile inline-flex items-center justify-center whitespace-nowrap font-medium cursor-pointer select-none',
    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
    'disabled:pointer-events-none disabled:opacity-50',
    vClass,
    sClass,
    opts?.className,
  )
}

export const KanriButton = React.forwardRef<HTMLButtonElement, KanriButtonProps>(function KanriButton(
  { className, variant = 'default', size = 'default', loading, disabled, children, type = 'button', ...props },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={buttonVariants({ variant, size, className })}
      {...props}
    >
      {children}
    </button>
  )
})

// ---------------------------------------------------------------------------
// Input & Textarea & Label (recessed borderless input wells)
// ---------------------------------------------------------------------------
export const Input = React.forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>(function Input(
  { className, type = 'text', ...props },
  ref,
) {
  return (
    <input
      ref={ref}
      type={type}
      className={cx(
        'flex h-9 w-full rounded-xl border-0 bg-[var(--input)] px-3 py-1.5 text-sm text-[var(--foreground)]',
        'placeholder:text-[var(--muted-foreground)] transition-[box-shadow,background-color] duration-150',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)] focus-visible:bg-[var(--card)]',
        'disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    />
  )
})

export const KanriTextarea = React.forwardRef<HTMLTextAreaElement, React.TextareaHTMLAttributes<HTMLTextAreaElement>>(
  function KanriTextarea({ className, ...props }, ref) {
    return (
      <textarea
        ref={ref}
        className={cx(
          'flex min-h-[80px] w-full rounded-xl border-0 bg-[var(--input)] px-3 py-2 text-sm text-[var(--foreground)]',
          'placeholder:text-[var(--muted-foreground)] transition-[box-shadow,background-color] duration-150',
          'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)] focus-visible:bg-[var(--card)]',
          'disabled:cursor-not-allowed disabled:opacity-50',
          className,
        )}
        {...props}
      />
    )
  },
)

export interface LabelProps extends React.LabelHTMLAttributes<HTMLLabelElement> {}

export const Label = React.forwardRef<HTMLLabelElement, LabelProps>(function Label({ className, ...props }, ref) {
  return (
    <label
      ref={ref}
      className={cx('text-sm font-medium leading-none text-[var(--foreground)] peer-disabled:cursor-not-allowed peer-disabled:opacity-70', className)}
      {...props}
    />
  )
})

// ---------------------------------------------------------------------------
// Switch & Checkbox (recessed track + glowing thumb)
// ---------------------------------------------------------------------------
export interface KanriSwitchProps {
  checked?: boolean
  defaultChecked?: boolean
  onCheckedChange?: (checked: boolean) => void
  disabled?: boolean
  id?: string
  className?: string
  'aria-label'?: string
}

export const KanriSwitch = React.forwardRef<HTMLButtonElement, KanriSwitchProps>(function KanriSwitch(
  { checked, defaultChecked, onCheckedChange, disabled, id, className, 'aria-label': ariaLabel },
  ref,
) {
  return (
    <BaseSwitch.Root
      ref={ref}
      id={id}
      checked={checked}
      defaultChecked={defaultChecked}
      onCheckedChange={(val) => onCheckedChange?.(Boolean(val))}
      disabled={disabled}
      aria-label={ariaLabel}
      className={cx(
        'peer inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border-0 p-0.5 transition-colors duration-150',
        'bg-[var(--input)] data-[checked]:bg-[var(--primary)] shadow-inner',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
        'disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
    >
      <BaseSwitch.Thumb
        className={cx(
          'pointer-events-none block h-4 w-4 rounded-full bg-white shadow-sm transition-transform duration-150',
          'translate-x-0 data-[checked]:translate-x-4',
        )}
      />
    </BaseSwitch.Root>
  )
})

export interface KanriCheckboxProps {
  checked?: boolean | 'indeterminate'
  defaultChecked?: boolean
  onCheckedChange?: (checked: boolean) => void
  disabled?: boolean
  id?: string
  className?: string
  'aria-label'?: string
}

export const KanriCheckbox = React.forwardRef<HTMLButtonElement, KanriCheckboxProps>(function KanriCheckbox(
  { checked, defaultChecked, onCheckedChange, disabled, id, className, 'aria-label': ariaLabel },
  ref,
) {
  const isIndeterminate = checked === 'indeterminate'
  return (
    <BaseCheckbox.Root
      ref={ref}
      id={id}
      checked={isIndeterminate ? false : checked}
      indeterminate={isIndeterminate}
      defaultChecked={defaultChecked}
      onCheckedChange={(val) => onCheckedChange?.(Boolean(val))}
      disabled={disabled}
      aria-label={ariaLabel}
      className={cx(
        'peer inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-md border-0 bg-[var(--input)]',
        'data-[checked]:bg-[var(--primary)] data-[checked]:text-[var(--primary-foreground)] transition-colors cursor-pointer',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
        'disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
    >
      <BaseCheckbox.Indicator className="flex items-center justify-center text-current">
        <Check className="h-3 w-3 stroke-[2.5]" />
      </BaseCheckbox.Indicator>
    </BaseCheckbox.Root>
  )
})

// ---------------------------------------------------------------------------
// Progress (smooth pill bar)
// ---------------------------------------------------------------------------
export interface KanriProgressProps extends React.HTMLAttributes<HTMLDivElement> {
  value?: number | null
  max?: number
}

export const KanriProgress = React.forwardRef<HTMLDivElement, KanriProgressProps>(function KanriProgress(
  { className, value = 0, max = 100, ...props },
  ref,
) {
  const pct = Math.max(0, Math.min(100, ((value ?? 0) / (max || 100)) * 100))
  return (
    <div
      ref={ref}
      role="progressbar"
      aria-valuenow={value ?? 0}
      aria-valuemin={0}
      aria-valuemax={max}
      className={cx('relative h-2 w-full overflow-hidden rounded-full bg-[var(--input)]', className)}
      {...props}
    >
      <div
        className="h-full rounded-full bg-[var(--primary)] transition-[width] duration-200 ease-out"
        style={{ width: `${pct}%` }}
      />
    </div>
  )
})

// ---------------------------------------------------------------------------
// Avatar
// ---------------------------------------------------------------------------
export const KanriAvatar = React.forwardRef<HTMLSpanElement, React.HTMLAttributes<HTMLSpanElement>>(function KanriAvatar(
  { className, ...props },
  ref,
) {
  return (
    <span
      ref={ref}
      className={cx('relative flex h-9 w-9 shrink-0 overflow-hidden rounded-full bg-[var(--secondary)]', className)}
      {...props}
    />
  )
})

export const AvatarImage = React.forwardRef<HTMLImageElement, React.ImgHTMLAttributes<HTMLImageElement>>(function AvatarImage(
  { className, ...props },
  ref,
) {
  return <img ref={ref} className={cx('aspect-square h-full w-full object-cover', className)} {...props} />
})

export const AvatarFallback = React.forwardRef<HTMLSpanElement, React.HTMLAttributes<HTMLSpanElement>>(function AvatarFallback(
  { className, ...props },
  ref,
) {
  return (
    <span
      ref={ref}
      className={cx('flex h-full w-full items-center justify-center rounded-full bg-[var(--accent)] text-xs font-semibold text-[var(--accent-foreground)]', className)}
      {...props}
    />
  )
})

// ---------------------------------------------------------------------------
// Dialog & AlertDialog (borderless two-tone optical acrylic tray)
// ---------------------------------------------------------------------------
export const KanriDialog = ({
  open,
  defaultOpen,
  onOpenChange,
  children,
}: {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  children?: React.ReactNode
}) => (
  <BaseDialog.Root open={open} defaultOpen={defaultOpen} onOpenChange={(next) => onOpenChange?.(next)}>
    {children}
  </BaseDialog.Root>
)

export const DialogTrigger = React.forwardRef<
  HTMLButtonElement,
  React.ButtonHTMLAttributes<HTMLButtonElement> & { asChild?: boolean }
>(function DialogTrigger({ asChild, children, ...props }, ref) {
  if (asChild && React.isValidElement(children)) {
    return <BaseDialog.Trigger render={children} />
  }
  return (
    <BaseDialog.Trigger ref={ref} {...props}>
      {children}
    </BaseDialog.Trigger>
  )
})

export const DialogClose = BaseDialog.Close
export const DialogPortal = BaseDialog.Portal

export const DialogOverlay = React.forwardRef<HTMLDivElement, React.HTMLAttributes<HTMLDivElement>>(function DialogOverlay(
  { className, ...props },
  ref,
) {
  return (
    <BaseDialog.Backdrop
      ref={ref}
      className={cx('fixed inset-0 z-50 bg-black/35 backdrop-blur-[4px] transition-opacity duration-200', className)}
      {...props}
    />
  )
})

export const DialogContent = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & { showCloseButton?: boolean; onEscapeKeyDown?: (e: KeyboardEvent) => void }
>(function DialogContent({ className, children, showCloseButton = true, onEscapeKeyDown: _onEscapeKeyDown, ...props }, ref) {
  return (
    <BaseDialog.Portal>
      <DialogOverlay />
      <BaseDialog.Popup
        ref={ref}
        className={cx(
          'kanri-acrylic fixed left-1/2 top-1/2 z-50 grid w-full max-w-lg -translate-x-1/2 -translate-y-1/2 gap-4 rounded-2xl p-6',
          'text-[var(--foreground)] focus:outline-none',
          className,
        )}
        {...props}
      >
        {children}
        {showCloseButton && (
          <BaseDialog.Close
            aria-label="Close"
            className="absolute right-4 top-4 inline-flex h-8 w-8 items-center justify-center rounded-full text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)] transition-colors cursor-pointer"
          >
            <X className="h-4 w-4" />
          </BaseDialog.Close>
        )}
      </BaseDialog.Popup>
    </BaseDialog.Portal>
  )
})

export const DialogHeader = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <div className={cx('flex flex-col space-y-1.5 text-left', className)} {...props} />
)

export const DialogFooter = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <div className={cx('flex flex-col-reverse sm:flex-row sm:justify-end sm:space-x-2 gap-2 pt-2', className)} {...props} />
)

export const DialogTitle = React.forwardRef<HTMLHeadingElement, React.HTMLAttributes<HTMLHeadingElement>>(function DialogTitle(
  { className, ...props },
  ref,
) {
  return <BaseDialog.Title ref={ref} className={cx('text-lg font-semibold leading-tight tracking-tight', className)} {...props} />
})

export const DialogDescription = React.forwardRef<HTMLParagraphElement, React.HTMLAttributes<HTMLParagraphElement>>(
  function DialogDescription({ className, ...props }, ref) {
    return <BaseDialog.Description ref={ref} className={cx('text-sm text-[var(--muted-foreground)]', className)} {...props} />
  },
)

// AlertDialog compound aliases over optical acrylic Dialog
export const KanriAlertDialog = KanriDialog
export const AlertDialogTrigger = DialogTrigger
export const AlertDialogPortal = DialogPortal
export const AlertDialogOverlay = DialogOverlay
export const AlertDialogContent = React.forwardRef<HTMLDivElement, React.HTMLAttributes<HTMLDivElement>>(
  function AlertDialogContent(props, ref) {
    return <DialogContent ref={ref} showCloseButton={false} {...props} />
  },
)
export const AlertDialogHeader = DialogHeader
export const AlertDialogFooter = DialogFooter
export const AlertDialogTitle = DialogTitle
export const AlertDialogDescription = DialogDescription
export const AlertDialogAction = React.forwardRef<HTMLButtonElement, KanriButtonProps>(function AlertDialogAction(
  { className, ...props },
  ref,
) {
  return <KanriButton ref={ref} className={className} {...props} />
})
export const AlertDialogCancel = React.forwardRef<HTMLButtonElement, KanriButtonProps>(function AlertDialogCancel(
  { className, onClick, ...props },
  ref,
) {
  return (
    <BaseDialog.Close
      render={
        <KanriButton ref={ref} variant="secondary" className={className} onClick={onClick} {...props} />
      }
    />
  )
})

// ---------------------------------------------------------------------------
// DropdownMenu (mirror optical acrylic menu via @base-ui/react/menu)
// ---------------------------------------------------------------------------
export const DropdownMenu = BaseMenu.Root
export const DropdownMenuGroup = BaseMenu.Group
export const DropdownMenuPortal = BaseMenu.Portal
export const DropdownMenuSub = BaseMenu.SubmenuRoot
export const DropdownMenuRadioGroup = BaseMenu.RadioGroup

export const DropdownMenuTrigger = React.forwardRef<
  HTMLButtonElement,
  React.ButtonHTMLAttributes<HTMLButtonElement> & { asChild?: boolean }
>(function DropdownMenuTrigger({ asChild, children, ...props }, ref) {
  if (asChild && React.isValidElement(children)) {
    return <BaseMenu.Trigger render={children} />
  }
  return (
    <BaseMenu.Trigger ref={ref} {...props}>
      {children}
    </BaseMenu.Trigger>
  )
})

export const DropdownMenuContent = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & {
    align?: 'start' | 'center' | 'end'
    sideOffset?: number
    side?: 'top' | 'bottom' | 'left' | 'right'
    onCloseAutoFocus?: (e: Event) => void
  }
>(function DropdownMenuContent({ className, align = 'end', sideOffset = 6, side = 'bottom', onCloseAutoFocus: _onCloseAutoFocus, children, ...props }, ref) {
  return (
    <BaseMenu.Portal>
      <BaseMenu.Positioner align={align} sideOffset={sideOffset} side={side} className="z-50">
        <BaseMenu.Popup
          ref={ref}
          className={cx(
            'kanri-acrylic min-w-[10rem] overflow-hidden rounded-2xl p-1.5 text-[var(--foreground)] focus:outline-none',
            className,
          )}
          {...props}
        >
          {children}
        </BaseMenu.Popup>
      </BaseMenu.Positioner>
    </BaseMenu.Portal>
  )
})

export const DropdownMenuItem = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & { inset?: boolean; disabled?: boolean; asChild?: boolean; onSelect?: (e: Event) => void }
>(function DropdownMenuItem({ className, inset, disabled, asChild, onClick, onSelect, children, ...props }, ref) {
  const itemClass = cx(
    'relative flex cursor-pointer select-none items-center gap-2 rounded-xl px-2.5 py-1.5 text-sm outline-none transition-colors',
    'data-[highlighted]:bg-[var(--accent)] data-[highlighted]:text-[var(--accent-foreground)]',
    'data-[disabled]:pointer-events-none data-[disabled]:opacity-50',
    inset && 'pl-8',
    className,
  )
  if (asChild && React.isValidElement(children)) {
    return (
      <BaseMenu.Item
        ref={ref}
        disabled={disabled}
        className={itemClass}
        render={children}
      />
    )
  }
  return (
    <BaseMenu.Item
      ref={ref}
      disabled={disabled}
      onClick={(e) => {
        onClick?.(e)
        onSelect?.(e.nativeEvent)
      }}
      className={itemClass}
      {...props}
    >
      {children}
    </BaseMenu.Item>
  )
})

export const DropdownMenuCheckboxItem = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & { checked?: boolean; onCheckedChange?: (checked: boolean) => void; disabled?: boolean }
>(function DropdownMenuCheckboxItem({ className, children, checked, onCheckedChange, disabled, ...props }, ref) {
  return (
    <BaseMenu.CheckboxItem
      ref={ref}
      checked={checked}
      onCheckedChange={(v) => onCheckedChange?.(Boolean(v))}
      disabled={disabled}
      className={cx(
        'relative flex cursor-pointer select-none items-center rounded-xl py-1.5 pl-8 pr-2.5 text-sm outline-none transition-colors',
        'data-[highlighted]:bg-[var(--accent)] data-[highlighted]:text-[var(--accent-foreground)]',
        className,
      )}
      {...props}
    >
      <BaseMenu.CheckboxItemIndicator className="absolute left-2.5 flex h-3.5 w-3.5 items-center justify-center">
        <Check className="h-3.5 w-3.5" />
      </BaseMenu.CheckboxItemIndicator>
      {children}
    </BaseMenu.CheckboxItem>
  )
})

export const DropdownMenuRadioItem = BaseMenu.RadioItem
export const DropdownMenuLabel = ({ className, inset, ...props }: React.HTMLAttributes<HTMLDivElement> & { inset?: boolean }) => (
  <div className={cx('px-2.5 py-1.5 text-xs font-semibold text-[var(--muted-foreground)]', inset && 'pl-8', className)} {...props} />
)
export const DropdownMenuSeparator = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <BaseMenu.Separator className={cx('my-1 h-px bg-[var(--border)]', className)} {...props} />
)
export const DropdownMenuShortcut = ({ className, ...props }: React.HTMLAttributes<HTMLSpanElement>) => (
  <span className={cx('ml-auto text-xs tracking-widest text-[var(--muted-foreground)]', className)} {...props} />
)
export const DropdownMenuSubTrigger = BaseMenu.SubmenuTrigger
export const DropdownMenuSubContent = DropdownMenuContent

// ---------------------------------------------------------------------------
// Select (optical acrylic select via @base-ui/react/select)
// ---------------------------------------------------------------------------
export const KanriSelect = ({
  value,
  defaultValue,
  onValueChange,
  disabled,
  children,
}: {
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  disabled?: boolean
  children?: React.ReactNode
}) => (
  <BaseSelect.Root
    value={value}
    defaultValue={defaultValue}
    onValueChange={(v) => {
      if (typeof v === 'string') onValueChange?.(v)
    }}
    disabled={disabled}
  >
    {children}
  </BaseSelect.Root>
)

export const SelectGroup = BaseSelect.Group
export const SelectValue = ({ placeholder, children }: { placeholder?: string; children?: React.ReactNode }) => (
  <BaseSelect.Value>{(v) => (children ?? (v || placeholder || ''))}</BaseSelect.Value>
)

export const SelectTrigger = React.forwardRef<HTMLButtonElement, React.ButtonHTMLAttributes<HTMLButtonElement>>(
  function SelectTrigger({ className, children, ...props }, ref) {
    return (
      <BaseSelect.Trigger
        ref={ref}
        className={cx(
          'flex h-9 w-full items-center justify-between gap-2 rounded-xl border-0 bg-[var(--input)] px-3 py-1.5 text-sm text-[var(--foreground)]',
          'cursor-pointer focus:outline-none focus:ring-2 focus:ring-[var(--ring)] disabled:cursor-not-allowed disabled:opacity-50',
          className,
        )}
        {...props}
      >
        <span className="truncate">{children}</span>
        <ChevronDown className="h-4 w-4 shrink-0 opacity-60" />
      </BaseSelect.Trigger>
    )
  },
)

export const SelectContent = React.forwardRef<HTMLDivElement, React.HTMLAttributes<HTMLDivElement>>(function SelectContent(
  { className, children, ...props },
  ref,
) {
  return (
    <BaseSelect.Portal>
      <BaseSelect.Positioner sideOffset={6} className="z-50">
        <BaseSelect.Popup
          ref={ref}
          className={cx('kanri-acrylic min-w-[8rem] max-h-80 overflow-y-auto rounded-2xl p-1.5 text-[var(--foreground)]', className)}
          {...props}
        >
          {children}
        </BaseSelect.Popup>
      </BaseSelect.Positioner>
    </BaseSelect.Portal>
  )
})

export const SelectItem = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & { value: string; disabled?: boolean }
>(function SelectItem({ className, children, value, disabled, ...props }, ref) {
  return (
    <BaseSelect.Item
      ref={ref}
      value={value}
      disabled={disabled}
      className={cx(
        'relative flex w-full cursor-pointer select-none items-center rounded-xl py-1.5 pl-8 pr-2.5 text-sm outline-none',
        'data-[highlighted]:bg-[var(--accent)] data-[highlighted]:text-[var(--accent-foreground)]',
        'data-[disabled]:pointer-events-none data-[disabled]:opacity-50',
        className,
      )}
      {...props}
    >
      <BaseSelect.ItemIndicator className="absolute left-2.5 flex h-3.5 w-3.5 items-center justify-center">
        <Check className="h-3.5 w-3.5" />
      </BaseSelect.ItemIndicator>
      <BaseSelect.ItemText>{children}</BaseSelect.ItemText>
    </BaseSelect.Item>
  )
})

export const SelectLabel = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <div className={cx('px-2.5 py-1 text-xs font-semibold text-[var(--muted-foreground)]', className)} {...props} />
)
export const SelectSeparator = ({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) => (
  <div className={cx('my-1 h-px bg-[var(--border)]', className)} {...props} />
)

// ---------------------------------------------------------------------------
// Tabs (dokidoki recessed pill bar via @base-ui/react/tabs)
// ---------------------------------------------------------------------------
export const Tabs = ({
  value,
  defaultValue,
  onValueChange,
  className,
  children,
}: {
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  className?: string
  children?: React.ReactNode
}) => (
  <BaseTabs.Root
    value={value}
    defaultValue={defaultValue}
    onValueChange={(v) => {
      if (typeof v === 'string') onValueChange?.(v)
    }}
    className={className}
  >
    {children}
  </BaseTabs.Root>
)

export const TabsList = React.forwardRef<HTMLDivElement, React.HTMLAttributes<HTMLDivElement>>(function TabsList(
  { className, ...props },
  ref,
) {
  return (
    <BaseTabs.List
      ref={ref}
      className={cx(
        'inline-flex h-10 items-center justify-center rounded-xl bg-[var(--secondary)] p-1 text-[var(--muted-foreground)]',
        className,
      )}
      {...props}
    />
  )
})

export const TabsTrigger = React.forwardRef<
  HTMLButtonElement,
  React.ButtonHTMLAttributes<HTMLButtonElement> & { value: string }
>(function TabsTrigger({ className, value, ...props }, ref) {
  return (
    <BaseTabs.Tab
      ref={ref}
      value={value}
      className={cx(
        'inline-flex items-center justify-center whitespace-nowrap rounded-lg px-3 py-1.5 text-sm font-medium transition-all cursor-pointer',
        'data-[selected]:bg-[var(--card)] data-[selected]:text-[var(--foreground)] data-[selected]:shadow-sm',
        'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
        'disabled:pointer-events-none disabled:opacity-50',
        className,
      )}
      {...props}
    />
  )
})

export const TabsContent = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & { value: string }
>(function TabsContent({ className, value, ...props }, ref) {
  return (
    <BaseTabs.Panel
      ref={ref}
      value={value}
      className={cx('mt-2 focus-visible:outline-none', className)}
      {...props}
    />
  )
})

// ---------------------------------------------------------------------------
// Tooltip (optical acrylic via @base-ui/react/tooltip)
// ---------------------------------------------------------------------------
export const TooltipProvider = ({
  delayDuration,
  delay,
  ...props
}: React.ComponentProps<typeof BaseTooltip.Provider> & { delayDuration?: number }) => (
  <BaseTooltip.Provider delay={delay ?? delayDuration} {...props} />
)
export const KanriTooltip = BaseTooltip.Root
export const TooltipTrigger = React.forwardRef<
  HTMLButtonElement,
  React.ButtonHTMLAttributes<HTMLButtonElement> & { asChild?: boolean }
>(function TooltipTrigger({ asChild, children, ...props }, ref) {
  if (asChild && React.isValidElement(children)) {
    return <BaseTooltip.Trigger render={children} />
  }
  return (
    <BaseTooltip.Trigger ref={ref} {...props}>
      {children}
    </BaseTooltip.Trigger>
  )
})

export const TooltipContent = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & {
    sideOffset?: number
    side?: 'top' | 'bottom' | 'left' | 'right'
    align?: 'start' | 'center' | 'end'
  }
>(function TooltipContent({ className, sideOffset = 6, side = 'top', align = 'center', children, ...props }, ref) {
  return (
    <BaseTooltip.Portal>
      <BaseTooltip.Positioner sideOffset={sideOffset} side={side} align={align} className="z-50">
        <BaseTooltip.Popup
          ref={ref}
          className={cx('kanri-acrylic rounded-xl px-2.5 py-1.5 text-xs font-medium text-[var(--foreground)]', className)}
          {...props}
        >
          {children}
        </BaseTooltip.Popup>
      </BaseTooltip.Positioner>
    </BaseTooltip.Portal>
  )
})

// ---------------------------------------------------------------------------
// Accordion (via @base-ui/react/accordion)
// ---------------------------------------------------------------------------
export const KanriAccordion = BaseAccordion.Root
export const AccordionItem = React.forwardRef<
  HTMLDivElement,
  React.HTMLAttributes<HTMLDivElement> & { value?: string }
>(function AccordionItem({ className, value, ...props }, ref) {
  return <BaseAccordion.Item ref={ref} value={value} className={cx('border-b border-[var(--border)]', className)} {...props} />
})

export const AccordionTrigger = React.forwardRef<HTMLButtonElement, React.ButtonHTMLAttributes<HTMLButtonElement>>(
  function AccordionTrigger({ className, children, ...props }, ref) {
    return (
      <BaseAccordion.Header className="flex">
        <BaseAccordion.Trigger
          ref={ref}
          className={cx(
            'flex flex-1 items-center justify-between py-3 text-sm font-medium transition-all cursor-pointer [&[data-panel-open]>svg]:rotate-180',
            className,
          )}
          {...props}
        >
          {children}
          <ChevronDown className="h-4 w-4 shrink-0 text-[var(--muted-foreground)] transition-transform duration-200" />
        </BaseAccordion.Trigger>
      </BaseAccordion.Header>
    )
  },
)

export const AccordionContent = React.forwardRef<HTMLDivElement, React.HTMLAttributes<HTMLDivElement>>(
  function AccordionContent({ className, children, ...props }, ref) {
    return (
      <BaseAccordion.Panel ref={ref} className={cx('overflow-hidden text-sm', className)} {...props}>
        <div className="pb-3 pt-0">{children}</div>
      </BaseAccordion.Panel>
    )
  },
)

// ---------------------------------------------------------------------------
// DockedSidePanel (optical acrylic docked inspector drawer)
// ---------------------------------------------------------------------------
export interface DockedSidePanelProps {
  open: boolean
  onClose?: () => void
  title?: React.ReactNode
  subtitle?: React.ReactNode
  headerActions?: React.ReactNode
  widthClassName?: string
  className?: string
  children?: React.ReactNode
}

export function DockedSidePanel({
  open,
  onClose,
  title,
  subtitle,
  headerActions,
  widthClassName = 'w-[360px]',
  className,
  children,
}: DockedSidePanelProps) {
  if (!open) return null
  return (
    <aside
      className={cx(
        'kanri-acrylic flex h-full shrink-0 flex-col border-l border-[var(--border)]',
        widthClassName,
        className,
      )}
    >
      {(title || headerActions || onClose) && (
        <div className="flex items-center justify-between gap-2 px-4 py-3 border-b border-[var(--border)]">
          <div className="min-w-0">
            {title && <div className="truncate text-sm font-semibold">{title}</div>}
            {subtitle && <div className="truncate text-xs text-[var(--muted-foreground)]">{subtitle}</div>}
          </div>
          <div className="flex items-center gap-1">
            {headerActions}
            {onClose && (
              <button
                type="button"
                onClick={onClose}
                aria-label="Close"
                className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)] cursor-pointer"
              >
                <X className="h-4 w-4" />
              </button>
            )}
          </div>
        </div>
      )}
      <div className="min-h-0 flex-1 overflow-y-auto">{children}</div>
    </aside>
  )
}
