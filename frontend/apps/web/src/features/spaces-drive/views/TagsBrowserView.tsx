'use client'

import '../i18n'
import { useEffect, useMemo, useState } from 'react'
import { Link, useAppRouter as useRouter, useSearchParams } from '@/lib/navigation'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, Loader2, Search, Tag, X } from 'lucide-react'
import { workspaceAPI } from '@/lib/api'
import { useWorkspaceUiStore } from '@/stores/ui'
import { formatRelativeTime } from '@/lib/utils'
import { FileSuiteIcon } from '@/components/shell/FileSuiteIcon'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { listTagsDetailed } from '../api'
import type { SpaceNodeExtended, TagFacetItem } from '../types'

export function TagsBrowserView() {
  const { t, i18n } = useTranslation('kanri')
  const router = useRouter()
  const searchParams = useSearchParams()
  const spacesCache = useWorkspaceUiStore((s) => s.spacesCache)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)

  const selectedTag = searchParams.get('tag')?.trim() || ''
  const [tagFilter, setTagFilter] = useState('')
  const [debouncedFilter, setDebouncedFilter] = useState('')
  const [page, setPage] = useState(1)

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedFilter(tagFilter.trim()), 200)
    return () => window.clearTimeout(timer)
  }, [tagFilter])

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spacesCache) map[sp.spaceId] = sp.name
    return map
  }, [spacesCache])

  const tagsQ = useQuery<TagFacetItem[]>({
    queryKey: ['tags', 'global', debouncedFilter],
    queryFn: ({ signal }) =>
      listTagsDetailed({
        q: debouncedFilter || undefined,
        limit: 200,
        signal,
      }),
    staleTime: 30_000,
  })

  const nodesQ = useQuery({
    queryKey: ['tags', 'search', selectedTag, page],
    queryFn: ({ signal }) =>
      workspaceAPI.searchLibraryNodes({
        tags: selectedTag,
        page,
        pageSize: 20,
        signal,
      }),
    enabled: Boolean(selectedTag),
    staleTime: 15_000,
  })

  const tags = tagsQ.data ?? []
  const items: SpaceNodeExtended[] = selectedTag
    ? ((nodesQ.data?.items as SpaceNodeExtended[]) ?? [])
    : []
  const pageMeta = nodesQ.data?.page

  const selectTag = (tag: string) => {
    setPage(1)
    if (tag === selectedTag) {
      router.replace('/tags')
    } else {
      router.replace(`/tags?tag=${encodeURIComponent(tag)}`)
    }
  }

  return (
    <div className="mx-auto w-full max-w-6xl space-y-6 px-4 py-6 sm:px-8" data-testid="tags-page">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-4">
        <div className="space-y-1">
          <div className="flex items-center gap-2">
            <Tag className="size-5 text-primary" />
            <h1 className="text-2xl font-semibold tracking-tight">{t('tagsView.title')}</h1>
          </div>
          <p className="text-sm text-muted-foreground">{t('tagsView.subtitle')}</p>
        </div>
        <Button variant="outline" size="sm" asChild>
          <Link href="/">
            <ArrowLeft className="size-3.5" />
            <span>{t('workbench.home')}</span>
          </Link>
        </Button>
      </div>

      <div className="grid grid-cols-1 items-start gap-6 md:grid-cols-[220px_minmax(0,1fr)] xl:grid-cols-[260px_minmax(0,1fr)]">
        {/* Interactive Tag Sidebar */}
        <aside className="space-y-3 rounded-xl border bg-card p-4">
          <div className="space-y-2.5">
            <h2 className="text-sm font-semibold">
              {t('tagsView.allTagsHeading')}
              {tags.length > 0 && (
                <span className="ml-2 font-normal tabular-nums text-xs text-muted-foreground">
                  {t('spacesDrive.tagsCount', { count: tags.length })}
                </span>
              )}
            </h2>
            <div className="relative w-full">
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
                  className="absolute right-2 top-2 text-muted-foreground hover:text-foreground cursor-pointer"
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
                    className={`inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors ${
                      active
                        ? 'border-primary bg-primary text-primary-foreground'
                        : 'border-border bg-muted/40 text-foreground hover:border-primary/50 hover:bg-primary/10'
                    }`}
                  >
                    <span>#{item.tag}</span>
                    <span
                      className={`rounded-full px-1.5 py-0.5 text-[10px] tabular-nums ${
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
        </aside>

        {/* Filtered Search Results */}
        <section className="min-w-0 space-y-3">
          {selectedTag && (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-semibold">
                {t('tagsView.resultsHeading', { tag: selectedTag })}
              </h2>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 gap-1 text-xs"
                onClick={() => {
                  setPage(1)
                  router.replace('/tags')
                }}
              >
                <X className="size-3" />
                <span>{t('search.clearFilters')}</span>
              </Button>
            </div>
          )}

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
                  <article
                    key={`${item.spaceId}:${item.nodeId}`}
                    data-testid={`tag-result-${item.nodeId}`}
                    className="group relative flex items-start justify-between gap-3 px-4 py-3 transition-colors hover:bg-muted/50"
                  >
                    <div className="flex min-w-0 items-start gap-2.5">
                      <FileSuiteIcon
                        name={item.name}
                        kind={item.kind}
                        mimeType={item.mimeType}
                        className="mt-0.5"
                      />
                      <div className="min-w-0 space-y-0.5">
                        <Link
                          href={`/s/${item.spaceId}/${item.nodeId}`}
                          onClick={() => setActiveSpaceId(item.spaceId)}
                          className="block truncate text-sm font-medium text-foreground after:absolute after:inset-0 after:z-0 group-hover:text-primary"
                        >
                          {item.name}
                        </Link>
                        <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                          {(item.spaceName || spacesById[item.spaceId]) && (
                            <span className="rounded bg-muted px-1.5 py-0.5 text-[11px]">
                              {item.spaceName || spacesById[item.spaceId]}
                            </span>
                          )}
                          {item.path && (
                            <span className="truncate font-mono text-[11px]">{item.path}</span>
                          )}
                        </div>
                        {(item.highlightSnippet || item.snippet) && (
                          <p className="line-clamp-2 text-xs text-muted-foreground">
                            {item.highlightSnippet || item.snippet}
                          </p>
                        )}
                        {item.tags && item.tags.length > 0 && (
                          <div className="relative z-10 flex flex-wrap gap-1 pt-0.5">
                            {item.tags.map((tg) => (
                              <button
                                key={tg}
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  selectTag(tg)
                                }}
                                className={`cursor-pointer rounded-full px-1.5 py-0.5 text-[10px] ${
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
                  </article>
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
                  <span className="font-mono tabular-nums text-muted-foreground">#{page}</span>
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
    </div>
  )
}
