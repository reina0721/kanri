import { Input } from '@/components/ui/input'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import type { SpaceNode } from '@/lib/api/types'
import { useDebounce } from '@/lib/useDebounce'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useSpacesStore } from '@/stores/spaces'
import { File, FileText, Folder, Loader2, Search } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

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
  const [loading, setLoading] = useState(false)
  const [searched, setSearched] = useState(false)
  const [results, setResults] = useState<SpaceNode[]>([])

  const debouncedQuery = useDebounce(query, debounceMs)

  const spacesById = useMemo(() => {
    const map: Record<string, string> = {}
    for (const sp of spaces) map[sp.spaceId] = sp.name
    return map
  }, [spaces])

  useEffect(() => {
    const q = debouncedQuery.trim()
    if (!q) {
      setResults([])
      setSearched(false)
      return
    }
    let cancelled = false
    setLoading(true)
    setSearched(true)
    bookmarksAPI
      .searchLibraryNodes({
        q,
        spaceId: scopeAll ? undefined : activeSpaceId || undefined,
        kind: kindFilter === 'all' ? undefined : kindFilter,
      })
      .then((res) => {
        if (!cancelled) setResults(res.items)
      })
      .catch(() => {
        if (!cancelled) setResults([])
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [debouncedQuery, scopeAll, activeSpaceId, kindFilter])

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
            onChange={(e) => setQuery(e.target.value)}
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
        </div>
      )}
    </div>
  )
}
