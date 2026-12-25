import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import type {
  SpreadsheetCell,
  SpreadsheetMeta,
  SpreadsheetRow,
  SpreadsheetRowsPage,
} from '@kanri/contracts-sdk'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  AlertTriangle,
  Copy,
  Download,
  EyeOff,
  FileSpreadsheet,
  FileText,
  Loader2,
  Search,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'

export interface SpreadsheetPreviewViewerProps {
  title: string
  canDownload: boolean
  loadMeta: (signal?: AbortSignal) => Promise<SpreadsheetMeta>
  loadRows: (params: {
    sheetIndex: number
    offset: number
    limit: number
    q?: string
    filterCol?: number
    signal?: AbortSignal
  }) => Promise<SpreadsheetRowsPage>
  initialQuery?: string
  onFallbackPdf?: () => void
  onDownload?: () => void
}

function colIndexToLetter(col: number): string {
  let n = col + 1
  let out = ''
  while (n > 0) {
    const rem = (n - 1) % 26
    out = String.fromCharCode(65 + rem) + out
    n = Math.floor((n - 1) / 26)
  }
  return out
}

export function SpreadsheetPreviewViewer({
  title,
  canDownload,
  loadMeta,
  loadRows,
  initialQuery = '',
  onFallbackPdf,
  onDownload,
}: SpreadsheetPreviewViewerProps) {
  const { t } = useTranslation('kanri')
  const pageSize = useSiteConfigStore((s) => s.config.preview.spreadsheetPageSize || 200)

  const [meta, setMeta] = useState<SpreadsheetMeta | null>(null)
  const [metaLoading, setMetaLoading] = useState(true)
  const [metaError, setMetaError] = useState<string | null>(null)

  const [activeSheetIdx, setActiveSheetIdx] = useState<number>(0)
  const [rows, setRows] = useState<SpreadsheetRow[]>([])
  const [totalRows, setTotalRows] = useState(0)
  const [matchedRows, setMatchedRows] = useState(0)
  const [colCount, setColCount] = useState(0)
  const [hasMore, setHasMore] = useState(false)
  const [rowsLoading, setRowsLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [rowsError, setRowsError] = useState<string | null>(null)

  const [searchInput, setSearchInput] = useState(initialQuery)
  const [appliedQuery, setAppliedQuery] = useState(initialQuery)
  const [filterCol, setFilterCol] = useState<number>(-1)
  const [selectedCell, setSelectedCell] = useState<{
    rowNumber: number
    cell: SpreadsheetCell
  } | null>(null)

  const scrollParentRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    const ctrl = new AbortController()
    setMetaLoading(true)
    setMetaError(null)
    setMeta(null)
    loadMeta(ctrl.signal)
      .then((res) => {
        if (ctrl.signal.aborted) return
        setMeta(res)
        if (res.sheets.length > 0) {
          setActiveSheetIdx(res.sheets[0]!.index)
          setRowsLoading(true)
        }
        setMetaLoading(false)
      })
      .catch((err) => {
        if (ctrl.signal.aborted) return
        setMetaError(mapApiError(err, t('viewer.spreadsheetLoadFailed')).message)
        setMetaLoading(false)
      })
    return () => ctrl.abort()
  }, [loadMeta, t])

  const activeSheet = useMemo(
    () => meta?.sheets.find((s) => s.index === activeSheetIdx) ?? meta?.sheets[0] ?? null,
    [meta, activeSheetIdx],
  )

  const fetchRowsPage = useCallback(
    async (offset: number, append: boolean, signal?: AbortSignal) => {
      if (!activeSheet) return
      if (append) {
        setLoadingMore(true)
      } else {
        setRowsLoading(true)
        setRowsError(null)
      }
      try {
        const res = await loadRows({
          sheetIndex: activeSheet.index,
          offset,
          limit: pageSize,
          q: appliedQuery.trim() || undefined,
          filterCol,
          signal,
        })
        if (signal?.aborted) return
        setRows((prev) => (append ? [...prev, ...res.rows] : res.rows))
        setTotalRows(res.totalRows)
        setMatchedRows(res.matchedRows)
        setColCount(Math.max(res.colCount, activeSheet.colCount, 1))
        setHasMore(res.hasMore)
      } catch (err) {
        if (!signal?.aborted) {
          setRowsError(mapApiError(err, t('viewer.spreadsheetLoadFailed')).message)
        }
      } finally {
        if (!signal?.aborted) {
          setRowsLoading(false)
          setLoadingMore(false)
        }
      }
    },
    [activeSheet, loadRows, pageSize, appliedQuery, filterCol, t],
  )

  useEffect(() => {
    if (!activeSheet) return
    const ctrl = new AbortController()
    setSelectedCell(null)
    void fetchRowsPage(0, false, ctrl.signal)
    return () => ctrl.abort()
  }, [activeSheet, appliedQuery, filterCol, fetchRowsPage])

  const searchDebounceMs = useSiteConfigStore((s) => s.config.portal.searchDebounceMs || 250)
  const configuredMaxCols = useSiteConfigStore((s) => s.config.preview.spreadsheetMaxCols || 200)

  // Debounce search input
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setAppliedQuery(searchInput)
    }, searchDebounceMs)
    return () => window.clearTimeout(timer)
  }, [searchInput, searchDebounceMs])

  const displayCols = Math.min(Math.max(colCount, 1), configuredMaxCols)
  const colIndexes = useMemo(
    () => Array.from({ length: displayCols }, (_, i) => i),
    [displayCols],
  )

  const colWidthsPx = useMemo(() => {
    const widths = activeSheet?.colWidths ?? []
    return colIndexes.map((idx) => {
      const ch = widths[idx]
      if (!ch || ch <= 0) return 128
      return Math.max(72, Math.min(360, Math.round(ch * 8.2)))
    })
  }, [activeSheet?.colWidths, colIndexes])

  const totalTableWidth = useMemo(
    () => 52 + colWidthsPx.reduce((acc, w) => acc + w, 0),
    [colWidthsPx],
  )

  const frozenRowsCount = Math.min(activeSheet?.frozen?.rows ?? 0, 5)
  const frozenRows = useMemo(
    () => (appliedQuery.trim() ? [] : rows.slice(0, frozenRowsCount)),
    [rows, frozenRowsCount, appliedQuery],
  )
  const bodyRows = useMemo(
    () => (appliedQuery.trim() ? rows : rows.slice(frozenRowsCount)),
    [rows, frozenRowsCount, appliedQuery],
  )

  const rowVirtualizer = useVirtualizer({
    count: bodyRows.length,
    getScrollElement: () => scrollParentRef.current,
    estimateSize: () => 30,
    overscan: 16,
  })

  const renderRowCells = (row: SpreadsheetRow) => {
    const byCol = new Map<number, SpreadsheetCell>()
    for (const c of row.cells) {
      byCol.set(c.col, c)
    }
    return (
      <>
        <div
          className="sticky left-0 z-10 flex w-[52px] shrink-0 items-center justify-end border-r border-b bg-muted/60 px-2 font-mono text-[11px] text-muted-foreground select-none"
          aria-hidden
        >
          {row.rowNumber}
        </div>
        {colIndexes.map((cIdx) => {
          const cell = byCol.get(cIdx)
          const isSelected =
            selectedCell?.rowNumber === row.rowNumber && selectedCell.cell.col === cIdx
          const alignClass =
            cell?.align === 'right' || cell?.type === 'number'
              ? 'justify-end text-right'
              : cell?.align === 'center'
                ? 'justify-center text-center'
                : 'justify-start text-left'
          return (
            <button
              key={cIdx}
              type="button"
              onClick={() =>
                setSelectedCell({
                  rowNumber: row.rowNumber,
                  cell: cell ?? { col: cIdx, value: '' },
                })
              }
              style={{
                width: `${colWidthsPx[cIdx]}px`,
                backgroundColor: cell?.bgColor || undefined,
                color: cell?.fgColor || undefined,
              }}
              className={`flex shrink-0 items-center truncate border-r border-b px-2 text-xs transition-colors ${alignClass} ${
                cell?.bold ? 'font-semibold' : ''
              } ${
                isSelected
                  ? 'ring-2 ring-inset ring-primary bg-primary/5'
                  : 'hover:bg-muted/40'
              }`}
              title={cell?.value || ''}
            >
              <span className="truncate">{cell?.value ?? ''}</span>
            </button>
          )
        })}
      </>
    )
  }

  const handleCopyCell = async () => {
    if (!selectedCell || !canDownload) return
    const ok = await copyTextToClipboard(selectedCell.cell.formula || selectedCell.cell.value)
    if (ok) toast.success(t('viewer.cellCopied'))
  }

  if (metaLoading) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-2 py-16 text-muted-foreground"
        data-testid="spreadsheet-loading"
      >
        <Loader2 className="size-6 animate-spin text-primary" />
        <p className="text-xs">{t('viewer.spreadsheetLoading')}</p>
      </div>
    )
  }

  if (metaError || !meta) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 py-14 text-center text-sm"
        data-testid="spreadsheet-error"
      >
        <AlertTriangle className="size-6 text-destructive" />
        <p className="max-w-md text-destructive">{metaError || t('viewer.spreadsheetLoadFailed')}</p>
        {(onFallbackPdf || (canDownload && onDownload)) && (
          <div className="flex flex-wrap items-center justify-center gap-2 pt-1">
            {onFallbackPdf && (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={onFallbackPdf}
                className="gap-1.5"
                data-testid="spreadsheet-fallback-pdf-btn"
              >
                <FileText className="size-3.5" />
                <span>{t('viewer.switchToPdfView')}</span>
              </Button>
            )}
            {canDownload && onDownload && (
              <Button
                type="button"
                size="sm"
                onClick={onDownload}
                className="gap-1.5"
                data-testid="spreadsheet-download-btn"
              >
                <Download className="size-3.5" />
                <span>{t('viewer.download')}</span>
              </Button>
            )}
          </div>
        )}
      </div>
    )
  }

  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg border bg-background"
      data-testid="spreadsheet-preview-viewer"
      aria-label={title}
    >
      {/* Top toolbar: search, column filter, read-only status */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={searchInput}
              onChange={(e) => setSearchInput(e.target.value)}
              placeholder={t('viewer.spreadsheetSearchPlaceholder')}
              className="h-8 w-52 pl-8 pr-7 text-xs"
              data-testid="spreadsheet-search-input"
            />
            {searchInput && (
              <button
                type="button"
                onClick={() => setSearchInput('')}
                className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                aria-label={t('common.clear')}
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>

          <select
            value={filterCol}
            onChange={(e) => setFilterCol(Number(e.target.value))}
            className="h-8 rounded-md border border-input bg-background px-2 text-xs"
            aria-label={t('viewer.spreadsheetFilterCol')}
            data-testid="spreadsheet-filter-col"
          >
            <option value={-1}>{t('viewer.spreadsheetAllCols')}</option>
            {colIndexes.slice(0, 40).map((idx) => (
              <option key={idx} value={idx}>
                {colIndexToLetter(idx)}
              </option>
            ))}
          </select>
        </div>

        <div className="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
          {meta.hiddenSheetCount ? (
            <span
              className="inline-flex items-center gap-1 rounded bg-amber-500/10 px-2 py-0.5 text-amber-700 dark:text-amber-300"
              data-testid="spreadsheet-hidden-sheets-notice"
            >
              <EyeOff className="size-3" />
              {t('viewer.spreadsheetHiddenSheetsRedacted', { count: meta.hiddenSheetCount })}
            </span>
          ) : null}
          <span className="font-mono">
            {appliedQuery.trim()
              ? `${matchedRows} / ${totalRows}`
              : t('viewer.spreadsheetStats', { rows: totalRows, cols: displayCols })}
          </span>
        </div>
      </div>

      {/* Formula / Active Cell Inspection Bar (Strictly Read-Only) */}
      <div
        className="flex items-center gap-2 border-b bg-card px-3 py-1.5 text-xs"
        data-testid="spreadsheet-formula-bar"
      >
        <span className="min-w-12 rounded border bg-muted px-1.5 py-0.5 text-center font-mono text-[11px] font-medium">
          {selectedCell
            ? `${colIndexToLetter(selectedCell.cell.col)}${selectedCell.rowNumber}`
            : '—'}
        </span>
        <span className="font-mono text-[11px] text-muted-foreground">fx</span>
        <div className="min-w-0 flex-1 truncate font-mono text-xs text-foreground">
          {selectedCell
            ? selectedCell.cell.formula || selectedCell.cell.value || '—'
            : t('viewer.spreadsheetSelectCellHint')}
        </div>
        {selectedCell && canDownload && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-6 px-2 text-[11px]"
            onClick={() => void handleCopyCell()}
          >
            <Copy className="mr-1 size-3" />
            {t('common.copy')}
          </Button>
        )}
      </div>

      {/* Virtualized Grid */}
      {rowsError ? (
        <div
          className="flex flex-col items-center justify-center gap-3 py-12 text-center text-xs"
          data-testid="spreadsheet-rows-error"
        >
          <p className="max-w-md text-destructive">{rowsError}</p>
          {(onFallbackPdf || (canDownload && onDownload)) && (
            <div className="flex flex-wrap items-center justify-center gap-2">
              {onFallbackPdf && (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={onFallbackPdf}
                  className="gap-1.5"
                  data-testid="spreadsheet-fallback-pdf-btn"
                >
                  <FileText className="size-3.5" />
                  <span>{t('viewer.switchToPdfView')}</span>
                </Button>
              )}
              {canDownload && onDownload && (
                <Button
                  type="button"
                  size="sm"
                  onClick={onDownload}
                  className="gap-1.5"
                  data-testid="spreadsheet-download-btn"
                >
                  <Download className="size-3.5" />
                  <span>{t('viewer.download')}</span>
                </Button>
              )}
            </div>
          )}
        </div>
      ) : rowsLoading ? (
        <div className="flex justify-center py-14">
          <Loader2 className="size-5 animate-spin text-muted-foreground" />
        </div>
      ) : rows.length === 0 ? (
        <div className="flex flex-col items-center justify-center gap-2 py-14 text-xs text-muted-foreground">
          <FileSpreadsheet className="size-7 opacity-40" />
          <p>{t('viewer.spreadsheetEmpty')}</p>
        </div>
      ) : (
        <div
          ref={scrollParentRef}
          className={`relative h-[58vh] min-h-[320px] overflow-auto bg-background ${
            canDownload ? '' : 'select-none'
          }`}
          data-testid="spreadsheet-grid-scroll"
        >
          <div style={{ width: `${totalTableWidth}px` }}>
            {/* Column Letters Header */}
            <div className="sticky top-0 z-20 flex h-7 bg-muted/95 backdrop-blur-sm">
              <div className="sticky left-0 z-30 flex w-[52px] shrink-0 items-center justify-center border-r border-b bg-muted font-mono text-[10px] text-muted-foreground">
                #
              </div>
              {colIndexes.map((idx) => (
                <div
                  key={idx}
                  style={{ width: `${colWidthsPx[idx]}px` }}
                  className="flex shrink-0 items-center justify-center border-r border-b font-mono text-[11px] font-medium text-muted-foreground"
                >
                  {colIndexToLetter(idx)}
                </div>
              ))}
            </div>

            {/* Frozen Header Rows */}
            {frozenRows.length > 0 && (
              <div className="sticky top-7 z-10 bg-card shadow-xs">
                {frozenRows.map((row) => (
                  <div key={`frozen-${row.rowNumber}`} className="flex h-[30px]">
                    {renderRowCells(row)}
                  </div>
                ))}
              </div>
            )}

            {/* Virtualized Body Rows */}
            <div
              style={{
                height: `${rowVirtualizer.getTotalSize()}px`,
                position: 'relative',
              }}
            >
              {rowVirtualizer.getVirtualItems().map((vRow) => {
                const row = bodyRows[vRow.index]
                if (!row) return null
                return (
                  <div
                    key={row.rowNumber}
                    style={{
                      position: 'absolute',
                      top: 0,
                      left: 0,
                      height: `${vRow.size}px`,
                      transform: `translateY(${vRow.start}px)`,
                    }}
                    className="flex w-full"
                  >
                    {renderRowCells(row)}
                  </div>
                )
              })}
            </div>
          </div>

          {hasMore && (
            <div className="sticky left-0 flex justify-center border-t bg-muted/20 py-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={loadingMore}
                onClick={() => void fetchRowsPage(rows.length, true)}
                data-testid="spreadsheet-load-more"
              >
                {loadingMore && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
                {t('viewer.spreadsheetLoadMore', {
                  loaded: rows.length,
                  total: appliedQuery.trim() ? matchedRows : totalRows,
                })}
              </Button>
            </div>
          )}
        </div>
      )}

      {/* Bottom Worksheet Tabs Bar */}
      <div
        className="flex items-center gap-1 overflow-x-auto border-t bg-muted/40 px-2 py-1.5"
        role="tablist"
        data-testid="spreadsheet-sheet-tabs"
      >
        {meta.sheets.map((sheet) => {
          const active = sheet.index === activeSheet?.index
          return (
            <button
              key={sheet.index}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setActiveSheetIdx(sheet.index)}
              className={`shrink-0 rounded-md px-3 py-1 text-xs font-medium transition-colors ${
                active
                  ? 'bg-background text-primary shadow-xs ring-1 ring-border'
                  : 'text-muted-foreground hover:bg-background/60 hover:text-foreground'
              }`}
              data-testid={`spreadsheet-tab-${sheet.index}`}
            >
              <span>{sheet.name}</span>
              <span className="ml-1.5 font-mono text-[10px] opacity-60">({sheet.rowCount})</span>
            </button>
          )
        })}
      </div>
    </div>
  )
}
