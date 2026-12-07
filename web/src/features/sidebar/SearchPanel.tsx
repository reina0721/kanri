import { Input } from '@/components/ui/input'
import * as bookmarksAPI from '@/lib/api/bookmarks'
import type { SpaceNode } from '@/lib/api/types'
import { useSpacesStore } from '@/stores/spaces'
import { File, FileText, Folder, Loader2, Search } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'

export function SearchPanel() {
  const { t } = useTranslation('kanri')
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const navigate = useNavigate()

  const [query, setQuery] = useState('')
  const [scopeAll, setScopeAll] = useState(false)
  const [loading, setLoading] = useState(false)
  const [searched, setSearched] = useState(false)
  const [results, setResults] = useState<SpaceNode[]>([])

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    const q = query.trim()
    if (!q) return
    setLoading(true)
    setSearched(true)
    try {
      const { items } = await bookmarksAPI.searchLibraryNodes({
        q,
        spaceId: scopeAll ? undefined : activeSpaceId || undefined,
      })
      setResults(items)
    } catch {
      setResults([])
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="space-y-3 p-3">
      <form onSubmit={(e) => void handleSearch(e)} className="space-y-2">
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
        <div className="flex items-center gap-2 text-xs">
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
              onClick={() => navigate(`/s/${item.spaceId}/node/${item.nodeId}`)}
              className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-muted-surface/70"
            >
              {item.kind === 'folder' ? (
                <Folder className="size-4 shrink-0 text-amber-500" />
              ) : item.name.toLowerCase().endsWith('.md') ? (
                <FileText className="size-4 shrink-0 text-primary" />
              ) : (
                <File className="size-4 shrink-0 text-muted-foreground" />
              )}
              <span className="truncate">{item.name}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
