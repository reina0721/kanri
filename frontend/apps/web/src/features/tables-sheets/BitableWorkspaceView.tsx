'use client'

import './i18n'

import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useTranslation } from 'react-i18next'
import Papa from 'papaparse'
import {
  BarChart3,
  Calendar as CalendarIcon,
  ClipboardList,
  GanttChart,
  KanbanSquare,
  LayoutGrid,
  List,
  Loader2,
  MoreHorizontal,
  PanelRightOpen,
  Plus,
  Table2,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, nodesAPI, type SpaceNode } from '@/lib/api'
import { realtimeClient } from '@/lib/realtime/realtimeClient'
import { cn } from '@/lib/utils'
import { useBootstrap } from '@/providers/AppProviders'
import {
  isSidePeekEnabled,
  openInSidePeekIfEnabled,
} from '@/features/shell-power/sidePeekStore'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  batchPatchBitableRecords,
  createBitableField,
  createBitableRecord,
  createBitableTable,
  createBitableView,
  deleteBitableField,
  deleteBitableRecord,
  deleteBitableTable,
  deleteBitableView,
  downloadBitableTableXlsx,
  getBitableSnapshot,
  importBitableFile,
  listBitableRecords,
  patchBitableRecord,
  queryBitableRecords,
  resolveUserCards,
  updateBitableField,
  updateBitableView,
  type BitableAggregationFn,
  type BitableBatchPatchItem,
  type BitableField,
  type BitableFieldType,
  type BitableRecord,
  type BitableRecordDoc,
  type BitableRecordGroupSummary,
  type BitableRowHeight,
  type BitableSelectOption,
  type BitableSnapshot,
  type BitableViewFilterGroup,
  type BitableViewSortRule,
  type BitableViewType,
  type DirectoryUserCard,
} from './api'
import {
  ALL_VIEW_TYPES,
  formatCellAsPlainText,
  getFieldOptions,
  getOrderedVisibleFields,
  parseStringArray,
  parseViewConfig,
} from './helpers'
import { BitableFieldDialog } from './BitableFieldPopover'
import { BitableGridView } from './BitableGridView'
import { BitableKanbanView } from './BitableKanbanView'
import {
  BitableCalendarView,
  BitableGalleryView,
  BitableListView,
  BitableTimelineView,
} from './BitableTimelineCalendarViews'
import { BitableDashboardView, BitableFormView } from './BitableFormDashboardViews'
import { BitableRecordSidePeek } from './BitableRecordSidePeek'
import { BitableAutomationsDrawer, BitableViewToolbar } from './BitableToolbarAndDrawers'

export interface BitableWorkspaceViewProps {
  spaceId: string
  node: SpaceNode
  readOnly?: boolean
  onConvertedToSheet?: (created: SpaceNode) => void
}

function ViewTypeIcon({ type, className = 'size-3.5' }: { type: BitableViewType; className?: string }) {
  switch (type) {
    case 'grid':
      return <Table2 className={className} />
    case 'kanban':
      return <KanbanSquare className={className} />
    case 'timeline':
      return <GanttChart className={className} />
    case 'calendar':
      return <CalendarIcon className={className} />
    case 'gallery':
      return <LayoutGrid className={className} />
    case 'list':
      return <List className={className} />
    case 'form':
      return <ClipboardList className={className} />
    case 'dashboard':
      return <BarChart3 className={className} />
  }
}

export function BitableWorkspaceView({
  spaceId,
  node,
  readOnly,
  onConvertedToSheet,
}: BitableWorkspaceViewProps) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const { siteConfig } = useBootstrap()
  const importInputRef = useRef<HTMLInputElement | null>(null)
  const sidePeekEnabled = isSidePeekEnabled(siteConfig)

  const canEdit = useMemo(() => {
    if (readOnly) return false
    if (!node.effectiveCapabilities || node.effectiveCapabilities.length === 0) return true
    return (
      node.effectiveCapabilities.includes('edit') ||
      node.effectiveCapabilities.includes('write') ||
      node.effectiveCapabilities.includes('*')
    )
  }, [readOnly, node.effectiveCapabilities])

  const [snapshot, setSnapshot] = useState<BitableSnapshot | null>(null)
  const [loading, setLoading] = useState(true)
  const [activeTableId, setActiveTableId] = useState('')
  const [activeViewId, setActiveViewId] = useState('')

  const [records, setRecords] = useState<BitableRecord[]>([])
  const [totalRecords, setTotalRecords] = useState(0)
  const [recordGroups, setRecordGroups] = useState<BitableRecordGroupSummary[] | undefined>(undefined)
  const [serverAggregations, setServerAggregations] = useState<Record<string, unknown> | undefined>(
    undefined,
  )
  const [searchQuery, setSearchQuery] = useState('')
  const [convertingSheet, setConvertingSheet] = useState(false)

  // Local directory user card cache + linked relation records cache
  const [usersById, setUsersById] = useState<Record<string, DirectoryUserCard>>({})
  const resolvedUserIdsRef = useRef<Set<string>>(new Set())
  const [relationRecordsByTable, setRelationRecordsByTable] = useState<
    Record<string, BitableRecord[]>
  >({})
  // Per-record optimistic concurrency version tracker, committed cell snapshot & serialized PATCH queue
  const recordVersionMapRef = useRef<Map<string, number>>(new Map())
  const committedCellsMapRef = useRef<Map<string, Record<string, unknown>>>(new Map())
  const recordPatchQueueRef = useRef<Map<string, Promise<void>>>(new Map())
  const viewConfigSeqRef = useRef(0)

  const flushPendingRecordPatches = useCallback(async () => {
    const pending = Array.from(recordPatchQueueRef.current.values())
    if (pending.length > 0) {
      await Promise.allSettled(pending)
    }
  }, [])

  // Dialogs & Drawers
  const [newTableOpen, setNewTableOpen] = useState(false)
  const [newTableName, setNewTableName] = useState('')
  const [newViewOpen, setNewViewOpen] = useState(false)
  const [newViewName, setNewViewName] = useState('')
  const [newViewType, setNewViewType] = useState<BitableViewType>('grid')
  const [fieldDialogState, setFieldDialogState] = useState<{
    open: boolean
    mode: 'create' | 'edit'
    field: BitableField | null
  }>({ open: false, mode: 'create', field: null })
  const [automationsOpen, setAutomationsOpen] = useState(false)
  const [sidePeekRecordId, setSidePeekRecordId] = useState<string | null>(null)

  const registerUsers = useCallback((list: DirectoryUserCard[]) => {
    if (list.length === 0) return
    setUsersById((prev) => {
      const next = { ...prev }
      for (const u of list) {
        next[u.accountId] = u
        resolvedUserIdsRef.current.add(u.accountId)
      }
      return next
    })
  }, [])

  const resolveUserIds = useCallback(async (ids: string[]) => {
    const missing = Array.from(
      new Set(ids.map((s) => s.trim()).filter((id) => id && !resolvedUserIdsRef.current.has(id))),
    )
    if (missing.length === 0) return
    for (const id of missing) resolvedUserIdsRef.current.add(id)
    const cards = await resolveUserCards(missing)
    if (Object.keys(cards).length > 0) {
      setUsersById((prev) => ({ ...prev, ...cards }))
    }
  }, [])

  const loadSnapshot = useCallback(async () => {
    try {
      const snap = await getBitableSnapshot(spaceId, node.nodeId)
      setSnapshot(snap)
      setActiveTableId((prev) =>
        snap.tables.some((tb) => tb.tableId === prev) ? prev : (snap.tables[0]?.tableId ?? ''),
      )
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setLoading(false)
    }
  }, [spaceId, node.nodeId])

  useEffect(() => {
    setLoading(true)
    void loadSnapshot()
  }, [loadSnapshot])

  const fieldsByTable = useMemo(() => {
    const map: Record<string, BitableField[]> = {}
    for (const f of snapshot?.fields ?? []) {
      if (!map[f.tableId]) map[f.tableId] = []
      map[f.tableId]!.push(f)
    }
    return map
  }, [snapshot?.fields])

  const tableFields = useMemo(
    () =>
      (fieldsByTable[activeTableId] ?? []).slice().sort((a, b) => a.orderIndex - b.orderIndex),
    [fieldsByTable, activeTableId],
  )

  const tableViews = useMemo(
    () =>
      (snapshot?.views ?? [])
        .filter((v) => v.tableId === activeTableId)
        .sort((a, b) => a.orderIndex - b.orderIndex),
    [snapshot?.views, activeTableId],
  )

  useEffect(() => {
    if (tableViews.length === 0) return
    setActiveViewId((prev) =>
      tableViews.some((v) => v.viewId === prev) ? prev : tableViews[0]!.viewId,
    )
  }, [tableViews])

  const activeView = useMemo(
    () => tableViews.find((v) => v.viewId === activeViewId) ?? tableViews[0] ?? null,
    [tableViews, activeViewId],
  )

  const viewConfig = useMemo(() => parseViewConfig(activeView), [activeView])

  const visibleFields = useMemo(
    () => getOrderedVisibleFields(tableFields, viewConfig),
    [tableFields, viewConfig],
  )

  const groupByField = useMemo(
    () =>
      viewConfig.groupBy[0]
        ? tableFields.find((f) => f.fieldId === viewConfig.groupBy[0]) ?? null
        : null,
    [tableFields, viewConfig.groupBy],
  )

  // Server-backed query (POST .../records/query) with filterGroup, sorts, groupBy & aggregations
  const loadRecords = useCallback(
    async (signal?: AbortSignal) => {
      if (!activeTableId) return
      const activeAggs: Record<string, string> = {}
      for (const [fid, fn] of Object.entries(viewConfig.aggregations)) {
        if (fn && fn !== 'none') activeAggs[fid] = fn
      }
      try {
        const res = await queryBitableRecords(
          spaceId,
          node.nodeId,
          activeTableId,
          {
            viewId: activeView?.viewId,
            filterGroup:
              viewConfig.filterGroup.conditions.length > 0 ? viewConfig.filterGroup : undefined,
            sorts: viewConfig.sorts.length > 0 ? viewConfig.sorts : undefined,
            groupBy: viewConfig.groupBy.length > 0 ? viewConfig.groupBy : undefined,
            aggregations: Object.keys(activeAggs).length > 0 ? activeAggs : undefined,
            page: 1,
            pageSize: 500,
          },
          signal,
        )
        if (signal?.aborted) return
        const nextVersions = new Map<string, number>()
        const nextCommittedCells = new Map<string, Record<string, unknown>>()
        for (const item of res.items) {
          nextVersions.set(item.recordId, item.version)
          nextCommittedCells.set(item.recordId, { ...(item.cells ?? {}) })
        }
        recordVersionMapRef.current = nextVersions
        committedCellsMapRef.current = nextCommittedCells
        setRecords(res.items)
        setTotalRecords(res.total)
        setRecordGroups(res.groups)
        setServerAggregations(res.aggregations)
      } catch (err) {
        if (signal?.aborted) return
        // Fallback to basic GET .../records if query fails transiently
        try {
          const fallback = await listBitableRecords(spaceId, node.nodeId, activeTableId, {
            page: 1,
            pageSize: 500,
            signal,
          })
          if (!signal?.aborted) {
            const nextVersions = new Map<string, number>()
            const nextCommittedCells = new Map<string, Record<string, unknown>>()
            for (const item of fallback.items) {
              nextVersions.set(item.recordId, item.version)
              nextCommittedCells.set(item.recordId, { ...(item.cells ?? {}) })
            }
            recordVersionMapRef.current = nextVersions
            committedCellsMapRef.current = nextCommittedCells
            setRecords(fallback.items)
            setTotalRecords(fallback.total)
            setRecordGroups(undefined)
            setServerAggregations(undefined)
          }
        } catch {
          if (!signal?.aborted) toast.error(mapApiError(err).message)
        }
      }
    },
    [
      spaceId,
      node.nodeId,
      activeTableId,
      activeView?.viewId,
      viewConfig.filterGroup,
      viewConfig.sorts,
      viewConfig.groupBy,
      viewConfig.aggregations,
    ],
  )

  useEffect(() => {
    const ctrl = new AbortController()
    void loadRecords(ctrl.signal)
    return () => ctrl.abort()
  }, [loadRecords])

  // Subscribe to realtime updates for this bitable node (skip self-echoes to protect optimistic edits)
  useEffect(() => {
    return realtimeClient.subscribe((msg) => {
      if (msg.nodeId !== node.nodeId) return
      const type = msg.type.toLowerCase()
      if (type === 'bitable.record.updated') {
        const recordId = typeof msg.payload?.recordId === 'string' ? msg.payload.recordId : ''
        const eventVersion =
          typeof msg.payload?.version === 'number' ? msg.payload.version : undefined
        if (recordId && eventVersion !== undefined) {
          const localVer = recordVersionMapRef.current.get(recordId)
          if (localVer !== undefined && eventVersion <= localVer) {
            return
          }
        }
        void loadRecords()
        return
      }
      if (type.startsWith('bitable.')) {
        void loadRecords()
      }
    })
  }, [node.nodeId, loadRecords])

  // Auto-resolve person & created_by user IDs whenever records change
  useEffect(() => {
    const ids: string[] = []
    const personFields = tableFields.filter((f) => f.type === 'person')
    for (const r of records) {
      if (r.createdBy) ids.push(r.createdBy)
      for (const pf of personFields) {
        ids.push(...parseStringArray(r.cells[pf.fieldId]))
      }
    }
    if (ids.length > 0) void resolveUserIds(ids)
  }, [records, tableFields, resolveUserIds])

  const loadRelationRecords = useCallback(
    async (targetTableId: string) => {
      if (!targetTableId || relationRecordsByTable[targetTableId]) return
      try {
        const res = await listBitableRecords(spaceId, node.nodeId, targetTableId, {
          page: 1,
          pageSize: 200,
        })
        setRelationRecordsByTable((prev) => ({ ...prev, [targetTableId]: res.items }))
      } catch {
        // ignore relation load failures
      }
    },
    [spaceId, node.nodeId, relationRecordsByTable],
  )

  // Client-side instant search filter on top of server-queried records
  const displayedRecords = useMemo(() => {
    const q = searchQuery.trim().toLowerCase()
    if (!q) return records
    return records.filter((rec) =>
      tableFields.some((f) =>
        formatCellAsPlainText(rec, f, usersById).toLowerCase().includes(q),
      ),
    )
  }, [records, searchQuery, tableFields, usersById])

  const sidePeekRecord = useMemo(
    () => (sidePeekRecordId ? records.find((r) => r.recordId === sidePeekRecordId) ?? null : null),
    [records, sidePeekRecordId],
  )

  // Persist partial view config update cleanly
  const patchActiveViewConfig = useCallback(
    async (patch: Record<string, unknown>, extra?: { formPublic?: boolean; name?: string }) => {
      if (!activeView) return
      const seq = ++viewConfigSeqRef.current
      const mergedConfig = { ...(activeView.config ?? {}), ...patch }
      // Optimistic local snapshot update so UI reacts immediately
      setSnapshot((prev) =>
        prev
          ? {
              ...prev,
              views: prev.views.map((v) =>
                v.viewId === activeView.viewId
                  ? {
                      ...v,
                      config: mergedConfig,
                      ...(extra?.formPublic !== undefined ? { formPublic: extra.formPublic } : {}),
                      ...(extra?.name !== undefined ? { name: extra.name } : {}),
                    }
                  : v,
              ),
            }
          : prev,
      )
      if (!canEdit) return
      try {
        const updated = await updateBitableView(spaceId, node.nodeId, activeView.viewId, {
          config: mergedConfig,
          ...extra,
        })
        if (seq !== viewConfigSeqRef.current) return
        setSnapshot((prev) =>
          prev
            ? {
                ...prev,
                views: prev.views.map((v) => (v.viewId === updated.viewId ? updated : v)),
              }
            : prev,
        )
      } catch (err) {
        toast.error(mapApiError(err).message)
        // Roll back stale optimistic view config to server truth
        void loadSnapshot()
      }
    },
    [activeView, canEdit, spaceId, node.nodeId, loadSnapshot],
  )

  // Record CRUD handlers
  const handleCreateRecord = useCallback(
    async (cells: Record<string, unknown> = {}): Promise<boolean> => {
      if (!activeTableId || !canEdit) return false
      try {
        const created = await createBitableRecord(spaceId, node.nodeId, activeTableId, { cells })
        recordVersionMapRef.current.set(created.recordId, created.version)
        committedCellsMapRef.current.set(created.recordId, { ...(created.cells ?? {}) })
        setRecords((prev) => [...prev, created])
        setTotalRecords((n) => n + 1)
        return true
      } catch (err) {
        toast.error(mapApiError(err).message)
        return false
      }
    },
    [spaceId, node.nodeId, activeTableId, canEdit],
  )

  const handlePatchCell = useCallback(
    async (record: BitableRecord, fieldId: string, value: unknown) => {
      if (!canEdit) return
      // Optimistic update immediately
      setRecords((prev) =>
        prev.map((r) =>
          r.recordId === record.recordId
            ? { ...r, cells: { ...r.cells, [fieldId]: value } }
            : r,
        ),
      )

      // Serialize PATCHes per recordId so rapid consecutive edits never race on expectedVersion
      const prevTask = recordPatchQueueRef.current.get(record.recordId) ?? Promise.resolve()
      const task = prevTask
        .catch(() => {})
        .then(async () => {
          const expectedVersion =
            recordVersionMapRef.current.get(record.recordId) ?? record.version
          const committedCells = committedCellsMapRef.current.get(record.recordId) ?? record.cells
          const baseCells: Record<string, unknown> = {
            [fieldId]: committedCells ? committedCells[fieldId] : undefined,
          }
          try {
            const updated = await patchBitableRecord(
              spaceId,
              node.nodeId,
              record.tableId,
              record.recordId,
              {
                cells: { [fieldId]: value },
                baseCells,
                ...(typeof expectedVersion === 'number' && expectedVersion > 0
                  ? { expectedVersion }
                  : {}),
              },
            )
            recordVersionMapRef.current.set(updated.recordId, updated.version)
            committedCellsMapRef.current.set(updated.recordId, { ...(updated.cells ?? {}) })
            setRecords((prev) =>
              prev.map((r) =>
                r.recordId === updated.recordId
                  ? {
                      ...updated,
                      // Preserve any newer optimistic cell edits queued behind this request
                      cells:
                        recordPatchQueueRef.current.get(record.recordId) === task
                          ? updated.cells
                          : { ...updated.cells, ...r.cells, [fieldId]: updated.cells[fieldId] },
                    }
                  : r,
              ),
            )
          } catch (err) {
            toast.error(mapApiError(err).message)
            void loadRecords()
          }
        })

      recordPatchQueueRef.current.set(record.recordId, task)
      await task
      if (recordPatchQueueRef.current.get(record.recordId) === task) {
        recordPatchQueueRef.current.delete(record.recordId)
      }
    },
    [spaceId, node.nodeId, canEdit, loadRecords],
  )

  const handleBatchPatch = useCallback(
    async (patches: BitableBatchPatchItem[]) => {
      if (!activeTableId || !canEdit || patches.length === 0) return
      try {
        const pendingTasks = patches
          .map((p) => recordPatchQueueRef.current.get(p.recordId))
          .filter((t): t is Promise<void> => Boolean(t))
        if (pendingTasks.length > 0) {
          await Promise.allSettled(pendingTasks)
        }
        const enrichedPatches = patches.map((p) => {
          const ver = p.expectedVersion ?? recordVersionMapRef.current.get(p.recordId)
          const committedCells = committedCellsMapRef.current.get(p.recordId)
          const baseCells: Record<string, unknown> = p.baseCells ?? {}
          if (!p.baseCells && committedCells) {
            for (const fid of Object.keys(p.cells ?? {})) {
              baseCells[fid] = committedCells[fid]
            }
          }
          return {
            ...p,
            ...(Object.keys(baseCells).length > 0 ? { baseCells } : {}),
            ...(typeof ver === 'number' && ver > 0 ? { expectedVersion: ver } : {}),
          }
        })
        const updated = await batchPatchBitableRecords(
          spaceId,
          node.nodeId,
          activeTableId,
          enrichedPatches,
        )
        const byId = new Map(updated.map((r) => [r.recordId, r]))
        for (const rec of updated) {
          recordVersionMapRef.current.set(rec.recordId, rec.version)
          committedCellsMapRef.current.set(rec.recordId, { ...(rec.cells ?? {}) })
        }
        setRecords((prev) => prev.map((r) => byId.get(r.recordId) ?? r))
        toast.success(t('tablesSheets.toolbar.pasteSuccess', { count: updated.length }))
      } catch (err) {
        toast.error(mapApiError(err).message)
        void loadRecords()
      }
    },
    [spaceId, node.nodeId, activeTableId, canEdit, loadRecords, t],
  )

  const handleDeleteRecord = useCallback(
    async (record: BitableRecord): Promise<boolean> => {
      if (!canEdit) return false
      try {
        await deleteBitableRecord(spaceId, node.nodeId, record.tableId, record.recordId)
        recordVersionMapRef.current.delete(record.recordId)
        committedCellsMapRef.current.delete(record.recordId)
        setRecords((prev) => prev.filter((r) => r.recordId !== record.recordId))
        setTotalRecords((n) => Math.max(0, n - 1))
        toast.success(t('tablesSheets.toolbar.recordDeleted'))
        return true
      } catch (err) {
        toast.error(mapApiError(err).message)
        return false
      }
    },
    [spaceId, node.nodeId, canEdit, t],
  )

  const handleRecordDocSaved = useCallback((recordId: string, doc: BitableRecordDoc) => {
    const plain = (doc.plainText ?? '').trim()
    const contentArr = Array.isArray(doc.docJson?.content) ? doc.docJson.content : []
    const hasDocBody = plain.length > 0 || contentArr.length > 0
    const docPreviewSnippet = plain.length > 180 ? `${plain.slice(0, 180)}…` : plain
    setRecords((prev) =>
      prev.map((r) =>
        r.recordId === recordId
          ? { ...r, hasDocBody, docPreviewSnippet, docUpdatedAt: doc.updatedAt }
          : r,
      ),
    )
  }, [])

  // Field CRUD handlers
  const handleFieldSubmit = async (payload: {
    name: string
    type: BitableFieldType
    config: Record<string, unknown>
  }) => {
    if (!activeTableId) return
    try {
      if (fieldDialogState.mode === 'create') {
        const created = await createBitableField(spaceId, node.nodeId, activeTableId, payload)
        setSnapshot((prev) => (prev ? { ...prev, fields: [...prev.fields, created] } : prev))
        toast.success(t('tablesSheets.toolbar.fieldCreated'))
      } else if (fieldDialogState.field) {
        const updated = await updateBitableField(spaceId, node.nodeId, fieldDialogState.field.fieldId, {
          name: payload.name,
          config: payload.config,
        })
        setSnapshot((prev) =>
          prev
            ? {
                ...prev,
                fields: prev.fields.map((f) => (f.fieldId === updated.fieldId ? updated : f)),
              }
            : prev,
        )
        toast.success(t('tablesSheets.toolbar.fieldUpdated'))
        void loadRecords()
      }
    } catch (err) {
      toast.error(mapApiError(err).message)
      throw err
    }
  }

  const handleDeleteField = useCallback(
    async (field: BitableField) => {
      if (field.primary) {
        toast.error(t('tablesSheets.toolbar.cannotDeletePrimaryField'))
        return
      }
      try {
        await deleteBitableField(spaceId, node.nodeId, field.fieldId)
        setSnapshot((prev) =>
          prev ? { ...prev, fields: prev.fields.filter((f) => f.fieldId !== field.fieldId) } : prev,
        )
        toast.success(t('tablesSheets.toolbar.fieldDeleted'))
      } catch (err) {
        toast.error(mapApiError(err).message)
      }
    },
    [spaceId, node.nodeId, t],
  )

  const handleAppendSelectOption = useCallback(
    async (field: BitableField, opt: BitableSelectOption) => {
      try {
        const existing = getFieldOptions(field)
        const updated = await updateBitableField(spaceId, node.nodeId, field.fieldId, {
          config: { ...(field.config ?? {}), options: [...existing, opt] },
        })
        setSnapshot((prev) =>
          prev
            ? {
                ...prev,
                fields: prev.fields.map((f) => (f.fieldId === updated.fieldId ? updated : f)),
              }
            : prev,
        )
      } catch (err) {
        toast.error(mapApiError(err).message)
        throw err
      }
    },
    [spaceId, node.nodeId],
  )

  const handleResizeField = useCallback(
    (field: BitableField, width: number) => {
      if (!canEdit) return
      void updateBitableField(spaceId, node.nodeId, field.fieldId, { width })
        .then((updated) => {
          setSnapshot((prev) =>
            prev
              ? {
                  ...prev,
                  fields: prev.fields.map((f) => (f.fieldId === updated.fieldId ? updated : f)),
                }
              : prev,
          )
        })
        .catch((err) => {
          toast.error(mapApiError(err).message)
        })
    },
    [spaceId, node.nodeId, canEdit],
  )

  // Import .xlsx / .csv
  const handleImportFile = async (file: File | null) => {
    if (!file) return
    try {
      const res = await importBitableFile(spaceId, node.nodeId, file)
      await loadSnapshot()
      if (res.table?.tableId) setActiveTableId(res.table.tableId)
      toast.success(
        t('tablesSheets.toolbar.importSuccess', {
          table: res.table?.name ?? file.name,
          rows: res.importedRows,
          fields: res.fieldCount,
        }),
      )
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  // Export .xlsx & .csv
  const handleExportXlsx = async () => {
    if (!activeTableId) return
    try {
      await flushPendingRecordPatches()
      const tblName = snapshot?.tables.find((tb) => tb.tableId === activeTableId)?.name
      const filename = `${tblName || node.name.replace(/\.kbase$/i, '')}.xlsx`
      await downloadBitableTableXlsx(spaceId, node.nodeId, activeTableId, filename)
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleExportCsv = () => {
    const headerRow = visibleFields.map((f) => f.name)
    const dataRows = displayedRecords.map((rec) =>
      visibleFields.map((f) => formatCellAsPlainText(rec, f, usersById)),
    )
    const csv = Papa.unparse([headerRow, ...dataRows])
    const blob = new Blob(['\uFEFF' + csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    const tblName = snapshot?.tables.find((tb) => tb.tableId === activeTableId)?.name || 'table'
    a.download = `${tblName}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  // Convert active table -> sibling Online Sheet (.ksheet)
  const handleConvertToSheet = async () => {
    if (convertingSheet || !activeTableId) return
    setConvertingSheet(true)
    try {
      await flushPendingRecordPatches()
      const activeTbl = snapshot?.tables.find((tb) => tb.tableId === activeTableId)
      const baseStem = node.name.replace(/\.kbase$/i, '')
      const sheetName = `${baseStem}-${activeTbl?.name || 'Sheet'}.ksheet`
      const cellData: Record<number, Record<number, { v: string | number }>> = {}

      // Row 0: column headers
      cellData[0] = {}
      visibleFields.forEach((f, cIdx) => {
        cellData[0]![cIdx] = { v: f.name }
      })

      // Data rows
      displayedRecords.forEach((rec, rIdx) => {
        const rowMap: Record<number, { v: string | number }> = {}
        visibleFields.forEach((f, cIdx) => {
          const text = formatCellAsPlainText(rec, f, usersById)
          if (!text) return
          const num = Number(text)
          rowMap[cIdx] =
            f.type === 'number' && Number.isFinite(num) && text.trim() !== ''
              ? { v: num }
              : { v: text }
        })
        if (Object.keys(rowMap).length > 0) cellData[rIdx + 1] = rowMap
      })

      const workbookPayload = JSON.stringify({
        format: 'kanri.univer.v1',
        workbook: {
          id: `wb-${Date.now().toString(36)}`,
          name: sheetName,
          sheetOrder: ['sheet-01'],
          sheets: {
            'sheet-01': {
              id: 'sheet-01',
              name: activeTbl?.name || 'Sheet1',
              rowCount: Math.max(100, displayedRecords.length + 30),
              columnCount: Math.max(26, visibleFields.length + 8),
              cellData,
            },
          },
        },
      })

      const created = await nodesAPI.createFile(spaceId, {
        parentId: node.parentId || undefined,
        name: sheetName,
        content: workbookPayload,
        mimeType: 'application/vnd.kanri.sheet+json',
        changeNote: `Converted from ${node.name}`,
      })
      toast.success(t('tablesSheets.toolbar.convertedToSheetToast', { name: created.name }))
      if (onConvertedToSheet) {
        onConvertedToSheet(created)
      } else {
        router.push(`/s/${spaceId}/${created.nodeId}`)
      }
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setConvertingSheet(false)
    }
  }

  // Table & View creation / deletion
  const handleCreateTable = async (e: FormEvent) => {
    e.preventDefault()
    if (!newTableName.trim()) return
    try {
      const created = await createBitableTable(spaceId, node.nodeId, { name: newTableName.trim() })
      setNewTableName('')
      setNewTableOpen(false)
      await loadSnapshot()
      setActiveTableId(created.tableId)
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleDeleteTable = async (tableId: string) => {
    if ((snapshot?.tables.length ?? 0) <= 1) {
      toast.error(t('tablesSheets.toolbar.cannotDeleteLastTable'))
      return
    }
    try {
      await deleteBitableTable(spaceId, node.nodeId, tableId)
      toast.success(t('tablesSheets.toolbar.tableDeleted'))
      await loadSnapshot()
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleCreateView = async (e: FormEvent) => {
    e.preventDefault()
    if (!newViewName.trim() || !activeTableId) return
    try {
      const created = await createBitableView(spaceId, node.nodeId, activeTableId, {
        name: newViewName.trim(),
        type: newViewType,
      })
      setNewViewName('')
      setNewViewOpen(false)
      await loadSnapshot()
      setActiveViewId(created.viewId)
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  const handleDeleteView = async (viewId: string) => {
    if (tableViews.length <= 1) {
      toast.error(t('tablesSheets.toolbar.cannotDeleteLastView'))
      return
    }
    try {
      await deleteBitableView(spaceId, node.nodeId, viewId)
      toast.success(t('tablesSheets.toolbar.viewDeleted'))
      await loadSnapshot()
    } catch (err) {
      toast.error(mapApiError(err).message)
    }
  }

  if (loading) {
    return (
      <div className="flex h-[60vh] items-center justify-center" data-testid="bitable-loading">
        <Loader2 className="size-6 animate-spin text-muted-foreground" />
      </div>
    )
  }

  const tables = snapshot?.tables ?? []

  return (
    <div
      className="flex h-[calc(100vh-3.5rem)] min-h-[540px] flex-col overflow-hidden bg-background"
      data-testid="bitable-workspace-view"
    >
      <input
        ref={importInputRef}
        type="file"
        accept=".xlsx,.csv,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
        className="hidden"
        onChange={(e) => {
          void handleImportFile(e.target.files?.[0] ?? null)
          e.target.value = ''
        }}
      />

      {/* Row 1: Multi-Table Tabs Bar */}
      <div className="flex shrink-0 items-center gap-1 overflow-x-auto border-b bg-muted/40 px-3 pt-1.5">
        {tables.map((tbl) => {
          const isActive = tbl.tableId === activeTableId
          return (
            <div
              key={tbl.tableId}
              className={cn(
                'group flex items-center gap-1 rounded-t-lg border border-b-0 px-3 py-1.5 text-xs font-medium transition-colors',
                isActive
                  ? 'border-border bg-background text-foreground shadow-2xs'
                  : 'border-transparent text-muted-foreground hover:bg-background/60 hover:text-foreground',
              )}
            >
              <button
                type="button"
                onClick={() => {
                  setSidePeekRecordId(null)
                  setActiveTableId(tbl.tableId)
                }}
                className="flex items-center gap-1.5"
              >
                <Table2 className="size-3.5 text-indigo-500" />
                <span className="max-w-[160px] truncate">{tbl.name}</span>
              </button>
              {canEdit && tables.length > 1 && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <button
                      type="button"
                      className="rounded p-0.5 opacity-0 transition-opacity hover:bg-muted group-hover:opacity-100"
                      aria-label={tbl.name}
                    >
                      <MoreHorizontal className="size-3" />
                    </button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start">
                    <DropdownMenuItem
                      className="text-destructive focus:text-destructive"
                      onClick={() => void handleDeleteTable(tbl.tableId)}
                    >
                      <Trash2 className="size-3.5" />
                      <span>{t('tablesSheets.toolbar.deleteTable')}</span>
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            </div>
          )
        })}

        {canEdit && (
          <button
            type="button"
            onClick={() => {
              setNewTableName('')
              setNewTableOpen(true)
            }}
            className="mb-1 inline-flex h-7 items-center gap-1 rounded-md px-2 text-xs text-muted-foreground hover:bg-background hover:text-primary"
            data-testid="bitable-add-table-btn"
          >
            <Plus className="size-3.5" />
            <span>{t('tablesSheets.toolbar.addTable')}</span>
          </button>
        )}
      </div>

      {/* Row 2: 8-View Switcher Strip */}
      <div className="flex shrink-0 items-center gap-1 overflow-x-auto border-b bg-background px-3 py-1.5">
        {tableViews.map((vw) => {
          const isActive = vw.viewId === activeView?.viewId
          return (
            <div
              key={vw.viewId}
              className={cn(
                'group flex items-center gap-1 rounded-lg px-2.5 py-1 text-xs font-medium transition-colors',
                isActive
                  ? 'bg-accent text-accent-foreground'
                  : 'text-muted-foreground hover:bg-muted hover:text-foreground',
              )}
            >
              <button
                type="button"
                onClick={() => setActiveViewId(vw.viewId)}
                className="flex items-center gap-1.5"
                data-testid={`bitable-view-tab-${vw.type}`}
              >
                <ViewTypeIcon type={vw.type} className="size-3.5" />
                <span className="max-w-[140px] truncate">{vw.name}</span>
              </button>
              {canEdit && tableViews.length > 1 && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <button
                      type="button"
                      className="rounded p-0.5 opacity-0 transition-opacity hover:bg-background group-hover:opacity-100"
                      aria-label={vw.name}
                    >
                      <MoreHorizontal className="size-3" />
                    </button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="start">
                    <DropdownMenuItem
                      className="text-destructive focus:text-destructive"
                      onClick={() => void handleDeleteView(vw.viewId)}
                    >
                      <Trash2 className="size-3.5" />
                      <span>{t('tablesSheets.toolbar.deleteView')}</span>
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            </div>
          )
        })}

        {canEdit && (
          <button
            type="button"
            onClick={() => {
              setNewViewName('')
              setNewViewType('kanban')
              setNewViewOpen(true)
            }}
            className="inline-flex h-7 items-center gap-1 rounded-lg px-2 text-xs text-muted-foreground hover:bg-muted hover:text-primary"
            data-testid="bitable-add-view-btn"
          >
            <Plus className="size-3.5" />
            <span>{t('tablesSheets.toolbar.addView')}</span>
          </button>
        )}

        {/* Right-aligned Universal Side Peek Alignment */}
        <div className="ml-auto flex shrink-0 items-center gap-2 pl-2">
          {sidePeekEnabled && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
              data-testid="bitable-open-side-peek-btn"
              onClick={() => {
                if (sidePeekRecord) {
                  setSidePeekRecordId(null)
                }
                openInSidePeekIfEnabled({
                  spaceId,
                  nodeId: node.nodeId,
                  title: node.name,
                  siteConfig,
                })
              }}
            >
              <PanelRightOpen className="size-3.5" />
              <span className="hidden sm:inline">
                {t('shell.sidePeek.open', { defaultValue: 'Open in Side Peek' })}
              </span>
            </Button>
          )}
        </div>
      </div>

      {/* Row 3: View Control Toolbar */}
      <BitableViewToolbar
        activeViewType={activeView?.type ?? 'grid'}
        fields={tableFields}
        viewConfig={viewConfig}
        searchQuery={searchQuery}
        totalRecords={totalRecords}
        shownRecords={displayedRecords.length}
        canEdit={canEdit}
        convertingSheet={convertingSheet}
        onSearchChange={setSearchQuery}
        onUpdateFilterGroup={(fg: BitableViewFilterGroup) =>
          void patchActiveViewConfig({ filterGroup: fg })
        }
        onUpdateSorts={(sorts: BitableViewSortRule[]) => void patchActiveViewConfig({ sorts })}
        onUpdateGroupBy={(groupBy: string[]) => void patchActiveViewConfig({ groupBy })}
        onUpdateHiddenFields={(hiddenFieldIds: string[]) =>
          void patchActiveViewConfig({ hiddenFieldIds })
        }
        onUpdateFieldOrder={(fieldOrder: string[]) => void patchActiveViewConfig({ fieldOrder })}
        onUpdateRowHeight={(rowHeight: BitableRowHeight) =>
          void patchActiveViewConfig({ rowHeight })
        }
        onOpenAutomations={() => setAutomationsOpen(true)}
        onTriggerImportFile={() => importInputRef.current?.click()}
        onExportXlsx={() => void handleExportXlsx()}
        onExportCsv={handleExportCsv}
        onConvertToSheet={() => void handleConvertToSheet()}
        onCreateRecord={() => void handleCreateRecord({})}
      />

      {/* Row 4: Active View Canvas (All 8 Views) */}
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden p-3">
        {(!activeView || activeView.type === 'grid') && (
          <BitableGridView
            fields={visibleFields}
            records={displayedRecords}
            groups={recordGroups}
            groupByField={groupByField}
            rowHeight={viewConfig.rowHeight}
            aggregations={viewConfig.aggregations}
            serverAggregations={serverAggregations}
            canEdit={canEdit}
            usersById={usersById}
            onRegisterUsers={registerUsers}
            relationRecordsByTable={relationRecordsByTable}
            fieldsByTable={fieldsByTable}
            onLoadRelationRecords={loadRelationRecords}
            onPatchCell={handlePatchCell}
            onBatchPatch={handleBatchPatch}
            onCreateRecord={async (cells) => {
              await handleCreateRecord(cells)
            }}
            onDeleteRecord={async (rec) => {
              await handleDeleteRecord(rec)
            }}
            onOpenSidePeek={(rec) => setSidePeekRecordId(rec.recordId)}
            onOpenAddField={() =>
              setFieldDialogState({ open: true, mode: 'create', field: null })
            }
            onOpenEditField={(field) =>
              setFieldDialogState({ open: true, mode: 'edit', field })
            }
            onDeleteField={handleDeleteField}
            onHideField={(fieldId) =>
              void patchActiveViewConfig({
                hiddenFieldIds: Array.from(new Set([...viewConfig.hiddenFieldIds, fieldId])),
              })
            }
            onSortField={(fieldId, desc) =>
              void patchActiveViewConfig({
                sorts: [{ fieldId, desc }, ...viewConfig.sorts.filter((s) => s.fieldId !== fieldId)],
              })
            }
            onResizeField={handleResizeField}
            onChangeAggregation={(fieldId: string, fn: BitableAggregationFn) =>
              void patchActiveViewConfig({
                aggregations: { ...viewConfig.aggregations, [fieldId]: fn },
              })
            }
            onAppendSelectOption={canEdit ? handleAppendSelectOption : undefined}
          />
        )}

        {activeView?.type === 'kanban' && (
          <BitableKanbanView
            fields={visibleFields}
            records={displayedRecords}
            groupByFieldId={viewConfig.kanbanGroupFieldId}
            canEdit={canEdit}
            usersById={usersById}
            onChangeGroupField={(fid) => void patchActiveViewConfig({ kanbanGroupFieldId: fid })}
            onCreateRecord={async (cells) => {
              await handleCreateRecord(cells)
            }}
            onPatchCell={handlePatchCell}
            onOpenSidePeek={(rec) => setSidePeekRecordId(rec.recordId)}
          />
        )}

        {activeView?.type === 'timeline' && (
          <BitableTimelineView
            fields={tableFields}
            records={displayedRecords}
            startFieldId={viewConfig.dateStartFieldId}
            endFieldId={viewConfig.dateEndFieldId}
            onChangeDateFields={(startId, endId) =>
              void patchActiveViewConfig({ dateStartFieldId: startId, dateEndFieldId: endId })
            }
            onOpenSidePeek={(rec) => setSidePeekRecordId(rec.recordId)}
          />
        )}

        {activeView?.type === 'calendar' && (
          <BitableCalendarView
            fields={tableFields}
            records={displayedRecords}
            dateFieldId={viewConfig.calendarDateFieldId}
            canEdit={canEdit}
            onChangeDateField={(fid) => void patchActiveViewConfig({ calendarDateFieldId: fid })}
            onCreateRecord={async (cells) => {
              await handleCreateRecord(cells)
            }}
            onOpenSidePeek={(rec) => setSidePeekRecordId(rec.recordId)}
          />
        )}

        {activeView?.type === 'gallery' && (
          <BitableGalleryView
            fields={visibleFields}
            records={displayedRecords}
            coverFieldId={viewConfig.galleryCoverFieldId}
            usersById={usersById}
            onChangeCoverField={(fid) => void patchActiveViewConfig({ galleryCoverFieldId: fid })}
            onOpenSidePeek={(rec) => setSidePeekRecordId(rec.recordId)}
          />
        )}

        {activeView?.type === 'list' && (
          <BitableListView
            fields={visibleFields}
            records={displayedRecords}
            canEdit={canEdit}
            usersById={usersById}
            onOpenSidePeek={(rec) => setSidePeekRecordId(rec.recordId)}
            onDeleteRecord={async (rec) => {
              await handleDeleteRecord(rec)
            }}
          />
        )}

        {activeView?.type === 'form' && (
          <BitableFormView
            view={activeView}
            fields={tableFields}
            canEdit={canEdit}
            onTogglePublic={(nextPublic) => patchActiveViewConfig({}, { formPublic: nextPublic })}
            onSubmitForm={(cells) => handleCreateRecord(cells)}
          />
        )}

        {activeView?.type === 'dashboard' && (
          <BitableDashboardView
            fields={tableFields}
            records={displayedRecords}
            viewCount={tableViews.length}
          />
        )}
      </div>

      {/* Notion-Soul Record Side Peek Drawer (21 Fields + TipTap Rich Doc + Comments) */}
      <BitableRecordSidePeek
        open={Boolean(sidePeekRecord)}
        onOpenChange={(open) => {
          if (!open) setSidePeekRecordId(null)
        }}
        spaceId={spaceId}
        nodeId={node.nodeId}
        record={sidePeekRecord}
        fields={tableFields}
        canEdit={canEdit}
        usersById={usersById}
        onRegisterUsers={registerUsers}
        onResolveUserIds={(ids) => void resolveUserIds(ids)}
        relationRecordsByTable={relationRecordsByTable}
        fieldsByTable={fieldsByTable}
        onLoadRelationRecords={loadRelationRecords}
        onPatchCell={handlePatchCell}
        onDeleteRecord={handleDeleteRecord}
        onRecordDocSaved={handleRecordDocSaved}
        onAppendSelectOption={canEdit ? handleAppendSelectOption : undefined}
      />

      {/* Automations Drawer */}
      <BitableAutomationsDrawer
        open={automationsOpen}
        onOpenChange={setAutomationsOpen}
        spaceId={spaceId}
        nodeId={node.nodeId}
        tableId={activeTableId}
        fields={tableFields}
        canEdit={canEdit}
      />

      {/* Add / Edit Field Dialog (All 21 Types) */}
      <BitableFieldDialog
        open={fieldDialogState.open}
        onOpenChange={(open) => setFieldDialogState((prev) => ({ ...prev, open }))}
        mode={fieldDialogState.mode}
        initialField={fieldDialogState.field}
        tables={tables}
        allFields={snapshot?.fields ?? []}
        currentTableId={activeTableId}
        onSubmit={handleFieldSubmit}
        onDelete={handleDeleteField}
      />

      {/* New Table Dialog */}
      <Dialog open={newTableOpen} onOpenChange={setNewTableOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('tablesSheets.toolbar.addTable')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreateTable(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="bitable-new-table">{t('bitable.tableNamePlaceholder')}</Label>
              <Input
                id="bitable-new-table"
                value={newTableName}
                onChange={(e) => setNewTableName(e.target.value)}
                placeholder={t('bitable.tableNamePlaceholder')}
                autoFocus
                required
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setNewTableOpen(false)}>
                {t('tablesSheets.common.cancel')}
              </Button>
              <Button type="submit" disabled={!newTableName.trim()}>
                {t('tablesSheets.common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* New View Dialog (All 8 Views Localized) */}
      <Dialog open={newViewOpen} onOpenChange={setNewViewOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('tablesSheets.toolbar.addView')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreateView(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="bitable-new-view">{t('bitable.viewNamePlaceholder')}</Label>
              <Input
                id="bitable-new-view"
                value={newViewName}
                onChange={(e) => setNewViewName(e.target.value)}
                placeholder={t('bitable.viewNamePlaceholder')}
                autoFocus
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label>{t('tablesSheets.fieldEditor.typeLabel')}</Label>
              <Select
                value={newViewType}
                onValueChange={(v) => setNewViewType(v as BitableViewType)}
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ALL_VIEW_TYPES.map((vt) => (
                    <SelectItem key={vt} value={vt}>
                      <span className="inline-flex items-center gap-2">
                        <ViewTypeIcon type={vt} className="size-3.5 text-muted-foreground" />
                        <span>{t(`tablesSheets.viewTypes.${vt}`)}</span>
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setNewViewOpen(false)}>
                {t('tablesSheets.common.cancel')}
              </Button>
              <Button type="submit" disabled={!newViewName.trim()}>
                {t('tablesSheets.common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
