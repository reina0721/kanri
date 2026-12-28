'use client'

import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type MouseEvent as ReactMouseEvent,
} from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  FolderKanban,
  Home,
  Loader2,
  MessageSquarePlus,
  Moon,
  Settings,
  Star,
} from 'lucide-react'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { workspaceAPI, type SpaceNode } from '@/lib/api'
import { localSearchIndex, type LocalSearchHit } from '@/lib/search/localSearchIndex'
import { isSidePeekEnabled, openInSidePeekIfEnabled } from '@/features/shell-power/sidePeekStore'
import { useWorkspaceTabsStore, type SplitMeta } from '@/features/shell-power/tabsStore'
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { FileSuiteIcon, stripSuiteExtension } from './FileSuiteIcon'

type SelectOpenMode = 'default' | 'split' | 'peek'

interface MergedCommandHit {
  key: string
  entryType: 'node' | 'space'
  spaceId: string
  spaceName?: string
  spaceKind?: 'team' | 'personal'
  nodeId?: string
  name: string
  kind: string
  mimeType?: string
  highlightSnippet?: string
}

export function CommandPalette() {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const { siteConfig } = useBootstrap()
  const open = useWorkspaceUiStore((s) => s.commandPaletteOpen)
  const setOpen = useWorkspaceUiStore((s) => s.setCommandPaletteOpen)
  const spaces = useWorkspaceUiStore((s) => s.spacesCache)
  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)
  const openFeedback = useWorkspaceUiStore((s) => s.openFeedback)
  const themeMode = useWorkspaceUiStore((s) => s.themeMode)
  const setThemeMode = useWorkspaceUiStore((s) => s.setThemeMode)

  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [scopeAll, setScopeAll] = useState(true)
  const [kindFilter, setKindFilter] = useState<'all' | 'file' | 'folder'>('all')
  const [timeFilter, setTimeFilter] = useState<'' | '7d' | '30d'>('')

  const openModeRef = useRef<SelectOpenMode>('default')
  const sidePeekEnabled = isSidePeekEnabled(siteConfig)
  const trimmedQuery = query.trim()

  // Keep spaces indexed in localSearchIndex
  useEffect(() => {
    if (spaces.length > 0) {
      localSearchIndex.upsertSpaces(spaces)
    }
  }, [spaces])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setOpen(!useWorkspaceUiStore.getState().commandPaletteOpen)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [setOpen])

  // Tier 2 server full-text search debounce (150ms)
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedQuery(trimmedQuery), 150)
    return () => window.clearTimeout(timer)
  }, [trimmedQuery])

  useEffect(() => {
    if (!open) {
      setQuery('')
      setDebouncedQuery('')
      openModeRef.current = 'default'
    }
  }, [open])

  const updatedAfterMs = useMemo(() => {
    if (timeFilter === '7d') return Date.now() - 7 * 86400_000
    if (timeFilter === '30d') return Date.now() - 30 * 86400_000
    return undefined
  }, [timeFilter])

  const updatedAfter = updatedAfterMs ? new Date(updatedAfterMs).toISOString() : undefined

  // Tier 1: 0ms debounce, <0.8ms synchronous 5-locale minisearch lookup
  const localHits: LocalSearchHit[] = useMemo(() => {
    if (!open || trimmedQuery.length === 0) return []
    return localSearchIndex.search(trimmedQuery, 15, {
      spaceId: scopeAll ? undefined : (activeSpaceId ?? undefined),
      kind: kindFilter,
      updatedAfterMs,
      includeSpaces: kindFilter === 'all' && !timeFilter,
    })
  }, [open, trimmedQuery, scopeAll, activeSpaceId, kindFilter, updatedAfterMs, timeFilter])

  // Tier 2: 150ms debounced server-side full-text snippet search with keepPreviousData
  const searchQuery = useQuery({
    queryKey: [
      'command-search',
      debouncedQuery,
      scopeAll ? 'all' : activeSpaceId,
      kindFilter,
      timeFilter,
    ],
    queryFn: ({ signal }) =>
      workspaceAPI.searchLibraryNodes({
        q: debouncedQuery,
        spaceId: scopeAll ? undefined : (activeSpaceId ?? undefined),
        kind: kindFilter === 'all' ? undefined : kindFilter,
        updatedAfter,
        pageSize: 15,
        signal,
      }),
    enabled: open && debouncedQuery.length > 0,
    placeholderData: keepPreviousData,
  })

  // Feed server hits back into localSearchIndex for instant repeat recall
  useEffect(() => {
    const serverItems = searchQuery.data?.items
    if (!serverItems || serverItems.length === 0) return
    const grouped = new Map<string, { spaceName: string; nodes: SpaceNode[] }>()
    for (const item of serverItems) {
      let bucket = grouped.get(item.spaceId)
      if (!bucket) {
        bucket = { spaceName: item.spaceName ?? '', nodes: [] }
        grouped.set(item.spaceId, bucket)
      }
      bucket.nodes.push(item)
    }
    grouped.forEach(({ spaceName, nodes }, sid) => {
      localSearchIndex.upsertNodes(sid, spaceName, nodes)
    })
  }, [searchQuery.data?.items])

  // Merge Tier 1 instant local hits with Tier 2 server full-text snippet hits
  const mergedResults = useMemo<MergedCommandHit[]>(() => {
    if (trimmedQuery.length === 0) return []
    const serverItems = debouncedQuery.length > 0 ? (searchQuery.data?.items ?? []) : []
    const serverByKey = new Map<string, SpaceNode>()
    for (const item of serverItems) {
      serverByKey.set(`${item.spaceId}:${item.nodeId}`, item)
    }

    const seen = new Set<string>()
    const merged: MergedCommandHit[] = []

    for (const hit of localHits) {
      const key =
        hit.entryType === 'space' ? `space:${hit.spaceId}` : `${hit.spaceId}:${hit.nodeId}`
      if (seen.has(key)) continue
      seen.add(key)
      const serverMatch = hit.entryType === 'node' ? serverByKey.get(key) : undefined
      merged.push({
        key,
        entryType: hit.entryType,
        spaceId: hit.spaceId,
        spaceName: serverMatch?.spaceName || hit.spaceName,
        spaceKind: hit.spaceKind,
        nodeId: hit.nodeId,
        name: serverMatch?.name || hit.name,
        kind: serverMatch?.kind || hit.kind,
        mimeType: serverMatch?.mimeType || hit.mimeType,
        highlightSnippet: serverMatch?.highlightSnippet,
      })
    }

    for (const item of serverItems) {
      const key = `${item.spaceId}:${item.nodeId}`
      if (seen.has(key)) continue
      seen.add(key)
      merged.push({
        key,
        entryType: 'node',
        spaceId: item.spaceId,
        spaceName: item.spaceName,
        nodeId: item.nodeId,
        name: item.name,
        kind: item.kind,
        mimeType: item.mimeType,
        highlightSnippet: item.highlightSnippet,
      })
    }

    return merged
  }, [trimmedQuery, debouncedQuery, localHits, searchQuery.data?.items])

  const bookmarksQuery = useQuery({
    queryKey: ['bookmarks'],
    queryFn: ({ signal }) => workspaceAPI.listBookmarks(signal),
    enabled: open && trimmedQuery.length === 0,
    staleTime: 30_000,
  })

  const runAndClose = (fn: () => void) => {
    setOpen(false)
    fn()
    openModeRef.current = 'default'
  }

  const openHrefWithMode = (href: string, meta?: SplitMeta) => {
    const mode = openModeRef.current
    openModeRef.current = 'default'
    setOpen(false)

    if (mode === 'split') {
      useWorkspaceTabsStore.getState().openInSplit(href, meta)
      return
    }

    if (mode === 'peek' && sidePeekEnabled) {
      if (meta?.spaceId && meta?.nodeId) {
        openInSidePeekIfEnabled({
          spaceId: meta.spaceId,
          nodeId: meta.nodeId,
          title: meta.title,
          siteConfig,
          onFallbackNavigate: (fallback) => router.push(fallback),
        })
      } else {
        openInSidePeekIfEnabled({
          kind: 'route',
          path: href,
          title: meta?.title,
          siteConfig,
          onFallbackNavigate: (fallback) => router.push(fallback),
        })
      }
      return
    }

    router.push(href)
  }

  const handleCommandKeyDownCapture = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
    if (e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey && sidePeekEnabled) {
      openModeRef.current = 'peek'
    } else if (e.altKey && !e.shiftKey && !e.ctrlKey && !e.metaKey) {
      openModeRef.current = 'split'
    } else {
      openModeRef.current = 'default'
    }
  }

  const handleCommandClickCapture = (e: ReactMouseEvent<HTMLDivElement>) => {
    if (e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey && sidePeekEnabled) {
      openModeRef.current = 'peek'
    } else if (e.altKey && !e.shiftKey && !e.ctrlKey && !e.metaKey) {
      openModeRef.current = 'split'
    } else {
      openModeRef.current = 'default'
    }
  }

  const bookmarks = bookmarksQuery.data ?? []
  const feedbackEnabled = Boolean(siteConfig.feedback.enabled || siteConfig.features.feedbackEnabled)
  const isSearchingServer = trimmedQuery.length > 0 && (searchQuery.isFetching || debouncedQuery !== trimmedQuery)

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent
        hideClose
        className="overflow-hidden p-0 sm:max-w-xl"
        data-testid="command-palette-dialog"
      >
        <DialogTitle className="sr-only">{t('shell.rail.search')}</DialogTitle>
        <Command
          shouldFilter={trimmedQuery.length === 0}
          onKeyDownCapture={handleCommandKeyDownCapture}
          onClickCapture={handleCommandClickCapture}
        >
          <CommandInput
            value={query}
            onValueChange={setQuery}
            placeholder={t('search.placeholder')}
          />

          {/* Compact filter strip */}
          <div className="flex flex-wrap items-center gap-1.5 border-b bg-muted/30 px-3 py-1.5 text-xs">
            <button
              type="button"
              onClick={() => setScopeAll(!scopeAll)}
              className={`rounded-md px-2 py-0.5 transition cursor-pointer ${
                !scopeAll && activeSpaceId
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-background text-muted-foreground hover:text-foreground border'
              }`}
            >
              {!scopeAll && activeSpaceId ? t('search.inCurrentSpace') : t('search.allSpaces')}
            </button>

            {(['all', 'file', 'folder'] as const).map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => setKindFilter(k)}
                className={`rounded-md px-2 py-0.5 transition cursor-pointer ${
                  kindFilter === k
                    ? 'bg-primary/15 font-medium text-primary'
                    : 'text-muted-foreground hover:text-foreground'
                }`}
              >
                {k === 'all'
                  ? t('search.filterTypeAll')
                  : k === 'file'
                    ? t('shell.createMenu.cloudDoc')
                    : t('shell.createMenu.folder')}
              </button>
            ))}

            <span className="mx-1 h-3 w-px bg-border" />

            {(['', '7d', '30d'] as const).map((tm) => (
              <button
                key={tm || 'any'}
                type="button"
                onClick={() => setTimeFilter(tm)}
                className={`rounded-md px-2 py-0.5 transition cursor-pointer ${
                  timeFilter === tm
                    ? 'bg-primary/15 font-medium text-primary'
                    : 'text-muted-foreground hover:text-foreground'
                }`}
              >
                {tm === ''
                  ? t('search.filterTimeAny')
                  : tm === '7d'
                    ? t('search.filterTime7d')
                    : t('search.filterTime30d')}
              </button>
            ))}

            {isSearchingServer && mergedResults.length > 0 && (
              <Loader2 className="ml-auto size-3.5 animate-spin text-muted-foreground" />
            )}
          </div>

          <CommandList>
            {trimmedQuery.length > 0 && mergedResults.length === 0 && isSearchingServer && (
              <div className="flex items-center justify-center py-6 text-xs text-muted-foreground">
                <Loader2 className="mr-2 size-4 animate-spin" />
                {t('common.loading')}
              </div>
            )}

            {trimmedQuery.length > 0 && mergedResults.length === 0 && !isSearchingServer && (
              <CommandEmpty>{t('search.noResults')}</CommandEmpty>
            )}

            {trimmedQuery.length > 0 && mergedResults.length > 0 && (
              <CommandGroup heading={t('nav.search')}>
                {mergedResults.map((hit) => {
                  if (hit.entryType === 'space') {
                    const href =
                      hit.spaceKind === 'personal'
                        ? '/drive'
                        : `/s/${encodeURIComponent(hit.spaceId)}`
                    return (
                      <CommandItem
                        key={hit.key}
                        value={hit.key}
                        onSelect={() => {
                          setActiveSpaceId(hit.spaceId)
                          openHrefWithMode(href, {
                            title: hit.name,
                            spaceId: hit.spaceId,
                            spaceName: hit.name,
                          })
                        }}
                      >
                        <FolderKanban className="size-4 shrink-0 text-primary" />
                        <span className="truncate font-medium">{hit.name}</span>
                      </CommandItem>
                    )
                  }

                  const displayTitle = stripSuiteExtension(hit.name)
                  const href = `/s/${encodeURIComponent(hit.spaceId)}/${encodeURIComponent(hit.nodeId!)}`
                  return (
                    <CommandItem
                      key={hit.key}
                      value={hit.key}
                      onSelect={() => {
                        setActiveSpaceId(hit.spaceId)
                        openHrefWithMode(href, {
                          title: displayTitle,
                          spaceId: hit.spaceId,
                          spaceName: hit.spaceName,
                          nodeId: hit.nodeId,
                          nodeName: hit.name,
                          nodeKind: hit.kind,
                          mimeType: hit.mimeType,
                        })
                      }}
                      className="items-start gap-2.5"
                    >
                      <FileSuiteIcon
                        name={hit.name}
                        kind={hit.kind}
                        mimeType={hit.mimeType}
                        className="mt-0.5"
                      />
                      <div className="min-w-0 flex-1">
                        <div className="truncate font-medium">{displayTitle}</div>
                        {hit.highlightSnippet && (
                          <div className="line-clamp-1 text-xs text-muted-foreground">
                            {hit.highlightSnippet.replace(/<[^>]+>/g, '')}
                          </div>
                        )}
                      </div>
                      {hit.spaceName && (
                        <span className="shrink-0 text-[11px] text-muted-foreground">
                          {hit.spaceName}
                        </span>
                      )}
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}

            {!trimmedQuery && bookmarks.length > 0 && (
              <CommandGroup heading={t('workbench.starredDocs')}>
                {bookmarks.slice(0, 5).map((fav) => {
                  const displayTitle = stripSuiteExtension(fav.nodeName)
                  const href = `/s/${encodeURIComponent(fav.spaceId)}/${encodeURIComponent(fav.nodeId)}`
                  return (
                    <CommandItem
                      key={`fav:${fav.spaceId}:${fav.nodeId}`}
                      value={`fav:${fav.spaceId}:${fav.nodeId}`}
                      onSelect={() => {
                        setActiveSpaceId(fav.spaceId)
                        openHrefWithMode(href, {
                          title: displayTitle,
                          spaceId: fav.spaceId,
                          spaceName: fav.spaceName,
                          nodeId: fav.nodeId,
                          nodeName: fav.nodeName,
                          nodeKind: fav.nodeKind,
                        })
                      }}
                    >
                      <Star className="size-4 shrink-0 text-amber-500" />
                      <span className="flex-1 truncate">{displayTitle}</span>
                      {fav.spaceName && (
                        <span className="text-[11px] text-muted-foreground">{fav.spaceName}</span>
                      )}
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}

            {!trimmedQuery && spaces.length > 0 && (
              <CommandGroup heading={t('nav.spaces')}>
                {spaces.slice(0, 6).map((sp) => {
                  const href =
                    sp.spaceKind === 'personal' ? '/drive' : `/s/${encodeURIComponent(sp.spaceId)}`
                  return (
                    <CommandItem
                      key={`space:${sp.spaceId}`}
                      value={`space:${sp.spaceId}`}
                      onSelect={() => {
                        setActiveSpaceId(sp.spaceId)
                        openHrefWithMode(href, {
                          title: sp.name,
                          spaceId: sp.spaceId,
                          spaceName: sp.name,
                        })
                      }}
                    >
                      <FolderKanban className="size-4 shrink-0 text-primary" />
                      <span className="truncate">{sp.name}</span>
                    </CommandItem>
                  )
                })}
              </CommandGroup>
            )}

            <CommandGroup heading={t('common.actions')}>
              <CommandItem
                value="go-home"
                onSelect={() => openHrefWithMode('/', { title: t('shell.rail.home') })}
              >
                <Home className="size-4 text-muted-foreground" />
                <span>{t('shell.rail.home')}</span>
              </CommandItem>
              <CommandItem
                value="go-settings"
                onSelect={() =>
                  openHrefWithMode('/settings', { title: t('shell.rail.settings') })
                }
              >
                <Settings className="size-4 text-muted-foreground" />
                <span>{t('shell.rail.settings')}</span>
              </CommandItem>
              {feedbackEnabled && (
                <CommandItem
                  value="open-feedback"
                  onSelect={() => runAndClose(() => openFeedback('submit'))}
                >
                  <MessageSquarePlus className="size-4 text-muted-foreground" />
                  <span>{t('shell.rail.feedback')}</span>
                </CommandItem>
              )}
              <CommandItem
                value="toggle-theme"
                onSelect={() =>
                  runAndClose(() => setThemeMode(themeMode === 'dark' ? 'light' : 'dark'))
                }
              >
                <Moon className="size-4 text-muted-foreground" />
                <span>{t('shell.theme.' + (themeMode === 'dark' ? 'light' : 'dark'))}</span>
              </CommandItem>
            </CommandGroup>
          </CommandList>

          {/* Keyboard shortcut hint footer */}
          <div
            data-testid="command-palette-hints"
            className="flex flex-wrap items-center justify-between gap-2 border-t bg-muted/25 px-3 py-2 text-[11px] text-muted-foreground"
          >
            <div className="flex flex-wrap items-center gap-3">
              <span className="inline-flex items-center gap-1">
                <kbd className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                  ↵
                </kbd>
                <span>{t('common.open', 'Open')}</span>
              </span>
              <span className="inline-flex items-center gap-1">
                <kbd className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                  Alt+↵
                </kbd>
                <span>{t('shellPower.tabs.openInSplit')}</span>
              </span>
              {sidePeekEnabled && (
                <span className="inline-flex items-center gap-1">
                  <kbd className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                    Shift+↵
                  </kbd>
                  <span>{t('shellPower.sidePeek.open', 'Side Peek')}</span>
                </span>
              )}
            </div>
            <span className="inline-flex items-center gap-1">
              <kbd className="rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                Esc
              </kbd>
              <span>{t('common.close', 'Close')}</span>
            </span>
          </div>
        </Command>
      </DialogContent>
    </Dialog>
  )
}
