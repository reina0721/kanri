'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { cn } from '@/lib/utils'
import {
  filterBlockCommands,
  type BlockCommandGroup,
  type BlockCommandItem,
} from '../extensions/blockCommands'
import '../i18n'

export interface BlockCommandMenuProps {
  items: BlockCommandItem[]
  /** External query string (Slash mode). When undefined, internal search input controls filtering. */
  query?: string
  /** Hide the search input (used in Slash mode where typing happens in the editor). */
  hideSearchInput?: boolean
  /** Controlled active item ID (used in Slash mode for editor-driven keyboard navigation). */
  selectedId?: string
  onSelectedIdChange?: (id: string) => void
  onSelect: (item: BlockCommandItem) => void
  onClose?: () => void
  className?: string
}

const GROUPS: ReadonlyArray<{ id: BlockCommandGroup; labelKey: string }> = [
  { id: 'basic', labelKey: 'cloudDocs.slash.groupBasic' },
  { id: 'rich', labelKey: 'cloudDocs.slash.groupRich' },
  { id: 'collab', labelKey: 'cloudDocs.slash.groupCollab' },
]

export function BlockCommandMenu({
  items,
  query,
  hideSearchInput = false,
  selectedId,
  onSelectedIdChange,
  onSelect,
  onClose,
  className,
}: BlockCommandMenuProps) {
  const { t } = useTranslation('kanri')
  const [internalQuery, setInternalQuery] = useState('')
  const [internalValue, setInternalValue] = useState<string>(items[0]?.id ?? '')
  const inputRef = useRef<HTMLInputElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)

  const effectiveQuery = query !== undefined ? query : internalQuery

  const filtered = useMemo(
    () => filterBlockCommands(items, effectiveQuery, t),
    [items, effectiveQuery, t],
  )

  const activeValue = selectedId !== undefined ? selectedId : internalValue

  // Keep active selection valid when filtered list changes
  useEffect(() => {
    if (selectedId !== undefined) return
    if (filtered.length === 0) return
    if (!filtered.some((it) => it.id === internalValue)) {
      setInternalValue(filtered[0]!.id)
    }
  }, [filtered, internalValue, selectedId])

  // Auto-focus search input in Popover mode
  useEffect(() => {
    if (hideSearchInput) return
    const raf = window.requestAnimationFrame(() => {
      inputRef.current?.focus()
    })
    return () => window.cancelAnimationFrame(raf)
  }, [hideSearchInput])

  // Keep active item visible inside scroll container (for Slash mode keyboard navigation)
  useEffect(() => {
    if (!activeValue || !listRef.current) return
    const escaped =
      typeof CSS !== 'undefined' && typeof CSS.escape === 'function'
        ? CSS.escape(activeValue)
        : activeValue.replace(/"/g, '\\"')
    const el = listRef.current.querySelector<HTMLElement>(`[data-block-cmd-id="${escaped}"]`)
    el?.scrollIntoView({ block: 'nearest' })
  }, [activeValue])

  return (
    <Command
      shouldFilter={false}
      loop
      value={activeValue}
      onValueChange={(next) => {
        if (selectedId === undefined) {
          setInternalValue(next)
        }
        onSelectedIdChange?.(next)
      }}
      onKeyDown={(e) => {
        // Strict CJK IME composition guard: never commit/close while composing
        if (e.nativeEvent.isComposing || e.keyCode === 229) {
          if (e.key === 'Enter') {
            e.stopPropagation()
          }
          return
        }
        if (e.key === 'Escape') {
          e.preventDefault()
          e.stopPropagation()
          onClose?.()
        }
      }}
      className={cn(
        'flex max-h-[380px] w-80 flex-col overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-xl',
        className,
      )}
      data-testid="cloud-doc-block-command-menu"
    >
      {!hideSearchInput && (
        <CommandInput
          ref={inputRef}
          value={internalQuery}
          onValueChange={setInternalQuery}
          placeholder={t('cloudDocs.slash.searchPlaceholder')}
          className="h-9 py-2 text-xs"
        />
      )}

      <CommandList ref={listRef} className="max-h-[300px] flex-1 overflow-y-auto p-1.5 bg-popover">
        {filtered.length === 0 ? (
          <CommandEmpty className="py-6 text-center text-xs text-muted-foreground">
            {t('cloudDocs.slash.empty')}
          </CommandEmpty>
        ) : (
          GROUPS.map((group) => {
            const groupItems = filtered.filter((it) => it.group === group.id)
            if (groupItems.length === 0) return null
            return (
              <CommandGroup key={group.id} heading={t(group.labelKey)}>
                {groupItems.map((item) => {
                  const Icon = item.icon
                  return (
                    <CommandItem
                      key={item.id}
                      value={item.id}
                      data-block-cmd-id={item.id}
                      onMouseDown={(e) => {
                        // Preserve editor focus when clicking in Slash mode
                        if (hideSearchInput) e.preventDefault()
                      }}
                      onSelect={() => onSelect(item)}
                      className="flex cursor-pointer items-center gap-2.5 rounded-lg px-2 py-1.5 text-left aria-selected:bg-accent aria-selected:text-accent-foreground"
                    >
                      <span className="flex size-7 shrink-0 items-center justify-center rounded-md border border-border/70 bg-background text-muted-foreground">
                        <Icon className="size-3.5" />
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-xs font-medium text-foreground">
                          {t(item.labelKey)}
                        </span>
                        <span className="block truncate text-[11px] text-muted-foreground">
                          {t(item.descKey)}
                        </span>
                      </span>
                      <span className="shrink-0 font-mono text-[10px] text-muted-foreground/80">
                        {item.shortcut}
                      </span>
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )
          })
        )}
      </CommandList>

      {/* 100% solid opaque footer — zero translucent bleed-through */}
      <div className="flex shrink-0 items-center justify-between border-t border-border bg-popover px-3 py-1.5 text-[10px] text-muted-foreground select-none">
        <span>{t('cloudDocs.slash.kbdNavigate')}</span>
        <span>{t('cloudDocs.slash.kbdSelect')}</span>
        <span>{t('cloudDocs.slash.kbdClose')}</span>
      </div>
    </Command>
  )
}
