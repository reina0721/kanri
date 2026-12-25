import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { SearchSnippet } from '@/features/search/SearchSnippet'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import * as recentAPI from '@/lib/api/recent'
import type { SpaceNode, TagFacetItem } from '@kanri/contracts-sdk'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useDebounce } from '@/lib/useDebounce'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, File, FileText, Folder, Loader2, Search, Tag, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useSearchParams } from 'react-router'

export function TagsSummaryView() {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const spaces = useSpacesStore((s) => s.spaces)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)

  const selectedTag = searchParams.get('tag')?.trim() || ''
  const [tagFilter, setTagFilter] = useState('')
  const [page, setPage] = useState(1)
  const debouncedTagFilter = useDebounce(tagFilter, 200)

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  const tagsQ = useQuery<TagFacetItem[]>({
    queryKey: ['all-tags', debouncedTagFilter.trim()],
    queryFn: ({ signal }) =>
      recentAPI.listTags({
        q: debouncedTagFilter.trim() || undefined,
        limit: 200,
        signal,
      }),
    staleTime: 30_000,
  })

  const nodesQ = useQuery({
    queryKey: ['tags-search-nodes', selectedTag, page],
    queryFn: ({ signal }) =>
      bookmarksAPI.searchLibraryNodes({
        tags: selectedTag,
        page,
        pageSize: 20,
        signal,
      }),
    enabled: Boolean(selectedTag),
    staleTime: 15_000,
  })

  const tags = tagsQ.data ?? []
  const items: SpaceNode[] = selectedTag ? (nodesQ.data?.items ?? []) : []
  const pageMeta = nodesQ.data?.page

  const selectTag = (tag: string) => {
    setPage(1)
    if (tag === selectedTag) {
      setSearchParams({})
    } else {
      setSearchParams({ tag })
    }
  }

  const openNode = (item: SpaceNode) => {
    setActiveSpaceId(item.spaceId)
    navigate(`/s/${item.spaceId}/node/${item.nodeId}`)
  }

  return (
    <div className="mx-auto w-full max-w-5xl space-y-6 px-4 py-6 sm:px-8" data-testid="tags-summary-view">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Tag className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">{t('tagsView.title')}</h1>
          </div>
          <p className="text-sm text-muted-foreground">{t('tagsView.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" onClick={() => navigate('/')} className="gap-1.5">
          <ArrowLeft className="size-3.5" />
          <span>{t('workbench.home')}</span>
        </Button>
      </div>

      {/* Tag Cloud Section */}
      <section className="space-y-3 rounded-xl border bg-card p-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold">{t('tagsView.allTagsHeading')}</h2>
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" />
            <Input
              value={tagFilter}
              onChange={(e) => setTagFilter(e.target.value)}
              placeholder={t('tagsView.filterTagsPlaceholder')}
              className="h-8 pl-8 pr-7 text-xs"
              data-testid="tags-filter-input"
            />
            {tagFilter && (
              <button
                type="button"
                onClick={() => setTagFilter('')}
                aria-label={t('search.clearFilters')}
                className="absolute right-2 top-2 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>
        </div>

        {tagsQ.isLoading ? (
          <div className="flex items-center justify-center py-8 text-muted-foreground">
            <Loader2 className="size-5 animate-spin" />
          </div>
        ) : tags.length === 0 ? (
          <p className="py-6 text-center text-xs text-muted-foreground">{t('tagsView.noTags')}</p>
        ) : (
          <div className="flex flex-wrap gap-2" data-testid="tags-cloud">
            {tags.map((item) => {
              const active = selectedTag === item.tag
              return (
                <button
                  key={item.tag}
                  type="button"
                  onClick={() => selectTag(item.tag)}
                  data-testid={`tag-cloud-chip-${item.tag}`}
                  className={`inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors ${
                    active
                      ? 'border-primary bg-primary text-primary-foreground'
                      : 'border-border bg-muted/40 text-foreground hover:border-primary/50 hover:bg-primary/10'
                  }`}
                >
                  <span>#{item.tag}</span>
                  <span
                    className={`rounded-full px-1.5 py-0.2 text-[10px] tabular-nums ${
                      active
                        ? 'bg-primary-foreground/20 text-primary-foreground'
                        : 'bg-background text-muted-foreground'
                    }`}
                  >
                    {item.count}
                  </span>
                </button>
              )
            })}
          </div>
        )}
      </section>

      {/* Tagged Items Results */}
      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-sm font-semibold">
            {selectedTag
              ? t('tagsView.resultsHeading', { tag: selectedTag })
              : t('tagsView.selectPrompt')}
          </h2>
          {selectedTag && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1 text-xs"
              onClick={() => {
                setPage(1)
                setSearchParams({})
              }}
            >
              <X className="size-3" />
              <span>{t('search.clearFilters')}</span>
            </Button>
          )}
        </div>

        {!selectedTag ? (
          <div className="rounded-xl border border-dashed py-12 text-center text-xs text-muted-foreground">
            {t('tagsView.selectPrompt')}
          </div>
        ) : nodesQ.isFetching ? (
          <div className="flex justify-center py-10 text-muted-foreground">
            <Loader2 className="size-5 animate-spin" />
          </div>
        ) : items.length === 0 ? (
          <div className="rounded-xl border border-dashed py-12 text-center text-xs text-muted-foreground">
            {t('tagsView.noMatchingItems')}
          </div>
        ) : (
          <div className="space-y-3">
            <div className="divide-y overflow-hidden rounded-xl border bg-card">
              {items.map((item) => (
                <div
                  key={`${item.spaceId}:${item.nodeId}`}
                  role="button"
                  tabIndex={0}
                  onClick={() => openNode(item)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      openNode(item)
                    }
                  }}
                  data-testid={`tag-result-${item.nodeId}`}
                  className="flex cursor-pointer items-start justify-between gap-3 px-4 py-3 transition-colors hover:bg-muted-surface/50"
                >
                  <div className="flex min-w-0 items-start gap-2.5">
                    {item.kind === 'folder' ? (
                      <Folder className="mt-0.5 size-4 shrink-0 text-amber-500" />
                    ) : item.name.toLowerCase().endsWith('.md') ? (
                      <FileText className="mt-0.5 size-4 shrink-0 text-primary" />
                    ) : (
                      <File className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                    )}
                    <div className="min-w-0 space-y-0.5">
                      <p className="truncate text-sm font-medium">{item.name}</p>
                      <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                        {spacesById[item.spaceId] && (
                          <span className="rounded bg-muted px-1.5 py-0.5 text-[11px]">
                            {spacesById[item.spaceId]}
                          </span>
                        )}
                        {item.path && <span className="truncate font-mono text-[11px]">{item.path}</span>}
                      </div>
                      <SearchSnippet snippet={item.snippet} query={selectedTag} />
                      {item.tags && item.tags.length > 0 && (
                        <div className="flex flex-wrap gap-1 pt-0.5">
                          {item.tags.map((tg) => (
                            <button
                              key={tg}
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                selectTag(tg)
                              }}
                              className={`rounded-full px-1.5 py-0.5 text-[10px] ${
                                tg === selectedTag
                                  ? 'bg-primary/15 font-medium text-primary'
                                  : 'bg-muted text-muted-foreground hover:bg-primary/10 hover:text-primary'
                              }`}
                            >
                              #{tg}
                            </button>
                          ))}
                        </div>
                      )}
                    </div>
                  </div>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    {formatRelativeTime(item.updatedAt, i18n.language)}
                  </span>
                </div>
              ))}
            </div>

            {(page > 1 || pageMeta?.hasMore) && (
              <div className="flex items-center justify-between pt-1 text-xs">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={page <= 1 || nodesQ.isFetching}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                  data-testid="tags-prev-page"
                >
                  {t('search.prevPage')}
                </Button>
                <span className="font-mono text-muted-foreground">#{page}</span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!pageMeta?.hasMore || nodesQ.isFetching}
                  onClick={() => setPage((p) => p + 1)}
                  data-testid="tags-next-page"
                >
                  {t('search.nextPage')}
                </Button>
              </div>
            )}
          </div>
        )}
      </section>
    </div>
  )
}
