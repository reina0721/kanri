import { Button } from '@kanri/design-system/office'
import { resolveVisualEditorFamily } from '@/features/editor/editorCapabilities'
import type { DiffLine, VersionDiffPayload } from '@kanri/contracts-sdk'
import { Columns2, Eye, Rows3, X } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { VisualDiffView } from './VisualDiffView'

interface DiffViewerProps {
  diff: VersionDiffPayload
  filename?: string
  mimeType?: string
  spaceId?: string
  onClose?: () => void
}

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
    for (let k = 0; k < maxLen; k++) {
      rows.push({ left: deletes[k], right: inserts[k] })
    }
  }
  return rows
}

export function DiffViewer({ diff, filename, mimeType, onClose }: DiffViewerProps) {
  const { t } = useTranslation('kanri')
  const visualFamily = useMemo(
    () => (filename || mimeType ? resolveVisualEditorFamily(filename ?? '', mimeType) : 'none'),
    [filename, mimeType],
  )
  const [layout, setLayout] = useState<'visual' | 'side-by-side' | 'unified'>(() =>
    visualFamily !== 'none' ? 'visual' : 'side-by-side',
  )

  useEffect(() => {
    setLayout(visualFamily !== 'none' ? 'visual' : 'side-by-side')
  }, [visualFamily, diff.fromVersion, diff.toVersion])

  const paired = useMemo(() => pairLinesForSideBySide(diff.lines), [diff.lines])
  const hasChanges = useMemo(
    () => diff.lines.some((l) => l.op !== 'equal' && l.op !== '='),
    [diff.lines],
  )

  return (
    <div
      className="space-y-2 rounded-xl border bg-muted-surface/20 p-3"
      data-testid="version-diff-viewer"
    >
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs font-semibold">
        <span>
          {t('history.diffTitle', {
            from: diff.fromVersion,
            to: diff.toVersion,
          })}
        </span>
        <div className="flex items-center gap-1">
          <div className="flex rounded-md border bg-background p-0.5">
            {visualFamily !== 'none' && (
              <Button
                type="button"
                size="sm"
                variant={layout === 'visual' ? 'secondary' : 'ghost'}
                className="h-6 px-2 text-[11px] gap-1"
                onClick={() => setLayout('visual')}
                data-testid="diff-mode-visual"
              >
                <Eye className="size-3" />
                {t('history.visualDiff')}
              </Button>
            )}
            <Button
              type="button"
              size="sm"
              variant={layout === 'side-by-side' ? 'secondary' : 'ghost'}
              className="h-6 px-2 text-[11px] gap-1"
              onClick={() => setLayout('side-by-side')}
              data-testid="diff-mode-side-by-side"
            >
              <Columns2 className="size-3" />
              {t('history.sideBySide')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant={layout === 'unified' ? 'secondary' : 'ghost'}
              className="h-6 px-2 text-[11px] gap-1"
              onClick={() => setLayout('unified')}
              data-testid="diff-mode-unified"
            >
              <Rows3 className="size-3" />
              {t('history.unified')}
            </Button>
          </div>
          {onClose && (
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-6 w-6"
              onClick={onClose}
              aria-label={t('common.close')}
            >
              <X className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {!hasChanges ? (
        <p className="py-6 text-center text-xs text-muted-foreground">{t('history.noDiff')}</p>
      ) : layout === 'visual' && visualFamily !== 'none' ? (
        <VisualDiffView
          lines={diff.lines}
          family={visualFamily}
          filename={filename ?? ''}
          mimeType={mimeType}
          onSwitchToRaw={() => setLayout('side-by-side')}
        />
      ) : layout === 'side-by-side' ? (
        <div className="max-h-80 overflow-auto rounded-lg border bg-background font-mono text-xs custom-scrollbar">
          {paired.map((row, idx) => {
            const isDel = row.left && (row.left.op === 'delete' || row.left.op === '-')
            const isIns = row.right && (row.right.op === 'insert' || row.right.op === '+')
            return (
              <div key={idx} className="grid grid-cols-2 divide-x">
                <div
                  className={`flex min-w-0 gap-2 px-2 py-0.5 min-h-[1.25rem] ${
                    isDel
                      ? 'bg-red-500/15 text-red-900 dark:text-red-200'
                      : !row.left
                        ? 'bg-muted/30'
                        : 'text-muted-foreground'
                  }`}
                >
                  <span className="w-7 shrink-0 select-none text-right opacity-50">
                    {row.left?.oldLine ?? ''}
                  </span>
                  <span className="w-3 shrink-0 select-none font-bold">
                    {isDel ? '-' : ' '}
                  </span>
                  <span className="min-w-0 whitespace-pre-wrap break-all">{row.left?.text ?? ''}</span>
                </div>
                <div
                  className={`flex min-w-0 gap-2 px-2 py-0.5 min-h-[1.25rem] ${
                    isIns
                      ? 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200'
                      : !row.right
                        ? 'bg-muted/30'
                        : 'text-muted-foreground'
                  }`}
                >
                  <span className="w-7 shrink-0 select-none text-right opacity-50">
                    {row.right?.newLine ?? ''}
                  </span>
                  <span className="w-3 shrink-0 select-none font-bold">
                    {isIns ? '+' : ' '}
                  </span>
                  <span className="min-w-0 whitespace-pre-wrap break-all">{row.right?.text ?? ''}</span>
                </div>
              </div>
            )
          })}
        </div>
      ) : (
        <div className="max-h-80 overflow-auto rounded-lg border bg-background font-mono text-xs custom-scrollbar">
          {diff.lines.map((line, i) => {
            const isIns = line.op === 'insert' || line.op === '+'
            const isDel = line.op === 'delete' || line.op === '-'
            return (
              <div
                key={i}
                className={`flex gap-2 px-3 py-0.5 ${
                  isIns
                    ? 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200'
                    : isDel
                      ? 'bg-red-500/15 text-red-900 dark:text-red-200'
                      : 'text-muted-foreground'
                }`}
              >
                <span className="w-7 shrink-0 select-none text-right opacity-50">
                  {line.oldLine ?? ''}
                </span>
                <span className="w-7 shrink-0 select-none text-right opacity-50">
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
