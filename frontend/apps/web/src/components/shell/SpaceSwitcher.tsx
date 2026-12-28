'use client'

import { useEffect, useState, type FormEvent } from 'react'
import { useAppRouter as useRouter } from '@/lib/navigation'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  AlertTriangle,
  Archive,
  Check,
  ChevronsUpDown,
  FolderKanban,
  HardDrive,
  Loader2,
  Plus,
  Shield,
} from 'lucide-react'
import { toast } from 'sonner'
import { mapApiError, spacesAPI, type Space } from '@/lib/api'
import { useBootstrap } from '@/providers/AppProviders'
import { useWorkspaceUiStore } from '@/stores/ui'
import { slugifySpaceName } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

export function SpaceSwitcher({ onSelect }: { onSelect?: () => void }) {
  const { t } = useTranslation('kanri')
  const router = useRouter()
  const queryClient = useQueryClient()
  const { canCreateSpace: permCanCreate } = useBootstrap()

  const activeSpaceId = useWorkspaceUiStore((s) => s.activeSpaceId)
  const setActiveSpaceId = useWorkspaceUiStore((s) => s.setActiveSpaceId)
  const showArchived = useWorkspaceUiStore((s) => s.showArchivedSpaces)
  const setShowArchived = useWorkspaceUiStore((s) => s.setShowArchivedSpaces)
  const setSpacesCache = useWorkspaceUiStore((s) => s.setSpacesCache)
  const createOpen = useWorkspaceUiStore((s) => s.createSpaceDialogOpen)
  const setCreateOpen = useWorkspaceUiStore((s) => s.setCreateSpaceDialogOpen)

  const spacesQuery = useQuery({
    queryKey: ['spaces', { includeArchived: showArchived }],
    queryFn: () => spacesAPI.listSpaces({ includeArchived: showArchived, pageSize: 100 }),
  })

  const createPolicyQuery = useQuery({
    queryKey: ['spaces', 'create-policy'],
    queryFn: ({ signal }) => spacesAPI.getSpaceCreatePolicy(signal),
    staleTime: 60_000,
  })

  const blueprintsQuery = useQuery({
    queryKey: ['space-blueprints'],
    queryFn: ({ signal }) => spacesAPI.listSpaceBlueprints(signal),
    enabled: createOpen,
    staleTime: 60_000,
  })

  const spaces = spacesQuery.data?.items ?? []
  const teamSpaces = spaces.filter((s) => s.spaceKind !== 'personal' && !s.archived)
  const personalSpace = spaces.find((s) => s.spaceKind === 'personal') ?? null
  const archivedSpaces = spaces.filter((s) => Boolean(s.archived))

  useEffect(() => {
    setSpacesCache(spaces)
    if (!activeSpaceId && spaces.length > 0) {
      const preferred = teamSpaces[0] ?? spaces[0]
      if (preferred) setActiveSpaceId(preferred.spaceId)
    }
  }, [activeSpaceId, setActiveSpaceId, setSpacesCache, spaces, teamSpaces])

  const activeSpace: Space | null =
    spaces.find((s) => s.spaceId === activeSpaceId) ?? teamSpaces[0] ?? spaces[0] ?? null

  const canCreate = permCanCreate || Boolean(createPolicyQuery.data?.canCreateSpace)

  // Create Space dialog form state
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [slugTouched, setSlugTouched] = useState(false)
  const [description, setDescription] = useState('')
  const [blueprintId, setBlueprintId] = useState('')
  const [ownershipMode, setOwnershipMode] = useState<'department' | 'co_governed' | 'independent'>(
    'independent',
  )
  const [ownerTeamId, setOwnerTeamId] = useState('')
  const [coOwnerTeamIds, setCoOwnerTeamIds] = useState<string[]>([])
  const [ownerTeamMemberPreset, setOwnerTeamMemberPreset] = useState('')
  const [publicAccessPreset, setPublicAccessPreset] = useState('none')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [creating, setCreating] = useState(false)

  const policy = createPolicyQuery.data
  const managedTeams = policy?.managedTeams ?? []
  const canCoGovern =
    managedTeams.length > 1 &&
    (Boolean(policy?.isAdminWriter) || policy?.allowCrossDepartmentSpaces !== false)

  useEffect(() => {
    if (!createOpen) return
    setPublicAccessPreset(policy?.defaultPublicAccessPreset || 'none')
    if (managedTeams.length === 0) {
      setOwnershipMode('independent')
    } else if (ownershipMode === 'independent' && !ownerTeamId) {
      setOwnershipMode('department')
      setOwnerTeamId(managedTeams[0]?.teamId ?? '')
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [createOpen, policy?.defaultPublicAccessPreset, managedTeams.length])

  const handleSelectSpace = (space: Space) => {
    setActiveSpaceId(space.spaceId)
    router.push(space.spaceKind === 'personal' ? '/drive' : `/s/${space.spaceId}`)
    onSelect?.()
  }

  const handleCreateSpace = async (e: FormEvent) => {
    e.preventDefault()
    const cleanName = name.trim()
    const cleanSlug = (slug.trim() || slugifySpaceName(cleanName))
      .toLowerCase()
      .replace(/[^a-z0-9-]/g, '-')
    if (!cleanName || !cleanSlug) return
    setCreating(true)
    try {
      const effectiveOwnerTeamId =
        ownershipMode === 'department' || ownershipMode === 'co_governed'
          ? ownerTeamId || undefined
          : undefined
      const effectiveCoOwners =
        ownershipMode === 'co_governed'
          ? coOwnerTeamIds.filter((id) => id && id !== effectiveOwnerTeamId)
          : undefined
      const hasSteward =
        Boolean(effectiveOwnerTeamId) || (effectiveCoOwners?.length ?? 0) > 0

      const created = await spacesAPI.createSpace({
        name: cleanName,
        slug: cleanSlug,
        description: description.trim() || undefined,
        ownerTeamId: effectiveOwnerTeamId,
        coOwnerTeamIds: effectiveCoOwners && effectiveCoOwners.length > 0 ? effectiveCoOwners : undefined,
        ownerTeamMemberPreset:
          hasSteward && ownerTeamMemberPreset ? ownerTeamMemberPreset : undefined,
        publicAccessPreset:
          publicAccessPreset && publicAccessPreset !== 'none' ? publicAccessPreset : undefined,
        watermarkEnabled,
        blueprintId: blueprintId || undefined,
      })

      await queryClient.invalidateQueries({ queryKey: ['spaces'] })
      setActiveSpaceId(created.spaceId)
      setCreateOpen(false)
      setName('')
      setSlug('')
      setSlugTouched(false)
      setDescription('')
      setBlueprintId('')
      toast.success(t('space.created'))
      router.push(`/s/${created.spaceId}`)
      onSelect?.()
    } catch (err) {
      toast.error(mapApiError(err).message)
    } finally {
      setCreating(false)
    }
  }

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            data-testid="space-switcher-trigger"
            className="flex w-full items-center justify-between gap-2 rounded-lg border border-transparent bg-background/80 px-2.5 py-2 text-left text-sm font-medium shadow-2xs transition-colors hover:border-border hover:bg-background cursor-pointer"
          >
            <div className="flex min-w-0 items-center gap-2">
              {activeSpace?.spaceKind === 'personal' ? (
                <HardDrive className="size-4 shrink-0 text-primary" />
              ) : (
                <FolderKanban className="size-4 shrink-0 text-primary" />
              )}
              <span className="truncate">
                {activeSpace?.name || t('nav.selectSpace')}
              </span>
              {activeSpace?.watermarkEnabled && (
                <Shield className="size-3.5 shrink-0 text-amber-500" />
              )}
              {activeSpace?.governanceHealth &&
                activeSpace.governanceHealth.status !== 'healthy' && (
                  <AlertTriangle className="size-3.5 shrink-0 text-amber-500" />
                )}
            </div>
            <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
          </button>
        </DropdownMenuTrigger>

        <DropdownMenuContent align="start" className="w-64">
          {personalSpace && (
            <>
              <DropdownMenuLabel>{t('shell.quickLinks.personalSpace')}</DropdownMenuLabel>
              <DropdownMenuItem
                onClick={() => handleSelectSpace(personalSpace)}
                className="justify-between"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <HardDrive className="size-4 shrink-0 text-primary" />
                  <span className="truncate">{personalSpace.name}</span>
                </span>
                {activeSpace?.spaceId === personalSpace.spaceId && (
                  <Check className="size-3.5 shrink-0 text-primary" />
                )}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
            </>
          )}

          <DropdownMenuLabel>{t('shell.quickLinks.teamSpaces')}</DropdownMenuLabel>
          {teamSpaces.length === 0 ? (
            <div className="px-2.5 py-2 text-xs text-muted-foreground">{t('nav.noSpaces')}</div>
          ) : (
            teamSpaces.map((sp) => (
              <DropdownMenuItem
                key={sp.spaceId}
                onClick={() => handleSelectSpace(sp)}
                className="justify-between"
              >
                <span className="flex min-w-0 items-center gap-2">
                  <FolderKanban className="size-4 shrink-0 text-muted-foreground" />
                  <span className="truncate">{sp.name}</span>
                  {(sp.coOwnerTeamIds?.length ?? 0) > 0 && (
                    <Badge variant="secondary" className="px-1 py-0 text-[10px]">
                      {t('space.coGovernedShort')}
                    </Badge>
                  )}
                </span>
                {activeSpace?.spaceId === sp.spaceId && (
                  <Check className="size-3.5 shrink-0 text-primary" />
                )}
              </DropdownMenuItem>
            ))
          )}

          {showArchived && archivedSpaces.length > 0 && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuLabel>{t('shell.quickLinks.archivedSpaces')}</DropdownMenuLabel>
              {archivedSpaces.map((sp) => (
                <DropdownMenuItem
                  key={sp.spaceId}
                  onClick={() => handleSelectSpace(sp)}
                  className="justify-between opacity-70"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <Archive className="size-3.5 shrink-0" />
                    <span className="truncate">{sp.name}</span>
                  </span>
                </DropdownMenuItem>
              ))}
            </>
          )}

          <DropdownMenuSeparator />
          <DropdownMenuItem
            onSelect={(e) => {
              e.preventDefault()
              setShowArchived(!showArchived)
            }}
            className="text-xs text-muted-foreground"
          >
            <Archive className="size-3.5" />
            <span className="flex-1">{t('shell.quickLinks.showArchived')}</span>
            {showArchived && <Check className="size-3.5 text-primary" />}
          </DropdownMenuItem>

          {canCreate && (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onClick={() => setCreateOpen(true)}
                data-testid="space-switcher-create-btn"
                className="font-medium text-primary focus:text-primary"
              >
                <Plus className="size-4" />
                <span>{t('nav.createSpace')}</span>
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      {/* Create Space Dialog */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg" data-testid="create-space-dialog">
          <DialogHeader>
            <DialogTitle>{t('space.createTitle')}</DialogTitle>
          </DialogHeader>

          <form onSubmit={(e) => void handleCreateSpace(e)} className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="cs-name">{t('space.name')}</Label>
                <Input
                  id="cs-name"
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value)
                    if (!slugTouched) setSlug(slugifySpaceName(e.target.value))
                  }}
                  placeholder={t('space.namePlaceholder')}
                  required
                  data-testid="create-space-name-input"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="cs-slug">{t('space.slug')}</Label>
                <Input
                  id="cs-slug"
                  value={slug}
                  onChange={(e) => {
                    setSlugTouched(true)
                    setSlug(e.target.value)
                  }}
                  placeholder={t('space.slugPlaceholder')}
                  required
                  data-testid="create-space-slug-input"
                />
              </div>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="cs-desc">{t('space.description')}</Label>
              <Textarea
                id="cs-desc"
                rows={2}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder={t('space.descriptionPlaceholder')}
              />
            </div>

            {(blueprintsQuery.data?.length ?? 0) > 0 && (
              <div className="space-y-1.5">
                <Label htmlFor="cs-blueprint">{t('space.blueprintLabel')}</Label>
                <select
                  id="cs-blueprint"
                  value={blueprintId}
                  onChange={(e) => setBlueprintId(e.target.value)}
                  className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                >
                  <option value="">{t('space.blueprintBlank')}</option>
                  {(blueprintsQuery.data ?? []).map((bp) => (
                    <option key={bp.blueprintId} value={bp.blueprintId}>
                      {bp.name}
                    </option>
                  ))}
                </select>
              </div>
            )}

            {managedTeams.length > 0 && (
              <div className="space-y-2.5 rounded-lg border bg-muted/25 p-3">
                <Label className="text-xs font-semibold">{t('space.ownershipSectionTitle')}</Label>
                <div className="flex flex-wrap gap-2">
                  {(['department', ...(canCoGovern ? ['co_governed'] : []), 'independent'] as const).map(
                    (mode) => (
                      <Button
                        key={mode}
                        type="button"
                        size="sm"
                        variant={ownershipMode === mode ? 'default' : 'outline'}
                        onClick={() => setOwnershipMode(mode as 'department' | 'co_governed' | 'independent')}
                      >
                        {t(`space.ownershipModes.${mode}`)}
                      </Button>
                    ),
                  )}
                </div>

                {(ownershipMode === 'department' || ownershipMode === 'co_governed') && (
                  <div className="space-y-2">
                    <select
                      value={ownerTeamId}
                      onChange={(e) => setOwnerTeamId(e.target.value)}
                      className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
                    >
                      <option value="">{t('space.selectOwnerTeamPlaceholder')}</option>
                      {managedTeams.map((tm) => (
                        <option key={tm.teamId} value={tm.teamId}>
                          {tm.name}
                        </option>
                      ))}
                    </select>

                    {ownershipMode === 'co_governed' && (
                      <div className="space-y-1">
                        <p className="text-xs text-muted-foreground">{t('space.coOwnerTeamsLabel')}</p>
                        <div className="flex flex-wrap gap-2">
                          {managedTeams
                            .filter((tm) => tm.teamId !== ownerTeamId)
                            .map((tm) => {
                              const checked = coOwnerTeamIds.includes(tm.teamId)
                              return (
                                <label
                                  key={tm.teamId}
                                  className="flex cursor-pointer items-center gap-1.5 rounded-md border bg-background px-2 py-1 text-xs"
                                >
                                  <Checkbox
                                    checked={checked}
                                    onCheckedChange={(v) =>
                                      setCoOwnerTeamIds((prev) =>
                                        v ? [...prev, tm.teamId] : prev.filter((id) => id !== tm.teamId),
                                      )
                                    }
                                  />
                                  <span>{tm.name}</span>
                                </label>
                              )
                            })}
                        </div>
                      </div>
                    )}

                    <div className="space-y-1">
                      <Label className="text-xs">{t('space.ownerTeamMemberPresetLabel')}</Label>
                      <select
                        value={ownerTeamMemberPreset}
                        onChange={(e) => setOwnerTeamMemberPreset(e.target.value)}
                        className="flex h-8 w-full rounded-lg border border-input bg-background px-2.5 text-xs"
                      >
                        <option value="">{t('space.ownerTeamPresetDefault')}</option>
                        <option value="none">{t('space.ownerTeamPresetNone')}</option>
                        <option value="viewer">{t('space.publicAccessShort.viewer')}</option>
                        <option value="reader">{t('space.publicAccessShort.reader')}</option>
                        <option value="editor">{t('space.publicAccessShort.editor')}</option>
                      </select>
                    </div>
                  </div>
                )}

                {ownershipMode === 'independent' && (
                  <p className="text-xs text-muted-foreground">{t('space.independentRiskHint')}</p>
                )}
              </div>
            )}

            <div className="space-y-1.5">
              <Label htmlFor="cs-public">{t('space.publicAccessLabel')}</Label>
              <select
                id="cs-public"
                value={publicAccessPreset}
                onChange={(e) => setPublicAccessPreset(e.target.value)}
                className="flex h-9 w-full rounded-lg border border-input bg-background px-3 text-sm"
              >
                <option value="none">{t('space.publicAccess.none')}</option>
                <option value="viewer">{t('space.publicAccess.viewer')}</option>
                <option value="reader">{t('space.publicAccess.reader')}</option>
                <option value="editor">{t('space.publicAccess.editor')}</option>
              </select>
            </div>

            <div className="flex items-center justify-between rounded-lg border px-3 py-2.5">
              <Label htmlFor="cs-watermark" className="cursor-pointer text-sm">
                {t('space.watermarkEnabled')}
              </Label>
              <Switch
                id="cs-watermark"
                checked={watermarkEnabled}
                onCheckedChange={setWatermarkEnabled}
              />
            </div>

            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCreateOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button type="submit" disabled={creating || !name.trim()} data-testid="create-space-submit-btn">
                {creating && <Loader2 className="size-4 animate-spin" />}
                {t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
