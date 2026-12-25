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
import { mapApiError } from '@/lib/api/errors'
import { createShortcut } from '@/lib/api/nodes'
import type { SpaceNode } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { useSpacesStore } from '@/stores/spaces'
import { Link2, Loader2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

interface CreateShortcutModalProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  sourceSpaceId: string
  node: SpaceNode | null
  onCreated?: (shortcut: SpaceNode, destSpaceId: string) => void
}

export function CreateShortcutModal({
  open,
  onOpenChange,
  sourceSpaceId,
  node,
  onCreated,
}: CreateShortcutModalProps) {
  const { t } = useTranslation('kanri')
  const spaces = useSpacesStore((s) => s.spaces)
  const writableSpaces = useMemo(
    () => spaces.filter((sp) => hasCapability(sp.effectiveCapabilities, 'create')),
    [spaces],
  )
  const [destSpaceId, setDestSpaceId] = useState('')
  const [name, setName] = useState('')
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open || !node) return
    setName(node.name)
    const fallback = writableSpaces.find((sp) => sp.spaceId !== sourceSpaceId) ?? writableSpaces[0]
    setDestSpaceId(fallback?.spaceId ?? sourceSpaceId)
  }, [open, node, sourceSpaceId, writableSpaces])

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!node || !destSpaceId) return
    setSubmitting(true)
    try {
      const created = await createShortcut(destSpaceId, {
        targetSpaceId: sourceSpaceId,
        targetNodeId: node.nodeId,
        name: name.trim() || undefined,
      })
      toast.success(t('feishu.shortcutCreated'))
      onCreated?.(created, destSpaceId)
      onOpenChange(false)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md" data-testid="create-shortcut-modal">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Link2 className="size-4 text-primary" />
            {t('feishu.createShortcutTitle')}
          </DialogTitle>
          <DialogDescription>{t('feishu.createShortcutDesc')}</DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="shortcut-dest-space">{t('feishu.targetSpaceLabel')}</Label>
            <select
              id="shortcut-dest-space"
              value={destSpaceId}
              onChange={(e) => setDestSpaceId(e.target.value)}
              className="flex h-9 w-full rounded-md border border-input bg-background px-3 py-1 text-sm shadow-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              data-testid="shortcut-dest-space-select"
            >
              {writableSpaces.map((sp) => (
                <option key={sp.spaceId} value={sp.spaceId}>
                  {sp.name}
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="shortcut-name-input">{t('feishu.shortcutNameLabel')}</Label>
            <Input
              id="shortcut-name-input"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder={node?.name}
            />
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button type="submit" disabled={submitting || !destSpaceId}>
              {submitting && <Loader2 className="mr-1.5 size-3.5 animate-spin" />}
              {t('feishu.createShortcutSubmit')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
