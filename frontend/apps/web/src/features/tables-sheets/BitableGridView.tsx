'use client'

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
  type ColumnDef,
} from '@tanstack/react-table'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronRight,
  EyeOff,
  FileText,
  Maximize2,
  MoreHorizontal,
  Pencil,
  Plus,
  Trash2,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import type {
  BitableAggregationFn,
  BitableBatchPatchItem,
  BitableField,
  BitableRecord,
  BitableRecordGroupSummary,
  BitableRowHeight,
  BitableSelectOption,
  DirectoryUserCard,
} from './api'
import {
  computeLocalAggregation,
  formatAggNumber,
  formatCellAsPlainText,
  getFieldOptions,
  getOptionPillClass,
  getRecordFieldValue,
  isComputedFieldType,
  isNumericFieldType,
  parseCellValueForField,
  ROW_HEIGHT_PX,
} from './helpers'
import { BitableCell, FieldTypeIcon } from './BitableCells'

interface SelectionCoord {
  rowIdx: number
  colIdx: number
}

interface SelectionRange {
  start: SelectionCoord
  end: SelectionCoord
}

type FlatGridItem =
  | { kind: 'group'; key: string; label: string; count: number; color?: string }
  | { kind: 'record'; record: BitableRecord; recordIndex: number }

export interface BitableGridViewProps {
  fields: BitableField[]
  records: BitableRecord[]
  groups?: BitableRecordGroupSummary[]
  groupByField?: BitableField | null
  rowHeight: BitableRowHeight
  aggregations: Record<string, BitableAggregationFn>
  serverAggregations?: Record<string, unknown>
  canEdit: boolean
  usersById: Record<string, DirectoryUserCard>
  onRegisterUsers?: (users: DirectoryUserCard[]) => void
  relationRecordsByTable: Record<string, BitableRecord[]>
  fieldsByTable: Record<string, BitableField[]>
  onLoadRelationRecords?: (targetTableId: string) => void
  onPatchCell: (record: BitableRecord, fieldId: string, value: unknown) => Promise<void>
  onBatchPatch: (patches: BitableBatchPatchItem[]) => Promise<void>
  onCreateRecord: (cells?: Record<string, unknown>) => Promise<void>
  onDeleteRecord: (record: BitableRecord) => Promise<void>
  onOpenSidePeek: (record: BitableRecord) => void
  onOpenAddField: () => void
  onOpenEditField: (field: BitableField) => void
  onDeleteField: (field: BitableField) => Promise<void>
  onHideField: (fieldId: string) => void
  onSortField: (fieldId: string, desc: boolean) => void
  onResizeField: (field: BitableField, width: number) => void
  onChangeAggregation: (fieldId: string, fn: BitableAggregationFn) => void
  onAppendSelectOption?: (field: BitableField, opt: BitableSelectOption) => Promise<void>
}

const AGG_OPTIONS: BitableAggregationFn[] = [
  'none',
  'count',
  'filled',
  'empty_ratio',
  'sum',
  'avg',
  'min',
  'max',
]

export function BitableGridView({
  fields,
  records,
  groups,
  groupByField,
  rowHeight,
  aggregations,
  serverAggregations,
  canEdit,
  usersById,
  onRegisterUsers,
  relationRecordsByTable,
  fieldsByTable,
  onLoadRelationRecords,
  onPatchCell,
  onBatchPatch,
  onCreateRecord,
  onDeleteRecord,
  onOpenSidePeek,
  onOpenAddField,
  onOpenEditField,
  onDeleteField,
  onHideField,
  onSortField,
  onResizeField,
  onChangeAggregation,
  onAppendSelectOption,
}: BitableGridViewProps) {
  const { t } = useTranslation('kanri')
  const scrollContainerRef = useRef<HTMLDivElement | null>(null)

  const [selection, setSelection] = useState<SelectionRange | null>(null)
  const [editingCell, setEditingCell] = useState<string | null>(null)
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({})
  const [colWidths, setColWidths] = useState<Record<string, number>>({})

  // Drag-resize state in ref to avoid jitter
  const resizeStateRef = useRef<{
    field: BitableField
    startX: number
    startW: number
  } | null>(null)

  useEffect(() => {
    const onMove = (e: PointerEvent) => {
      const st = resizeStateRef.current
      if (!st) return
      const next = Math.max(90, Math.min(560, Math.round(st.startW + (e.clientX - st.startX))))
      setColWidths((prev) => ({ ...prev, [st.field.fieldId]: next }))
    }
    const onUp = () => {
      const st = resizeStateRef.current
      if (!st) return
      resizeStateRef.current = null
      setColWidths((prev) => {
        const finalW = prev[st.field.fieldId]
        if (finalW && finalW !== st.field.width) {
          onResizeField(st.field, finalW)
        }
        return prev
      })
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    return () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }
  }, [onResizeField])

  // Build flat display rows (grouped or flat)
  const flatItems = useMemo<FlatGridItem[]>(() => {
    if (!groupByField) {
      return records.map((record, recordIndex) => ({ kind: 'record', record, recordIndex }))
    }

    const byId = new Map(records.map((r) => [r.recordId, r]))
    const opts = getFieldOptions(groupByField)
    const out: FlatGridItem[] = []
    let recCounter = 0

    const resolvedGroups: Array<{ key: string; items: BitableRecord[] }> = []
    if (groups && groups.length > 0) {
      for (const g of groups) {
        const list = g.recordIds
          .map((id) => byId.get(id))
          .filter((r): r is BitableRecord => Boolean(r))
        if (list.length > 0) resolvedGroups.push({ key: g.key, items: list })
      }
    } else {
      const map = new Map<string, BitableRecord[]>()
      for (const rec of records) {
        const raw = getRecordFieldValue(rec, groupByField)
        const key = raw === null || raw === undefined || String(raw).trim() === '' ? '(empty)' : String(raw)
        const bucket = map.get(key)
        if (bucket) bucket.push(rec)
        else map.set(key, [rec])
      }
      for (const [key, items] of map.entries()) {
        resolvedGroups.push({ key, items })
      }
    }

    for (const grp of resolvedGroups) {
      const matchedOpt = opts.find((o) => o.id === grp.key || o.label === grp.key)
      const label =
        grp.key === '(empty)'
          ? t('tablesSheets.views.unassigned')
          : matchedOpt?.label ?? grp.key
      out.push({
        kind: 'group',
        key: grp.key,
        label,
        count: grp.items.length,
        color: matchedOpt?.color,
      })
      if (!collapsedGroups[grp.key]) {
        for (const rec of grp.items) {
          out.push({ kind: 'record', record: rec, recordIndex: recCounter })
          recCounter += 1
        }
      }
    }
    return out
  }, [records, groups, groupByField, collapsedGroups, t])

  const visibleRecords = useMemo(
    () =>
      flatItems
        .filter((it): it is Extract<FlatGridItem, { kind: 'record' }> => it.kind === 'record')
        .map((it) => it.record),
    [flatItems],
  )

  // TanStack React Table columns (drives header model & column metadata cleanly)
  const columns = useMemo<ColumnDef<BitableRecord>[]>(
    () =>
      fields.map((field) => ({
        id: field.fieldId,
        header: field.name,
        size: colWidths[field.fieldId] ?? Math.max(100, field.width || 160),
      })),
    [fields, colWidths],
  )

  const table = useReactTable({
    data: visibleRecords,
    columns,
    getCoreRowModel: getCoreRowModel(),
    getRowId: (row) => row.recordId,
  })

  const rowHeightPx = ROW_HEIGHT_PX[rowHeight]
  const rowVirtualizer = useVirtualizer({
    count: flatItems.length,
    getScrollElement: () => scrollContainerRef.current,
    estimateSize: (index) => (flatItems[index]?.kind === 'group' ? 38 : rowHeightPx),
    overscan: 10,
  })

  // Normalized selection bounds
  const selBounds = useMemo(() => {
    if (!selection) return null
    return {
      minR: Math.min(selection.start.rowIdx, selection.end.rowIdx),
      maxR: Math.max(selection.start.rowIdx, selection.end.rowIdx),
      minC: Math.min(selection.start.colIdx, selection.end.colIdx),
      maxC: Math.max(selection.start.colIdx, selection.end.colIdx),
    }
  }, [selection])

  const isCellSelected = useCallback(
    (r: number, c: number) => {
      if (!selBounds) return false
      return r >= selBounds.minR && r <= selBounds.maxR && c >= selBounds.minC && c <= selBounds.maxC
    },
    [selBounds],
  )

  const isCellActive = useCallback(
    (r: number, c: number) =>
      Boolean(selection && selection.start.rowIdx === r && selection.start.colIdx === c),
    [selection],
  )

  // Fill Down active top row value across selected rows via batch-patch
  const handleFillDown = useCallback(async () => {
    if (!canEdit || !selBounds || selBounds.maxR <= selBounds.minR) return
    const sourceRec = visibleRecords[selBounds.minR]
    if (!sourceRec) return
    const patches: BitableBatchPatchItem[] = []
    for (let r = selBounds.minR + 1; r <= selBounds.maxR; r += 1) {
      const targetRec = visibleRecords[r]
      if (!targetRec) continue
      const cells: Record<string, unknown> = {}
      let changed = false
      for (let c = selBounds.minC; c <= selBounds.maxC; c += 1) {
        const f = fields[c]
        if (!f || isComputedFieldType(f.type)) continue
        cells[f.fieldId] = sourceRec.cells[f.fieldId] ?? null
        changed = true
      }
      if (changed) {
        patches.push({ recordId: targetRec.recordId, cells })
      }
    }
    if (patches.length > 0) {
      await onBatchPatch(patches)
    }
  }, [canEdit, selBounds, visibleRecords, fields, onBatchPatch])

  // Copy TSV / Paste TSV / Keyboard Grid Navigation / Space for Side Peek
  const handleGridKeyDown = useCallback(
    (e: React.KeyboardEvent<HTMLDivElement>) => {
      // Never hijack keys while user is editing inside an input/textarea or composing CJK IME
      const tag = (e.target as HTMLElement)?.tagName
      if (
        e.nativeEvent.isComposing ||
        e.keyCode === 229 ||
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        (e.target as HTMLElement)?.isContentEditable
      ) {
        return
      }
      if (!selection || visibleRecords.length === 0 || fields.length === 0) return

      const maxR = visibleRecords.length - 1
      const maxC = fields.length - 1
      const { rowIdx, colIdx } = selection.start

      // Space -> Open Notion-style Side Peek
      if (e.key === ' ') {
        e.preventDefault()
        const rec = visibleRecords[rowIdx]
        if (rec) onOpenSidePeek(rec)
        return
      }

      // Enter -> Enter inline edit on active scalar cell
      if (e.key === 'Enter') {
        const rec = visibleRecords[rowIdx]
        const f = fields[colIdx]
        if (rec && f && canEdit && !isComputedFieldType(f.type)) {
          e.preventDefault()
          setEditingCell(`${rec.recordId}:${f.fieldId}`)
        }
        return
      }

      // Copy rectangular range as TSV
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'c' && selBounds) {
        e.preventDefault()
        const lines: string[] = []
        for (let r = selBounds.minR; r <= selBounds.maxR; r += 1) {
          const rec = visibleRecords[r]
          if (!rec) continue
          const cols: string[] = []
          for (let c = selBounds.minC; c <= selBounds.maxC; c += 1) {
            const f = fields[c]
            if (!f) continue
            cols.push(formatCellAsPlainText(rec, f, usersById).replace(/\t|\r?\n/g, ' '))
          }
          lines.push(cols.join('\t'))
        }
        void navigator.clipboard?.writeText(lines.join('\n'))
        return
      }

      // Delete / Backspace -> Clear editable cells in range
      if ((e.key === 'Delete' || e.key === 'Backspace') && canEdit && selBounds) {
        e.preventDefault()
        const patches: BitableBatchPatchItem[] = []
        for (let r = selBounds.minR; r <= selBounds.maxR; r += 1) {
          const rec = visibleRecords[r]
          if (!rec) continue
          const cells: Record<string, unknown> = {}
          let hasAny = false
          for (let c = selBounds.minC; c <= selBounds.maxC; c += 1) {
            const f = fields[c]
            if (!f || isComputedFieldType(f.type)) continue
            cells[f.fieldId] = f.type === 'checkbox' ? false : null
            hasAny = true
          }
          if (hasAny) patches.push({ recordId: rec.recordId, cells })
        }
        if (patches.length > 0) void onBatchPatch(patches)
        return
      }

      // Arrow / Tab navigation
      let nextR = e.shiftKey ? selection.end.rowIdx : rowIdx
      let nextC = e.shiftKey ? selection.end.colIdx : colIdx
      if (e.key === 'ArrowUp') nextR = Math.max(0, nextR - 1)
      else if (e.key === 'ArrowDown') nextR = Math.min(maxR, nextR + 1)
      else if (e.key === 'ArrowLeft') nextC = Math.max(0, nextC - 1)
      else if (e.key === 'ArrowRight') nextC = Math.min(maxC, nextC + 1)
      else if (e.key === 'Tab') {
        e.preventDefault()
        if (e.shiftKey) {
          nextC = colIdx > 0 ? colIdx - 1 : maxC
          nextR = colIdx > 0 ? rowIdx : Math.max(0, rowIdx - 1)
        } else {
          nextC = colIdx < maxC ? colIdx + 1 : 0
          nextR = colIdx < maxC ? rowIdx : Math.min(maxR, rowIdx + 1)
        }
        setSelection({ start: { rowIdx: nextR, colIdx: nextC }, end: { rowIdx: nextR, colIdx: nextC } })
        return
      } else {
        return
      }

      e.preventDefault()
      if (e.shiftKey) {
        setSelection({ start: selection.start, end: { rowIdx: nextR, colIdx: nextC } })
      } else {
        setSelection({ start: { rowIdx: nextR, colIdx: nextC }, end: { rowIdx: nextR, colIdx: nextC } })
      }
    },
    [selection, selBounds, visibleRecords, fields, canEdit, usersById, onBatchPatch, onOpenSidePeek],
  )

  // Multi-cell TSV paste handler wired to POST .../records/batch-patch
  const handleGridPaste = useCallback(
    (e: React.ClipboardEvent<HTMLDivElement>) => {
      const tag = (e.target as HTMLElement)?.tagName
      if (tag === 'INPUT' || tag === 'TEXTAREA' || (e.target as HTMLElement)?.isContentEditable) {
        return
      }
      if (!canEdit || !selection) return
      const text = e.clipboardData.getData('text/plain')
      if (!text) return

      const rawRows = text.replace(/\r\n/g, '\n').replace(/\n$/, '').split('\n')
      const matrix = rawRows.map((line) => line.split('\t'))
      if (matrix.length === 0) return

      e.preventDefault()
      const startR = selBounds ? selBounds.minR : selection.start.rowIdx
      const startC = selBounds ? selBounds.minC : selection.start.colIdx

      const patches: BitableBatchPatchItem[] = []
      for (let dr = 0; dr < matrix.length; dr += 1) {
        const rec = visibleRecords[startR + dr]
        if (!rec) break
        const rowCells = matrix[dr] ?? []
        const cells: Record<string, unknown> = {}
        let hasValid = false
        for (let dc = 0; dc < rowCells.length; dc += 1) {
          const f = fields[startC + dc]
          if (!f || isComputedFieldType(f.type)) continue
          cells[f.fieldId] = parseCellValueForField(rowCells[dc] ?? '', f)
          hasValid = true
        }
        if (hasValid) {
          patches.push({ recordId: rec.recordId, cells })
        }
      }

      if (patches.length > 0) {
        void onBatchPatch(patches)
      }
    },
    [canEdit, selection, selBounds, visibleRecords, fields, onBatchPatch],
  )

  const colWidthFor = useCallback(
    (field: BitableField) => colWidths[field.fieldId] ?? Math.max(100, field.width || 160),
    [colWidths],
  )

  const totalTableWidth = useMemo(() => {
    const idxCol = 54
    const addCol = canEdit ? 44 : 0
    const colsSum = fields.reduce((acc, f) => acc + colWidthFor(f), 0)
    return idxCol + colsSum + addCol
  }, [fields, colWidthFor, canEdit])

  const selectedRowCount = selBounds ? selBounds.maxR - selBounds.minR + 1 : 0
  const selectedColCount = selBounds ? selBounds.maxC - selBounds.minC + 1 : 0

  return (
    <div
      className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border bg-background outline-none"
      tabIndex={0}
      onKeyDown={handleGridKeyDown}
      onPaste={handleGridPaste}
      data-testid="bitable-grid-view"
    >
      {/* Multi-cell Selection Action Strip */}
      {selBounds && (selectedRowCount > 1 || selectedColCount > 1) && (
        <div className="flex items-center justify-between border-b bg-accent/60 px-3 py-1 text-xs">
          <span className="font-medium tabular-nums text-accent-foreground">
            {t('tablesSheets.toolbar.selectedCells', {
              rows: selectedRowCount,
              cols: selectedColCount,
            })}
          </span>
          <div className="flex items-center gap-1.5">
            {canEdit && selectedRowCount > 1 && (
              <Button
                type="button"
                size="sm"
                variant="secondary"
                onClick={() => void handleFillDown()}
                className="h-6 px-2 text-[11px]"
              >
                {t('tablesSheets.toolbar.fillDown')}
              </Button>
            )}
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => setSelection(null)}
              className="h-6 px-2 text-[11px]"
            >
              {t('tablesSheets.common.clear')}
            </Button>
          </div>
        </div>
      )}

      {/* Scrollable Virtualized Canvas */}
      <div ref={scrollContainerRef} className="relative min-h-0 flex-1 overflow-auto">
        <div style={{ minWidth: `${totalTableWidth}px` }}>
          {/* Sticky Header Row */}
          <div className="sticky top-0 z-20 flex h-9 border-b bg-muted/60 backdrop-blur-xs">
            <div className="sticky left-0 z-30 flex w-[54px] shrink-0 items-center justify-center border-r bg-muted/90 font-mono text-[11px] text-muted-foreground">
              #
            </div>
            {table.getFlatHeaders().map((header, colIdx) => {
              const field = fields[colIdx]!
              const width = colWidthFor(field)
              const isPrimary = Boolean(field.primary)
              return (
                <div
                  key={header.id}
                  style={{ width: `${width}px` }}
                  className={cn(
                    'group relative flex shrink-0 items-center justify-between border-r px-2.5 text-xs font-medium text-muted-foreground select-none',
                    isPrimary && 'sticky left-[54px] z-20 bg-muted/95 text-foreground shadow-[1px_0_0_var(--border)]',
                  )}
                >
                  <div className="flex min-w-0 items-center gap-1.5">
                    <FieldTypeIcon type={field.type} className="size-3.5 shrink-0 text-muted-foreground" />
                    <span className="truncate">
                      {flexRender(header.column.columnDef.header, header.getContext())}
                    </span>
                  </div>

                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <button
                        type="button"
                        className="rounded p-0.5 text-muted-foreground opacity-0 transition-opacity hover:bg-background hover:text-foreground group-hover:opacity-100 focus:opacity-100"
                        aria-label={field.name}
                      >
                        <MoreHorizontal className="size-3.5" />
                      </button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="w-44">
                      {canEdit && (
                        <DropdownMenuItem onClick={() => onOpenEditField(field)}>
                          <Pencil className="size-3.5" />
                          <span>{t('tablesSheets.fieldEditor.editTitle')}</span>
                        </DropdownMenuItem>
                      )}
                      <DropdownMenuItem onClick={() => onSortField(field.fieldId, false)}>
                        <ArrowUp className="size-3.5" />
                        <span>{t('tablesSheets.fieldEditor.sortAsc')}</span>
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => onSortField(field.fieldId, true)}>
                        <ArrowDown className="size-3.5" />
                        <span>{t('tablesSheets.fieldEditor.sortDesc')}</span>
                      </DropdownMenuItem>
                      {!field.primary && (
                        <>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem onClick={() => onHideField(field.fieldId)}>
                            <EyeOff className="size-3.5" />
                            <span>{t('tablesSheets.fieldEditor.hideField')}</span>
                          </DropdownMenuItem>
                        </>
                      )}
                      {canEdit && !field.primary && (
                        <DropdownMenuItem
                          className="text-destructive focus:text-destructive"
                          onClick={() => void onDeleteField(field)}
                        >
                          <Trash2 className="size-3.5" />
                          <span>{t('tablesSheets.fieldEditor.deleteField')}</span>
                        </DropdownMenuItem>
                      )}
                    </DropdownMenuContent>
                  </DropdownMenu>

                  {/* Column Resize Handle */}
                  <div
                    role="separator"
                    aria-orientation="vertical"
                    onPointerDown={(e) => {
                      e.preventDefault()
                      e.stopPropagation()
                      resizeStateRef.current = { field, startX: e.clientX, startW: width }
                    }}
                    className="absolute right-0 top-0 bottom-0 w-1.5 cursor-col-resize hover:bg-primary/60"
                  />
                </div>
              )
            })}

            {canEdit && (
              <button
                type="button"
                onClick={onOpenAddField}
                className="flex w-[44px] shrink-0 items-center justify-center text-muted-foreground transition-colors hover:bg-accent hover:text-primary"
                title={t('tablesSheets.toolbar.addField')}
                aria-label={t('tablesSheets.toolbar.addField')}
              >
                <Plus className="size-4" />
              </button>
            )}
          </div>

          {/* Virtualized Body Rows */}
          <div
            style={{ height: `${rowVirtualizer.getTotalSize()}px`, position: 'relative' }}
          >
            {rowVirtualizer.getVirtualItems().map((vRow) => {
              const item = flatItems[vRow.index]
              if (!item) return null

              if (item.kind === 'group') {
                const isCollapsed = Boolean(collapsedGroups[item.key])
                return (
                  <div
                    key={`grp-${item.key}`}
                    style={{
                      position: 'absolute',
                      top: 0,
                      left: 0,
                      width: '100%',
                      height: `${vRow.size}px`,
                      transform: `translateY(${vRow.start}px)`,
                    }}
                    className="flex items-center gap-2 border-b bg-muted/40 px-3 text-xs font-medium"
                  >
                    <button
                      type="button"
                      onClick={() =>
                        setCollapsedGroups((prev) => ({ ...prev, [item.key]: !prev[item.key] }))
                      }
                      className="inline-flex items-center gap-1.5 text-foreground hover:text-primary"
                    >
                      {isCollapsed ? (
                        <ChevronRight className="size-3.5" />
                      ) : (
                        <ChevronDown className="size-3.5" />
                      )}
                      <span
                        className={cn(
                          'inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium',
                          item.color ? getOptionPillClass(item.color) : 'bg-muted text-foreground',
                        )}
                      >
                        {item.label}
                      </span>
                    </button>
                    <span className="rounded-full bg-background px-1.5 py-0.5 font-mono tabular-nums text-[11px] text-muted-foreground">
                      {item.count}
                    </span>
                  </div>
                )
              }

              const { record, recordIndex } = item
              return (
                <div
                  key={record.recordId}
                  style={{
                    position: 'absolute',
                    top: 0,
                    left: 0,
                    width: '100%',
                    height: `${vRow.size}px`,
                    transform: `translateY(${vRow.start}px)`,
                  }}
                  className="group/row flex border-b bg-background transition-colors hover:bg-muted/25"
                  data-testid={`bitable-row-${record.recordId}`}
                >
                  {/* Row Index + Expand Side Peek Trigger */}
                  <div className="sticky left-0 z-10 flex w-[54px] shrink-0 items-center justify-center border-r bg-background group-hover/row:bg-muted/40">
                    <span className="font-mono tabular-nums text-[11px] text-muted-foreground group-hover/row:hidden">
                      {recordIndex + 1}
                    </span>
                    <div className="hidden items-center gap-0.5 group-hover/row:flex">
                      <button
                        type="button"
                        onClick={() => onOpenSidePeek(record)}
                        className="rounded p-1 text-muted-foreground hover:bg-accent hover:text-primary"
                        title={t('tablesSheets.common.expand')}
                        aria-label={t('tablesSheets.common.expand')}
                        data-testid={`expand-record-${record.recordId}`}
                      >
                        <Maximize2 className="size-3.5" />
                      </button>
                      {canEdit && (
                        <button
                          type="button"
                          onClick={() => void onDeleteRecord(record)}
                          className="rounded p-1 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                          title={t('tablesSheets.common.delete')}
                          aria-label={t('tablesSheets.common.delete')}
                        >
                          <Trash2 className="size-3" />
                        </button>
                      )}
                    </div>
                  </div>

                  {/* Cells */}
                  {fields.map((field, colIdx) => {
                    const width = colWidthFor(field)
                    const selected = isCellSelected(recordIndex, colIdx)
                    const active = isCellActive(recordIndex, colIdx)
                    const cellKey = `${record.recordId}:${field.fieldId}`
                    const isPrimary = Boolean(field.primary)
                    const targetTableId =
                      field.type === 'relation' && typeof field.config?.targetTableId === 'string'
                        ? field.config.targetTableId
                        : ''

                    return (
                      <div
                        key={field.fieldId}
                        style={{ width: `${width}px` }}
                        onClick={(e) => {
                          if (e.shiftKey && selection) {
                            setSelection({ start: selection.start, end: { rowIdx: recordIndex, colIdx } })
                          } else {
                            setSelection({
                              start: { rowIdx: recordIndex, colIdx },
                              end: { rowIdx: recordIndex, colIdx },
                            })
                          }
                        }}
                        className={cn(
                          'relative flex shrink-0 items-center border-r',
                          isPrimary && 'sticky left-[54px] z-10 bg-background group-hover/row:bg-muted/25 shadow-[1px_0_0_var(--border)]',
                          selected && 'bg-primary/[0.06]',
                          active && 'ring-2 ring-inset ring-primary',
                        )}
                      >
                        <div className="flex h-full min-w-0 flex-1 items-center">
                          <BitableCell
                            field={field}
                            record={record}
                            canEdit={canEdit}
                            forceEdit={editingCell === cellKey}
                            onStopEdit={() => setEditingCell((prev) => (prev === cellKey ? null : prev))}
                            usersById={usersById}
                            onRegisterUsers={onRegisterUsers}
                            relationRecords={targetTableId ? relationRecordsByTable[targetTableId] : undefined}
                            relationFields={targetTableId ? fieldsByTable[targetTableId] : undefined}
                            onLoadRelationRecords={onLoadRelationRecords}
                            onCommit={(nextVal) => onPatchCell(record, field.fieldId, nextVal)}
                            onAppendSelectOption={onAppendSelectOption}
                          />
                        </div>

                        {/* Rich Document Body Indicator + Quick Open on Primary Cell */}
                        {isPrimary && (
                          <div className="flex shrink-0 items-center gap-0.5 pr-1.5">
                            {record.hasDocBody && (
                              <Tooltip>
                                <TooltipTrigger asChild>
                                  <button
                                    type="button"
                                    onClick={(e) => {
                                      e.stopPropagation()
                                      onOpenSidePeek(record)
                                    }}
                                    className="inline-flex size-6 items-center justify-center rounded-md bg-primary/10 text-primary transition-colors hover:bg-primary/20"
                                    aria-label={t('tablesSheets.sidePeek.docBadgeTooltip')}
                                    data-testid={`record-doc-badge-${record.recordId}`}
                                  >
                                    <FileText className="size-3.5" />
                                  </button>
                                </TooltipTrigger>
                                <TooltipContent side="top" className="max-w-xs text-xs">
                                  <p className="font-medium">{t('tablesSheets.sidePeek.docBadgeTooltip')}</p>
                                  {record.docPreviewSnippet && (
                                    <p className="mt-0.5 line-clamp-2 text-muted-foreground">
                                      {record.docPreviewSnippet}
                                    </p>
                                  )}
                                </TooltipContent>
                              </Tooltip>
                            )}
                            <button
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                onOpenSidePeek(record)
                              }}
                              className="hidden h-6 items-center rounded border bg-background px-1.5 text-[10px] font-medium text-muted-foreground shadow-2xs hover:border-primary/40 hover:text-primary group-hover/row:inline-flex"
                            >
                              {t('tablesSheets.common.expand')}
                            </button>
                          </div>
                        )}

                        {/* Fill Handle Anchor on Active Cell */}
                        {active && canEdit && !isComputedFieldType(field.type) && (
                          <button
                            type="button"
                            onClick={(e) => {
                              e.stopPropagation()
                              if (recordIndex < visibleRecords.length - 1) {
                                setSelection({
                                  start: { rowIdx: recordIndex, colIdx },
                                  end: { rowIdx: Math.min(visibleRecords.length - 1, recordIndex + 1), colIdx },
                                })
                              }
                            }}
                            title={t('tablesSheets.toolbar.fillDown')}
                            className="absolute -right-[3px] -bottom-[3px] z-20 size-2 cursor-crosshair rounded-[1px] border border-background bg-primary"
                          />
                        )}
                      </div>
                    )
                  })}

                  {canEdit && <div className="w-[44px] shrink-0" />}
                </div>
              )
            })}
          </div>

          {/* Inline Add Record Footer Row */}
          {canEdit && (
            <div className="flex h-9 items-center border-b bg-background/70">
              <button
                type="button"
                onClick={() => void onCreateRecord({})}
                className="flex h-full w-full items-center gap-1.5 px-4 text-xs text-muted-foreground transition-colors hover:bg-muted/40 hover:text-primary"
                data-testid="bitable-inline-add-record"
              >
                <Plus className="size-3.5" />
                <span>{t('tablesSheets.toolbar.addRecord')}</span>
              </button>
            </div>
          )}

          {/* Sticky Summary Aggregation Row (tabular-nums) */}
          <div className="sticky bottom-0 z-20 flex h-9 border-t bg-muted/75 backdrop-blur-xs">
            <div className="sticky left-0 z-30 flex w-[54px] shrink-0 items-center justify-center border-r bg-muted/95 font-mono tabular-nums text-[11px] text-muted-foreground">
              {records.length}
            </div>
            {fields.map((field) => {
              const width = colWidthFor(field)
              const currentAgg: BitableAggregationFn =
                aggregations[field.fieldId] ?? (field.primary ? 'count' : 'none')
              const serverVal =
                serverAggregations && currentAgg !== 'none'
                  ? serverAggregations[field.fieldId]
                  : undefined
              const displayValue =
                currentAgg === 'none'
                  ? ''
                  : serverVal !== undefined && serverVal !== null
                    ? currentAgg === 'empty_ratio'
                      ? `${formatAggNumber(serverVal)}%`
                      : formatAggNumber(serverVal)
                    : computeLocalAggregation(records, field, currentAgg)
              const allowMath = isNumericFieldType(field.type) || field.type === 'formula' || field.type === 'rollup'
              const availableAggs = allowMath
                ? AGG_OPTIONS
                : (['none', 'count', 'filled', 'empty_ratio'] as BitableAggregationFn[])

              return (
                <div
                  key={field.fieldId}
                  style={{ width: `${width}px` }}
                  className={cn(
                    'flex shrink-0 items-center justify-end border-r px-2',
                    field.primary && 'sticky left-[54px] z-20 bg-muted/95 shadow-[1px_0_0_var(--border)]',
                  )}
                >
                  <Popover>
                    <PopoverTrigger asChild>
                      <button
                        type="button"
                        className="flex h-7 w-full items-center justify-end gap-1.5 rounded px-1.5 text-xs text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
                      >
                        {currentAgg !== 'none' ? (
                          <>
                            <span className="text-[10px] uppercase tracking-wide opacity-75">
                              {t(`tablesSheets.aggregations.${currentAgg}`)}
                            </span>
                            <span className="font-mono font-medium tabular-nums text-foreground">
                              {displayValue}
                            </span>
                          </>
                        ) : (
                          <span className="text-[10px] opacity-0 transition-opacity hover:opacity-80">
                            {t('tablesSheets.aggregations.count')}
                          </span>
                        )}
                      </button>
                    </PopoverTrigger>
                    <PopoverContent align="end" className="w-40 p-1">
                      {availableAggs.map((fn) => (
                        <button
                          key={fn}
                          type="button"
                          onClick={() => onChangeAggregation(field.fieldId, fn)}
                          className={cn(
                            'flex w-full items-center justify-between rounded-md px-2.5 py-1.5 text-xs hover:bg-muted',
                            currentAgg === fn && 'bg-accent font-medium text-accent-foreground',
                          )}
                        >
                          <span>{t(`tablesSheets.aggregations.${fn}`)}</span>
                        </button>
                      ))}
                    </PopoverContent>
                  </Popover>
                </div>
              )
            })}
            {canEdit && <div className="w-[44px] shrink-0" />}
          </div>
        </div>
      </div>
    </div>
  )
}
