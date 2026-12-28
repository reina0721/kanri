import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, Copy, Loader2, Plus, RotateCw, Save, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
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

interface ServiceAccountsTabProps {
  canWrite: boolean
  federationCfg?: adminAPI.RuntimeConfigNamespaceView
  federationReady?: boolean
}

export function ServiceAccountsTab({
  canWrite,
  federationCfg,
  federationReady = Boolean(federationCfg),
}: ServiceAccountsTabProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  const [ttlDraft, setTtlDraft] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [scopesText, setScopesText] = useState('spaces:read, spaces:write')
  const [revealedSecret, setRevealedSecret] = useState<{
    clientId?: string
    clientSecret: string
  } | null>(null)
  const [rotateTarget, setRotateTarget] = useState<adminAPI.ServiceAccount | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<adminAPI.ServiceAccount | null>(null)

  const saQ = useQuery({
    queryKey: ['admin-identity-service-accounts'],
    queryFn: () => adminAPI.listServiceAccounts(),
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
      const rawTtl = ttlDraft !== null ? Number(ttlDraft) : Number(effectiveCfg.oauthTokenTtlSeconds ?? 3600)
      const clampedTtl = Number.isFinite(rawTtl)
        ? Math.min(86400, Math.max(300, Math.trunc(rawTtl)))
        : 3600
      return adminAPI.putRuntimeConfigNamespace(
        'identity.federation',
        { ...effectiveCfg, oauthTokenTtlSeconds: clampedTtl },
        t('identity.changeNoteServiceAccounts'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'identity.federation'], saved)
      setDraft(null)
      setTtlDraft(null)
      toast.success(t('identity.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'identity.federation'] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const createMut = useMutation({
    mutationFn: () =>
      adminAPI.createServiceAccount({
        name: name.trim(),
        description: description.trim() || undefined,
        scopes: scopesText
          .split(/[\s,]+/)
          .map((s) => s.trim())
          .filter(Boolean),
      }),
    onSuccess: (created) => {
      setRevealedSecret({ clientId: created.clientId, clientSecret: created.clientSecret })
      setCreateOpen(false)
      setName('')
      setDescription('')
      toast.success(t('identity.saCreatedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-service-accounts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const rotateMut = useMutation({
    mutationFn: (sa: adminAPI.ServiceAccount) =>
      adminAPI.rotateServiceAccountSecret(sa.serviceAccountId).then((res) => ({
        clientId: sa.clientId,
        clientSecret: res.clientSecret,
      })),
    onSuccess: (res) => {
      setRotateTarget(null)
      setRevealedSecret(res)
      toast.success(t('identity.saRotatedToast'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-service-accounts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeMut = useMutation({
    mutationFn: (saId: string) => adminAPI.revokeServiceAccount(saId),
    onSuccess: () => {
      setRevokeTarget(null)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-service-accounts'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const copyText = async (val: string) => {
    const ok = await copyTextToClipboard(val)
    if (ok) toast.success(t('identity.copied'))
    else toast.error(t('identity.copyFailed'))
  }

  return (
    <div className='space-y-4'>
      {/* OAuth 2.0 Service Account Policy */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('identity.saPolicyTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('identity.saPolicyDesc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-3'>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <Label className='text-xs font-medium'>{t('identity.saEnabled')}</Label>
              <Switch
                disabled={!canWrite}
                checked={
                  effectiveCfg.serviceAccountsEnabled === undefined
                    ? true
                    : Boolean(effectiveCfg.serviceAccountsEnabled)
                }
                onCheckedChange={(v) => setDraft({ ...effectiveCfg, serviceAccountsEnabled: v })}
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.oauthTokenTtlSeconds')}</Label>
              <Input
                disabled={!canWrite}
                type='number'
                min={300}
                max={86400}
                value={ttlDraft ?? String(effectiveCfg.oauthTokenTtlSeconds ?? 3600)}
                onChange={(e) => setTtlDraft(e.target.value)}
                onBlur={() => {
                  if (ttlDraft === null) return
                  const n = Number(ttlDraft)
                  const clamped = Number.isFinite(n)
                    ? Math.min(86400, Math.max(300, Math.trunc(n)))
                    : 3600
                  setDraft({ ...effectiveCfg, oauthTokenTtlSeconds: clamped })
                  setTtlDraft(null)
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

      {/* Revealed one-time secret banner */}
      {revealedSecret && (
        <div
          className='space-y-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs'
          data-testid='identity-sa-revealed-secret'
        >
          <p className='font-semibold text-amber-800 dark:text-amber-300'>
            {t('identity.oneTimeSecretWarning')}
          </p>
          {revealedSecret.clientId && (
            <div className='flex items-center gap-2'>
              <span className='w-24 text-muted-foreground'>Client ID:</span>
              <code className='flex-1 font-mono'>{revealedSecret.clientId}</code>
              <Button
                type='button'
                size='sm'
                variant='outline'
                className='h-7'
                onClick={() => void copyText(revealedSecret.clientId!)}
              >
                <Copy className='size-3' />
              </Button>
            </div>
          )}
          <div className='flex items-center gap-2'>
            <span className='w-24 text-muted-foreground'>Client Secret:</span>
            <code className='flex-1 break-all rounded bg-background px-2 py-1 font-mono'>
              {revealedSecret.clientSecret}
            </code>
            <Button
              type='button'
              size='sm'
              variant='outline'
              className='h-7'
              onClick={() => void copyText(revealedSecret.clientSecret)}
            >
              <Copy className='size-3' />
            </Button>
          </div>
        </div>
      )}

      {/* Service Accounts Table */}
      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='flex items-center gap-2 text-base'>
              <Bot className='size-4 text-primary' />
              <span>{t('identity.saListTitle')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>{t('identity.saListDesc')}</CardDescription>
          </div>
          {canWrite && (
            <Button
              type='button'
              size='sm'
              onClick={() => setCreateOpen(true)}
              data-testid='identity-create-sa-btn'
            >
              <Plus className='mr-1.5 size-3.5' />
              {t('identity.createSaBtn')}
            </Button>
          )}
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('identity.colSaName')}</TableHead>
                  <TableHead>Client ID</TableHead>
                  <TableHead>{t('identity.colScopes')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {saQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={5}
                    error={saQ.error}
                    onRetry={() => void saQ.refetch()}
                    isRetrying={saQ.isFetching}
                    testId='identity-sa-error'
                  />
                ) : (saQ.data ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-6 text-center text-xs text-muted-foreground'>
                      {saQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  (saQ.data ?? []).map((sa) => (
                    <TableRow key={sa.serviceAccountId} data-testid={`identity-sa-${sa.serviceAccountId}`}>
                      <TableCell>
                        <div className='font-medium'>{sa.name}</div>
                        {sa.description && (
                          <div className='text-xs text-muted-foreground'>{sa.description}</div>
                        )}
                      </TableCell>
                      <TableCell className='font-mono text-xs'>
                        <div>{sa.clientId}</div>
                        <div className='text-[11px] text-muted-foreground'>{sa.secretPrefix}…</div>
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-wrap gap-1'>
                          {(sa.scopes ?? []).map((sc) => (
                            <Badge key={sc} variant='outline' className='font-mono text-[10px]'>
                              {sc}
                            </Badge>
                          ))}
                        </div>
                      </TableCell>
                      <TableCell>
                        <Badge variant={sa.enabled && !sa.revokedAt ? 'secondary' : 'destructive'}>
                          {sa.enabled && !sa.revokedAt
                            ? t('identity.enabled')
                            : t('identity.revoked')}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-right'>
                        {canWrite && sa.enabled && !sa.revokedAt && (
                          <div className='flex justify-end gap-1'>
                            <Button
                              type='button'
                              size='sm'
                              variant='outline'
                              className='h-7 text-xs'
                              disabled={rotateMut.isPending}
                              onClick={() => setRotateTarget(sa)}
                              data-testid={`identity-rotate-sa-${sa.serviceAccountId}`}
                            >
                              <RotateCw className='mr-1 size-3' />
                              {t('identity.rotateSecretBtn')}
                            </Button>
                            <Button
                              type='button'
                              size='sm'
                              variant='ghost'
                              className='h-7 text-destructive'
                              onClick={() => setRevokeTarget(sa)}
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

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className='sm:max-w-md'>
          <DialogHeader>
            <DialogTitle>{t('identity.createSaBtn')}</DialogTitle>
            <DialogDescription>{t('identity.createSaDesc')}</DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              createMut.mutate()
            }}
            className='space-y-3'
          >
            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.colSaName')}</Label>
              <Input
                required
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder='CI Docs Publisher'
                data-testid='identity-sa-name-input'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.descriptionLabel')}</Label>
              <Input
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder='Publishes release docs from GitHub Actions'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.colScopes')}</Label>
              <Input
                required
                value={scopesText}
                onChange={(e) => setScopesText(e.target.value)}
                placeholder='spaces:read, spaces:write'
                className='font-mono text-xs'
                data-testid='identity-sa-scopes-input'
              />
            </div>
            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setCreateOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='submit'
                disabled={createMut.isPending}
                data-testid='identity-sa-submit-btn'
              >
                {createMut.isPending ? t('common.saving') : t('common.create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(rotateTarget)}
        onOpenChange={(v) => {
          if (!v) setRotateTarget(null)
        }}
        title={t('identity.rotateSaTitle')}
        desc={t('identity.rotateSaDesc', { name: rotateTarget?.name || '' })}
        confirmText={t('identity.rotateSecretBtn')}
        cancelBtnText={t('common.cancel')}
        destructive
        isLoading={rotateMut.isPending}
        handleConfirm={() => {
          if (rotateTarget) rotateMut.mutate(rotateTarget)
        }}
      />

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        onOpenChange={(v) => {
          if (!v) setRevokeTarget(null)
        }}
        title={t('identity.revokeSaTitle')}
        desc={t('identity.revokeSaDesc', { name: revokeTarget?.name || '' })}
        destructive
        isLoading={revokeMut.isPending}
        handleConfirm={() => {
          if (revokeTarget) revokeMut.mutate(revokeTarget.serviceAccountId)
        }}
      />
    </div>
  )
}
