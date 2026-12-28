'use client'

import React, { useMemo, useState } from 'react'
import { ChevronDown, ChevronRight, Copy, Search, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { copyTextToClipboard } from '@/lib/utils'
import './i18n'

export interface StructuredDataTreeProps {
  data: unknown
  disableCopy?: boolean
}

function formatPrimitive(val: unknown): { text: string; className: string } {
  if (val === null) return { text: 'null', className: 'text-muted-foreground italic' }
  if (val === undefined) return { text: 'undefined', className: 'text-muted-foreground italic' }
  if (typeof val === 'boolean') {
    return { text: String(val), className: 'font-medium text-amber-600 dark:text-amber-400' }
  }
  if (typeof val === 'number') {
    return { text: String(val), className: 'tabular-nums text-sky-600 dark:text-sky-400' }
  }
  if (typeof val === 'string') {
    return { text: `"${val}"`, className: 'break-all text-emerald-700 dark:text-emerald-400' }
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

function TreeNode({
  name,
  value,
  depth,
  query,
  defaultExpandedDepth,
  expandEpoch,
  disableCopy,
}: {
  name: string
  value: unknown
  depth: number
  query: string
  defaultExpandedDepth: number
  expandEpoch: number
  disableCopy?: boolean
}) {
  const { t } = useTranslation('kanri')
  const [expanded, setExpanded] = useState(depth < defaultExpandedDepth)
  const [lastEpoch, setLastEpoch] = useState(expandEpoch)

  if (expandEpoch !== lastEpoch) {
    setLastEpoch(expandEpoch)
    setExpanded(depth < defaultExpandedDepth)
  }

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

  const copyVal = (text: string) => {
    if (disableCopy) return
    copyTextToClipboard(text)
    toast.success(t('common.copied'))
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
            onClick={() => copyVal(typeof value === 'string' ? value : String(value))}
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
          <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] tabular-nums text-muted-foreground">
            {isArray ? `[${entries.length}]` : `{${entries.length}}`}
          </span>
        </button>
        {!disableCopy && (
          <button
            type="button"
            onClick={() => copyVal(JSON.stringify(value, null, 2))}
            title={t('common.copy')}
            aria-label={t('common.copy')}
            className="ml-auto shrink-0 rounded p-0.5 text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
          >
            <Copy className="size-3" />
          </button>
        )}
      </div>
      {isOpen && (
        <div>
          {filteredEntries.map(([k, v]) => (
            <TreeNode
              key={`${depth}-${k}`}
              name={k}
              value={v}
              depth={depth + 1}
              query={query}
              defaultExpandedDepth={defaultExpandedDepth}
              expandEpoch={expandEpoch}
              disableCopy={disableCopy}
            />
          ))}
        </div>
      )}
    </div>
  )
}

export function StructuredDataTree({ data, disableCopy = false }: StructuredDataTreeProps) {
  const { t } = useTranslation('kanri')
  const [filter, setFilter] = useState('')
  const [defaultDepth, setDefaultDepth] = useState(2)
  const [epoch, setEpoch] = useState(0)

  const query = filter.trim().toLowerCase()

  const rootEntries = useMemo<[string, unknown][]>(() => {
    if (data !== null && typeof data === 'object') {
      if (Array.isArray(data)) return data.map((v, i) => [String(i), v])
      return Object.entries(data as Record<string, unknown>)
    }
    return [['value', data]]
  }, [data])

  const filteredRoots = useMemo(
    () => (query ? rootEntries.filter(([k, v]) => matchesSearch(k, v, query)) : rootEntries),
    [rootEntries, query],
  )

  return (
    <div className="flex flex-col" data-testid="structured-data-tree">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/20 px-3 py-2">
        <div className="relative w-64">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            placeholder={t('viewer.treeFilterPlaceholder')}
            className="h-7 pl-8 pr-7 text-xs"
            data-testid="tree-filter-input"
          />
          {filter && (
            <button
              type="button"
              onClick={() => setFilter('')}
              className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
              aria-label={t('common.clear')}
            >
              <X className="size-3.5" />
            </button>
          )}
        </div>
        <div className="flex items-center gap-1">
          <Button
            size="sm"
            variant="ghost"
            className="h-7 px-2 text-xs"
            onClick={() => {
              setDefaultDepth(20)
              setEpoch((e) => e + 1)
            }}
          >
            {t('viewer.expandAll')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            className="h-7 px-2 text-xs"
            onClick={() => {
              setDefaultDepth(0)
              setEpoch((e) => e + 1)
            }}
          >
            {t('viewer.collapseAll')}
          </Button>
        </div>
      </div>

      <div className="max-h-[70vh] overflow-auto p-3">
        {filteredRoots.length === 0 ? (
          <p className="py-10 text-center text-xs text-muted-foreground">{t('common.empty')}</p>
        ) : (
          filteredRoots.map(([k, v]) => (
            <TreeNode
              key={k}
              name={k}
              value={v}
              depth={0}
              query={query}
              defaultExpandedDepth={defaultDepth}
              expandEpoch={epoch}
              disableCopy={disableCopy}
            />
          ))
        )}
      </div>
    </div>
  )
}
