import { Button } from '@kanri/design-system/office'
import type { DiffLine } from '@kanri/contracts-sdk'
import { cn } from '@/lib/utils'
import { AlertTriangle, Eye, EyeOff, FileCode2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  resolveStructuredConfigFormat,
  type VisualEditorFamily,
} from '../editor/editorCapabilities'
import {
  computeConfigVisualDiff,
  computeIgnoreVisualDiff,
  computeMarkdownVisualDiff,
  computeTabularVisualDiff,
  reconstructVersionsFromDiffLines,
} from './visualDiffModel'

interface VisualDiffViewProps {
  lines: DiffLine[]
  family: Exclude<VisualEditorFamily, 'none'>
  filename: string
  mimeType?: string
  onSwitchToRaw: () => void
}

function stripHeadingPrefix(block: string): { level: number; text: string } {
  const m = /^(#{1,6})\s+(.*)$/.exec(block.trim())
  if (!m) return { level: 0, text: block }
  return { level: m[1]!.length, text: m[2]! }
}

export function VisualDiffView({
  lines,
  family,
  filename,
  mimeType,
  onSwitchToRaw,
}: VisualDiffViewProps) {
  const { t } = useTranslation('kanri')
  const { oldText, newText } = useMemo(() => reconstructVersionsFromDiffLines(lines), [lines])
  const [onlyChanges, setOnlyChanges] = useState(family === 'tabular')
  const [revealSecrets, setRevealSecrets] = useState(false)

  const mdDiff = useMemo(
    () => (family === 'markdown' ? computeMarkdownVisualDiff(oldText, newText) : null),
    [family, oldText, newText],
  )

  const tabularDiff = useMemo(
    () =>
      family === 'tabular'
        ? computeTabularVisualDiff(oldText, newText, filename, mimeType)
        : null,
    [family, oldText, newText, filename, mimeType],
  )

  const configFormat = useMemo(
    () => (family === 'structured_config' ? resolveStructuredConfigFormat(filename, mimeType) : null),
    [family, filename, mimeType],
  )

  const configDiff = useMemo(
    () =>
      family === 'structured_config' && configFormat
        ? computeConfigVisualDiff(oldText, newText, configFormat)
        : null,
    [family, configFormat, oldText, newText],
  )

  const ignoreDiff = useMemo(
    () => (family === 'ignore_rules' ? computeIgnoreVisualDiff(oldText, newText) : null),
    [family, oldText, newText],
  )

  const stats =
    mdDiff?.stats ??
    tabularDiff?.stats ??
    configDiff?.stats ??
    ignoreDiff?.stats ?? { added: 0, removed: 0, modified: 0 }

  return (
    <div className="space-y-2.5" data-testid="visual-diff-view">
      {/* Compact stats & filter bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 text-[11px]">
        <div className="flex flex-wrap items-center gap-2 tabular-nums">
          {stats.added > 0 && (
            <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 font-medium text-emerald-700 dark:text-emerald-300">
              +{stats.added} {t('history.diffStatAdded')}
            </span>
          )}
          {stats.removed > 0 && (
            <span className="rounded-full bg-red-500/15 px-2 py-0.5 font-medium text-red-700 dark:text-red-300">
              -{stats.removed} {t('history.diffStatRemoved')}
            </span>
          )}
          {stats.modified > 0 && (
            <span className="rounded-full bg-amber-500/15 px-2 py-0.5 font-medium text-amber-800 dark:text-amber-300">
              ~{stats.modified} {t('history.diffStatModified')}
            </span>
          )}
        </div>

        <div className="flex items-center gap-1.5">
          {family === 'structured_config' &&
            configDiff?.items.some((i) => i.isSecret) && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="h-6 gap-1 px-2 text-[11px]"
                onClick={() => setRevealSecrets((v) => !v)}
              >
                {revealSecrets ? <EyeOff className="size-3" /> : <Eye className="size-3" />}
                <span>
                  {revealSecrets ? t('history.hideSecrets') : t('history.showSecrets')}
                </span>
              </Button>
            )}
          <Button
            type="button"
            size="sm"
            variant={onlyChanges ? 'secondary' : 'ghost'}
            className="h-6 px-2 text-[11px]"
            onClick={() => setOnlyChanges((v) => !v)}
            data-testid="visual-diff-only-changes-toggle"
          >
            {onlyChanges ? t('history.showAllBlocks') : t('history.onlyChanges')}
          </Button>
        </div>
      </div>

      {/* 1. Markdown Readable Block + Frontmatter Diff */}
      {family === 'markdown' && mdDiff && (
        <div className="max-h-96 space-y-2.5 overflow-auto rounded-lg border bg-background p-4 text-sm custom-scrollbar">
          {mdDiff.frontmatterDeltas.length > 0 && (
            <div className="rounded-lg border border-border/70 bg-muted/25 p-3 text-xs space-y-1.5">
              <p className="font-semibold text-foreground">{t('history.frontmatterChanges')}</p>
              {mdDiff.frontmatterDeltas.map((d) => (
                <div key={d.key} className="flex flex-wrap items-center gap-2">
                  <span className="font-mono font-medium text-muted-foreground">{d.key}:</span>
                  {d.oldValue !== undefined && (
                    <del className="rounded bg-red-500/15 px-1.5 py-0.5 text-red-900 dark:text-red-200">
                      {d.oldValue}
                    </del>
                  )}
                  {d.oldValue !== undefined && d.newValue !== undefined && (
                    <span className="text-muted-foreground">→</span>
                  )}
                  {d.newValue !== undefined && (
                    <ins className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-900 no-underline dark:text-emerald-200">
                      {d.newValue}
                    </ins>
                  )}
                </div>
              ))}
            </div>
          )}

          {mdDiff.blocks
            .filter((b) => !onlyChanges || b.status !== 'equal')
            .map((blk, idx) => {
              const rawDisplay = blk.newBlock ?? blk.oldBlock ?? ''
              const heading = blk.kind === 'heading' ? stripHeadingPrefix(rawDisplay) : null
              const headingClass =
                heading?.level === 1
                  ? 'text-lg font-bold'
                  : heading?.level === 2
                    ? 'text-base font-semibold'
                    : heading?.level
                      ? 'text-sm font-semibold'
                      : ''

              if (blk.status === 'equal') {
                return (
                  <div
                    key={idx}
                    className={cn(
                      'whitespace-pre-wrap text-muted-foreground/85',
                      blk.kind === 'code' && 'rounded-md bg-muted/40 p-2.5 font-mono text-xs',
                      headingClass,
                    )}
                  >
                    {heading ? heading.text : rawDisplay}
                  </div>
                )
              }

              if (blk.status === 'added') {
                return (
                  <div
                    key={idx}
                    className={cn(
                      'rounded-md border-l-2 border-emerald-500 bg-emerald-500/10 px-3 py-2 text-emerald-950 dark:text-emerald-100 whitespace-pre-wrap',
                      blk.kind === 'code' && 'font-mono text-xs',
                      headingClass,
                    )}
                  >
                    {heading ? heading.text : rawDisplay}
                  </div>
                )
              }

              if (blk.status === 'removed') {
                return (
                  <div
                    key={idx}
                    className={cn(
                      'rounded-md border-l-2 border-red-500 bg-red-500/10 px-3 py-2 text-red-950 line-through decoration-red-500/60 dark:text-red-100 whitespace-pre-wrap',
                      blk.kind === 'code' && 'font-mono text-xs',
                      headingClass,
                    )}
                  >
                    {heading ? heading.text : rawDisplay}
                  </div>
                )
              }

              const spans = blk.inlineSpans ?? []
              const equalLen = spans
                .filter((s) => s.op === 'equal')
                .reduce((acc, s) => acc + s.text.trim().length, 0)
              const totalLen = Math.max(1, (blk.oldBlock?.length ?? 0) + (blk.newBlock?.length ?? 0)) / 2
              const heavilyRewritten = equalLen / totalLen < 0.55

              if (heavilyRewritten && blk.oldBlock !== undefined && blk.newBlock !== undefined) {
                return (
                  <div
                    key={idx}
                    className={cn(
                      'space-y-1 rounded-md border-l-2 border-amber-500 bg-amber-500/8 px-3 py-2 whitespace-pre-wrap',
                      blk.kind === 'code' && 'font-mono text-xs',
                      headingClass,
                    )}
                  >
                    <div className="rounded bg-red-500/15 px-1.5 py-0.5 text-red-900 line-through decoration-red-500/60 dark:text-red-200">
                      {blk.oldBlock}
                    </div>
                    <div className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-900 dark:text-emerald-200">
                      {blk.newBlock}
                    </div>
                  </div>
                )
              }

              return (
                <div
                  key={idx}
                  className={cn(
                    'rounded-md border-l-2 border-amber-500 bg-amber-500/8 px-3 py-2 whitespace-pre-wrap text-foreground',
                    blk.kind === 'code' && 'font-mono text-xs',
                    headingClass,
                  )}
                >
                  {spans.map((span, sIdx) =>
                    span.op === 'delete' ? (
                      <del
                        key={sIdx}
                        className="rounded bg-red-500/20 px-0.5 text-red-900 dark:text-red-200"
                      >
                        {span.text}
                      </del>
                    ) : span.op === 'insert' ? (
                      <ins
                        key={sIdx}
                        className="rounded bg-emerald-500/20 px-0.5 text-emerald-900 no-underline dark:text-emerald-200"
                      >
                        {span.text}
                      </ins>
                    ) : (
                      <span key={sIdx}>{span.text}</span>
                    ),
                  )}
                </div>
              )
            })}
        </div>
      )}

      {/* 2. CSV / TSV Cell-Level Visual Spreadsheet Diff */}
      {family === 'tabular' && tabularDiff && (
        <div className="max-h-96 overflow-auto rounded-lg border bg-background text-xs custom-scrollbar">
          {tabularDiff.headersChanged && (
            <div className="border-b bg-amber-500/10 px-3 py-1.5 text-[11px] text-amber-900 dark:text-amber-200">
              {t('history.tableHeadersChanged')}
            </div>
          )}
          <table className="w-full border-collapse">
            <thead className="sticky top-0 bg-muted/90 backdrop-blur-sm">
              <tr className="border-b">
                <th className="w-10 border-r px-2 py-1.5 text-center font-mono text-[10px] text-muted-foreground">
                  #
                </th>
                {tabularDiff.headers.map((h, i) => (
                  <th key={i} className="border-r px-2.5 py-1.5 text-left font-semibold last:border-r-0">
                    {h || `Col ${i + 1}`}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {tabularDiff.rows
                .filter((r) => !onlyChanges || r.status !== 'equal')
                .map((row, idx) => (
                  <tr
                    key={idx}
                    className={cn(
                      'border-b last:border-b-0',
                      row.status === 'added' && 'bg-emerald-500/10',
                      row.status === 'removed' && 'bg-red-500/10',
                      row.status === 'modified' && 'bg-amber-500/5',
                    )}
                  >
                    <td className="border-r px-2 py-1 text-center font-mono text-[10px] tabular-nums text-muted-foreground">
                      {row.status === 'added'
                        ? `+${row.newRowNum}`
                        : row.status === 'removed'
                          ? `-${row.oldRowNum}`
                          : row.status === 'modified'
                            ? `~${row.newRowNum}`
                            : row.newRowNum}
                    </td>
                    {row.cells.map((cell, cIdx) => (
                      <td key={cIdx} className="border-r px-2.5 py-1 last:border-r-0">
                        {row.status === 'modified' && cell.changed ? (
                          <span className="inline-flex flex-wrap items-center gap-1">
                            <del className="rounded bg-red-500/15 px-1 text-red-900 dark:text-red-200">
                              {cell.oldVal || '∅'}
                            </del>
                            <span className="text-muted-foreground">→</span>
                            <ins className="rounded bg-emerald-500/15 px-1 text-emerald-900 no-underline dark:text-emerald-200">
                              {cell.newVal || '∅'}
                            </ins>
                          </span>
                        ) : row.status === 'removed' ? (
                          <span className="text-red-900 line-through dark:text-red-200">
                            {cell.oldVal}
                          </span>
                        ) : (
                          <span>{cell.newVal ?? cell.oldVal}</span>
                        )}
                      </td>
                    ))}
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      )}

      {/* 3. Structured Config Key-Path Visual Diff */}
      {family === 'structured_config' && configDiff && (
        !configDiff.ok ? (
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2.5 text-xs text-amber-900 dark:text-amber-200">
            <span className="inline-flex items-center gap-2">
              <AlertTriangle className="size-4 shrink-0" />
              <span>{t('history.configVisualDiffFallback')}</span>
            </span>
            <Button size="sm" variant="outline" className="h-7 gap-1 text-xs" onClick={onSwitchToRaw}>
              <FileCode2 className="size-3.5" />
              <span>{t('history.sideBySide')}</span>
            </Button>
          </div>
        ) : (
          <div className="max-h-96 divide-y overflow-auto rounded-lg border bg-background text-xs custom-scrollbar">
            {configDiff.items
              .filter((item) => !onlyChanges || item.status !== 'equal')
              .map((item) => {
                const mask = (val?: string) =>
                  item.isSecret && !revealSecrets && val ? '••••••••' : val
                return (
                  <div
                    key={item.path}
                    className={cn(
                      'flex flex-wrap items-center justify-between gap-2 px-3 py-2',
                      item.status === 'added' && 'bg-emerald-500/10',
                      item.status === 'removed' && 'bg-red-500/10',
                      item.status === 'modified' && 'bg-amber-500/8',
                    )}
                  >
                    <span className="font-mono font-medium text-foreground">{item.path}</span>
                    <div className="flex flex-wrap items-center gap-1.5 font-mono">
                      {item.status === 'modified' ? (
                        <>
                          <del className="rounded bg-red-500/15 px-1.5 py-0.5 text-red-900 dark:text-red-200">
                            {mask(item.oldValue)}
                          </del>
                          <span className="text-muted-foreground">→</span>
                          <ins className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-900 no-underline dark:text-emerald-200">
                            {mask(item.newValue)}
                          </ins>
                        </>
                      ) : item.status === 'added' ? (
                        <ins className="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-900 no-underline dark:text-emerald-200">
                          + {mask(item.newValue)}
                        </ins>
                      ) : item.status === 'removed' ? (
                        <del className="rounded bg-red-500/15 px-1.5 py-0.5 text-red-900 dark:text-red-200">
                          - {mask(item.oldValue)}
                        </del>
                      ) : (
                        <span className="text-muted-foreground">{mask(item.newValue)}</span>
                      )}
                    </div>
                  </div>
                )
              })}
          </div>
        )
      )}

      {/* 4. Ignore Rules Semantic Visual Diff */}
      {family === 'ignore_rules' && ignoreDiff && (
        <div className="max-h-96 divide-y overflow-auto rounded-lg border bg-background text-xs custom-scrollbar">
          {ignoreDiff.items
            .filter((item) => !onlyChanges || item.status !== 'equal')
            .map((item, idx) => (
              <div
                key={`${item.raw}-${idx}`}
                className={cn(
                  'flex flex-wrap items-center justify-between gap-2 px-3 py-2',
                  item.status === 'added' && 'bg-emerald-500/10',
                  item.status === 'removed' && 'bg-red-500/10',
                )}
              >
                <div className="flex items-center gap-2">
                  <span className="font-mono font-bold">
                    {item.status === 'added' ? '+' : item.status === 'removed' ? '-' : ' '}
                  </span>
                  <code className="font-mono text-foreground">{item.raw}</code>
                </div>
                <span className="rounded-full border border-border/60 bg-background/80 px-2 py-0.5 text-[10px] text-muted-foreground">
                  {item.negated
                    ? t('history.ignoreRuleAllow')
                    : t('history.ignoreRuleExclude')}
                </span>
              </div>
            ))}
        </div>
      )}
    </div>
  )
}
