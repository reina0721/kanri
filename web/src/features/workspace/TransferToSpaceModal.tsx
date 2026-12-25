import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { mapApiError } from '@/lib/api/errors'
import { transferNodeToSpace } from '@/lib/api/nodes'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { useSpacesStore } from '@/stores/spaces'
import { Loader2, Send } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

interface TransferToSpaceModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  sourceSpaceId: string
  node: SpaceNode | null
  onTransferred?: (created: SpaceNode, destSpaceId: string) => void
}

export function TransferToSpaceModal({
  open,
  onOpenChange,
  sourceSpaceId,
  node,
  onTransferred,
}: TransferToSpaceModalProps) {
  const { t } = useTranslation('kanri')
  const navigate = useNavigate()
  const spaces = useSpacesStore((s) => s.spaces)
  const teamSpaces = useMemo(
    () =>
      spaces.filter(
        (sp) =>
          sp.spaceId !== sourceSpaceId &&
          sp.spaceKind !== 'personal' &&
          hasCapability(sp.effectiveCapabilities, 'create'),
      ),
    [spaces, sourceSpaceId],
  )
  const [destSpaceId, setDestSpaceId] = useState('')
  const [mode, setMode] = useState<'copy' | 'move'>('copy')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setDestSpaceId(teamSpaces[0]?.spaceId ?? '')
    setMode('copy')
  }, [open, teamSpaces])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!node || !destSpaceId) return
    setSubmitting(true)
    try {
      const created = await transferNodeToSpace(sourceSpaceId, node.nodeId, {
        targetSpaceId: destSpaceId,
        mode,
      })
      toast.success(t('feishu.transferSuccess'), {
        action: {
          label: t('workbench.openSpace'),
          onClick: () => navigate(`/s/${destSpaceId}/node/${created.nodeId}`),
        },
      })
      onTransferred?.(created, destSpaceId)
      onOpenChange(false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md" data-testid="transfer-space-modal">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Send className="size-4 text-primary" />
            {t('feishu.publishToTeamTitle')}
          </DialogTitle>
          <DialogDescription>{t('feishu.publishToTeamDesc')}</DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="transfer-dest-space">{t('feishu.targetSpaceLabel')}</Label>
            <select
              id="transfer-dest-space"
              value={destSpaceId}
              onChange={(e) => setDestSpaceId(e.target.value)}
              className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              data-testid="transfer-dest-space-select"
            >
              {teamSpaces.length === 0 ? (
                <option value="">{t('nav.noSpaces')}</option>
              ) : (
                teamSpaces.map((sp) => (
                  <option key={sp.spaceId} value={sp.spaceId}>
                    {sp.name}
                  </option>
                ))
              )}
            </select>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => setMode('copy')}
              className={`rounded-lg border px-3 py-2 text-left text-xs transition-colors ${
                mode === 'copy'
                  ? 'border-primary bg-primary/8 text-foreground'
                  : 'border-border text-muted-foreground hover:bg-muted/50'
              }`}
            >
              <p className="font-medium">{t('feishu.transferCopyLabel')}</p>
              <p className="mt-0.5 text-[11px] opacity-80">{t('feishu.transferCopyHint')}</p>
            </button>
            <button
              type="button"
              onClick={() => setMode('move')}
              className={`rounded-lg border px-3 py-2 text-left text-xs transition-colors ${
                mode === 'move'
                  ? 'border-primary bg-primary/8 text-foreground'
                  : 'border-border text-muted-foreground hover:bg-muted/50'
              }`}
            >
              <p className="font-medium">{t('feishu.transferMoveLabel')}</p>
              <p className="mt-0.5 text-[11px] opacity-80">{t('feishu.transferMoveHint')}</p>
            </button>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={submitting || !destSpaceId}>
              {submitting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
              {t('feishu.publishToTeamSubmit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
