'use client'

import { useQuery } from '@tanstack/react-query'
import {
  Node,
  NodeViewWrapper,
  ReactNodeViewRenderer,
  mergeAttributes,
  type NodeViewProps,
} from '@tiptap/react'
import {
  ArrowUpRight,
  ExternalLink,
  FileText,
  GitFork,
  Layers,
  ListChecks,
  Loader2,
  Lock,
  Maximize2,
  Minimize2,
  PanelRightOpen,
  PenTool,
  RefreshCw,
  Search,
  Sheet,
  SlidersHorizontal,
  Table2,
  Trash2,
  type LucideIcon,
} from 'lucide-react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FileSuiteIcon, inferSuiteKind, stripSuiteExtension } from '@/components/shell/FileSuiteIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { isSidePeekEnabled, openInSidePeekIfEnabled } from '@/features/shell-power/sidePeekStore'
import { apiRequest, KanriApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import { isSuiteEnabled, type SuiteKind as CreationSuiteKind } from '@/lib/creation/zeroModalCreate'
import { cn } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import { suggestInternalLinks } from '../api'
import { WikiReadCanvas } from '../components/WikiReadCanvas'

export type SuiteEmbedKind = 'bitable' | 'sheet' | 'form' | 'board' | 'mindnote' | 'synced_doc'

export interface SuiteEmbedExtensionOptions {
  defaultSpaceId?: string
}

const VALID_EMBED_KINDS: ReadonlySet<SuiteEmbedKind> = new Set([
  'bitable',
  'sheet',
  'form',
  'board',
  'mindnote',
  'synced_doc',
])

const DEFAULT_EMBED_HEIGHT = 420
const HEIGHT_PRESETS = [320, 420, 600] as const

interface EmbedKindMeta {
  kind: SuiteEmbedKind
  creationSuite: CreationSuiteKind
  icon: LucideIcon
  labelKey: string
  defaultLabel: string
  accentClass: string
}

const EMBED_KIND_META: Record<SuiteEmbedKind, EmbedKindMeta> = {
  bitable: {
    kind: 'bitable',
    creationSuite: 'bitable',
    icon: Table2,
    labelKey: 'cloudDocs.embed.kindBitable',
    defaultLabel: 'Bitable',
    accentClass: 'text-indigo-500 bg-indigo-500/10',
  },
  sheet: {
    kind: 'sheet',
    creationSuite: 'sheet',
    icon: Sheet,
    labelKey: 'cloudDocs.embed.kindSheet',
    defaultLabel: 'Sheet',
    accentClass: 'text-emerald-600 bg-emerald-500/10',
  },
  form: {
    kind: 'form',
    creationSuite: 'form',
    icon: ListChecks,
    labelKey: 'cloudDocs.embed.kindForm',
    defaultLabel: 'Form',
    accentClass: 'text-violet-500 bg-violet-500/10',
  },
  board: {
    kind: 'board',
    creationSuite: 'whiteboard',
    icon: PenTool,
    labelKey: 'cloudDocs.embed.kindBoard',
    defaultLabel: 'Whiteboard',
    accentClass: 'text-pink-500 bg-pink-500/10',
  },
  mindnote: {
    kind: 'mindnote',
    creationSuite: 'mindnote',
    icon: GitFork,
    labelKey: 'cloudDocs.embed.kindMindnote',
    defaultLabel: 'MindNote',
    accentClass: 'text-cyan-600 bg-cyan-500/10',
  },
  synced_doc: {
    kind: 'synced_doc',
    creationSuite: 'doc',
    icon: FileText,
    labelKey: 'cloudDocs.embed.kindSyncedDoc',
    defaultLabel: 'Synced Doc',
    accentClass: 'text-blue-500 bg-blue-500/10',
  },
}

function normalizeEmbedKind(raw: unknown): SuiteEmbedKind {
  const s = String(raw || '')
    .trim()
    .toLowerCase()
  if (VALID_EMBED_KINDS.has(s as SuiteEmbedKind)) return s as SuiteEmbedKind
  if (s === 'whiteboard') return 'board'
  if (s === 'doc' || s === 'synced') return 'synced_doc'
  return 'bitable'
}

function inferEmbedKindFromNode(name: string, kind?: string, mimeType?: string): SuiteEmbedKind | null {
  const suite = inferSuiteKind(name, kind, mimeType)
  switch (suite) {
    case 'bitable':
      return 'bitable'
    case 'sheet':
      return 'sheet'
    case 'form':
      return 'form'
    case 'whiteboard':
      return 'board'
    case 'mindnote':
      return 'mindnote'
    case 'doc':
      return 'synced_doc'
    default:
      return null
  }
}

function clampHeight(raw: unknown): number {
  const n = Number(raw)
  if (!Number.isFinite(n) || n < 180) return DEFAULT_EMBED_HEIGHT
  return Math.min(960, Math.round(n))
}

interface FeatureFlagEvalBatch {
  flags?: Record<
    string,
    {
      key: string
      enabled: boolean
      reason?: string
      killSwitched?: boolean
    }
  >
}

function useLiveEmbedsFeatureFlag(): { enabled: boolean; loading: boolean } {
  const query = useQuery({
    queryKey: ['feature-flags', 'web.cloud_docs.live_embeds'],
    queryFn: async ({ signal }) => {
      try {
        return await apiRequest<FeatureFlagEvalBatch>('/api/v1/feature-flags/evaluate', {
          query: { keys: 'web.cloud_docs.live_embeds' },
          signal,
        })
      } catch {
        return null
      }
    },
    staleTime: 60_000,
    retry: false,
  })

  const flag = query.data?.flags?.['web.cloud_docs.live_embeds']
  if (!flag) {
    return { enabled: true, loading: query.isLoading }
  }
  if (flag.killSwitched) {
    return { enabled: false, loading: false }
  }
  if (flag.reason === 'not_found') {
    return { enabled: true, loading: false }
  }
  return { enabled: Boolean(flag.enabled), loading: false }
}

function extractSpaceIdFromLocation(): string {
  if (typeof window === 'undefined') return ''
  const match = /^\/s\/([^/]+)/.exec(window.location.pathname)
  return match?.[1] ? decodeURIComponent(match[1]) : ''
}

// ---------------------------------------------------------------------------
// Lightweight, crash-safe live previews for each Kanri suite JSON / Markdown
// ---------------------------------------------------------------------------

function BitableLivePreview({ raw }: { raw: string }) {
  const { t } = useTranslation('kanri')
  const parsed = useMemo(() => {
    try {
      const obj = JSON.parse(raw) as {
        tables?: Array<{
          id?: string
          name?: string
          fields?: Array<{ id?: string; name?: string; type?: string }>
          records?: Array<{ id?: string; fields?: Record<string, unknown> }>
        }>
      }
      return Array.isArray(obj?.tables) ? obj.tables : []
    } catch {
      return []
    }
  }, [raw])

  const [activeTableIdx, setActiveTableIdx] = useState(0)
  const table = parsed[activeTableIdx] ?? parsed[0]

  if (!table) {
    return (
      <div className="flex h-full items-center justify-center p-6 text-xs text-muted-foreground">
        {t('cloudDocs.embed.emptyBitable', { defaultValue: 'Empty Bitable — open to add tables and records.' })}
      </div>
    )
  }

  const fields = (table.fields ?? []).slice(0, 6)
  const records = (table.records ?? []).slice(0, 12)

  return (
    <div className="flex h-full flex-col">
      {parsed.length > 1 && (
        <div className="flex items-center gap-1 border-b border-border/50 bg-muted/25 px-3 py-1.5">
          {parsed.map((tbl, idx) => (
            <button
              key={tbl.id ?? idx}
              type="button"
              onClick={() => setActiveTableIdx(idx)}
              className={cn(
                'rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors',
                idx === activeTableIdx
                  ? 'bg-background text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {tbl.name || `Table ${idx + 1}`}
            </button>
          ))}
        </div>
      )}
      <div className="flex-1 overflow-auto">
        {fields.length === 0 ? (
          <div className="flex h-full items-center justify-center p-6 text-xs text-muted-foreground">
            {t('cloudDocs.embed.noColumns', { defaultValue: 'No columns defined yet.' })}
          </div>
        ) : (
          <table className="w-full border-collapse text-left text-xs">
            <thead className="sticky top-0 bg-muted/40 text-[11px] text-muted-foreground">
              <tr>
                {fields.map((f, i) => (
                  <th
                    key={f.id ?? i}
                    className="border-b border-r border-border/50 px-3 py-2 font-medium last:border-r-0"
                  >
                    {f.name || `Field ${i + 1}`}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {records.length === 0 ? (
                <tr>
                  <td
                    colSpan={fields.length}
                    className="px-3 py-8 text-center text-xs text-muted-foreground"
                  >
                    {t('cloudDocs.embed.noRecords', { defaultValue: 'No records yet.' })}
                  </td>
                </tr>
              ) : (
                records.map((rec, rIdx) => (
                  <tr key={rec.id ?? rIdx} className="border-b border-border/40 hover:bg-muted/20">
                    {fields.map((f, fIdx) => {
                      const val = rec.fields?.[f.id ?? ''] ?? rec.fields?.[f.name ?? '']
                      const display =
                        val === null || val === undefined
                          ? ''
                          : Array.isArray(val)
                            ? val.map(String).join(', ')
                            : typeof val === 'object'
                              ? JSON.stringify(val)
                              : String(val)
                      return (
                        <td
                          key={f.id ?? fIdx}
                          className="max-w-[200px] truncate border-r border-border/40 px-3 py-1.5 text-foreground/90 last:border-r-0"
                        >
                          {display || <span className="text-muted-foreground/40">—</span>}
                        </td>
                      )
                    })}
                  </tr>
                ))
              )}
            </tbody>
          </table>
        )}
      </div>
    </div>
  )
}

function SheetLivePreview({ raw }: { raw: string }) {
  const { t } = useTranslation('kanri')
  const sheets = useMemo(() => {
    try {
      const obj = JSON.parse(raw) as {
        sheets?:
          | Array<{ id?: string; name?: string; cellData?: Record<string, Record<string, { v?: unknown }>> }>
          | Record<string, { id?: string; name?: string; cellData?: Record<string, Record<string, { v?: unknown }>> }>
      }
      if (Array.isArray(obj?.sheets)) return obj.sheets
      if (obj?.sheets && typeof obj.sheets === 'object') return Object.values(obj.sheets)
      return []
    } catch {
      return []
    }
  }, [raw])

  const [activeIdx, setActiveIdx] = useState(0)
  const sheet = sheets[activeIdx] ?? sheets[0]

  const grid = useMemo(() => {
    const cellData = sheet?.cellData ?? {}
    const rowKeys = Object.keys(cellData)
      .map(Number)
      .filter((n) => Number.isFinite(n))
      .sort((a, b) => a - b)
      .slice(0, 15)
    let maxCol = 0
    for (const r of rowKeys) {
      const cols = Object.keys(cellData[String(r)] ?? {})
        .map(Number)
        .filter((n) => Number.isFinite(n))
      for (const c of cols) {
        if (c > maxCol) maxCol = c
      }
    }
    const colCount = Math.min(8, Math.max(rowKeys.length > 0 ? maxCol + 1 : 0, 0))
    return { rowKeys, colCount, cellData }
  }, [sheet])

  if (!sheet || grid.rowKeys.length === 0) {
    return (
      <div className="flex h-full items-center justify-center p-6 text-xs text-muted-foreground">
        {t('cloudDocs.embed.emptySheet', { defaultValue: 'Empty spreadsheet — open to edit cells.' })}
      </div>
    )
  }

  return (
    <div className="flex h-full flex-col">
      {sheets.length > 1 && (
        <div className="flex items-center gap-1 border-b border-border/50 bg-muted/25 px-3 py-1.5">
          {sheets.map((sh, idx) => (
            <button
              key={sh.id ?? idx}
              type="button"
              onClick={() => setActiveIdx(idx)}
              className={cn(
                'rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors',
                idx === activeIdx
                  ? 'bg-background text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {sh.name || `Sheet ${idx + 1}`}
            </button>
          ))}
        </div>
      )}
      <div className="flex-1 overflow-auto">
        <table className="w-full border-collapse text-left text-xs tabular-nums">
          <thead className="sticky top-0 bg-muted/40 text-[10px] text-muted-foreground">
            <tr>
              <th className="w-9 border-b border-r border-border/50 px-2 py-1 text-center">#</th>
              {Array.from({ length: grid.colCount }, (_, c) => (
                <th
                  key={c}
                  className="border-b border-r border-border/50 px-2.5 py-1 font-medium last:border-r-0"
                >
                  {String.fromCharCode(65 + c)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {grid.rowKeys.map((r) => (
              <tr key={r} className="border-b border-border/40">
                <td className="border-r border-border/50 bg-muted/20 px-2 py-1 text-center text-[10px] text-muted-foreground">
                  {r + 1}
                </td>
                {Array.from({ length: grid.colCount }, (_, c) => {
                  const val = grid.cellData[String(r)]?.[String(c)]?.v
                  return (
                    <td
                      key={c}
                      className="max-w-[160px] truncate border-r border-border/40 px-2.5 py-1 text-foreground/90 last:border-r-0"
                    >
                      {val !== undefined && val !== null ? String(val) : ''}
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}

function FormLivePreview({ raw }: { raw: string }) {
  const { t } = useTranslation('kanri')
  const parsed = useMemo(() => {
    try {
      const obj = JSON.parse(raw) as {
        title?: string
        description?: string
        fields?: Array<{ id?: string; label?: string; title?: string; type?: string; required?: boolean }>
      }
      return {
        title: obj.title || '',
        description: obj.description || '',
        fields: Array.isArray(obj.fields) ? obj.fields : [],
      }
    } catch {
      return { title: '', description: '', fields: [] }
    }
  }, [raw])

  return (
    <div className="space-y-3 p-4">
      {parsed.description && (
        <p className="text-xs text-muted-foreground">{parsed.description}</p>
      )}
      {parsed.fields.length === 0 ? (
        <p className="py-6 text-center text-xs text-muted-foreground">
          {t('cloudDocs.embed.emptyForm', { defaultValue: 'No questions added yet — open Form Studio to build fields.' })}
        </p>
      ) : (
        <div className="space-y-2">
          {parsed.fields.slice(0, 8).map((field, idx) => (
            <div
              key={field.id ?? idx}
              className="flex items-center justify-between gap-2 rounded-lg bg-muted/35 px-3 py-2 text-xs"
            >
              <span className="truncate font-medium text-foreground">
                {idx + 1}. {field.label || field.title || `Question ${idx + 1}`}
                {field.required && <span className="ml-1 text-destructive">*</span>}
              </span>
              {field.type && (
                <Badge variant="secondary" className="h-5 shrink-0 px-1.5 text-[10px]">
                  {field.type}
                </Badge>
              )}
            </div>
          ))}
          {parsed.fields.length > 8 && (
            <p className="text-center text-[11px] text-muted-foreground">
              +{parsed.fields.length - 8}{' '}
              {t('cloudDocs.embed.moreFields', { defaultValue: 'more questions' })}
            </p>
          )}
        </div>
      )}
    </div>
  )
}

function BoardLivePreview({ raw }: { raw: string }) {
  const { t } = useTranslation('kanri')
  const summary = useMemo(() => {
    try {
      const obj = JSON.parse(raw) as {
        elements?: Array<{ type?: string; text?: string; isDeleted?: boolean }>
      }
      const active = (Array.isArray(obj?.elements) ? obj.elements : []).filter((el) => !el.isDeleted)
      const texts = active
        .map((el) => (typeof el.text === 'string' ? el.text.trim() : ''))
        .filter(Boolean)
        .slice(0, 6)
      return { count: active.length, texts }
    } catch {
      return { count: 0, texts: [] as string[] }
    }
  }, [raw])

  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 bg-muted/15 p-6 text-center">
      <div className="flex size-11 items-center justify-center rounded-2xl bg-pink-500/10 text-pink-500">
        <PenTool className="size-5" />
      </div>
      <div className="space-y-1">
        <p className="text-xs font-medium text-foreground">
          {summary.count > 0
            ? t('cloudDocs.embed.boardElementsCount', {
                count: summary.count,
                defaultValue: '{{count}} whiteboard elements on canvas',
              })
            : t('cloudDocs.embed.emptyBoard', {
                defaultValue: 'Blank whiteboard canvas — open to sketch and diagram.',
              })}
        </p>
        {summary.texts.length > 0 && (
          <div className="mt-2 flex flex-wrap justify-center gap-1.5">
            {summary.texts.map((txt, idx) => (
              <span
                key={idx}
                className="max-w-[180px] truncate rounded-md bg-background px-2 py-0.5 text-[11px] text-muted-foreground shadow-xs"
              >
                {txt}
              </span>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

interface MindTreeNode {
  id?: string
  text?: string
  label?: string
  children?: MindTreeNode[]
}

function MindNodeBranch({ item, depth }: { item: MindTreeNode; depth: number }) {
  if (depth > 3) return null
  const label = item.text || item.label || 'Untitled node'
  const children = Array.isArray(item.children) ? item.children : []
  return (
    <li className="space-y-1">
      <div className="flex items-center gap-1.5 text-xs">
        <span
          className={cn(
            'inline-block size-1.5 shrink-0 rounded-full',
            depth === 0 ? 'bg-cyan-500' : depth === 1 ? 'bg-primary/70' : 'bg-muted-foreground/50',
          )}
        />
        <span className={cn(depth === 0 ? 'font-semibold text-foreground' : 'text-foreground/85')}>
          {label}
        </span>
      </div>
      {children.length > 0 && (
        <ul className="ml-3.5 space-y-1 border-l border-border/60 pl-3">
          {children.slice(0, 8).map((child, idx) => (
            <MindNodeBranch key={child.id ?? idx} item={child} depth={depth + 1} />
          ))}
        </ul>
      )}
    </li>
  )
}

function MindNoteLivePreview({ raw }: { raw: string }) {
  const { t } = useTranslation('kanri')
  const root = useMemo<MindTreeNode | null>(() => {
    try {
      const obj = JSON.parse(raw) as { root?: MindTreeNode }
      return obj?.root ?? null
    } catch {
      return null
    }
  }, [raw])

  if (!root) {
    return (
      <div className="flex h-full items-center justify-center p-6 text-xs text-muted-foreground">
        {t('cloudDocs.embed.emptyMindnote', { defaultValue: 'Empty MindNote — open to map ideas.' })}
      </div>
    )
  }

  return (
    <div className="p-4">
      <ul className="space-y-1">
        <MindNodeBranch item={root} depth={0} />
      </ul>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Interactive Node Picker when `nodeId` is empty
// ---------------------------------------------------------------------------

function SuiteEmbedPicker({
  spaceId,
  initialKind,
  editable,
  onSelectNode,
  onDelete,
}: {
  spaceId: string
  initialKind: SuiteEmbedKind
  editable: boolean
  onSelectNode: (target: {
    spaceId: string
    nodeId: string
    embedKind: SuiteEmbedKind
    title: string
  }) => void
  onDelete: () => void
}) {
  const { t } = useTranslation('kanri')
  const { siteConfig } = useBootstrap()
  const [filterKind, setFilterKind] = useState<SuiteEmbedKind | 'all'>(
    initialKind === 'synced_doc' ? 'synced_doc' : 'all',
  )
  const [search, setSearch] = useState('')

  const enabledSuites = siteConfig?.portal?.workspaceEnabledSuites
  const availableKinds = useMemo(
    () =>
      (Object.keys(EMBED_KIND_META) as SuiteEmbedKind[]).filter((k) =>
        isSuiteEnabled(EMBED_KIND_META[k].creationSuite, enabledSuites),
      ),
    [enabledSuites],
  )

  const treeQ = useQuery({
    queryKey: ['embed-picker-tree', spaceId],
    queryFn: ({ signal }) => nodesAPI.listTree(spaceId, { pageSize: 100, signal }),
    enabled: Boolean(spaceId),
    staleTime: 20_000,
  })

  const searchQ = useQuery({
    queryKey: ['embed-picker-search', spaceId, search.trim()],
    queryFn: ({ signal }) =>
      suggestInternalLinks({
        spaceId: spaceId || undefined,
        q: search.trim(),
        limit: 24,
        signal,
      }),
    enabled: Boolean(search.trim().length >= 1),
    staleTime: 10_000,
  })

  const candidates = useMemo(() => {
    const q = search.trim().toLowerCase()
    const list: Array<{
      spaceId: string
      nodeId: string
      name: string
      embedKind: SuiteEmbedKind
      kind?: string
      mimeType?: string
    }> = []
    const seen = new Set<string>()

    const pushCandidate = (
      sid: string,
      nid: string,
      name: string,
      kind?: string,
      mimeType?: string,
    ) => {
      const key = `${sid}:${nid}`
      if (seen.has(key)) return
      const inferred = inferEmbedKindFromNode(name, kind, mimeType)
      if (!inferred) return
      if (!availableKinds.includes(inferred)) return
      if (filterKind !== 'all' && inferred !== filterKind) return
      if (q && !name.toLowerCase().includes(q)) return
      seen.add(key)
      list.push({ spaceId: sid, nodeId: nid, name, embedKind: inferred, kind, mimeType })
    }

    for (const item of searchQ.data ?? []) {
      pushCandidate(item.spaceId, item.nodeId, item.name || item.title)
    }
    for (const node of treeQ.data?.items ?? []) {
      if (node.kind === 'folder') continue
      pushCandidate(spaceId, node.nodeId, node.name, node.kind, node.mimeType)
    }
    return list
  }, [availableKinds, filterKind, search, searchQ.data, spaceId, treeQ.data?.items])

  const loading = treeQ.isLoading || (search.trim().length > 0 && searchQ.isLoading)

  return (
    <div
      contentEditable={false}
      className="my-4 rounded-xl border border-border/70 bg-card p-4 shadow-xs"
      data-testid="suite-embed-picker"
    >
      <div className="mb-3 flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="flex size-7 items-center justify-center rounded-lg bg-primary/10 text-primary">
            <Layers className="size-4" />
          </span>
          <div>
            <p className="text-xs font-semibold text-foreground">
              {initialKind === 'synced_doc'
                ? t('cloudDocs.embed.pickSyncedTitle', { defaultValue: 'Embed a Synced Document' })
                : t('cloudDocs.embed.pickSuiteTitle', { defaultValue: 'Embed a Kanri Suite Item' })}
            </p>
            <p className="text-[11px] text-muted-foreground">
              {t('cloudDocs.embed.pickDesc', {
                defaultValue: 'Select a Bitable, Sheet, Form, Whiteboard, MindNote, or Doc from this space.',
              })}
            </p>
          </div>
        </div>
        {editable && (
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="size-7 text-muted-foreground hover:text-destructive"
            onClick={onDelete}
            aria-label={t('cloudDocs.blocks.deleteBlock', { defaultValue: 'Delete block' })}
          >
            <Trash2 className="size-3.5" />
          </Button>
        )}
      </div>

      {/* Filter pills */}
      <div className="mb-2.5 flex flex-wrap items-center gap-1">
        <button
          type="button"
          onClick={() => setFilterKind('all')}
          className={cn(
            'rounded-md px-2 py-1 text-[11px] font-medium transition-colors',
            filterKind === 'all'
              ? 'bg-primary text-primary-foreground'
              : 'bg-muted/50 text-muted-foreground hover:text-foreground',
          )}
        >
          {t('common.all', { defaultValue: 'All' })}
        </button>
        {availableKinds.map((kind) => {
          const meta = EMBED_KIND_META[kind]
          return (
            <button
              key={kind}
              type="button"
              onClick={() => setFilterKind(kind)}
              className={cn(
                'rounded-md px-2 py-1 text-[11px] font-medium transition-colors',
                filterKind === kind
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/50 text-muted-foreground hover:text-foreground',
              )}
            >
              {t(meta.labelKey, { defaultValue: meta.defaultLabel })}
            </button>
          )
        })}
      </div>

      {/* Search input */}
      <div className="relative mb-2.5">
        <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={t('cloudDocs.embed.searchPlaceholder', {
            defaultValue: 'Search files in this space…',
          })}
          className="h-8 pl-8 text-xs"
          autoFocus
        />
      </div>

      {/* Candidate list */}
      <div className="max-h-56 space-y-1 overflow-y-auto">
        {loading ? (
          <div className="flex items-center justify-center py-6 text-xs text-muted-foreground">
            <Loader2 className="mr-2 size-3.5 animate-spin" />
            <span>{t('common.loading', { defaultValue: 'Loading…' })}</span>
          </div>
        ) : candidates.length === 0 ? (
          <p className="py-6 text-center text-xs text-muted-foreground">
            {t('cloudDocs.embed.noCandidates', {
              defaultValue: 'No matching suite items found in this space.',
            })}
          </p>
        ) : (
          candidates.map((item) => {
            const meta = EMBED_KIND_META[item.embedKind]
            return (
              <button
                key={`${item.spaceId}:${item.nodeId}`}
                type="button"
                onClick={() =>
                  onSelectNode({
                    spaceId: item.spaceId,
                    nodeId: item.nodeId,
                    embedKind: item.embedKind,
                    title: stripSuiteExtension(item.name),
                  })
                }
                className="flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-muted/60"
              >
                <div className="flex min-w-0 items-center gap-2">
                  <FileSuiteIcon
                    name={item.name}
                    kind={item.kind}
                    mimeType={item.mimeType}
                    className="size-4 shrink-0"
                  />
                  <span className="truncate text-xs font-medium text-foreground">
                    {stripSuiteExtension(item.name)}
                  </span>
                </div>
                <Badge variant="secondary" className="h-5 shrink-0 px-1.5 text-[10px]">
                  {t(meta.labelKey, { defaultValue: meta.defaultLabel })}
                </Badge>
              </button>
            )
          })
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Main NodeView Component
// ---------------------------------------------------------------------------

function SuiteEmbedNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  extension,
}: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const { siteConfig } = useBootstrap()
  const options = extension.options as SuiteEmbedExtensionOptions

  const attrSpaceId = String(node.attrs.spaceId || '').trim()
  const effectiveSpaceId = attrSpaceId || options.defaultSpaceId || extractSpaceIdFromLocation()
  const nodeId = String(node.attrs.nodeId || '').trim()
  const embedKind = normalizeEmbedKind(node.attrs.embedKind)
  const attrTitle = String(node.attrs.title || '').trim()
  const height = clampHeight(node.attrs.height)
  const editable = editor.isEditable

  const { enabled: liveEmbedsEnabled } = useLiveEmbedsFeatureFlag()
  const sidePeekAvailable = isSidePeekEnabled(siteConfig)
  const [picking, setPicking] = useState(false)

  const nodeQ = useQuery({
    queryKey: ['node', effectiveSpaceId, nodeId],
    queryFn: ({ signal }) => nodesAPI.getNode(effectiveSpaceId, nodeId, signal),
    enabled: Boolean(effectiveSpaceId && nodeId),
    retry: false,
    staleTime: 30_000,
  })

  const isAclRestricted =
    nodeQ.error instanceof KanriApiError &&
    (nodeQ.error.status === 401 || nodeQ.error.status === 403 || nodeQ.error.status === 404)

  const shouldLoadLiveContent = Boolean(
    effectiveSpaceId && nodeId && liveEmbedsEnabled && !isAclRestricted && nodeQ.data,
  )

  const contentQ = useQuery({
    queryKey: ['node', effectiveSpaceId, nodeId, 'content'],
    queryFn: ({ signal }) => nodesAPI.readNodeTextContent(effectiveSpaceId, nodeId, { signal }),
    enabled: shouldLoadLiveContent,
    retry: false,
    staleTime: 15_000,
  })

  const resolvedTitle =
    (nodeQ.data?.name ? stripSuiteExtension(nodeQ.data.name) : '') ||
    attrTitle ||
    t('cloudDocs.embed.untitled', { defaultValue: 'Embedded Item' })

  const meta = EMBED_KIND_META[embedKind]
  const KindIcon = meta.icon
  const targetHref =
    effectiveSpaceId && nodeId
      ? `/s/${encodeURIComponent(effectiveSpaceId)}/${encodeURIComponent(nodeId)}`
      : ''

  const handleOpenFullPage = useCallback(() => {
    if (!targetHref) return
    router.push(targetHref)
  }, [router, targetHref])

  const handleOpenSidePeek = useCallback(() => {
    if (!effectiveSpaceId || !nodeId) return
    openInSidePeekIfEnabled({
      spaceId: effectiveSpaceId,
      nodeId,
      title: resolvedTitle,
      siteConfig,
      onFallbackNavigate: (href) => router.push(href),
    })
  }, [effectiveSpaceId, nodeId, resolvedTitle, router, siteConfig])

  const handleCycleHeight = () => {
    const idx = HEIGHT_PRESETS.indexOf(height as (typeof HEIGHT_PRESETS)[number])
    const nextHeight = HEIGHT_PRESETS[(idx + 1) % HEIGHT_PRESETS.length] ?? DEFAULT_EMBED_HEIGHT
    updateAttributes({ height: nextHeight })
  }

  // Empty nodeId or user clicked "Change source" -> interactive inline picker
  if (!nodeId || picking) {
    return (
      <NodeViewWrapper data-testid="cloud-doc-suite-embed">
        <SuiteEmbedPicker
          spaceId={effectiveSpaceId}
          initialKind={embedKind}
          editable={editable}
          onSelectNode={(picked) => {
            updateAttributes({
              spaceId: picked.spaceId,
              nodeId: picked.nodeId,
              embedKind: picked.embedKind,
              title: picked.title,
            })
            setPicking(false)
          }}
          onDelete={() => deleteNode()}
        />
      </NodeViewWrapper>
    )
  }

  // Graceful degradation to clickable link card when ACL-restricted or feature flag disabled
  if (!liveEmbedsEnabled || isAclRestricted) {
    return (
      <NodeViewWrapper
        className="my-4"
        data-testid="cloud-doc-suite-embed-card"
      >
        <div
          contentEditable={false}
          className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border/70 bg-card/90 px-4 py-3 shadow-xs transition-colors hover:bg-muted/30"
        >
          <button
            type="button"
            onClick={(e) => {
              if (e.shiftKey) {
                e.preventDefault()
                handleOpenSidePeek()
              } else {
                handleOpenFullPage()
              }
            }}
            className="flex min-w-0 flex-1 items-center gap-3 text-left"
          >
            <span
              className={cn(
                'flex size-9 shrink-0 items-center justify-center rounded-lg',
                meta.accentClass,
              )}
            >
              {isAclRestricted ? <Lock className="size-4" /> : <KindIcon className="size-4" />}
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2">
                <span className="truncate text-sm font-medium text-foreground">
                  {resolvedTitle}
                </span>
                <Badge variant="secondary" className="h-5 shrink-0 px-1.5 text-[10px]">
                  {t(meta.labelKey, { defaultValue: meta.defaultLabel })}
                </Badge>
              </div>
              <p className="mt-0.5 truncate text-xs text-muted-foreground">
                {isAclRestricted
                  ? t('cloudDocs.embed.aclRestrictedHint', {
                      defaultValue: 'Access restricted — click to open and verify permissions.',
                    })
                  : t('cloudDocs.embed.flagDisabledHint', {
                      defaultValue: 'Live embeds are turned off — click to open directly.',
                    })}
              </p>
            </div>
          </button>

          <div className="flex items-center gap-1">
            {sidePeekAvailable && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 gap-1 px-2 text-xs"
                onClick={handleOpenSidePeek}
              >
                <PanelRightOpen className="size-3.5" />
                <span className="hidden sm:inline">
                  {t('cloudDocs.embed.openSidePeek', { defaultValue: 'Peek' })}
                </span>
              </Button>
            )}
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2.5 text-xs"
              onClick={handleOpenFullPage}
            >
              <ExternalLink className="size-3.5" />
              <span>{t('cloudDocs.embed.openFullPage', { defaultValue: 'Open' })}</span>
            </Button>
            {editable && (
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="size-7 text-muted-foreground hover:text-destructive"
                onClick={() => deleteNode()}
                aria-label={t('cloudDocs.blocks.deleteBlock', { defaultValue: 'Delete block' })}
              >
                <Trash2 className="size-3.5" />
              </Button>
            )}
          </div>
        </div>
      </NodeViewWrapper>
    )
  }

  // Live Embedded Frame
  const resolvedNode: SpaceNode | undefined = nodeQ.data
  const rawContent = contentQ.data?.content ?? ''

  return (
    <NodeViewWrapper
      className="my-4"
      data-testid="cloud-doc-suite-embed"
    >
      <div
        contentEditable={false}
        className="overflow-hidden rounded-xl border border-border/75 bg-card shadow-xs"
      >
        {/* Sleek Embedded Frame Header */}
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 bg-muted/25 px-3.5 py-2">
          <div className="flex min-w-0 items-center gap-2">
            {resolvedNode ? (
              <FileSuiteIcon
                name={resolvedNode.name}
                kind={resolvedNode.kind}
                mimeType={resolvedNode.mimeType}
                className="size-4 shrink-0"
              />
            ) : (
              <KindIcon className="size-4 shrink-0 text-primary" />
            )}
            <button
              type="button"
              onClick={(e) => {
                if (e.shiftKey) {
                  e.preventDefault()
                  handleOpenSidePeek()
                } else {
                  handleOpenFullPage()
                }
              }}
              className="truncate text-xs font-semibold text-foreground hover:underline"
            >
              {resolvedTitle}
            </button>
            <Badge variant="secondary" className="h-5 shrink-0 px-1.5 text-[10px]">
              {t(meta.labelKey, { defaultValue: meta.defaultLabel })}
            </Badge>
          </div>

          <div className="flex items-center gap-1">
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="size-7 text-muted-foreground hover:text-foreground"
              onClick={() => {
                void nodeQ.refetch()
                void contentQ.refetch()
              }}
              title={t('common.refresh', { defaultValue: 'Refresh' })}
              aria-label={t('common.refresh', { defaultValue: 'Refresh' })}
            >
              <RefreshCw
                className={cn('size-3.5', (nodeQ.isFetching || contentQ.isFetching) && 'animate-spin')}
              />
            </Button>

            {sidePeekAvailable && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
                onClick={handleOpenSidePeek}
                data-testid="suite-embed-peek-btn"
              >
                <PanelRightOpen className="size-3.5" />
                <span className="hidden sm:inline">
                  {t('cloudDocs.embed.openSidePeek', { defaultValue: 'Side Peek' })}
                </span>
              </Button>
            )}

            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
              onClick={handleOpenFullPage}
              data-testid="suite-embed-open-btn"
            >
              <ArrowUpRight className="size-3.5" />
              <span className="hidden sm:inline">
                {t('cloudDocs.embed.openFullPage', { defaultValue: 'Full Page' })}
              </span>
            </Button>

            {editable && (
              <>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7 text-muted-foreground hover:text-foreground"
                  onClick={handleCycleHeight}
                  title={t('cloudDocs.embed.resizeHeight', { defaultValue: 'Toggle embed height' })}
                  aria-label={t('cloudDocs.embed.resizeHeight', { defaultValue: 'Toggle embed height' })}
                >
                  {height >= 600 ? (
                    <Minimize2 className="size-3.5" />
                  ) : (
                    <Maximize2 className="size-3.5" />
                  )}
                </Button>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7 text-muted-foreground hover:text-foreground"
                  onClick={() => setPicking(true)}
                  title={t('cloudDocs.embed.changeSource', { defaultValue: 'Change embedded item' })}
                  aria-label={t('cloudDocs.embed.changeSource', { defaultValue: 'Change embedded item' })}
                >
                  <SlidersHorizontal className="size-3.5" />
                </Button>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7 text-muted-foreground hover:text-destructive"
                  onClick={() => deleteNode()}
                  aria-label={t('cloudDocs.blocks.deleteBlock', { defaultValue: 'Delete block' })}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              </>
            )}
          </div>
        </div>

        {/* Live Embed Body */}
        <div
          style={{ height }}
          className="w-full overflow-y-auto bg-background"
        >
          {nodeQ.isLoading || contentQ.isLoading ? (
            <div className="flex h-full items-center justify-center text-xs text-muted-foreground">
              <Loader2 className="mr-2 size-4 animate-spin" />
              <span>{t('common.loading', { defaultValue: 'Loading…' })}</span>
            </div>
          ) : embedKind === 'synced_doc' ? (
            <div className="p-4">
              <WikiReadCanvas markdown={rawContent} />
            </div>
          ) : embedKind === 'bitable' ? (
            <BitableLivePreview raw={rawContent} />
          ) : embedKind === 'sheet' ? (
            <SheetLivePreview raw={rawContent} />
          ) : embedKind === 'form' ? (
            <FormLivePreview raw={rawContent} />
          ) : embedKind === 'board' ? (
            <BoardLivePreview raw={rawContent} />
          ) : (
            <MindNoteLivePreview raw={rawContent} />
          )}
        </div>
      </div>
    </NodeViewWrapper>
  )
}

// ---------------------------------------------------------------------------
// Markdown container tokenizer & serializer:
// :::embed{spaceId="..." nodeId="..." embedKind="..." title="..." height="420"}
// :::
// ---------------------------------------------------------------------------

const EMBED_DIRECTIVE_RE = /^:::embed\{([^}]*)\}\r?\n(?::::(?:\r?\n|$))?/
const ATTR_PAIR_RE = /([a-zA-Z0-9_]+)="([^"]*)"/g

function parseDirectiveAttrs(rawAttrs: string): Record<string, string> {
  const out: Record<string, string> = {}
  let m: RegExpExecArray | null
  ATTR_PAIR_RE.lastIndex = 0
  while ((m = ATTR_PAIR_RE.exec(rawAttrs)) !== null) {
    if (m[1]) out[m[1]] = m[2] ?? ''
  }
  return out
}

function escapeAttrValue(val: string): string {
  return val.replace(/["}\r\n]/g, ' ').trim()
}

export const SuiteEmbedExtension = Node.create<SuiteEmbedExtensionOptions>({
  name: 'suiteEmbed',
  group: 'block',
  atom: true,
  selectable: true,
  draggable: true,
  priority: 148,

  addOptions() {
    return {
      defaultSpaceId: '',
    }
  },

  addAttributes() {
    return {
      spaceId: { default: '' },
      nodeId: { default: '' },
      embedKind: { default: 'bitable' satisfies SuiteEmbedKind },
      title: { default: '' },
      height: { default: DEFAULT_EMBED_HEIGHT },
    }
  },

  parseHTML() {
    return [
      {
        tag: 'div[data-kanri-embed]',
        getAttrs: (el) => {
          if (!(el instanceof HTMLElement)) return false
          return {
            spaceId: el.getAttribute('data-space-id') || '',
            nodeId: el.getAttribute('data-node-id') || '',
            embedKind: normalizeEmbedKind(el.getAttribute('data-embed-kind')),
            title: el.getAttribute('data-title') || '',
            height: clampHeight(el.getAttribute('data-height')),
          }
        },
      },
    ]
  },

  renderHTML({ HTMLAttributes }) {
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-kanri-embed': 'true',
        'data-space-id': String(HTMLAttributes.spaceId || ''),
        'data-node-id': String(HTMLAttributes.nodeId || ''),
        'data-embed-kind': normalizeEmbedKind(HTMLAttributes.embedKind),
        'data-title': String(HTMLAttributes.title || ''),
        'data-height': String(clampHeight(HTMLAttributes.height)),
      }),
    ]
  },

  markdownTokenizer: {
    name: 'suiteEmbed',
    level: 'block',
    start(src: string) {
      return src.indexOf(':::embed{')
    },
    tokenize(src: string) {
      const m = EMBED_DIRECTIVE_RE.exec(src)
      if (!m) return undefined
      const attrs = parseDirectiveAttrs(m[1] ?? '')
      return {
        type: 'suiteEmbed',
        raw: m[0],
        spaceId: attrs.spaceId || '',
        nodeId: attrs.nodeId || '',
        embedKind: normalizeEmbedKind(attrs.embedKind || attrs.kind || attrs.view),
        title: attrs.title || '',
        height: clampHeight(attrs.height),
      }
    },
  },

  parseMarkdown(token, helpers) {
    const tok = token as {
      spaceId?: string
      nodeId?: string
      embedKind?: string
      title?: string
      height?: number
    }
    return helpers.createNode('suiteEmbed', {
      spaceId: tok.spaceId || '',
      nodeId: tok.nodeId || '',
      embedKind: normalizeEmbedKind(tok.embedKind),
      title: tok.title || '',
      height: clampHeight(tok.height),
    })
  },

  renderMarkdown(node) {
    const spaceId = escapeAttrValue(String(node.attrs?.spaceId || ''))
    const nodeId = escapeAttrValue(String(node.attrs?.nodeId || ''))
    const embedKind = normalizeEmbedKind(node.attrs?.embedKind)
    const title = escapeAttrValue(String(node.attrs?.title || ''))
    const height = clampHeight(node.attrs?.height)
    return `:::embed{spaceId="${spaceId}" nodeId="${nodeId}" embedKind="${embedKind}" title="${title}" height="${height}"}\n:::`
  },

  addNodeView() {
    return ReactNodeViewRenderer(SuiteEmbedNodeView)
  },
})
