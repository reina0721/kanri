import { Button } from '@kanri/design-system/office'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { cn } from '@/lib/utils'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Copy,
  FileCode2,
  MoreHorizontal,
  Plus,
  Redo2,
  Search,
  Trash2,
  Undo2,
  X,
} from 'lucide-react'
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import type { VisualEditorHandle } from '../visualEditorTypes'
import {
  MAX_VISUAL_TABULAR_ROWS,
  parseClipboardGrid,
  parseTabularDocument,
  serializeTabularDocument,
  type TabularDocument,
} from './tabularCodec'

export interface TabularVisualEditorProps {
  initialValue: string
  filename: string
  mimeType?: string
  onChange: (nextText: string) => void
  onSwitchToSource?: () => void
}

interface Snapshot {
  headers: string[]
  rows: string[][]
}

const MAX_UNDO_STEPS = 100

const TabularVisualEditor = forwardRef<VisualEditorHandle, TabularVisualEditorProps>(
  function TabularVisualEditor(
    { initialValue, filename, mimeType, onChange, onSwitchToSource },
    ref,
  ) {
    const { t } = useTranslation('editor')
    const parsedInitial = useMemo(
      () => parseTabularDocument(initialValue, filename, mimeType),
      [initialValue, filename, mimeType],
    )

    const [doc, setDoc] = useState<TabularDocument>(parsedInitial)
    const [searchQuery, setSearchQuery] = useState('')
    const [sortState, setSortState] = useState<{ col: number; dir: 'asc' | 'desc' } | null>(null)
    const [selectedCell, setSelectedCell] = useState<{ row: number; col: number } | null>(null)
    const [editingCell, setEditingCell] = useState<{ row: number; col: number } | null>(null)
    const [editDraft, setEditDraft] = useState('')
    const [editingHeaderCol, setEditingHeaderCol] = useState<number | null>(null)
    const [headerDraft, setHeaderDraft] = useState('')

    const undoStackRef = useRef<Snapshot[]>([])
    const redoStackRef = useRef<Snapshot[]>([])
    const [historyCounts, setHistoryCounts] = useState({ undo: 0, redo: 0 })

    const scrollParentRef = useRef<HTMLDivElement | null>(null)
    const headerRefs = useRef<Array<HTMLTableCellElement | null>>([])
    const cellInputRef = useRef<HTMLInputElement | null>(null)

    const onChangeRef = useRef(onChange)
    useEffect(() => {
      onChangeRef.current = onChange
    }, [onChange])

    const commitMutation = useCallback((updater: (prev: TabularDocument) => TabularDocument) => {
      setDoc((prev) => {
        undoStackRef.current = [
          ...undoStackRef.current.slice(-(MAX_UNDO_STEPS - 1)),
          {
            headers: [...prev.headers],
            rows: prev.rows.map((r) => [...r]),
          },
        ]
        redoStackRef.current = []
        setHistoryCounts({ undo: undoStackRef.current.length, redo: 0 })
        const next = updater({ ...prev, wasInitiallyEmpty: false })
        onChangeRef.current(serializeTabularDocument(next))
        return next
      })
    }, [])

    const handleUndo = useCallback(() => {
      const snap = undoStackRef.current.pop()
      if (!snap) return
      setDoc((prev) => {
        redoStackRef.current.push({
          headers: [...prev.headers],
          rows: prev.rows.map((r) => [...r]),
        })
        setHistoryCounts({
          undo: undoStackRef.current.length,
          redo: redoStackRef.current.length,
        })
        const next: TabularDocument = { ...prev, headers: snap.headers, rows: snap.rows }
        onChangeRef.current(serializeTabularDocument(next))
        return next
      })
    }, [])

    const handleRedo = useCallback(() => {
      const snap = redoStackRef.current.pop()
      if (!snap) return
      setDoc((prev) => {
        undoStackRef.current.push({
          headers: [...prev.headers],
          rows: prev.rows.map((r) => [...r]),
        })
        setHistoryCounts({
          undo: undoStackRef.current.length,
          redo: redoStackRef.current.length,
        })
        const next: TabularDocument = { ...prev, headers: snap.headers, rows: snap.rows }
        onChangeRef.current(serializeTabularDocument(next))
        return next
      })
    }, [])

    useImperativeHandle(
      ref,
      () => ({
        focus: () => scrollParentRef.current?.focus(),
        undo: handleUndo,
        redo: handleRedo,
        scrollToColumn: (colIndex: number) => {
          const th = headerRefs.current[colIndex]
          if (th) {
            th.scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'center' })
          }
        },
      }),
      [handleUndo, handleRedo],
    )

    // Filter + non-destructive view sort
    const visibleRowIndices = useMemo(() => {
      const q = searchQuery.trim().toLowerCase()
      const indices: number[] = []
      for (let i = 0; i < doc.rows.length; i++) {
        if (!q || doc.rows[i]!.some((cell) => cell.toLowerCase().includes(q))) {
          indices.push(i)
        }
      }
      if (sortState) {
        const { col, dir } = sortState
        indices.sort((aIdx, bIdx) => {
          const aVal = doc.rows[aIdx]?.[col] ?? ''
          const bVal = doc.rows[bIdx]?.[col] ?? ''
          const aNum = Number(aVal)
          const bNum = Number(bVal)
          if (aVal !== '' && bVal !== '' && Number.isFinite(aNum) && Number.isFinite(bNum)) {
            return dir === 'asc' ? aNum - bNum : bNum - aNum
          }
          const cmp = aVal.localeCompare(bVal, undefined, { numeric: true, sensitivity: 'base' })
          return dir === 'asc' ? cmp : -cmp
        })
      }
      return indices
    }, [doc.rows, searchQuery, sortState])

    const rowVirtualizer = useVirtualizer({
      count: visibleRowIndices.length,
      getScrollElement: () => scrollParentRef.current,
      estimateSize: () => 34,
      overscan: 12,
    })

    const startEditCell = useCallback(
      (actualRow: number, col: number, seedText?: string) => {
        setSelectedCell({ row: actualRow, col })
        setEditingCell({ row: actualRow, col })
        setEditDraft(seedText !== undefined ? seedText : (doc.rows[actualRow]?.[col] ?? ''))
        window.requestAnimationFrame(() => cellInputRef.current?.focus())
      },
      [doc.rows],
    )

    const commitCellEdit = useCallback(
      (moveNext?: 'down' | 'right' | 'left') => {
        if (!editingCell) return
        const { row, col } = editingCell
        const currentVal = doc.rows[row]?.[col] ?? ''
        if (editDraft !== currentVal) {
          commitMutation((prev) => {
            const nextRows = prev.rows.map((r, rIdx) =>
              rIdx === row ? r.map((c, cIdx) => (cIdx === col ? editDraft : c)) : r,
            )
            return { ...prev, rows: nextRows }
          })
        }
        setEditingCell(null)
        if (moveNext === 'down') {
          const nextRow = Math.min(doc.rows.length - 1, row + 1)
          setSelectedCell({ row: nextRow, col })
        } else if (moveNext === 'right') {
          if (col + 1 < doc.headers.length) {
            setSelectedCell({ row, col: col + 1 })
          } else if (row + 1 < doc.rows.length) {
            setSelectedCell({ row: row + 1, col: 0 })
          } else {
            // Auto-append new row at last cell Tab
            const newRowIndex = doc.rows.length
            commitMutation((prev) => ({
              ...prev,
              rows: [...prev.rows, prev.headers.map(() => '')],
            }))
            setSelectedCell({ row: newRowIndex, col: 0 })
          }
        } else if (moveNext === 'left') {
          if (col > 0) {
            setSelectedCell({ row, col: col - 1 })
          } else if (row > 0) {
            setSelectedCell({ row: row - 1, col: doc.headers.length - 1 })
          }
        }
      },
      [editingCell, editDraft, doc.rows, doc.headers.length, commitMutation],
    )

    const handleGridKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
      if (e.nativeEvent.isComposing || e.keyCode === 229) return
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z' && !editingCell) {
        e.preventDefault()
        if (e.shiftKey) handleRedo()
        else handleUndo()
        return
      }
      if (editingCell || editingHeaderCol !== null || !selectedCell) return

      const { row, col } = selectedCell
      if (e.key === 'ArrowDown') {
        e.preventDefault()
        setSelectedCell({ row: Math.min(doc.rows.length - 1, row + 1), col })
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        setSelectedCell({ row: Math.max(0, row - 1), col })
      } else if (e.key === 'ArrowRight' || (e.key === 'Tab' && !e.shiftKey)) {
        e.preventDefault()
        if (col + 1 < doc.headers.length) {
          setSelectedCell({ row, col: col + 1 })
        } else if (row + 1 < doc.rows.length) {
          setSelectedCell({ row: row + 1, col: 0 })
        } else if (e.key === 'Tab') {
          const newIdx = doc.rows.length
          commitMutation((prev) => ({
            ...prev,
            rows: [...prev.rows, prev.headers.map(() => '')],
          }))
          setSelectedCell({ row: newIdx, col: 0 })
        }
      } else if (e.key === 'ArrowLeft' || (e.key === 'Tab' && e.shiftKey)) {
        e.preventDefault()
        if (col > 0) {
          setSelectedCell({ row, col: col - 1 })
        } else if (row > 0) {
          setSelectedCell({ row: row - 1, col: doc.headers.length - 1 })
        }
      } else if (e.key === 'Enter' || e.key === 'F2') {
        e.preventDefault()
        startEditCell(row, col)
      } else if (e.key === 'Backspace' || e.key === 'Delete') {
        e.preventDefault()
        commitMutation((prev) => ({
          ...prev,
          rows: prev.rows.map((r, rIdx) =>
            rIdx === row ? r.map((c, cIdx) => (cIdx === col ? '' : c)) : r,
          ),
        }))
      } else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
        e.preventDefault()
        startEditCell(row, col, e.key)
      }
    }

    const handleGridPaste = (e: React.ClipboardEvent<HTMLDivElement>) => {
      if (editingCell || editingHeaderCol !== null || !selectedCell) return
      const text = e.clipboardData.getData('text/plain')
      if (!text) return
      const grid = parseClipboardGrid(text)
      if (grid.length === 0) return
      e.preventDefault()
      const { row: startRow, col: startCol } = selectedCell
      commitMutation((prev) => {
        const neededCols = Math.max(
          prev.headers.length,
          startCol + Math.max(...grid.map((r) => r.length)),
        )
        const nextHeaders = [...prev.headers]
        while (nextHeaders.length < neededCols) {
          nextHeaders.push(`Column ${nextHeaders.length + 1}`)
        }
        const neededRows = Math.max(prev.rows.length, startRow + grid.length)
        const nextRows = prev.rows.map((r) => {
          const copy = [...r]
          while (copy.length < neededCols) copy.push('')
          return copy
        })
        while (nextRows.length < neededRows) {
          nextRows.push(Array.from({ length: neededCols }, () => ''))
        }
        for (let r = 0; r < grid.length; r++) {
          for (let c = 0; c < grid[r]!.length; c++) {
            nextRows[startRow + r]![startCol + c] = grid[r]![c]!
          }
        }
        return { ...prev, headers: nextHeaders, rows: nextRows }
      })
    }

    const addRow = (atIndex?: number) => {
      commitMutation((prev) => {
        const emptyRow = prev.headers.map(() => '')
        const nextRows = [...prev.rows]
        if (atIndex === undefined) nextRows.push(emptyRow)
        else nextRows.splice(atIndex, 0, emptyRow)
        return { ...prev, rows: nextRows }
      })
    }

    const duplicateRow = (idx: number) => {
      commitMutation((prev) => {
        const nextRows = [...prev.rows]
        nextRows.splice(idx + 1, 0, [...(prev.rows[idx] ?? prev.headers.map(() => ''))])
        return { ...prev, rows: nextRows }
      })
    }

    const moveRow = (idx: number, delta: -1 | 1) => {
      const target = idx + delta
      if (target < 0 || target >= doc.rows.length) return
      commitMutation((prev) => {
        const nextRows = [...prev.rows]
        const [item] = nextRows.splice(idx, 1)
        nextRows.splice(target, 0, item!)
        return { ...prev, rows: nextRows }
      })
    }

    const deleteRow = (idx: number) => {
      commitMutation((prev) => ({
        ...prev,
        rows: prev.rows.filter((_, i) => i !== idx),
      }))
    }

    const addColumn = (atIndex?: number) => {
      commitMutation((prev) => {
        const idx = atIndex === undefined ? prev.headers.length : atIndex
        const nextHeaders = [...prev.headers]
        nextHeaders.splice(idx, 0, `Column ${prev.headers.length + 1}`)
        const nextRows = prev.rows.map((r) => {
          const copy = [...r]
          copy.splice(idx, 0, '')
          return copy
        })
        return { ...prev, headers: nextHeaders, rows: nextRows }
      })
    }

    const deleteColumn = (colIdx: number) => {
      if (doc.headers.length <= 1) return
      commitMutation((prev) => ({
        ...prev,
        headers: prev.headers.filter((_, i) => i !== colIdx),
        rows: prev.rows.map((r) => r.filter((_, i) => i !== colIdx)),
      }))
      if (sortState?.col === colIdx) setSortState(null)
    }

    const commitHeaderRename = () => {
      if (editingHeaderCol === null) return
      const col = editingHeaderCol
      const clean = headerDraft.trim() || `Column ${col + 1}`
      if (clean !== doc.headers[col]) {
        commitMutation((prev) => ({
          ...prev,
          headers: prev.headers.map((h, i) => (i === col ? clean : h)),
        }))
      }
      setEditingHeaderCol(null)
    }

    if (doc.exceedsVisualLimit) {
      return (
        <div
          className="rounded-xl border border-amber-500/35 bg-amber-500/10 p-6 text-center space-y-3"
          data-testid="tabular-large-file-guard"
        >
          <AlertTriangle className="mx-auto size-6 text-amber-600 dark:text-amber-400" />
          <p className="text-sm font-medium text-foreground">
            {t('tabular.tooLargeTitle', {
              rows: doc.totalRowCount.toLocaleString(),
              limit: MAX_VISUAL_TABULAR_ROWS.toLocaleString(),
            })}
          </p>
          <p className="text-xs text-muted-foreground">{t('tabular.tooLargeDesc')}</p>
          {onSwitchToSource && (
            <Button size="sm" variant="secondary" className="gap-1.5" onClick={onSwitchToSource}>
              <FileCode2 className="size-3.5" />
              <span>{t('tabular.openInSource')}</span>
            </Button>
          )}
        </div>
      )
    }

    const virtualItems = rowVirtualizer.getVirtualItems()
    const totalHeight = rowVirtualizer.getTotalSize()
    const paddingTop = virtualItems.length > 0 ? virtualItems[0]!.start : 0
    const paddingBottom =
      virtualItems.length > 0 ? totalHeight - virtualItems[virtualItems.length - 1]!.end : 0

    return (
      <div className="space-y-3" data-testid="tabular-visual-editor">
        {doc.parseWarning && (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/35 bg-amber-500/10 px-3.5 py-2 text-xs text-amber-900 dark:text-amber-200">
            <span className="inline-flex items-center gap-2">
              <AlertTriangle className="size-4 shrink-0" />
              <span>{t('tabular.parseWarning', { detail: doc.parseWarning })}</span>
            </span>
            {onSwitchToSource && (
              <Button size="sm" variant="outline" className="h-7 text-xs" onClick={onSwitchToSource}>
                {t('tabular.openInSource')}
              </Button>
            )}
          </div>
        )}

        {/* Quiet toolbar */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <div className="relative w-56">
              <Search className="pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground" />
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder={t('tabular.filterPlaceholder')}
                className="h-8 pl-8 pr-7 text-xs"
                data-testid="tabular-search-input"
              />
              {searchQuery && (
                <button
                  type="button"
                  onClick={() => setSearchQuery('')}
                  className="absolute right-2 top-2 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>

            <span className="text-xs text-muted-foreground tabular-nums">
              {t('tabular.summaryStats', {
                rows: visibleRowIndices.length,
                cols: doc.headers.length,
              })}
            </span>
          </div>

          <div className="flex items-center gap-1.5">
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-8 w-8"
              disabled={historyCounts.undo === 0}
              onClick={handleUndo}
              title={t('toolbar.undo')}
              aria-label={t('toolbar.undo')}
            >
              <Undo2 className="size-3.5" />
            </Button>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-8 w-8"
              disabled={historyCounts.redo === 0}
              onClick={handleRedo}
              title={t('toolbar.redo')}
              aria-label={t('toolbar.redo')}
            >
              <Redo2 className="size-3.5" />
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1 text-xs"
              onClick={() => addRow()}
              data-testid="tabular-add-row-btn"
            >
              <Plus className="size-3.5" />
              <span>{t('tabular.addRow')}</span>
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1 text-xs"
              onClick={() => addColumn()}
              data-testid="tabular-add-col-btn"
            >
              <Plus className="size-3.5" />
              <span>{t('tabular.addColumn')}</span>
            </Button>
          </div>
        </div>

        {/* Spreadsheet Grid */}
        <div
          ref={scrollParentRef}
          tabIndex={0}
          onKeyDown={handleGridKeyDown}
          onPaste={handleGridPaste}
          className="max-h-[70vh] overflow-auto rounded-xl border border-border/80 bg-background focus:outline-none custom-scrollbar"
          data-testid="tabular-grid-scroll"
        >
          <table className="w-full border-collapse text-xs">
            <thead className="sticky top-0 z-10 bg-muted/90 backdrop-blur-sm">
              <tr className="border-b border-border">
                <th className="w-12 border-r border-border/60 px-2 py-2 text-center font-mono text-[11px] font-medium text-muted-foreground select-none">
                  #
                </th>
                {doc.headers.map((header, colIdx) => (
                  <th
                    key={colIdx}
                    ref={(el) => {
                      headerRefs.current[colIdx] = el
                    }}
                    className="min-w-[140px] border-r border-border/60 px-2 py-1.5 text-left font-semibold text-foreground last:border-r-0"
                  >
                    {editingHeaderCol === colIdx ? (
                      <Input
                        value={headerDraft}
                        onChange={(e) => setHeaderDraft(e.target.value)}
                        onBlur={commitHeaderRename}
                        onKeyDown={(e) => {
                          if (e.nativeEvent.isComposing || e.keyCode === 229) return
                          if (e.key === 'Enter') {
                            e.preventDefault()
                            commitHeaderRename()
                          } else if (e.key === 'Escape') {
                            setEditingHeaderCol(null)
                          }
                        }}
                        autoFocus
                        className="h-6 bg-background px-1.5 text-xs font-semibold"
                      />
                    ) : (
                      <div className="flex items-center justify-between gap-1">
                        <button
                          type="button"
                          onDoubleClick={() => {
                            setEditingHeaderCol(colIdx)
                            setHeaderDraft(header)
                          }}
                          className="min-w-0 flex-1 truncate text-left hover:text-primary"
                          title={header}
                        >
                          {header || `Column ${colIdx + 1}`}
                        </button>
                        <DropdownMenu modal={false}>
                          <DropdownMenuTrigger asChild>
                            <button
                              type="button"
                              className="rounded p-0.5 text-muted-foreground hover:bg-background hover:text-foreground"
                              aria-label={t('tabular.columnMenu')}
                            >
                              <MoreHorizontal className="size-3.5" />
                            </button>
                          </DropdownMenuTrigger>
                          <DropdownMenuContent align="end" className="w-44">
                            <DropdownMenuItem
                              onClick={() => {
                                setEditingHeaderCol(colIdx)
                                setHeaderDraft(header)
                              }}
                            >
                              {t('tabular.renameColumn')}
                            </DropdownMenuItem>
                            <DropdownMenuItem
                              onClick={() =>
                                setSortState((s) =>
                                  s?.col === colIdx && s.dir === 'asc'
                                    ? { col: colIdx, dir: 'desc' }
                                    : { col: colIdx, dir: 'asc' },
                                )
                              }
                            >
                              <ArrowUpDown className="mr-2 size-3.5" />
                              {t('tabular.sortView')}
                            </DropdownMenuItem>
                            {sortState && (
                              <DropdownMenuItem onClick={() => setSortState(null)}>
                                {t('tabular.clearSort')}
                              </DropdownMenuItem>
                            )}
                            <DropdownMenuSeparator />
                            <DropdownMenuItem onClick={() => addColumn(colIdx)}>
                              {t('tableControls.addColLeft')}
                            </DropdownMenuItem>
                            <DropdownMenuItem onClick={() => addColumn(colIdx + 1)}>
                              {t('tableControls.addColRight')}
                            </DropdownMenuItem>
                            <DropdownMenuSeparator />
                            <DropdownMenuItem
                              disabled={doc.headers.length <= 1}
                              className="text-destructive focus:text-destructive"
                              onClick={() => deleteColumn(colIdx)}
                            >
                              <Trash2 className="mr-2 size-3.5" />
                              {t('tableControls.deleteCol')}
                            </DropdownMenuItem>
                          </DropdownMenuContent>
                        </DropdownMenu>
                      </div>
                    )}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {paddingTop > 0 && (
                <tr>
                  <td colSpan={doc.headers.length + 1} style={{ height: paddingTop }} />
                </tr>
              )}
              {virtualItems.map((vRow) => {
                const actualRowIdx = visibleRowIndices[vRow.index]!
                const row = doc.rows[actualRowIdx]!
                return (
                  <tr
                    key={actualRowIdx}
                    className="group/row border-b border-border/50 last:border-b-0 hover:bg-muted/25"
                  >
                    <td className="w-12 border-r border-border/60 bg-muted/20 px-1 text-center font-mono text-[11px] tabular-nums text-muted-foreground select-none">
                      <DropdownMenu modal={false}>
                        <DropdownMenuTrigger asChild>
                          <button
                            type="button"
                            className="inline-flex h-7 w-full items-center justify-center rounded hover:bg-muted hover:text-foreground"
                            aria-label={t('tabular.rowMenu', { row: actualRowIdx + 1 })}
                          >
                            {actualRowIdx + 1}
                          </button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="start" className="w-40">
                          <DropdownMenuItem onClick={() => addRow(actualRowIdx)}>
                            {t('tableControls.addRowAbove')}
                          </DropdownMenuItem>
                          <DropdownMenuItem onClick={() => addRow(actualRowIdx + 1)}>
                            {t('tableControls.addRowBelow')}
                          </DropdownMenuItem>
                          <DropdownMenuItem onClick={() => duplicateRow(actualRowIdx)}>
                            <Copy className="mr-2 size-3.5" />
                            {t('blockHandle.duplicate')}
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            disabled={actualRowIdx <= 0}
                            onClick={() => moveRow(actualRowIdx, -1)}
                          >
                            <ArrowUp className="mr-2 size-3.5" />
                            {t('blockHandle.moveUp')}
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            disabled={actualRowIdx >= doc.rows.length - 1}
                            onClick={() => moveRow(actualRowIdx, 1)}
                          >
                            <ArrowDown className="mr-2 size-3.5" />
                            {t('blockHandle.moveDown')}
                          </DropdownMenuItem>
                          <DropdownMenuSeparator />
                          <DropdownMenuItem
                            className="text-destructive focus:text-destructive"
                            onClick={() => deleteRow(actualRowIdx)}
                          >
                            <Trash2 className="mr-2 size-3.5" />
                            {t('tableControls.deleteRow')}
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </td>

                    {row.map((cellVal, colIdx) => {
                      const isSelected =
                        selectedCell?.row === actualRowIdx && selectedCell?.col === colIdx
                      const isEditing =
                        editingCell?.row === actualRowIdx && editingCell?.col === colIdx
                      return (
                        <td
                          key={colIdx}
                          onClick={() => {
                            if (editingCell && !isEditing) commitCellEdit()
                            setSelectedCell({ row: actualRowIdx, col: colIdx })
                          }}
                          onDoubleClick={() => startEditCell(actualRowIdx, colIdx)}
                          data-testid={`tabular-cell-${actualRowIdx}-${colIdx}`}
                          className={cn(
                            'h-[34px] max-w-[320px] cursor-cell border-r border-border/50 px-2 py-1 align-middle last:border-r-0',
                            isSelected && !isEditing && 'bg-primary/8 ring-1 ring-inset ring-primary/60',
                            isEditing && 'p-0',
                          )}
                        >
                          {isEditing ? (
                            <input
                              ref={cellInputRef}
                              type="text"
                              value={editDraft}
                              onChange={(e) => setEditDraft(e.target.value)}
                              onBlur={() => commitCellEdit()}
                              onKeyDown={(e) => {
                                if (e.nativeEvent.isComposing || e.keyCode === 229) return
                                if (e.key === 'Enter') {
                                  e.preventDefault()
                                  commitCellEdit('down')
                                } else if (e.key === 'Tab') {
                                  e.preventDefault()
                                  commitCellEdit(e.shiftKey ? 'left' : 'right')
                                } else if (e.key === 'Escape') {
                                  e.preventDefault()
                                  setEditingCell(null)
                                  scrollParentRef.current?.focus()
                                }
                              }}
                              className="h-[34px] w-full bg-background px-2 text-xs text-foreground focus:outline-none focus:ring-2 focus:ring-inset focus:ring-primary"
                              data-testid="tabular-cell-input"
                            />
                          ) : (
                            <span className="block truncate" title={cellVal}>
                              {cellVal}
                            </span>
                          )}
                        </td>
                      )
                    })}
                  </tr>
                )
              })}
              {paddingBottom > 0 && (
                <tr>
                  <td colSpan={doc.headers.length + 1} style={{ height: paddingBottom }} />
                </tr>
              )}
            </tbody>
          </table>
        </div>

        <p className="text-[11px] text-muted-foreground">{t('tabular.keyboardHint')}</p>
      </div>
    )
  },
)

export default TabularVisualEditor
