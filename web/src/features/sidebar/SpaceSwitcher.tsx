import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import * as spacesAPI from '@/lib/api/spaces'
import { mapApiError } from '@/lib/api/errors'
import { hasCapability } from '@/lib/capabilities'
import { useDrawersStore } from '@/stores/drawers'
import { useSpacesStore } from '@/stores/spaces'
import { Check, ChevronsUpDown, FolderKanban, Home, Plus, Shield, ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

export function SpaceSwitcher() {
  const { t } = useTranslation('kanri')
  const spaces = useSpacesStore((s) => s.spaces)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const upsertSpace = useSpacesStore((s) => s.upsertSpace)
  const openAcl = useDrawersStore((s) => s.openAcl)
  const navigate = useNavigate()

  const activeSpace = spaces.find((s) => s.spaceId === activeSpaceId) ?? spaces[0] ?? null

  const [createOpen, setCreateOpen] = useState(false)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [creating, setCreating] = useState(false)

  const handleSelectSpace = (spaceId: string) => {
    setActiveSpaceId(spaceId)
    navigate(`/s/${spaceId}`)
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim() || !slug.trim()) return
    setCreating(true)
    try {
      const created = await spacesAPI.createSpace({
        name: name.trim(),
        slug: slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-'),
        description: description.trim() || undefined,
        watermarkEnabled,
      })
      upsertSpace(created)
      setActiveSpaceId(created.spaceId)
      setCreateOpen(false)
      setName('')
      setSlug('')
      setDescription('')
      setWatermarkEnabled(false)
      toast.success(t('space.created'))
      navigate(`/s/${created.spaceId}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  return (
    <div className="border-b px-3 py-2.5">
      <div className="flex items-center gap-1.5">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="outline"
              className="h-9 flex-1 justify-between px-2.5 text-left font-medium"
              data-testid="space-switcher-trigger"
            >
              <span className="flex min-w-0 items-center gap-2">
                <FolderKanban className="size-4 shrink-0 text-primary" />
                <span className="truncate">
                  {activeSpace ? activeSpace.name : t('nav.selectSpace')}
                </span>
              </span>
              <ChevronsUpDown className="size-3.5 shrink-0 opacity-60" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-64">
            <DropdownMenuItem
              onClick={() => navigate('/')}
              className="cursor-pointer gap-2"
              data-testid="space-switcher-workbench"
            >
              <Home className="size-4 text-primary" />
              <span>{t('workbench.home')}</span>
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuLabel className="text-xs text-muted-foreground">
              {t('nav.spaces')}
            </DropdownMenuLabel>
            {spaces.map((space) => (
              <DropdownMenuItem
                key={space.spaceId}
                onClick={() => handleSelectSpace(space.spaceId)}
                className="cursor-pointer justify-between gap-2"
                data-testid={`space-item-${space.slug}`}
              >
                <div className="flex min-w-0 items-center gap-2">
                  <span className="truncate">{space.name}</span>
                  {space.watermarkEnabled && (
                    <ShieldCheck className="size-3.5 shrink-0 text-amber-600" />
                  )}
                </div>
                {activeSpace?.spaceId === space.spaceId && (
                  <Check className="size-3.5 shrink-0 text-primary" />
                )}
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => setCreateOpen(true)}
              className="cursor-pointer gap-2 text-primary"
              data-testid="create-space-trigger"
            >
              <Plus className="size-4" />
              <span>{t('nav.createSpace')}</span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>

        {activeSpace && hasCapability(activeSpace.effectiveCapabilities, 'manage_acl') && (
          <Button
            variant="ghost"
            size="icon"
            className="h-9 w-9 shrink-0"
            title={t('nav.spaceAcl')}
            onClick={() => openAcl(activeSpace.spaceId, null)}
            data-testid="space-acl-button"
          >
            <Shield className="size-4" />
          </Button>
        )}
      </div>

      {activeSpace?.watermarkEnabled && (
        <div className="mt-1.5 flex items-center gap-1 text-[11px] text-amber-700 dark:text-amber-300">
          <ShieldCheck className="size-3" />
          <span>{t('space.watermarkBadge')}</span>
        </div>
      )}

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('space.createTitle')}</DialogTitle>
          </DialogHeader>
          <form onSubmit={(e) => void handleCreate(e)} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="space-name">{t('space.name')}</Label>
              <Input
                id="space-name"
                value={name}
                onChange={(e) => {
                  setName(e.target.value)
                  if (!slug) {
                    const suggested = e.target.value
                      .toLowerCase()
                      .replace(/[^a-z0-9]+/g, '-')
                      .replace(/^-|-$/g, '')
                    if (suggested) setSlug(suggested)
                  }
                }}
                placeholder={t('space.namePlaceholder')}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="space-slug">{t('space.slug')}</Label>
              <Input
                id="space-slug"
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder={t('space.slugPlaceholder')}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="space-desc">{t('space.description')}</Label>
              <Textarea
                id="space-desc"
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder={t('space.descriptionPlaceholder')}
                rows={2}
              />
            </div>
            <label className="flex cursor-pointer items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={watermarkEnabled}
                onChange={(e) => setWatermarkEnabled(e.target.checked)}
                className="h-4 w-4 rounded border-input accent-primary"
              />
              <span>{t('space.watermarkEnabled')}</span>
            </label>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating}>
                {creating ? t('common.saving') : t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
