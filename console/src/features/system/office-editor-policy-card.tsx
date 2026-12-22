import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Activity, CheckCircle2, FileEdit, Loader2, ShieldAlert, WifiOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import * as adminAPI from '@/lib/admin-api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

function asBool(val: unknown, fallback: boolean): boolean {
  return typeof val === 'boolean' ? val : fallback
}

function asStr(val: unknown, fallback = ''): string {
  return typeof val === 'string' ? val : fallback
}

function asNum(val: unknown, fallback: number): number {
  if (typeof val === 'number' && Number.isFinite(val) && val > 0) return val
  const parsed = Number(val)
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback
}

export function OfficeEditorPolicyCard({
  values,
  onChange,
}: {
  values: Record<string, unknown>
  onChange: (key: string, value: unknown) => void
}) {
  const { t } = useTranslation()
  const [probing, setProbing] = useState(false)
  const [probeResult, setProbeResult] = useState<adminAPI.AdminOfficeEditorProbeResult | null>(
    null,
  )

  const statusQ = useQuery({
    queryKey: ['admin', 'office-editor-status'],
    queryFn: () => adminAPI.getAdminOfficeEditorStatus(),
    staleTime: 10_000,
    retry: false,
  })

  const handleProbe = async () => {
    setProbing(true)
    try {
      const res = await adminAPI.probeAdminOfficeEditor({ force: true })
      setProbeResult(res)
      void statusQ.refetch()
    } finally {
      setProbing(false)
    }
  }

  const health = statusQ.data?.health
  const statusBadge = !health?.configured ? (
    <Badge variant='outline' className='text-[10px]'>
      {t('system.officeEditor.statusUnconfigured')}
    </Badge>
  ) : health.healthy ? (
    <Badge className='gap-1 bg-emerald-500/15 text-[10px] text-emerald-700 hover:bg-emerald-500/15 dark:text-emerald-300'>
      <CheckCircle2 className='size-3' />
      <span>{t('system.officeEditor.statusHealthy')}</span>
    </Badge>
  ) : health.circuitState === 'open' ? (
    <Badge variant='destructive' className='gap-1 text-[10px]'>
      <ShieldAlert className='size-3' />
      <span>{t('system.officeEditor.statusCircuitOpen')}</span>
    </Badge>
  ) : (
    <Badge variant='secondary' className='gap-1 text-[10px] text-amber-700 dark:text-amber-300'>
      <WifiOff className='size-3' />
      <span>{t('system.officeEditor.statusOffline')}</span>
    </Badge>
  )

  return (
    <Card data-testid='office-editor-policy-card'>
      <CardHeader className='pb-3'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='space-y-1'>
            <CardTitle className='flex items-center gap-2 text-base'>
              <FileEdit className='size-4 text-primary' />
              <span>{t('system.officeEditor.title')}</span>
              {statusBadge}
            </CardTitle>
            <CardDescription className='text-xs'>{t('system.officeEditor.desc')}</CardDescription>
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={probing}
            onClick={() => void handleProbe()}
            className='gap-1.5'
            data-testid='office-editor-probe-btn'
          >
            {probing ? (
              <Loader2 className='size-3.5 animate-spin' />
            ) : (
              <Activity className='size-3.5' />
            )}
            <span>{t('system.officeEditor.probeBtn')}</span>
          </Button>
        </div>
      </CardHeader>

      <CardContent className='space-y-4'>
        {probeResult && (
          <div
            className={`rounded-md border px-3 py-2 text-xs ${
              probeResult.reachable
                ? 'border-emerald-500/40 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200'
                : 'border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-200'
            }`}
            data-testid='office-editor-probe-result'
          >
            <span className='font-medium'>
              {probeResult.reachable
                ? t('system.officeEditor.probeSuccess', { ms: probeResult.latencyMs })
                : t('system.officeEditor.probeFailed', {
                    reason: probeResult.message || probeResult.circuitState,
                  })}
            </span>
          </div>
        )}

        <div className='flex items-center justify-between rounded-md border px-3 py-2.5'>
          <div className='space-y-0.5'>
            <Label className='text-xs font-medium'>{t('system.officeEditor.enabled')}</Label>
            <p className='text-[11px] text-muted-foreground'>
              {t('system.officeEditor.enabledHint')}
            </p>
          </div>
          <Switch
            checked={asBool(values.enabled, false)}
            onCheckedChange={(v) => onChange('enabled', v)}
            data-testid='office-editor-enabled-switch'
          />
        </div>

        <div className='grid gap-3 sm:grid-cols-2'>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.provider')}</Label>
            <select
              value={asStr(values.provider, 'onlyoffice')}
              onChange={(e) => onChange('provider', e.target.value)}
              className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
            >
              <option value='onlyoffice'>onlyoffice</option>
            </select>
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.serverUrl')}</Label>
            <Input
              value={asStr(values.serverUrl, '')}
              onChange={(e) => onChange('serverUrl', e.target.value)}
              placeholder='http://onlyoffice:80'
              className='font-mono text-xs'
            />
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.publicUrl')}</Label>
            <Input
              value={asStr(values.publicUrl, '')}
              onChange={(e) => onChange('publicUrl', e.target.value)}
              placeholder='https://office.example.com'
              className='font-mono text-xs'
            />
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.callbackBaseUrl')}</Label>
            <Input
              value={asStr(values.kanriCallbackBaseUrl, '')}
              onChange={(e) => onChange('kanriCallbackBaseUrl', e.target.value)}
              placeholder='http://kanri:8080'
              className='font-mono text-xs'
            />
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.autoLockMode')}</Label>
            <select
              value={asStr(values.autoLockMode, 'exclusive')}
              onChange={(e) => onChange('autoLockMode', e.target.value)}
              className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
            >
              <option value='exclusive'>exclusive</option>
              <option value='advisory'>advisory</option>
              <option value='none'>none</option>
            </select>
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.conflictPolicy')}</Label>
            <select
              value={asStr(values.conflictPolicy, 'save_conflict_copy')}
              onChange={(e) => onChange('conflictPolicy', e.target.value)}
              className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-sm'
            >
              <option value='save_conflict_copy'>save_conflict_copy</option>
              <option value='reject'>reject</option>
            </select>
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.maxFileSizeMb')}</Label>
            <Input
              type='number'
              min={1}
              max={250}
              value={String(asNum(values.maxFileSizeMb, 50))}
              onChange={(e) => {
                const n = Number(e.target.value)
                if (Number.isFinite(n) && n >= 1 && n <= 250) {
                  onChange('maxFileSizeMb', Math.trunc(n))
                }
              }}
              className='font-mono text-xs'
            />
          </div>
          <div className='space-y-1'>
            <Label className='text-xs'>{t('system.officeEditor.circuitCooldownSeconds')}</Label>
            <Input
              type='number'
              min={5}
              max={600}
              value={String(asNum(values.circuitCooldownSeconds, 30))}
              onChange={(e) => {
                const n = Number(e.target.value)
                if (Number.isFinite(n) && n >= 5 && n <= 600) {
                  onChange('circuitCooldownSeconds', Math.trunc(n))
                }
              }}
              className='font-mono text-xs'
            />
          </div>
        </div>
      </CardContent>
    </Card>
  )
}
