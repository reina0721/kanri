'use client'

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Loader2, Tag, X } from 'lucide-react'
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

export interface BatchTagsSubmission {
  mode: 'modify' | 'replace'
  addTags?: string[]
  removeTags?: string[]
  tags?: string[]
}

export interface BatchTagsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  selectedCount: number
  onSubmit: (payload: BatchTagsSubmission) => Promise<void>
}

function parseTagList(raw: string): string[] {
  return Array.from(
    new Set(
      raw
        .split(/[,，\n]+/)
        .map((s) => s.trim().replace(/^#/, ''))
        .filter(Boolean),
    ),
  )
}

export function BatchTagsDialog({
  open,
  onOpenChange,
  selectedCount,
  onSubmit,
}: BatchTagsDialogProps) {
  const { t } = useTranslation('kanri')
  const [mode, setMode] = useState<'modify' | 'replace'>('modify')
  const [addInput, setAddInput] = useState('')
  const [addTags, setAddTags] = useState<string[]>([])
  const [removeInput, setRemoveInput] = useState('')
  const [removeTags, setRemoveTags] = useState<string[]>([])
  const [replaceInput, setReplaceInput] = useState('')
  const [replaceTags, setReplaceTags] = useState<string[]>([])
  const [submitting, setSubmitting] = useState(false)

  const commitInput = (
    raw: string,
    list: string[],
    setList: (next: string[]) => void,
    clear: () => void,
  ) => {
    const parsed = parseTagList(raw)
    if (parsed.length === 0) return
    setList(Array.from(new Set([...list, ...parsed])))
    clear()
  }

  const handleConfirm = async (e: FormEvent) => {
    e.preventDefault()
    const finalAdd = Array.from(new Set([...addTags, ...parseTagList(addInput)]))
    const finalRemove = Array.from(new Set([...removeTags, ...parseTagList(removeInput)]))
    const finalReplace = Array.from(new Set([...replaceTags, ...parseTagList(replaceInput)]))

    if (mode === 'modify' && finalAdd.length === 0 && finalRemove.length === 0) return
    setSubmitting(true)
    try {
      if (mode === 'replace') {
        await onSubmit({ mode: 'replace', tags: finalReplace })
      } else {
        await onSubmit({
          mode: 'modify',
          addTags: finalAdd.length > 0 ? finalAdd : undefined,
          removeTags: finalRemove.length > 0 ? finalRemove : undefined,
        })
      }
      setAddInput('')
      setAddTags([])
      setRemoveInput('')
      setRemoveTags([])
      setReplaceInput('')
      setReplaceTags([])
      onOpenChange(false)
    } finally {
      setSubmitting(false)
    }
  }

  const canSubmit =
    mode === 'replace' ||
    addTags.length > 0 ||
    removeTags.length > 0 ||
    parseTagList(addInput).length > 0 ||
    parseTagList(removeInput).length > 0

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md" data-testid="batch-tags-dialog">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Tag className="size-4 text-primary" />
            <span>{t('batch.tagsTitle')}</span>
          </DialogTitle>
          <DialogDescription>{t('batch.tagsDesc', { count: selectedCount })}</DialogDescription>
        </DialogHeader>

        <form onSubmit={(e) => void handleConfirm(e)} className="space-y-4">
          <div className="flex items-center gap-1 rounded-md border bg-muted/40 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setMode('modify')}
              className={`flex-1 rounded px-2.5 py-1.5 font-medium transition-colors cursor-pointer ${
                mode === 'modify'
                  ? 'bg-background text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {t('batch.tagsModeModify')}
            </button>
            <button
              type="button"
              onClick={() => setMode('replace')}
              className={`flex-1 rounded px-2.5 py-1.5 font-medium transition-colors cursor-pointer ${
                mode === 'replace'
                  ? 'bg-background text-foreground shadow-xs'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {t('batch.tagsModeReplace')}
            </button>
          </div>

          {mode === 'modify' ? (
            <div className="space-y-3">
              <div className="space-y-1.5">
                <Label htmlFor="batch-add-tags">{t('batch.addTagsLabel')}</Label>
                <Input
                  id="batch-add-tags"
                  value={addInput}
                  onChange={(e) => setAddInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      commitInput(addInput, addTags, setAddTags, () => setAddInput(''))
                    }
                  }}
                  placeholder={t('batch.tagsInputPlaceholder')}
                  data-testid="batch-add-tags-input"
                />
                {addTags.length > 0 && (
                  <div className="flex flex-wrap gap-1 pt-1">
                    {addTags.map((tag) => (
                      <span
                        key={tag}
                        className="inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2 py-0.5 text-xs text-emerald-800 dark:text-emerald-200"
                      >
                        +#{tag}
                        <button
                          type="button"
                          onClick={() => setAddTags(addTags.filter((x) => x !== tag))}
                          aria-label={t('common.delete')}
                          className="cursor-pointer"
                        >
                          <X className="size-3" />
                        </button>
                      </span>
                    ))}
                  </div>
                )}
              </div>

              <div className="space-y-1.5">
                <Label htmlFor="batch-remove-tags">{t('batch.removeTagsLabel')}</Label>
                <Input
                  id="batch-remove-tags"
                  value={removeInput}
                  onChange={(e) => setRemoveInput(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing || e.keyCode === 229) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      commitInput(removeInput, removeTags, setRemoveTags, () => setRemoveInput(''))
                    }
                  }}
                  placeholder={t('batch.tagsInputPlaceholder')}
                  data-testid="batch-remove-tags-input"
                />
                {removeTags.length > 0 && (
                  <div className="flex flex-wrap gap-1 pt-1">
                    {removeTags.map((tag) => (
                      <span
                        key={tag}
                        className="inline-flex items-center gap-1 rounded-full bg-red-500/15 px-2 py-0.5 text-xs text-red-800 dark:text-red-200"
                      >
                        -#{tag}
                        <button
                          type="button"
                          onClick={() => setRemoveTags(removeTags.filter((x) => x !== tag))}
                          aria-label={t('common.delete')}
                          className="cursor-pointer"
                        >
                          <X className="size-3" />
                        </button>
                      </span>
                    ))}
                  </div>
                )}
              </div>
            </div>
          ) : (
            <div className="space-y-1.5">
              <Label htmlFor="batch-replace-tags">{t('batch.replaceTagsLabel')}</Label>
              <Input
                id="batch-replace-tags"
                value={replaceInput}
                onChange={(e) => setReplaceInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return
                  if (e.key === 'Enter') {
                    e.preventDefault()
                    commitInput(replaceInput, replaceTags, setReplaceTags, () => setReplaceInput(''))
                  }
                }}
                placeholder={t('batch.replaceTagsPlaceholder')}
              />
              {replaceTags.length > 0 && (
                <div className="flex flex-wrap gap-1 pt-1">
                  {replaceTags.map((tag) => (
                    <span
                      key={tag}
                      className="inline-flex items-center gap-1 rounded-full bg-muted px-2 py-0.5 text-xs"
                    >
                      #{tag}
                      <button
                        type="button"
                        onClick={() => setReplaceTags(replaceTags.filter((x) => x !== tag))}
                        aria-label={t('common.delete')}
                        className="cursor-pointer"
                      >
                        <X className="size-3" />
                      </button>
                    </span>
                  ))}
                </div>
              )}
            </div>
          )}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              type="submit"
              disabled={submitting || !canSubmit}
              data-testid="batch-tags-submit"
            >
              {submitting && <Loader2 className="size-3.5 animate-spin" />}
              <span>{t('common.confirm')}</span>
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
