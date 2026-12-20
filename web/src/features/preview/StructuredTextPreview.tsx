import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { syntaxHighlightLanguages } from '@/features/preview/syntaxHighlightLanguages'
import { getCodeLanguage, isCsvFile } from '@/lib/capabilities'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useVirtualizer } from '@tanstack/react-virtual'
import type { Element, Root, RootContent } from 'hast'
import { createLowlight } from 'lowlight'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Check,
  Code2,
  Copy,
  Search,
  Table2,
  X,
} from 'lucide-react'
import Papa from 'papaparse'
import { type ReactNode, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'

interface StructuredTextPreviewProps {
  name: string
  mimeType?: string
  content: string
}

const lowlight = createLowlight(syntaxHighlightLanguages)

function getClassName(el: Element): string {
  const raw = el.properties?.className
  if (Array.isArray(raw)) return raw.map(String).join(' ')
  if (typeof raw === 'string') return raw
  return ''
}

function splitHastIntoReactLines(root: Root): ReactNode[][] {
  const lines: ReactNode[][] = [[]]
  let tokenId = 0

  const walk = (nodes: RootContent[], inheritedClasses: string[]) => {
    for (const node of nodes) {
      if (node.type === 'text') {
        const parts = node.value.split('\n')
        const combinedClass = inheritedClasses.join(' ')
        parts.forEach((part, idx) => {
          if (idx > 0) {
            lines.push([])
          }
          if (part.length > 0) {
            const currentLine = lines[lines.length - 1]
            if (combinedClass) {
              currentLine.push(
                <span key={tokenId++} className={combinedClass}>
                  {part}
                </span>,
              )
            } else {
              currentLine.push(part)
            }
          }
        })
      } else if (node.type === 'element') {
        const cls = getClassName(node)
        const nextClasses = cls ? [...inheritedClasses, cls] : inheritedClasses
        walk(node.children, nextClasses)
      }
    }
  }

  walk(root.children, [])
  return lines
}

function compareCsvCells(a: string, b: string): number {
  const aTrim = a.trim()
  const bTrim = b.trim()
  const aNum = aTrim !== '' ? Number(aTrim) : Number.NaN
  const bNum = bTrim !== '' ? Number(bTrim) : Number.NaN
  if (Number.isFinite(aNum) && Number.isFinite(bNum)) {
    return aNum - bNum
  }
  return aTrim.localeCompare(bTrim, undefined, { numeric: true, sensitivity: 'base' })
}

export function StructuredTextPreview({
  name,
  mimeType,
  content,
}: StructuredTextPreviewProps) {
  const { t } = useTranslation('kanri')
  const { disableDownload } = useWatermarkProtection()
  const csvMaxRows = useSiteConfigStore((s) => s.config.preview.csvPreviewMaxRows || 500)
  const isCsv = isCsvFile(name, mimeType)
  const [viewMode, setViewMode] = useState<'table' | 'raw'>(isCsv ? 'table' : 'raw')
  const [copied, setCopied] = useState(false)
  const [csvQuery, setCsvQuery] = useState('')
  const [sortCol, setSortCol] = useState<number | null>(null)
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('asc')

  const csvScrollRef = useRef<HTMLDivElement | null>(null)
  const codeScrollRef = useRef<HTMLDivElement | null>(null)

  const language = useMemo(() => getCodeLanguage(name, mimeType), [name, mimeType])

  const csvData = useMemo(() => {
    if (!isCsv) return null
    const parsed = Papa.parse<string[]>(content, {
      skipEmptyLines: true,
    })
    const rows = parsed.data ?? []
    const header = rows[0] ?? []
    const totalRows = Math.max(0, rows.length - 1)
    const body = rows.slice(1, csvMaxRows + 1).map((row, idx) => ({
      rowNo: idx + 1,
      cells: row,
    }))
    return {
      header,
      body,
      totalRows,
      truncated: totalRows > csvMaxRows,
      colCount: header.length,
    }
  }, [isCsv, content, csvMaxRows])

  const filteredCsvRows = useMemo(() => {
    if (!csvData) return []
    const q = csvQuery.trim().toLowerCase()
    const base = q
      ? csvData.body.filter((entry) =>
          entry.cells.some((cell) => String(cell ?? '').toLowerCase().includes(q)),
        )
      : csvData.body

    if (sortCol === null) return base
    const dir = sortDir === 'asc' ? 1 : -1
    return [...base].sort(
      (a, b) => compareCsvCells(a.cells[sortCol] ?? '', b.cells[sortCol] ?? '') * dir,
    )
  }, [csvData, csvQuery, sortCol, sortDir])

  // Skip eager lowlight computation when CSV is currently in table view
  const shouldHighlightRaw = !(isCsv && viewMode === 'table')
  const highlightedLines = useMemo<ReactNode[][]>(() => {
    if (!shouldHighlightRaw) return []
    try {
      if (language !== 'plaintext' && lowlight.registered(language)) {
        return splitHastIntoReactLines(lowlight.highlight(language, content))
      }
      if (language !== 'plaintext') {
        return splitHastIntoReactLines(lowlight.highlightAuto(content))
      }
    } catch {
      // Fallback to plain text lines
    }
    return content.split('\n').map((line) => [line])
  }, [content, language, shouldHighlightRaw])

  // eslint-disable-next-line react-hooks/incompatible-library
  const csvVirtualizer = useVirtualizer({
    count: filteredCsvRows.length,
    getScrollElement: () => csvScrollRef.current,
    estimateSize: () => 34,
    overscan: 15,
    initialRect: { width: 800, height: 520 },
  })

  const codeVirtualizer = useVirtualizer({
    count: highlightedLines.length,
    getScrollElement: () => codeScrollRef.current,
    estimateSize: () => 24,
    overscan: 20,
    initialRect: { width: 800, height: 560 },
  })

  const toggleCsvSort = (colIdx: number) => {
    if (sortCol === colIdx) {
      setSortDir((prev) => (prev === 'asc' ? 'desc' : 'asc'))
    } else {
      setSortCol(colIdx)
      setSortDir('asc')
    }
  }

  const handleCopy = async () => {
    if (disableDownload) return
    const ok = await copyTextToClipboard(content)
    if (ok) {
      setCopied(true)
      toast.success(t('common.copied'))
      window.setTimeout(() => setCopied(false), 1800)
    } else {
      toast.error(t('common.unknownError'))
    }
  }

  const rawCsvVirtualItems = csvVirtualizer.getVirtualItems()
  const csvVirtualItems =
    rawCsvVirtualItems.length > 0
      ? rawCsvVirtualItems
      : filteredCsvRows.slice(0, 50).map((_, index) => ({
          index,
          start: index * 34,
          end: (index + 1) * 34,
        }))
  const csvPaddingTop = rawCsvVirtualItems.length > 0 ? rawCsvVirtualItems[0].start : 0
  const csvPaddingBottom =
    rawCsvVirtualItems.length > 0
      ? Math.max(
          0,
          csvVirtualizer.getTotalSize() - rawCsvVirtualItems[rawCsvVirtualItems.length - 1].end,
        )
      : 0

  const rawCodeVirtualItems = codeVirtualizer.getVirtualItems()
  const codeVirtualItems =
    rawCodeVirtualItems.length > 0
      ? rawCodeVirtualItems
      : highlightedLines.slice(0, 80).map((_, index) => ({
          index,
          start: index * 24,
          end: (index + 1) * 24,
        }))
  const codePaddingTop = rawCodeVirtualItems.length > 0 ? rawCodeVirtualItems[0].start : 0
  const codePaddingBottom =
    rawCodeVirtualItems.length > 0
      ? Math.max(
          0,
          codeVirtualizer.getTotalSize() - rawCodeVirtualItems[rawCodeVirtualItems.length - 1].end,
        )
      : 0

  return (
    <div
      className="overflow-hidden rounded-xl border border-border/70 bg-card"
      data-testid="structured-text-preview"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
          <span className="rounded bg-background px-2 py-0.5 font-mono uppercase text-[11px] border">
            {isCsv ? (name.toLowerCase().endsWith('.tsv') ? 'TSV' : 'CSV') : language}
          </span>
          {isCsv && csvData && (
            <span>
              {t('viewer.csvRows', { rows: csvData.totalRows, cols: csvData.colCount })}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {isCsv && viewMode === 'table' && (
            <div className="relative w-44">
              <Search className="pointer-events-none absolute left-2 top-1.5 size-3.5 text-muted-foreground" />
              <Input
                value={csvQuery}
                onChange={(e) => setCsvQuery(e.target.value)}
                placeholder={t('viewer.csvFilterPlaceholder')}
                className="h-6 pl-7 pr-6 text-xs"
                aria-label={t('viewer.csvFilterPlaceholder')}
                data-testid="csv-search-input"
              />
              {csvQuery && (
                <button
                  type="button"
                  onClick={() => setCsvQuery('')}
                  aria-label={t('search.clearFilters')}
                  className="absolute right-1.5 top-1.5 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3" />
                </button>
              )}
            </div>
          )}
          {isCsv && (
            <div className="flex rounded-md border bg-background p-0.5">
              <Button
                type="button"
                variant={viewMode === 'table' ? 'secondary' : 'ghost'}
                size="sm"
                className="h-6 px-2 text-xs gap-1"
                onClick={() => setViewMode('table')}
              >
                <Table2 className="size-3" />
                {t('viewer.tableView')}
              </Button>
              <Button
                type="button"
                variant={viewMode === 'raw' ? 'secondary' : 'ghost'}
                size="sm"
                className="h-6 px-2 text-xs gap-1"
                onClick={() => setViewMode('raw')}
              >
                <Code2 className="size-3" />
                {t('viewer.rawView')}
              </Button>
            </div>
          )}
          {!disableDownload && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 px-2 text-xs gap-1"
              onClick={() => void handleCopy()}
            >
              {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
              {copied ? t('common.copied') : t('common.copy')}
            </Button>
          )}
        </div>
      </div>

      {isCsv && viewMode === 'table' && csvData?.truncated && (
        <div
          className="flex items-center gap-2 border-b bg-amber-500/10 px-3 py-1.5 text-xs text-amber-800 dark:text-amber-200"
          data-testid="csv-truncated-banner"
        >
          <AlertTriangle className="size-3.5 shrink-0" />
          <span>
            {t('viewer.csvTruncatedNotice', {
              shown: csvMaxRows,
              total: csvData.totalRows,
            })}
          </span>
        </div>
      )}

      {isCsv && viewMode === 'table' && csvData && csvData.header.length > 0 ? (
        <div ref={csvScrollRef} className="max-h-[70vh] overflow-auto custom-scrollbar">
          <table className="w-full border-collapse text-xs">
            <thead className="sticky top-0 z-10 bg-muted/90 backdrop-blur-xs">
              <tr>
                <th className="border-b border-r px-2.5 py-2 text-right font-mono text-muted-foreground w-10">
                  #
                </th>
                {csvData.header.map((cell, idx) => (
                  <th
                    key={idx}
                    aria-sort={
                      sortCol === idx
                        ? sortDir === 'asc'
                          ? 'ascending'
                          : 'descending'
                        : 'none'
                    }
                    className="border-b border-r px-3 py-2 text-left font-semibold whitespace-nowrap"
                  >
                    <button
                      type="button"
                      onClick={() => toggleCsvSort(idx)}
                      data-testid={`csv-sort-col-${idx}`}
                      className="inline-flex items-center gap-1 hover:text-primary"
                    >
                      <span>{cell}</span>
                      {sortCol !== idx ? (
                        <ArrowUpDown className="size-3 opacity-45" />
                      ) : sortDir === 'asc' ? (
                        <ArrowUp className="size-3 text-primary" />
                      ) : (
                        <ArrowDown className="size-3 text-primary" />
                      )}
                    </button>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-border/50">
              {csvPaddingTop > 0 && (
                <tr>
                  <td style={{ height: `${csvPaddingTop}px` }} colSpan={csvData.header.length + 1} />
                </tr>
              )}
              {csvVirtualItems.map((vRow) => {
                const entry = filteredCsvRows[vRow.index]
                if (!entry) return null
                return (
                  <tr
                    key={entry.rowNo}
                    data-index={vRow.index}
                    className="hover:bg-accent/30"
                  >
                    <td className="border-r px-2.5 py-1.5 text-right font-mono text-muted-foreground">
                      {entry.rowNo}
                    </td>
                    {csvData.header.map((_, colIdx) => (
                      <td
                        key={colIdx}
                        className="border-r px-3 py-1.5 whitespace-pre-wrap break-words max-w-xs"
                      >
                        {entry.cells[colIdx] ?? ''}
                      </td>
                    ))}
                  </tr>
                )
              })}
              {csvPaddingBottom > 0 && (
                <tr>
                  <td
                    style={{ height: `${csvPaddingBottom}px` }}
                    colSpan={csvData.header.length + 1}
                  />
                </tr>
              )}
            </tbody>
          </table>
        </div>
      ) : (
        <div
          ref={codeScrollRef}
          className="max-h-[72vh] overflow-auto p-3 font-mono text-xs leading-6 custom-scrollbar"
        >
          <table className="w-full border-collapse">
            <tbody>
              {codePaddingTop > 0 && (
                <tr>
                  <td style={{ height: `${codePaddingTop}px` }} colSpan={2} />
                </tr>
              )}
              {codeVirtualItems.map((vRow) => {
                const lineNodes = highlightedLines[vRow.index]
                if (!lineNodes) return null
                return (
                  <tr key={vRow.index} data-index={vRow.index} className="hover:bg-muted/30">
                    <td className="w-10 select-none pr-3 text-right text-muted-foreground/60 align-top">
                      {vRow.index + 1}
                    </td>
                    <td className="whitespace-pre-wrap break-all hljs !bg-transparent !p-0">
                      {lineNodes.length > 0 ? lineNodes : '\u00A0'}
                    </td>
                  </tr>
                )
              })}
              {codePaddingBottom > 0 && (
                <tr>
                  <td style={{ height: `${codePaddingBottom}px` }} colSpan={2} />
                </tr>
              )}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
