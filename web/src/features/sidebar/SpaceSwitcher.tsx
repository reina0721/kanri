import { Button } from '@kanri/design-system/office'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@kanri/design-system/office'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@kanri/design-system/office'
import { Input } from '@kanri/design-system/office'
import { Label } from '@kanri/design-system/office'
import { Textarea } from '@kanri/design-system/office'
import { RetentionBadges } from '@/features/retention/RetentionBadges'
import { useSpaceRetentionStatus } from '@/features/retention/useSpaceRetentionStatus'
import * as spacesAPI from '@/lib/api/spaces'
import * as templatesAPI from '@/lib/api/templates'
import { mapApiError } from '@/lib/api/errors'
import type { SpaceBlueprint } from '@kanri/contracts-sdk'
import { hasCapability } from '@/lib/capabilities'
import { useDrawersStore } from '@/stores/drawers'
import { useSessionStore } from '@/stores/session'
import { useSpacesStore } from '@/stores/spaces'
import {
  Archive,
  Check,
  ChevronsUpDown,
  FolderKanban,
  Home,
  Layers,
  Plus,
  Settings,
  Shield,
  ShieldCheck,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'

export function SpaceSwitcher() {
  const { t } = useTranslation('kanri')
  const spaces = useSpacesStore((s) => s.spaces)
  const activeSpaceId = useSpacesStore((s) => s.activeSpaceId)
  const showArchived = useSpacesStore((s) => s.showArchived)
  const setShowArchived = useSpacesStore((s) => s.setShowArchived)
  const setActiveSpaceId = useSpacesStore((s) => s.setActiveSpaceId)
  const upsertSpace = useSpacesStore((s) => s.upsertSpace)
  const openAcl = useDrawersStore((s) => s.openAcl)
  const createPolicy = useSpacesStore((s) => s.createPolicy)
  const sessionCanCreate = useSessionStore((s) => s.canCreateSpace())
  const canCreateSpace = sessionCanCreate || Boolean(createPolicy?.canCreateSpace)
  const navigate = useNavigate()

  const activeSpace = spaces.find((s) => s.spaceId === activeSpaceId) ?? spaces[0] ?? null
  const retention = useSpaceRetentionStatus(activeSpace?.spaceId)

  const [createOpen, setCreateOpen] = useState(false)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [ownershipMode, setOwnershipMode] = useState<'department' | 'co_governed' | 'independent'>(
    'independent',
  )
  const [ownerTeamId, setOwnerTeamId] = useState('')
  const [coOwnerTeamIds, setCoOwnerTeamIds] = useState<string[]>([])
  const [ownerTeamMemberPreset, setOwnerTeamMemberPreset] = useState('')
  const [publicAccessPreset, setPublicAccessPreset] = useState('none')
  const [watermarkEnabled, setWatermarkEnabled] = useState(false)
  const [blueprints, setBlueprints] = useState<SpaceBlueprint[]>([])
  const [blueprintId, setBlueprintId] = useState('')
  const [creating, setCreating] = useState(false)
  const managedTeams = createPolicy?.managedTeams ?? []
  const canCoGovern =
    managedTeams.length > 1 &&
    (Boolean(createPolicy?.isAdminWriter) || createPolicy?.allowCrossDepartmentSpaces !== false)

  useEffect(() => {
    if (!createOpen) return
    setPublicAccessPreset(createPolicy?.defaultPublicAccessPreset || 'none')
    if (managedTeams.length === 0) {
      setOwnershipMode('independent')
    } else if (ownershipMode === 'independent' && !ownerTeamId && coOwnerTeamIds.length === 0) {
      setOwnershipMode('department')
    }
    const ctrl = new AbortController()
    templatesAPI
      .listSpaceBlueprints(ctrl.signal)
      .then((list) => {
        if (!ctrl.signal.aborted) setBlueprints(list)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setBlueprints([])
      })
    return () => ctrl.abort()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [createOpen, createPolicy?.defaultPublicAccessPreset, managedTeams.length])

  const handleSelectSpace = (spaceId: string) => {
    setActiveSpaceId(spaceId)
    navigate(`/s/${spaceId}`)
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim() || !slug.trim()) return
    setCreating(true)
    try {
      const effectiveOwnerTeamId =
        ownershipMode === 'department' || ownershipMode === 'co_governed'
          ? ownerTeamId || undefined
          : undefined
      const effectiveCoOwnerIds =
        ownershipMode === 'co_governed'
          ? coOwnerTeamIds.filter((id) => id && id !== effectiveOwnerTeamId)
          : undefined
      const hasSteward =
        Boolean(effectiveOwnerTeamId) || (effectiveCoOwnerIds?.length ?? 0) > 0

      const created = await spacesAPI.createSpace({
        name: name.trim(),
        slug: slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-'),
        description: description.trim() || undefined,
        ownerTeamId: effectiveOwnerTeamId,
        coOwnerTeamIds:
          effectiveCoOwnerIds && effectiveCoOwnerIds.length > 0 ? effectiveCoOwnerIds : undefined,
        ownerTeamMemberPreset:
          hasSteward && ownerTeamMemberPreset ? ownerTeamMemberPreset : undefined,
        publicAccessPreset: publicAccessPreset && publicAccessPreset !== 'none'
          ? publicAccessPreset
          : undefined,
        watermarkEnabled,
        blueprintId: blueprintId || undefined,
      })
      upsertSpace(created)
      setActiveSpaceId(created.spaceId)
      setCreateOpen(false)
      setName('')
      setSlug('')
      setDescription('')
      setOwnerTeamId('')
      setCoOwnerTeamIds([])
      setOwnerTeamMemberPreset('')
      setPublicAccessPreset(createPolicy?.defaultPublicAccessPreset || 'none')
      setWatermarkEnabled(false)
      setBlueprintId('')
      toast.success(t('space.created'))
      navigate(`/s/${created.spaceId}`)
    } catch (err) {
      toast.error(mapApiError(err, t('common.unknownError')).message)
    } finally {
      setCreating(false)
    }
  }

  return (
    <div className="border-b px-2.5 py-2.5">
      <div className="flex items-center gap-1">
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="outline"
              className="h-9 min-w-0 flex-1 justify-between px-2 text-left font-medium"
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
                <div className="flex min-w-0 flex-col">
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span className="truncate">{space.name}</span>
                    {space.archivedAt && (
                      <span className="shrink-0 rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground">
                        {t('spaceSettings.archivedBadge')}
                      </span>
                    )}
                    {space.watermarkEnabled && (
                      <ShieldCheck className="size-3.5 shrink-0 text-amber-600" />
                    )}
                  </div>
                  {(space.ownerTeamName ||
                    (space.coOwnerTeamNames?.length ?? 0) > 0 ||
                    (space.publicAccessLevel && space.publicAccessLevel !== 'none')) && (
                    <div className="flex flex-wrap items-center gap-1 text-[10px] text-muted-foreground">
                      {space.ownerTeamName && (
                        <span className="truncate max-w-[120px]">{space.ownerTeamName}</span>
                      )}
                      {(space.coOwnerTeamNames?.length ?? 0) > 0 && (
                        <span className="rounded bg-primary/10 px-1 text-primary">
                          +{space.coOwnerTeamNames!.length} {t('space.coGovernedShort')}
                        </span>
                      )}
                      {space.publicAccessLevel && space.publicAccessLevel !== 'none' && (
                        <span className="rounded bg-emerald-500/15 px-1 text-emerald-700 dark:text-emerald-300">
                          {t(`space.publicAccessShort.${space.publicAccessLevel}`, {
                            defaultValue: t('space.publicAccessShort.viewer'),
                          })}
                        </span>
                      )}
                    </div>
                  )}
                </div>
                {activeSpace?.spaceId === space.spaceId && (
                  <Check className="size-3.5 shrink-0 text-primary" />
                )}
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={(e) => {
                e.preventDefault()
                void setShowArchived(!showArchived)
              }}
              className="cursor-pointer justify-between gap-2 text-xs text-muted-foreground"
              data-testid="toggle-archived-spaces"
            >
              <span className="flex items-center gap-2">
                <Archive className="size-3.5" />
                <span>{t('spaceSettings.showArchivedToggle')}</span>
              </span>
              {showArchived && <Check className="size-3.5 text-primary" />}
            </DropdownMenuItem>
            {canCreateSpace && (
              <DropdownMenuItem
                onClick={() => setCreateOpen(true)}
                className="cursor-pointer gap-2 text-primary"
                data-testid="create-space-trigger"
              >
                <Plus className="size-4" />
                <span>{t('nav.createSpace')}</span>
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>

        {activeSpace && hasCapability(activeSpace.effectiveCapabilities, 'manage_acl') && (
          <>
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 shrink-0"
              title={t('nav.spaceSettings')}
              onClick={() => navigate(`/s/${activeSpace.spaceId}/settings`)}
              data-testid="space-settings-button"
            >
              <Settings className="size-4" />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 shrink-0"
              title={t('nav.spaceAcl')}
              onClick={() => openAcl(activeSpace.spaceId, null)}
              data-testid="space-acl-button"
            >
              <Shield className="size-4" />
            </Button>
          </>
        )}
      </div>

      {(activeSpace?.watermarkEnabled || retention.hasLegalHold || retention.hasWorm) && (
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
          {activeSpace?.watermarkEnabled && (
            <div className="flex items-center gap-1 text-[11px] text-amber-700 dark:text-amber-300">
              <ShieldCheck className="size-3" />
              <span>{t('space.watermarkBadge')}</span>
            </div>
          )}
          <RetentionBadges status={retention.status} compact />
        </div>
      )}

      {canCreateSpace && (
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-lg max-h-[90vh] overflow-y-auto">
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
            {managedTeams.length > 0 && (
              <div className="space-y-3 rounded-lg border bg-muted/20 p-3">
                <div className="space-y-1.5">
                  <Label className="text-xs font-medium">{t('space.ownershipSectionTitle')}</Label>
                  <div className="grid grid-cols-3 gap-1">
                    {(
                      [
                        { id: 'department', label: t('space.ownershipModes.department'), show: true },
                        {
                          id: 'co_governed',
                          label: t('space.ownershipModes.co_governed'),
                          show: canCoGovern,
                        },
                        { id: 'independent', label: t('space.ownershipModes.independent'), show: true },
                      ] as const
                    )
                      .filter((m) => m.show)
                      .map((m) => (
                        <button
                          key={m.id}
                          type="button"
                          onClick={() => setOwnershipMode(m.id)}
                          data-testid={`space-ownership-mode-${m.id}`}
                          className={`rounded-md border px-2 py-1.5 text-xs font-medium transition-colors ${
                            ownershipMode === m.id
                              ? 'border-primary bg-primary text-primary-foreground'
                              : 'border-input bg-background text-muted-foreground hover:text-foreground'
                          }`}
                        >
                          {m.label}
                        </button>
                      ))}
                  </div>
                </div>

                {(ownershipMode === 'department' || ownershipMode === 'co_governed') && (
                  <div className="space-y-1">
                    <Label htmlFor="space-owner-team" className="text-xs">
                      {t('space.ownerTeamLabel')}
                    </Label>
                    <select
                      id="space-owner-team"
                      value={ownerTeamId}
                      onChange={(e) => setOwnerTeamId(e.target.value)}
                      className="h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                      data-testid="space-owner-team-select"
                    >
                      <option value="">{t('space.selectOwnerTeamPlaceholder')}</option>
                      {managedTeams.map((tm) => (
                        <option key={tm.teamId} value={tm.teamId}>
                          {tm.name}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                {ownershipMode === 'co_governed' && (
                  <div className="space-y-1.5">
                    <Label className="text-xs">{t('space.coOwnerTeamsLabel')}</Label>
                    <div
                      className="max-h-32 space-y-1 overflow-y-auto rounded-md border bg-background p-2"
                      data-testid="space-co-owner-teams-list"
                    >
                      {managedTeams
                        .filter((tm) => tm.teamId !== ownerTeamId)
                        .map((tm) => {
                          const checked = coOwnerTeamIds.includes(tm.teamId)
                          return (
                            <label
                              key={tm.teamId}
                              className="flex cursor-pointer items-center gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/50"
                            >
                              <input
                                type="checkbox"
                                checked={checked}
                                onChange={() =>
                                  setCoOwnerTeamIds((prev) =>
                                    checked
                                      ? prev.filter((id) => id !== tm.teamId)
                                      : [...prev, tm.teamId],
                                  )
                                }
                                data-testid={`space-co-owner-team-${tm.teamId}`}
                                className="h-3.5 w-3.5 rounded border-input accent-primary"
                              />
                              <span className="truncate">{tm.name}</span>
                            </label>
                          )
                        })}
                    </div>
                    <p className="text-[11px] text-muted-foreground">
                      {t('space.coOwnerTeamsHint')}
                    </p>
                  </div>
                )}

                {ownershipMode === 'independent' && (
                  <p className="text-[11px] text-amber-700 dark:text-amber-300">
                    {t('space.independentRiskHint')}
                  </p>
                )}

                {((ownershipMode === 'department' && ownerTeamId) ||
                  (ownershipMode === 'co_governed' &&
                    (ownerTeamId || coOwnerTeamIds.length > 0))) && (
                  <div className="space-y-1">
                    <Label htmlFor="space-owner-preset" className="text-xs">
                      {t('space.ownerTeamMemberPresetLabel')}
                    </Label>
                    <select
                      id="space-owner-preset"
                      value={ownerTeamMemberPreset}
                      onChange={(e) => setOwnerTeamMemberPreset(e.target.value)}
                      className="h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                      data-testid="space-owner-team-preset-select"
                    >
                      <option value="">{t('space.ownerTeamPresetDefault')}</option>
                      <option value="editor">{t('acl.presets.editor')}</option>
                      <option value="sync_editor">{t('acl.presets.sync_editor')}</option>
                      <option value="contributor_append">{t('acl.presets.contributor_append')}</option>
                      <option value="reader">{t('acl.presets.reader')}</option>
                      <option value="viewer">{t('acl.presets.viewer')}</option>
                      <option value="none">{t('space.ownerTeamPresetNone')}</option>
                    </select>
                  </div>
                )}
              </div>
            )}

            <div className="space-y-1.5 rounded-lg border bg-muted/10 p-3">
              <Label htmlFor="space-public-access" className="text-xs font-medium">
                {t('space.publicAccessLabel')}
              </Label>
              <select
                id="space-public-access"
                value={publicAccessPreset}
                onChange={(e) => setPublicAccessPreset(e.target.value)}
                className="h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs"
                data-testid="space-public-access-select"
              >
                <option value="none">{t('space.publicAccess.none')}</option>
                <option value="viewer">{t('space.publicAccess.viewer')}</option>
                <option value="reader">{t('space.publicAccess.reader')}</option>
              </select>
              <p className="text-[11px] text-muted-foreground">{t('space.publicAccessHint')}</p>
            </div>
            {blueprints.length > 0 && (
              <div className="space-y-1.5">
                <Label htmlFor="space-blueprint" className="flex items-center gap-1.5">
                  <Layers className="size-3.5 text-primary" />
                  <span>{t('space.blueprintLabel')}</span>
                </Label>
                <select
                  id="space-blueprint"
                  value={blueprintId}
                  onChange={(e) => {
                    const nextId = e.target.value
                    setBlueprintId(nextId)
                    const chosen = blueprints.find((b) => b.blueprintId === nextId)
                    if (chosen?.defaultWatermarkEnabled) {
                      setWatermarkEnabled(true)
                    }
                  }}
                  className="h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm"
                  data-testid="space-blueprint-select"
                >
                  <option value="">{t('space.blueprintBlank')}</option>
                  {blueprints.map((bp) => (
                    <option key={bp.blueprintId} value={bp.blueprintId}>
                      {bp.name}
                    </option>
                  ))}
                </select>
                {blueprintId && (() => {
                  const chosen = blueprints.find((b) => b.blueprintId === blueprintId)
                  if (!chosen) return null
                  return (
                    <div
                      className="rounded-lg border bg-muted/30 p-2.5 text-xs text-muted-foreground space-y-1"
                      data-testid="space-blueprint-summary"
                    >
                      {chosen.description && <p className="text-foreground">{chosen.description}</p>}
                      <p>
                        {t('space.blueprintSeedCounts', {
                          folders: chosen.folders?.length ?? 0,
                          docs: chosen.seedDocs?.length ?? 0,
                        })}
                      </p>
                    </div>
                  )
                })()}
              </div>
            )}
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
      )}
    </div>
  )
}
