import { useMemo, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Building2,
  ChevronLeft,
  ChevronRight,
  GitBranch,
  Pencil,
  Plus,
  Search,
  Shield,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Users,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { groupPermissions, permissionLabel } from '@/lib/rbac-i18n'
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { AccessModelBanner } from '@/components/access-model-banner'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'
import { Main } from '@/components/layout/main'
import { QueryErrorBanner } from '@/components/query-error-state'
import { ExplainTab } from './explain-tab'
import { RoleAssignmentsSheet } from './role-assignments-sheet'
import { TeamBindingsTab } from './team-bindings-tab'

type RbacTab = 'roles' | 'bindings' | 'perms' | 'explain'

interface RbacPageProps {
  initialTab?: RbacTab
  initialExplainUid?: number
  initialExplainPerm?: string
  onUrlStateChange?: (patch: { tab?: RbacTab; explainUid?: number; explainPerm?: string }) => void
}

export function RbacPage({
  initialTab,
  initialExplainUid,
  initialExplainPerm,
  onUrlStateChange,
}: RbacPageProps = {}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearer = useAuthStore((s) => s.bearerToken)
  const canWriteRbac = useAuthStore((s) => s.hasPermission('admin.rbac.write'))
  const canReadRuntimeConfig = useAuthStore((s) =>
    s.hasPermission('admin.runtimeconfig.read', 'admin.config.read'),
  )

  const [activeTab, setActiveTabState] = useState<RbacTab>(initialTab ?? 'roles')
  const [roleName, setRoleName] = useState('')
  const [roleDesc, setRoleDesc] = useState('')
  const [permCode, setPermCode] = useState('')
  const [permDesc, setPermDesc] = useState('')

  // Role permission binding dialog state
  const [editingRole, setEditingRole] = useState<adminAPI.RbacRole | null>(null)
  const [selectedPerms, setSelectedPerms] = useState<string[]>([])
  const [permDialogSearch, setPermDialogSearch] = useState('')

  // Role metadata & parent inheritance dialog state
  const [metaRole, setMetaRole] = useState<adminAPI.RbacRole | null>(null)
  const [metaName, setMetaName] = useState('')
  const [metaDesc, setMetaDesc] = useState('')
  const [metaCategory, setMetaCategory] = useState('')
  const [metaParents, setMetaParents] = useState<string[]>([])

  // Role reverse-lookup assignments sheet
  const [assignmentsRole, setAssignmentsRole] = useState<adminAPI.RbacRole | null>(null)

  // Search & pagination
  const [roleSearch, setRoleSearch] = useState('')
  const debouncedRoleSearch = useDebouncedValue(roleSearch.trim(), 300)
  const [rolePage, setRolePage] = useState(1)
  const rolePageSize = 20

  const [permSearch, setPermSearch] = useState('')
  const debouncedPermSearch = useDebouncedValue(permSearch.trim(), 300)
  const [permPage, setPermPage] = useState(1)
  const permPageSize = 50

  // Confirm delete & template overwrite dialogs
  const [deleteRoleTarget, setDeleteRoleTarget] = useState<adminAPI.RbacRole | null>(null)
  const deleteRoleImpactQ = useQuery({
    queryKey: ['rbac-role-impact', deleteRoleTarget?.roleId],
    queryFn: () => adminAPI.getRbacRoleImpact(deleteRoleTarget!.roleId),
    enabled: Boolean(deleteRoleTarget),
    retry: false,
  })
  const [deletePermTarget, setDeletePermTarget] = useState<adminAPI.RbacPermission | null>(null)
  const [templateConfirmTarget, setTemplateConfirmTarget] =
    useState<adminAPI.RbacRoleTemplate | null>(null)
  const [applyingTpl, setApplyingTpl] = useState<string | null>(null)

  const setActiveTab = (next: RbacTab) => {
    setActiveTabState(next)
    onUrlStateChange?.({ tab: next })
  }

  const rbacCfgQ = useQuery({
    queryKey: ['rc-namespace', 'security.rbac'],
    queryFn: () => adminAPI.getRuntimeConfigNamespace('security.rbac'),
    enabled: canReadRuntimeConfig,
    retry: false,
  })
  // If security.rbac config lookup is forbidden (403) or fails for a writer without
  // runtimeconfig.read, fail-open the ElevatedBearerBar so admins can still unlock Sudo.
  const requireElevatedBearer =
    Boolean(rbacCfgQ.data?.values?.requireElevatedBearerForRbacMutations) ||
    (canWriteRbac && (!canReadRuntimeConfig || rbacCfgQ.isError))

  const templatesQ = useQuery({
    queryKey: ['rbac-templates'],
    queryFn: () => adminAPI.listRbacTemplates(),
    retry: false,
  })

  const rolesQ = useQuery({
    queryKey: ['rbac-roles', debouncedRoleSearch, rolePage, rolePageSize],
    queryFn: () =>
      adminAPI.listRbacRolesPaged({
        q: debouncedRoleSearch || undefined,
        page: rolePage,
        pageSize: rolePageSize,
      }),
    placeholderData: keepPreviousData,
  })

  const allRolesQ = useQuery({
    queryKey: ['rbac-roles-all'],
    queryFn: () => adminAPI.listRbacRoles(),
    enabled: Boolean(metaRole) || activeTab === 'bindings',
  })

  const permsQ = useQuery({
    queryKey: ['rbac-perms', debouncedPermSearch, permPage, permPageSize],
    queryFn: () =>
      adminAPI.listRbacPermissionsPaged({
        q: debouncedPermSearch || undefined,
        page: permPage,
        pageSize: permPageSize,
      }),
    placeholderData: keepPreviousData,
  })

  const allPermsQ = useQuery({
    queryKey: ['rbac-perms-all'],
    queryFn: async () => {
      const all: adminAPI.RbacPermission[] = []
      let p = 1
      for (;;) {
        const res = await adminAPI.listRbacPermissionsPaged({ page: p, pageSize: 50 })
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
    enabled: Boolean(editingRole || templateConfirmTarget),
  })

  const createRoleMut = useMutation({
    mutationFn: (body: { name: string; description?: string }) =>
      adminAPI.createRbacRole(body, bearer || undefined),
    onSuccess: () => {
      toast.success(t('common.success'))
      setRoleName('')
      setRoleDesc('')
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles-all'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const updateRoleMetaMut = useMutation({
    mutationFn: () =>
      adminAPI.updateRbacRole(
        metaRole!.roleId,
        {
          name: metaName.trim(),
          description: metaDesc.trim(),
          category: metaCategory.trim(),
          parentRoleIds: metaParents,
        },
        bearer || undefined,
      ),
    onSuccess: () => {
      toast.success(t('common.success'))
      setMetaRole(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles-all'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteRoleMut = useMutation({
    mutationFn: (roleId: string) => adminAPI.deleteRbacRole(roleId, bearer || undefined),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteRoleTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles-all'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const createPermMut = useMutation({
    mutationFn: (body: { code: string; description?: string }) =>
      adminAPI.createRbacPermission(body, bearer || undefined),
    onSuccess: () => {
      toast.success(t('common.success'))
      setPermCode('')
      setPermDesc('')
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
      void qc.invalidateQueries({ queryKey: ['rbac-perms-all'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deletePermMut = useMutation({
    mutationFn: (permissionId: string) =>
      adminAPI.deleteRbacPermission(permissionId, bearer || undefined),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeletePermTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
      void qc.invalidateQueries({ queryKey: ['rbac-perms-all'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const saveRolePermsMut = useMutation({
    mutationFn: ({ roleId, permissions }: { roleId: string; permissions: string[] }) =>
      adminAPI.setRolePermissions(roleId, permissions, bearer || undefined),
    onSuccess: () => {
      toast.success(t('rbac.permsSaved'))
      setEditingRole(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles-all'] })
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const templates = templatesQ.data ?? []
  const roles = useMemo(() => rolesQ.data?.items ?? [], [rolesQ.data?.items])
  const rolesPageMeta = rolesQ.data?.page
  const perms = useMemo(() => permsQ.data?.items ?? [], [permsQ.data?.items])
  const permsPageMeta = permsQ.data?.page
  const groupedPerms = groupPermissions(perms)

  const rolesById = useMemo(() => {
    const m: Record<string, adminAPI.RbacRole> = {}
    for (const r of allRolesQ.data ?? roles) {
      m[r.roleId] = r
    }
    return m
  }, [allRolesQ.data, roles])

  const inheritedPermSetForEditing = useMemo(() => {
    if (!editingRole) return new Set<string>()
    const direct = new Set(editingRole.permissions ?? [])
    const eff = editingRole.effectivePermissions ?? []
    return new Set(eff.filter((code) => !direct.has(code)))
  }, [editingRole])

  const filteredDialogPerms = useMemo(() => {
    const base = allPermsQ.data ?? perms
    const q = permDialogSearch.trim().toLowerCase()
    if (!q) return base
    return base.filter(
      (p) =>
        p.code.toLowerCase().includes(q) ||
        (p.description || '').toLowerCase().includes(q) ||
        permissionLabel(t, p.code, p.description).toLowerCase().includes(q),
    )
  }, [allPermsQ.data, perms, permDialogSearch, t])

  const dialogGroupedPerms = groupPermissions(filteredDialogPerms)

  const openRolePermsDialog = (role: adminAPI.RbacRole) => {
    setEditingRole(role)
    setSelectedPerms([...(role.permissions ?? [])])
    setPermDialogSearch('')
  }

  const openRoleMetaDialog = (role: adminAPI.RbacRole) => {
    setMetaRole(role)
    setMetaName(role.name)
    setMetaDesc(role.description || '')
    setMetaCategory(role.category || '')
    setMetaParents([...(role.parentRoleIds ?? [])])
  }

  const handleApplyTemplate = async (tpl: adminAPI.RbacRoleTemplate) => {
    setApplyingTpl(tpl.key)
    try {
      const allPerms = allPermsQ.data ?? (await allPermsQ.refetch()).data ?? perms
      const availableCodes = new Set(allPerms.map((p) => p.code))
      const validCodes = tpl.permissions.filter((c) => availableCodes.has(c))
      let role = roles.find((r) => r.name === tpl.name)
      if (!role) {
        const found = await adminAPI.listRbacRolesPaged({ q: tpl.name, page: 1, pageSize: 20 })
        role = found.items.find((r) => r.name === tpl.name)
      }
      if (!role) {
        role = await adminAPI.createRbacRole(
          {
            name: tpl.name,
            category: tpl.category,
            description: t(`rbac.templates.${tpl.key}.desc`, { defaultValue: tpl.name }),
          },
          bearer || undefined,
        )
      }
      await (requireElevatedBearer && bearer
        ? adminAPI.setRolePermissions(role.roleId, validCodes, bearer)
        : adminAPI.setRolePermissions(role.roleId, validCodes))
      toast.success(t('rbac.templateApplied', { name: tpl.name, count: validCodes.length }))
      setTemplateConfirmTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['rbac-roles-all'] })
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setApplyingTpl(null)
    }
  }

  const togglePerm = (code: string) => {
    setSelectedPerms((prev) =>
      prev.includes(code) ? prev.filter((c) => c !== code) : [...prev, code],
    )
  }

  const toggleGroup = (codes: string[]) => {
    const allSelected = codes.every((c) => selectedPerms.includes(c))
    if (allSelected) {
      setSelectedPerms((prev) => prev.filter((c) => !codes.includes(c)))
    } else {
      setSelectedPerms((prev) => Array.from(new Set([...prev, ...codes])))
    }
  }

  const toggleMetaParent = (parentId: string) => {
    setMetaParents((prev) =>
      prev.includes(parentId) ? prev.filter((id) => id !== parentId) : [...prev, parentId],
    )
  }

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('rbac.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('rbac.subtitle')}</p>
        </div>

        <AccessModelBanner active='rbac' />

        {requireElevatedBearer && <ElevatedBearerBar description={t('rbac.elevatedBearerHint')} />}

        <Tabs
          value={activeTab}
          onValueChange={(v) => setActiveTab(v as RbacTab)}
          className='space-y-4'
        >
          <TabsList className='flex-wrap'>
            <TabsTrigger value='roles' data-testid='rbac-tab-roles' className='tabular-nums'>
              {t('rbac.rolesTab')} ({rolesQ.isSuccess ? (rolesPageMeta?.total ?? roles.length) : '—'})
            </TabsTrigger>
            <TabsTrigger value='bindings' data-testid='rbac-tab-bindings'>
              {t('rbac.teamBindingsTab')}
            </TabsTrigger>
            <TabsTrigger value='perms' data-testid='rbac-tab-perms' className='tabular-nums'>
              {t('rbac.permsTab')} ({permsQ.isSuccess ? (permsPageMeta?.total ?? perms.length) : '—'})
            </TabsTrigger>
            <TabsTrigger value='explain' data-testid='rbac-tab-explain'>
              {t('rbac.explainTab')}
            </TabsTrigger>
          </TabsList>

          {/* TAB 1: ROLES */}
          <TabsContent value='roles' className='space-y-4'>
            {canWriteRbac && templates.length > 0 && (
              <Card>
                <CardHeader className='pb-3'>
                  <CardTitle className='flex items-center gap-2 text-sm'>
                    <Sparkles className='size-4 text-primary' />
                    <span>{t('rbac.templatesTitle')}</span>
                  </CardTitle>
                  <CardDescription className='text-xs'>{t('rbac.templatesDesc')}</CardDescription>
                </CardHeader>
                <CardContent className='grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3'>
                  {templates.map((tpl) => {
                    const exists = roles.some((r) => r.name === tpl.name)
                    return (
                      <div
                        key={tpl.key}
                        className='flex flex-col justify-between gap-2 rounded-lg border bg-muted/20 p-3 text-xs'
                      >
                        <div className='space-y-1'>
                          <div className='flex items-center justify-between gap-1'>
                            <span className='font-semibold'>
                              {t(`rbac.templates.${tpl.key}.title`, { defaultValue: tpl.name })}
                            </span>
                            <Badge variant='outline' className='font-mono text-[10px]'>
                              {tpl.permissions.length}
                            </Badge>
                          </div>
                          <p className='text-[11px] text-muted-foreground'>
                            {t(`rbac.templates.${tpl.key}.desc`, { defaultValue: '' })}
                          </p>
                        </div>
                        <Button
                          size='sm'
                          variant={exists ? 'outline' : 'secondary'}
                          className='h-7 w-full text-xs'
                          disabled={applyingTpl !== null}
                          onClick={() => setTemplateConfirmTarget(tpl)}
                          data-testid={`rbac-template-${tpl.key}`}
                        >
                          {exists ? t('rbac.syncTemplateBtn') : t('rbac.applyTemplateBtn')}
                        </Button>
                      </div>
                    )
                  })}
                </CardContent>
              </Card>
            )}

            <div className='flex flex-wrap items-center justify-between gap-2'>
              {canWriteRbac ? (
                <form
                  onSubmit={(e) => {
                    e.preventDefault()
                    if (!roleName.trim()) return
                    createRoleMut.mutate({ name: roleName.trim(), description: roleDesc.trim() })
                  }}
                  className='flex flex-wrap gap-2'
                >
                  <Input
                    value={roleName}
                    onChange={(e) => setRoleName(e.target.value)}
                    placeholder={t('rbac.roleName')}
                    className='max-w-xs'
                    required
                  />
                  <Input
                    value={roleDesc}
                    onChange={(e) => setRoleDesc(e.target.value)}
                    placeholder={t('rbac.description')}
                    className='max-w-sm'
                  />
                  <Button type='submit' className='gap-1' disabled={createRoleMut.isPending}>
                    <Plus className='size-4' />
                    <span>{t('rbac.createRole')}</span>
                  </Button>
                </form>
              ) : (
                <div />
              )}
              <Input
                value={roleSearch}
                onChange={(e) => {
                  setRoleSearch(e.target.value)
                  setRolePage(1)
                }}
                placeholder={t('rbac.rolesSearchPlaceholder')}
                className='max-w-xs'
                data-testid='rbac-roles-search'
              />
            </div>

            {rolesQ.isError && (
              <QueryErrorBanner
                error={rolesQ.error}
                onRetry={() => void rolesQ.refetch()}
                isRetrying={rolesQ.isFetching}
                testId='rbac-roles-error'
              />
            )}

            <div className='grid gap-3 md:grid-cols-2'>
              {roles.map((r) => {
                const isSuperAdmin = r.name === 'super_admin'
                const isBuiltinUser = r.name === 'user'
                const directCount = r.permissions?.length ?? 0
                const effectiveCount = r.effectivePermissions?.length ?? directCount
                const inheritedCount = Math.max(0, effectiveCount - directCount)
                const parents = r.parentRoleIds ?? []
                return (
                  <Card key={r.roleId} data-testid={`rbac-role-card-${r.name}`}>
                    <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <Shield className='size-4 text-primary' />
                        <CardTitle className='text-base'>{r.name}</CardTitle>
                        {isSuperAdmin && (
                          <Badge variant='secondary' className='text-[10px]'>
                            {t('rbac.builtinProtected')}
                          </Badge>
                        )}
                        {isBuiltinUser && (
                          <Badge variant='outline' className='text-[10px]'>
                            {t('rbac.builtinDefaultUser')}
                          </Badge>
                        )}
                        {inheritedCount > 0 && (
                          <Badge variant='outline' className='gap-1 text-[10px]'>
                            <GitBranch className='size-2.5' />
                            {t('rbac.inheritedPermsBadge', { count: inheritedCount })}
                          </Badge>
                        )}
                      </div>
                      <div className='flex items-center gap-1'>
                        <Button
                          size='sm'
                          variant='ghost'
                          className='h-7 gap-1 px-2 text-xs'
                          onClick={() => setAssignmentsRole(r)}
                          data-testid={`rbac-role-assignments-${r.name}`}
                        >
                          <Users className='size-3.5' />
                          <span>{t('rbac.viewAssignments')}</span>
                        </Button>
                        {canWriteRbac && (
                          <Button
                            size='sm'
                            variant='outline'
                            className='h-7 gap-1 text-xs'
                            disabled={isSuperAdmin}
                            onClick={() => openRolePermsDialog(r)}
                            data-testid={`rbac-config-perms-${r.name}`}
                          >
                            <SlidersHorizontal className='size-3.5' />
                            <span>{t('rbac.configurePerms')}</span>
                          </Button>
                        )}
                        {canWriteRbac && !isSuperAdmin && (
                          <>
                            <Button
                              size='icon'
                              variant='ghost'
                              className='h-7 w-7'
                              onClick={() => openRoleMetaDialog(r)}
                              aria-label={t('common.edit')}
                              title={t('common.edit')}
                              data-testid={`rbac-edit-role-${r.name}`}
                            >
                              <Pencil className='size-3.5' />
                            </Button>
                            {!isBuiltinUser && (
                              <Button
                                size='icon'
                                variant='ghost'
                                className='h-7 w-7 text-destructive'
                                onClick={() => setDeleteRoleTarget(r)}
                                aria-label={t('common.delete')}
                                title={t('common.delete')}
                              >
                                <Trash2 className='size-3.5' />
                              </Button>
                            )}
                          </>
                        )}
                      </div>
                    </CardHeader>
                    <CardContent className='space-y-2.5 text-xs'>
                      {r.description && <p className='text-muted-foreground'>{r.description}</p>}

                      <div className='flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground'>
                        <span className='inline-flex items-center gap-1'>
                          <Users className='size-3' />
                          {t('rbac.assignedUsersCount', { count: r.assignedUserCount ?? 0 })}
                        </span>
                        <span className='inline-flex items-center gap-1'>
                          <Building2 className='size-3' />
                          {t('rbac.assignedTeamsCount', { count: r.assignedTeamCount ?? 0 })}
                        </span>
                        {parents.length > 0 && (
                          <span className='inline-flex items-center gap-1'>
                            <GitBranch className='size-3' />
                            {parents.map((pid) => rolesById[pid]?.name || pid).join(', ')}
                          </span>
                        )}
                      </div>

                      <div className='flex flex-wrap gap-1'>
                        {(r.permissions ?? []).length === 0 ? (
                          <span className='text-muted-foreground'>
                            {isSuperAdmin ? t('rbac.superAdminAllPerms') : t('rbac.noPermsBound')}
                          </span>
                        ) : (
                          (r.permissions ?? []).map((code) => (
                            <Badge
                              key={code}
                              variant='secondary'
                              className='text-[10px]'
                              title={code}
                            >
                              {permissionLabel(t, code)}
                            </Badge>
                          ))
                        )}
                      </div>
                    </CardContent>
                  </Card>
                )
              })}
            </div>

            {rolesPageMeta && rolesPageMeta.total > rolePageSize && (
              <div className='flex items-center justify-between border-t pt-3 text-xs text-muted-foreground'>
                <span>
                  {t('common.paginationSummary', {
                    page: rolesPageMeta.page,
                    totalPages: Math.max(1, Math.ceil(rolesPageMeta.total / rolesPageMeta.pageSize)),
                    total: rolesPageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-1'>
                  <Button
                    size='icon'
                    variant='outline'
                    className='h-7 w-7'
                    aria-label={t('common.prevPage')}
                    title={t('common.prevPage')}
                    disabled={rolePage <= 1}
                    onClick={() => setRolePage((p) => Math.max(1, p - 1))}
                  >
                    <ChevronLeft className='size-3.5' />
                  </Button>
                  <Button
                    size='icon'
                    variant='outline'
                    className='h-7 w-7'
                    aria-label={t('common.nextPage')}
                    title={t('common.nextPage')}
                    disabled={!rolesPageMeta.hasMore}
                    onClick={() => setRolePage((p) => p + 1)}
                  >
                    <ChevronRight className='size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </TabsContent>

          {/* TAB 2: TEAM BINDINGS */}
          <TabsContent value='bindings'>
            <TeamBindingsTab roles={allRolesQ.data ?? roles} />
          </TabsContent>

          {/* TAB 3: PERMISSIONS */}
          <TabsContent value='perms' className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              {canWriteRbac ? (
                <form
                  onSubmit={(e) => {
                    e.preventDefault()
                    if (!permCode.trim()) return
                    createPermMut.mutate({ code: permCode.trim(), description: permDesc.trim() })
                  }}
                  className='flex flex-wrap gap-2'
                >
                  <Input
                    value={permCode}
                    onChange={(e) => setPermCode(e.target.value)}
                    placeholder={t('rbac.permCode')}
                    className='max-w-xs font-mono'
                    required
                  />
                  <Input
                    value={permDesc}
                    onChange={(e) => setPermDesc(e.target.value)}
                    placeholder={t('rbac.description')}
                    className='max-w-sm'
                  />
                  <Button type='submit' className='gap-1' disabled={createPermMut.isPending}>
                    <Plus className='size-4' />
                    <span>{t('rbac.createPerm')}</span>
                  </Button>
                </form>
              ) : (
                <div />
              )}
              <Input
                value={permSearch}
                onChange={(e) => {
                  setPermSearch(e.target.value)
                  setPermPage(1)
                }}
                placeholder={t('rbac.permsSearchPlaceholder')}
                className='max-w-xs'
                data-testid='rbac-perms-search'
              />
            </div>

            {permsQ.isError && (
              <QueryErrorBanner
                error={permsQ.error}
                onRetry={() => void permsQ.refetch()}
                isRetrying={permsQ.isFetching}
                testId='rbac-perms-error'
              />
            )}

            <div className='space-y-4'>
              {groupedPerms.map(({ groupKey, items }) => (
                <Card key={groupKey}>
                  <CardHeader className='py-3'>
                    <CardTitle className='text-sm'>
                      {t(`rbac.groups.${groupKey}`, { defaultValue: groupKey })} ({items.length})
                    </CardTitle>
                  </CardHeader>
                  <CardContent className='grid gap-2 md:grid-cols-2'>
                    {items.map((p) => (
                      <div
                        key={p.permissionId}
                        className='flex items-start justify-between gap-2 rounded-md border px-3 py-2 text-xs'
                      >
                        <div className='min-w-0'>
                          <div className='font-medium'>
                            {permissionLabel(t, p.code, p.description)}
                          </div>
                          <div className='truncate font-mono text-[11px] text-muted-foreground'>
                            {p.code}
                          </div>
                        </div>
                        {canWriteRbac && !p.assigned && (
                          <Button
                            size='icon'
                            variant='ghost'
                            className='h-7 w-7 shrink-0 text-destructive'
                            onClick={() => setDeletePermTarget(p)}
                            aria-label={t('common.delete')}
                            title={t('common.delete')}
                          >
                            <Trash2 className='size-3.5' />
                          </Button>
                        )}
                      </div>
                    ))}
                  </CardContent>
                </Card>
              ))}
            </div>

            {permsPageMeta && permsPageMeta.total > permPageSize && (
              <div className='flex items-center justify-between border-t pt-3 text-xs text-muted-foreground'>
                <span>
                  {t('common.paginationSummary', {
                    page: permsPageMeta.page,
                    totalPages: Math.max(
                      1,
                      Math.ceil(permsPageMeta.total / permsPageMeta.pageSize),
                    ),
                    total: permsPageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-1'>
                  <Button
                    size='icon'
                    variant='outline'
                    className='h-7 w-7'
                    aria-label={t('common.prevPage')}
                    title={t('common.prevPage')}
                    disabled={permPage <= 1}
                    onClick={() => setPermPage((p) => Math.max(1, p - 1))}
                  >
                    <ChevronLeft className='size-3.5' />
                  </Button>
                  <Button
                    size='icon'
                    variant='outline'
                    className='h-7 w-7'
                    aria-label={t('common.nextPage')}
                    title={t('common.nextPage')}
                    disabled={!permsPageMeta.hasMore}
                    onClick={() => setPermPage((p) => p + 1)}
                  >
                    <ChevronRight className='size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </TabsContent>

          {/* TAB 4: DIAGNOSTICS (EXPLAIN) */}
          <TabsContent value='explain'>
            <ExplainTab
              initialUid={initialExplainUid}
              initialPermission={initialExplainPerm}
              onTargetChange={(uid, perm) =>
                onUrlStateChange?.({ tab: 'explain', explainUid: uid, explainPerm: perm })
              }
            />
          </TabsContent>
        </Tabs>

        {/* Role Permissions Dialog */}
        <Dialog open={Boolean(editingRole)} onOpenChange={(o) => !o && setEditingRole(null)}>
          <DialogContent className='flex max-h-[85vh] max-w-2xl flex-col'>
            <DialogHeader>
              <DialogTitle>
                {t('rbac.configurePermsTitle', { role: editingRole?.name ?? '' })}
              </DialogTitle>
              <DialogDescription>{t('rbac.configurePermsDesc')}</DialogDescription>
            </DialogHeader>
            <div className='relative'>
              <Search className='pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground' />
              <Input
                value={permDialogSearch}
                onChange={(e) => setPermDialogSearch(e.target.value)}
                placeholder={t('rbac.searchPermsInDialog')}
                className='h-9 pl-8 text-xs'
              />
            </div>
            <div className='flex-1 space-y-4 overflow-y-auto py-2 pr-1'>
              {dialogGroupedPerms.map(({ groupKey, items }) => {
                const codes = items.map((i) => i.code)
                const allSelected = codes.every((c) => selectedPerms.includes(c))
                return (
                  <div key={groupKey} className='space-y-2 rounded-lg border p-3'>
                    <div className='flex items-center justify-between gap-2'>
                      <span className='text-xs font-semibold'>
                        {t(`rbac.groups.${groupKey}`, { defaultValue: groupKey })}
                      </span>
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        className='h-6 px-2 text-[11px]'
                        onClick={() => toggleGroup(codes)}
                      >
                        {allSelected ? t('rbac.unselectGroup') : t('rbac.selectGroup')}
                      </Button>
                    </div>
                    <div className='grid gap-1.5 sm:grid-cols-2'>
                      {items.map((p) => {
                        const checked = selectedPerms.includes(p.code)
                        const inherited = !checked && inheritedPermSetForEditing.has(p.code)
                        return (
                          <label
                            key={p.code}
                            className='flex cursor-pointer items-start gap-2 rounded p-1.5 text-xs hover:bg-muted/60'
                          >
                            <Checkbox
                              checked={checked || inherited}
                              disabled={inherited}
                              onCheckedChange={() => togglePerm(p.code)}
                              className='mt-0.5'
                            />
                            <div className='min-w-0'>
                              <div className='flex items-center gap-1 font-medium'>
                                <span>{permissionLabel(t, p.code, p.description)}</span>
                                {inherited && (
                                  <Badge variant='outline' className='h-4 px-1 text-[9px]'>
                                    {t('rbac.inheritedFromParent')}
                                  </Badge>
                                )}
                              </div>
                              <div className='truncate font-mono text-[10px] text-muted-foreground'>
                                {p.code}
                              </div>
                            </div>
                          </label>
                        )
                      })}
                    </div>
                  </div>
                )
              })}
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setEditingRole(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                disabled={saveRolePermsMut.isPending}
                onClick={() =>
                  editingRole &&
                  saveRolePermsMut.mutate({
                    roleId: editingRole.roleId,
                    permissions: selectedPerms,
                  })
                }
                data-testid='rbac-save-perms-btn'
              >
                {t('common.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* Role Metadata + Parent Inheritance Dialog */}
        <Dialog open={Boolean(metaRole)} onOpenChange={(o) => !o && setMetaRole(null)}>
          <DialogContent className='max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {t('common.edit')} · {metaRole?.name}
              </DialogTitle>
            </DialogHeader>
            <div className='space-y-4'>
              <div className='space-y-1.5'>
                <Label>{t('rbac.roleName')}</Label>
                <Input
                  value={metaName}
                  onChange={(e) => setMetaName(e.target.value)}
                  disabled={metaRole?.name === 'user'}
                />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('rbac.category')}</Label>
                <Input value={metaCategory} onChange={(e) => setMetaCategory(e.target.value)} />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('rbac.description')}</Label>
                <Input value={metaDesc} onChange={(e) => setMetaDesc(e.target.value)} />
              </div>
              <div className='space-y-1.5'>
                <Label>{t('rbac.parentRolesLabel')}</Label>
                <p className='text-[11px] text-muted-foreground'>{t('rbac.parentRolesHint')}</p>
                <div className='max-h-40 space-y-1.5 overflow-y-auto rounded-md border p-2.5'>
                  {(allRolesQ.data ?? roles)
                    .filter((cand) => cand.roleId !== metaRole?.roleId && cand.name !== 'super_admin')
                    .map((cand) => (
                      <label key={cand.roleId} className='flex items-center gap-2 text-xs'>
                        <Checkbox
                          checked={metaParents.includes(cand.roleId)}
                          onCheckedChange={() => toggleMetaParent(cand.roleId)}
                        />
                        <span className='font-medium'>{cand.name}</span>
                      </label>
                    ))}
                </div>
              </div>
            </div>
            <DialogFooter>
              <Button variant='outline' onClick={() => setMetaRole(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                disabled={!metaName.trim() || updateRoleMetaMut.isPending}
                onClick={() => updateRoleMetaMut.mutate()}
                data-testid='rbac-save-meta-btn'
              >
                {t('common.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <RoleAssignmentsSheet
          role={assignmentsRole}
          open={Boolean(assignmentsRole)}
          onOpenChange={(open) => !open && setAssignmentsRole(null)}
        />

        <ConfirmDialog
          open={Boolean(deleteRoleTarget)}
          onOpenChange={(o) => !o && setDeleteRoleTarget(null)}
          title={t('common.delete')}
          desc={(() => {
            const base = t('rbac.deleteRoleConfirm', { name: deleteRoleTarget?.name ?? '' })
            const imp = deleteRoleImpactQ.data
            if (!imp) return base
            const aclRules =
              imp.domainImpacts.find((d) => d.domain === 'acl')?.counts?.rules ?? 0
            if (imp.assignedUsers === 0 && imp.teamBindings === 0 && aclRules === 0) return base
            return `${base} ${t('rbac.deleteRoleImpactSummary', {
              users: imp.assignedUsers,
              teams: imp.teamBindings,
              aclRules,
            })}`
          })()}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          destructive
          isLoading={deleteRoleMut.isPending}
          handleConfirm={() => deleteRoleTarget && deleteRoleMut.mutate(deleteRoleTarget.roleId)}
        />

        <ConfirmDialog
          open={Boolean(deletePermTarget)}
          onOpenChange={(o) => !o && setDeletePermTarget(null)}
          title={t('common.delete')}
          desc={t('rbac.deletePermConfirm', { code: deletePermTarget?.code ?? '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          destructive
          isLoading={deletePermMut.isPending}
          handleConfirm={() =>
            deletePermTarget && deletePermMut.mutate(deletePermTarget.permissionId)
          }
        />

        <ConfirmDialog
          open={Boolean(templateConfirmTarget)}
          onOpenChange={(o) => !o && setTemplateConfirmTarget(null)}
          title={t('rbac.templateConfirmTitle')}
          desc={t('rbac.templateConfirmDesc', {
            name: templateConfirmTarget?.name ?? '',
            count: templateConfirmTarget?.permissions.length ?? 0,
          })}
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          isLoading={applyingTpl !== null}
          handleConfirm={() =>
            templateConfirmTarget && void handleApplyTemplate(templateConfirmTarget)
          }
        />
      </Main>
    </>
  )
}
