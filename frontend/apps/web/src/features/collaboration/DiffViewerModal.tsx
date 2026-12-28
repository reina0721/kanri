'use client'

import './i18n'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { diffLines } from 'diff'
import { Columns2, GitCompare, Rows3 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { DiffLine } from './types'

interface PairedRow {
  left?: DiffLine
  right?: DiffLine
}

function pairLinesForSideBySide(lines: DiffLine[]): PairedRow[] {
  const rows: PairedRow[] = []
  let i = 0
  while (i < lines.length) {
    const cur = lines[i]!
    if (cur.op === 'equal' || cur.op === '=') {
      rows.push({ left: cur, right: cur })
      i += 1
      continue
    }
    const deletes: DiffLine[] = []
    const inserts: DiffLine[] = []
    while (i < lines.length && (lines[i]!.op === 'delete' || lines[i]!.op === '-')) {
      deletes.push(lines[i]!)
      i += 1
    }
    while (i < lines.length && (lines[i]!.op === 'insert' || lines[i]!.op === '+')) {
      inserts.push(lines[i]!)
      i += 1
    }
    const maxLen = Math.max(deletes.length, inserts.length)
    for (let k = 0; k < maxLen; k += 1) {
      rows.push({ left: deletes[k], right: inserts[k] })
    }
  }
  return rows
}

export function computeDiffLinesFromText(oldText: string, newText: string): DiffLine[] {
  const parts = diffLines(oldText, newText)
  const lines: DiffLine[] = []
  let oldLine = 1
  let newLine = 1
  for (const part of parts) {
    const rawLines = part.value.replace(/\r\n/g, '\n').split('\n')
    if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
      rawLines.pop()
    }
    for (const text of rawLines) {
      if (part.added) {
        lines.push({ op: 'insert', text, newLine: newLine++ })
      } else if (part.removed) {
        lines.push({ op: 'delete', text, oldLine: oldLine++ })
      } else {
        lines.push({ op: 'equal', text, oldLine: oldLine++, newLine: newLine++ })
      }
    }
  }
  return lines
}

export interface DiffContentProps {
  lines: DiffLine[]
  title?: string
  maxHeightClassName?: string
  defaultLayout?: 'side-by-side' | 'unified'
}

export function DiffContent({
  lines,
  title,
  maxHeightClassName = 'max-h-[60vh]',
  defaultLayout = 'side-by-side',
}: DiffContentProps) {
  const { t } = useTranslation('kanri')
  const [layout, setLayout] = useState<'side-by-side' | 'unified'>(defaultLayout)

  const paired = useMemo(() => pairLinesForSideBySide(lines), [lines])
  const stats = useMemo(() => {
    let added = 0
    let removed = 0
    for (const l of lines) {
      if (l.op === 'insert' || l.op === '+') added += 1
      else if (l.op === 'delete' || l.op === '-') removed += 1
    }
    return { added, removed, hasChanges: added > 0 || removed > 0 }
  }, [lines])

  return (
    <div className="space-y-2.5" data-testid="version-diff-viewer">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="flex flex-wrap items-center gap-2 font-semibold">
          {title && <span>{title}</span>}
          <span className="tabular-nums rounded bg-emerald-500/15 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
            +{stats.added}
          </span>
          <span className="tabular-nums rounded bg-red-500/15 px-1.5 py-0.5 text-[11px] font-medium text-red-700 dark:text-red-300">
            -{stats.removed}
          </span>
        </div>

        <div className="flex rounded-md border bg-background p-0.5">
          <Button
            type="button"
            size="sm"
            variant={layout === 'side-by-side' ? 'secondary' : 'ghost'}
            className="h-6 gap-1 px-2 text-[11px]"
            onClick={() => setLayout('side-by-side')}
            data-testid="diff-mode-side-by-side"
          >
            <Columns2 className="size-3" />
            <span>{t('history.sideBySide')}</span>
          </Button>
          <Button
            type="button"
            size="sm"
            variant={layout === 'unified' ? 'secondary' : 'ghost'}
            className="h-6 gap-1 px-2 text-[11px]"
            onClick={() => setLayout('unified')}
            data-testid="diff-mode-unified"
          >
            <Rows3 className="size-3" />
            <span>{t('history.unified')}</span>
          </Button>
        </div>
      </div>

      {!stats.hasChanges ? (
        <p className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
          {t('history.noDiff')}
        </p>
      ) : layout === 'side-by-side' ? (
        <div
          className={`${maxHeightClassName} overflow-auto rounded-lg border bg-background font-mono text-xs`}
        >
          {paired.map((row, idx) => {
            const isDel = Boolean(row.left && (row.left.op === 'delete' || row.left.op === '-'))
            const isIns = Boolean(row.right && (row.right.op === 'insert' || row.right.op === '+'))
            return (
              <div key={idx} className="grid grid-cols-2 divide-x border-b border-border/30 last:border-b-0">
                <div
                  className={`flex min-h-[1.35rem] min-w-0 gap-2 px-2 py-0.5 ${
                    isDel
                      ? 'bg-red-500/15 text-red-900 dark:text-red-200'
                      : !row.left
                        ? 'bg-muted/30'
                        : 'text-muted-foreground'
                  }`}
                >
                  <span className="tabular-nums w-7 shrink-0 select-none text-right opacity-50">
                    {row.left?.oldLine ?? ''}
                  </span>
                  <span className="w-3 shrink-0 select-none font-bold">{isDel ? '-' : ' '}</span>
                  <span className="min-w-0 whitespace-pre-wrap break-all">
                    {row.left?.text ?? ''}
                  </span>
                </div>
                <div
                  className={`flex min-h-[1.35rem] min-w-0 gap-2 px-2 py-0.5 ${
                    isIns
                      ? 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200'
                      : !row.right
                        ? 'bg-muted/30'
                        : 'text-muted-foreground'
                  }`}
                >
                  <span className="tabular-nums w-7 shrink-0 select-none text-right opacity-50">
                    {row.right?.newLine ?? ''}
                  </span>
                  <span className="w-3 shrink-0 select-none font-bold">{isIns ? '+' : ' '}</span>
                  <span className="min-w-0 whitespace-pre-wrap break-all">
                    {row.right?.text ?? ''}
                  </span>
                </div>
              </div>
            )
          })}
        </div>
      ) : (
        <div
          className={`${maxHeightClassName} overflow-auto rounded-lg border bg-background font-mono text-xs`}
        >
          {lines.map((line, idx) => {
            const isIns = line.op === 'insert' || line.op === '+'
            const isDel = line.op === 'delete' || line.op === '-'
            return (
              <div
                key={idx}
                className={`flex gap-2 border-b border-border/20 px-3 py-0.5 last:border-b-0 ${
                  isIns
                    ? 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200'
                    : isDel
                      ? 'bg-red-500/15 text-red-900 dark:text-red-200'
                      : 'text-muted-foreground'
                }`}
              >
                <span className="tabular-nums w-7 shrink-0 select-none text-right opacity-50">
                  {line.oldLine ?? ''}
                </span>
                <span className="tabular-nums w-7 shrink-0 select-none text-right opacity-50">
                  {line.newLine ?? ''}
                </span>
                <span className="w-3 shrink-0 select-none font-bold">
                  {isIns ? '+' : isDel ? '-' : ' '}
                </span>
                <span className="whitespace-pre-wrap break-all">{line.text}</span>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}

export interface DiffViewerModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title?: string
  fromVersion?: number
  toVersion?: number
  lines: DiffLine[]
}

export function DiffViewerModal({
  open,
  onOpenChange,
  title,
  fromVersion,
  toVersion,
  lines,
}: DiffViewerModalProps) {
  const { t } = useTranslation('kanri')
  const resolvedTitle =
    title ||
    (fromVersion !== undefined && toVersion !== undefined
      ? t('history.diffTitle', { from: fromVersion, to: toVersion })
      : t('history.title'))

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[88vh] overflow-y-auto sm:max-w-4xl" data-testid="diff-viewer-modal">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GitCompare className="size-4 text-primary" />
            <span>{resolvedTitle}</span>
          </DialogTitle>
        </DialogHeader>
        <DiffContent lines={lines} maxHeightClassName="max-h-[66vh]" />
      </DialogContent>
    </Dialog>
  )
}
