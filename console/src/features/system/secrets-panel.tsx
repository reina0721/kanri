import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  CheckCircle2,
  Eye,
  EyeOff,
  Info,
  KeyRound,
  Loader2,
  RefreshCw,
  Search,
  ShieldCheck,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'

export function SecretsPanel() {
  const { t } = useTranslation()
  const bearerToken = useAuthStore((s) => s.bearerToken)

  const [resource, setResource] = useState('')
  const [loading, setLoading] = useState(false)
  const [result, setResult] = useState<adminAPI.AdminSecretPayload | null>(null)
  const [revealedKeys, setRevealedKeys] = useState<Record<string, boolean>>({})

  const overviewQ = useQuery({
    queryKey: ['admin-secrets-overview', bearerToken],
    queryFn: () => adminAPI.getAdminSecretsOverview(bearerToken.trim()),
    enabled: Boolean(bearerToken.trim()),
    retry: false,
  })
  const overview = bearerToken.trim() ? (overviewQ.data ?? null) : null
  const activeResult = bearerToken.trim() ? result : null

  const handleInspect = async (
    e?: React.FormEvent,
    overrideToken?: string,
    targetOverride?: string,
  ) => {
    e?.preventDefault()
    const target = (targetOverride ?? resource).trim()
    if (!target) return
    if (targetOverride) setResource(targetOverride)
    const tok = (overrideToken ?? bearerToken).trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return
    }
    setLoading(true)
    setRevealedKeys({})
    try {
      const payload = await adminAPI.getAdminSecret(tok, target)
      setResult(payload)
    } catch (err) {
      setResult(null)
      toast.error(parseAdminError(err).message)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className='space-y-4' data-testid='system-secrets-panel'>
      <ElevatedBearerBar
        description={t('system.secrets.elevatedDesc')}
        onUnlocked={(tok) => {
          if (resource.trim()) void handleInspect(undefined, tok)
        }}
      />

      {overview && (
        <Card>
          <CardHeader className='flex flex-row flex-wrap items-center justify-between gap-2 pb-3'>
            <div>
              <CardTitle className='flex items-center gap-2 text-base'>
                <ShieldCheck className='size-4 text-primary' />
                <span>{t('system.secrets.overviewTitle')}</span>
                <Badge variant={overview.configured ? 'secondary' : 'outline'}>
                  {overview.provider || 'local'}
                </Badge>
              </CardTitle>
              <CardDescription className='text-xs'>
                {t('system.secrets.overviewDesc')}
              </CardDescription>
            </div>
            <Button
              size='sm'
              variant='outline'
              disabled={overviewQ.isFetching}
              onClick={() => void overviewQ.refetch()}
            >
              <RefreshCw
                className={`mr-1.5 size-3.5 ${overviewQ.isFetching ? 'animate-spin' : ''}`}
              />
              {t('common.refresh')}
            </Button>
          </CardHeader>
          <CardContent className='space-y-4'>
            <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/20 px-3.5 py-2.5 text-xs'>
              <div className='flex items-center gap-2'>
                <CheckCircle2
                  className={`size-4 ${
                    overview.localSigningSecret?.configured
                      ? 'text-emerald-600'
                      : 'text-amber-600'
                  }`}
                />
                <span className='font-medium'>{t('system.secrets.localSigningSecretLabel')}</span>
                <span className='font-mono text-muted-foreground'>
                  ({overview.localSigningSecret?.source || 'STORAGE_SIGNING_SECRET'})
                </span>
              </div>
              <Badge
                variant={overview.localSigningSecret?.configured ? 'secondary' : 'destructive'}
              >
                {overview.localSigningSecret?.configured
                  ? t('system.secrets.configuredBadge')
                  : t('system.secrets.missingBadge')}
              </Badge>
            </div>

            {!overview.configured ? (
              <div
                className='flex items-start gap-2.5 rounded-lg border border-blue-500/30 bg-blue-500/5 px-3.5 py-3 text-xs text-blue-900 dark:text-blue-200'
                data-testid='secrets-local-mode-notice'
              >
                <Info className='mt-0.5 size-4 shrink-0' />
                <p>{t('system.secrets.localModeNotice')}</p>
              </div>
            ) : (
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('system.secrets.colResource')}</TableHead>
                      <TableHead>{t('common.status')}</TableHead>
                      <TableHead>{t('system.secrets.colRotation')}</TableHead>
                      <TableHead>{t('system.secrets.colLastRotated')}</TableHead>
                      <TableHead>{t('system.secrets.colVersions')}</TableHead>
                      <TableHead className='text-right'>{t('common.actions')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {(overview.resources ?? []).length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={6}
                          className='py-6 text-center text-xs text-muted-foreground'
                        >
                          {t('common.empty')}
                        </TableCell>
                      </TableRow>
                    ) : (
                      overview.resources.map((res) => (
                        <TableRow key={res.resource}>
                          <TableCell className='font-mono text-xs font-medium'>
                            {res.resource}
                          </TableCell>
                          <TableCell>
                            <Badge
                              variant={res.status === 'ok' ? 'secondary' : 'destructive'}
                              className='text-[10px]'
                            >
                              {res.status}
                            </Badge>
                          </TableCell>
                          <TableCell className='text-xs'>
                            {res.rotationEnabled
                              ? t('system.secrets.rotationOn')
                              : t('system.secrets.rotationOff')}
                          </TableCell>
                          <TableCell className='text-xs text-muted-foreground'>
                            {res.lastRotatedAt
                              ? new Date(res.lastRotatedAt).toLocaleString()
                              : '—'}
                          </TableCell>
                          <TableCell className='font-mono text-xs'>{res.versionCount}</TableCell>
                          <TableCell className='text-right'>
                            <Button
                              size='sm'
                              variant='outline'
                              className='h-7 text-xs'
                              onClick={() => void handleInspect(undefined, undefined, res.resource)}
                            >
                              {t('system.secrets.inspectBtn')}
                            </Button>
                          </TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>
      )}

      <Card>
        <CardHeader className='pb-3'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <KeyRound className='size-4 text-primary' />
            <span>{t('system.secrets.title')}</span>
          </CardTitle>
          <CardDescription className='text-xs'>{t('system.secrets.desc')}</CardDescription>
        </CardHeader>
        <CardContent className='space-y-4'>
          <form onSubmit={(e) => void handleInspect(e)} className='flex flex-wrap gap-2'>
            <Input
              value={resource}
              onChange={(e) => setResource(e.target.value)}
              placeholder={t('system.secrets.resourcePlaceholder')}
              className='max-w-sm font-mono text-sm'
              required
            />
            <Button type='submit' size='sm' disabled={loading}>
              {loading ? (
                <Loader2 className='mr-1.5 size-4 animate-spin' />
              ) : (
                <Search className='mr-1.5 size-4' />
              )}
              {t('system.secrets.inspectBtn')}
            </Button>
          </form>

          {activeResult && (
            <div className='space-y-2 rounded-lg border p-3 text-xs'>
              <div className='flex items-center justify-between'>
                <span className='font-mono font-semibold'>{activeResult.resource}</span>
                <Badge variant='secondary'>
                  {t('system.secrets.keyCount', { count: Object.keys(activeResult.values ?? {}).length })}
                </Badge>
              </div>
              <div className='space-y-1.5'>
                {Object.entries(activeResult.values ?? {}).map(([k, v]) => {
                  const revealed = Boolean(revealedKeys[k])
                  return (
                    <div
                      key={k}
                      className='flex items-center justify-between gap-2 rounded bg-muted/40 px-2.5 py-1.5'
                    >
                      <div className='min-w-0'>
                        <span className='font-mono font-medium'>{k}: </span>
                        <span className='font-mono text-muted-foreground'>
                          {revealed ? JSON.stringify(v) : '••••••••••••'}
                        </span>
                      </div>
                      <Button
                        type='button'
                        size='icon'
                        variant='ghost'
                        className='h-6 w-6 shrink-0'
                        onClick={() =>
                          setRevealedKeys((prev) => ({ ...prev, [k]: !prev[k] }))
                        }
                      >
                        {revealed ? <EyeOff className='size-3.5' /> : <Eye className='size-3.5' />}
                      </Button>
                    </div>
                  )
                })}
              </div>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
