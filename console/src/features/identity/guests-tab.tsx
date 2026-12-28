import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CalendarPlus, Loader2, Plus, Save, Trash2, UserPlus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { publicSiteConfigQuery } from '@/lib/site-config'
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
import { Switch } from '@/components/ui/switch'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { QueryErrorTableRow } from '@/components/query-error-state'

interface GuestsTabProps {
  canWrite: boolean
  federationCfg?: adminAPI.RuntimeConfigNamespaceView
  federationReady?: boolean
}

export function GuestsTab({
  canWrite,
  federationCfg,
  federationReady = Boolean(federationCfg),
}: GuestsTabProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  const [maxExpiryDraft, setMaxExpiryDraft] = useState<string | null>(null)
  const [inviteOpen, setInviteOpen] = useState(false)
  const [email, setEmail] = useState('')
  const [nickname, setNickname] = useState('')
  const [selectedSpaceIds, setSelectedSpaceIds] = useState<string[]>([])
  const [expiryDays, setExpiryDays] = useState(30)
  const [requireMfa, setRequireMfa] = useState(true)
  const [revokeTarget, setRevokeTarget] = useState<adminAPI.ExternalGuest | null>(null)

  const guestsQ = useQuery({
    queryKey: ['admin-identity-guests'],
    queryFn: () => adminAPI.listExternalGuests(),
  })

  const spacesQ = useQuery({
    queryKey: ['admin-spaces-for-guests'],
    queryFn: () => adminAPI.adminListSpaces(false),
    enabled: inviteOpen,
  })

  const effectiveCfg = useMemo(
    () => ({ ...(federationCfg?.values ?? {}), ...(draft ?? {}) }),
    [federationCfg?.values, draft],
  )

  const saveCfgMut = useMutation({
    mutationFn: () => {
      if (!federationReady) {
        return Promise.reject(new Error(t('common.loadError')))
      }
      const rawDays =
        maxExpiryDraft !== null
          ? Number(maxExpiryDraft)
          : Number(effectiveCfg.guestMaxExpiryDays ?? 90)
      const clampedDays = Number.isFinite(rawDays)
        ? Math.min(365, Math.max(1, Math.trunc(rawDays)))
        : 90
      return adminAPI.putRuntimeConfigNamespace(
        'identity.federation',
        { ...effectiveCfg, guestMaxExpiryDays: clampedDays },
        t('identity.changeNoteGuests'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'identity.federation'], saved)
      setDraft(null)
      setMaxExpiryDraft(null)
      toast.success(t('identity.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'identity.federation'] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const inviteMut = useMutation({
    mutationFn: () =>
      adminAPI.createExternalGuest({
        email: email.trim(),
        nickname: nickname.trim() || undefined,
        spaceIds: selectedSpaceIds,
        expiryDays,
        requireMfa,
      }),
    onSuccess: () => {
      toast.success(t('identity.guestInvitedToast'))
      setInviteOpen(false)
      setEmail('')
      setNickname('')
      setSelectedSpaceIds([])
      void qc.invalidateQueries({ queryKey: ['admin-identity-guests'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const extendMut = useMutation({
    mutationFn: (guestId: string) => adminAPI.updateExternalGuest(guestId, { extendDays: 30 }),
    onSuccess: () => {
      toast.success(t('identity.guestExtendedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-guests'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeMut = useMutation({
    mutationFn: (guestId: string) => adminAPI.revokeExternalGuest(guestId),
    onSuccess: () => {
      setRevokeTarget(null)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-guests'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const guests = guestsQ.data ?? []

  return (
    <div className='space-y-4'>
      {/* Guest Policy */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('identity.guestsPolicyTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('identity.guestsPolicyDesc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-3'>
          <div className='grid gap-3 md:grid-cols-2'>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <Label className='text-xs font-medium'>{t('identity.guestsEnabled')}</Label>
              <Switch
                disabled={!canWrite}
                checked={
                  effectiveCfg.guestsEnabled === undefined ? true : Boolean(effectiveCfg.guestsEnabled)
                }
                onCheckedChange={(v) => setDraft({ ...effectiveCfg, guestsEnabled: v })}
              />
            </div>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <Label className='text-xs font-medium'>{t('identity.guestRequireMfa')}</Label>
              <Switch
                disabled={!canWrite}
                checked={
                  effectiveCfg.guestRequireMfa === undefined
                    ? true
                    : Boolean(effectiveCfg.guestRequireMfa)
                }
                onCheckedChange={(v) => setDraft({ ...effectiveCfg, guestRequireMfa: v })}
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.guestAllowedDomains')}</Label>
              <Input
                disabled={!canWrite}
                value={String(effectiveCfg.guestAllowedDomains ?? '')}
                placeholder='partner.com, vendor.io'
                onChange={(e) => setDraft({ ...effectiveCfg, guestAllowedDomains: e.target.value })}
                className='h-8 font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.guestMaxExpiryDays')}</Label>
              <Input
                disabled={!canWrite}
                type='number'
                min={1}
                max={365}
                value={maxExpiryDraft ?? String(effectiveCfg.guestMaxExpiryDays ?? 90)}
                onChange={(e) => setMaxExpiryDraft(e.target.value)}
                onBlur={() => {
                  if (maxExpiryDraft === null) return
                  const n = Number(maxExpiryDraft)
                  const clamped = Number.isFinite(n)
                    ? Math.min(365, Math.max(1, Math.trunc(n)))
                    : 90
                  setDraft({ ...effectiveCfg, guestMaxExpiryDays: clamped })
                  setMaxExpiryDraft(null)
                }}
                className='h-8 font-mono text-xs'
              />
            </div>
          </div>

          {canWrite && (
            <div className='flex justify-end'>
              <Button
                type='button'
                size='sm'
                disabled={saveCfgMut.isPending || !federationReady}
                onClick={() => saveCfgMut.mutate()}
              >
                {saveCfgMut.isPending ? (
                  <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                ) : (
                  <Save className='mr-1.5 size-3.5' />
                )}
                {t('common.save')}
              </Button>
            </div>
          )}
        </CardContent>
      </Card>

      {/* External Guests Table */}
      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <UserPlus className='size-4 text-primary' />
              <span>{t('identity.guestsListTitle')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>{t('identity.guestsListDesc')}</CardDescription>
          </div>
          {canWrite && (
            <Button
              type='button'
              size='sm'
              onClick={() => setInviteOpen(true)}
              data-testid='identity-invite-guest-btn'
            >
              <Plus className='mr-1.5 size-3.5' />
              {t('identity.inviteGuestBtn')}
            </Button>
          )}
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('identity.colGuest')}</TableHead>
                  <TableHead>{t('identity.colSpaces')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('identity.colExpiresAt')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {guestsQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={5}
                    error={guestsQ.error}
                    onRetry={() => void guestsQ.refetch()}
                    isRetrying={guestsQ.isFetching}
                    testId='identity-guests-error'
                  />
                ) : guests.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-6 text-center text-xs text-muted-foreground'>
                      {guestsQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  guests.map((g) => (
                    <TableRow key={g.guestId} data-testid={`identity-guest-${g.guestId}`}>
                      <TableCell>
                        <div className='font-medium'>{g.nickname || g.email}</div>
                        <div className='font-mono text-xs text-muted-foreground'>{g.email}</div>
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-wrap gap-1'>
                          {(g.spaceIds ?? []).length > 0 ? (
                            (g.spaceIds ?? []).map((sid) => (
                              <Badge key={sid} variant='outline' className='font-mono text-[10px]'>
                                {sid}
                              </Badge>
                            ))
                          ) : (
                            <span className='text-xs text-muted-foreground'>—</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className='flex gap-1'>
                          <Badge
                            variant={
                              g.status === 'active'
                                ? 'secondary'
                                : g.status === 'expired'
                                  ? 'outline'
                                  : 'destructive'
                            }
                            className='text-[10px]'
                          >
                            {g.status}
                          </Badge>
                          {g.requireMfa && (
                            <Badge variant='outline' className='text-[10px]'>
                              MFA
                            </Badge>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {new Date(g.expiresAt).toLocaleString()}
                      </TableCell>
                      <TableCell className='text-right'>
                        {canWrite && g.status !== 'revoked' && (
                          <div className='flex justify-end gap-1'>
                            <Button
                              type='button'
                              size='sm'
                              variant='outline'
                              className='h-7 text-xs'
                              disabled={extendMut.isPending}
                              onClick={() => extendMut.mutate(g.guestId)}
                            >
                              <CalendarPlus className='mr-1 size-3' />
                              +30d
                            </Button>
                            <Button
                              type='button'
                              size='sm'
                              variant='ghost'
                              className='h-7 text-destructive'
                              onClick={() => setRevokeTarget(g)}
                            >
                              <Trash2 className='size-3.5' />
                            </Button>
                          </div>
                        )}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <Dialog open={inviteOpen} onOpenChange={setInviteOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('identity.inviteGuestBtn')}</DialogTitle>
            <DialogDescription>{t('identity.inviteGuestDesc')}</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              inviteMut.mutate()
            }}
            className='space-y-3'
          >
            <div className='space-y-1'>
              <Label className='text-xs'>Email</Label>
              <Input
                type='email'
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder='auditor@partner.com'
                data-testid='identity-guest-email-input'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('users.nickname')}</Label>
              <Input
                value={nickname}
                onChange={(e) => setNickname(e.target.value)}
                placeholder='External Auditor'
              />
            </div>
            <div className='space-y-1.5'>
              <Label className='text-xs'>{t('identity.guestSpacesInput')}</Label>
              <div className='max-h-40 space-y-1 overflow-y-auto rounded-md border p-2'>
                {(spacesQ.data ?? []).length === 0 ? (
                  <p className='text-xs text-muted-foreground'>{t('common.noData')}</p>
                ) : (
                  (spacesQ.data ?? []).map((sp) => {
                    const checked = selectedSpaceIds.includes(sp.spaceId)
                    return (
                      <label
                        key={sp.spaceId}
                        className='flex cursor-pointer items-center justify-between gap-2 rounded px-1.5 py-1 text-xs hover:bg-muted/60'
                      >
                        <span className='flex items-center gap-2 truncate'>
                          <input
                            type='checkbox'
                            checked={checked}
                            onChange={() =>
                              setSelectedSpaceIds((prev) =>
                                checked
                                  ? prev.filter((id) => id !== sp.spaceId)
                                  : [...prev, sp.spaceId],
                              )
                            }
                          />
                          <span className='truncate font-medium'>{sp.name}</span>
                        </span>
                        <span className='shrink-0 font-mono text-[10px] text-muted-foreground'>
                          {sp.slug}
                        </span>
                      </label>
                    )
                  })
                )}
              </div>
            </div>
            <div className='grid grid-cols-2 gap-3'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.expiryDaysLabel')}</Label>
                <Input
                  type='number'
                  min={1}
                  max={365}
                  value={expiryDays}
                  onChange={(e) => setExpiryDays(Number(e.target.value) || 30)}
                />
              </div>
              <label className='flex items-center gap-2 pt-5 text-xs'>
                <Switch checked={requireMfa} onCheckedChange={setRequireMfa} />
                <span>{t('identity.guestRequireMfa')}</span>
              </label>
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setInviteOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='submit'
                disabled={inviteMut.isPending}
                data-testid='identity-guest-submit-btn'
              >
                {inviteMut.isPending ? t('common.saving') : t('identity.inviteGuestBtn')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        onOpenChange={(v) => {
          if (!v) setRevokeTarget(null)
        }}
        title={t('identity.revokeGuestTitle')}
        desc={t('identity.revokeGuestDesc', { email: revokeTarget?.email || '' })}
        destructive
        isLoading={revokeMut.isPending}
        handleConfirm={() => {
          if (revokeTarget) revokeMut.mutate(revokeTarget.guestId)
        }}
      />
    </div>
  )
}
