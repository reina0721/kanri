'use client'

import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { common, createLowlight } from 'lowlight'
import Papa from 'papaparse'
import { parse as parseYaml } from 'yaml'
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
  ListTree,
  Search,
  ShieldCheck,
  Table2,
  WrapText,
  X,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn, copyTextToClipboard } from '@/lib/utils'
import {
  extractStructuredOutline,
  getCodeLanguage,
  getFileExtension,
  isCsvFile,
  isMarkdownFile,
  type StructuredOutlineItem,
} from './fileCapabilities'
import { MarkdownReadOnlyView } from './MarkdownReadOnlyView'
import { sanitizeHtmlToReact, sanitizeSvgToDataUri } from './sanitizeMarkup'
import { StructuredDataTree } from './StructuredDataTree'
import { usePreviewSiteConfig } from './usePreviewConfig'
import { useWatermarkProtection } from './WatermarkShield'
import './previewCodeTheme.css'
import './i18n'

const lowlight = createLowlight(common)

interface SimpleHastNode {
  type: string
  value?: string
  properties?: { className?: string | string[] }
  children?: SimpleHastNode[]
}

function splitHastIntoReactLines(root: { children?: SimpleHastNode[] }): React.ReactNode[][] {
  const lines: React.ReactNode[][] = [[]]
  let tokenId = 0

  const walk = (nodes: SimpleHastNode[], inheritedClasses: string[]) => {
    for (const node of nodes) {
      if (node.type === 'text' && typeof node.value === 'string') {
        const parts = node.value.split('\n')
        const combinedClass = inheritedClasses.join(' ')
        parts.forEach((part, idx) => {
          if (idx > 0) lines.push([])
          if (part.length > 0) {
            const currentLine = lines[lines.length - 1]!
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
        const raw = node.properties?.className
        const cls = Array.isArray(raw) ? raw.map(String).join(' ') : typeof raw === 'string' ? raw : ''
        const nextClasses = cls ? [...inheritedClasses, cls] : inheritedClasses
        if (node.children) walk(node.children, nextClasses)
      }
    }
  }

  walk(root.children ?? [], [])
  return lines
}

function compareCsvCells(a: string, b: string): number {
  const aTrim = a.trim()
  const bTrim = b.trim()
  const aNum = aTrim !== '' ? Number(aTrim) : Number.NaN
  const bNum = bTrim !== '' ? Number(bTrim) : Number.NaN
  if (Number.isFinite(aNum) && Number.isFinite(bNum)) return aNum - bNum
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
  if (
    line.startsWith('diff --git ') ||
    line.startsWith('index ') ||
    line.startsWith('--- ') ||
    line.startsWith('+++ ')
  ) {
    return 'meta'
  }
  if (line.startsWith('@@')) return 'hunk'
  if (line.startsWith('+')) return 'add'
  if (line.startsWith('-')) return 'del'
  return null
}

type TextViewMode = 'markdown' | 'table' | 'tree' | 'preview' | 'prose' | 'raw'

export interface StructuredTextViewerProps {
  name: string
  mimeType?: string
  content: string
  initialSearchQuery?: string
  showOutlineByDefault?: boolean
  className?: string
}

export function StructuredTextViewer({
  name,
  mimeType,
  content,
  initialSearchQuery = '',
  showOutlineByDefault = true,
  className,
}: StructuredTextViewerProps) {
  const { t } = useTranslation('kanri')
  const { preventCopyDownload } = useWatermarkProtection()
  const previewCfg = usePreviewSiteConfig()
  const csvMaxRows = previewCfg.csvPreviewMaxRows || 500

  const ext = getFileExtension(name)
  const isMarkdown = isMarkdownFile(name, mimeType)
  const isCsv = isCsvFile(name, mimeType)
  const isJson = ext === 'json' || mimeType === 'application/json'
  const isYaml = ext === 'yaml' || ext === 'yml' || mimeType === 'application/yaml'
  const isHtml = ext === 'html' || ext === 'htm' || mimeType === 'text/html'
  const isSvg = ext === 'svg' || mimeType === 'image/svg+xml'
  const isPlainProse = ext === 'txt'
  const isLog = ext === 'log'
  const isDiff = ext === 'diff' || ext === 'patch'

  const parsedTree = useMemo(() => {
    if (isJson) {
      try {
        return { ok: true as const, kind: 'json' as const, data: JSON.parse(content) as unknown }
      } catch {
        return { ok: false as const, kind: 'json' as const, data: null }
      }
    }
    if (isYaml) {
      try {
        const parsed = parseYaml(content) as unknown
        if (parsed !== null && typeof parsed === 'object') {
          return { ok: true as const, kind: 'yaml' as const, data: parsed }
        }
      } catch {
        // invalid yaml -> fall back to syntax-highlighted raw view
      }
      return { ok: false as const, kind: 'yaml' as const, data: null }
    }
    return { ok: false as const, kind: null, data: null }
  }, [isJson, isYaml, content])

  const defaultMode: TextViewMode = isMarkdown
    ? 'markdown'
    : isCsv
      ? 'table'
      : parsedTree.ok
        ? 'tree'
        : isHtml || isSvg
          ? 'preview'
          : isPlainProse
            ? 'prose'
            : 'raw'

  const [viewMode, setViewMode] = useState<TextViewMode>(defaultMode)
  const [copied, setCopied] = useState(false)
  const [wordWrap, setWordWrap] = useState(true)
  const [csvQuery, setCsvQuery] = useState(initialSearchQuery)
  const [sortCol, setSortCol] = useState<number | null>(null)
  const [sortDir, setSortDir] = useState<'asc' | 'desc'>('asc')
  const [activeLine, setActiveLine] = useState<number | null>(null)
  const [codeQuery, setCodeQuery] = useState(initialSearchQuery)
  const [codeMatchIdx, setCodeMatchIdx] = useState(0)
  const [logFilter, setLogFilter] = useState<'all' | 'error' | 'warn' | 'info'>('all')
  const [outlineOpen, setOutlineOpen] = useState(showOutlineByDefault)

  useEffect(() => {
    setViewMode(defaultMode)
    setActiveLine(null)
    setCodeMatchIdx(0)
  }, [name, defaultMode])

  const csvScrollRef = useRef<HTMLDivElement | null>(null)
  const codeScrollRef = useRef<HTMLDivElement | null>(null)

  const language = useMemo(() => getCodeLanguage(name, mimeType), [name, mimeType])
  const rawLines = useMemo(() => content.replace(/\r\n/g, '\n').split('\n'), [content])
  const outlineItems = useMemo(
    () => extractStructuredOutline(name, content, mimeType),
    [name, content, mimeType],
  )

  const csvData = useMemo(() => {
    if (!isCsv) return null
    const parsed = Papa.parse<string[]>(content, { skipEmptyLines: true })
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

  const highlightedLines = useMemo<React.ReactNode[][]>(() => {
    if (viewMode !== 'raw') return []
    try {
      if (language !== 'plaintext' && lowlight.registered(language)) {
        return splitHastIntoReactLines(
          lowlight.highlight(language, content) as unknown as { children?: SimpleHastNode[] },
        )
      }
      if (language !== 'plaintext') {
        return splitHastIntoReactLines(
          lowlight.highlightAuto(content) as unknown as { children?: SimpleHastNode[] },
        )
      }
    } catch {
      // fallback to plain lines
    }
    return rawLines.map((line) => [line])
  }, [content, language, viewMode, rawLines])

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
      if (entry.raw.toLowerCase().includes(q)) hits.push(entry.lineNo)
    }
    return hits
  }, [codeQuery, viewMode, visibleCodeEntries])

  const csvVirtualizer = useVirtualizer({
    count: filteredCsvRows.length,
    getScrollElement: () => csvScrollRef.current,
    estimateSize: () => 36,
    overscan: 18,
  })

  const codeVirtualizer = useVirtualizer({
    count: visibleCodeEntries.length,
    getScrollElement: () => codeScrollRef.current,
    estimateSize: () => 24,
    overscan: 24,
  })

  const sanitizedHtmlPreview = useMemo(() => {
    if (viewMode !== 'preview' || !isHtml) return null
    return sanitizeHtmlToReact(content, { allowRemoteImages: false })
  }, [viewMode, isHtml, content])

  const sanitizedSvgUri = useMemo(() => {
    if (viewMode !== 'preview' || !isSvg) return null
    return sanitizeSvgToDataUri(content)
  }, [viewMode, isSvg, content])

  const jumpToLine = useCallback(
    (lineNo: number) => {
      if (viewMode !== 'raw') setViewMode('raw')
      setActiveLine(lineNo)
      const targetIdx = visibleCodeEntries.findIndex((e) => e.lineNo >= lineNo)
      if (targetIdx >= 0) {
        codeVirtualizer.scrollToIndex(targetIdx, { align: 'center' })
      }
    },
    [viewMode, visibleCodeEntries, codeVirtualizer],
  )

  const handleOutlineSelect = useCallback(
    (item: StructuredOutlineItem) => {
      if (viewMode === 'markdown' && item.headingId) {
        document.getElementById(item.headingId)?.scrollIntoView({ behavior: 'smooth' })
        return
      }
      if (viewMode === 'table' && item.colIndex !== undefined) {
        const th = csvScrollRef.current?.querySelector<HTMLElement>(
          `[data-csv-col="${item.colIndex}"]`,
        )
        th?.scrollIntoView({ behavior: 'smooth', inline: 'center', block: 'nearest' })
        return
      }
      if (item.line !== undefined) {
        jumpToLine(item.line)
      }
    },
    [viewMode, jumpToLine],
  )

  const jumpCodeMatch = useCallback(
    (nextIdx: number) => {
      if (codeMatchLineNumbers.length === 0) return
      const wrapped =
        ((nextIdx % codeMatchLineNumbers.length) + codeMatchLineNumbers.length) %
        codeMatchLineNumbers.length
      setCodeMatchIdx(wrapped)
      const lineNo = codeMatchLineNumbers[wrapped]
      if (lineNo !== undefined) jumpToLine(lineNo)
    },
    [codeMatchLineNumbers, jumpToLine],
  )

  const handleCopyAll = () => {
    if (preventCopyDownload) return
    copyTextToClipboard(content)
    setCopied(true)
    toast.success(t('common.copied'))
    window.setTimeout(() => setCopied(false), 1600)
  }

  return (
    <div
      className={cn(
        'flex flex-col overflow-hidden rounded-xl border border-border/70 bg-background',
        preventCopyDownload && 'select-none',
        className,
      )}
      data-testid="structured-text-viewer"
    >
      {/* Top Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
        <div className="flex flex-wrap items-center gap-1.5">
          {/* View mode pills */}
          <div className="inline-flex rounded-md border bg-background p-0.5">
            {isMarkdown && (
              <button
                type="button"
                onClick={() => setViewMode('markdown')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'markdown'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="text-mode-markdown"
              >
                <BookOpen className="size-3" />
                <span>{t('previewExt.markdownReadingView')}</span>
              </button>
            )}
            {isCsv && (
              <button
                type="button"
                onClick={() => setViewMode('table')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'table'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="text-mode-table"
              >
                <Table2 className="size-3" />
                <span>{t('viewer.tableView')}</span>
              </button>
            )}
            {parsedTree.ok && (
              <button
                type="button"
                onClick={() => setViewMode('tree')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'tree'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="text-mode-tree"
              >
                <GitBranch className="size-3" />
                <span>
                  {parsedTree.kind === 'yaml'
                    ? t('previewExt.yamlTreeView')
                    : t('previewExt.jsonTreeView')}
                </span>
              </button>
            )}
            {(isHtml || isSvg) && (
              <button
                type="button"
                onClick={() => setViewMode('preview')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'preview'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
                data-testid="text-mode-preview"
              >
                <Eye className="size-3" />
                <span>{t('viewer.sandboxPreview')}</span>
              </button>
            )}
            {isPlainProse && (
              <button
                type="button"
                onClick={() => setViewMode('prose')}
                className={cn(
                  'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                  viewMode === 'prose'
                    ? 'bg-secondary text-foreground'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                <BookOpen className="size-3" />
                <span>{t('viewer.readingView')}</span>
              </button>
            )}
            <button
              type="button"
              onClick={() => setViewMode('raw')}
              className={cn(
                'inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium transition-colors',
                viewMode === 'raw'
                  ? 'bg-secondary text-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
              data-testid="text-mode-raw"
            >
              <Code2 className="size-3" />
              <span>{t('viewer.rawView')}</span>
            </button>
          </div>

          <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
            {t('viewer.linesCount', { count: rawLines.length })}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {/* In-file code search */}
          {viewMode === 'raw' && (
            <div className="flex items-center gap-1">
              <div className="relative w-44">
                <Search className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                <Input
                  value={codeQuery}
                  onChange={(e) => {
                    setCodeQuery(e.target.value)
                    setCodeMatchIdx(0)
                  }}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      jumpCodeMatch(e.shiftKey ? codeMatchIdx - 1 : codeMatchIdx + 1)
                    }
                  }}
                  placeholder={t('viewer.findInFilePlaceholder')}
                  className="h-7 pl-7 pr-6 text-xs"
                  data-testid="code-find-input"
                />
                {codeQuery && (
                  <button
                    type="button"
                    onClick={() => setCodeQuery('')}
                    className="absolute right-1.5 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                    aria-label={t('common.clear')}
                  >
                    <X className="size-3" />
                  </button>
                )}
              </div>
              {codeQuery.trim() && (
                <>
                  <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                    {codeMatchLineNumbers.length > 0
                      ? `${codeMatchIdx + 1}/${codeMatchLineNumbers.length}`
                      : '0/0'}
                  </span>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    className="size-6"
                    disabled={codeMatchLineNumbers.length === 0}
                    onClick={() => jumpCodeMatch(codeMatchIdx - 1)}
                    aria-label={t('viewer.prevMatch')}
                  >
                    <ChevronUp className="size-3.5" />
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    className="size-6"
                    disabled={codeMatchLineNumbers.length === 0}
                    onClick={() => jumpCodeMatch(codeMatchIdx + 1)}
                    aria-label={t('viewer.nextMatch')}
                  >
                    <ChevronDown className="size-3.5" />
                  </Button>
                </>
              )}
            </div>
          )}

          {viewMode === 'raw' && isLog && (
            <div className="inline-flex rounded-md border bg-background p-0.5 text-[11px]">
              {(['all', 'error', 'warn', 'info'] as const).map((lvl) => (
                <button
                  key={lvl}
                  type="button"
                  onClick={() => setLogFilter(lvl)}
                  className={cn(
                    'rounded px-1.5 py-0.5 uppercase',
                    logFilter === lvl
                      ? 'bg-secondary font-medium text-foreground'
                      : 'text-muted-foreground',
                  )}
                >
                  {lvl}
                </button>
              ))}
            </div>
          )}

          {viewMode === 'raw' && (
            <Button
              size="icon-sm"
              variant={wordWrap ? 'secondary' : 'ghost'}
              className="size-7"
              onClick={() => setWordWrap((v) => !v)}
              title={t('viewer.toggleWordWrap')}
              aria-label={t('viewer.toggleWordWrap')}
            >
              <WrapText className="size-3.5" />
            </Button>
          )}

          {!preventCopyDownload && (
            <Button
              size="sm"
              variant="ghost"
              className="h-7 gap-1 px-2 text-xs"
              onClick={handleCopyAll}
              data-testid="structured-text-copy"
            >
              {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
              <span>{copied ? t('common.copied') : t('common.copy')}</span>
            </Button>
          )}

          {outlineItems.length > 0 && (
            <Button
              size="sm"
              variant={outlineOpen ? 'secondary' : 'outline'}
              className="h-7 gap-1 px-2 text-xs"
              onClick={() => setOutlineOpen((v) => !v)}
              data-testid="structured-outline-toggle"
            >
              <ListTree className="size-3.5" />
              <span className="hidden sm:inline">{t('viewer.structureOutline')}</span>
            </Button>
          )}
        </div>
      </div>

      {/* Main Content + Right Jumpable Outline */}
      <div className="flex min-h-[420px] flex-1 overflow-hidden">
        <div className="min-w-0 flex-1 overflow-auto">
          {viewMode === 'markdown' && isMarkdown ? (
            <div className="max-h-[75vh] overflow-y-auto">
              <MarkdownReadOnlyView content={content} />
            </div>
          ) : viewMode === 'tree' && parsedTree.ok ? (
            <StructuredDataTree data={parsedTree.data} disableCopy={preventCopyDownload} />
          ) : viewMode === 'preview' && (isHtml || isSvg) ? (
            <div className="flex flex-col" data-testid="safe-markup-preview">
              <div className="flex items-center gap-2 border-b bg-emerald-500/8 px-3 py-1.5 text-xs text-emerald-800 dark:text-emerald-300">
                <ShieldCheck className="size-3.5 shrink-0" />
                <span>{t('viewer.sandboxedPreviewNotice')}</span>
              </div>
              {isSvg ? (
                sanitizedSvgUri ? (
                  <div className="flex min-h-[380px] items-center justify-center bg-muted/20 p-6">
                    <img
                      src={sanitizedSvgUri}
                      alt={name}
                      draggable={false}
                      className="max-h-[64vh] max-w-full object-contain"
                    />
                  </div>
                ) : (
                  <div className="flex items-center justify-center gap-2 py-16 text-xs text-muted-foreground">
                    <AlertTriangle className="size-4" />
                    <span>{t('viewer.previewLoadFailed')}</span>
                  </div>
                )
              ) : (
                <div className="max-h-[70vh] overflow-auto p-5 text-sm leading-relaxed">
                  {sanitizedHtmlPreview?.nodes}
                </div>
              )}
            </div>
          ) : viewMode === 'table' && csvData ? (
            <div className="flex flex-col" data-testid="csv-table-view">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/20 px-3 py-2 text-xs">
                <div className="relative w-56">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={csvQuery}
                    onChange={(e) => setCsvQuery(e.target.value)}
                    placeholder={t('viewer.csvFilterPlaceholder')}
                    className="h-7 pl-8 pr-7 text-xs"
                    data-testid="csv-filter-input"
                  />
                  {csvQuery && (
                    <button
                      type="button"
                      onClick={() => setCsvQuery('')}
                      className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                      aria-label={t('common.clear')}
                    >
                      <X className="size-3.5" />
                    </button>
                  )}
                </div>
                <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                  {t('viewer.csvRows', { rows: filteredCsvRows.length, cols: csvData.colCount })}
                </span>
              </div>

              {csvData.truncated && (
                <div className="border-b bg-amber-500/10 px-3 py-1.5 text-xs text-amber-800 dark:text-amber-300">
                  {t('viewer.csvTruncatedNotice', {
                    shown: csvMaxRows,
                    total: csvData.totalRows,
                  })}
                </div>
              )}

              <div ref={csvScrollRef} className="max-h-[64vh] overflow-auto">
                <div className="min-w-max">
                  {/* Sticky CSV Header */}
                  <div className="sticky top-0 z-10 flex border-b bg-muted/95 text-xs font-semibold backdrop-blur-xs">
                    <div className="w-12 shrink-0 border-r px-2 py-2 text-right font-mono text-[11px] text-muted-foreground">
                      #
                    </div>
                    {csvData.header.map((h, idx) => (
                      <button
                        key={idx}
                        type="button"
                        data-csv-col={idx}
                        onClick={() => {
                          if (sortCol === idx) {
                            setSortDir((d) => (d === 'asc' ? 'desc' : 'asc'))
                          } else {
                            setSortCol(idx)
                            setSortDir('asc')
                          }
                        }}
                        className="flex w-44 shrink-0 items-center justify-between gap-1 border-r px-2.5 py-2 text-left hover:bg-muted"
                      >
                        <span className="truncate">{h || `Col ${idx + 1}`}</span>
                        {sortCol === idx ? (
                          sortDir === 'asc' ? (
                            <ArrowUp className="size-3 shrink-0 text-primary" />
                          ) : (
                            <ArrowDown className="size-3 shrink-0 text-primary" />
                          )
                        ) : (
                          <ArrowUpDown className="size-3 shrink-0 opacity-40" />
                        )}
                      </button>
                    ))}
                  </div>

                  {/* Virtualized CSV Rows */}
                  <div
                    style={{
                      height: `${csvVirtualizer.getTotalSize()}px`,
                      position: 'relative',
                    }}
                  >
                    {csvVirtualizer.getVirtualItems().map((vRow) => {
                      const entry = filteredCsvRows[vRow.index]
                      if (!entry) return null
                      return (
                        <div
                          key={entry.rowNo}
                          style={{
                            position: 'absolute',
                            top: 0,
                            left: 0,
                            height: `${vRow.size}px`,
                            transform: `translateY(${vRow.start}px)`,
                          }}
                          className="flex w-full border-b text-xs hover:bg-muted/30"
                        >
                          <div className="flex w-12 shrink-0 items-center justify-end border-r bg-muted/30 px-2 font-mono text-[11px] tabular-nums text-muted-foreground">
                            {entry.rowNo}
                          </div>
                          {csvData.header.map((_, cIdx) => (
                            <div
                              key={cIdx}
                              className="flex w-44 shrink-0 items-center truncate border-r px-2.5"
                              title={entry.cells[cIdx] ?? ''}
                            >
                              <span className="truncate">{entry.cells[cIdx] ?? ''}</span>
                            </div>
                          ))}
                        </div>
                      )
                    })}
                  </div>
                </div>
              </div>
            </div>
          ) : viewMode === 'prose' ? (
            <div className="max-h-[72vh] overflow-y-auto px-6 py-5">
              <pre className="mx-auto max-w-3xl whitespace-pre-wrap break-words font-sans text-sm leading-7 text-foreground">
                {content}
              </pre>
            </div>
          ) : (
            /* Virtualized Syntax-Highlighted Source View */
            <div
              ref={codeScrollRef}
              className="h-[68vh] min-h-[420px] overflow-auto bg-card/40 font-mono text-xs"
              data-testid="code-virtual-viewport"
            >
              <div
                style={{
                  height: `${codeVirtualizer.getTotalSize()}px`,
                  position: 'relative',
                }}
              >
                {codeVirtualizer.getVirtualItems().map((vRow) => {
                  const entry = visibleCodeEntries[vRow.index]
                  if (!entry) return null
                  const isActive = activeLine === entry.lineNo
                  const diffKind = isDiff ? classifyDiffLine(entry.raw) : null
                  const logLvl = isLog ? classifyLogLevel(entry.raw) : null
                  return (
                    <div
                      key={entry.lineNo}
                      style={{
                        position: 'absolute',
                        top: 0,
                        left: 0,
                        minHeight: `${vRow.size}px`,
                        transform: `translateY(${vRow.start}px)`,
                      }}
                      className={cn(
                        'flex w-full leading-6',
                        isActive && 'bg-amber-400/20',
                        diffKind === 'add' && 'bg-emerald-500/12 text-emerald-900 dark:text-emerald-200',
                        diffKind === 'del' && 'bg-rose-500/12 text-rose-900 dark:text-rose-200',
                        diffKind === 'hunk' && 'bg-sky-500/12 text-sky-700 dark:text-sky-300',
                        logLvl === 'error' && 'bg-rose-500/10',
                        logLvl === 'warn' && 'bg-amber-500/10',
                      )}
                    >
                      <span className="w-12 shrink-0 select-none border-r bg-muted/25 pr-2.5 text-right text-[11px] tabular-nums text-muted-foreground">
                        {entry.lineNo}
                      </span>
                      <span
                        className={cn(
                          'flex-1 px-3',
                          wordWrap ? 'whitespace-pre-wrap break-all' : 'whitespace-pre',
                        )}
                      >
                        {entry.nodes.length > 0 ? entry.nodes : ' '}
                      </span>
                    </div>
                  )
                })}
              </div>
            </div>
          )}
        </div>

        {/* Right-Side Jumpable Symbol / Heading Outline */}
        {outlineOpen && outlineItems.length > 0 && (
          <aside
            className="hidden w-56 shrink-0 overflow-y-auto border-l bg-muted/15 p-2.5 lg:block"
            data-testid="structured-outline-sidebar"
          >
            <p className="mb-2 px-1.5 text-[11px] font-semibold uppercase tracking-wide text-muted-foreground">
              {t('viewer.structureOutline')}
            </p>
            <div className="space-y-0.5">
              {outlineItems.map((item, idx) => (
                <button
                  key={`${item.label}-${item.line ?? item.colIndex ?? idx}`}
                  type="button"
                  onClick={() => handleOutlineSelect(item)}
                  style={{ paddingLeft: `${(item.level - 1) * 10 + 6}px` }}
                  className="flex w-full items-center justify-between gap-1.5 rounded px-1.5 py-1 text-left text-xs text-foreground/85 transition-colors hover:bg-muted hover:text-primary"
                >
                  <span className="truncate">{item.label}</span>
                  {item.badge && (
                    <span className="shrink-0 rounded bg-muted px-1 py-0.2 font-mono text-[9px] uppercase text-muted-foreground">
                      {item.badge}
                    </span>
                  )}
                </button>
              ))}
            </div>
          </aside>
        )}
      </div>
    </div>
  )
}
