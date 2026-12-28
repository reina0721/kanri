'use client'

import { diffLines } from 'diff'
import { FilePlus2, GitCompareArrows, Loader2, RefreshCw, Save } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import type { MergeConflictItem } from '@/lib/sync/suiteMergers'
import { formatDateTime, formatRelativeTime, validateWindowsFilename } from '@/lib/utils'

export interface ConflictMergeModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  filename: string
  localDraft: string
  serverContent: string
  serverVersionNo: number
  saving: boolean
  updatedBy?: string
  updatedAt?: string
  sameActor?: boolean
  conflicts?: MergeConflictItem[]
  preMergedContent?: string
  onDiscardAndReload: () => void
  onSaveMerged: (mergedContent: string) => Promise<void>
  onSaveAsNewFile: (newName: string, content: string) => Promise<void>
  onSaveAsCopy?: () => void
}

function suggestCopyName(filename: string): string {
  const dot = filename.lastIndexOf('.')
  if (dot > 0) return `${filename.slice(0, dot)}-copy${filename.slice(dot)}`
  return `${filename}-copy`
}

export function ConflictMergeModal({
  open,
  onOpenChange,
  filename,
  localDraft,
  serverContent,
  serverVersionNo,
  saving,
  updatedBy,
  updatedAt,
  sameActor,
  conflicts,
  preMergedContent,
  onDiscardAndReload,
  onSaveMerged,
  onSaveAsNewFile,
  onSaveAsCopy,
}: ConflictMergeModalProps) {
  const { t, i18n } = useTranslation('kanri')
  const [merged, setMerged] = useState(preMergedContent ?? localDraft)
  const [saveAsOpen, setSaveAsOpen] = useState(false)
  const [newName, setNewName] = useState(() => suggestCopyName(filename))
  const [savingAs, setSavingAs] = useState(false)

  useEffect(() => {
    if (open) {
      setMerged(preMergedContent ?? localDraft)
      setSaveAsOpen(false)
      setNewName(suggestCopyName(filename))
    }
  }, [open, preMergedContent, localDraft, filename])

  const diffRows = useMemo(() => {
    const changes = diffLines(serverContent, localDraft)
    const rows: Array<{
      leftType: 'eq' | 'del' | 'pad'
      leftText: string
      rightType: 'eq' | 'ins' | 'pad'
      rightText: string
    }> = []

    for (const part of changes) {
      const rawLines = part.value.split('\n')
      if (rawLines.length > 1 && rawLines[rawLines.length - 1] === '') rawLines.pop()
      if (part.added) {
        for (const line of rawLines) {
          rows.push({ leftType: 'pad', leftText: '', rightType: 'ins', rightText: line })
        }
      } else if (part.removed) {
        for (const line of rawLines) {
          rows.push({ leftType: 'del', leftText: line, rightType: 'pad', rightText: '' })
        }
      } else {
        for (const line of rawLines) {
          rows.push({ leftType: 'eq', leftText: line, rightType: 'eq', rightText: line })
        }
      }
    }
    return rows
  }, [serverContent, localDraft])

  const copyErr = validateWindowsFilename(newName)

  const handleSaveAs = async () => {
    if (copyErr) return
    setSavingAs(true)
    try {
      await onSaveAsNewFile(newName.trim(), merged)
      setSaveAsOpen(false)
      onOpenChange(false)
    } finally {
      setSavingAs(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="flex max-h-[90vh] w-[95vw] max-w-5xl flex-col"
        data-testid="cloud-doc-conflict-modal"
      >
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GitCompareArrows className="size-4 text-amber-600" />
            {t('cloudDocs.conflict.title')}
          </DialogTitle>
          <DialogDescription>{t('cloudDocs.conflict.desc')}</DialogDescription>
          {(updatedBy || updatedAt || sameActor || (conflicts && conflicts.length > 0)) && (
            <div className="mt-1.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
              {updatedBy && (
                <span className="rounded bg-muted px-1.5 py-0.5 font-medium text-foreground/90">
                  {t('cloudDocs.conflict.updatedByMeta', { actor: updatedBy })}
                </span>
              )}
              {updatedAt && (
                <span title={formatDateTime(updatedAt, i18n.language)}>
                  {formatRelativeTime(updatedAt, i18n.language)}
                </span>
              )}
              {conflicts && conflicts.length > 0 && (
                <span className="rounded bg-amber-500/15 px-1.5 py-0.5 font-medium text-amber-700 dark:text-amber-300">
                  {t('cloudDocs.conflict.conflictRegionsBadge', { count: conflicts.length })}
                </span>
              )}
              {sameActor && (
                <span className="w-full text-[11px] text-amber-700 dark:text-amber-300">
                  {t('cloudDocs.conflict.sameActorNotice')}
                </span>
              )}
            </div>
          )}
        </DialogHeader>

        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
          <div className="space-y-1.5 rounded-lg border bg-muted/20 p-2 font-mono text-xs">
            <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
              <div className="flex items-center justify-between rounded border bg-background px-2 py-1">
                <span className="font-sans font-medium text-foreground">
                  {t('cloudDocs.conflict.serverLabel', { version: serverVersionNo })}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 font-sans text-xs"
                  onClick={() => setMerged(serverContent)}
                >
                  {t('cloudDocs.conflict.useServer')}
                </Button>
              </div>
              <div className="flex items-center justify-between rounded border bg-background px-2 py-1">
                <span className="font-sans font-medium text-foreground">
                  {t('cloudDocs.conflict.mineLabel')}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 font-sans text-xs"
                  onClick={() => setMerged(localDraft)}
                >
                  {t('cloudDocs.conflict.useMine')}
                </Button>
              </div>
            </div>

            <div className="max-h-56 overflow-auto rounded border bg-background">
              {diffRows.map((row, idx) => (
                <div
                  key={idx}
                  className="grid grid-cols-1 border-b border-border/30 last:border-b-0 md:grid-cols-2"
                >
                  <div
                    className={`whitespace-pre-wrap break-all px-2 py-0.5 md:border-r md:border-border/30 ${
                      row.leftType === 'del'
                        ? 'bg-rose-500/15 text-rose-800 dark:text-rose-200'
                        : row.leftType === 'pad'
                          ? 'bg-muted/30'
                          : ''
                    }`}
                  >
                    {row.leftType === 'del' ? `- ${row.leftText}` : row.leftText || ' '}
                  </div>
                  <div
                    className={`whitespace-pre-wrap break-all px-2 py-0.5 ${
                      row.rightType === 'ins'
                        ? 'bg-emerald-500/15 text-emerald-800 dark:text-emerald-200'
                        : row.rightType === 'pad'
                          ? 'bg-muted/30'
                          : ''
                    }`}
                  >
                    {row.rightType === 'ins' ? `+ ${row.rightText}` : row.rightText || ' '}
                  </div>
                </div>
              ))}
            </div>
          </div>

          <div className="space-y-1.5">
            <Label className="text-xs font-medium">{t('cloudDocs.conflict.mergedLabel')}</Label>
            {preMergedContent !== undefined && (
              <p className="text-[11px] text-muted-foreground">
                {t('cloudDocs.conflict.preMergedHint')}
              </p>
            )}
            <Textarea
              value={merged}
              onChange={(e) => setMerged(e.target.value)}
              rows={8}
              className="font-mono text-xs leading-relaxed"
            />
          </div>

          {saveAsOpen && (
            <div className="flex flex-wrap items-end gap-2 rounded-lg border bg-muted/25 p-3">
              <div className="min-w-[200px] flex-1 space-y-1">
                <Label className="text-xs">{t('cloudDocs.conflict.copyNameLabel')}</Label>
                <Input
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <Button
                type="button"
                size="sm"
                disabled={Boolean(copyErr) || savingAs}
                onClick={() => void handleSaveAs()}
                className="h-8 gap-1.5 text-xs"
              >
                {savingAs && <Loader2 className="size-3.5 animate-spin" />}
                {t('cloudDocs.conflict.createCopy')}
              </Button>
            </div>
          )}
        </div>

        <DialogFooter className="flex-wrap gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={saving}
            onClick={onDiscardAndReload}
            className="gap-1.5"
          >
            <RefreshCw className="size-3.5" />
            {t('cloudDocs.conflict.discardReload')}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={saving}
            onClick={() => {
              if (onSaveAsCopy) {
                onSaveAsCopy()
              } else {
                setSaveAsOpen((v) => !v)
              }
            }}
            className="gap-1.5"
          >
            <FilePlus2 className="size-3.5" />
            {t('cloudDocs.conflict.saveAsCopy')}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={saving}
            onClick={() => void onSaveMerged(merged)}
            className="gap-1.5"
          >
            {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
            {t('cloudDocs.conflict.saveMerged')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
