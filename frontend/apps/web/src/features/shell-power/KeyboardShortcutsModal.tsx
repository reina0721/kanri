'use client'

import React, { useEffect, useMemo, useRef, useState } from 'react'
import { create } from 'zustand'
import { useTranslation } from 'react-i18next'
import {
  Columns2,
  Compass,
  Eye,
  FileText,
  Keyboard,
  Search,
  Table2,
  X,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { ScrollArea } from '@/components/ui/scroll-area'
import './i18n'

export type ShortcutCategory = 'navigation' | 'cloudDocs' | 'bitable' | 'previews'

export interface ShortcutItem {
  id: string
  category: ShortcutCategory
  labelKey: string
  /** Keycap combos; each inner array is a chord (joined by `+`), outer array represents alternatives (joined by `/`). */
  combos: string[][]
}

interface KeyboardShortcutsModalState {
  open: boolean
  setOpen: (open: boolean) => void
  toggleOpen: () => void
}

export const useKeyboardShortcutsModalStore = create<KeyboardShortcutsModalState>((set) => ({
  open: false,
  setOpen: (open) => set({ open }),
  toggleOpen: () => set((s) => ({ open: !s.open })),
}))

export interface KeyboardShortcutsModalProps {
  /** Optional controlled open state. Defaults to shared Zustand modal store. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
  /** Enable global `Cmd/Ctrl + /` and `?` shortcut listeners. Default `true`. */
  enableGlobalListener?: boolean
}

const SHORTCUT_ITEMS: readonly ShortcutItem[] = [
  // Navigation
  { id: 'nav-cmd-k', category: 'navigation', labelKey: 'shellPower.shortcuts.items.commandPalette', combos: [['MOD', 'K']] },
  { id: 'nav-shortcuts', category: 'navigation', labelKey: 'shellPower.shortcuts.items.openShortcuts', combos: [['MOD', '/'], ['?']] },
  { id: 'nav-split', category: 'navigation', labelKey: 'shellPower.shortcuts.items.toggleSplit', combos: [['MOD', '\\']] },
  { id: 'nav-alt-click', category: 'navigation', labelKey: 'shellPower.shortcuts.items.altClickSplit', combos: [['ALT', 'KEY:click']] },
  { id: 'nav-sidebar', category: 'navigation', labelKey: 'shellPower.shortcuts.items.toggleSidebar', combos: [['MOD', 'B']] },
  { id: 'nav-prev-tab', category: 'navigation', labelKey: 'shellPower.shortcuts.items.prevTab', combos: [['ALT', '[']] },
  { id: 'nav-next-tab', category: 'navigation', labelKey: 'shellPower.shortcuts.items.nextTab', combos: [['ALT', ']']] },
  { id: 'nav-close-tab', category: 'navigation', labelKey: 'shellPower.shortcuts.items.closeCurrentTab', combos: [['ALT', 'W']] },
  { id: 'nav-middle-close', category: 'navigation', labelKey: 'shellPower.shortcuts.items.middleClickClose', combos: [['KEY:middleClick']] },
  { id: 'nav-esc', category: 'navigation', labelKey: 'shellPower.shortcuts.items.closeOverlay', combos: [['KEY:esc']] },

  // Cloud Docs
  { id: 'doc-slash', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docSlash', combos: [['/']] },
  { id: 'doc-mention', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docMention', combos: [['@']] },
  { id: 'doc-wikilink', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docWikilink', combos: [['[[']] },
  { id: 'doc-save', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docSave', combos: [['MOD', 'S']] },
  { id: 'doc-bold', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docBold', combos: [['MOD', 'B']] },
  { id: 'doc-italic', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docItalic', combos: [['MOD', 'I']] },
  { id: 'doc-code', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docInlineCode', combos: [['MOD', 'E']] },
  { id: 'doc-strike', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docStrike', combos: [['MOD', 'Shift', 'S']] },
  { id: 'doc-heading', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docHeading', combos: [['#', 'KEY:space']] },
  { id: 'doc-checklist', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docChecklist', combos: [['[]', 'KEY:space']] },
  { id: 'doc-codeblock', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docCodeBlock', combos: [['```', 'KEY:space']] },
  { id: 'doc-undo-redo', category: 'cloudDocs', labelKey: 'shellPower.shortcuts.items.docUndoRedo', combos: [['MOD', 'Z'], ['MOD', 'Shift', 'Z']] },

  // Multi-Dimensional Bitable
  { id: 'bitable-arrows', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableArrows', combos: [['KEY:arrows']] },
  { id: 'bitable-enter', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableEnter', combos: [['KEY:enter'], ['F2']] },
  { id: 'bitable-tab', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableTab', combos: [['KEY:tab'], ['Shift', 'KEY:tab']] },
  { id: 'bitable-space', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableSpacePeek', combos: [['KEY:space']] },
  { id: 'bitable-copy-paste', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableCopyPaste', combos: [['MOD', 'C'], ['MOD', 'V']] },
  { id: 'bitable-fill-down', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableFillDown', combos: [['MOD', 'D']] },
  { id: 'bitable-esc', category: 'bitable', labelKey: 'shellPower.shortcuts.items.bitableEscape', combos: [['KEY:esc']] },

  // File Previews
  { id: 'preview-slides', category: 'previews', labelKey: 'shellPower.shortcuts.items.previewSlides', combos: [['←'], ['→']] },
  { id: 'preview-zoom', category: 'previews', labelKey: 'shellPower.shortcuts.items.previewZoom', combos: [['+'], ['-']] },
  { id: 'preview-reset', category: 'previews', labelKey: 'shellPower.shortcuts.items.previewZoomReset', combos: [['0']] },
  { id: 'preview-find', category: 'previews', labelKey: 'shellPower.shortcuts.items.previewSearch', combos: [['MOD', 'F']] },
  { id: 'preview-fullscreen', category: 'previews', labelKey: 'shellPower.shortcuts.items.previewFullscreen', combos: [['F']] },
  { id: 'preview-rotate', category: 'previews', labelKey: 'shellPower.shortcuts.items.previewRotate', combos: [['R']] },
] as const

const CATEGORY_META: Array<{
  id: ShortcutCategory
  icon: React.ComponentType<{ className?: string }>
  labelKey: string
}> = [
  { id: 'navigation', icon: Compass, labelKey: 'shellPower.shortcuts.categories.navigation' },
  { id: 'cloudDocs', icon: FileText, labelKey: 'shellPower.shortcuts.categories.cloudDocs' },
  { id: 'bitable', icon: Table2, labelKey: 'shellPower.shortcuts.categories.bitable' },
  { id: 'previews', icon: Eye, labelKey: 'shellPower.shortcuts.categories.previews' },
]

export function isEditableEventTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (target.isContentEditable) return true
  return Boolean(
    target.closest(
      '[contenteditable="true"], [contenteditable=""], .ProseMirror, .cm-content, [role="textbox"]',
    ),
  )
}

// Guard against duplicate global listeners if mounted in multiple layout wrappers
let activeShortcutsListenerCount = 0

function detectIsApplePlatform(): boolean {
  if (typeof navigator === 'undefined') return false
  const platform =
    (navigator as Navigator & { userAgentData?: { platform?: string } }).userAgentData?.platform ||
    navigator.platform ||
    navigator.userAgent ||
    ''
  return /mac|iphone|ipad|ipod/i.test(platform)
}

function KeyCap({ label }: { label: string }) {
  return (
    <kbd className="inline-flex h-5 min-w-5 items-center justify-center rounded-md border border-border border-b-2 bg-muted/75 px-1.5 font-mono text-[11px] font-medium text-foreground shadow-2xs">
      {label}
    </kbd>
  )
}

export function KeyboardShortcutsModal({
  open: controlledOpen,
  onOpenChange: controlledOnOpenChange,
  enableGlobalListener = true,
}: KeyboardShortcutsModalProps) {
  const { t } = useTranslation('kanri')
  const storeOpen = useKeyboardShortcutsModalStore((s) => s.open)
  const setStoreOpen = useKeyboardShortcutsModalStore((s) => s.setOpen)

  const open = controlledOpen ?? storeOpen
  const setOpen = controlledOnOpenChange ?? setStoreOpen

  // Deterministic SSR default (non-Mac), detected inside useEffect to avoid hydration mismatch
  const [isMac, setIsMac] = useState(false)
  const [search, setSearch] = useState('')
  const [activeCategory, setActiveCategory] = useState<'all' | ShortcutCategory>('all')

  useEffect(() => {
    setIsMac(detectIsApplePlatform())
  }, [])

  // Reset filter cleanly when closed
  useEffect(() => {
    if (!open) {
      setSearch('')
      setActiveCategory('all')
    }
  }, [open])

  const controlledOpenRef = useRef(controlledOpen)
  const controlledOnOpenChangeRef = useRef(controlledOnOpenChange)
  controlledOpenRef.current = controlledOpen
  controlledOnOpenChangeRef.current = controlledOnOpenChange

  // Global Cmd/Ctrl + / and ? listener with strict IME composition protection
  useEffect(() => {
    if (!enableGlobalListener || typeof window === 'undefined') return
    activeShortcutsListenerCount += 1
    if (activeShortcutsListenerCount > 1) {
      return () => {
        activeShortcutsListenerCount = Math.max(0, activeShortcutsListenerCount - 1)
      }
    }

    let lastCompositionEndAt = 0
    const onCompositionEnd = () => {
      lastCompositionEndAt = performance.now()
    }

    const triggerToggle = () => {
      if (controlledOnOpenChangeRef.current) {
        controlledOnOpenChangeRef.current(!(controlledOpenRef.current ?? false))
      } else {
        useKeyboardShortcutsModalStore.getState().toggleOpen()
      }
    }

    const onKeyDown = (event: KeyboardEvent) => {
      // Strict IME composition guard (including 20ms tail window after compositionend)
      if (
        event.isComposing ||
        event.keyCode === 229 ||
        performance.now() - lastCompositionEndAt < 20
      ) {
        return
      }

      const isModSlash =
        (event.metaKey || event.ctrlKey) &&
        !event.altKey &&
        !event.shiftKey &&
        (event.key === '/' || event.code === 'Slash')

      if (isModSlash) {
        event.preventDefault()
        triggerToggle()
        return
      }

      const isQuestionMark =
        event.key === '?' && !event.metaKey && !event.ctrlKey && !event.altKey

      if (isQuestionMark && !isEditableEventTarget(event.target)) {
        event.preventDefault()
        triggerToggle()
      }
    }

    window.addEventListener('compositionend', onCompositionEnd)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      activeShortcutsListenerCount = Math.max(0, activeShortcutsListenerCount - 1)
      window.removeEventListener('compositionend', onCompositionEnd)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [enableGlobalListener])

  const formatToken = (token: string): string => {
    if (token === 'MOD') return isMac ? '⌘' : 'Ctrl'
    if (token === 'ALT') return isMac ? '⌥' : 'Alt'
    if (token === 'Shift') return isMac ? '⇧' : 'Shift'
    if (token.startsWith('KEY:')) {
      return t(`shellPower.shortcuts.keys.${token.slice(4)}`)
    }
    return token
  }

  const normalizedQuery = search.trim().toLowerCase()

  const groupedItems = useMemo(() => {
    const categoriesToShow =
      activeCategory === 'all'
        ? CATEGORY_META
        : CATEGORY_META.filter((c) => c.id === activeCategory)

    return categoriesToShow
      .map((cat) => {
        const items = SHORTCUT_ITEMS.filter((item) => {
          if (item.category !== cat.id) return false
          if (!normalizedQuery) return true
          const label = t(item.labelKey).toLowerCase()
          const keysText = item.combos
            .flat()
            .map((tok) => formatToken(tok).toLowerCase())
            .join(' ')
          return label.includes(normalizedQuery) || keysText.includes(normalizedQuery)
        })
        return { ...cat, items }
      })
      .filter((group) => group.items.length > 0)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeCategory, normalizedQuery, isMac, t])

  const modSlashDisplay = isMac ? '⌘ /' : 'Ctrl + /'

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent
        className="flex max-h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
        data-testid="keyboard-shortcuts-dialog"
      >
        <DialogHeader className="border-b px-5 pt-5 pb-4">
          <div className="flex items-center gap-2.5">
            <div className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Keyboard className="size-4" />
            </div>
            <div className="min-w-0 flex-1">
              <DialogTitle>{t('shellPower.shortcuts.title')}</DialogTitle>
              <DialogDescription className="mt-0.5 text-xs">
                {t('shellPower.shortcuts.description')}
              </DialogDescription>
            </div>
          </div>

          {/* Search & Category Filter Row */}
          <div className="mt-3.5 flex flex-col gap-2.5 sm:flex-row sm:items-center">
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('shellPower.shortcuts.searchPlaceholder')}
                className="h-8 pl-8 pr-7 text-xs"
                data-testid="shortcuts-search-input"
              />
              {search && (
                <button
                  type="button"
                  onClick={() => setSearch('')}
                  aria-label={t('common.clear')}
                  className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground cursor-pointer"
                >
                  <X className="size-3" />
                </button>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-1" role="tablist">
              {(['all', 'navigation', 'cloudDocs', 'bitable', 'previews'] as const).map((cat) => {
                const isActive = activeCategory === cat
                return (
                  <button
                    key={cat}
                    type="button"
                    role="tab"
                    aria-selected={isActive}
                    onClick={() => setActiveCategory(cat)}
                    className={cn(
                      'rounded-md px-2.5 py-1 text-xs font-medium transition-colors cursor-pointer',
                      isActive
                        ? 'bg-primary text-primary-foreground shadow-2xs'
                        : 'text-muted-foreground hover:bg-accent hover:text-accent-foreground',
                    )}
                  >
                    {t(`shellPower.shortcuts.categories.${cat}`)}
                  </button>
                )
              })}
            </div>
          </div>
        </DialogHeader>

        <ScrollArea className="max-h-[55dvh] min-h-0 flex-1">
          <div className="p-5">
            {groupedItems.length === 0 ? (
              <div className="py-10 text-center text-sm text-muted-foreground">
                {t('shellPower.shortcuts.noMatches')}
              </div>
            ) : (
              <div className="grid gap-5 md:grid-cols-2">
                {groupedItems.map((group) => {
                  const Icon = group.icon
                  return (
                    <section key={group.id} className="space-y-2">
                      <div className="flex items-center gap-1.5 text-xs font-semibold text-foreground">
                        <Icon className="size-3.5 text-primary" />
                        <span>{t(group.labelKey)}</span>
                      </div>
                      <div className="divide-y divide-border/60 rounded-xl border bg-card/60">
                        {group.items.map((item) => (
                          <div
                            key={item.id}
                            className="flex items-center justify-between gap-3 px-3 py-2 text-xs"
                          >
                            <span className="min-w-0 flex-1 text-foreground/90">
                              {t(item.labelKey)}
                            </span>
                            <div className="flex shrink-0 items-center gap-1">
                              {item.combos.map((chord, chordIdx) => (
                                <React.Fragment key={chordIdx}>
                                  {chordIdx > 0 && (
                                    <span className="px-0.5 text-[10px] text-muted-foreground">/</span>
                                  )}
                                  <span className="inline-flex items-center gap-0.5">
                                    {chord.map((tok, tokIdx) => (
                                      <React.Fragment key={tokIdx}>
                                        {tokIdx > 0 && (
                                          <span className="text-[10px] text-muted-foreground">+</span>
                                        )}
                                        <KeyCap label={formatToken(tok)} />
                                      </React.Fragment>
                                    ))}
                                  </span>
                                </React.Fragment>
                              ))}
                            </div>
                          </div>
                        ))}
                      </div>
                    </section>
                  )
                })}
              </div>
            )}
          </div>
        </ScrollArea>

        <div className="flex items-center justify-between gap-2 border-t bg-muted/30 px-5 py-2.5 text-[11px] text-muted-foreground">
          <span className="flex items-center gap-1.5">
            <Columns2 className="size-3.5 text-primary/70" />
            <span>{t('shellPower.shortcuts.hintFooter', { key: modSlashDisplay })}</span>
          </span>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** Alias matching Phase 2 layout wiring name. */
export const KeyboardShortcutsDialog = KeyboardShortcutsModal
