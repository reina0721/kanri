import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, KeyRound, Loader2, Plus, RefreshCw, Save, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { copyTextToClipboard } from '@/lib/clipboard'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { publicSiteConfigQuery } from '@/lib/site-config'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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

interface DirectorySyncTabProps {
  canWrite: boolean
  federationCfg?: adminAPI.RuntimeConfigNamespaceView
  federationReady?: boolean
}

export function DirectorySyncTab({
  canWrite,
  federationCfg,
  federationReady = Boolean(federationCfg),
}: DirectorySyncTabProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  const [ldapIntervalDraft, setLdapIntervalDraft] = useState<string | null>(null)
  const [newTokenName, setNewTokenName] = useState('')
  const [issuedToken, setIssuedToken] = useState<adminAPI.CreatedSCIMToken | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<adminAPI.SCIMToken | null>(null)

  const tokensQ = useQuery({
    queryKey: ['admin-identity-scim-tokens'],
    queryFn: () => adminAPI.listSCIMTokens(),
  })

  const logsQ = useQuery({
    queryKey: ['admin-identity-sync-logs'],
    queryFn: () => adminAPI.listIdentitySyncLogs(50),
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
      const rawInt =
        ldapIntervalDraft !== null
          ? Number(ldapIntervalDraft)
          : Number(effectiveCfg.ldapSyncIntervalMinutes ?? 60)
      const clampedInt = Number.isFinite(rawInt)
        ? Math.min(1440, Math.max(5, Math.trunc(rawInt)))
        : 60
      return adminAPI.putRuntimeConfigNamespace(
        'identity.federation',
        { ...effectiveCfg, ldapSyncIntervalMinutes: clampedInt },
        t('identity.changeNoteDirectory'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'identity.federation'], saved)
      setDraft(null)
      setLdapIntervalDraft(null)
      toast.success(t('identity.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'identity.federation'] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const createTokenMut = useMutation({
    mutationFn: () => adminAPI.createSCIMToken(newTokenName.trim()),
    onSuccess: (created) => {
      setIssuedToken(created)
      setNewTokenName('')
      toast.success(t('identity.scimTokenCreated'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-scim-tokens'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const revokeTokenMut = useMutation({
    mutationFn: (tokenId: string) => adminAPI.revokeSCIMToken(tokenId),
    onSuccess: () => {
      setRevokeTarget(null)
      toast.success(t('common.success'))
      void qc.invalidateQueries({ queryKey: ['admin-identity-scim-tokens'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const scimBaseUrl =
    typeof window !== 'undefined'
      ? `${window.location.origin}/api/v1/scim/v2`
      : '/api/v1/scim/v2'

  const copyText = async (val: string) => {
    const ok = await copyTextToClipboard(val)
    if (ok) toast.success(t('identity.copied'))
    else toast.error(t('identity.copyFailed'))
  }

  return (
    <div className='space-y-4'>
      {/* SCIM & LDAP Sync Settings */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='text-base'>{t('identity.scimPolicyTitle')}</CardTitle>
          <CardDescription className='text-xs'>{t('identity.scimPolicyDesc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-3'>
          <div className='flex flex-wrap items-center gap-2 rounded-lg border bg-muted/25 px-3 py-2 text-xs'>
            <span className='font-medium'>{t('identity.scimEndpointLabel')}:</span>
            <code className='flex-1 font-mono'>{scimBaseUrl}</code>
            <Button
              type='button'
              size='sm'
              variant='outline'
              className='h-7 text-xs'
              onClick={() => void copyText(scimBaseUrl)}
            >
              <Copy className='mr-1 size-3' />
              {t('identity.copyBtn')}
            </Button>
          </div>

          <div className='grid gap-3 md:grid-cols-3'>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <div>
                <Label className='text-xs font-medium'>{t('identity.scimEnabled')}</Label>
                <p className='text-[11px] text-muted-foreground'>{t('identity.scimEnabledHint')}</p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={Boolean(effectiveCfg.scimEnabled)}
                onCheckedChange={(v) => setDraft({ ...effectiveCfg, scimEnabled: v })}
                data-testid='identity-switch-scim-enabled'
              />
            </div>

            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <div>
                <Label className='text-xs font-medium'>{t('identity.scimRemoteWipe')}</Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('identity.scimRemoteWipeHint')}
                </p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={
                  effectiveCfg.scimOffboardRemoteWipe === undefined
                    ? true
                    : Boolean(effectiveCfg.scimOffboardRemoteWipe)
                }
                onCheckedChange={(v) => setDraft({ ...effectiveCfg, scimOffboardRemoteWipe: v })}
              />
            </div>

            <div className='space-y-1 rounded-lg border px-3 py-2'>
              <Label className='text-xs font-medium'>{t('identity.ldapIntervalMinutes')}</Label>
              <Input
                disabled={!canWrite}
                type='number'
                min={5}
                max={1440}
                value={ldapIntervalDraft ?? String(effectiveCfg.ldapSyncIntervalMinutes ?? 60)}
                onChange={(e) => setLdapIntervalDraft(e.target.value)}
                onBlur={() => {
                  if (ldapIntervalDraft === null) return
                  const n = Number(ldapIntervalDraft)
                  const clamped = Number.isFinite(n)
                    ? Math.min(1440, Math.max(5, Math.trunc(n)))
                    : 60
                  setDraft({ ...effectiveCfg, ldapSyncIntervalMinutes: clamped })
                  setLdapIntervalDraft(null)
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
                data-testid='identity-save-scim-policy-btn'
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

      {/* SCIM Bearer Tokens */}
      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <KeyRound className='size-4 text-primary' />
            <span>{t('identity.scimTokensTitle')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('identity.scimTokensDesc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-3'>
          {canWrite && (
            <form
              onSubmit={(e) => {
                e.preventDefault()
                if (!newTokenName.trim()) return
                createTokenMut.mutate()
              }}
              className='flex flex-wrap gap-2'
            >
              <Input
                value={newTokenName}
                onChange={(e) => setNewTokenName(e.target.value)}
                placeholder={t('identity.scimTokenPlaceholder')}
                className='max-w-xs text-sm'
                data-testid='identity-scim-token-name-input'
              />
              <Button
                type='submit'
                size='sm'
                disabled={createTokenMut.isPending || !newTokenName.trim()}
                data-testid='identity-scim-token-create-btn'
              >
                <Plus className='mr-1.5 size-3.5' />
                {t('identity.issueScimTokenBtn')}
              </Button>
            </form>
          )}

          {issuedToken && (
            <div
              className='space-y-2 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs'
              data-testid='identity-scim-issued-secret'
            >
              <p className='font-semibold text-amber-800 dark:text-amber-300'>
                {t('identity.oneTimeSecretWarning')}
              </p>
              <div className='flex items-center gap-2'>
                <code className='flex-1 break-all rounded bg-background px-2 py-1 font-mono'>
                  {issuedToken.token}
                </code>
                <Button
                  type='button'
                  size='sm'
                  variant='outline'
                  onClick={() => void copyText(issuedToken.token)}
                >
                  <Copy className='mr-1 size-3' />
                  {t('identity.copyBtn')}
                </Button>
              </div>
            </div>
          )}

          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('identity.colTokenName')}</TableHead>
                  <TableHead>{t('identity.colPrefix')}</TableHead>
                  <TableHead>{t('identity.colLastUsed')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tokensQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={5}
                    error={tokensQ.error}
                    onRetry={() => void tokensQ.refetch()}
                    isRetrying={tokensQ.isFetching}
                    testId='identity-scim-tokens-error'
                  />
                ) : (tokensQ.data ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-6 text-center text-xs text-muted-foreground'>
                      {tokensQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  (tokensQ.data ?? []).map((tok) => (
                    <TableRow key={tok.tokenId} data-testid={`identity-scim-token-${tok.tokenId}`}>
                      <TableCell className='font-medium'>{tok.name}</TableCell>
                      <TableCell className='font-mono text-xs'>{tok.tokenPrefix}…</TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {tok.lastUsedAt ? new Date(tok.lastUsedAt).toLocaleString() : '—'}
                      </TableCell>
                      <TableCell>
                        <Badge variant={tok.enabled && !tok.revokedAt ? 'secondary' : 'destructive'}>
                          {tok.enabled && !tok.revokedAt
                            ? t('identity.enabled')
                            : t('identity.revoked')}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-right'>
                        {canWrite && tok.enabled && !tok.revokedAt && (
                          <Button
                            type='button'
                            size='sm'
                            variant='ghost'
                            className='h-7 text-destructive'
                            onClick={() => setRevokeTarget(tok)}
                          >
                            <Trash2 className='size-3.5' />
                          </Button>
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

      {/* Sync Audit Logs */}
      <Card>
        <CardHeader className='flex flex-row items-center justify-between pb-3'>
          <div>
            <CardTitle className='text-base'>{t('identity.syncLogsTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('identity.syncLogsDesc')}</CardDescription>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => void logsQ.refetch()}
          >
            <RefreshCw className='mr-1.5 size-3.5' />
            {t('common.refresh')}
          </Button>
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('identity.colSource')}</TableHead>
                  <TableHead>{t('identity.colAction')}</TableHead>
                  <TableHead>{t('identity.colTarget')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead>{t('identity.colMessage')}</TableHead>
                  <TableHead>{t('identity.colTime')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {logsQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={6}
                    error={logsQ.error}
                    onRetry={() => void logsQ.refetch()}
                    isRetrying={logsQ.isFetching}
                    testId='identity-sync-logs-error'
                  />
                ) : (logsQ.data ?? []).length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={6} className='py-6 text-center text-xs text-muted-foreground'>
                      {logsQ.isLoading ? t('common.loading') : t('common.empty')}
                    </TableCell>
                  </TableRow>
                ) : (
                  (logsQ.data ?? []).map((log) => (
                    <TableRow key={log.logId}>
                      <TableCell>
                        <Badge variant='outline' className='uppercase text-[10px]'>
                          {log.source}
                        </Badge>
                      </TableCell>
                      <TableCell className='font-mono text-xs'>{log.action}</TableCell>
                      <TableCell className='text-xs'>{log.target}</TableCell>
                      <TableCell>
                        <Badge variant={log.status === 'ok' ? 'secondary' : 'destructive'}>
                          {log.status}
                        </Badge>
                      </TableCell>
                      <TableCell className='text-xs text-muted-foreground'>{log.message}</TableCell>
                      <TableCell className='text-xs text-muted-foreground'>
                        {new Date(log.createdAt).toLocaleString()}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        onOpenChange={(v) => {
          if (!v) setRevokeTarget(null)
        }}
        title={t('identity.revokeScimTitle')}
        desc={t('identity.revokeScimDesc', { name: revokeTarget?.name || '' })}
        destructive
        isLoading={revokeTokenMut.isPending}
        handleConfirm={() => {
          if (revokeTarget) revokeTokenMut.mutate(revokeTarget.tokenId)
        }}
      />
    </div>
  )
}
