import { Dialog, DialogContent, DialogTitle } from '@kanri/design-system/office'
import { useDesignModeStore } from '@/features/designtoggle/designmode'
import { SearchSnippet } from '@/features/search/SearchSnippet'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import { useDebounce } from '@/lib/useDebounce'
import { useDrawersStore } from '@/stores/drawers'
import { useFavoritesStore } from '@/stores/favorites'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery } from '@tanstack/react-query'
import { Command } from 'cmdk'
import {
  File,
  FileText,
  Folder,
  FolderKanban,
  Home,
  Loader2,
  MessageSquarePlus,
  Moon,
  Search,
  Settings,
  Star,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

interface CommandPaletteProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function CommandPalette({ open, onOpenChange }: CommandPaletteProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()

  const spaces = useSpacesStore((s) => s.spaces)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const favorites = useFavoritesStore((s) => s.items)
  const debounceMs = useSiteConfigStore((s) => s.config.portal.searchDebounceMs || 250)
  const feedbackEnabled = useSiteConfigStore((s) =>
    Boolean(s.config.features.feedbackEnabled ?? s.config.feedback?.enabled),
  )
  const openFeedback = useDrawersStore((s) => s.openFeedback)
  const designMode = useDesignModeStore((s) => s.mode)
  const setDesignMode = useDesignModeStore((s) => s.setMode)

  const [query, setQuery] = useState('')
  const [scopeAll, setScopeAll] = useState(true)
  const [kindFilter, setKindFilter] = useState<'all' | 'file' | 'folder'>('all')
  const [mimeFilter, setMimeFilter] = useState('')

  const debouncedQuery = useDebounce(query, debounceMs)
  const trimmedQuery = debouncedQuery.trim()

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  useEffect(() => {
    if (!open) {
      setQuery('')
      setMimeFilter('')
    }
  }, [open])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        const target = e.target as HTMLElement | null
        if (target?.closest('.cm-editor, .tiptap-wiki-editor, .ProseMirror')) {
          return
        }
        e.preventDefault()
        onOpenChange(!open)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, onOpenChange])

  const searchQ = useQuery({
    queryKey: [
      'command-palette-search',
      trimmedQuery,
      scopeAll ? 'all' : activeSpaceId || '',
      kindFilter,
      mimeFilter,
    ],
    queryFn: ({ signal }) =>
      bookmarksAPI.searchLibraryNodes({
        q: trimmedQuery,
        spaceId: scopeAll ? undefined : activeSpaceId || undefined,
        kind: kindFilter === 'all' ? undefined : kindFilter,
        mimePrefix: mimeFilter || undefined,
        page: 1,
        pageSize: 20,
        signal,
      }),
    enabled: open && Boolean(trimmedQuery),
    staleTime: 15_000,
  })

  const loading = searchQ.isFetching
  const results = trimmedQuery ? (searchQ.data?.items ?? []) : []

  const runAndClose = (fn: () => void) => {
    onOpenChange(false)
    fn()
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-w-xl p-0 overflow-hidden gap-0"
        data-testid="command-palette"
      >
        <DialogTitle className="sr-only">{t('commandPalette.trigger')}</DialogTitle>
        <Command shouldFilter={false} className="flex flex-col bg-popover text-popover-foreground">
          <div className="flex items-center border-b px-3">
            <Search className="mr-2 size-4 shrink-0 text-muted-foreground" />
            <Command.Input
              value={query}
              onValueChange={setQuery}
              placeholder={t('commandPalette.placeholder')}
              className="flex h-11 w-full bg-transparent py-3 text-sm outline-none placeholder:text-muted-foreground"
              autoFocus
            />
            {loading && <Loader2 className="size-4 animate-spin text-muted-foreground" />}
          </div>

          {/* Filter pills */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-1.5 text-[11px]">
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => setScopeAll(true)}
                className={`rounded px-2 py-0.5 ${
                  scopeAll ? 'bg-primary text-primary-foreground font-medium' : 'text-muted-foreground hover:bg-muted'
                }`}
              >
                {t('search.allSpaces')}
              </button>
              {activeSpaceId && (
                <button
                  type="button"
                  onClick={() => setScopeAll(false)}
                  className={`rounded px-2 py-0.5 ${
                    !scopeAll ? 'bg-primary text-primary-foreground font-medium' : 'text-muted-foreground hover:bg-muted'
                  }`}
                >
                  {t('search.inCurrentSpace')}
                </button>
              )}
            </div>
            <div className="flex items-center gap-1">
              {(['all', 'file', 'folder'] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  onClick={() => setKindFilter(k)}
                  className={`rounded px-2 py-0.5 ${
                    kindFilter === k
                      ? 'bg-secondary text-secondary-foreground font-medium'
                      : 'text-muted-foreground hover:bg-muted'
                  }`}
                >
                  {k === 'all'
                    ? t('commandPalette.filterAllKinds')
                    : k === 'file'
                      ? t('commandPalette.filterFiles')
                      : t('commandPalette.filterFolders')}
                </button>
              ))}
              <select
                value={mimeFilter}
                onChange={(e) => setMimeFilter(e.target.value)}
                className="h-6 rounded border border-input bg-background px-1.5 text-[11px]"
                aria-label={t('search.filterTypeLabel')}
              >
                <option value="">{t('search.filterTypeAll')}</option>
                <option value="text/markdown">Markdown</option>
                <option value="application/pdf">PDF</option>
                <option value="image/">{t('search.filterTypeImages')}</option>
              </select>
            </div>
          </div>

          <Command.List className="max-h-96 overflow-y-auto p-2 custom-scrollbar">
            {query.trim() && !loading && results.length === 0 && (
              <div className="py-8 text-center text-xs text-muted-foreground">
                {t('commandPalette.empty')}
              </div>
            )}

            {results.length > 0 && (
              <Command.Group
                heading={t('commandPalette.filesGroup')}
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"
              >
                {results.map((item) => (
                  <Command.Item
                    key={`${item.spaceId}:${item.nodeId}`}
                    value={`${item.spaceId}:${item.nodeId}`}
                    onSelect={() =>
                      runAndClose(() => {
                        setActiveSpaceId(item.spaceId)
                        const qs =
                          item.kind === 'file' && trimmedQuery
                            ? `?q=${encodeURIComponent(trimmedQuery)}`
                            : ''
                        navigate(`/s/${item.spaceId}/node/${item.nodeId}${qs}`)
                      })
                    }
                    className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
                  >
                    {item.kind === 'folder' ? (
                      <Folder className="size-4 shrink-0 text-amber-500" />
                    ) : item.name.toLowerCase().endsWith('.md') ? (
                      <FileText className="size-4 shrink-0 text-primary" />
                    ) : (
                      <File className="size-4 shrink-0 text-muted-foreground" />
                    )}
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate font-medium">{item.name}</span>
                        {item.tags?.slice(0, 2).map((tag) => (
                          <button
                            key={tag}
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              runAndClose(() => navigate(`/tags?tag=${encodeURIComponent(tag)}`))
                            }}
                            className="rounded-full bg-muted px-1.5 py-0.2 text-[10px] text-muted-foreground hover:bg-primary/15 hover:text-primary transition-colors"
                          >
                            #{tag}
                          </button>
                        ))}
                      </div>
                      <SearchSnippet snippet={item.snippet} query={trimmedQuery} />
                      {(spacesById[item.spaceId] || item.path) && (
                        <p className="truncate text-[11px] text-muted-foreground">
                          {spacesById[item.spaceId]}
                          {item.path ? ` · ${item.path}` : ''}
                        </p>
                      )}
                    </div>
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            {!query.trim() && favorites.length > 0 && (
              <Command.Group
                heading={t('commandPalette.starredGroup')}
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"
              >
                {favorites.slice(0, 5).map((fav) => (
                  <Command.Item
                    key={`fav:${fav.spaceId}:${fav.nodeId}`}
                    value={`fav:${fav.spaceId}:${fav.nodeId}`}
                    onSelect={() =>
                      runAndClose(() => {
                        setActiveSpaceId(fav.spaceId)
                        navigate(`/s/${fav.spaceId}/node/${fav.nodeId}`)
                      })
                    }
                    className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
                  >
                    <Star className="size-4 shrink-0 text-amber-500" />
                    <span className="truncate flex-1">{fav.nodeName}</span>
                    {fav.spaceName && (
                      <span className="text-[11px] text-muted-foreground">{fav.spaceName}</span>
                    )}
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            {!query.trim() && spaces.length > 0 && (
              <Command.Group
                heading={t('commandPalette.spacesGroup')}
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"
              >
                {spaces.slice(0, 6).map((sp) => (
                  <Command.Item
                    key={`space:${sp.spaceId}`}
                    value={`space:${sp.spaceId}`}
                    onSelect={() =>
                      runAndClose(() => {
                        setActiveSpaceId(sp.spaceId)
                        navigate(`/s/${sp.spaceId}`)
                      })
                    }
                    className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
                  >
                    <FolderKanban className="size-4 shrink-0 text-primary" />
                    <span className="truncate">{sp.name}</span>
                  </Command.Item>
                ))}
              </Command.Group>
            )}

            <Command.Group
              heading={t('commandPalette.actionsGroup')}
              className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-[11px] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:text-muted-foreground"
            >
              <Command.Item
                value="action-home"
                onSelect={() => runAndClose(() => navigate('/'))}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
              >
                <Home className="size-4 text-muted-foreground" />
                <span>{t('commandPalette.goHome')}</span>
              </Command.Item>
              <Command.Item
                value="action-settings"
                onSelect={() => runAndClose(() => navigate('/settings'))}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
              >
                <Settings className="size-4 text-muted-foreground" />
                <span>{t('commandPalette.goSettings')}</span>
              </Command.Item>
              {feedbackEnabled && (
                <Command.Item
                  value="action-feedback"
                  onSelect={() => runAndClose(() => openFeedback('submit'))}
                  className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
                >
                  <MessageSquarePlus className="size-4 text-muted-foreground" />
                  <span>{t('feedback.drawerTitle')}</span>
                </Command.Item>
              )}
              <Command.Item
                value="action-theme"
                onSelect={() =>
                  runAndClose(() => {
                    const isDark =
                      designMode === 'dark' ||
                      (designMode === 'system' &&
                        window.matchMedia?.('(prefers-color-scheme: dark)').matches)
                    setDesignMode(isDark ? 'light' : 'dark', true)
                  })
                }
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-sm aria-selected:bg-accent"
              >
                <Moon className="size-4 text-muted-foreground" />
                <span>{t('commandPalette.toggleTheme')}</span>
              </Command.Item>
            </Command.Group>
          </Command.List>
        </Command>
      </DialogContent>
    </Dialog>
  )
}
