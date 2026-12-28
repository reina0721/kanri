import { useCallback, useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertTriangle,
  ChevronLeft,
  ChevronRight,
  Crown,
  ExternalLink,
  Loader2,
  Pencil,
  Plus,
  Search,
  Shield,
  Trash2,
  UserPlus,
  Users,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { capabilityLabel, effectLabel } from '@/lib/acl-i18n'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminTeamOptions, fetchAdminUserOptions } from '@/lib/entity-pickers'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { AccessModelBanner } from '@/components/access-model-banner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner } from '@/components/query-error-state'
import { RemoteEntityCombobox, RemoteMultiSelect } from '@/components/remote-entity-combobox'
import { TeamRbacTab } from './team-rbac-tab'
import { TeamTree, type OrderedTeamNode } from './team-tree'

const MEMBER_ROLES = ['member', 'manager', 'owner'] as const

type TeamTab = 'members' | 'rbac' | 'reporting' | 'acl'

interface TeamsPageProps {
  initialTeamId?: string
  initialTab?: TeamTab
  onUrlStateChange?: (patch: { teamId?: string; tab?: TeamTab }) => void
}

function formatMemberPrimaryName(m: adminAPI.TeamMember, fallbackLabel?: string): string {
  if (m.nickname && m.username) return `${m.nickname} (@${m.username})`
  if (m.nickname) return m.nickname
  if (m.username) return `@${m.username}`
  if (m.email) return m.email
  return fallbackLabel || m.accountId
}

export function TeamsPage({ initialTeamId, initialTab, onUrlStateChange }: TeamsPageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const canWrite = useAuthStore((s) => s.hasPermission('admin.teams.write'))

  const [selectedTeamId, setSelectedTeamIdState] = useState<string | null>(initialTeamId ?? null)
  const [activeTab, setActiveTabState] = useState<TeamTab>(initialTab ?? 'members')
  const [treeSearch, setTreeSearch] = useState('')
  const [collapsedIds, setCollapsedIds] = useState<Set<string>>(() => new Set())

  const [memberSearch, setMemberSearch] = useState('')
  const debouncedMemberSearch = useDebouncedValue(memberSearch.trim(), 300)
  const [includeSubteams, setIncludeSubteams] = useState(false)
  const [memberPage, setMemberPage] = useState(1)
  const memberPageSize = 20

  const [formOpen, setFormOpen] = useState(false)
  const [editingTeam, setEditingTeam] = useState<adminAPI.Team | null>(null)
  const [name, setName] = useState('')
  const [slug, setSlug] = useState('')
  const [description, setDescription] = useState('')
  const [kind, setKind] = useState<adminAPI.TeamKind>('department')
  const [parentTeamId, setParentTeamId] = useState('')
  const [parentTeamLabel, setParentTeamLabel] = useState('')
  const [leadAccountId, setLeadAccountId] = useState('')
  const [leadAccountLabel, setLeadAccountLabel] = useState('')

  // Quick lead edit inside Reporting tab
  const [reportingLeadId, setReportingLeadId] = useState('')
  const [reportingLeadLabel, setReportingLeadLabel] = useState('')

  const [addAccountId, setAddAccountId] = useState('')
  const [addAccountLabel, setAddAccountLabel] = useState('')
  const [addRole, setAddRole] = useState<string>('member')
  const [userLabelsById, setUserLabelsById] = useState<Record<string, string>>({})

  const [batchAddOpen, setBatchAddOpen] = useState(false)
  const [batchAddIds, setBatchAddIds] = useState<string[]>([])
  const [batchAddRole, setBatchAddRole] = useState<string>('member')
  const [selectedMemberIds, setSelectedMemberIds] = useState<string[]>([])

  const [deleteTeamTarget, setDeleteTeamTarget] = useState<adminAPI.Team | null>(null)
  const [removeMemberTarget, setRemoveMemberTarget] = useState<adminAPI.TeamMember | null>(null)
  const [removingSingle, setRemovingSingle] = useState(false)
  const [confirmBatchRemove, setConfirmBatchRemove] = useState(false)

  const setSelectedTeamId = (id: string | null) => {
    setSelectedTeamIdState(id)
    onUrlStateChange?.({ teamId: id || undefined })
  }

  const setActiveTab = (tab: TeamTab) => {
    setActiveTabState(tab)
    onUrlStateChange?.({ tab })
  }

  const teamsQ = useQuery({
    queryKey: ['admin-teams'],
    queryFn: async () => {
      const all: adminAPI.Team[] = []
      let p = 1
      for (;;) {
        const res = await adminAPI.listTeamsPaged({ page: p, pageSize: 50 })
        all.push(...res.items)
        const hasMore = Boolean(
          res.page?.hasMore ??
            (res.page ? res.page.page * res.page.pageSize < res.page.total : false),
        )
        if (!hasMore || res.items.length === 0) break
        p += 1
      }
      return all
    },
  })

  const membersQ = useQuery({
    queryKey: [
      'team-members',
      selectedTeamId,
      debouncedMemberSearch,
      includeSubteams,
      memberPage,
      memberPageSize,
    ],
    queryFn: () =>
      adminAPI.listTeamMembersPaged(selectedTeamId!, {
        q: debouncedMemberSearch || undefined,
        includeSubteams,
        page: memberPage,
        pageSize: memberPageSize,
      }),
    enabled: Boolean(selectedTeamId) && (activeTab === 'members' || activeTab === 'reporting'),
    placeholderData: keepPreviousData,
  })

  const aclSummaryQ = useQuery({
    queryKey: ['team-acl-summary', selectedTeamId],
    queryFn: () => adminAPI.getTeamACLSummary(selectedTeamId!),
    enabled: Boolean(selectedTeamId) && activeTab === 'acl',
  })

  const teamOwnedSpacesQ = useQuery({
    queryKey: ['team-owned-spaces', selectedTeamId],
    queryFn: () =>
      adminAPI.adminListSpacesPaged({
        ownerTeamId: selectedTeamId!,
        status: 'all',
        page: 1,
        pageSize: 50,
      }),
    enabled: Boolean(selectedTeamId) && activeTab === 'acl',
  })

  const deleteImpactQ = useQuery({
    queryKey: ['team-delete-impact', deleteTeamTarget?.teamId],
    queryFn: () => adminAPI.getTeamDeleteImpact(deleteTeamTarget!.teamId),
    enabled: Boolean(deleteTeamTarget),
  })

  const saveTeamMut = useMutation({
    mutationFn: async () => {
      const normalizedSlug = slug.trim().toLowerCase().replace(/[^a-z0-9-]/g, '-')
      if (editingTeam) {
        return adminAPI.updateTeam(editingTeam.teamId, {
          name: name.trim(),
          slug: normalizedSlug,
          description: description.trim(),
          kind,
          parentTeamId,
          leadAccountId,
        })
      }
      return adminAPI.createTeam({
        name: name.trim(),
        slug: normalizedSlug,
        description: description.trim() || undefined,
        kind,
        parentTeamId: parentTeamId || undefined,
        leadAccountId: leadAccountId || undefined,
      })
    },
    onSuccess: (saved) => {
      toast.success(t('common.success'))
      setFormOpen(false)
      setSelectedTeamId(saved.teamId)
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const saveLeadMut = useMutation({
    mutationFn: (nextLeadId: string) =>
      adminAPI.updateTeam(selectedTeamId!, { leadAccountId: nextLeadId }),
    onSuccess: () => {
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteTeamMut = useMutation({
    mutationFn: (teamId: string) => adminAPI.deleteTeam(teamId),
    onSuccess: (_, deletedId) => {
      toast.success(t('common.success'))
      if (selectedTeamId === deletedId) setSelectedTeamId(null)
      setDeleteTeamTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-dashboard-summary'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['rbac-team-bindings'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const batchMut = useMutation({
    mutationFn: (payload: { add?: { accountId: string; role?: string }[]; remove?: string[] }) =>
      adminAPI.batchMutateTeamMembers(selectedTeamId!, payload),
    onSuccess: (res) => {
      toast.success(t('teams.batchDone', { added: res.added, removed: res.removed }))
      setBatchAddOpen(false)
      setBatchAddIds([])
      setSelectedMemberIds([])
      setConfirmBatchRemove(false)
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const teams = useMemo(() => teamsQ.data ?? [], [teamsQ.data])
  const teamsById = useMemo(
    () => Object.fromEntries(teams.map((tm) => [tm.teamId, tm])),
    [teams],
  )
  const members = useMemo(() => membersQ.data?.items ?? [], [membersQ.data?.items])
  const memberPageMeta = membersQ.data?.page
  const selectedTeam = teams.find((tm) => tm.teamId === selectedTeamId) ?? null

  const visibleTreeNodes = useMemo<OrderedTeamNode[]>(() => {
    const teamIdSet = new Set(teams.map((tm) => tm.teamId))
    const byParent = new Map<string, adminAPI.Team[]>()
    for (const tm of teams) {
      // Only treat missing/non-existent parent references as true roots so collapsed descendants
      // are never misclassified as orphans and promoted back to depth 0.
      const key = tm.parentTeamId && teamIdSet.has(tm.parentTeamId) ? tm.parentTeamId : ''
      const arr = byParent.get(key) ?? []
      arr.push(tm)
      byParent.set(key, arr)
    }

    const q = treeSearch.trim().toLowerCase()
    const matchingIds = new Set<string>()
    if (q) {
      for (const tm of teams) {
        if (
          tm.name.toLowerCase().includes(q) ||
          tm.slug.toLowerCase().includes(q) ||
          (tm.description || '').toLowerCase().includes(q)
        ) {
          matchingIds.add(tm.teamId)
          for (const anc of tm.ancestorTeamIds ?? []) {
            matchingIds.add(anc)
          }
        }
      }
    }

    const out: OrderedTeamNode[] = []
    const visited = new Set<string>()
    const walk = (parentId: string, depth: number) => {
      for (const child of byParent.get(parentId) ?? []) {
        if (visited.has(child.teamId)) continue
        if (q && !matchingIds.has(child.teamId)) continue
        visited.add(child.teamId)
        const children = byParent.get(child.teamId) ?? []
        const hasChildren = q
          ? children.some((c) => matchingIds.has(c.teamId))
          : children.length > 0
        out.push({ team: child, depth, hasChildren })
        if (q || !collapsedIds.has(child.teamId)) {
          walk(child.teamId, depth + 1)
        }
      }
    }
    walk('', 0)
    // Rescue only genuinely unreachable cyclic components (never descendants hidden by collapsedIds).
    const hiddenByCollapse = new Set<string>()
    const markHidden = (parentId: string) => {
      for (const child of byParent.get(parentId) ?? []) {
        if (hiddenByCollapse.has(child.teamId)) continue
        hiddenByCollapse.add(child.teamId)
        markHidden(child.teamId)
      }
    }
    if (!q) {
      for (const cid of collapsedIds) {
        markHidden(cid)
      }
    }
    for (const tm of teams) {
      if (visited.has(tm.teamId) || hiddenByCollapse.has(tm.teamId)) continue
      if (q && !matchingIds.has(tm.teamId)) continue
      visited.add(tm.teamId)
      const children = byParent.get(tm.teamId) ?? []
      out.push({ team: tm, depth: 0, hasChildren: children.length > 0 })
      if (q || !collapsedIds.has(tm.teamId)) {
        walk(tm.teamId, 1)
      }
    }
    return out
  }, [teams, treeSearch, collapsedIds])

  const fetchEligibleParentTeamOptions = useCallback(
    async (params: { q: string; page: number; pageSize: number }) => {
      const res = await fetchAdminTeamOptions(params)
      if (!editingTeam) return res
      const blockedIds = new Set(
        teams
          .filter(
            (tm) =>
              tm.teamId === editingTeam.teamId ||
              (tm.ancestorTeamIds ?? []).includes(editingTeam.teamId),
          )
          .map((tm) => tm.teamId),
      )
      return {
        ...res,
        items: res.items.filter((opt) => !blockedIds.has(opt.value)),
      }
    },
    [editingTeam, teams],
  )

  const openCreate = () => {
    setEditingTeam(null)
    setName('')
    setSlug('')
    setDescription('')
    setKind('department')
    setParentTeamId('')
    setParentTeamLabel('')
    setLeadAccountId('')
    setLeadAccountLabel('')
    setFormOpen(true)
  }

  const openEdit = (tm: adminAPI.Team) => {
    setEditingTeam(tm)
    setName(tm.name)
    setSlug(tm.slug)
    setDescription(tm.description || '')
    setKind(tm.kind)
    setParentTeamId(tm.parentTeamId || '')
    setParentTeamLabel(tm.parentTeamId ? teamsById[tm.parentTeamId]?.name || tm.parentTeamId : '')
    setLeadAccountId(tm.leadAccountId || '')
    setLeadAccountLabel(tm.leadAccountId ? userLabelsById[tm.leadAccountId] || tm.leadAccountId : '')
    setFormOpen(true)
  }

  const handleReparent = async (teamId: string, newParentTeamId: string) => {
    if (newParentTeamId) {
      const target = teams.find((tm) => tm.teamId === newParentTeamId)
      if (target && (target.ancestorTeamIds ?? []).includes(teamId)) {
        toast.error(t('teams.cycleError'))
        return
      }
    }
    try {
      await adminAPI.updateTeam(teamId, { parentTeamId: newParentTeamId })
      toast.success(t('teams.reparentSuccess'))
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleAddMember = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!selectedTeamId || !addAccountId) return
    try {
      await adminAPI.upsertTeamMember(selectedTeamId, addAccountId, addRole)
      toast.success(t('common.success'))
      setAddAccountId('')
      setAddAccountLabel('')
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleRoleChange = async (accountId: string, nextRole: string) => {
    if (!selectedTeamId) return
    try {
      await adminAPI.upsertTeamMember(selectedTeamId, accountId, nextRole)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    }
  }

  const handleConfirmRemoveMember = async () => {
    if (!selectedTeamId || !removeMemberTarget) return
    setRemovingSingle(true)
    try {
      await adminAPI.removeTeamMember(selectedTeamId, removeMemberTarget.accountId)
      toast.success(t('common.success'))
      setSelectedMemberIds((prev) => prev.filter((id) => id !== removeMemberTarget.accountId))
      setRemoveMemberTarget(null)
      void qc.invalidateQueries({ queryKey: ['team-members', selectedTeamId] })
      void qc.invalidateQueries({ queryKey: ['admin-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-user-teams'] })
      void qc.invalidateQueries({ queryKey: ['admin-storage-usage-depts'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setRemovingSingle(false)
    }
  }

  const toggleCollapse = (teamId: string) => {
    setCollapsedIds((prev) => {
      const next = new Set(prev)
      if (next.has(teamId)) next.delete(teamId)
      else next.add(teamId)
      return next
    })
  }

  const collapseAll = () => {
    const parentIds = new Set<string>()
    for (const tm of teams) {
      if (tm.parentTeamId) parentIds.add(tm.parentTeamId)
    }
    setCollapsedIds(parentIds)
  }

  const kindLabel = (k: adminAPI.TeamKind) =>
    k === 'organization'
      ? t('teams.organization')
      : k === 'department'
        ? t('teams.department')
        : t('teams.group')

  const leadMember = selectedTeam?.leadAccountId
    ? members.find((m) => m.accountId === selectedTeam.leadAccountId)
    : undefined

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div className='flex flex-wrap items-center justify-between gap-4'>
          <div>
            <h1 className='text-2xl font-bold tracking-tight'>{t('teams.title')}</h1>
            <p className='text-sm text-muted-foreground'>{t('teams.subtitle')}</p>
          </div>
          {canWrite && (
            <Button onClick={openCreate} className='gap-1.5' data-testid='teams-create-btn'>
              <Plus className='size-4' />
              <span>{t('teams.createTeam')}</span>
            </Button>
          )}
        </div>

        <AccessModelBanner active='teams' />

        <div className='grid gap-4 lg:grid-cols-12'>
          <Card className='lg:col-span-5'>
            <CardHeader className='space-y-2 pb-3'>
              <div className='flex items-center justify-between gap-2'>
                <div>
                  <CardTitle className='text-base'>{t('teams.title')}</CardTitle>
                  <CardDescription className='text-xs'>{t('teams.treeCardDesc')}</CardDescription>
                </div>
                {teams.length > 0 && (
                  <div className='flex items-center gap-1'>
                    <Button
                      size='sm'
                      variant='ghost'
                      className='h-7 px-2 text-[11px]'
                      onClick={() => setCollapsedIds(new Set())}
                    >
                      {t('teams.expandAll')}
                    </Button>
                    <Button
                      size='sm'
                      variant='ghost'
                      className='h-7 px-2 text-[11px]'
                      onClick={collapseAll}
                    >
                      {t('teams.collapseAll')}
                    </Button>
                  </div>
                )}
              </div>
              <div className='relative'>
                <Search className='pointer-events-none absolute left-2.5 top-2 size-3.5 text-muted-foreground' />
                <Input
                  value={treeSearch}
                  onChange={(e) => setTreeSearch(e.target.value)}
                  placeholder={t('teams.searchTreePlaceholder')}
                  className='h-8 pl-8 text-xs'
                  data-testid='teams-tree-search'
                />
              </div>
            </CardHeader>
            <CardContent>
              {teamsQ.isError ? (
                <QueryErrorBanner
                  error={teamsQ.error}
                  onRetry={() => void teamsQ.refetch()}
                  isRetrying={teamsQ.isFetching}
                  testId='teams-tree-error'
                />
              ) : visibleTreeNodes.length === 0 ? (
                <p className='py-8 text-center text-sm text-muted-foreground'>
                  {teamsQ.isLoading ? t('common.loading') : t('common.empty')}
                </p>
              ) : (
                <TeamTree
                  nodes={visibleTreeNodes}
                  collapsedIds={collapsedIds}
                  onToggleCollapse={toggleCollapse}
                  selectedTeamId={selectedTeamId}
                  canWrite={canWrite}
                  onSelect={(id) => {
                    setSelectedTeamId(id)
                    setSelectedMemberIds([])
                    setMemberSearch('')
                    setMemberPage(1)
                    const tm = teamsById[id]
                    setReportingLeadId(tm?.leadAccountId || '')
                    setReportingLeadLabel(
                      tm?.leadAccountId ? userLabelsById[tm.leadAccountId] || tm.leadAccountId : '',
                    )
                  }}
                  onEdit={openEdit}
                  onDelete={setDeleteTeamTarget}
                  onReparent={(tid, pid) => void handleReparent(tid, pid)}
                />
              )}
            </CardContent>
          </Card>

          <Card className='lg:col-span-7'>
            <CardHeader className='pb-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div>
                  <CardTitle className='text-base'>
                    {selectedTeam ? selectedTeam.name : t('teams.members')}
                  </CardTitle>
                  {selectedTeam && (
                    <CardDescription className='mt-0.5 flex flex-wrap items-center gap-2 text-xs'>
                      <span className='font-mono'>/{selectedTeam.slug}</span>
                      <Badge
                        variant='outline'
                        className='text-[10px]'
                        data-testid='team-detail-kind-badge'
                      >
                        {kindLabel(selectedTeam.kind)}
                      </Badge>
                      {selectedTeam.leadAccountId && (
                        <Badge variant='secondary' className='gap-1 text-[10px]'>
                          <Crown className='size-3 text-amber-500' />
                          <span>
                            {leadMember
                              ? formatMemberPrimaryName(leadMember)
                              : selectedTeam.leadAccountId}
                          </span>
                        </Badge>
                      )}
                      {selectedTeam.description && <span>{selectedTeam.description}</span>}
                    </CardDescription>
                  )}
                </div>
                {selectedTeam && canWrite && (
                  <div className='flex items-center gap-1.5'>
                    <Button size='sm' variant='outline' onClick={() => openEdit(selectedTeam)}>
                      <Pencil className='mr-1.5 size-3.5' />
                      {t('common.edit')}
                    </Button>
                    {activeTab === 'members' && (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => {
                          setBatchAddIds([])
                          setBatchAddOpen(true)
                        }}
                        data-testid='team-batch-add-btn'
                      >
                        <Users className='mr-1.5 size-3.5' />
                        {t('teams.batchAddBtn')}
                      </Button>
                    )}
                  </div>
                )}
              </div>
            </CardHeader>
            <CardContent className='space-y-4'>
              {!selectedTeam ? (
                <p className='py-12 text-center text-sm text-muted-foreground'>
                  {t('teams.selectTeamHint')}
                </p>
              ) : (
                <Tabs
                  value={activeTab}
                  onValueChange={(v) => setActiveTab(v as TeamTab)}
                  className='space-y-4'
                >
                  <TabsList className='grid w-full grid-cols-4'>
                    <TabsTrigger value='members' data-testid='team-tab-members'>
                      {t('teams.tabMembers')}
                    </TabsTrigger>
                    <TabsTrigger value='rbac' data-testid='team-tab-rbac'>
                      {t('teams.tabRbac')}
                    </TabsTrigger>
                    <TabsTrigger value='reporting' data-testid='team-tab-reporting'>
                      {t('teams.tabReporting')}
                    </TabsTrigger>
                    <TabsTrigger value='acl' data-testid='team-tab-acl'>
                      {t('teams.tabAcl')}
                    </TabsTrigger>
                  </TabsList>

                  {/* TAB 1: MEMBERS */}
                  <TabsContent value='members' className='space-y-4'>
                    {canWrite && (
                      <form
                        onSubmit={(e) => void handleAddMember(e)}
                        className='flex flex-wrap items-center gap-2'
                      >
                        <RemoteEntityCombobox
                          queryKeyPrefix='teams-add-member-users'
                          fetchPage={fetchAdminUserOptions}
                          value={addAccountId}
                          selectedLabel={addAccountLabel}
                          placeholder={t('teams.selectUser')}
                          searchPlaceholder={t('combobox.searchUsers')}
                          className='min-w-[200px] flex-1'
                          testId='team-add-member-select'
                          onChange={(val, opt) => {
                            setAddAccountId(val)
                            setAddAccountLabel(opt?.label ?? '')
                            if (val && opt?.label) {
                              setUserLabelsById((prev) => ({ ...prev, [val]: opt.label }))
                            }
                          }}
                        />
                        <Select value={addRole} onValueChange={setAddRole}>
                          <SelectTrigger className='h-9 w-[130px]' aria-label={t('teams.memberRole')}>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {MEMBER_ROLES.map((r) => (
                              <SelectItem key={r} value={r}>
                                {t(`teams.memberRoles.${r}`)}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <Button
                          type='submit'
                          size='sm'
                          disabled={!addAccountId}
                          className='gap-1.5'
                          data-testid='team-add-member-btn'
                        >
                          <UserPlus className='size-4' />
                          <span>{t('teams.addMember')}</span>
                        </Button>
                      </form>
                    )}

                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <Input
                        value={memberSearch}
                        onChange={(e) => {
                          setMemberSearch(e.target.value)
                          setMemberPage(1)
                        }}
                        placeholder={t('teams.membersSearchPlaceholder')}
                        className='h-8 max-w-sm text-xs'
                        data-testid='team-members-search'
                      />
                      <label className='flex items-center gap-2 text-xs text-muted-foreground'>
                        <Switch
                          checked={includeSubteams}
                          onCheckedChange={(checked) => {
                            setIncludeSubteams(checked)
                            setMemberPage(1)
                            setSelectedMemberIds([])
                          }}
                          data-testid='team-members-include-subteams'
                        />
                        <span>{t('teams.includeSubteams')}</span>
                      </label>
                    </div>

                    {canWrite && selectedMemberIds.length > 0 && (
                      <div className='flex items-center justify-between rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs'>
                        <span>
                          {t('teams.selectedMembersCount', { count: selectedMemberIds.length })}
                        </span>
                        <Button
                          size='sm'
                          variant='destructive'
                          onClick={() => setConfirmBatchRemove(true)}
                          data-testid='team-batch-remove-btn'
                        >
                          <Trash2 className='mr-1.5 size-3.5' />
                          {t('teams.batchRemoveBtn')}
                        </Button>
                      </div>
                    )}

                    <div className='space-y-2'>
                      {membersQ.isError ? (
                        <QueryErrorBanner
                          error={membersQ.error}
                          onRetry={() => void membersQ.refetch()}
                          isRetrying={membersQ.isFetching}
                          testId='teams-members-error'
                        />
                      ) : members.length === 0 ? (
                        <p className='py-6 text-center text-xs text-muted-foreground'>
                          {membersQ.isLoading ? t('common.loading') : t('common.empty')}
                        </p>
                      ) : (
                        members.map((m) => {
                          const primaryName = formatMemberPrimaryName(
                            m,
                            userLabelsById[m.accountId],
                          )
                          const isDirect = m.teamId === selectedTeam.teamId
                          const checked = selectedMemberIds.includes(m.accountId)
                          return (
                            <div
                              key={`${m.teamId}:${m.accountId}`}
                              className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm'
                              data-testid={`team-member-row-${m.accountId}`}
                            >
                              <div className='flex items-center gap-2.5'>
                                {canWrite && isDirect && (
                                  <Checkbox
                                    checked={checked}
                                    onCheckedChange={() =>
                                      setSelectedMemberIds((prev) =>
                                        prev.includes(m.accountId)
                                          ? prev.filter((id) => id !== m.accountId)
                                          : [...prev, m.accountId],
                                      )
                                    }
                                    aria-label={primaryName}
                                  />
                                )}
                                <div>
                                  <div className='flex flex-wrap items-center gap-1.5'>
                                    <span className='font-medium'>{primaryName}</span>
                                    {m.uid ? (
                                      <Badge variant='outline' className='font-mono text-[10px]'>
                                        #{m.uid}
                                      </Badge>
                                    ) : null}
                                    {!isDirect && (
                                      <Badge
                                        variant='secondary'
                                        className='text-[10px]'
                                        data-testid={`team-subteam-badge-${m.accountId}`}
                                      >
                                        {t('teams.fromTeam', {
                                          team: m.fromTeamName || teamsById[m.teamId]?.name || m.teamId,
                                        })}
                                      </Badge>
                                    )}
                                  </div>
                                  <p className='text-xs text-muted-foreground'>
                                    {m.email ? m.email : <span className='font-mono'>{m.accountId}</span>}
                                    {m.jobTitle ? ` · ${m.jobTitle}` : ''}
                                  </p>
                                </div>
                              </div>
                              <div className='flex items-center gap-2'>
                                {canWrite && isDirect ? (
                                  <>
                                    <Select
                                      value={m.role || 'member'}
                                      onValueChange={(nextRole) =>
                                        void handleRoleChange(m.accountId, nextRole)
                                      }
                                    >
                                      <SelectTrigger
                                        className='h-8 w-[115px] text-xs'
                                        aria-label={t('teams.memberRole')}
                                      >
                                        <SelectValue />
                                      </SelectTrigger>
                                      <SelectContent>
                                        {MEMBER_ROLES.map((r) => (
                                          <SelectItem key={r} value={r}>
                                            {t(`teams.memberRoles.${r}`)}
                                          </SelectItem>
                                        ))}
                                      </SelectContent>
                                    </Select>
                                    <Button
                                      size='sm'
                                      variant='ghost'
                                      className='h-8 text-xs text-destructive hover:text-destructive'
                                      onClick={() => setRemoveMemberTarget(m)}
                                      data-testid={`team-remove-member-${m.accountId}`}
                                    >
                                      {t('teams.removeMember')}
                                    </Button>
                                  </>
                                ) : (
                                  <Badge variant='outline' className='text-xs'>
                                    {t(`teams.memberRoles.${m.role || 'member'}`)}
                                  </Badge>
                                )}
                              </div>
                            </div>
                          )
                        })
                      )}
                    </div>

                    {memberPageMeta && memberPageMeta.total > memberPageSize && (
                      <div className='flex items-center justify-between border-t pt-3 text-xs text-muted-foreground tabular-nums'>
                        <span>
                          {t('common.paginationSummary', {
                            page: memberPageMeta.page,
                            totalPages: Math.max(
                              1,
                              Math.ceil(memberPageMeta.total / memberPageMeta.pageSize),
                            ),
                            total: memberPageMeta.total,
                          })}
                        </span>
                        <div className='flex items-center gap-1'>
                          <Button
                            size='icon'
                            variant='outline'
                            className='h-7 w-7'
                            aria-label={t('common.prevPage')}
                            title={t('common.prevPage')}
                            disabled={memberPage <= 1}
                            onClick={() => setMemberPage((p) => Math.max(1, p - 1))}
                          >
                            <ChevronLeft className='size-3.5' />
                          </Button>
                          <Button
                            size='icon'
                            variant='outline'
                            className='h-7 w-7'
                            aria-label={t('common.nextPage')}
                            title={t('common.nextPage')}
                            disabled={!memberPageMeta.hasMore}
                            onClick={() => setMemberPage((p) => p + 1)}
                          >
                            <ChevronRight className='size-3.5' />
                          </Button>
                        </div>
                      </div>
                    )}
                  </TabsContent>

                  {/* TAB 2: RBAC ROLES & SCP */}
                  <TabsContent value='rbac'>
                    <TeamRbacTab key={selectedTeam.teamId} team={selectedTeam} />
                  </TabsContent>

                  {/* TAB 3: REPORTING & LEAD */}
                  <TabsContent value='reporting' className='space-y-4'>
                    <div>
                      <h3 className='text-sm font-semibold'>{t('teams.reportingTitle')}</h3>
                      <p className='text-xs text-muted-foreground'>{t('teams.reportingDesc')}</p>
                    </div>
                    <div className='space-y-3 rounded-lg border p-3.5'>
                      <div className='flex items-center justify-between gap-2 text-xs'>
                        <span className='font-medium'>{t('teams.teamLeadTitle')}</span>
                        <Badge variant='secondary' className='gap-1'>
                          <Crown className='size-3 text-amber-500' />
                          <span>
                            {selectedTeam.leadAccountId
                              ? leadMember
                                ? formatMemberPrimaryName(leadMember)
                                : selectedTeam.leadAccountId
                              : t('teams.noLeadAssigned')}
                          </span>
                        </Badge>
                      </div>
                      {canWrite && (
                        <div className='flex flex-wrap items-center gap-2'>
                          <RemoteEntityCombobox
                            queryKeyPrefix='team-reporting-lead'
                            fetchPage={fetchAdminUserOptions}
                            value={reportingLeadId || selectedTeam.leadAccountId || ''}
                            selectedLabel={
                              reportingLeadLabel ||
                              (leadMember ? formatMemberPrimaryName(leadMember) : selectedTeam.leadAccountId || '')
                            }
                            placeholder={t('teams.leadPlaceholder')}
                            searchPlaceholder={t('combobox.searchUsers')}
                            className='min-w-[200px] flex-1'
                            onChange={(val, opt) => {
                              setReportingLeadId(val)
                              setReportingLeadLabel(opt?.label ?? '')
                            }}
                          />
                          <Button
                            size='sm'
                            disabled={
                              saveLeadMut.isPending ||
                              !(reportingLeadId || selectedTeam.leadAccountId) ||
                              (reportingLeadId || selectedTeam.leadAccountId || '') ===
                                (selectedTeam.leadAccountId || '')
                            }
                            onClick={() => {
                              const nextLead = reportingLeadId || selectedTeam.leadAccountId || ''
                              if (nextLead) saveLeadMut.mutate(nextLead)
                            }}
                            data-testid='team-save-lead-btn'
                          >
                            {t('teams.setLeadBtn')}
                          </Button>
                          {selectedTeam.leadAccountId && (
                            <Button
                              size='sm'
                              variant='outline'
                              disabled={saveLeadMut.isPending}
                              onClick={() => {
                                setReportingLeadId('')
                                setReportingLeadLabel('')
                                saveLeadMut.mutate('')
                              }}
                            >
                              {t('teams.clearLead')}
                            </Button>
                          )}
                        </div>
                      )}
                    </div>
                  </TabsContent>

                  {/* TAB 4: ACL ACCESS SUMMARY */}
                  <TabsContent value='acl' className='space-y-4'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div>
                        <h3 className='text-sm font-semibold'>{t('teams.aclSummaryTitle')}</h3>
                        <p className='text-xs text-muted-foreground'>{t('teams.aclSummaryDesc')}</p>
                      </div>
                      <Button size='sm' variant='outline' className='h-8 gap-1.5 text-xs' asChild>
                        <Link to='/acl'>
                          <ExternalLink className='size-3.5' />
                          <span>{t('teams.aclOpenPage')}</span>
                        </Link>
                      </Button>
                    </div>

                    {/* Owned & Co-Governed Spaces */}
                    {(teamOwnedSpacesQ.data?.items?.length ?? 0) > 0 && (
                      <div className='space-y-2' data-testid='team-owned-spaces-section'>
                        <h4 className='text-xs font-semibold text-muted-foreground'>
                          {t('teams.ownedSpacesTitle', {
                            count: teamOwnedSpacesQ.data?.items.length ?? 0,
                          })}
                        </h4>
                        <div className='space-y-1.5'>
                          {(teamOwnedSpacesQ.data?.items ?? []).map((sp) => (
                            <div
                              key={sp.spaceId}
                              className='flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/20 px-3 py-2 text-xs'
                            >
                              <div className='flex flex-wrap items-center gap-1.5'>
                                <span className='font-medium'>{sp.name}</span>
                                <span className='font-mono text-[11px] text-muted-foreground'>
                                  /{sp.slug}
                                </span>
                                <Badge variant='secondary' className='text-[10px]'>
                                  {sp.ownerTeamId === selectedTeamId
                                    ? t('teams.ownedSpacePrimaryBadge')
                                    : t('teams.ownedSpaceCoGovernedBadge')}
                                </Badge>
                                {sp.publicAccessLevel && sp.publicAccessLevel !== 'none' && (
                                  <Badge variant='outline' className='text-[10px]'>
                                    {t(`spaces.publicAccess.${sp.publicAccessLevel}`, {
                                      defaultValue: sp.publicAccessLevel,
                                    })}
                                  </Badge>
                                )}
                              </div>
                              <Button asChild size='sm' variant='ghost' className='h-6 gap-1 px-2 text-[11px]'>
                                <Link to='/acl' search={{ spaceId: sp.spaceId }}>
                                  <span>{t('spaces.access.openBtn')}</span>
                                  <ExternalLink className='size-3' />
                                </Link>
                              </Button>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}

                    {teamOwnedSpacesQ.isError && (
                      <QueryErrorBanner
                        error={teamOwnedSpacesQ.error}
                        onRetry={() => void teamOwnedSpacesQ.refetch()}
                        isRetrying={teamOwnedSpacesQ.isFetching}
                      />
                    )}

                    {aclSummaryQ.isLoading ? (
                      <p className='py-6 text-center text-xs text-muted-foreground'>
                        {t('common.loading')}
                      </p>
                    ) : aclSummaryQ.isError ? (
                      <QueryErrorBanner
                        error={aclSummaryQ.error}
                        onRetry={() => void aclSummaryQ.refetch()}
                        isRetrying={aclSummaryQ.isFetching}
                      />
                    ) : !aclSummaryQ.data ||
                      (aclSummaryQ.data.directRules.length === 0 &&
                        aclSummaryQ.data.inheritedRules.length === 0) ? (
                      <p className='rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground'>
                        {t('teams.aclNoRules')}
                      </p>
                    ) : (
                      <div className='space-y-4'>
                        <div className='space-y-2'>
                          <h4 className='text-xs font-semibold text-muted-foreground'>
                            {t('teams.aclDirectRules', {
                              count: aclSummaryQ.data.directRules.length,
                            })}
                          </h4>
                          {aclSummaryQ.data.directRules.map((r) => (
                            <div
                              key={r.ruleId}
                              className='flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2 text-xs'
                            >
                              <div className='flex flex-wrap items-center gap-1.5'>
                                <Badge
                                  variant={r.effect === 'deny' ? 'destructive' : 'default'}
                                  className='text-[10px]'
                                >
                                  {effectLabel(t, r.effect)}
                                </Badge>
                                <Link
                                  to='/acl'
                                  search={{ spaceId: r.spaceId }}
                                  className='font-medium text-foreground underline-offset-2 hover:underline'
                                >
                                  {r.spaceName || r.spaceId}
                                </Link>
                                <Badge variant='outline' className='text-[10px]'>
                                  {r.targetKind === 'space'
                                    ? t('acl.spaceLevel')
                                    : t('acl.nodeLevel')}
                                </Badge>
                              </div>
                              <div className='flex flex-wrap gap-1'>
                                {(r.capabilities ?? []).map((cap) => (
                                  <Badge key={cap} variant='secondary' className='text-[10px]'>
                                    {capabilityLabel(t, cap)}
                                  </Badge>
                                ))}
                              </div>
                            </div>
                          ))}
                        </div>

                        {aclSummaryQ.data.inheritedRules.length > 0 && (
                          <div className='space-y-2'>
                            <h4 className='text-xs font-semibold text-muted-foreground'>
                              {t('teams.aclInheritedRules', {
                                count: aclSummaryQ.data.inheritedRules.length,
                              })}
                            </h4>
                            {aclSummaryQ.data.inheritedRules.map((r) => (
                              <div
                                key={r.ruleId}
                                className='flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/30 px-3 py-2 text-xs'
                              >
                                <div className='flex flex-wrap items-center gap-1.5'>
                                  <Badge
                                    variant={r.effect === 'deny' ? 'destructive' : 'outline'}
                                    className='text-[10px]'
                                  >
                                    {effectLabel(t, r.effect)}
                                  </Badge>
                                  <Link
                                    to='/acl'
                                    search={{ spaceId: r.spaceId }}
                                    className='font-medium text-foreground underline-offset-2 hover:underline'
                                  >
                                    {r.spaceName || r.spaceId}
                                  </Link>
                                  <Badge variant='outline' className='text-[10px]'>
                                    {t('teams.fromTeam', {
                                      team:
                                        (r.principalId && teamsById[r.principalId]?.name) ||
                                        r.principalId ||
                                        '',
                                    })}
                                  </Badge>
                                </div>
                                <div className='flex flex-wrap gap-1'>
                                  {(r.capabilities ?? []).map((cap) => (
                                    <Badge key={cap} variant='secondary' className='text-[10px]'>
                                      {capabilityLabel(t, cap)}
                                    </Badge>
                                  ))}
                                </div>
                              </div>
                            ))}
                          </div>
                        )}
                      </div>
                    )}
                  </TabsContent>
                </Tabs>
              )}
            </CardContent>
          </Card>
        </div>

        {/* Create / Edit Team Dialog */}
        <Dialog open={formOpen} onOpenChange={setFormOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>
                {editingTeam ? t('common.edit') : t('teams.createTeam')}
              </DialogTitle>
            </DialogHeader>
            <div className='space-y-4'>
              <div className='space-y-1.5'>
                <Label>{t('teams.name')}</Label>
                <Input
                  value={name}
                  onChange={(e) => {
                    setName(e.target.value)
                    if (!editingTeam) {
                      setSlug(
                        e.target.value
                          .toLowerCase()
                          .replace(/[^a-z0-9]+/g, '-')
                          .replace(/^-|-$/g, ''),
                      )
                    }
                  }}
                  required
                  data-testid='team-form-name'
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('teams.slug')}</Label>
                <Input
                  value={slug}
                  onChange={(e) => setSlug(e.target.value)}
                  className='font-mono'
                  required
                  data-testid='team-form-slug'
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('teams.kind')}</Label>
                <Select value={kind} onValueChange={(v) => setKind(v as adminAPI.TeamKind)}>
                  <SelectTrigger data-testid='team-form-kind'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value='organization'>{t('teams.kindOrganization')}</SelectItem>
                    <SelectItem value='department'>{t('teams.kindDepartment')}</SelectItem>
                    <SelectItem value='group'>{t('teams.kindGroup')}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className='space-y-1.5'>
                <Label>{t('teams.parentTeam')}</Label>
                <RemoteEntityCombobox
                  queryKeyPrefix='teams-parent-select'
                  fetchPage={fetchEligibleParentTeamOptions}
                  value={parentTeamId}
                  selectedLabel={parentTeamLabel}
                  placeholder={t('teams.rootTeam')}
                  searchPlaceholder={t('combobox.searchTeams')}
                  clearable
                  onChange={(val, opt) => {
                    setParentTeamId(val)
                    setParentTeamLabel(opt?.label ?? '')
                  }}
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('teams.leadLabel')}</Label>
                <RemoteEntityCombobox
                  queryKeyPrefix='teams-lead-select'
                  fetchPage={fetchAdminUserOptions}
                  value={leadAccountId}
                  selectedLabel={leadAccountLabel}
                  placeholder={t('teams.leadPlaceholder')}
                  searchPlaceholder={t('combobox.searchUsers')}
                  clearable
                  onChange={(val, opt) => {
                    setLeadAccountId(val)
                    setLeadAccountLabel(opt?.label ?? '')
                    if (val && opt?.label) {
                      setUserLabelsById((prev) => ({ ...prev, [val]: opt.label }))
                    }
                  }}
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('rbac.description')}</Label>
                <Textarea
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  rows={2}
                />
              </div>
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setFormOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                disabled={!name.trim() || !slug.trim() || saveTeamMut.isPending}
                onClick={() => saveTeamMut.mutate()}
                data-testid='team-form-save'
              >
                {t('common.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Batch Add Members Dialog */}
        <Dialog open={batchAddOpen} onOpenChange={setBatchAddOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>
                {t('teams.batchAddTitle', { team: selectedTeam?.name ?? '' })}
              </DialogTitle>
            </DialogHeader>
            <div className='space-y-4'>
              <RemoteMultiSelect
                queryKeyPrefix='teams-batch-add-users'
                fetchPage={fetchAdminUserOptions}
                values={batchAddIds}
                onChange={setBatchAddIds}
                placeholder={t('teams.selectUser')}
                searchPlaceholder={t('combobox.searchUsers')}
              />
              <div className='space-y-1.5'>
                <Label>{t('teams.memberRole')}</Label>
                <Select value={batchAddRole} onValueChange={setBatchAddRole}>
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {MEMBER_ROLES.map((r) => (
                      <SelectItem key={r} value={r}>
                        {t(`teams.memberRoles.${r}`)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setBatchAddOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                disabled={batchAddIds.length === 0 || batchMut.isPending}
                onClick={() =>
                  batchMut.mutate({
                    add: batchAddIds.map((accountId) => ({ accountId, role: batchAddRole })),
                  })
                }
              >
                {t('teams.batchAddConfirm', { count: batchAddIds.length })}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Delete Team Impact Dialog */}
        <Dialog
          open={Boolean(deleteTeamTarget)}
          onOpenChange={(open) => !open && setDeleteTeamTarget(null)}
        >
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t('teams.deleteConfirmTitle')}</DialogTitle>
              <DialogDescription>
                {t('teams.deleteConfirmDesc', { name: deleteTeamTarget?.name ?? '' })}
              </DialogDescription>
            </DialogHeader>
            <div className='space-y-3 py-1 text-xs'>
              {deleteImpactQ.isLoading ? (
                <div className='flex items-center gap-2 rounded-md border bg-muted/40 px-3 py-2.5 text-muted-foreground'>
                  <Loader2 className='size-3.5 animate-spin' />
                  <span>{t('teams.deleteImpactLoading')}</span>
                </div>
              ) : deleteImpactQ.data ? (
                <>
                  <div className='grid grid-cols-2 gap-2 sm:grid-cols-5'>
                    <div className='rounded border bg-muted/30 p-2'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('teams.deleteImpactChildren')}
                      </div>
                      <div className='font-mono text-sm font-semibold'>
                        {deleteImpactQ.data.childTeamCount}
                      </div>
                    </div>
                    <div className='rounded border bg-muted/30 p-2'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('teams.deleteImpactMembers')}
                      </div>
                      <div className='font-mono text-sm font-semibold'>
                        {deleteImpactQ.data.memberCount}
                      </div>
                    </div>
                    <div className='rounded border bg-muted/30 p-2'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('teams.deleteImpactRbac')}
                      </div>
                      <div className='font-mono text-sm font-semibold'>
                        {deleteImpactQ.data.rbacBindingsCount}
                      </div>
                    </div>
                    <div className='rounded border bg-muted/30 p-2'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('teams.deleteImpactAcl')}
                      </div>
                      <div className='font-mono text-sm font-semibold tabular-nums'>
                        {deleteImpactQ.data.aclRuleCount}
                      </div>
                    </div>
                    <div className='rounded border bg-muted/30 p-2'>
                      <div className='text-[11px] text-muted-foreground'>
                        {t('teams.deleteImpactSpaces')}
                      </div>
                      <div className='font-mono text-sm font-semibold tabular-nums'>
                        {(deleteImpactQ.data.ownedSpacesCount ?? 0) +
                          (deleteImpactQ.data.coOwnedSpacesCount ?? 0)}
                      </div>
                    </div>
                  </div>
                  {(deleteImpactQ.data.ownedSpacesCount ?? 0) +
                    (deleteImpactQ.data.coOwnedSpacesCount ?? 0) >
                    0 &&
                    deleteImpactQ.data.canDelete && (
                      <div className='rounded border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-900 dark:text-amber-200'>
                        {t('teams.deleteSpacesEscalationHint', {
                          owned: deleteImpactQ.data.ownedSpacesCount ?? 0,
                          coOwned: deleteImpactQ.data.coOwnedSpacesCount ?? 0,
                        })}
                      </div>
                    )}
                  {!deleteImpactQ.data.canDelete && (
                    <div className='flex items-center gap-2 rounded border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive'>
                      <AlertTriangle className='size-4 shrink-0' />
                      <span>
                        {deleteImpactQ.data.blocks.includes('spaces.owner_team_has_spaces')
                          ? t('teams.deleteBlockedHasSpaces')
                          : t('teams.deleteBlockedHasChildren')}
                      </span>
                    </div>
                  )}
                </>
              ) : null}
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setDeleteTeamTarget(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                variant='destructive'
                disabled={
                  deleteTeamMut.isPending ||
                  deleteImpactQ.isLoading ||
                  (deleteImpactQ.data ? !deleteImpactQ.data.canDelete : false)
                }
                onClick={() => deleteTeamTarget && deleteTeamMut.mutate(deleteTeamTarget.teamId)}
                data-testid='team-delete-confirm-btn'
              >
                <Shield className='mr-1.5 size-3.5' />
                {t('common.delete')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <ConfirmDialog
          open={Boolean(removeMemberTarget)}
          onOpenChange={(open) => !open && setRemoveMemberTarget(null)}
          title={t('teams.removeMemberConfirmTitle')}
          desc={t('teams.removeMemberConfirmDesc', {
            name: removeMemberTarget
              ? formatMemberPrimaryName(removeMemberTarget, userLabelsById[removeMemberTarget.accountId])
              : '',
          })}
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          destructive
          isLoading={removingSingle}
          handleConfirm={() => void handleConfirmRemoveMember()}
        />

        <ConfirmDialog
          open={confirmBatchRemove}
          onOpenChange={setConfirmBatchRemove}
          title={t('teams.batchRemoveBtn')}
          desc={t('teams.batchRemoveConfirmDesc', { count: selectedMemberIds.length })}
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          destructive
          isLoading={batchMut.isPending}
          handleConfirm={() => batchMut.mutate({ remove: selectedMemberIds })}
        />
      </Main>
    </>
  )
}
