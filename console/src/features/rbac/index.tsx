import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
  })

  const createPermMut = useMutation({
    mutationFn: adminAPI.createRbacPermission,
    onSuccess: () => {
      toast.success(t('common.success'))
      setPermCode('')
      setPermDesc('')
      void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
    },
  })

  const roles = rolesQ.data ?? []
  const perms = permsQ.data ?? []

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
              <Button type='submit' className='gap-1'>
                <Plus className='size-4' />
                <span>{t('rbac.createRole')}</span>
              </Button>
            </form>

            <div className='grid gap-3 md:grid-cols-2'>
              {roles.map((r) => (
                <Card key={r.roleId}>
                  <CardHeader className='flex flex-row items-center justify-between space-y-0 pb-2'>
                    <CardTitle className='text-base'>{r.name}</CardTitle>
                    <Button
                      size='icon'
                      variant='ghost'
                      className='h-7 w-7 text-destructive'
                      onClick={async () => {
                        await adminAPI.deleteRbacRole(r.roleId)
                        void qc.invalidateQueries({ queryKey: ['rbac-roles'] })
                      }}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  </CardHeader>
                  <CardContent className='space-y-2 text-xs'>
                    {r.description && <p className='text-muted-foreground'>{r.description}</p>}
                    <div className='flex flex-wrap gap-1'>
                      {(r.permissions ?? []).map((p) => (
                        <Badge key={p} variant='secondary' className='font-mono text-[11px]'>
                          {p}
                        </Badge>
                      ))}
                    </div>
                  </CardContent>
                </Card>
              ))}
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
              <Button type='submit' className='gap-1'>
                <Plus className='size-4' />
                <span>{t('rbac.createPerm')}</span>
              </Button>
            </form>

            <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
              {perms.map((p) => (
                <div
                  key={p.permissionId}
                  className='flex items-center justify-between rounded-lg border bg-card p-3 text-xs'
                >
                  <div className='min-w-0'>
                    <p className='truncate font-mono font-medium'>{p.code}</p>
                    <p className='truncate text-muted-foreground'>{p.description || '—'}</p>
                  </div>
                  {!p.assigned && (
                    <Button
                      size='icon'
                      variant='ghost'
                      className='h-7 w-7 shrink-0 text-destructive'
                      onClick={async () => {
                        await adminAPI.deleteRbacPermission(p.permissionId)
                        void qc.invalidateQueries({ queryKey: ['rbac-perms'] })
                      }}
                    >
                      <Trash2 className='size-3.5' />
                    </Button>
                  )}
                </div>
              ))}
            </div>
          </TabsContent>
        </Tabs>
      </Main>
    </>
  )
}
