import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  Pencil,
  Plus,
  Shield,
  SlidersHorizontal,
  Sparkles,
  Trash2,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { groupPermissions, permissionLabel } from '@/lib/rbac-i18n'
import { useDebouncedValue } from '@/hooks/use-debounced-value'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
import { ConfirmDialog } from '@/components/confirm-dialog'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

interface RoleTemplate {
  key: string
  name: string
  category: string
  permissions: string[]
}

const ROLE_TEMPLATES: RoleTemplate[] = [
  {
    key: 'org_admin',
    name: 'org_admin',
    category: 'governance',
    permissions: [
      'admin.users.read',
      'admin.users.create',
      'admin.users.write',
      'admin.users.delete',
      'admin.accounts.moderate',
      'admin.invitations.read',
      'admin.invitations.write',
      'admin.teams.write',
      'admin.sync.clients.read',
      'admin.sync.clients.write',
    ],
  },
  {
    key: 'space_acl_admin',
    name: 'space_acl_admin',
    category: 'governance',
    permissions: [
      'admin.users.read',
      'admin.spaces.read',
      'admin.spaces.write',
      'admin.spaces.override-acl',
      'admin.acl.presets.write',
    ],
  },
  {
    key: 'security_auditor',
    name: 'security_auditor',
    category: 'compliance',
    permissions: [
      'admin.users.read',
      'admin.spaces.read',
      'admin.sync.clients.read',
      'admin.rbac.roles.read',
      'admin.rbac.permissions.read',
      'admin.rbac.users.read',
      'admin.audit.read',
      'admin.cluster.read',
    ],
  },
  {
    key: 'ops_admin',
    name: 'ops_admin',
    category: 'operations',
    permissions: [
      'admin.storage.read',
      'admin.storage.write',
      'admin.runtimeconfig.read',
      'admin.runtimeconfig.write',
      'admin.featureflags.read',
      'admin.featureflags.write',
      'admin.system_update.read',
      'admin.system_update.manage',
      'admin.jobs.read',
      'admin.jobs.write',
      'admin.cluster.read',
      'admin.maintenance.read',
      'admin.maintenance.write',
      'admin.secrets.read',
    ],
  },
  {
    key: 'space_creator',
    name: 'space_creator',
    category: 'workspace',
    permissions: ['spaces.create'],
  },
]

export function RbacPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [roleName, setRoleName] = useState('')
  const [roleDesc, setRoleDesc] = useState('')
  const [permCode, setPermCode] = useState('')
  const [permDesc, setPermDesc] = useState('')

  // Role permission binding dialog state
  const [editingRole, setEditingRole] = useState<adminAPI.RbacRole | null>(null)
  const [selectedPerms, setSelectedPerms] = useState<string[]>([])

  // Role metadata edit dialog state
  const [metaRole, setMetaRole] = useState<adminAPI.RbacRole | null>(null)
  const [metaName, setMetaName] = useState('')
  const [metaDesc, setMetaDesc] = useState('')
  const [metaCategory, setMetaCategory] = useState('')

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
  const [deletePermTarget, setDeletePermTarget] = useState<adminAPI.RbacPermission | null>(null)
  const [templateConfirmTarget, setTemplateConfirmTarget] = useState<RoleTemplate | null>(null)
  const [applyingTpl, setApplyingTpl] = useState<string | null>(null)

  const rolesQ = useQuery({
    queryKey: ['rbac-roles', debouncedRoleSearch, rolePage, rolePageSize],
    queryFn: () =>
      adminAPI.listRbacRolesPaged({
        q: debouncedRoleSearch || undefined,
        page: rolePage,
        pageSize: rolePageSize,
      }),
  })
  const permsQ = useQuery({
    queryKey: ['rbac-perms', debouncedPermSearch, permPage, permPageSize],
    queryFn: () =>
      adminAPI.listRbacPermissionsPaged({
        q: debouncedPermSearch || undefined,
        page: permPage,
        pageSize: permPageSize,
      }),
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
    mutationFn: adminAPI.createRbacRole,
    onSuccess: () => {
      toast.success(t('common.success'))
      setRoleName('')
      setRoleDesc('')
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const updateRoleMetaMut = useMutation({
    mutationFn: () =>
      adminAPI.updateRbacRole(metaRole!.roleId, {
        name: metaName.trim(),
        description: metaDesc.trim(),
        category: metaCategory.trim(),
      }),
    onSuccess: () => {
      toast.success(t('common.success'))
      setMetaRole(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteRoleMut = useMutation({
    mutationFn: (roleId: string) => adminAPI.deleteRbacRole(roleId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteRoleTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const createPermMut = useMutation({
    mutationFn: adminAPI.createRbacPermission,
    onSuccess: () => {
      toast.success(t('common.success'))
      setPermCode('')
      setPermDesc('')
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deletePermMut = useMutation({
    mutationFn: (permissionId: string) => adminAPI.deleteRbacPermission(permissionId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeletePermTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const saveRolePermsMut = useMutation({
    mutationFn: ({ roleId, permissions }: { roleId: string; permissions: string[] }) =>
      adminAPI.setRolePermissions(roleId, permissions),
    onSuccess: () => {
      toast.success(t('rbac.permsSaved'))
      setEditingRole(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const roles = rolesQ.data?.items ?? []
  const rolesPageMeta = rolesQ.data?.page
  const perms = permsQ.data?.items ?? []
  const permsPageMeta = permsQ.data?.page
  const groupedPerms = groupPermissions(perms)
  const dialogGroupedPerms = groupPermissions(allPermsQ.data ?? perms)

  const openRolePermsDialog = (role: adminAPI.RbacRole) => {
    setEditingRole(role)
    setSelectedPerms([...(role.permissions ?? [])])
  }

  const openRoleMetaDialog = (role: adminAPI.RbacRole) => {
    setMetaRole(role)
    setMetaName(role.name)
    setMetaDesc(role.description || '')
    setMetaCategory(role.category || '')
  }

  const handleApplyTemplate = async (tpl: RoleTemplate) => {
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
        role = await adminAPI.createRbacRole({
          name: tpl.name,
          category: tpl.category,
          description: t(`rbac.templates.${tpl.key}.desc`),
        })
      }
      await adminAPI.setRolePermissions(role.roleId, validCodes)
      toast.success(t('rbac.templateApplied', { name: tpl.name, count: validCodes.length }))
      setTemplateConfirmTarget(null)
      void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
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

  return (
    <>
      <ConsoleHeader />
      <Main className='space-y-6'>
        <div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('rbac.title')}</h1>
          <p className='text-sm text-muted-foreground'>{t('rbac.subtitle')}</p>
        </div>

        <Tabs defaultValue='roles' className='space-y-4'>
          <TabsList>
            <TabsTrigger value='roles'>
              {t('rbac.rolesTab')} ({rolesPageMeta?.total ?? roles.length})
            </TabsTrigger>
            <TabsTrigger value='perms'>
              {t('rbac.permsTab')} ({permsPageMeta?.total ?? perms.length})
            </TabsTrigger>
          </TabsList>

          <TabsContent value='roles' className='space-y-4'>
            <Card>
              <CardHeader className='pb-3'>
                <CardTitle className='flex items-center gap-2 text-sm'>
                  <Sparkles className='size-4 text-primary' />
                  <span>{t('rbac.templatesTitle')}</span>
                </CardTitle>
                <CardDescription className='text-xs'>{t('rbac.templatesDesc')}</CardDescription>
              </CardHeader>
              <CardContent className='grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4'>
                {ROLE_TEMPLATES.map((tpl) => {
                  const exists = roles.some((r) => r.name === tpl.name)
                  return (
                    <div
                      key={tpl.key}
                      className='flex flex-col justify-between gap-2 rounded-lg border bg-muted/20 p-3 text-xs'
                    >
                      <div className='space-y-1'>
                        <div className='flex items-center justify-between gap-1'>
                          <span className='font-semibold'>
                            {t(`rbac.templates.${tpl.key}.title`)}
                          </span>
                          <Badge variant='outline' className='font-mono text-[10px]'>
                            {tpl.permissions.length}
                          </Badge>
                        </div>
                        <p className='text-[11px] text-muted-foreground'>
                          {t(`rbac.templates.${tpl.key}.desc`)}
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

            <div className='flex flex-wrap items-center justify-between gap-2'>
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

            <div className='grid gap-3 md:grid-cols-2'>
              {roles.map((r) => {
                const isSuperAdmin = r.name === 'super_admin'
                const isBuiltinUser = r.name === 'user'
                return (
                  <Card key={r.roleId}>
                    <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                      <div className='flex items-center gap-2'>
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
                      </div>
                      <div className='flex items-center gap-1'>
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
                        {!isSuperAdmin && (
                          <>
                            <Button
                              size='icon'
                              variant='ghost'
                              className='h-7 w-7'
                              onClick={() => openRoleMetaDialog(r)}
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
                                title={t('common.delete')}
                              >
                                <Trash2 className='size-3.5' />
                              </Button>
                            )}
                          </>
                        )}
                      </div>
                    </CardHeader>
                    <CardContent className='space-y-2 text-xs'>
                      {r.description && <p className='text-muted-foreground'>{r.description}</p>}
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
                              title={code}
                              className='text-[11px]'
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
              <div
                className='flex items-center justify-between text-xs text-muted-foreground'
                data-testid='rbac-roles-pagination'
              >
                <span>
                  {t('common.paginationSummary', {
                    page: rolesPageMeta.page,
                    total: rolesPageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={rolePage <= 1}
                    onClick={() => setRolePage((p) => Math.max(1, p - 1))}
                  >
                    <ChevronLeft className='mr-1 size-3.5' />
                    {t('common.prevPage')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={
                      !rolesPageMeta.hasMore && rolePage * rolePageSize >= rolesPageMeta.total
                    }
                    onClick={() => setRolePage((p) => p + 1)}
                  >
                    {t('common.nextPage')}
                    <ChevronRight className='ml-1 size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </TabsContent>

          <TabsContent value='perms' className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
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

            <div className='space-y-4'>
              {groupedPerms.map((grp) => (
                <div key={grp.groupKey} className='space-y-2'>
                  <h3 className='text-xs font-semibold tracking-wide text-muted-foreground uppercase'>
                    {t(`rbac.groups.${grp.groupKey}`, { defaultValue: grp.groupKey })}
                  </h3>
                  <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
                    {grp.items.map((p) => (
                      <div
                        key={p.permissionId}
                        className='flex items-center justify-between rounded-lg border bg-card p-3 text-xs'
                      >
                        <div className='min-w-0 space-y-0.5'>
                          <p className='truncate font-medium'>
                            {permissionLabel(t, p.code, p.description)}
                          </p>
                          <p className='truncate font-mono text-[11px] text-muted-foreground'>
                            {p.code}
                          </p>
                        </div>
                        {!p.assigned && (
                          <Button
                            size='icon'
                            variant='ghost'
                            className='h-7 w-7 shrink-0 text-destructive'
                            onClick={() => setDeletePermTarget(p)}
                          >
                            <Trash2 className='size-3.5' />
                          </Button>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>

            {permsPageMeta && permsPageMeta.total > permPageSize && (
              <div
                className='flex items-center justify-between text-xs text-muted-foreground'
                data-testid='rbac-perms-pagination'
              >
                <span>
                  {t('common.paginationSummary', {
                    page: permsPageMeta.page,
                    total: permsPageMeta.total,
                  })}
                </span>
                <div className='flex items-center gap-2'>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={permPage <= 1}
                    onClick={() => setPermPage((p) => Math.max(1, p - 1))}
                  >
                    <ChevronLeft className='mr-1 size-3.5' />
                    {t('common.prevPage')}
                  </Button>
                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    disabled={
                      !permsPageMeta.hasMore && permPage * permPageSize >= permsPageMeta.total
                    }
                    onClick={() => setPermPage((p) => p + 1)}
                  >
                    {t('common.nextPage')}
                    <ChevronRight className='ml-1 size-3.5' />
                  </Button>
                </div>
              </div>
            )}
          </TabsContent>
        </Tabs>

        <Dialog open={Boolean(editingRole)} onOpenChange={(v) => !v && setEditingRole(null)}>
          <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-2xl'>
            <DialogHeader>
              <DialogTitle>
                {t('rbac.configurePermsTitle', { role: editingRole?.name ?? '' })}
              </DialogTitle>
              <DialogDescription>{t('rbac.configurePermsDesc')}</DialogDescription>
            </DialogHeader>

            <div className='space-y-4 py-2'>
              {dialogGroupedPerms.length === 0 ? (
                <p className='py-6 text-center text-xs text-muted-foreground'>
                  {t('common.empty')}
                </p>
              ) : (
                dialogGroupedPerms.map((grp) => {
                  const groupCodes = grp.items.map((p) => p.code)
                  const allSelected = groupCodes.every((c) => selectedPerms.includes(c))
                  return (
                    <div key={grp.groupKey} className='space-y-2 rounded-lg border p-3'>
                      <div className='flex items-center justify-between'>
                        <span className='text-xs font-semibold'>
                          {t(`rbac.groups.${grp.groupKey}`, { defaultValue: grp.groupKey })}
                        </span>
                        <Button
                          type='button'
                          size='sm'
                          variant='ghost'
                          className='h-6 px-2 text-xs'
                          onClick={() => toggleGroup(groupCodes)}
                        >
                          {allSelected ? t('rbac.unselectGroup') : t('rbac.selectGroup')}
                        </Button>
                      </div>
                      <div className='grid gap-2 sm:grid-cols-2'>
                        {grp.items.map((p) => {
                          const checked = selectedPerms.includes(p.code)
                          return (
                            <label
                              key={p.code}
                              className={`flex cursor-pointer items-start gap-2 rounded-md border p-2 text-xs transition-colors ${
                                checked ? 'border-primary/40 bg-primary/5' : 'hover:bg-muted/40'
                              }`}
                            >
                              <input
                                type='checkbox'
                                checked={checked}
                                onChange={() => togglePerm(p.code)}
                                className='mt-0.5 accent-primary'
                              />
                              <div className='min-w-0'>
                                <p className='font-medium'>
                                  {permissionLabel(t, p.code, p.description)}
                                </p>
                                <p className='truncate font-mono text-[10px] text-muted-foreground'>
                                  {p.code}
                                </p>
                              </div>
                            </label>
                          )
                        })}
                      </div>
                    </div>
                  )
                })
              )}
            </div>

            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setEditingRole(null)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='button'
                disabled={saveRolePermsMut.isPending || !editingRole}
                onClick={() => {
                  if (!editingRole) return
                  saveRolePermsMut.mutate({
                    roleId: editingRole.roleId,
                    permissions: selectedPerms,
                  })
                }}
                data-testid='rbac-save-perms-btn'
              >
                {saveRolePermsMut.isPending ? t('common.loading') : t('common.save')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <Dialog open={metaRole !== null} onOpenChange={(o) => !o && setMetaRole(null)}>
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {t('common.edit')} · {metaRole?.name}
              </DialogTitle>
            </DialogHeader>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                updateRoleMetaMut.mutate()
              }}
              className='space-y-3'
            >
              <div className='space-y-1'>
                <Label>{t('rbac.roleName')}</Label>
                <Input
                  value={metaName}
                  onChange={(e) => setMetaName(e.target.value)}
                  disabled={metaRole?.name === 'user'}
                  required
                />
              </div>
              <div className='space-y-1'>
                <Label>{t('rbac.category')}</Label>
                <Input value={metaCategory} onChange={(e) => setMetaCategory(e.target.value)} />
              </div>
              <div className='space-y-1'>
                <Label>{t('rbac.description')}</Label>
                <Input value={metaDesc} onChange={(e) => setMetaDesc(e.target.value)} />
              </div>
              <DialogFooter>
                <Button type='button' variant='outline' onClick={() => setMetaRole(null)}>
                  {t('common.cancel')}
                </Button>
                <Button type='submit' disabled={updateRoleMetaMut.isPending}>
                  {updateRoleMetaMut.isPending ? t('common.saving') : t('common.save')}
                </Button>
              </DialogFooter>
            </form>
          </DialogContent>
        </Dialog>

        <ConfirmDialog
          open={templateConfirmTarget !== null}
          onOpenChange={(o) => !o && setTemplateConfirmTarget(null)}
          destructive
          title={t('rbac.templateConfirmTitle')}
          desc={t('rbac.templateConfirmDesc', {
            name: templateConfirmTarget?.name || '',
            count: templateConfirmTarget?.permissions.length ?? 0,
          })}
          confirmText={t('common.confirm')}
          cancelBtnText={t('common.cancel')}
          isLoading={applyingTpl !== null}
          handleConfirm={() =>
            templateConfirmTarget && void handleApplyTemplate(templateConfirmTarget)
          }
        />

        <ConfirmDialog
          open={deleteRoleTarget !== null}
          onOpenChange={(o) => !o && setDeleteRoleTarget(null)}
          destructive
          title={t('common.delete')}
          desc={t('rbac.deleteRoleConfirm', { name: deleteRoleTarget?.name || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deleteRoleMut.isPending}
          handleConfirm={() => deleteRoleTarget && deleteRoleMut.mutate(deleteRoleTarget.roleId)}
        />

        <ConfirmDialog
          open={deletePermTarget !== null}
          onOpenChange={(o) => !o && setDeletePermTarget(null)}
          destructive
          title={t('common.delete')}
          desc={t('rbac.deletePermConfirm', { code: deletePermTarget?.code || '' })}
          confirmText={t('common.delete')}
          cancelBtnText={t('common.cancel')}
          isLoading={deletePermMut.isPending}
          handleConfirm={() =>
            deletePermTarget && deletePermMut.mutate(deletePermTarget.permissionId)
          }
        />
      </Main>
    </>
  )
}
