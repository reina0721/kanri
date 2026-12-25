import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { getFileExtension } from '@/lib/capabilities'
import { formatBytes } from '@/lib/config'
import { useSiteConfigStore } from '@/stores/siteConfig'
import type { XlsxSelectionContext, XlsxViewer } from '@silurus/ooxml/xlsx'
import {
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  FileSpreadsheet,
  Loader2,
  Lock,
  Maximize2,
  Search,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import {
  ClientPreviewSizeError,
  fetchBoundedArrayBuffer,
  handleOfficeHyperlinkClick,
  isInvalidPasswordOoxmlError,
  isPasswordRequiredOoxmlError,
  loadOptionalSpreadsheetModelSources,
  resolveCjkFallback,
} from './clientOfficeUtils'

export interface ExcelCanvasViewerProps {
  src: string
  filename: string
  sizeBytes?: number
  maxFileBytes: number
  canDownload?: boolean
  initialSearchQuery?: string
  onDownload?: () => void
  onFallbackServerGrid?: () => void
  onFallbackToPdf?: () => void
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

function formatCellCoord(row: number, col: number): string {
  return `${colIndexToLetter(col)}${row + 1}`
}

export function ExcelCanvasViewer({
  src,
  filename,
  sizeBytes,
  maxFileBytes,
  canDownload = true,
  initialSearchQuery = '',
  onDownload,
  onFallbackServerGrid,
  onFallbackToPdf,
}: ExcelCanvasViewerProps) {
  const { t, i18n } = useTranslation('kanri')
  const protection = useWatermarkProtection()
  const previewCfg = useSiteConfigStore((s) => s.config.preview)
  const effectiveCanDownload = canDownload && !protection.disableDownload
  const hideFormulas = !effectiveCanDownload && previewCfg.hideFormulasOnPreviewOnly
  const hideHiddenSheets = !effectiveCanDownload && previewCfg.hideHiddenSheetsOnPreviewOnly

  const mountRef = useRef<HTMLDivElement | null>(null)
  const viewerRef = useRef<XlsxViewer | null>(null)
  const rawBufferRef = useRef<ArrayBuffer | null>(null)

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [oversized, setOversized] = useState<{ actual: number; max: number } | null>(null)
  const [passwordNeeded, setPasswordNeeded] = useState(false)
  const [passwordInput, setPasswordInput] = useState('')
  const [passwordError, setPasswordError] = useState<string | null>(null)
  const [appliedPassword, setAppliedPassword] = useState<string | undefined>(undefined)

  const [sheetNames, setSheetNames] = useState<string[]>([])
  const [activeSheet, setActiveSheet] = useState(0)
  const [scale, setScale] = useState(1)
  const [selectionCtx, setSelectionCtx] = useState<XlsxSelectionContext | null>(null)

  const [searchOpen, setSearchOpen] = useState(Boolean(initialSearchQuery.trim()))
  const [searchQuery, setSearchQuery] = useState(initialSearchQuery)
  const [matchCount, setMatchCount] = useState(0)
  const [activeMatch, setActiveMatch] = useState(0)

  const ext = getFileExtension(filename)

  useEffect(() => {
    setAppliedPassword(undefined)
    setPasswordInput('')
    setPasswordNeeded(false)
    setPasswordError(null)
    rawBufferRef.current = null
  }, [src, filename])

  useEffect(() => {
    if (initialSearchQuery.trim()) {
      setSearchOpen(true)
      setSearchQuery(initialSearchQuery)
    }
  }, [initialSearchQuery])

  useEffect(() => {
    let cancelled = false
    const ctrl = new AbortController()
    let activeViewer: XlsxViewer | null = null

    setLoading(true)
    setError(null)
    setOversized(null)
    setSheetNames([])
    setActiveSheet(0)
    setSelectionCtx(null)

    async function mountWorkbook() {
      try {
        let buf = rawBufferRef.current
        if (!buf) {
          buf = await fetchBoundedArrayBuffer(src, maxFileBytes, ctrl.signal, sizeBytes)
          if (cancelled) return
          rawBufferRef.current = buf
        }

        const host = mountRef.current
        if (!host) return
        host.replaceChildren()

        const [xlsxMod, optionalSources] = await Promise.all([
          import('@silurus/ooxml/xlsx'),
          loadOptionalSpreadsheetModelSources(ext),
        ])
        if (cancelled) return

        const viewer = new xlsxMod.XlsxViewer(host, {
          cjkFallback: resolveCjkFallback(i18n.language),
          password: appliedPassword,
          showScrollbars: true,
          showZoomSlider: false,
          enableHyperlinks: true,
          onHyperlinkClick: handleOfficeHyperlinkClick,
          comments: true,
          hiddenSheetMode: hideHiddenSheets ? 'skip' : 'dim',
          zoomMin: 0.5,
          zoomMax: 2.0,
          ...optionalSources,
          onReady: (names) => {
            if (!cancelled) setSheetNames(names)
          },
          onSheetChange: (idx) => {
            if (!cancelled) {
              setActiveSheet(idx)
              setSelectionCtx(null)
            }
          },
          onScaleChange: (next) => {
            if (!cancelled) setScale(next)
          },
          onSelectionContextChange: (ctx) => {
            if (!cancelled) setSelectionCtx(ctx)
          },
          onError: (err) => {
            if (!cancelled) setError(err.message || t('viewer.spreadsheetLoadFailed'))
          },
        })
        activeViewer = viewer
        viewerRef.current = viewer

        await viewer.load(buf.slice(0))
        if (cancelled) {
          viewer.destroy()
          return
        }
        setPasswordNeeded(false)
        setPasswordError(null)
        setSheetNames(viewer.sheetNames)
        setActiveSheet(viewer.sheetIndex)
        setScale(viewer.getScale() || 1)
        setLoading(false)
      } catch (err) {
        if (cancelled || (err instanceof DOMException && err.name === 'AbortError')) return
        if (err instanceof ClientPreviewSizeError) {
          setOversized({ actual: err.actualBytes, max: err.maxBytes })
          setLoading(false)
          return
        }
        if (isPasswordRequiredOoxmlError(err)) {
          setPasswordNeeded(true)
          setPasswordError(
            isInvalidPasswordOoxmlError(err) ? t('viewer.clientInvalidPassword') : null,
          )
          setLoading(false)
          return
        }
        setError(err instanceof Error ? err.message : t('viewer.spreadsheetLoadFailed'))
        setLoading(false)
      }
    }

    void mountWorkbook()
    return () => {
      cancelled = true
      ctrl.abort()
      if (activeViewer) {
        activeViewer.destroy()
      }
      if (viewerRef.current === activeViewer) {
        viewerRef.current = null
      }
    }
  }, [
    src,
    ext,
    sizeBytes,
    maxFileBytes,
    appliedPassword,
    hideHiddenSheets,
    i18n.language,
    t,
  ])

  useEffect(() => {
    const v = viewerRef.current
    if (!v || loading || passwordNeeded || error || oversized) return
    const q = searchQuery.trim()
    if (!q) {
      v.clearFind()
      setMatchCount(0)
      setActiveMatch(0)
      return
    }
    let cancelled = false
    const timer = window.setTimeout(() => {
      void v
        .findText(q)
        .then(async (matches) => {
          if (cancelled) return
          setMatchCount(matches.length)
          if (matches.length > 0) {
            await v.findNext()
            if (!cancelled) setActiveMatch(1)
          } else {
            setActiveMatch(0)
          }
        })
        .catch(() => {
          if (!cancelled) {
            setMatchCount(0)
            setActiveMatch(0)
          }
        })
    }, 200)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [searchQuery, loading, passwordNeeded, error, oversized])

  // Compute Excel / WPS desktop Formula Bar + Status Bar Sum / Avg / Count from live selection
  const selectionSummary = useMemo(() => {
    if (!selectionCtx || selectionCtx.kind !== 'range') return null
    const sel = selectionCtx.selection
    const active = sel.activeCell
    const area = sel.areas[sel.activeAreaIndex]
    const coordLabel =
      area?.kind === 'cells'
        ? area.top === area.bottom && area.left === area.right
          ? formatCellCoord(area.top, area.left)
          : `${formatCellCoord(area.top, area.left)}:${formatCellCoord(area.bottom, area.right)}`
        : area?.kind === 'rows'
          ? `${area.firstRow + 1}:${area.lastRow + 1}`
          : formatCellCoord(active.row, active.col)

    const activeCellEntry =
      selectionCtx.cells.find(
        (c) => c.address.row === active.row && c.address.col === active.col,
      ) ?? selectionCtx.cells[0]

    const formulaText = activeCellEntry
      ? !hideFormulas && activeCellEntry.formula
        ? activeCellEntry.formula.startsWith('=')
          ? activeCellEntry.formula
          : `=${activeCellEntry.formula}`
        : activeCellEntry.displayText || ''
      : ''

    let nonEmptyCount = 0
    let numericCount = 0
    let sum = 0
    for (const c of selectionCtx.cells) {
      if (c.valueType !== 'empty' && (c.displayText !== '' || c.value !== null)) {
        nonEmptyCount += 1
      }
      if (c.valueType === 'number' && typeof c.value === 'number' && Number.isFinite(c.value)) {
        numericCount += 1
        sum += c.value
      }
    }
    return {
      coordLabel,
      formulaText,
      nonEmptyCount,
      numericCount,
      sum,
      avg: numericCount > 0 ? sum / numericCount : 0,
    }
  }, [selectionCtx, hideFormulas])

  const handleCopySelection = async () => {
    if (!effectiveCanDownload || !viewerRef.current) return
    try {
      const res = await viewerRef.current.copySelection()
      if (res && res.status === 'copied' && res.cellCount > 0) {
        toast.success(t('viewer.cellCopied'))
      }
    } catch {
      // Clipboard may be blocked by browser permissions
    }
  }

  const handleFindNext = async () => {
    const v = viewerRef.current
    if (!v || matchCount === 0) return
    await v.findNext()
    setActiveMatch((prev) => (prev >= matchCount ? 1 : prev + 1))
  }

  const handleFindPrev = async () => {
    const v = viewerRef.current
    if (!v || matchCount === 0) return
    await v.findPrev()
    setActiveMatch((prev) => (prev <= 1 ? matchCount : prev - 1))
  }

  if (oversized) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-3 rounded-lg border bg-card px-6 py-16 text-center"
        data-testid="excel-canvas-oversized"
      >
        <FileSpreadsheet className="size-10 text-amber-500/80" />
        <div className="max-w-md space-y-1">
          <p className="text-sm font-medium">{t('viewer.clientFileTooLargeTitle')}</p>
          <p className="text-xs text-muted-foreground">
            {t('viewer.clientFileTooLargeDesc', {
              size: formatBytes(oversized.actual),
              limit: formatBytes(oversized.max),
            })}
          </p>
        </div>
        <div className="flex flex-wrap justify-center gap-2">
          {onFallbackServerGrid && (
            <Button type="button" size="sm" variant="outline" onClick={onFallbackServerGrid}>
              {t('viewer.officeModeGrid')}
            </Button>
          )}
          {onFallbackToPdf && (
            <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
              {t('viewer.switchToPdfView')}
            </Button>
          )}
          {effectiveCanDownload && onDownload && (
            <Button type="button" size="sm" onClick={onDownload} className="gap-1.5">
              <Download className="size-4" />
              <span>{t('viewer.download')}</span>
            </Button>
          )}
        </div>
      </div>
    )
  }

  if (passwordNeeded) {
    return (
      <div
        className="flex flex-col items-center justify-center gap-4 rounded-lg border bg-card px-6 py-16 text-center"
        data-testid="excel-canvas-password-prompt"
      >
        <Lock className="size-9 text-amber-500/80" />
        <div className="max-w-sm space-y-1">
          <p className="text-sm font-medium">{t('viewer.clientPasswordPromptTitle')}</p>
          <p className="text-xs text-muted-foreground">{t('viewer.clientPasswordPromptDesc')}</p>
        </div>
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!passwordInput) return
            setAppliedPassword(passwordInput)
          }}
          className="flex w-full max-w-xs items-center gap-2"
        >
          <Input
            type="password"
            value={passwordInput}
            onChange={(e) => setPasswordInput(e.target.value)}
            placeholder={t('viewer.clientPasswordPlaceholder')}
            className="h-8 text-xs"
            autoComplete="off"
          />
          <Button type="submit" size="sm" className="h-8 shrink-0">
            {t('viewer.clientUnlock')}
          </Button>
        </form>
        {passwordError && <p className="text-xs text-destructive">{passwordError}</p>}
      </div>
    )
  }

  return (
    <div
      className="flex flex-col overflow-hidden rounded-lg border border-border/70 bg-background"
      data-testid="excel-canvas-viewer"
      onKeyDown={(e) => {
        if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
          e.preventDefault()
          setSearchOpen(true)
        } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c' && effectiveCanDownload) {
          void handleCopySelection()
        }
      }}
      tabIndex={0}
      aria-label={filename}
    >
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-1.5 text-xs">
        <div className="flex items-center gap-1.5">
          {searchOpen ? (
            <div className="flex items-center gap-1 rounded-md border bg-background px-1.5 py-0.5">
              <Search className="size-3.5 text-muted-foreground" />
              <Input
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    void (e.shiftKey ? handleFindPrev() : handleFindNext())
                  } else if (e.key === 'Escape') {
                    setSearchQuery('')
                    setSearchOpen(false)
                  }
                }}
                placeholder={t('viewer.spreadsheetSearchPlaceholder')}
                className="h-6 w-44 border-0 px-1 text-xs shadow-none focus-visible:ring-0"
                autoFocus
              />
              {searchQuery.trim() && (
                <span className="font-mono text-[11px] text-muted-foreground">
                  {matchCount > 0 ? `${activeMatch}/${matchCount}` : '0'}
                </span>
              )}
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6"
                disabled={matchCount === 0}
                onClick={() => void handleFindPrev()}
              >
                <ChevronUp className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6"
                disabled={matchCount === 0}
                onClick={() => void handleFindNext()}
              >
                <ChevronDown className="size-3.5" />
              </Button>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="h-6 w-6"
                onClick={() => {
                  setSearchQuery('')
                  setSearchOpen(false)
                }}
              >
                <X className="size-3.5" />
              </Button>
            </div>
          ) : (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setSearchOpen(true)}
            >
              <Search className="size-3.5" />
              <span>{t('viewer.searchInDocument')}</span>
            </Button>
          )}
        </div>

        <div className="flex items-center gap-1">
          {effectiveCanDownload && selectionSummary && (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => void handleCopySelection()}
            >
              <Copy className="size-3.5" />
              <span>{t('common.copy')}</span>
            </Button>
          )}
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7"
            onClick={() => viewerRef.current?.zoomOut()}
            aria-label={t('viewer.zoomOut')}
          >
            <ZoomOut className="size-3.5" />
          </Button>
          <span className="w-11 text-center font-mono text-[11px]">{Math.round(scale * 100)}%</span>
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="h-7 w-7"
            onClick={() => viewerRef.current?.zoomIn()}
            aria-label={t('viewer.zoomIn')}
          >
            <ZoomIn className="size-3.5" />
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="h-7 px-2 text-xs"
            onClick={() => viewerRef.current?.fitWidth()}
            title={t('viewer.fitWidth')}
          >
            <Maximize2 className="size-3.5" />
          </Button>
        </div>
      </div>

      {/* Desktop Excel / WPS Formula Bar (Read-Only) */}
      <div
        className="flex items-center gap-2 border-b bg-card px-3 py-1.5 text-xs"
        data-testid="excel-canvas-formula-bar"
      >
        <span className="min-w-14 rounded border bg-muted px-2 py-0.5 text-center font-mono text-[11px] font-medium">
          {selectionSummary?.coordLabel || '—'}
        </span>
        <span className="font-mono text-[11px] italic text-muted-foreground">fx</span>
        <div className="min-w-0 flex-1 truncate font-mono text-xs text-foreground">
          {selectionSummary?.formulaText || t('viewer.spreadsheetSelectCellHint')}
        </div>
      </div>

      {/* Main Canvas Stage */}
      {error ? (
        <div
          className="flex flex-col items-center justify-center gap-3 px-6 py-14 text-center text-xs"
          data-testid="excel-canvas-error"
        >
          <p className="max-w-md text-destructive">{error}</p>
          <div className="flex flex-wrap justify-center gap-2">
            {onFallbackServerGrid && (
              <Button type="button" size="sm" variant="outline" onClick={onFallbackServerGrid}>
                {t('viewer.officeModeGrid')}
              </Button>
            )}
            {onFallbackToPdf && (
              <Button type="button" size="sm" variant="outline" onClick={onFallbackToPdf}>
                {t('viewer.switchToPdfView')}
              </Button>
            )}
            {effectiveCanDownload && onDownload && (
              <Button type="button" size="sm" onClick={onDownload}>
                <Download className="mr-1.5 size-3.5" />
                {t('viewer.download')}
              </Button>
            )}
          </div>
        </div>
      ) : (
        <div
          className={`relative h-[calc(100dvh-14.5rem)] min-h-[500px] w-full overflow-hidden bg-white dark:bg-[#14161a] ${
            effectiveCanDownload ? '' : 'select-none'
          }`}
        >
          {loading && (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-2 bg-background/70 text-xs text-muted-foreground">
              <Loader2 className="size-6 animate-spin text-primary" />
              <span>{t('viewer.spreadsheetLoading')}</span>
            </div>
          )}
          <div ref={mountRef} className="h-full w-full" />
        </div>
      )}

      {/* Bottom Worksheet Tabs + Live Excel/WPS Aggregation Status Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-t bg-muted/40 px-2 py-1.5 text-xs">
        <div className="flex items-center gap-1 overflow-x-auto" role="tablist">
          {sheetNames.map((name, idx) => {
            const active = idx === activeSheet
            return (
              <button
                key={`${idx}-${name}`}
                type="button"
                role="tab"
                aria-selected={active}
                onClick={() => void viewerRef.current?.goToSheet(idx)}
                className={`shrink-0 rounded-md px-3 py-1 text-xs font-medium transition-colors ${
                  active
                    ? 'bg-background text-primary shadow-xs ring-1 ring-border'
                    : 'text-muted-foreground hover:bg-background/60 hover:text-foreground'
                }`}
              >
                {name}
              </button>
            )
          })}
        </div>

        {selectionSummary && selectionSummary.nonEmptyCount > 1 && (
          <div
            className="flex flex-wrap items-center gap-3 px-2 font-mono text-[11px] text-muted-foreground tabular-nums"
            data-testid="excel-canvas-status-agg"
          >
            <span>
              {t('viewer.excelAggCount')}: <strong className="text-foreground">{selectionSummary.nonEmptyCount}</strong>
            </span>
            {selectionSummary.numericCount > 0 && (
              <>
                <span>
                  {t('viewer.excelAggSum')}:{' '}
                  <strong className="text-foreground">
                    {selectionSummary.sum.toLocaleString(undefined, { maximumFractionDigits: 4 })}
                  </strong>
                </span>
                <span>
                  {t('viewer.excelAggAvg')}:{' '}
                  <strong className="text-foreground">
                    {selectionSummary.avg.toLocaleString(undefined, { maximumFractionDigits: 4 })}
                  </strong>
                </span>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
