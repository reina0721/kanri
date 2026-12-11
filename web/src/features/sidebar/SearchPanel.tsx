import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { SearchSnippet } from '@/features/search/SearchSnippet'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import { useDebounce } from '@/lib/useDebounce'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery } from '@tanstack/react-query'
import { File, FileText, Folder, Loader2, Search } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

function computeUpdatedAfterIso(range: '' | '7d' | '30d'): string | undefined {
  if (!range) return undefined
  const days = range === '7d' ? 7 : 30
  return new Date(Date.now() - days * 86400 * 1000).toISOString()
}

export function SearchPanel() {
  const { t } = useTranslation('kanri')
  const spaces = useSpacesStore((s) => s.spaces)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const debounceMs = useSiteConfigStore((s) => s.config.portal.searchDebounceMs || 250)
  const navigate = useNavigate()

  const [query, setQuery] = useState('')
  const [scopeAll, setScopeAll] = useState(false)
  const [kindFilter, setKindFilter] = useState<'all' | 'file' | 'folder'>('all')
  const [mimeFilter, setMimeFilter] = useState('')
  const [timeRange, setTimeRange] = useState<'' | '7d' | '30d'>('')
  const [page, setPage] = useState(1)

  const debouncedQuery = useDebounce(query, debounceMs)
  const trimmedQuery = debouncedQuery.trim()
  const updatedAfter = useMemo(() => computeUpdatedAfterIso(timeRange), [timeRange])

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  const searchQ = useQuery({
    queryKey: [
      'library-search',
      trimmedQuery,
      scopeAll ? 'all' : activeSpaceId || '',
      kindFilter,
      mimeFilter,
      timeRange,
      page,
    ],
    queryFn: ({ signal }) =>
      bookmarksAPI.searchLibraryNodes({
        q: trimmedQuery,
        spaceId: scopeAll ? undefined : activeSpaceId || undefined,
        kind: kindFilter === 'all' ? undefined : kindFilter,
        mime: mimeFilter || undefined,
        updatedAfter,
        page,
        pageSize: 20,
        signal,
      }),
    enabled: Boolean(trimmedQuery),
    staleTime: 15_000,
  })

  const loading = searchQ.isFetching
  const searched = Boolean(trimmedQuery)
  const results = searchQ.data?.items ?? []
  const pageMeta = searchQ.data?.page

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
  }

  return (
    <div className="space-y-3 p-3">
      <form onSubmit={handleSubmit} className="space-y-2">
        <div className="relative">
          <Search className="text-muted-foreground pointer-events-none absolute left-2.5 top-2.5 size-4" />
          <Input
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setPage(1)
            }}
            placeholder={t('search.placeholder')}
            className="pl-8 text-sm"
            data-testid="sidebar-search-input"
          />
        </div>
        <div className="flex flex-wrap items-center justify-between gap-1.5 text-xs">
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => setScopeAll(false)}
              className={`rounded px-2 py-0.5 ${!scopeAll ? 'bg-primary/15 text-primary font-medium' : 'text-muted-foreground hover:bg-muted-surface'}`}
            >
              {t('search.inCurrentSpace')}
            </button>
            <button
              type="button"
              onClick={() => setScopeAll(true)}
              className={`rounded px-2 py-0.5 ${scopeAll ? 'bg-primary/15 text-primary font-medium' : 'text-muted-foreground hover:bg-muted-surface'}`}
            >
              {t('search.allSpaces')}
            </button>
          </div>
          <div className="flex items-center gap-1 text-[11px]">
            {(['all', 'file', 'folder'] as const).map((k) => (
              <button
                key={k}
                type="button"
                onClick={() => setKindFilter(k)}
                className={`rounded px-1.5 py-0.5 ${
                  kindFilter === k
                    ? 'bg-secondary text-secondary-foreground font-medium'
                    : 'text-muted-foreground hover:bg-muted-surface'
                }`}
              >
                {k === 'all'
                  ? t('commandPalette.filterAllKinds')
                  : k === 'file'
                    ? t('commandPalette.filterFiles')
                    : t('commandPalette.filterFolders')}
              </button>
            ))}
          </div>
        </div>
        <div className="grid grid-cols-2 gap-1.5 text-[11px]">
          <select
            value={mimeFilter}
            onChange={(e) => {
              setMimeFilter(e.target.value)
              setPage(1)
            }}
            className="h-7 rounded border border-input bg-background px-1.5 text-[11px]"
            aria-label={t('search.filterTypeLabel')}
          >
            <option value="">{t('search.filterTypeAll')}</option>
            <option value="text/markdown">Markdown</option>
            <option value="application/pdf">PDF</option>
            <option value="image/">{t('search.filterTypeImages')}</option>
          </select>
          <select
            value={timeRange}
            onChange={(e) => {
              setTimeRange(e.target.value as '' | '7d' | '30d')
              setPage(1)
            }}
            className="h-7 rounded border border-input bg-background px-1.5 text-[11px]"
            aria-label={t('search.filterTimeLabel')}
          >
            <option value="">{t('search.filterTimeAny')}</option>
            <option value="7d">{t('search.filterTime7d')}</option>
            <option value="30d">{t('search.filterTime30d')}</option>
          </select>
        </div>
      </form>

      {loading ? (
        <div className="flex justify-center py-6">
          <Loader2 className="size-4 animate-spin text-muted-foreground" />
        </div>
      ) : !searched ? (
        <p className="text-xs text-muted-foreground">{t('search.hint')}</p>
      ) : results.length === 0 ? (
        <p className="py-4 text-center text-xs text-muted-foreground">
          {t('search.noResults')}
        </p>
      ) : (
        <div className="space-y-1">
          {results.map((item) => (
            <button
              key={`${item.spaceId}-${item.nodeId}`}
              type="button"
              onClick={() => {
                setActiveSpaceId(item.spaceId)
                navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
              }}
              className="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted-surface/70"
            >
              {item.kind === 'folder' ? (
                <Folder className="size-4 shrink-0 mt-0.5 text-amber-500" />
              ) : item.name.toLowerCase().endsWith('.md') ? (
                <FileText className="size-4 shrink-0 mt-0.5 text-primary" />
              ) : (
                <File className="size-4 shrink-0 mt-0.5 text-muted-foreground" />
              )}
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">{item.name}</p>
                {item.path && (
                  <p className="truncate font-mono text-[10px] text-muted-foreground">
                    {item.path}
                  </p>
                )}
                <SearchSnippet snippet={item.snippet} query={trimmedQuery} />
                <div className="flex flex-wrap items-center gap-1 text-[11px] text-muted-foreground">
                  {scopeAll && spacesById[item.spaceId] && (
                    <span>{spacesById[item.spaceId]}</span>
                  )}
                  {item.tags?.slice(0, 2).map((tag) => (
                    <span key={tag} className="rounded bg-muted px-1">
                      #{tag}
                    </span>
                  ))}
                </div>
              </div>
            </button>
          ))}
          {(page > 1 || pageMeta?.hasMore) && (
            <div className="flex items-center justify-between pt-2 text-xs">
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                disabled={page <= 1 || loading}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                {t('search.prevPage')}
              </Button>
              <span className="font-mono text-[11px] text-muted-foreground">#{page}</span>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 text-xs"
                disabled={!pageMeta?.hasMore || loading}
                onClick={() => setPage((p) => p + 1)}
              >
                {t('search.nextPage')}
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
