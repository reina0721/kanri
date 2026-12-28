'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  AlertTriangle,
  Copy,
  Database,
  Download,
  EyeOff,
  FileDown,
  FileSpreadsheet,
  FileText,
  Loader2,
  Lock,
  RefreshCw,
  Search,
  ShieldCheck,
  Table2,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { nodesAPI } from '@/lib/api'
import { mapApiError } from '@/lib/api/errors'
import type { SpaceNode } from '@/lib/api/types'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { arrayBufferToBase64, isFormatAllowedByPolicy } from './fileCapabilities'
import { formatConverterEngineLabel, mapOfficeErrorDiagnostic } from './officeDiagnostics'
import { PdfCanvasViewer } from './PdfCanvasViewer'
import { importBitableSpreadsheet } from './previewApi'
import type {
  PreviewArtifactStatus,
  SpreadsheetCell,
  SpreadsheetMeta,
  SpreadsheetRow,
  SpreadsheetRowsPage,
} from './types'
import { useOfficeArtifactPoller } from './useOfficeArtifactPoller'
import { usePreviewSiteConfig, useSearchDebounceMs } from './usePreviewConfig'
import './i18n'

export interface SpreadsheetReadOnlyViewerProps {
  spaceId?: string
  node?: SpaceNode
  title: string
  sizeBytes?: number
  canDownload: boolean
  canConvertToSuite?: boolean
  rawStreamUrl?: string
  initialQuery?: string
  loadMeta: (signal?: AbortSignal) => Promise<SpreadsheetMeta>
  loadRows: (params: {
    sheetIndex: number
    offset: number
    limit: number
    q?: string
    filterCol?: number
    signal?: AbortSignal
  }) => Promise<SpreadsheetRowsPage>
  getStatus?: (signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  triggerRender?: (force?: boolean, signal?: AbortSignal) => Promise<PreviewArtifactStatus>
  getDocumentUrl?: (cacheKey?: string) => string
  getPageUrl?: (page: number) => string
  onDownload?: () => void
  onExportPdf?: () => void
  exportingPdf?: boolean
  onArtifactChange?: (artifact: PreviewArtifactStatus | null) => void
  onConvertedToSuite?: (createdNode: SpaceNode) => void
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

export function SpreadsheetReadOnlyViewer({
  spaceId,
  node,
  title,
  sizeBytes,
  canDownload,
  canConvertToSuite = false,
  rawStreamUrl,
  initialQuery = '',
  loadMeta,
  loadRows,
  getStatus,
  triggerRender,
  getDocumentUrl,
  getPageUrl,
  onDownload,
  onExportPdf,
  exportingPdf = false,
  onArtifactChange,
  onConvertedToSuite,
}: SpreadsheetReadOnlyViewerProps) {
  const { t } = useTranslation('kanri')
  const previewCfg = usePreviewSiteConfig()
  const searchDebounceMs = useSearchDebounceMs()
  const pageSize = previewCfg.spreadsheetPageSize || 200
  const configuredMaxCols = previewCfg.spreadsheetMaxCols || 200
  const hideFormulasDlp = !canDownload && previewCfg.hideFormulasOnPreviewOnly !== false

  const formatAllowed = useMemo(
    () => isFormatAllowedByPolicy(title, previewCfg.enabledFormats, previewCfg.disabledFormats),
    [title, previewCfg.enabledFormats, previewCfg.disabledFormats],
  )

  const secureRasterForced =
    previewCfg.secureRasterMode === 'always' ||
    (previewCfg.secureRasterMode === 'preview_only' && !canDownload)

  const serverPdfAvailable = Boolean(
    previewCfg.enabled &&
      previewCfg.officeServerRenderEnabled !== false &&
      getStatus &&
      triggerRender &&
      getPageUrl,
  )

  const defaultView: 'grid' | 'pdf' =
    secureRasterForced && serverPdfAvailable
      ? 'pdf'
      : previewCfg.defaultSpreadsheetView === 'pdf' && serverPdfAvailable
        ? 'pdf'
        : 'grid'

  const [viewMode, setViewMode] = useState<'grid' | 'pdf'>(defaultView)
  const [meta, setMeta] = useState<SpreadsheetMeta | null>(null)
  const [metaLoading, setMetaLoading] = useState(viewMode === 'grid')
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
  const [convertingKind, setConvertingKind] = useState<'sheet' | 'bitable' | null>(null)

  const scrollParentRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    setViewMode(defaultView)
  }, [defaultView, title])

  const poller = useOfficeArtifactPoller({
    enabled: viewMode === 'pdf' && serverPdfAvailable && formatAllowed,
    triggerKey: `${title}:${sizeBytes ?? ''}:sheet-pdf`,
    pollTimeoutSeconds: previewCfg.pollTimeoutSeconds,
    getStatus: getStatus ?? (async () => ({ sourceSha256: '', status: 'unsupported', pageCount: 0 })),
    triggerRender:
      triggerRender ?? (async () => ({ sourceSha256: '', status: 'unsupported', pageCount: 0 })),
    onArtifactChange,
  })

  // Load spreadsheet metadata in Grid view
  useEffect(() => {
    if (viewMode !== 'grid' || !formatAllowed) return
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
  }, [viewMode, formatAllowed, loadMeta, t])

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
    if (viewMode !== 'grid' || !activeSheet) return
    const ctrl = new AbortController()
    setSelectedCell(null)
    void fetchRowsPage(0, false, ctrl.signal)
    return () => ctrl.abort()
  }, [viewMode, activeSheet, appliedQuery, filterCol, fetchRowsPage])

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setAppliedQuery(searchInput)
    }, searchDebounceMs)
    return () => window.clearTimeout(timer)
  }, [searchInput, searchDebounceMs])

  const displayCols = Math.min(Math.max(colCount, 1), configuredMaxCols)
  const colIndexes = useMemo(() => Array.from({ length: displayCols }, (_, i) => i), [displayCols])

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

  const canUpgradeSheet = Boolean(
    canConvertToSuite && spaceId && node && /\.(xlsx|xls|xlsm|ods|csv)$/i.test(title),
  )

  const handleConvertToOnlineSheet = async () => {
    if (!spaceId || !node) return
    setConvertingKind('sheet')
    try {
      const sheetsPayload: Array<{ name: string; rows: string[][] }> = []
      const targetSheets = meta?.sheets?.length ? meta.sheets.slice(0, 8) : []
      if (targetSheets.length > 0) {
        for (const sh of targetSheets) {
          const page = await loadRows({
            sheetIndex: sh.index,
            offset: 0,
            limit: 500,
          })
          const gridRows: string[][] = page.rows.map((r) => {
            const cols = Math.max(page.colCount, 1)
            const arr = Array.from({ length: cols }, () => '')
            for (const c of r.cells) {
              if (c.col >= 0 && c.col < cols) {
                arr[c.col] = (!hideFormulasDlp && c.formula) || c.value || ''
              }
            }
            return arr
          })
          sheetsPayload.push({ name: sh.name, rows: gridRows })
        }
      } else {
        sheetsPayload.push({ name: 'Sheet1', rows: [['']] })
      }
      const baseName = title.replace(/\.(xlsx|xls|xlsm|ods|csv)$/i, '')
      const created = await nodesAPI.createFile(spaceId, {
        parentId: node.parentId || undefined,
        name: `${baseName}.ksheet`,
        content: JSON.stringify({
          format: 'kanri.sheet.v1',
          sourceNodeId: node.nodeId,
          sheets: sheetsPayload,
        }),
        mimeType: 'application/vnd.kanri.sheet+json',
        changeNote: `Converted from ${title}`,
      })
      toast.success(t('previewExt.convertedToSheetToast'))
      onConvertedToSuite?.(created)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setConvertingKind(null)
    }
  }

  const handleConvertToBitable = async () => {
    if (!spaceId || !node) return
    setConvertingKind('bitable')
    try {
      const baseName = title.replace(/\.(xlsx|xls|xlsm|ods|csv)$/i, '')
      const created = await nodesAPI.createFile(spaceId, {
        parentId: node.parentId || undefined,
        name: `${baseName}.kbase`,
        content: JSON.stringify({ format: 'kanri.bitable.v1', sourceNodeId: node.nodeId }),
        mimeType: 'application/vnd.kanri.bitable+json',
        changeNote: `Created Kanri Base from ${title}`,
      })
      if (rawStreamUrl) {
        const resp = await fetch(rawStreamUrl, { credentials: 'include' })
        if (resp.ok) {
          if (/\.csv$/i.test(title)) {
            await importBitableSpreadsheet(spaceId, created.nodeId, {
              tableName: baseName,
              fileName: title,
              csvText: await resp.text(),
            })
          } else {
            const buf = await resp.arrayBuffer()
            await importBitableSpreadsheet(spaceId, created.nodeId, {
              tableName: baseName,
              fileName: title,
              contentBase64: arrayBufferToBase64(buf),
            })
          }
        }
      }
      toast.success(t('previewExt.convertedToBitableToast'))
      onConvertedToSuite?.(created)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setConvertingKind(null)
    }
  }

  const handleCopyCell = () => {
    if (!selectedCell || !canDownload) return
    const text =
      (!hideFormulasDlp && selectedCell.cell.formula) || selectedCell.cell.value || ''
    copyTextToClipboard(text)
    toast.success(t('viewer.cellCopied'))
  }

  const renderRowCells = (row: SpreadsheetRow) => {
    const byCol = new Map<number, SpreadsheetCell>()
    for (const c of row.cells) {
      byCol.set(c.col, c)
    }
    return (
      <>
        <div
          className="sticky left-0 z-10 flex w-[52px] shrink-0 select-none items-center justify-end border-r border-b bg-muted/60 px-2 font-mono text-[11px] tabular-nums text-muted-foreground"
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
              className={cn(
                'flex shrink-0 items-center truncate border-r border-b px-2 text-xs transition-colors',
                alignClass,
                cell?.bold && 'font-semibold',
                isSelected ? 'bg-primary/5 ring-2 ring-inset ring-primary' : 'hover:bg-muted/40',
              )}
              title={cell?.value || ''}
            >
              <span className="truncate">{cell?.value ?? ''}</span>
            </button>
          )
        })}
      </>
    )
  }

  if (!formatAllowed) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-center"
        data-testid="spreadsheet-format-disabled"
      >
        <Lock className="size-10 text-amber-500/70" />
        <div className="space-y-1">
          <p className="text-sm font-medium">{t('viewer.officeErrorFormatDisabled')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.officeErrorFormatDisabledHint')}
          </p>
        </div>
        {canDownload && onDownload && (
          <Button size="sm" onClick={onDownload}>
            <Download className="size-4" />
            <span>{t('viewer.download')}</span>
          </Button>
        )}
      </div>
    )
  }

  const engineLabel =
    viewMode === 'pdf' ? formatConverterEngineLabel(poller.artifact?.converterEngine, t) : null
  const diag = mapOfficeErrorDiagnostic(
    poller.artifact?.errorCode,
    poller.timedOut,
    poller.renderError,
    t,
  )

  const hasControlStrip = Boolean(
    serverPdfAvailable ||
      engineLabel ||
      poller.artifact?.rasterEnforced ||
      canUpgradeSheet ||
      (canDownload && onExportPdf),
  )

  return (
    <div className="space-y-2.5" data-testid="spreadsheet-readonly-viewer">
      {/* Top Mode & Conversion Strip */}
      {hasControlStrip && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-muted/30 px-3 py-1.5 text-xs print:hidden">
        <div className="flex flex-wrap items-center gap-1.5">
          {serverPdfAvailable && (
            <div className="inline-flex rounded-md border bg-background p-0.5">
              <button
                type="button"
                onClick={() => setViewMode('grid')}
                disabled={secureRasterForced}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors disabled:opacity-50',
                  viewMode === 'grid'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="spreadsheet-mode-grid"
              >
                <FileSpreadsheet className="size-3" />
                <span>{t('viewer.officeModeGrid')}</span>
              </button>
              <button
                type="button"
                onClick={() => setViewMode('pdf')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'pdf'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="spreadsheet-mode-pdf"
              >
                <FileText className="size-3" />
                <span>{t('viewer.officeModePdf')}</span>
              </button>
            </div>
          )}

          {engineLabel && (
            <Badge variant="outline" className="font-normal">
              {engineLabel}
            </Badge>
          )}
          {poller.artifact?.rasterEnforced && (
            <Badge variant="warning" className="gap-1">
              <ShieldCheck className="size-3" />
              <span>{t('viewer.officeRasterProtectedBadge')}</span>
            </Badge>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {canUpgradeSheet && (
            <>
              <Button
                size="sm"
                variant="outline"
                className="h-7 gap-1 px-2 text-xs"
                disabled={convertingKind !== null}
                onClick={() => void handleConvertToOnlineSheet()}
                data-testid="convert-sheet-to-ksheet-btn"
              >
                {convertingKind === 'sheet' ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Table2 className="size-3.5" />
                )}
                <span>{t('previewExt.upgradeToSheet')}</span>
              </Button>
              <Button
                size="sm"
                variant="default"
                className="h-7 gap-1 px-2 text-xs"
                disabled={convertingKind !== null}
                onClick={() => void handleConvertToBitable()}
                data-testid="convert-sheet-to-bitable-btn"
              >
                {convertingKind === 'bitable' ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Database className="size-3.5" />
                )}
                <span>{t('previewExt.upgradeToBitable')}</span>
              </Button>
            </>
          )}
          {canDownload && onExportPdf && (
            <Button
              size="sm"
              variant="outline"
              className="h-7 gap-1 px-2 text-xs"
              disabled={exportingPdf}
              onClick={onExportPdf}
            >
              {exportingPdf ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <FileDown className="size-3.5" />
              )}
              <span>{t('viewer.exportPdf')}</span>
            </Button>
          )}
        </div>
      </div>
      )}

      {/* PDF View Mode */}
      {viewMode === 'pdf' && serverPdfAvailable ? (
        poller.artifact?.status === 'ready' && poller.artifact.pageCount > 0 ? (
          getDocumentUrl &&
          poller.artifact.deliveryMode === 'pdf_range' &&
          !poller.artifact.rasterEnforced ? (
            <PdfCanvasViewer
              src={getDocumentUrl(poller.artifact.pdfBlobHash || poller.artifact.sourceSha256)}
              title={title}
              disableTextSelection={!canDownload}
              initialSearchQuery={initialQuery}
            />
          ) : (
            <PdfCanvasViewer
              title={title}
              totalPagesOverride={poller.artifact.pageCount}
              disableTextSelection={!canDownload || Boolean(poller.artifact.rasterEnforced)}
              rasterMode={Boolean(poller.artifact.rasterEnforced)}
              getPageUrl={getPageUrl}
              initialSearchQuery={initialQuery}
            />
          )
        ) : poller.renderLoading ||
          poller.artifact?.status === 'pending' ||
          poller.artifact?.status === 'processing' ? (
          <div className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-16 text-muted-foreground">
            <Loader2 className="size-6 animate-spin text-primary" />
            <p className="text-sm">{t('viewer.officeConverting')}</p>
          </div>
        ) : (
          <div className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card px-6 py-16 text-center">
            {diag.icon === 'lock' ? (
              <Lock className="size-10 text-amber-500/70" />
            ) : (
              <AlertTriangle className="size-10 text-muted-foreground/60" />
            )}
            <div className="max-w-md space-y-1">
              <p className="text-sm font-medium">{diag.title}</p>
              {diag.hint && <p className="text-xs text-muted-foreground">{diag.hint}</p>}
            </div>
            <div className="flex flex-wrap justify-center gap-2">
              {diag.retryable && (
                <Button size="sm" variant="outline" onClick={() => void poller.startRender(true)}>
                  <RefreshCw className="size-3.5" />
                  <span>{t('viewer.officeRetryRender')}</span>
                </Button>
              )}
              {!secureRasterForced && (
                <Button size="sm" variant="outline" onClick={() => setViewMode('grid')}>
                  <FileSpreadsheet className="size-3.5" />
                  <span>{t('viewer.officeModeGrid')}</span>
                </Button>
              )}
              {canDownload && onDownload && (
                <Button size="sm" onClick={onDownload}>
                  <Download className="size-4" />
                  <span>{t('viewer.download')}</span>
                </Button>
              )}
            </div>
          </div>
        )
      ) : metaLoading ? (
        <div
          className="flex flex-col items-center justify-center gap-2 rounded-xl border bg-card py-16 text-muted-foreground"
          data-testid="spreadsheet-loading"
        >
          <Loader2 className="size-6 animate-spin text-primary" />
          <p className="text-xs">{t('viewer.spreadsheetLoading')}</p>
        </div>
      ) : metaError || !meta ? (
        <div
          className="flex flex-col items-center justify-center gap-3 rounded-xl border bg-card py-14 text-center text-sm"
          data-testid="spreadsheet-error"
        >
          <AlertTriangle className="size-6 text-destructive" />
          <p className="max-w-md text-destructive">
            {metaError || t('viewer.spreadsheetLoadFailed')}
          </p>
          <div className="flex flex-wrap items-center justify-center gap-2">
            {serverPdfAvailable && (
              <Button size="sm" variant="outline" onClick={() => setViewMode('pdf')}>
                <FileText className="size-3.5" />
                <span>{t('viewer.switchToPdfView')}</span>
              </Button>
            )}
            {canDownload && onDownload && (
              <Button size="sm" onClick={onDownload}>
                <Download className="size-3.5" />
                <span>{t('viewer.download')}</span>
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div
          className="flex flex-col overflow-hidden rounded-xl border border-border/70 bg-background"
          data-testid="spreadsheet-grid-surface"
          aria-label={title}
        >
          {/* Search & Column Filter Toolbar */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2">
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={searchInput}
                  onChange={(e) => setSearchInput(e.target.value)}
                  placeholder={t('viewer.spreadsheetSearchPlaceholder')}
                  className="h-7 w-52 pl-8 pr-7 text-xs"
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
                className="h-7 rounded-md border border-input bg-background px-2 text-xs"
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
              {Boolean(meta.hiddenSheetCount) && (
                <span
                  className="inline-flex items-center gap-1 rounded bg-amber-500/10 px-2 py-0.5 text-amber-700 dark:text-amber-300"
                  data-testid="spreadsheet-hidden-sheets-notice"
                >
                  <EyeOff className="size-3" />
                  {t('viewer.spreadsheetHiddenSheetsRedacted', {
                    count: meta.hiddenSheetCount,
                  })}
                </span>
              )}
              <span className="font-mono tabular-nums">
                {t('viewer.spreadsheetStats', {
                  rows: appliedQuery.trim() ? matchedRows : totalRows,
                  cols: displayCols,
                })}
              </span>
            </div>
          </div>

          {/* Cell / Formula Inspection Bar (DLP-safe) */}
          <div
            className="flex items-center gap-2 border-b bg-card px-3 py-1.5 text-xs"
            data-testid="spreadsheet-formula-bar"
          >
            <span className="inline-flex min-w-[56px] justify-center rounded border bg-muted/60 px-2 py-0.5 font-mono text-[11px] font-semibold tabular-nums">
              {selectedCell
                ? `${colIndexToLetter(selectedCell.cell.col)}${selectedCell.rowNumber}`
                : 'fx'}
            </span>
            <div className="min-w-0 flex-1 truncate font-mono text-xs text-foreground">
              {selectedCell ? (
                !hideFormulasDlp && selectedCell.cell.formula ? (
                  <span>
                    <span className="text-primary">{selectedCell.cell.formula}</span>
                    {selectedCell.cell.value && (
                      <span className="ml-2 text-muted-foreground">
                        = {selectedCell.cell.value}
                      </span>
                    )}
                  </span>
                ) : (
                  <span>
                    {selectedCell.cell.value || '—'}
                    {hideFormulasDlp && selectedCell.cell.formula && (
                      <span className="ml-2 font-sans text-[11px] text-amber-600 dark:text-amber-400">
                        ({t('previewExt.formulaHiddenDlp')})
                      </span>
                    )}
                  </span>
                )
              ) : (
                <span className="font-sans text-muted-foreground">
                  {t('viewer.spreadsheetSelectCellHint')}
                </span>
              )}
            </div>
            {selectedCell && canDownload && (
              <Button
                size="icon-sm"
                variant="ghost"
                className="size-6 shrink-0"
                onClick={handleCopyCell}
                aria-label={t('common.copy')}
              >
                <Copy className="size-3.5" />
              </Button>
            )}
          </div>

          {/* Virtualized Grid Body */}
          {rowsError ? (
            <div className="flex flex-col items-center justify-center gap-2 py-12 text-center text-xs text-destructive">
              <AlertTriangle className="size-5" />
              <p>{rowsError}</p>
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
              className={cn(
                'relative h-[58vh] min-h-[340px] overflow-auto bg-background',
                !canDownload && 'select-none',
              )}
              data-testid="spreadsheet-grid-scroll"
            >
              <div style={{ width: `${totalTableWidth}px` }}>
                {/* Column Letters Header */}
                <div className="sticky top-0 z-20 flex h-7 bg-muted/95 backdrop-blur-xs">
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
                    size="sm"
                    variant="outline"
                    disabled={loadingMore}
                    onClick={() => void fetchRowsPage(rows.length, true)}
                    data-testid="spreadsheet-load-more"
                  >
                    {loadingMore && <Loader2 className="size-3.5 animate-spin" />}
                    <span>
                      {t('viewer.spreadsheetLoadMore', {
                        loaded: rows.length,
                        total: appliedQuery.trim() ? matchedRows : totalRows,
                      })}
                    </span>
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
                  className={cn(
                    'shrink-0 rounded-md px-3 py-1 text-xs font-medium transition-colors',
                    active
                      ? 'bg-background text-primary shadow-xs ring-1 ring-border'
                      : 'text-muted-foreground hover:bg-background/60 hover:text-foreground',
                  )}
                  data-testid={`spreadsheet-tab-${sheet.index}`}
                >
                  <span>{sheet.name}</span>
                  <span className="ml-1.5 font-mono text-[10px] opacity-60">
                    ({sheet.rowCount})
                  </span>
                </button>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}
