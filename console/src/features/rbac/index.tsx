import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Shield, SlidersHorizontal, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { groupPermissions, permissionLabel } from '@/lib/rbac-i18n'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConsoleHeader } from '@/components/console-header'
import { Main } from '@/components/layout/main'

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

  const rolesQ = useQuery({
    queryKey: ['rbac-roles'],
    queryFn: () => adminAPI.listRbacRoles(),
  })
  const permsQ = useQuery({
    queryKey: ['rbac-perms'],
    queryFn: () => adminAPI.listRbacPermissions(),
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

  const roles = rolesQ.data ?? []
  const perms = permsQ.data ?? []
  const groupedPerms = groupPermissions(perms)

  const openRolePermsDialog = (role: adminAPI.RbacRole) => {
    setEditingRole(role)
    setSelectedPerms([...(role.permissions ?? [])])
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
              {t('rbac.rolesTab')} ({roles.length})
            </TabsTrigger>
            <TabsTrigger value='perms'>
              {t('rbac.permsTab')} ({perms.length})
            </TabsTrigger>
          </TabsList>

          <TabsContent value='roles' className='space-y-4'>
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

            <div className='grid gap-3 md:grid-cols-2'>
              {roles.map((r) => {
                const isSuperAdmin = r.name === 'super_admin'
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
                          <Button
                            size='icon'
                            variant='ghost'
                            className='h-7 w-7 text-destructive'
                            onClick={async () => {
                              try {
                                await adminAPI.deleteRbacRole(r.roleId)
                                toast.success(t('common.success'))
                                void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
                              } catch (err) {
                                toast.error(parseAdminError(err).message)
                              }
                            }}
                          >
                            <Trash2 className='size-3.5' />
                          </Button>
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
          </TabsContent>

          <TabsContent value='perms' className='space-y-4'>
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
                            onClick={async () => {
                              try {
                                await adminAPI.deleteRbacPermission(p.permissionId)
                                toast.success(t('common.success'))
                                void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
                              } catch (err) {
                                toast.error(parseAdminError(err).message)
                              }
                            }}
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
              {groupedPerms.length === 0 ? (
                <p className='py-6 text-center text-xs text-muted-foreground'>
                  {t('common.empty')}
                </p>
              ) : (
                groupedPerms.map((grp) => {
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
      </Main>
    </>
  )
}
