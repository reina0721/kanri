import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  CheckCircle2,
  Download,
  Fingerprint,
  Loader2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Save,
  Trash2,
  XCircle,
} from 'lucide-react'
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

interface ProvidersTabProps {
  canWrite: boolean
  federationCfg?: adminAPI.RuntimeConfigNamespaceView
  passkeysCfg?: adminAPI.RuntimeConfigNamespaceView
  federationReady?: boolean
  passkeysReady?: boolean
}

interface ProviderFormState {
  providerId?: string
  kind: 'oidc' | 'saml' | 'ldap'
  preset: string
  name: string
  enabled: boolean
  issuerUrl: string
  clientId: string
  clientSecret: string
  scopesText: string
  redirectUrl: string
  samlMetadataUrl: string
  samlIdpCertPem: string
  samlSsoUrl: string
  samlEntityId: string
  ldapUrl: string
  ldapBindDn: string
  ldapBindPassword: string
  ldapBaseDn: string
  ldapUserFilter: string
  ldapGroupFilter: string
  ldapUseTls: boolean
  emailClaim: string
  nameClaim: string
  groupsClaim: string
  departmentClaim: string
  roleMappingJson: string
  autoProvision: boolean
  allowedCidrsText: string
}

const EMPTY_FORM: ProviderFormState = {
  kind: 'oidc',
  preset: 'custom',
  name: '',
  enabled: true,
  issuerUrl: '',
  clientId: '',
  clientSecret: '',
  scopesText: 'openid, email, profile',
  redirectUrl: '',
  samlMetadataUrl: '',
  samlIdpCertPem: '',
  samlSsoUrl: '',
  samlEntityId: '',
  ldapUrl: '',
  ldapBindDn: '',
  ldapBindPassword: '',
  ldapBaseDn: '',
  ldapUserFilter: '(mail={0})',
  ldapGroupFilter: '(objectClass=groupOfNames)',
  ldapUseTls: true,
  emailClaim: 'email',
  nameClaim: 'name',
  groupsClaim: 'groups',
  departmentClaim: 'department',
  roleMappingJson: '{}',
  autoProvision: true,
  allowedCidrsText: '',
}

function splitCsv(raw: string): string[] {
  return raw
    .split(/[\s,]+/)
    .map((s) => s.trim())
    .filter(Boolean)
}

export function ProvidersTab({
  canWrite,
  federationCfg,
  passkeysCfg,
  federationReady = Boolean(federationCfg),
  passkeysReady = Boolean(passkeysCfg),
}: ProvidersTabProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  // Federation SSO global policy draft
  const [fedDraft, setFedDraft] = useState<Record<string, unknown> | null>(null)
  const [pkDraft, setPkDraft] = useState<Record<string, unknown> | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [form, setForm] = useState<ProviderFormState>(EMPTY_FORM)
  const [deleteTarget, setDeleteTarget] = useState<adminAPI.IdentityProvider | null>(null)
  const [testResults, setTestResults] = useState<
    Record<string, adminAPI.IdentityProviderTestResult>
  >({})

  const presetsQ = useQuery({
    queryKey: ['admin-identity-presets'],
    queryFn: () => adminAPI.listIdentityPresets(),
  })

  const providersQ = useQuery({
    queryKey: ['admin-identity-providers'],
    queryFn: () => adminAPI.listIdentityProviders(),
  })

  const effectiveFed = useMemo(
    () => ({ ...(federationCfg?.values ?? {}), ...(fedDraft ?? {}) }),
    [federationCfg?.values, fedDraft],
  )

  const effectivePk = useMemo(
    () => ({ ...(passkeysCfg?.values ?? {}), ...(pkDraft ?? {}) }),
    [passkeysCfg?.values, pkDraft],
  )

  const saveFedPolicyMut = useMutation({
    mutationFn: () => {
      if (!federationReady) {
        return Promise.reject(new Error(t('common.loadError')))
      }
      return adminAPI.putRuntimeConfigNamespace(
        'identity.federation',
        effectiveFed,
        t('identity.changeNoteSso'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'identity.federation'], saved)
      setFedDraft(null)
      toast.success(t('identity.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'identity.federation'] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const savePkPolicyMut = useMutation({
    mutationFn: () => {
      if (!passkeysReady) {
        return Promise.reject(new Error(t('common.loadError')))
      }
      return adminAPI.putRuntimeConfigNamespace(
        'identity.passkeys',
        effectivePk,
        t('identity.changeNotePasskeys'),
      )
    },
    onSuccess: (saved) => {
      qc.setQueryData(['rc-namespace', 'identity.passkeys'], saved)
      setPkDraft(null)
      toast.success(t('identity.policySavedToast'))
      void qc.invalidateQueries({ queryKey: ['rc-revisions', 'identity.passkeys'] })
      void qc.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const saveProviderMut = useMutation({
    mutationFn: async () => {
      let roleMapping: Record<string, string[]> = {}
      const trimmedJson = form.roleMappingJson.trim()
      if (trimmedJson) {
        try {
          roleMapping = JSON.parse(trimmedJson) as Record<string, string[]>
        } catch {
          throw new Error(t('identity.invalidRoleMappingJson'))
        }
      }
      const payload: adminAPI.IdentityProviderPayload = {
        kind: form.kind,
        preset: form.preset,
        name: form.name.trim(),
        enabled: form.enabled,
        issuerUrl: form.issuerUrl.trim() || undefined,
        clientId: form.clientId.trim() || undefined,
        clientSecret: form.clientSecret || undefined,
        scopes: splitCsv(form.scopesText),
        redirectUrl: form.redirectUrl.trim() || undefined,
        samlMetadataUrl: form.samlMetadataUrl.trim() || undefined,
        samlIdpCertPem: form.samlIdpCertPem.trim() || undefined,
        samlSsoUrl: form.samlSsoUrl.trim() || undefined,
        samlEntityId: form.samlEntityId.trim() || undefined,
        ldapUrl: form.ldapUrl.trim() || undefined,
        ldapBindDn: form.ldapBindDn.trim() || undefined,
        ldapBindPassword: form.ldapBindPassword || undefined,
        ldapBaseDn: form.ldapBaseDn.trim() || undefined,
        ldapUserFilter: form.ldapUserFilter.trim() || undefined,
        ldapGroupFilter: form.ldapGroupFilter.trim() || undefined,
        ldapUseTls: form.ldapUseTls,
        emailClaim: form.emailClaim.trim() || undefined,
        nameClaim: form.nameClaim.trim() || undefined,
        groupsClaim: form.groupsClaim.trim() || undefined,
        departmentClaim: form.departmentClaim.trim() || undefined,
        roleMapping,
        autoProvision: form.autoProvision,
        allowedCidrs: splitCsv(form.allowedCidrsText),
      }
      if (form.providerId) {
        return adminAPI.updateIdentityProvider(form.providerId, payload)
      }
      return adminAPI.createIdentityProvider(payload)
    },
    onSuccess: () => {
      toast.success(t('common.success'))
      setDialogOpen(false)
      void qc.invalidateQueries({ queryKey: ['admin-identity-providers'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const deleteProviderMut = useMutation({
    mutationFn: (providerId: string) => adminAPI.deleteIdentityProvider(providerId),
    onSuccess: () => {
      toast.success(t('common.success'))
      setDeleteTarget(null)
      void qc.invalidateQueries({ queryKey: ['admin-identity-providers'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const testProviderMut = useMutation({
    mutationFn: (providerId: string) => adminAPI.testIdentityProvider(providerId),
    onSuccess: (res, providerId) => {
      setTestResults((prev) => ({ ...prev, [providerId]: res }))
      if (res.ok) {
        toast.success(t('identity.testSucceeded'))
      } else {
        toast.error(`${t('identity.testFailed')}: ${res.errorCode || t('common.unknown')}`)
      }
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const syncLdapMut = useMutation({
    mutationFn: (providerId: string) => adminAPI.syncLDAPProvider(providerId),
    onSuccess: (res) => {
      toast.success(
        t('identity.ldapSyncDone', {
          users: res.usersSynced,
          groups: res.groupsSynced,
        }),
      )
      void qc.invalidateQueries({ queryKey: ['admin-identity-sync-logs'] })
    },
    onError: (err) => toast.error(parseAdminError(err).message),
  })

  const openCreateFromPreset = (preset?: adminAPI.IdentityVendorPreset) => {
    setForm({
      ...EMPTY_FORM,
      kind: (preset?.kind as 'oidc' | 'saml' | 'ldap') || 'oidc',
      preset: preset?.preset || 'custom',
      name: preset ? preset.label : '',
      issuerUrl: preset?.defaultIssuer || '',
      scopesText: preset?.scopes?.join(', ') || 'openid, email, profile',
      emailClaim: preset?.emailClaim || 'email',
      nameClaim: preset?.nameClaim || 'name',
      groupsClaim: preset?.groupsClaim || 'groups',
    })
    setDialogOpen(true)
  }

  const openEditProvider = (p: adminAPI.IdentityProvider) => {
    setForm({
      providerId: p.providerId,
      kind: p.kind,
      preset: p.preset || 'custom',
      name: p.name,
      enabled: p.enabled,
      issuerUrl: p.issuerUrl || '',
      clientId: p.clientId || '',
      clientSecret: '',
      scopesText: (p.scopes ?? []).join(', '),
      redirectUrl: p.redirectUrl || '',
      samlMetadataUrl: p.samlMetadataUrl || '',
      samlIdpCertPem: '',
      samlSsoUrl: p.samlSsoUrl || '',
      samlEntityId: p.samlEntityId || '',
      ldapUrl: p.ldapUrl || '',
      ldapBindDn: p.ldapBindDn || '',
      ldapBindPassword: '',
      ldapBaseDn: p.ldapBaseDn || '',
      ldapUserFilter: p.ldapUserFilter || '(mail={0})',
      ldapGroupFilter: p.ldapGroupFilter || '(objectClass=groupOfNames)',
      ldapUseTls: p.ldapUseTls ?? true,
      emailClaim: p.emailClaim || 'email',
      nameClaim: p.nameClaim || 'name',
      groupsClaim: p.groupsClaim || 'groups',
      departmentClaim: p.departmentClaim || 'department',
      roleMappingJson: JSON.stringify(p.roleMapping ?? {}, null, 2),
      autoProvision: p.autoProvision,
      allowedCidrsText: (p.allowedCidrs ?? []).join(', '),
    })
    setDialogOpen(true)
  }

  const providers = providersQ.data ?? []
  const presets = presetsQ.data ?? []

  return (
    <div className='space-y-4'>
      {/* Global SSO & Passkeys Policies */}
      <div className='grid gap-4 lg:grid-cols-2'>
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>{t('identity.ssoPolicyTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('identity.ssoPolicyDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='space-y-3'>
            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <div>
                <Label className='text-xs font-medium'>{t('identity.ssoEnabled')}</Label>
                <p className='text-[11px] text-muted-foreground'>{t('identity.ssoEnabledHint')}</p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={Boolean(effectiveFed.ssoEnabled)}
                onCheckedChange={(v) => setFedDraft({ ...effectiveFed, ssoEnabled: v })}
                data-testid='identity-switch-sso-enabled'
              />
            </div>

            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <div>
                <Label className='text-xs font-medium'>{t('identity.forceSsoLogin')}</Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('identity.forceSsoLoginHint')}
                </p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={Boolean(effectiveFed.forceSsoLogin)}
                onCheckedChange={(v) => setFedDraft({ ...effectiveFed, forceSsoLogin: v })}
                data-testid='identity-switch-force-sso'
              />
            </div>

            <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
              <div>
                <Label className='text-xs font-medium'>{t('identity.adminFallback')}</Label>
                <p className='text-[11px] text-muted-foreground'>
                  {t('identity.adminFallbackHint')}
                </p>
              </div>
              <Switch
                disabled={!canWrite}
                checked={
                  effectiveFed.forceSsoAllowAdminFallback === undefined
                    ? true
                    : Boolean(effectiveFed.forceSsoAllowAdminFallback)
                }
                onCheckedChange={(v) =>
                  setFedDraft({ ...effectiveFed, forceSsoAllowAdminFallback: v })
                }
              />
            </div>

            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('identity.autoProvisionJit')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={
                    effectiveFed.autoProvisionJit === undefined
                      ? true
                      : Boolean(effectiveFed.autoProvisionJit)
                  }
                  onCheckedChange={(v) => setFedDraft({ ...effectiveFed, autoProvisionJit: v })}
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.defaultSsoRole')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effectiveFed.defaultSsoRole ?? 'user')}
                  onChange={(e) =>
                    setFedDraft({ ...effectiveFed, defaultSsoRole: e.target.value })
                  }
                  className='h-8 font-mono text-xs'
                />
              </div>
            </div>

            {canWrite && (
              <div className='flex justify-end pt-1'>
                <Button
                  type='button'
                  size='sm'
                  disabled={saveFedPolicyMut.isPending || !federationReady}
                  onClick={() => saveFedPolicyMut.mutate()}
                  data-testid='identity-save-sso-policy-btn'
                >
                  {saveFedPolicyMut.isPending ? (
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

        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='flex items-center gap-2 text-base'>
              <Fingerprint className='size-4 text-primary' />
              <span>{t('identity.passkeysPolicyTitle')}</span>
            </CardTitle>
            <CardDescription className='text-xs'>{t('identity.passkeysPolicyDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='space-y-3'>
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('identity.passkeysEnabled')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={effectivePk.enabled === undefined ? true : Boolean(effectivePk.enabled)}
                  onCheckedChange={(v) => setPkDraft({ ...effectivePk, enabled: v })}
                  data-testid='identity-switch-passkeys-enabled'
                />
              </div>
              <div className='flex items-center justify-between rounded-lg border px-3 py-2'>
                <Label className='text-xs font-medium'>{t('identity.passkeysAllowStepUp')}</Label>
                <Switch
                  disabled={!canWrite}
                  checked={
                    effectivePk.allowStepUp === undefined ? true : Boolean(effectivePk.allowStepUp)
                  }
                  onCheckedChange={(v) => setPkDraft({ ...effectivePk, allowStepUp: v })}
                />
              </div>
            </div>

            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.rpDisplayName')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effectivePk.rpDisplayName ?? 'Kanri')}
                  onChange={(e) => setPkDraft({ ...effectivePk, rpDisplayName: e.target.value })}
                  className='h-8 text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.rpId')}</Label>
                <Input
                  disabled={!canWrite}
                  value={String(effectivePk.rpId ?? '')}
                  placeholder='wiki.company.com'
                  onChange={(e) => setPkDraft({ ...effectivePk, rpId: e.target.value })}
                  className='h-8 font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.userVerification')}</Label>
                <select
                  disabled={!canWrite}
                  value={String(effectivePk.userVerification ?? 'preferred')}
                  onChange={(e) => setPkDraft({ ...effectivePk, userVerification: e.target.value })}
                  className='flex h-8 w-full rounded-md border border-input bg-background px-2 text-xs'
                >
                  <option value='preferred'>preferred</option>
                  <option value='required'>required</option>
                  <option value='discouraged'>discouraged</option>
                </select>
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.maxCredsPerUser')}</Label>
                <Input
                  disabled={!canWrite}
                  type='number'
                  min={1}
                  max={20}
                  value={Number(effectivePk.maxCredentialsPerUser ?? 10)}
                  onChange={(e) =>
                    setPkDraft({
                      ...effectivePk,
                      maxCredentialsPerUser: Math.min(20, Math.max(1, Number(e.target.value) || 1)),
                    })
                  }
                  className='h-8 font-mono text-xs'
                />
              </div>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.rpOrigins')}</Label>
              <Input
                disabled={!canWrite}
                value={String(effectivePk.rpOrigins ?? '')}
                placeholder='https://wiki.company.com, https://admin.company.com'
                onChange={(e) => setPkDraft({ ...effectivePk, rpOrigins: e.target.value })}
                className='h-8 font-mono text-xs'
              />
            </div>

            {canWrite && (
              <div className='flex justify-end pt-1'>
                <Button
                  type='button'
                  size='sm'
                  disabled={savePkPolicyMut.isPending || !passkeysReady}
                  onClick={() => savePkPolicyMut.mutate()}
                  data-testid='identity-save-passkeys-policy-btn'
                >
                  {savePkPolicyMut.isPending ? (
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
      </div>

      {/* Vendor Quick-Start Presets */}
      {canWrite && presets.length > 0 && (
        <Card>
          <CardHeader className='pb-3'>
            <CardTitle className='text-base'>{t('identity.presetsTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('identity.presetsDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='flex flex-wrap gap-2'>
            {presets.map((preset) => (
              <Button
                key={preset.preset}
                type='button'
                size='sm'
                variant='outline'
                onClick={() => openCreateFromPreset(preset)}
                data-testid={`identity-preset-${preset.preset}`}
              >
                <Plus className='mr-1.5 size-3.5' />
                <span>{preset.label}</span>
              </Button>
            ))}
          </CardContent>
        </Card>
      )}

      {/* Providers List */}
      <Card>
        <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-3 pb-3'>
          <div>
            <CardTitle className='text-base'>{t('identity.providersTitle')}</CardTitle>
            <CardDescription className='text-xs'>{t('identity.providersDesc')}</CardDescription>
          </div>
          {canWrite && (
            <Button
              type='button'
              size='sm'
              onClick={() => openCreateFromPreset()}
              data-testid='identity-add-provider-btn'
            >
              <Plus className='mr-1.5 size-3.5' />
              {t('identity.addProvider')}
            </Button>
          )}
        </CardHeader>
        <CardContent>
          <div className='rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('identity.colProviderName')}</TableHead>
                  <TableHead>{t('identity.colKind')}</TableHead>
                  <TableHead>{t('identity.colEndpoint')}</TableHead>
                  <TableHead>{t('common.status')}</TableHead>
                  <TableHead className='text-right'>{t('common.actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {providersQ.isLoading ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center'>
                      <Loader2 className='mx-auto size-5 animate-spin text-muted-foreground' />
                    </TableCell>
                  </TableRow>
                ) : providersQ.isError ? (
                  <QueryErrorTableRow
                    colSpan={5}
                    error={providersQ.error}
                    onRetry={() => void providersQ.refetch()}
                    isRetrying={providersQ.isFetching}
                    testId='identity-providers-error'
                  />
                ) : providers.length === 0 ? (
                  <TableRow>
                    <TableCell colSpan={5} className='py-8 text-center text-xs text-muted-foreground'>
                      {t('identity.noProviders')}
                    </TableCell>
                  </TableRow>
                ) : (
                  providers.map((p) => {
                    const probe = testResults[p.providerId]
                    return (
                      <TableRow key={p.providerId} data-testid={`identity-provider-${p.providerId}`}>
                        <TableCell>
                          <div className='font-medium'>{p.name}</div>
                          <div className='font-mono text-[11px] text-muted-foreground'>
                            {p.providerId}
                            {p.preset ? ` · ${p.preset}` : ''}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Badge variant='secondary' className='uppercase text-[10px]'>
                            {p.kind}
                          </Badge>
                        </TableCell>
                        <TableCell className='max-w-xs truncate font-mono text-xs text-muted-foreground'>
                          {p.kind === 'oidc'
                            ? p.issuerUrl || '—'
                            : p.kind === 'saml'
                              ? p.samlSsoUrl || p.samlMetadataUrl || '—'
                              : p.ldapUrl || '—'}
                        </TableCell>
                        <TableCell>
                          <div className='flex flex-wrap items-center gap-1'>
                            <Badge variant={p.enabled ? 'default' : 'outline'} className='text-[10px]'>
                              {p.enabled ? t('identity.enabled') : t('identity.disabled')}
                            </Badge>
                            {probe && (
                              <Badge
                                variant={probe.ok ? 'secondary' : 'destructive'}
                                className='gap-1 text-[10px]'
                              >
                                {probe.ok ? (
                                  <CheckCircle2 className='size-3 text-emerald-600' />
                                ) : (
                                  <XCircle className='size-3' />
                                )}
                                {probe.ok ? 'OK' : probe.errorCode || 'ERR'}
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className='text-right'>
                          <div className='flex flex-wrap justify-end gap-1'>
                            {p.kind === 'saml' && (
                              <Button size='sm' variant='ghost' className='h-7 text-xs' asChild>
                                <a
                                  href={`/api/v1/auth/sso/${encodeURIComponent(p.providerId)}/metadata`}
                                  target='_blank'
                                  rel='noreferrer'
                                >
                                  <Download className='mr-1 size-3' />
                                  SP XML
                                </a>
                              </Button>
                            )}
                            {canWrite && (
                              <>
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='outline'
                                  className='h-7 text-xs'
                                  disabled={testProviderMut.isPending}
                                  onClick={() => testProviderMut.mutate(p.providerId)}
                                  data-testid={`identity-test-provider-${p.providerId}`}
                                >
                                  <Play className='mr-1 size-3' />
                                  {t('identity.testBtn')}
                                </Button>
                                {p.kind === 'ldap' && (
                                  <Button
                                    type='button'
                                    size='sm'
                                    variant='outline'
                                    className='h-7 text-xs'
                                    disabled={syncLdapMut.isPending}
                                    onClick={() => syncLdapMut.mutate(p.providerId)}
                                    data-testid={`identity-sync-ldap-${p.providerId}`}
                                  >
                                    <RefreshCw className='mr-1 size-3' />
                                    {t('identity.syncNowBtn')}
                                  </Button>
                                )}
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='ghost'
                                  className='h-7'
                                  onClick={() => openEditProvider(p)}
                                >
                                  <Pencil className='size-3.5' />
                                </Button>
                                <Button
                                  type='button'
                                  size='sm'
                                  variant='ghost'
                                  className='h-7 text-destructive'
                                  onClick={() => setDeleteTarget(p)}
                                >
                                  <Trash2 className='size-3.5' />
                                </Button>
                              </>
                            )}
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })
                )}
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      {/* Provider Create / Edit Dialog */}
      <Dialog open={dialogOpen} onOpenChange={setDialogOpen}>
        <DialogContent className='max-h-[85vh] overflow-y-auto sm:max-w-2xl'>
          <DialogHeader>
            <DialogTitle>
              {form.providerId ? t('identity.editProvider') : t('identity.addProvider')}
            </DialogTitle>
            <DialogDescription>{t('identity.providerDialogDesc')}</DialogDescription>
          </DialogHeader>

          <form
            onSubmit={(e) => {
              e.preventDefault()
              saveProviderMut.mutate()
            }}
            className='space-y-4'
          >
            <div className='grid gap-3 sm:grid-cols-3'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.colKind')}</Label>
                <select
                  value={form.kind}
                  onChange={(e) =>
                    setForm({ ...form, kind: e.target.value as 'oidc' | 'saml' | 'ldap' })
                  }
                  className='flex h-9 w-full rounded-md border border-input bg-background px-3 text-sm'
                  data-testid='identity-provider-kind-select'
                >
                  <option value='oidc'>OIDC / OAuth 2.0</option>
                  <option value='saml'>SAML 2.0</option>
                  <option value='ldap'>LDAP / Active Directory</option>
                </select>
              </div>
              <div className='space-y-1 sm:col-span-2'>
                <Label className='text-xs'>{t('identity.colProviderName')}</Label>
                <Input
                  required
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                  placeholder='Okta Workforce'
                  data-testid='identity-provider-name-input'
                />
              </div>
            </div>

            <div className='flex flex-wrap gap-4'>
              <label className='flex items-center gap-2 text-xs'>
                <Switch
                  checked={form.enabled}
                  onCheckedChange={(v) => setForm({ ...form, enabled: v })}
                />
                <span>{t('identity.enabled')}</span>
              </label>
              <label className='flex items-center gap-2 text-xs'>
                <Switch
                  checked={form.autoProvision}
                  onCheckedChange={(v) => setForm({ ...form, autoProvision: v })}
                />
                <span>{t('identity.autoProvisionJit')}</span>
              </label>
            </div>

            {form.kind === 'oidc' && (
              <div className='grid gap-3 rounded-lg border p-3 sm:grid-cols-2'>
                <div className='space-y-1 sm:col-span-2'>
                  <Label className='text-xs'>{t('identity.issuerUrlLabel')}</Label>
                  <Input
                    value={form.issuerUrl}
                    onChange={(e) => setForm({ ...form, issuerUrl: e.target.value })}
                    placeholder='https://accounts.google.com'
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.clientIdLabel')}</Label>
                  <Input
                    value={form.clientId}
                    onChange={(e) => setForm({ ...form, clientId: e.target.value })}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.clientSecretLabel')}</Label>
                  <Input
                    type='password'
                    value={form.clientSecret}
                    onChange={(e) => setForm({ ...form, clientSecret: e.target.value })}
                    placeholder={form.providerId ? t('identity.secretUnchangedPlaceholder') : ''}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.scopesLabel')}</Label>
                  <Input
                    value={form.scopesText}
                    onChange={(e) => setForm({ ...form, scopesText: e.target.value })}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.redirectUrlLabel')}</Label>
                  <Input
                    value={form.redirectUrl}
                    onChange={(e) => setForm({ ...form, redirectUrl: e.target.value })}
                    placeholder={t('identity.redirectUrlPlaceholder')}
                    className='font-mono text-xs'
                  />
                </div>
              </div>
            )}

            {form.kind === 'saml' && (
              <div className='grid gap-3 rounded-lg border p-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.samlEntityIdLabel')}</Label>
                  <Input
                    value={form.samlEntityId}
                    onChange={(e) => setForm({ ...form, samlEntityId: e.target.value })}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.samlSsoUrlLabel')}</Label>
                  <Input
                    value={form.samlSsoUrl}
                    onChange={(e) => setForm({ ...form, samlSsoUrl: e.target.value })}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1 sm:col-span-2'>
                  <Label className='text-xs'>{t('identity.samlMetadataUrlLabel')}</Label>
                  <Input
                    value={form.samlMetadataUrl}
                    onChange={(e) => setForm({ ...form, samlMetadataUrl: e.target.value })}
                    placeholder='https://idp.example.com/metadata.xml'
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1 sm:col-span-2'>
                  <Label className='text-xs'>{t('identity.samlIdpCertPemLabel')}</Label>
                  <textarea
                    rows={4}
                    value={form.samlIdpCertPem}
                    onChange={(e) => setForm({ ...form, samlIdpCertPem: e.target.value })}
                    placeholder={
                      form.providerId
                        ? t('identity.samlIdpCertUnchangedPlaceholder')
                        : '-----BEGIN CERTIFICATE-----'
                    }
                    className='w-full rounded-md border border-input bg-background p-2 font-mono text-xs'
                  />
                </div>
              </div>
            )}

            {form.kind === 'ldap' && (
              <div className='grid gap-3 rounded-lg border p-3 sm:grid-cols-2'>
                <div className='space-y-1 sm:col-span-2'>
                  <Label className='text-xs'>{t('identity.ldapUrlLabel')}</Label>
                  <Input
                    value={form.ldapUrl}
                    onChange={(e) => setForm({ ...form, ldapUrl: e.target.value })}
                    placeholder='ldaps://ad.company.local:636'
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.ldapBindDnLabel')}</Label>
                  <Input
                    value={form.ldapBindDn}
                    onChange={(e) => setForm({ ...form, ldapBindDn: e.target.value })}
                    placeholder='cn=kanri-svc,ou=service,dc=company,dc=local'
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.ldapBindPasswordLabel')}</Label>
                  <Input
                    type='password'
                    value={form.ldapBindPassword}
                    onChange={(e) => setForm({ ...form, ldapBindPassword: e.target.value })}
                    placeholder={form.providerId ? t('identity.secretUnchangedPlaceholder') : ''}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.ldapBaseDnLabel')}</Label>
                  <Input
                    value={form.ldapBaseDn}
                    onChange={(e) => setForm({ ...form, ldapBaseDn: e.target.value })}
                    placeholder='dc=company,dc=local'
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.ldapUserFilterLabel')}</Label>
                  <Input
                    value={form.ldapUserFilter}
                    onChange={(e) => setForm({ ...form, ldapUserFilter: e.target.value })}
                    className='font-mono text-xs'
                  />
                </div>
                <div className='space-y-1'>
                  <Label className='text-xs'>{t('identity.ldapGroupFilterLabel')}</Label>
                  <Input
                    value={form.ldapGroupFilter}
                    onChange={(e) => setForm({ ...form, ldapGroupFilter: e.target.value })}
                    className='font-mono text-xs'
                  />
                </div>
                <label className='flex items-center gap-2 pt-5 text-xs'>
                  <Switch
                    checked={form.ldapUseTls}
                    onCheckedChange={(v) => setForm({ ...form, ldapUseTls: v })}
                  />
                  <span>StartTLS / LDAPS</span>
                </label>
              </div>
            )}

            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.allowedCidrs')}</Label>
                <Input
                  value={form.allowedCidrsText}
                  onChange={(e) => setForm({ ...form, allowedCidrsText: e.target.value })}
                  placeholder='10.0.0.0/8, 192.168.0.0/16'
                  className='font-mono text-xs'
                />
              </div>
              <div className='space-y-1'>
                <Label className='text-xs'>{t('identity.claimsMapping')}</Label>
                <div className='grid grid-cols-3 gap-1.5'>
                  <Input
                    value={form.emailClaim}
                    onChange={(e) => setForm({ ...form, emailClaim: e.target.value })}
                    placeholder='email'
                    className='font-mono text-xs'
                  />
                  <Input
                    value={form.nameClaim}
                    onChange={(e) => setForm({ ...form, nameClaim: e.target.value })}
                    placeholder='name'
                    className='font-mono text-xs'
                  />
                  <Input
                    value={form.groupsClaim}
                    onChange={(e) => setForm({ ...form, groupsClaim: e.target.value })}
                    placeholder='groups'
                    className='font-mono text-xs'
                  />
                </div>
              </div>
            </div>

            <div className='space-y-1'>
              <Label className='text-xs'>{t('identity.roleMappingJson')}</Label>
              <textarea
                rows={3}
                value={form.roleMappingJson}
                onChange={(e) => setForm({ ...form, roleMappingJson: e.target.value })}
                placeholder='{"engineering": ["editor"], "security": ["admin"]}'
                className='w-full rounded-md border border-input bg-background p-2 font-mono text-xs'
              />
            </div>

            <DialogFooter>
              <Button type='button' variant='outline' onClick={() => setDialogOpen(false)}>
                {t('common.cancel')}
              </Button>
              <Button
                type='submit'
                disabled={saveProviderMut.isPending}
                data-testid='identity-provider-submit-btn'
              >
                {saveProviderMut.isPending ? t('common.saving') : t('common.save')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(v) => {
          if (!v) setDeleteTarget(null)
        }}
        title={t('identity.deleteProviderTitle')}
        desc={t('identity.deleteProviderDesc', { name: deleteTarget?.name || '' })}
        destructive
        isLoading={deleteProviderMut.isPending}
        handleConfirm={() => {
          if (deleteTarget) deleteProviderMut.mutate(deleteTarget.providerId)
        }}
      />
    </div>
  )
}
