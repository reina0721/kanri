import { Button } from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { SafeMarkupPreview } from '@/features/preview/SafeMarkupPreview'
import { StructuredDataTree } from '@/features/preview/StructuredDataTree'
import { syntaxHighlightLanguages } from '@/features/preview/syntaxHighlightLanguages'
import { getCodeLanguage, getFileExtension, isCsvFile } from '@/lib/capabilities'
import { copyTextToClipboard } from '@/lib/clipboard'
import { isIgnoreRulesFile } from '@/lib/fileTaxonomy'
import { CompiledIgnoreMatcher } from '@/lib/upload/ignoreRules'
import { cn } from '@/lib/utils'
import { useSiteConfigStore } from '@/stores/siteConfig'
import { useVirtualizer } from '@tanstack/react-virtual'
import type { Element, Root, RootContent } from 'hast'
import { createLowlight } from 'lowlight'
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  BookOpen,
  Check,
  ChevronDown,
  ChevronUp,
  Code2,
  Copy,
  Eye,
  GitBranch,
  Search,
  ShieldCheck,
  Table2,
  WrapText,
  X,
} from 'lucide-react'
import Papa from 'papaparse'
import {
  type ReactNode,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
  type Ref,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

export interface StructuredTextPreviewHandle {
  scrollToLine: (line: number) => void
  scrollToColumn: (colIndex: number) => void
}

interface StructuredTextPreviewProps {
  name: string
  mimeType?: string
  content: string
  ref?: Ref<StructuredTextPreviewHandle>
}

type TextViewMode = 'table' | 'tree' | 'preview' | 'prose' | 'raw'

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

function classifyLogLevel(line: string): 'error' | 'warn' | 'info' | 'debug' | null {
  if (/\b(ERROR|FATAL|PANIC|CRITICAL|EXCEPTION)\b/i.test(line)) return 'error'
  if (/\b(WARN|WARNING)\b/i.test(line)) return 'warn'
  if (/\b(INFO|NOTICE)\b/i.test(line)) return 'info'
  if (/\b(DEBUG|TRACE)\b/i.test(line)) return 'debug'
  return null
}

function classifyDiffLine(line: string): 'add' | 'del' | 'hunk' | 'meta' | null {
  if (line.startsWith('diff --git ') || line.startsWith('index ') || line.startsWith('--- ') || line.startsWith('+++ ')) {
    return 'meta'
  }
  if (line.startsWith('@@')) return 'hunk'
  if (line.startsWith('+')) return 'add'
  if (line.startsWith('-')) return 'del'
  return null
}

export function StructuredTextPreview({
  name,
  mimeType,
  content,
  ref,
}: StructuredTextPreviewProps) {
  const { t } = useTranslation('kanri')
  const { disableDownload } = useWatermarkProtection()
  const csvMaxRows = useSiteConfigStore((s) => s.config.preview.csvPreviewMaxRows || 500)

  const ext = getFileExtension(name)
  const isCsv = isCsvFile(name, mimeType)
  const isJson = ext === 'json' || mimeType === 'application/json'
  const isHtml = ext === 'html' || ext === 'htm' || mimeType === 'text/html'
  const isSvg = ext === 'svg' || mimeType === 'image/svg+xml'
  const isPlainProse = ext === 'txt'
  const isLog = ext === 'log'
  const isDiff = ext === 'diff' || ext === 'patch'
  const isIgnoreFile = isIgnoreRulesFile(name)

  const parsedJson = useMemo(() => {
    if (!isJson) return { ok: false as const, data: null }
    try {
      return { ok: true as const, data: JSON.parse(content) as unknown }
    } catch {
      return { ok: false as const, data: null }
    }
  }, [isJson, content])

  const defaultMode: TextViewMode = isCsv
    ? 'table'
    : parsedJson.ok
      ? 'tree'
      : isPlainProse
        ? 'prose'
        : 'raw'

  const [viewMode, setViewMode] = useState<TextViewMode>(defaultMode)
  const [copied, setCopied] = useState(false)
  const [wordWrap, setWordWrap] = useState(true)
  const [csvQuery, setCsvQuery] = useState('')
  const [sortCol, setSortCol] = useState<number | null>(null)
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('asc')
  const [activeLine, setActiveLine] = useState<number | null>(null)
  const [codeQuery, setCodeQuery] = useState('')
  const [codeMatchIdx, setCodeMatchIdx] = useState(0)
  const [logFilter, setLogFilter] = useState<'all' | 'error' | 'warn' | 'info'>('all')
  const [ignoreTestPath, setIgnoreTestPath] = useState('')

  useEffect(() => {
    setViewMode(defaultMode)
    setActiveLine(null)
    setCodeQuery('')
    setCodeMatchIdx(0)
  }, [name, defaultMode])

  const csvScrollRef = useRef<HTMLDivElement | null>(null)
  const codeScrollRef = useRef<HTMLDivElement | null>(null)

  const language = useMemo(() => getCodeLanguage(name, mimeType), [name, mimeType])
  const rawLines = useMemo(() => content.replace(/\r\n/g, '\n').split('\n'), [content])

  const ignoreMatcher = useMemo(() => {
    if (!isIgnoreFile) return null
    return new CompiledIgnoreMatcher([
      { layer: 'space_file', sourceLabel: name, patternsText: content },
    ])
  }, [isIgnoreFile, name, content])

  const ignoreTestResult = useMemo(() => {
    if (!ignoreMatcher || !ignoreTestPath.trim()) return null
    const trimmed = ignoreTestPath.trim()
    return ignoreMatcher.evaluate(trimmed, trimmed.endsWith('/'))
  }, [ignoreMatcher, ignoreTestPath])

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

  const shouldHighlightRaw = viewMode === 'raw'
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
    return rawLines.map((line) => [line])
  }, [content, language, shouldHighlightRaw, rawLines])

  const visibleCodeEntries = useMemo(() => {
    return highlightedLines
      .map((nodes, idx) => ({
        lineNo: idx + 1,
        raw: rawLines[idx] ?? '',
        nodes,
      }))
      .filter((entry) => {
        if (!isLog || logFilter === 'all') return true
        const lvl = classifyLogLevel(entry.raw)
        if (logFilter === 'error') return lvl === 'error'
        if (logFilter === 'warn') return lvl === 'error' || lvl === 'warn'
        if (logFilter === 'info') return lvl === 'error' || lvl === 'warn' || lvl === 'info'
        return true
      })
  }, [highlightedLines, rawLines, isLog, logFilter])

  const codeMatchLineNumbers = useMemo(() => {
    const q = codeQuery.trim().toLowerCase()
    if (!q || viewMode !== 'raw') return []
    const hits: number[] = []
    for (const entry of visibleCodeEntries) {
      if (entry.raw.toLowerCase().includes(q)) {
        hits.push(entry.lineNo)
      }
    }
    return hits
  }, [codeQuery, viewMode, visibleCodeEntries])

  // eslint-disable-next-line react-hooks/incompatible-library
  const csvVirtualizer = useVirtualizer({
    count: filteredCsvRows.length,
    getScrollElement: () => csvScrollRef.current,
    estimateSize: () => 36,
    overscan: 18,
    initialRect: { width: 1000, height: 640 },
  })

  const codeVirtualizer = useVirtualizer({
    count: visibleCodeEntries.length,
    getScrollElement: () => codeScrollRef.current,
    estimateSize: () => 24,
    overscan: 24,
    initialRect: { width: 1000, height: 680 },
  })

  const jumpToLine = useCallback(
    (lineNo: number) => {
      if (viewMode !== 'raw') {
        setViewMode('raw')
      }
      setActiveLine(lineNo)
      const targetIdx = visibleCodeEntries.findIndex((e) => e.lineNo >= lineNo)
      if (targetIdx >= 0) {
        codeVirtualizer.scrollToIndex(targetIdx, { align: 'center' })
      }
    },
    [viewMode, visibleCodeEntries, codeVirtualizer],
  )

  const jumpToColumn = useCallback((colIndex: number) => {
    const scroller = csvScrollRef.current
    if (!scroller) return
    const th = scroller.querySelector<HTMLElement>(`[data-csv-col="${colIndex}"]`)
    th?.scrollIntoView({ behavior: 'smooth', inline: 'center', block: 'nearest' })
  }, [])

  useImperativeHandle(
    ref,
    () => ({
      scrollToLine: jumpToLine,
      scrollToColumn: jumpToColumn,
    }),
    [jumpToLine, jumpToColumn],
  )

  const jumpToCodeMatch = (nextIdx: number) => {
    if (codeMatchLineNumbers.length === 0) return
    const wrapped =
      ((nextIdx % codeMatchLineNumbers.length) + codeMatchLineNumbers.length) %
      codeMatchLineNumbers.length
    setCodeMatchIdx(wrapped)
    jumpToLine(codeMatchLineNumbers[wrapped]!)
  }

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
      : filteredCsvRows.slice(0, 60).map((_, index) => ({
          index,
          start: index * 36,
          end: (index + 1) * 36,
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
      : visibleCodeEntries.slice(0, 100).map((_, index) => ({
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

  const activeMatchLine =
    codeMatchLineNumbers.length > 0
      ? codeMatchLineNumbers[Math.min(codeMatchIdx, codeMatchLineNumbers.length - 1)]
      : null

  return (
    <div
      className="overflow-hidden rounded-xl border border-border/70 bg-background shadow-2xs"
      data-testid="structured-text-preview"
    >
      {/* Sticky Stage Ribbon */}
      <div className="sticky top-0 z-10 flex flex-wrap items-center justify-between gap-2 border-b border-border/70 bg-muted/40 px-3.5 py-2 text-xs backdrop-blur-xs">
        <div className="flex flex-wrap items-center gap-2 text-muted-foreground tabular-nums">
          <span className="rounded-md bg-background px-2 py-0.5 font-mono uppercase text-[11px] font-medium text-foreground border border-border/70">
            {isCsv ? (name.toLowerCase().endsWith('.tsv') ? 'TSV' : 'CSV') : isIgnoreFile ? 'IGNORE' : language}
          </span>
          {isCsv && csvData ? (
            <span>
              {t('viewer.csvRows', { rows: csvData.totalRows, cols: csvData.colCount })}
            </span>
          ) : (
            <span>{t('viewer.linesCount', { count: rawLines.length })}</span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {/* In-file code search */}
          {viewMode === 'raw' && (
            <div className="flex items-center gap-1">
              <div className="relative w-40 sm:w-48">
                <Search className="pointer-events-none absolute left-2 top-1.5 size-3.5 text-muted-foreground" />
                <Input
                  value={codeQuery}
                  onChange={(e) => {
                    setCodeQuery(e.target.value)
                    setCodeMatchIdx(0)
                  }}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      jumpToCodeMatch(e.shiftKey ? codeMatchIdx - 1 : codeMatchIdx + 1)
                    }
                  }}
                  placeholder={t('viewer.findInFilePlaceholder')}
                  className="h-7 pl-7 pr-6 text-xs bg-background"
                  aria-label={t('viewer.findInFilePlaceholder')}
                  data-testid="code-search-input"
                />
                {codeQuery && (
                  <button
                    type="button"
                    onClick={() => setCodeQuery('')}
                    aria-label={t('search.clearFilters')}
                    className="absolute right-1.5 top-1.5 text-muted-foreground hover:text-foreground"
                  >
                    <X className="size-3.5" />
                  </button>
                )}
              </div>
              {codeQuery.trim().length > 0 && (
                <div className="flex items-center gap-0.5 text-[11px] tabular-nums text-muted-foreground">
                  <span className="px-1">
                    {codeMatchLineNumbers.length > 0
                      ? `${Math.min(codeMatchIdx + 1, codeMatchLineNumbers.length)}/${codeMatchLineNumbers.length}`
                      : '0/0'}
                  </span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-6 w-6"
                    disabled={codeMatchLineNumbers.length === 0}
                    onClick={() => jumpToCodeMatch(codeMatchIdx - 1)}
                    aria-label={t('viewer.prevPage')}
                  >
                    <ChevronUp className="size-3.5" />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-6 w-6"
                    disabled={codeMatchLineNumbers.length === 0}
                    onClick={() => jumpToCodeMatch(codeMatchIdx + 1)}
                    aria-label={t('viewer.nextPage')}
                  >
                    <ChevronDown className="size-3.5" />
                  </Button>
                </div>
              )}
            </div>
          )}

          {/* Log level filter */}
          {isLog && viewMode === 'raw' && (
            <div className="flex rounded-md border bg-background p-0.5">
              {(['all', 'error', 'warn', 'info'] as const).map((lvl) => (
                <button
                  key={lvl}
                  type="button"
                  onClick={() => setLogFilter(lvl)}
                  className={cn(
                    'rounded px-2 py-0.5 text-[11px] uppercase transition-colors',
                    logFilter === lvl
                      ? 'bg-secondary font-medium text-foreground'
                      : 'text-muted-foreground hover:text-foreground',
                  )}
                >
                  {lvl}
                </button>
              ))}
            </div>
          )}

          {/* CSV Filter */}
          {isCsv && viewMode === 'table' && (
            <div className="relative w-44">
              <Search className="pointer-events-none absolute left-2 top-1.5 size-3.5 text-muted-foreground" />
              <Input
                value={csvQuery}
                onChange={(e) => setCsvQuery(e.target.value)}
                placeholder={t('viewer.csvFilterPlaceholder')}
                className="h-7 pl-7 pr-6 text-xs bg-background"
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
                  <X className="size-3.5" />
                </button>
              )}
            </div>
          )}

          {/* Mode switchers by format */}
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

          {parsedJson.ok && (
            <div className="flex rounded-md border bg-background p-0.5">
              <Button
                type="button"
                variant={viewMode === 'tree' ? 'secondary' : 'ghost'}
                size="sm"
                className="h-6 px-2 text-xs gap-1"
                onClick={() => setViewMode('tree')}
                data-testid="structured-mode-tree"
              >
                <GitBranch className="size-3" />
                {t('viewer.treeView')}
              </Button>
              <Button
                type="button"
                variant={viewMode === 'raw' ? 'secondary' : 'ghost'}
                size="sm"
                className="h-6 px-2 text-xs gap-1"
                onClick={() => setViewMode('raw')}
                data-testid="structured-mode-raw"
              >
                <Code2 className="size-3" />
                {t('viewer.rawView')}
              </Button>
            </div>
          )}

          {(isHtml || isSvg) && (
            <div className="flex rounded-md border bg-background p-0.5">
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
              <Button
                type="button"
                variant={viewMode === 'preview' ? 'secondary' : 'ghost'}
                size="sm"
                className="h-6 px-2 text-xs gap-1"
                onClick={() => setViewMode('preview')}
                data-testid="structured-mode-preview"
              >
                <Eye className="size-3" />
                {t('viewer.sandboxPreview')}
              </Button>
            </div>
          )}

          {isPlainProse && (
            <div className="flex rounded-md border bg-background p-0.5">
              <Button
                type="button"
                variant={viewMode === 'prose' ? 'secondary' : 'ghost'}
                size="sm"
                className="h-6 px-2 text-xs gap-1"
                onClick={() => setViewMode('prose')}
              >
                <BookOpen className="size-3" />
                {t('viewer.readingView')}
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

          {viewMode === 'raw' && (
            <Button
              type="button"
              variant={wordWrap ? 'secondary' : 'outline'}
              size="icon"
              className="h-7 w-7"
              onClick={() => setWordWrap((w) => !w)}
              title={t('viewer.toggleWordWrap')}
              aria-label={t('viewer.toggleWordWrap')}
            >
              <WrapText className="size-3.5" />
            </Button>
          )}

          {!disableDownload && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-7 px-2 text-xs gap-1 bg-background"
              onClick={() => void handleCopy()}
            >
              {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
              {copied ? t('common.copied') : t('common.copy')}
            </Button>
          )}
        </div>
      </div>

      {/* Live Path Tester strip when viewing .kanriignore / .gitignore */}
      {isIgnoreFile && (
        <div
          className="flex flex-wrap items-center gap-2 border-b border-border/60 bg-amber-500/5 px-3.5 py-2 text-xs"
          data-testid="ignore-file-tester"
        >
          <ShieldCheck className="size-4 shrink-0 text-amber-600 dark:text-amber-400" />
          <span className="font-medium text-foreground">{t('uploadRules.testPathLabel')}</span>
          <Input
            value={ignoreTestPath}
            onChange={(e) => setIgnoreTestPath(e.target.value)}
            placeholder={t('uploadRules.testPathPlaceholder')}
            className="h-7 w-56 bg-background font-mono text-xs sm:w-72"
          />
          {ignoreTestResult && (
            <span
              className={cn(
                'inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-medium',
                ignoreTestResult.ignored
                  ? 'bg-amber-500/15 text-amber-800 dark:text-amber-200'
                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
              )}
            >
              {ignoreTestResult.ignored
                ? t('uploadRules.testResultIgnored', {
                    pattern: ignoreTestResult.reason?.pattern ?? '',
                    line: ignoreTestResult.reason?.lineNumber ?? 1,
                  })
                : t('uploadRules.testResultAllowed')}
            </span>
          )}
        </div>
      )}

      {isCsv && viewMode === 'table' && csvData?.truncated && (
        <div
          className="flex items-center gap-2 border-b bg-amber-500/10 px-3.5 py-1.5 text-xs text-amber-800 dark:text-amber-200"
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

      {/* Active Body Surface */}
      {viewMode === 'tree' && parsedJson.ok ? (
        <StructuredDataTree data={parsedJson.data} disableCopy={disableDownload} />
      ) : viewMode === 'preview' && (isHtml || isSvg) ? (
        <SafeMarkupPreview kind={isSvg ? 'svg' : 'html'} content={content} title={name} />
      ) : viewMode === 'prose' && isPlainProse ? (
        <article
          className="min-h-[45vh] px-6 py-6 text-[15px] leading-7 text-foreground/95 whitespace-pre-wrap break-words sm:px-8"
          data-testid="plain-text-prose-view"
        >
          {content || <span className="text-muted-foreground">{t('viewer.emptyFile')}</span>}
        </article>
      ) : isCsv && viewMode === 'table' && csvData && csvData.header.length > 0 ? (
        <div ref={csvScrollRef} className="max-h-[82vh] overflow-auto custom-scrollbar">
          <table className="w-full border-collapse text-xs">
            <thead className="sticky top-0 z-10 bg-muted/95 backdrop-blur-xs">
              <tr>
                <th className="w-11 border-b border-r px-2.5 py-2.5 text-right font-mono text-muted-foreground tabular-nums">
                  #
                </th>
                {csvData.header.map((cell, idx) => (
                  <th
                    key={idx}
                    data-csv-col={idx}
                    aria-sort={
                      sortCol === idx
                        ? sortDir === 'asc'
                          ? 'ascending'
                          : 'descending'
                        : 'none'
                    }
                    className="border-b border-r px-3 py-2.5 text-left font-semibold whitespace-nowrap"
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
                    className="hover:bg-accent/35 transition-colors"
                  >
                    <td className="border-r px-2.5 py-2 text-right font-mono tabular-nums text-muted-foreground">
                      {entry.rowNo}
                    </td>
                    {csvData.header.map((_, colIdx) => (
                      <td
                        key={colIdx}
                        className="max-w-sm border-r px-3 py-2 whitespace-pre-wrap break-words"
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
          className="min-h-[48vh] max-h-[84vh] overflow-auto py-2 font-mono text-[13px] leading-6 custom-scrollbar"
        >
          <table className="w-full border-collapse">
            <tbody>
              {codePaddingTop > 0 && (
                <tr>
                  <td style={{ height: `${codePaddingTop}px` }} colSpan={2} />
                </tr>
              )}
              {codeVirtualItems.map((vRow) => {
                const entry = visibleCodeEntries[vRow.index]
                if (!entry) return null
                const isHighlightedLine =
                  activeLine === entry.lineNo || activeMatchLine === entry.lineNo
                const isSearchHit =
                  codeQuery.trim().length > 0 &&
                  entry.raw.toLowerCase().includes(codeQuery.trim().toLowerCase())
                const diffKind = isDiff ? classifyDiffLine(entry.raw) : null
                const logLevel = isLog ? classifyLogLevel(entry.raw) : null

                return (
                  <tr
                    key={entry.lineNo}
                    data-index={vRow.index}
                    data-line={entry.lineNo}
                    className={cn(
                      'hover:bg-muted/35 transition-colors',
                      isHighlightedLine && 'bg-primary/12 ring-1 ring-inset ring-primary/30',
                      !isHighlightedLine && isSearchHit && 'bg-amber-500/12',
                      diffKind === 'add' && 'bg-emerald-500/10',
                      diffKind === 'del' && 'bg-rose-500/10',
                      diffKind === 'hunk' && 'bg-sky-500/10 font-semibold',
                      diffKind === 'meta' && 'bg-muted/50 font-semibold',
                      logLevel === 'error' && 'bg-rose-500/8',
                      logLevel === 'warn' && 'bg-amber-500/8',
                    )}
                  >
                    <td className="w-12 select-none px-3 text-right align-top text-xs tabular-nums text-muted-foreground/65">
                      <button
                        type="button"
                        onClick={() => setActiveLine(entry.lineNo)}
                        className="hover:text-primary"
                        aria-label={`Line ${entry.lineNo}`}
                      >
                        {entry.lineNo}
                      </button>
                    </td>
                    <td
                      className={cn(
                        'pr-4 hljs !bg-transparent !p-0',
                        wordWrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre',
                      )}
                    >
                      {entry.nodes.length > 0 ? entry.nodes : '\u00A0'}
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
