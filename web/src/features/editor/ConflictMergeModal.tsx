import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { validateWindowsFilename } from '@/lib/windowsFilename'
import { diffLines } from 'diff'
import { FilePlus2, GitCompareArrows, Loader2, RefreshCw, Save } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

interface ConflictMergeModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  filename: string
  localDraft: string
  serverContent: string
  serverVersionNo: number
  saving: boolean
  onDiscardAndReload: () => void
  onSaveMerged: (mergedContent: string) => Promise<void>
  onSaveAsNewFile: (newName: string, content: string) => Promise<void>
}

function suggestCopyName(filename: string): string {
  const dot = filename.lastIndexOf('.')
  if (dot > 0) {
    return `${filename.slice(0, dot)}-copy${filename.slice(dot)}`
  }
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
  onDiscardAndReload,
  onSaveMerged,
  onSaveAsNewFile,
}: ConflictMergeModalProps) {
  const { t } = useTranslation('kanri')
  const [merged, setMerged] = useState(localDraft)
  const [saveAsOpen, setSaveAsOpen] = useState(false)
  const [newName, setNewName] = useState(() => suggestCopyName(filename))
  const [savingAs, setSavingAs] = useState(false)

  useEffect(() => {
    if (open) {
      setMerged(localDraft)
      setSaveAsOpen(false)
      setNewName(suggestCopyName(filename))
    }
  }, [open, localDraft, filename])

  const diffRows = useMemo(() => {
    const changes = diffLines(serverContent, localDraft)
    const left: Array<{ type: 'eq' | 'del' | 'pad'; text: string }> = []
    const right: Array<{ type: 'eq' | 'ins' | 'pad'; text: string }> = []

    for (const part of changes) {
      const rawLines = part.value.split('\n')
      if (rawLines.length > 1 && rawLines[rawLines.length - 1] === '') {
        rawLines.pop()
      }
      if (part.added) {
        for (const line of rawLines) {
          left.push({ type: 'pad', text: '' })
          right.push({ type: 'ins', text: line })
        }
      } else if (part.removed) {
        for (const line of rawLines) {
          left.push({ type: 'del', text: line })
          right.push({ type: 'pad', text: '' })
        }
      } else {
        for (const line of rawLines) {
          left.push({ type: 'eq', text: line })
          right.push({ type: 'eq', text: line })
        }
      }
    }
    return { left, right }
  }, [serverContent, localDraft])

  const newNameErr = validateWindowsFilename(newName)

  const handleSaveAs = async () => {
    if (newNameErr) return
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
        className="max-w-5xl w-[95vw] max-h-[90vh] flex flex-col"
        data-testid="conflict-merge-modal"
      >
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <GitCompareArrows className="size-4 text-amber-600" />
            {t('viewer.conflictTitle')}
          </DialogTitle>
          <DialogDescription>{t('viewer.conflictDesc')}</DialogDescription>
        </DialogHeader>

        <div className="min-h-0 flex-1 overflow-y-auto space-y-4 pr-1 custom-scrollbar">
          {/* Side-by-side visual diff (paired row grid prevents wrap drift) */}
          <div className="space-y-1.5 rounded-lg border bg-muted/20 p-2 font-mono text-xs">
            <div className="grid grid-cols-1 md:grid-cols-2 gap-2">
              <div className="flex items-center justify-between px-2 py-1 rounded bg-background border">
                <span className="font-sans font-medium text-foreground">
                  {t('viewer.conflictTheirs')} (v{serverVersionNo})
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 text-xs font-sans"
                  onClick={() => setMerged(serverContent)}
                >
                  {t('viewer.conflictUseTheirs')}
                </Button>
              </div>
              <div className="flex items-center justify-between px-2 py-1 rounded bg-background border">
                <span className="font-sans font-medium text-foreground">
                  {t('viewer.conflictMine')}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-6 px-2 text-xs font-sans"
                  onClick={() => setMerged(localDraft)}
                >
                  {t('viewer.conflictUseMine')}
                </Button>
              </div>
            </div>
            <div className="max-h-56 overflow-y-auto overflow-x-hidden rounded border bg-background custom-scrollbar">
              {diffRows.left.map((leftRow, idx) => {
                const rightRow = diffRows.right[idx] ?? { type: 'pad' as const, text: '' }
                return (
                  <div key={idx} className="grid grid-cols-1 md:grid-cols-2 md:divide-x border-b border-border/40 last:border-b-0">
                    <div
                      className={`min-w-0 px-2 py-0.5 whitespace-pre-wrap break-all min-h-[1.25rem] ${
                        leftRow.type === 'del'
                          ? 'bg-red-500/15 text-red-900 dark:text-red-200'
                          : leftRow.type === 'pad'
                            ? 'bg-muted/30'
                            : ''
                      }`}
                    >
                      {leftRow.type === 'del' ? `- ${leftRow.text}` : leftRow.text || ' '}
                    </div>
                    <div
                      className={`min-w-0 px-2 py-0.5 whitespace-pre-wrap break-all min-h-[1.25rem] ${
                        rightRow.type === 'ins'
                          ? 'bg-emerald-500/15 text-emerald-900 dark:text-emerald-200'
                          : rightRow.type === 'pad'
                            ? 'bg-muted/30'
                            : ''
                      }`}
                    >
                      {rightRow.type === 'ins' ? `+ ${rightRow.text}` : rightRow.text || ' '}
                    </div>
                  </div>
                )
              })}
            </div>
          </div>

          {/* Editable merged result */}
          <div className="space-y-1.5">
            <Label className="text-xs text-muted-foreground">
              {t('viewer.conflictManualHint')}
            </Label>
            <Textarea
              value={merged}
              onChange={(e) => setMerged(e.target.value)}
              rows={7}
              className="font-mono text-xs"
            />
          </div>

          {/* Inline Save-As section */}
          {saveAsOpen && (
            <div className="rounded-lg border border-primary/30 bg-primary/5 p-3 space-y-2">
              <Label className="text-xs font-medium">{t('viewer.conflictSaveAsTitle')}</Label>
              <div className="flex flex-wrap gap-2">
                <div className="flex-1 min-w-[200px] space-y-1">
                  <Input
                    value={newName}
                    onChange={(e) => setNewName(e.target.value)}
                    placeholder={t('upload.newNamePlaceholder')}
                  />
                  {newNameErr && (
                    <p className="text-xs text-destructive">
                      {t(`tree.filenameError.${newNameErr}`)}
                    </p>
                  )}
                </div>
                <Button
                  type="button"
                  size="sm"
                  disabled={savingAs || Boolean(newNameErr)}
                  onClick={() => void handleSaveAs()}
                >
                  {savingAs && <Loader2 className="size-3.5 animate-spin mr-1" />}
                  {t('common.save')}
                </Button>
              </div>
            </div>
          )}
        </div>

        <DialogFooter className="flex-wrap gap-2 pt-2 border-t">
          <Button
            type="button"
            variant="outline"
            onClick={onDiscardAndReload}
            className="gap-1.5"
          >
            <RefreshCw className="size-3.5" />
            {t('viewer.conflictRefresh')}
          </Button>
          <Button
            type="button"
            variant="secondary"
            onClick={() => setSaveAsOpen((v) => !v)}
            className="gap-1.5"
          >
            <FilePlus2 className="size-3.5" />
            {t('viewer.conflictSaveAs')}
          </Button>
          <Button
            type="button"
            disabled={saving}
            onClick={() => void onSaveMerged(merged)}
            className="gap-1.5"
          >
            {saving ? <Loader2 className="size-3.5 animate-spin" /> : <Save className="size-3.5" />}
            {t('viewer.conflictOverwrite')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
