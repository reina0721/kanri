import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import * as accessRequestsAPI from '@/lib/api/accessRequests'
import type { AccessRequestTier } from '@/lib/api/accessRequests'
import { mapApiError } from '@/lib/api/errors'
import { KeyRound, Loader2, Send } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface RequestAccessInlineButtonProps {
  spaceId: string
  nodeId: string
  targetName: string
  defaultTier: AccessRequestTier
  label?: string
  testId?: string
}

export function RequestAccessInlineButton({
  spaceId,
  nodeId,
  targetName,
  defaultTier,
  label,
  testId = 'request-elevated-access-btn',
}: RequestAccessInlineButtonProps) {
  const { t } = useTranslation('kanri')
  const [open, setOpen] = useState(false)
  const [tier, setTier] = useState<AccessRequestTier>(defaultTier)
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (submitting) return
    setSubmitting(true)
    try {
      await accessRequestsAPI.createAccessRequest({
        spaceId,
        nodeId,
        requestedTier: tier,
        reason: reason.trim() || undefined,
      })
      toast.success(t('accessRequest.submittedToast'))
      setReason('')
      setOpen(false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setTier(defaultTier)
          setOpen(true)
        }}
        className="h-8 gap-1.5 text-xs"
        data-testid={testId}
      >
        <KeyRound className="size-3.5 text-primary" />
        <span>{label || t(`accessRequest.requestCta.${defaultTier}`)}</span>
      </Button>

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2 text-base">
              <KeyRound className="size-4 text-primary" />
              <span className="truncate">{t('accessRequest.inlineModalTitle')}</span>
            </DialogTitle>
          </DialogHeader>
          <p className="text-xs text-muted-foreground">
            {t('accessRequest.gateSubtitle', { name: targetName })}
          </p>
          <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3.5 pt-1">
            <div className="space-y-1.5">
              <label className="text-xs font-medium">{t('accessRequest.selectTierLabel')}</label>
              <select
                value={tier}
                onChange={(e) => setTier(e.target.value as AccessRequestTier)}
                className="flex h-9 w-full rounded-lg border border-input bg-background px-2.5 text-xs"
              >
                <option value="download">{t('accessRequest.tiers.download')}</option>
                <option value="editor">{t('accessRequest.tiers.editor')}</option>
                <option value="manager">{t('accessRequest.tiers.manager')}</option>
              </select>
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium">{t('accessRequest.reasonLabel')}</label>
              <textarea
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                rows={3}
                maxLength={500}
                placeholder={t('accessRequest.reasonPlaceholder')}
                className="w-full resize-none rounded-lg border border-input bg-background px-3 py-2 text-xs outline-hidden focus-visible:ring-2 focus-visible:ring-ring/50"
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button type="button" size="sm" variant="ghost" onClick={() => setOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" size="sm" disabled={submitting} className="gap-1.5">
                {submitting ? (
                  <Loader2 className="size-3.5 animate-spin" />
                ) : (
                  <Send className="size-3.5" />
                )}
                <span>{t('accessRequest.submitBtn')}</span>
              </Button>
            </div>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
