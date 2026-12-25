import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { copyTextToClipboard } from '@/lib/clipboard'
import { ChevronDown, ChevronRight, Copy, Search, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface StructuredDataTreeProps {
  data: unknown
  disableCopy?: boolean
}

function formatPrimitive(val: unknown): { text: string; className: string } {
  if (val === null) return { text: 'null', className: 'text-muted-foreground italic' }
  if (typeof val === 'boolean') {
    return { text: String(val), className: 'text-amber-600 dark:text-amber-400 font-medium' }
  }
  if (typeof val === 'number') {
    return { text: String(val), className: 'text-sky-600 dark:text-sky-400 tabular-nums' }
  }
  if (typeof val === 'string') {
    return { text: `"${val}"`, className: 'text-emerald-700 dark:text-emerald-400 break-all' }
  }
  return { text: String(val), className: 'text-foreground' }
}

function matchesSearch(key: string, val: unknown, q: string): boolean {
  if (!q) return true
  if (key.toLowerCase().includes(q)) return true
  if (val === null || val === undefined) return 'null'.includes(q)
  if (typeof val !== 'object') return String(val).toLowerCase().includes(q)
  if (Array.isArray(val)) return val.some((item, idx) => matchesSearch(String(idx), item, q))
  return Object.entries(val as Record<string, unknown>).some(([k, v]) => matchesSearch(k, v, q))
}

interface TreeNodeProps {
  name: string
  path: string
  value: unknown
  depth: number
  query: string
  defaultExpandedDepth: number
  disableCopy?: boolean
}

function TreeNode({
  name,
  path,
  value,
  depth,
  query,
  defaultExpandedDepth,
  disableCopy,
}: TreeNodeProps) {
  const { t } = useTranslation('kanri')
  const [expanded, setExpanded] = useState(depth < defaultExpandedDepth)
  const isArray = Array.isArray(value)
  const isObject = value !== null && typeof value === 'object'
  const entries = useMemo(() => {
    if (!isObject) return []
    if (isArray) return value.map((v, idx) => [String(idx), v] as [string, unknown])
    return Object.entries(value as Record<string, unknown>)
  }, [isObject, isArray, value])

  const filteredEntries = useMemo(() => {
    if (!query) return entries
    if (name.toLowerCase().includes(query)) return entries
    return entries.filter(([k, v]) => matchesSearch(k, v, query))
  }, [entries, name, query])

  const isOpen = query ? true : expanded

  const copyValue = async (text: string) => {
    if (disableCopy) return
    const ok = await copyTextToClipboard(text)
    if (ok) toast.success(t('common.copied'))
  }

  if (!isObject) {
    const prim = formatPrimitive(value)
    return (
      <div
        className="group flex items-baseline gap-2 rounded-md px-2 py-1 font-mono text-xs hover:bg-muted/50"
        style={{ paddingLeft: `${depth * 16 + 8}px` }}
      >
        <span className="shrink-0 font-medium text-foreground">{name}</span>
        <span className="text-muted-foreground">:</span>
        <span className={prim.className}>{prim.text}</span>
        {!disableCopy && (
          <button
            type="button"
            onClick={() => void copyValue(typeof value === 'string' ? value : String(value))}
            title={t('common.copy')}
            aria-label={t('common.copy')}
            className="ml-auto shrink-0 rounded p-0.5 text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
          >
            <Copy className="size-3" />
          </button>
        )}
      </div>
    )
  }

  return (
    <div>
      <div
        className="group flex items-center gap-1.5 rounded-md px-2 py-1 font-mono text-xs hover:bg-muted/50"
        style={{ paddingLeft: `${depth * 16 + 4}px` }}
      >
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="inline-flex items-center gap-1.5 text-left"
        >
          {isOpen ? (
            <ChevronDown className="size-3.5 shrink-0 text-muted-foreground" />
          ) : (
            <ChevronRight className="size-3.5 shrink-0 text-muted-foreground" />
          )}
          <span className="font-semibold text-foreground">{name}</span>
          <span className="rounded bg-muted px-1.5 py-0.2 text-[10px] tabular-nums text-muted-foreground">
            {isArray ? `[${entries.length}]` : `{${entries.length}}`}
          </span>
        </button>
        {!disableCopy && (
          <button
            type="button"
            onClick={() => void copyValue(path)}
            title={path}
            aria-label={t('common.copy')}
            className="ml-auto shrink-0 rounded px-1 py-0.5 text-[10px] text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
          >
            {path}
          </button>
        )}
      </div>
      {isOpen && filteredEntries.length > 0 && (
        <div>
          {filteredEntries.map(([k, v]) => (
            <TreeNode
              key={`${path}.${k}`}
              name={k}
              path={isArray ? `${path}[${k}]` : path === '$' ? `$.${k}` : `${path}.${k}`}
              value={v}
              depth={depth + 1}
              query={query}
              defaultExpandedDepth={defaultExpandedDepth}
              disableCopy={disableCopy}
            />
          ))}
        </div>
      )}
    </div>
  )
}

export function StructuredDataTree({ data, disableCopy }: StructuredDataTreeProps) {
  const { t } = useTranslation('kanri')
  const [query, setQuery] = useState('')
  const [expandAllDepth, setExpandAllDepth] = useState(2)
  const [rev, setRev] = useState(0)

  const normQuery = query.trim().toLowerCase()

  const rootEntries = useMemo(() => {
    if (data === null || typeof data !== 'object') {
      return [['root', data] as [string, unknown]]
    }
    if (Array.isArray(data)) {
      return data.map((v, idx) => [String(idx), v] as [string, unknown])
    }
    return Object.entries(data as Record<string, unknown>)
  }, [data])

  const visibleEntries = useMemo(() => {
    if (!normQuery) return rootEntries
    return rootEntries.filter(([k, v]) => matchesSearch(k, v, normQuery))
  }, [rootEntries, normQuery])

  return (
    <div className="space-y-2 p-3" data-testid="structured-data-tree">
      <div className="flex flex-wrap items-center justify-between gap-2 pb-1">
        <div className="relative w-full max-w-xs">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
          <Input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('viewer.treeFilterPlaceholder')}
            className="h-7 pl-8 pr-7 text-xs"
            data-testid="structured-tree-search"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery('')}
              aria-label={t('search.clearFilters')}
              className="absolute right-2 top-1.5 text-muted-foreground hover:text-foreground"
            >
              <X className="size-3.5" />
            </button>
          )}
        </div>
        <div className="flex items-center gap-1.5">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs"
            onClick={() => {
              setExpandAllDepth(12)
              setRev((r) => r + 1)
            }}
          >
            {t('viewer.expandAll')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs"
            onClick={() => {
              setExpandAllDepth(0)
              setRev((r) => r + 1)
            }}
          >
            {t('viewer.collapseAll')}
          </Button>
        </div>
      </div>

      {visibleEntries.length === 0 ? (
        <p className="py-10 text-center text-xs text-muted-foreground">
          {t('folder.filterNoMatches')}
        </p>
      ) : (
        <div key={rev} className="space-y-0.5">
          {visibleEntries.map(([k, v]) => (
            <TreeNode
              key={k}
              name={k}
              path={Array.isArray(data) ? `$[${k}]` : `$.${k}`}
              value={v}
              depth={0}
              query={normQuery}
              defaultExpandedDepth={expandAllDepth}
              disableCopy={disableCopy}
            />
          ))}
        </div>
      )}
    </div>
  )
}
