import { useQuery } from '@tanstack/react-query'
import { Building2, Shield, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { formatTimestamp } from '@/lib/format-date'
import { Badge } from '@/components/ui/badge'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

interface RoleAssignmentsSheetProps {
  role: adminAPI.RbacRole | null
  open: boolean
  onOpenChange: (open: boolean) => void
}

export function RoleAssignmentsSheet({ role, open, onOpenChange }: RoleAssignmentsSheetProps) {
  const { t, i18n } = useTranslation()

  const assignmentsQ = useQuery({
    queryKey: ['rbac-role-assignments', role?.roleId],
    queryFn: () => adminAPI.listRbacRoleAssignments(role!.roleId, { page: 1, pageSize: 100 }),
    enabled: open && Boolean(role),
  })

  const data = assignmentsQ.data

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='sm:max-w-lg'>
        <SheetHeader>
          <SheetTitle className='flex items-center gap-2'>
            <Shield className='size-4 text-primary' />
            <span>{t('rbac.assignmentsTitle', { role: role?.name ?? '' })}</span>
          </SheetTitle>
          <SheetDescription>{role?.description || role?.roleId}</SheetDescription>
        </SheetHeader>

        {assignmentsQ.isLoading ? (
          <p className='py-8 text-center text-xs text-muted-foreground'>{t('common.loading')}</p>
        ) : (
          <Tabs defaultValue='users' className='mt-4 space-y-3'>
            <TabsList className='grid w-full grid-cols-2'>
              <TabsTrigger value='users'>
                <Users className='mr-1.5 size-3.5' />
                {t('rbac.assignmentsUsersTab', { count: data?.usersTotal ?? 0 })}
              </TabsTrigger>
              <TabsTrigger value='teams'>
                <Building2 className='mr-1.5 size-3.5' />
                {t('rbac.assignmentsTeamsTab', { count: data?.teamsTotal ?? 0 })}
              </TabsTrigger>
            </TabsList>

            <TabsContent value='users' className='max-h-[70vh] space-y-2 overflow-y-auto pr-1'>
              {(data?.users ?? []).length === 0 ? (
                <p className='py-8 text-center text-xs text-muted-foreground'>
                  {t('rbac.noAssignedUsers')}
                </p>
              ) : (
                (data?.users ?? []).map((u) => (
                  <div
                    key={u.accountId}
                    className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'
                  >
                    <div>
                      <div className='font-medium'>
                        {u.email || u.accountId}{' '}
                        {u.uid ? (
                          <span className='font-mono text-muted-foreground'>#{u.uid}</span>
                        ) : null}
                      </div>
                      {u.note && <div className='text-[11px] text-muted-foreground'>{u.note}</div>}
                    </div>
                    <div className='flex items-center gap-1'>
                      <Badge variant='outline' className='text-[10px]'>
                        {t(`rbac.scopes.${u.scopeKind || 'global'}`)}
                      </Badge>
                      {u.expiresAt && (
                        <Badge variant='secondary' className='text-[10px]'>
                          {formatTimestamp(u.expiresAt, i18n.language)}
                        </Badge>
                      )}
                    </div>
                  </div>
                ))
              )}
            </TabsContent>

            <TabsContent value='teams' className='max-h-[70vh] space-y-2 overflow-y-auto pr-1'>
              {(data?.teamBindings ?? []).length === 0 ? (
                <p className='py-8 text-center text-xs text-muted-foreground'>
                  {t('rbac.noAssignedTeams')}
                </p>
              ) : (
                (data?.teamBindings ?? []).map((b) => (
                  <div
                    key={b.bindingId}
                    className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'
                  >
                    <div>
                      <div className='font-medium'>{b.teamName || b.teamId}</div>
                      <div className='text-[11px] text-muted-foreground'>
                        {b.memberRoles.length > 0
                          ? b.memberRoles.map((r) => t(`teams.memberRoles.${r}`)).join(', ')
                          : t('rbac.bindingAllMembers')}
                      </div>
                    </div>
                    <div className='flex items-center gap-1'>
                      <Badge variant='secondary' className='text-[10px]'>
                        {t(`rbac.scopes.${b.scopeKind || 'global'}`)}
                      </Badge>
                      {b.includeSubteams && (
                        <Badge variant='outline' className='text-[10px]'>
                          {t('rbac.bindingIncludeSubteams')}
                        </Badge>
                      )}
                    </div>
                  </div>
                ))
              )}
            </TabsContent>
          </Tabs>
        )}
      </SheetContent>
    </Sheet>
  )
}
