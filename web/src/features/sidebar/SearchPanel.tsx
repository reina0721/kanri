import { EmployeePicker } from '@/components/EmployeePicker'
import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { SearchSnippet } from '@/features/search/SearchSnippet'
import { dateInputToRfc3339 } from '@/features/workspace/metadataUtils'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import type { SavedSearchPreset } from '@/lib/api/bookmarks'
import type { DirectoryUserCard, LifecycleStatus } from '@kanri/contracts-sdk'
import { useDebounce } from '@/lib/useDebounce'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { useQuery } from '@tanstack/react-query'
import {
  Bookmark,
  ChevronDown,
  ChevronRight,
  File,
  FileText,
  Folder,
  Loader2,
  Plus,
  Search,
  SlidersHorizontal,
  X,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

function computeUpdatedAfterIso(range: '' | '7d' | '30d'): string | undefined {
  if (!range) return undefined
  const days = range === '7d' ? 7 : 30
  return new Date(Date.now() - days * 86400 * 1000).toISOString()
}

function parseBytesFromKb(kbRaw: string): number | undefined {
  const trimmed = kbRaw.trim()
  if (!trimmed) return undefined
  const n = Number(trimmed)
  if (!Number.isFinite(n) || n < 0) return undefined
  return Math.round(n * 1024)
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
  const [mimePrefix, setMimePrefix] = useState('')
  const [timeRange, setTimeRange] = useState<'' | '7d' | '30d'>('')
  const [moreFiltersOpen, setMoreFiltersOpen] = useState(false)
  const [lifecycleStatus, setLifecycleStatus] = useState<'' | LifecycleStatus>('')
  const [minKb, setMinKb] = useState('')
  const [maxKb, setMaxKb] = useState('')
  const [ownerUser, setOwnerUser] = useState<DirectoryUserCard | null>(null)
  const [ownerAccountId, setOwnerAccountId] = useState('')
  const [reviewDueBefore, setReviewDueBefore] = useState('')
  const [tagsInput, setTagsInput] = useState('')
  const [propKey, setPropKey] = useState('')
  const [propVal, setPropVal] = useState('')
  const [propsList, setPropsList] = useState<string[]>([])
  const [page, setPage] = useState(1)

  const [savedSearches, setSavedSearches] = useState<SavedSearchPreset[]>(() =>
    bookmarksAPI.loadSavedSearches(),
  )
  const [saveName, setSaveName] = useState('')
  const [showSaveInput, setShowSaveInput] = useState(false)

  const debouncedQuery = useDebounce(query, debounceMs)
  const trimmedQuery = debouncedQuery.trim()
  const updatedAfter = useMemo(() => computeUpdatedAfterIso(timeRange), [timeRange])
  const minBytes = useMemo(() => parseBytesFromKb(minKb), [minKb])
  const maxBytes = useMemo(() => parseBytesFromKb(maxKb), [maxKb])
  const reviewDueIso = useMemo(
    () => (reviewDueBefore ? dateInputToRfc3339(reviewDueBefore) ?? undefined : undefined),
    [reviewDueBefore],
  )
  const effectiveOwnerId = ownerUser?.accountId || ownerAccountId.trim() || undefined

  const searchParams = useMemo(
    () => ({
      q: trimmedQuery || undefined,
      spaceId: scopeAll ? undefined : activeSpaceId || undefined,
      kind: kindFilter === 'all' ? undefined : kindFilter,
      mimePrefix: mimePrefix || undefined,
      updatedAfter,
      minBytes,
      maxBytes,
      lifecycleStatus: lifecycleStatus || undefined,
      ownerAccountId: effectiveOwnerId,
      reviewDueBefore: reviewDueIso,
      tags: tagsInput.trim() || undefined,
      prop: propsList.length > 0 ? propsList : undefined,
      page,
      pageSize: 20,
    }),
    [
      trimmedQuery,
      scopeAll,
      activeSpaceId,
      kindFilter,
      mimePrefix,
      updatedAfter,
      minBytes,
      maxBytes,
      lifecycleStatus,
      effectiveOwnerId,
      reviewDueIso,
      tagsInput,
      propsList,
      page,
    ],
  )

  const canSearch = bookmarksAPI.hasActiveSearchFacets(searchParams)

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  const searchQ = useQuery({
    queryKey: ['library-search', searchParams],
    queryFn: ({ signal }) => bookmarksAPI.searchLibraryNodes({ ...searchParams, signal }),
    enabled: canSearch,
    staleTime: 15_000,
  })

  const loading = searchQ.isFetching
  const results = canSearch ? (searchQ.data?.items ?? []) : []
  const pageMeta = searchQ.data?.page

  const activeAdvancedCount = [
    lifecycleStatus,
    minKb,
    maxKb,
    effectiveOwnerId,
    reviewDueBefore,
    tagsInput.trim(),
    ...propsList,
  ].filter(Boolean).length

  const addPropertyFilter = () => {
    const k = propKey.trim()
    const v = propVal.trim()
    if (!k || !v) return
    const entry = `${k}=${v}`
    if (!propsList.includes(entry)) {
      setPropsList((prev) => [...prev, entry])
      setPage(1)
    }
    setPropKey('')
    setPropVal('')
  }

  const clearAdvancedFilters = () => {
    setLifecycleStatus('')
    setMinKb('')
    setMaxKb('')
    setOwnerUser(null)
    setOwnerAccountId('')
    setReviewDueBefore('')
    setTagsInput('')
    setPropsList([])
    setPage(1)
  }

  const handleSavePreset = () => {
    const name = saveName.trim() || trimmedQuery || t('search.savedPresetDefault')
    const preset: SavedSearchPreset = {
      id: `ss-${Date.now()}`,
      name,
      query,
      scopeAll,
      kindFilter,
      mimePrefix,
      timeRange,
      lifecycleStatus,
      minBytes: minKb,
      maxBytes: maxKb,
      ownerAccountId: effectiveOwnerId || '',
      reviewDueBefore,
      tags: tagsInput,
      props: propsList,
    }
    const next = [preset, ...savedSearches.filter((s) => s.name !== name)].slice(0, 20)
    setSavedSearches(next)
    bookmarksAPI.persistSavedSearches(next)
    setSaveName('')
    setShowSaveInput(false)
    toast.success(t('search.savedToast'))
  }

  const applySavedPreset = (preset: SavedSearchPreset) => {
    setQuery(preset.query)
    setScopeAll(preset.scopeAll)
    setKindFilter(preset.kindFilter)
    setMimePrefix(preset.mimePrefix)
    setTimeRange(preset.timeRange)
    setLifecycleStatus(preset.lifecycleStatus)
    setMinKb(preset.minBytes)
    setMaxKb(preset.maxBytes)
    setOwnerUser(null)
    setOwnerAccountId(preset.ownerAccountId)
    setReviewDueBefore(preset.reviewDueBefore)
    setTagsInput(preset.tags)
    setPropsList(preset.props)
    setPage(1)
    if (
      preset.lifecycleStatus ||
      preset.minBytes ||
      preset.maxBytes ||
      preset.ownerAccountId ||
      preset.reviewDueBefore ||
      preset.tags ||
      preset.props.length > 0
    ) {
      setMoreFiltersOpen(true)
    }
  }

  const deleteSavedPreset = (id: string) => {
    const next = savedSearches.filter((s) => s.id !== id)
    setSavedSearches(next)
    bookmarksAPI.persistSavedSearches(next)
  }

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
            value={mimePrefix}
            onChange={(e) => {
              setMimePrefix(e.target.value)
              setPage(1)
            }}
            className="h-7 rounded border border-input bg-background px-1.5 text-[11px]"
            aria-label={t('search.filterTypeLabel')}
            data-testid="search-mime-filter"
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

        {/* Toggle advanced facets & Save Search */}
        <div className="flex items-center justify-between gap-1 text-[11px]">
          <button
            type="button"
            onClick={() => setMoreFiltersOpen((v) => !v)}
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-muted-foreground hover:bg-muted-surface hover:text-foreground"
            data-testid="search-more-filters-toggle"
          >
            <SlidersHorizontal className="size-3" />
            <span>{t('search.moreFilters')}</span>
            {activeAdvancedCount > 0 && (
              <span className="rounded-full bg-primary/15 px-1.5 text-[10px] font-medium text-primary">
                {activeAdvancedCount}
              </span>
            )}
            {moreFiltersOpen ? (
              <ChevronDown className="size-3" />
            ) : (
              <ChevronRight className="size-3" />
            )}
          </button>

          {canSearch && (
            <button
              type="button"
              onClick={() => setShowSaveInput((v) => !v)}
              className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-primary hover:bg-primary/10"
              data-testid="search-save-preset-btn"
            >
              <Bookmark className="size-3" />
              <span>{t('search.saveSearch')}</span>
            </button>
          )}
        </div>

        {showSaveInput && (
          <div className="flex items-center gap-1.5">
            <Input
              value={saveName}
              onChange={(e) => setSaveName(e.target.value)}
              placeholder={t('search.saveNamePlaceholder')}
              className="h-7 text-xs"
              data-testid="search-save-name-input"
            />
            <Button
              type="button"
              size="sm"
              className="h-7 px-2 text-xs"
              onClick={handleSavePreset}
            >
              {t('common.save')}
            </Button>
          </div>
        )}

        {moreFiltersOpen && (
          <div
            className="space-y-2 rounded-lg border bg-muted/20 p-2 text-[11px]"
            data-testid="search-advanced-filters"
          >
            <div className="grid grid-cols-2 gap-1.5">
              <select
                value={lifecycleStatus}
                onChange={(e) => {
                  setLifecycleStatus(e.target.value as '' | LifecycleStatus)
                  setPage(1)
                }}
                className="h-7 rounded border border-input bg-background px-1.5 text-[11px]"
                aria-label={t('metadata.lifecycleLabel')}
                data-testid="search-lifecycle-filter"
              >
                <option value="">{t('search.allLifecycles')}</option>
                <option value="draft">{t('metadata.lifecycle.draft')}</option>
                <option value="in_review">{t('metadata.lifecycle.in_review')}</option>
                <option value="published">{t('metadata.lifecycle.published')}</option>
                <option value="archived">{t('metadata.lifecycle.archived')}</option>
              </select>
              <Input
                value={tagsInput}
                onChange={(e) => {
                  setTagsInput(e.target.value)
                  setPage(1)
                }}
                placeholder={t('search.tagsFilterPlaceholder')}
                className="h-7 text-[11px]"
                data-testid="search-tags-filter"
              />
            </div>

            <div className="grid grid-cols-2 gap-1.5">
              <Input
                type="number"
                min={0}
                value={minKb}
                onChange={(e) => {
                  setMinKb(e.target.value)
                  setPage(1)
                }}
                placeholder={t('search.minSizeKb')}
                className="h-7 text-[11px]"
                data-testid="search-min-kb"
              />
              <Input
                type="number"
                min={0}
                value={maxKb}
                onChange={(e) => {
                  setMaxKb(e.target.value)
                  setPage(1)
                }}
                placeholder={t('search.maxSizeKb')}
                className="h-7 text-[11px]"
                data-testid="search-max-kb"
              />
            </div>

            <div className="space-y-1">
              <span className="text-[10px] text-muted-foreground">
                {t('search.reviewDueBeforeLabel')}
              </span>
              <Input
                type="date"
                value={reviewDueBefore}
                onChange={(e) => {
                  setReviewDueBefore(e.target.value)
                  setPage(1)
                }}
                className="h-7 text-[11px]"
                data-testid="search-review-due-before"
              />
            </div>

            <div className="space-y-1">
              <span className="text-[10px] text-muted-foreground">{t('metadata.ownerLabel')}</span>
              <EmployeePicker
                value={ownerUser}
                onChange={(u) => {
                  setOwnerUser(u)
                  setOwnerAccountId(u?.accountId || '')
                  setPage(1)
                }}
                placeholder={t('metadata.ownerPlaceholder')}
              />
            </div>

            <div className="space-y-1">
              <span className="text-[10px] text-muted-foreground">
                {t('search.propertyFilterLabel')}
              </span>
              <div className="flex items-center gap-1">
                <Input
                  value={propKey}
                  onChange={(e) => setPropKey(e.target.value)}
                  placeholder={t('search.propKeyPlaceholder')}
                  className="h-7 flex-1 text-[11px]"
                  data-testid="search-prop-key"
                />
                <Input
                  value={propVal}
                  onChange={(e) => setPropVal(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      addPropertyFilter()
                    }
                  }}
                  placeholder={t('search.propValuePlaceholder')}
                  className="h-7 flex-1 text-[11px]"
                  data-testid="search-prop-value"
                />
                <Button
                  type="button"
                  size="icon"
                  variant="outline"
                  className="h-7 w-7 shrink-0"
                  onClick={addPropertyFilter}
                  aria-label={t('search.addPropertyFilter')}
                  data-testid="search-prop-add"
                >
                  <Plus className="size-3" />
                </Button>
              </div>
              {propsList.length > 0 && (
                <div className="flex flex-wrap gap-1 pt-1">
                  {propsList.map((p) => (
                    <span
                      key={p}
                      className="inline-flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[10px]"
                    >
                      <span>{p}</span>
                      <button
                        type="button"
                        onClick={() => {
                          setPropsList((prev) => prev.filter((x) => x !== p))
                          setPage(1)
                        }}
                        aria-label={t('common.delete')}
                      >
                        <X className="size-2.5" />
                      </button>
                    </span>
                  ))}
                </div>
              )}
            </div>

            {activeAdvancedCount > 0 && (
              <div className="flex justify-end">
                <button
                  type="button"
                  onClick={clearAdvancedFilters}
                  className="text-[11px] text-muted-foreground hover:text-foreground underline"
                >
                  {t('search.clearFilters')}
                </button>
              </div>
            )}
          </div>
        )}

        {savedSearches.length > 0 && (
          <div className="space-y-1">
            <p className="text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
              {t('search.savedSearchesTitle')}
            </p>
            <div className="flex flex-wrap gap-1">
              {savedSearches.map((preset) => (
                <span
                  key={preset.id}
                  className="inline-flex items-center gap-1 rounded-full border bg-background px-2 py-0.5 text-[11px]"
                >
                  <button
                    type="button"
                    onClick={() => applySavedPreset(preset)}
                    className="hover:text-primary"
                  >
                    {preset.name}
                  </button>
                  <button
                    type="button"
                    onClick={() => deleteSavedPreset(preset.id)}
                    className="text-muted-foreground hover:text-destructive"
                    aria-label={t('common.delete')}
                  >
                    <X className="size-2.5" />
                  </button>
                </span>
              ))}
            </div>
          </div>
        )}
      </form>

      {loading ? (
        <div className="flex justify-center py-6">
          <Loader2 className="size-4 animate-spin text-muted-foreground" />
        </div>
      ) : !canSearch ? (
        <p className="text-xs text-muted-foreground">{t('search.hint')}</p>
      ) : results.length === 0 ? (
        <p className="py-4 text-center text-xs text-muted-foreground">
          {t('search.noResults')}
        </p>
      ) : (
        <div className="space-y-1">
          {results.map((item) => (
            <div
              key={`${item.spaceId}-${item.nodeId}`}
              role="button"
              tabIndex={0}
              onClick={() => {
                setActiveSpaceId(item.spaceId)
                const qs =
                  item.kind === 'file' && trimmedQuery
                    ? `?q=${encodeURIComponent(trimmedQuery)}`
                    : ''
                navigate(`/s/${item.spaceId}/node/${item.nodeId}${qs}`)
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  setActiveSpaceId(item.spaceId)
                  const qs =
                    item.kind === 'file' && trimmedQuery
                      ? `?q=${encodeURIComponent(trimmedQuery)}`
                      : ''
                  navigate(`/s/${item.spaceId}/node/${item.nodeId}${qs}`)
                }
              }}
              className="flex w-full cursor-pointer items-start gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted-surface/70"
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
                  {item.lifecycleStatus && (
                    <span className="rounded bg-muted px-1 text-[10px]">
                      {t(`metadata.lifecycle.${item.lifecycleStatus}`, {
                        defaultValue: item.lifecycleStatus,
                      })}
                    </span>
                  )}
                  {item.tags?.slice(0, 2).map((tag) => (
                    <button
                      key={tag}
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        navigate(`/tags?tag=${encodeURIComponent(tag)}`)
                      }}
                      className="rounded bg-muted px-1 hover:bg-primary/15 hover:text-primary transition-colors"
                    >
                      #{tag}
                    </button>
                  ))}
                </div>
              </div>
            </div>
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
