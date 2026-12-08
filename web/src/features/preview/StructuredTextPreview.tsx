import { Button } from '@/components/ui/button'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { syntaxHighlightLanguages } from '@/features/preview/syntaxHighlightLanguages'
import { getCodeLanguage, isCsvFile } from '@/lib/capabilities'
import type { Element, Root, RootContent } from 'hast'
import { createLowlight } from 'lowlight'
import { Check, Code2, Copy, Table2 } from 'lucide-react'
import Papa from 'papaparse'
import { type ReactNode, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface StructuredTextPreviewProps {
  name: string
  mimeType?: string
  content: string
}

const MAX_CSV_PREVIEW_ROWS = 500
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

export function StructuredTextPreview({
  name,
  mimeType,
  content,
}: StructuredTextPreviewProps) {
  const { t } = useTranslation('kanri')
  const { disableDownload } = useWatermarkProtection()
  const isCsv = isCsvFile(name, mimeType)
  const [viewMode, setViewMode] = useState<'table' | 'raw'>(isCsv ? 'table' : 'raw')
  const [copied, setCopied] = useState(false)

  const language = useMemo(() => getCodeLanguage(name, mimeType), [name, mimeType])

  const csvData = useMemo(() => {
    if (!isCsv) return null
    const parsed = Papa.parse<string[]>(content, {
      skipEmptyLines: true,
    })
    const rows = parsed.data ?? []
    const header = rows[0] ?? []
    const body = rows.slice(1, MAX_CSV_PREVIEW_ROWS + 1)
    return {
      header,
      body,
      totalRows: Math.max(0, rows.length - 1),
      colCount: header.length,
    }
  }, [isCsv, content])

  const highlightedLines = useMemo<ReactNode[][]>(() => {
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
  }, [content, language])

  const handleCopy = async () => {
    if (disableDownload) return
    try {
      await navigator.clipboard.writeText(content)
      setCopied(true)
      toast.success(t('common.copied'))
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      toast.error(t('common.unknownError'))
    }
  }

  return (
    <div
      className="overflow-hidden rounded-xl border border-border/70 bg-card"
      data-testid="structured-text-preview"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b bg-muted/30 px-3 py-2 text-xs">
        <div className="flex items-center gap-2 text-muted-foreground">
          <span className="rounded bg-background px-2 py-0.5 font-mono uppercase text-[11px] border">
            {isCsv ? (name.toLowerCase().endsWith('.tsv') ? 'TSV' : 'CSV') : language}
          </span>
          {isCsv && csvData && (
            <span>
              {t('viewer.csvRows', { rows: csvData.totalRows, cols: csvData.colCount })}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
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

      {isCsv && viewMode === 'table' && csvData && csvData.header.length > 0 ? (
        <div className="max-h-[70vh] overflow-auto custom-scrollbar">
          <table className="w-full border-collapse text-xs">
            <thead className="sticky top-0 z-10 bg-muted/90 backdrop-blur-xs">
              <tr>
                <th className="border-b border-r px-2.5 py-2 text-right font-mono text-muted-foreground w-10">
                  #
                </th>
                {csvData.header.map((cell, idx) => (
                  <th
                    key={idx}
                    className="border-b border-r px-3 py-2 text-left font-semibold whitespace-nowrap"
                  >
                    {cell}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-border/50">
              {csvData.body.map((row, rowIdx) => (
                <tr key={rowIdx} className="hover:bg-accent/30">
                  <td className="border-r px-2.5 py-1.5 text-right font-mono text-muted-foreground">
                    {rowIdx + 1}
                  </td>
                  {csvData.header.map((_, colIdx) => (
                    <td
                      key={colIdx}
                      className="border-r px-3 py-1.5 whitespace-pre-wrap break-words max-w-xs"
                    >
                      {row[colIdx] ?? ''}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="max-h-[72vh] overflow-auto p-3 font-mono text-xs leading-6 custom-scrollbar">
          <table className="w-full border-collapse">
            <tbody>
              {highlightedLines.map((lineNodes, idx) => (
                <tr key={idx} className="hover:bg-muted/30">
                  <td className="w-10 select-none pr-3 text-right text-muted-foreground/60 align-top">
                    {idx + 1}
                  </td>
                  <td className="whitespace-pre-wrap break-all hljs !bg-transparent !p-0">
                    {lineNodes.length > 0 ? lineNodes : '\u00A0'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
