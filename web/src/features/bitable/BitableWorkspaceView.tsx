import { EmployeeProfileCard } from '@/components/EmployeeProfileCard'
import { DockedSidePanel } from '@kanri/design-system/office'
import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { BreadcrumbsBar } from '@/features/workspace/BreadcrumbsBar'
import * as bitableAPI from '@/lib/api/bitable'
import type {
  BitableFieldType,
  BitableRecord,
  BitableRecordComment,
  BitableSnapshot,
  BitableViewType,
} from '@/lib/api/bitable'
import { resolveApiUrl } from '@/lib/api/client'
import * as nodesAPI from '@/lib/api/nodes'
import { mapApiError } from '@/lib/api/errors'
import type { BreadcrumbItem, Space, SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { formatRelativeTime } from '@/lib/dateLocale'
import { useRealtimeStore } from '@/stores/realtime'
import { useUserDirectoryStore } from '@/stores/userDirectory'
import {
  BarChart3,
  Calendar as CalendarIcon,
  ClipboardList,
  Download,
  FileSpreadsheet,
  FileText,
  GanttChart,
  KanbanSquare,
  LayoutGrid,
  List,
  Loader2,
  Plus,
  Search,
  Send,
  Table2,
  Upload,
  X,
  Zap,
} from 'lucide-react'
import Papa from 'papaparse'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { BitableDashboardView } from './BitableDashboardView'
import { BitableFormView } from './BitableFormView'
import { BitableGridView } from './BitableGridView'
import { BitableKanbanView } from './BitableKanbanView'
import {
  BitableAutomationsDialog,
  BitableCalendarView,
  BitableGalleryView,
  BitableListView,
  BitableTimelineView,
} from './BitableTimelineCalendarViews'

interface BitableWorkspaceViewProps {
  space: Space
  node: SpaceNode
  breadcrumbs: BreadcrumbItem[]
}

export function BitableWorkspaceView({ space, node, breadcrumbs }: BitableWorkspaceViewProps) {
  const { t, i18n } = useTranslation('kanri')
  const navigate = useNavigate()
  const refreshNonce = useRealtimeStore((s) => s.refreshNonce)
  const usersById = useUserDirectoryStore((s) => s.usersById)
  const resolveIds = useUserDirectoryStore((s) => s.resolveIds)
  const canEdit = hasCapability(node.effectiveCapabilities, 'edit')
  const csvInputRef = useRef<HTMLInputElement | null>(null)

  const [snapshot, setSnapshot] = useState<BitableSnapshot | null>(null)
  const [activeTableId, setActiveTableId] = useState<string>('')
  const [activeViewId, setActiveViewId] = useState<string>('')
  const [records, setRecords] = useState<BitableRecord[]>([])
  const [loading, setLoading] = useState(true)
  const [searchQuery, setSearchQuery] = useState('')
  const [automationsOpen, setAutomationsOpen] = useState(false)
  const [creatingRecordPage, setCreatingRecordPage] = useState(false)

  const [newTableOpen, setNewTableOpen] = useState(false)
  const [newTableName, setNewTableName] = useState('')
  const [newViewOpen, setNewViewOpen] = useState(false)
  const [newViewName, setNewViewName] = useState('')
  const [newViewType, setNewViewType] = useState<BitableViewType>('grid')

  const [detailRecord, setDetailRecord] = useState<BitableRecord | null>(null)
  const [recordComments, setRecordComments] = useState<BitableRecordComment[]>([])
  const [commentBody, setCommentBody] = useState('')

  const loadSnapshot = useCallback(async () => {
    try {
      const snap = await bitableAPI.getBitableSnapshot(space.spaceId, node.nodeId)
      setSnapshot(snap)
      setActiveTableId((prev) =>
        snap.tables.some((tb) => tb.tableId === prev) ? prev : (snap.tables[0]?.tableId ?? ''),
      )
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setLoading(false)
    }
  }, [space.spaceId, node.nodeId, t])

  useEffect(() => {
    void loadSnapshot()
  }, [loadSnapshot, refreshNonce])

  const tableFields = useMemo(
    () => (snapshot?.fields ?? []).filter((f) => f.tableId === activeTableId),
    [snapshot, activeTableId],
  )
  const tableViews = useMemo(
    () => (snapshot?.views ?? []).filter((v) => v.tableId === activeTableId),
    [snapshot, activeTableId],
  )

  useEffect(() => {
    if (!tableViews.length) return
    setActiveViewId((prev) =>
      tableViews.some((v) => v.viewId === prev) ? prev : tableViews[0]!.viewId,
    )
  }, [tableViews])

  const loadRecords = useCallback(async () => {
    if (!activeTableId) return
    try {
      const page = await bitableAPI.listBitableRecords(space.spaceId, node.nodeId, activeTableId)
      setRecords(page.items)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }, [space.spaceId, node.nodeId, activeTableId, t])

  useEffect(() => {
    void loadRecords()
  }, [loadRecords, refreshNonce])

  const activeView = useMemo(
    () => tableViews.find((v) => v.viewId === activeViewId) ?? tableViews[0] ?? null,
    [tableViews, activeViewId],
  )

  const handleOpenDetail = async (rec: BitableRecord) => {
    setDetailRecord(rec)
    try {
      const comments = await bitableAPI.listBitableRecordComments(
        space.spaceId,
        node.nodeId,
        rec.tableId,
        rec.recordId,
      )
      setRecordComments(comments)
      const authorIds = Array.from(new Set(comments.map((c) => c.authorAccountId).filter(Boolean)))
      if (authorIds.length > 0) void resolveIds(authorIds)
    } catch {
      setRecordComments([])
    }
  }

  const handleCreateRecord = async (cells: Record<string, unknown> = {}) => {
    if (!activeTableId) return
    try {
      const created = await bitableAPI.createBitableRecord(
        space.spaceId,
        node.nodeId,
        activeTableId,
        cells,
      )
      setRecords((prev) => [...prev, created])
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handlePatchCell = async (rec: BitableRecord, fieldId: string, value: unknown) => {
    try {
      const updated = await bitableAPI.patchBitableRecord(
        space.spaceId,
        node.nodeId,
        rec.tableId,
        rec.recordId,
        { cells: { [fieldId]: value }, expectedVersion: rec.version },
      )
      setRecords((prev) => prev.map((r) => (r.recordId === updated.recordId ? updated : r)))
      setDetailRecord((prev) => (prev?.recordId === updated.recordId ? updated : prev))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
      void loadRecords()
    }
  }

  const handleDeleteRecord = async (recordId: string) => {
    if (!activeTableId) return
    try {
      await bitableAPI.deleteBitableRecord(space.spaceId, node.nodeId, activeTableId, recordId)
      setRecords((prev) => prev.filter((r) => r.recordId !== recordId))
      if (detailRecord?.recordId === recordId) setDetailRecord(null)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleCreateField = async (payload: {
    name: string
    type: BitableFieldType
    config?: Record<string, unknown>
  }) => {
    if (!activeTableId) return
    try {
      await bitableAPI.createBitableField(space.spaceId, node.nodeId, activeTableId, payload)
      await loadSnapshot()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleDeleteField = async (fieldId: string) => {
    try {
      await bitableAPI.deleteBitableField(space.spaceId, node.nodeId, fieldId)
      await loadSnapshot()
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleExportCsv = () => {
    const header = tableFields.map((f) => f.name)
    const rows = records.map((r) =>
      tableFields.map((f) => {
        const v = r.cells[f.fieldId]
        return Array.isArray(v) ? v.join(';') : v ?? ''
      }),
    )
    const csv = Papa.unparse({ fields: header, data: rows })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `${node.name.replace(/\.kbase$/i, '')}.csv`
    a.click()
    URL.revokeObjectURL(url)
  }

  const handleImportSpreadsheet = async (file: File) => {
    try {
      const isXlsx = /\.xlsx$/i.test(file.name)
      const tableName = file.name.replace(/\.(xlsx|csv)$/i, '')
      let payload: { tableName?: string; fileName: string; contentBase64?: string; csvText?: string }
      if (isXlsx) {
        const buf = await file.arrayBuffer()
        const bytes = new Uint8Array(buf)
        let binary = ''
        const chunk = 0x8000
        for (let i = 0; i < bytes.length; i += chunk) {
          binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
        }
        payload = { tableName, fileName: file.name, contentBase64: btoa(binary) }
      } else {
        payload = { tableName, fileName: file.name, csvText: await file.text() }
      }
      const res = await bitableAPI.importBitableSpreadsheet(space.spaceId, node.nodeId, payload)
      await loadSnapshot()
      setActiveTableId(res.table.tableId)
      await loadRecords()
      toast.success(t('bitable.csvImportedToast', { count: res.importedRows }))
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    }
  }

  const handleExportXlsx = () => {
    if (!activeTableId) return
    const url = resolveApiUrl(
      bitableAPI.buildBitableExportXlsxUrl(space.spaceId, node.nodeId, activeTableId),
    )
    const a = document.createElement('a')
    a.href = url
    a.download = `${node.name.replace(/\.kbase$/i, '')}.xlsx`
    a.click()
  }

  const handleOpenOrCreateRecordPage = async (rec: BitableRecord) => {
    if (rec.pageNodeId) {
      navigate(`/s/${space.spaceId}/node/${rec.pageNodeId}`)
      return
    }
    if (!canEdit) return
    setCreatingRecordPage(true)
    try {
      const primary = tableFields.find((f) => f.primary) ?? tableFields[0]
      const titleRaw = primary ? String(rec.cells[primary.fieldId] ?? '').trim() : ''
      const safeTitle = (titleRaw || `Record-${rec.recordId.slice(0, 6)}`).replace(/[\\/:*?"<>|]/g, '-')
      const created = await nodesAPI.createFile(space.spaceId, {
        parentId: node.parentId,
        name: `${safeTitle}.md`,
        content: `# ${titleRaw || safeTitle}\n\n`,
        mimeType: 'text/markdown',
        changeNote: `Linked record page from ${node.name}`,
      })
      const updated = await bitableAPI.patchBitableRecord(
        space.spaceId,
        node.nodeId,
        rec.tableId,
        rec.recordId,
        { cells: {}, pageNodeId: created.nodeId, expectedVersion: rec.version },
      )
      setRecords((prev) => prev.map((r) => (r.recordId === updated.recordId ? updated : r)))
      setDetailRecord(updated)
      navigate(`/s/${space.spaceId}/node/${created.nodeId}?mode=edit`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreatingRecordPage(false)
    }
  }

  if (loading || !snapshot) {
    return (
      <div className="flex min-h-[50vh] items-center justify-center text-muted-foreground">
        <Loader2 className="size-6 animate-spin" />
      </div>
    )
  }

  const viewIcon = (type: BitableViewType) => {
    switch (type) {
      case 'kanban':
        return <KanbanSquare className="size-3.5" />
      case 'timeline':
        return <GanttChart className="size-3.5" />
      case 'calendar':
        return <CalendarIcon className="size-3.5" />
      case 'gallery':
        return <LayoutGrid className="size-3.5" />
      case 'list':
        return <List className="size-3.5" />
      case 'form':
        return <ClipboardList className="size-3.5" />
      case 'dashboard':
        return <BarChart3 className="size-3.5" />
      default:
        return <Table2 className="size-3.5" />
    }
  }

  return (
    <div className="mx-auto w-full max-w-[1600px] space-y-4 px-4 py-5 sm:px-6" data-testid="bitable-workspace">
      <BreadcrumbsBar space={space} breadcrumbs={breadcrumbs} />

      <div className="flex flex-wrap items-center justify-between gap-3 border-b pb-3">
        <div className="flex items-center gap-2.5 min-w-0">
          <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-indigo-500/12 text-indigo-600 dark:text-indigo-400">
            <Table2 className="size-4.5" />
          </span>
          <h1 className="truncate text-xl font-semibold tracking-tight">
            {node.name.replace(/\.kbase$/i, '')}
          </h1>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-48">
            <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
            <Input
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={t('bitable.searchRecords')}
              className="h-8 pl-8 text-xs"
            />
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 text-xs"
            onClick={() => setAutomationsOpen(true)}
            data-testid="bitable-automations-btn"
          >
            <Zap className="size-3.5 text-amber-500" />
            ⚡
          </Button>
          {canEdit && (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8 gap-1.5 text-xs"
                onClick={() => csvInputRef.current?.click()}
              >
                <Upload className="size-3.5" />
                CSV / XLSX
              </Button>
              <input
                ref={csvInputRef}
                type="file"
                accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0]
                  if (f) void handleImportSpreadsheet(f)
                  e.target.value = ''
                }}
              />
            </>
          )}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 text-xs"
            onClick={handleExportXlsx}
          >
            <FileSpreadsheet className="size-3.5" />
            XLSX
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 text-xs"
            onClick={handleExportCsv}
          >
            <Download className="size-3.5" />
            CSV
          </Button>
        </div>
      </div>

      {/* Table tabs + View pills */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1">
          {snapshot.tables.map((tbl) => (
            <button
              key={tbl.tableId}
              type="button"
              onClick={() => setActiveTableId(tbl.tableId)}
              className={`rounded-lg px-3 py-1.5 text-xs font-medium transition-colors ${
                tbl.tableId === activeTableId
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/70 text-muted-foreground hover:text-foreground'
              }`}
            >
              {tbl.name}
            </button>
          ))}
          {canEdit && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setNewTableOpen(true)}
            >
              <Plus className="size-3.5" />
              {t('bitable.addTable')}
            </Button>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1">
          {tableViews.map((vw) => (
            <button
              key={vw.viewId}
              type="button"
              onClick={() => setActiveViewId(vw.viewId)}
              data-testid={`bitable-view-tab-${vw.type}`}
              className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors ${
                vw.viewId === activeView?.viewId
                  ? 'border-primary bg-primary/10 text-primary'
                  : 'border-border bg-background text-muted-foreground hover:text-foreground'
              }`}
            >
              {viewIcon(vw.type)}
              <span>{vw.name}</span>
            </button>
          ))}
          {canEdit && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setNewViewOpen(true)}
              data-testid="bitable-add-view-btn"
            >
              <Plus className="size-3.5" />
              {t('bitable.addView')}
            </Button>
          )}
        </div>
      </div>

      {/* Active View Stage */}
      {activeView?.type === 'kanban' ? (
        <BitableKanbanView
          fields={tableFields}
          records={records}
          groupByFieldId={
            typeof activeView.config?.groupByFieldId === 'string'
              ? activeView.config.groupByFieldId
              : undefined
          }
          canEdit={canEdit}
          onCreateRecord={handleCreateRecord}
          onPatchCell={handlePatchCell}
          onOpenRecordDetail={(r) => void handleOpenDetail(r)}
        />
      ) : activeView?.type === 'timeline' ? (
        <BitableTimelineView
          fields={tableFields}
          records={records}
          onSelectRecord={(r) => void handleOpenDetail(r)}
        />
      ) : activeView?.type === 'calendar' ? (
        <BitableCalendarView
          fields={tableFields}
          records={records}
          onSelectRecord={(r) => void handleOpenDetail(r)}
        />
      ) : activeView?.type === 'gallery' ? (
        <BitableGalleryView
          fields={tableFields}
          records={records}
          onSelectRecord={(r) => void handleOpenDetail(r)}
        />
      ) : activeView?.type === 'list' ? (
        <BitableListView
          fields={tableFields}
          records={records}
          onSelectRecord={(r) => void handleOpenDetail(r)}
        />
      ) : activeView?.type === 'form' ? (
        <BitableFormView
          view={activeView}
          fields={tableFields}
          canEdit={canEdit}
          onTogglePublic={async (nextPublic) => {
            await bitableAPI.updateBitableView(space.spaceId, node.nodeId, activeView.viewId, {
              formPublic: nextPublic,
            })
            await loadSnapshot()
          }}
          onSubmitForm={async (cells) => {
            await handleCreateRecord(cells)
            toast.success(t('bitable.formSubmittedTitle'))
          }}
        />
      ) : activeView?.type === 'dashboard' ? (
        <BitableDashboardView
          fields={tableFields}
          records={records}
          viewCount={tableViews.length}
        />
      ) : (
        <BitableGridView
          fields={tableFields}
          records={records}
          canEdit={canEdit}
          searchQuery={searchQuery}
          onCreateRecord={handleCreateRecord}
          onPatchCell={handlePatchCell}
          onDeleteRecord={handleDeleteRecord}
          onCreateField={handleCreateField}
          onDeleteField={handleDeleteField}
          onOpenRecordDetail={(r) => void handleOpenDetail(r)}
        />
      )}

      <BitableAutomationsDialog
        open={automationsOpen}
        onOpenChange={setAutomationsOpen}
        spaceId={space.spaceId}
        nodeId={node.nodeId}
        tableId={activeTableId}
        fields={tableFields}
        canEdit={canEdit}
      />

      {/* Docked Record Detail & Comments Drawer */}
      <DockedSidePanel
        open={detailRecord !== null}
        onClose={() => setDetailRecord(null)}
        aria-label={t('bitable.recordDetail')}
        data-testid="bitable-record-detail-panel"
      >
        <div className="flex items-center justify-between border-b px-4 py-3">
          <h2 className="text-sm font-semibold">{t('bitable.recordDetail')}</h2>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="h-7 w-7"
            onClick={() => setDetailRecord(null)}
            aria-label={t('common.close')}
          >
            <X className="size-4" />
          </Button>
        </div>
        {detailRecord && (
          <div className="flex h-full flex-col gap-5 p-4 overflow-y-auto">
            {(detailRecord.pageNodeId || canEdit) && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-full justify-start gap-2 text-xs"
                disabled={creatingRecordPage}
                onClick={() => void handleOpenOrCreateRecordPage(detailRecord)}
                data-testid="bitable-open-record-page-btn"
              >
                <FileText className="size-3.5 text-primary" />
                {detailRecord.pageNodeId ? 'Open Linked Page' : 'Create & Open Record Page'}
              </Button>
            )}
            <div className="space-y-3">
              {tableFields.map((f) => {
                const rawVal = detailRecord.computed?.[f.fieldId] ?? detailRecord.cells[f.fieldId]
                return (
                <div key={f.fieldId} className="space-y-1">
                  <p className="text-[11px] font-medium text-muted-foreground">{f.name}</p>
                  <p className="rounded-md border bg-muted/30 px-2.5 py-1.5 text-xs text-foreground">
                    {rawVal !== undefined && rawVal !== null
                      ? String(rawVal)
                      : '—'}
                  </p>
                </div>
                )
              })}
            </div>

            <div className="space-y-2.5 border-t pt-4">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
                {t('bitable.recordComments')} ({recordComments.length})
              </h3>
              <div className="space-y-2">
                {recordComments.map((c) => (
                  <div key={c.commentId} className="rounded-lg border bg-card p-2.5 text-xs">
                    <div className="flex items-center justify-between text-[11px] text-muted-foreground">
                      <EmployeeProfileCard accountId={c.authorAccountId}>
                        <span className="font-medium text-foreground hover:text-primary">
                          {usersById[c.authorAccountId]?.nickname ||
                            usersById[c.authorAccountId]?.username ||
                            c.authorAccountId.slice(0, 8)}
                        </span>
                      </EmployeeProfileCard>
                      <span>{formatRelativeTime(c.createdAt, i18n.language)}</span>
                    </div>
                    <p className="mt-1 whitespace-pre-wrap text-foreground/90">{c.body}</p>
                  </div>
                ))}
              </div>
              <form
                onSubmit={async (e) => {
                  e.preventDefault()
                  const body = commentBody.trim()
                  if (!body || !detailRecord) return
                  try {
                    const added = await bitableAPI.addBitableRecordComment(
                      space.spaceId,
                      node.nodeId,
                      detailRecord.tableId,
                      detailRecord.recordId,
                      body,
                    )
                    setRecordComments((prev) => [...prev, added])
                    setCommentBody('')
                  } catch (err) {
                    toast.error(mapApiError(err, t('common.unknownError')).message)
                  }
                }}
                className="flex gap-1.5"
              >
                <Input
                  value={commentBody}
                  onChange={(e) => setCommentBody(e.target.value)}
                  placeholder={t('bitable.commentPlaceholder')}
                  className="h-8 text-xs"
                />
                <Button type="submit" size="icon" className="h-8 w-8 shrink-0">
                  <Send className="size-3.5" />
                </Button>
              </form>
            </div>
          </div>
        )}
      </DockedSidePanel>

      {/* New Table Dialog */}
      <Dialog open={newTableOpen} onOpenChange={setNewTableOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('bitable.addTable')}</DialogTitle>
          </DialogHeader>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              if (!newTableName.trim()) return
              const created = await bitableAPI.createBitableTable(space.spaceId, node.nodeId, {
                name: newTableName.trim(),
              })
              setNewTableName('')
              setNewTableOpen(false)
              await loadSnapshot()
              setActiveTableId(created.tableId)
            }}
            className="space-y-4"
          >
            <Input
              value={newTableName}
              onChange={(e) => setNewTableName(e.target.value)}
              placeholder={t('bitable.tableNamePlaceholder')}
              autoFocus
              required
            />
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setNewTableOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit">{t('common.create')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* New View Dialog */}
      <Dialog open={newViewOpen} onOpenChange={setNewViewOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('bitable.addView')}</DialogTitle>
          </DialogHeader>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              if (!newViewName.trim() || !activeTableId) return
              const created = await bitableAPI.createBitableView(
                space.spaceId,
                node.nodeId,
                activeTableId,
                { name: newViewName.trim(), type: newViewType },
              )
              setNewViewName('')
              setNewViewOpen(false)
              await loadSnapshot()
              setActiveViewId(created.viewId)
            }}
            className="space-y-4"
          >
            <Input
              value={newViewName}
              onChange={(e) => setNewViewName(e.target.value)}
              placeholder={t('bitable.viewNamePlaceholder')}
              autoFocus
              required
            />
            <select
              value={newViewType}
              onChange={(e) => setNewViewType(e.target.value as BitableViewType)}
              className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm"
            >
              <option value="grid">Grid</option>
              <option value="kanban">Kanban</option>
              <option value="timeline">Timeline</option>
              <option value="calendar">Calendar</option>
              <option value="gallery">Gallery</option>
              <option value="list">List</option>
              <option value="form">Form</option>
              <option value="dashboard">Dashboard</option>
            </select>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setNewViewOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit">{t('common.create')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
