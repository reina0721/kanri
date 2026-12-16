import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Building2, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { fetchAdminTeamOptions } from '@/lib/entity-pickers'
import { RemoteMultiSelect } from '@/components/remote-entity-combobox'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

interface BulkTeamsDialogProps {
  open: boolean
  users: adminAPI.UserProfile[]
  onOpenChange: (open: boolean) => void
  onCompleted: (res: adminAPI.BulkUsersTeamsResult) => void
}

export function BulkTeamsDialog({
  open,
  users,
  onOpenChange,
  onCompleted,
}: BulkTeamsDialogProps) {
  const { t } = useTranslation()
  const [mode, setMode] = useState<'add' | 'remove' | 'replace'>('add')
  const [role, setRole] = useState<'member' | 'manager' | 'owner'>('member')
  const [teamIds, setTeamIds] = useState<string[]>([])
  const [teamLabels, setTeamLabels] = useState<Record<string, string>>({})

  const bulkTeamsMut = useMutation({
    mutationFn: () =>
      adminAPI.bulkMutateUsersTeams({
        accountIds: users.map((u) => u.accountId),
        teamIds,
        mode,
        role: mode === 'remove' ? undefined : role,
      }),
    onSuccess: (res) => {
      setTeamIds([])
      setTeamLabels({})
      setMode('add')
      setRole('member')
      onOpenChange(false)
      onCompleted(res)
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen && !bulkTeamsMut.isPending) {
      setTeamIds([])
      setTeamLabels({})
      setMode('add')
      setRole('member')
    }
    onOpenChange(nextOpen)
  }

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className='sm:max-w-md' data-testid='users-bulk-teams-dialog'>
        <DialogHeader>
          <DialogTitle className='flex items-center gap-2'>
            <Building2 className='size-5 text-primary' />
            <span>{t('users.bulkTeams.title', { count: users.length })}</span>
          </DialogTitle>
          <DialogDescription>{t('users.bulkTeams.desc')}</DialogDescription>
        </DialogHeader>

        <div className='space-y-4 py-1'>
          <div className='space-y-1.5'>
            <Label>{t('users.bulk.modeLabel')}</Label>
            <Select value={mode} onValueChange={(v) => setMode(v as 'add' | 'remove' | 'replace')}>
              <SelectTrigger data-testid='users-bulk-teams-mode'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value='add'>{t('users.bulk.modes.add')}</SelectItem>
                <SelectItem value='replace'>{t('users.bulk.modes.replace')}</SelectItem>
                <SelectItem value='remove'>{t('users.bulk.modes.remove')}</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className='space-y-1.5'>
            <Label>{t('users.teamsLabel')}</Label>
            <RemoteMultiSelect
              queryKeyPrefix='users-bulk-teams'
              fetchPage={fetchAdminTeamOptions}
              values={teamIds}
              selectedLabels={teamLabels}
              placeholder={t('users.teamsPlaceholder')}
              searchPlaceholder={t('combobox.searchTeams')}
              testId='users-bulk-teams-select'
              onChange={(vals, opts) => {
                setTeamIds(vals)
                if (opts.length > 0) {
                  setTeamLabels((prev) => {
                    const next = { ...prev }
                    for (const o of opts) next[o.value] = o.label
                    return next
                  })
                }
              }}
            />
          </div>

          {mode !== 'remove' && (
            <div className='space-y-1.5'>
              <Label>{t('teams.memberRole')}</Label>
              <Select value={role} onValueChange={(v) => setRole(v as 'member' | 'manager' | 'owner')}>
                <SelectTrigger data-testid='users-bulk-teams-role'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='member'>{t('teams.memberRoles.member')}</SelectItem>
                  <SelectItem value='manager'>{t('teams.memberRoles.manager')}</SelectItem>
                  <SelectItem value='owner'>{t('teams.memberRoles.owner')}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button type='button' variant='outline' onClick={() => handleClose(false)} disabled={bulkTeamsMut.isPending}>
            {t('common.cancel')}
          </Button>
          <Button
            type='button'
            disabled={
              users.length === 0 ||
              bulkTeamsMut.isPending ||
              (mode !== 'replace' && teamIds.length === 0)
            }
            onClick={() => bulkTeamsMut.mutate()}
            data-testid='users-bulk-teams-submit'
          >
            {bulkTeamsMut.isPending && <Loader2 className='mr-1.5 size-4 animate-spin' />}
            {t('common.confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
