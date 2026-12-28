'use client'

import { Loader2, Send } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { mapApiError } from '@/lib/api'
import { submitApprovalFallback } from '../api'

export interface ApprovalSubmitModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  spaceId: string
  nodeId: string
  draftContent: string
  baseVersionNo?: number
  mimeType?: string
  onSubmitted?: () => void
}

export function ApprovalSubmitModal({
  open,
  onOpenChange,
  spaceId,
  nodeId,
  draftContent,
  baseVersionNo,
  mimeType = 'text/markdown',
  onSubmitted,
}: ApprovalSubmitModalProps) {
  const { t } = useTranslation('kanri')
  const [changeNote, setChangeNote] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSubmitting(true)
    try {
      await submitApprovalFallback(spaceId, {
        nodeId,
        baseVersionNo,
        content: draftContent,
        mimeType,
        changeNote: changeNote.trim() || undefined,
      })
      toast.success(t('cloudDocs.approval.submittedToast'))
      setChangeNote('')
      onOpenChange(false)
      onSubmitted?.()
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md" data-testid="cloud-doc-approval-modal">
        <DialogHeader>
          <DialogTitle>{t('cloudDocs.approval.title')}</DialogTitle>
          <DialogDescription>{t('cloudDocs.approval.desc')}</DialogDescription>
        </DialogHeader>
        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
          <div className="space-y-1.5">
            <Label className="text-xs">{t('cloudDocs.approval.changeNoteLabel')}</Label>
            <Textarea
              value={changeNote}
              onChange={(e) => setChangeNote(e.target.value)}
              placeholder={t('cloudDocs.approval.changeNotePlaceholder')}
              rows={3}
              className="text-sm"
            />
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => onOpenChange(false)}
            >
              {t('common.cancel', { defaultValue: 'Cancel' })}
            </Button>
            <Button type="submit" size="sm" disabled={submitting} className="gap-1.5">
              {submitting ? (
                <Loader2 className="size-3.5 animate-spin" />
              ) : (
                <Send className="size-3.5" />
              )}
              {t('cloudDocs.approval.submit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
