import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  Database,
  HardDrive,
  Loader2,
  Save,
  Server,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
import { ElevatedBearerBar } from '@/components/elevated-bearer-bar'

interface InfraReconfigDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
}

function ProbeInline({ result }: { result: adminAPI.SetupProbeResult | null }) {
  if (!result) return null
  return (
    <div
      className={`mt-2 flex items-start gap-2 rounded-md border px-2.5 py-2 text-xs ${
        result.ok
          ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200'
          : 'border-destructive/30 bg-destructive/10 text-destructive'
      }`}
    >
      {result.ok ? (
        <CheckCircle2 className='mt-0.5 size-3.5 shrink-0' />
      ) : (
        <XCircle className='mt-0.5 size-3.5 shrink-0' />
      )}
      <div>
        <p className='font-medium'>{result.message}</p>
        <p className='font-mono text-[10px] opacity-80'>
          {result.code} · {result.latencyMs}ms
        </p>
      </div>
    </div>
  )
}

interface InfraReconfigFormProps {
  initial?: adminAPI.RedactedInfrastructureConfig
  bearerToken: string
  onSaved: () => void
  onCancel: () => void
}

function InfraReconfigForm({ initial, bearerToken, onSaved, onCancel }: InfraReconfigFormProps) {
  const { t } = useTranslation()

  // Database state
  const [dbMode, setDbMode] = useState<'embedded' | 'mongodb' | 'postgres'>(() =>
    initial?.database.mode === 'mongodb'
      ? 'mongodb'
      : initial?.database.mode === 'postgres'
        ? 'postgres'
        : 'embedded',
  )
  const [embeddedPath, setEmbeddedPath] = useState(() => initial?.database.embeddedPath || '')
  const [mongoUri, setMongoUri] = useState(() => initial?.database.uri || '')
  const [postgresUri, setPostgresUri] = useState(() => initial?.database.uri || '')
  const [dbName, setDbName] = useState(() => initial?.database.name || 'kanri')
  const [dbUsername, setDbUsername] = useState(() => initial?.database.username || '')
  const [dbPassword, setDbPassword] = useState('')

  // Cache state
  const [cacheMode, setCacheMode] = useState<'memory' | 'redis'>(() =>
    initial?.cache.mode === 'redis' ? 'redis' : 'memory',
  )
  const [redisAddr, setRedisAddr] = useState(() => initial?.cache.addr || '')
  const [redisPassword, setRedisPassword] = useState('')
  const [redisDb, setRedisDb] = useState(() => initial?.cache.db ?? 0)

  // Storage state
  const [storageDriver, setStorageDriver] = useState<'local' | 's3'>(() =>
    initial?.objectStorage.driver === 's3' ? 's3' : 'local',
  )
  const [localRoot, setLocalRoot] = useState(() => initial?.objectStorage.localRoot || '')
  const [s3Endpoint, setS3Endpoint] = useState(() => initial?.objectStorage.endpoint || '')
  const [s3Bucket, setS3Bucket] = useState(() => initial?.objectStorage.bucket || '')
  const [s3Region, setS3Region] = useState(() => initial?.objectStorage.region || 'auto')
  const [s3AccessKey, setS3AccessKey] = useState(() => initial?.objectStorage.accessKeyId || '')
  const [s3SecretKey, setS3SecretKey] = useState('')
  const [s3PathStyle, setS3PathStyle] = useState(() => initial?.objectStorage.pathStyle ?? true)

  // Probes & saving
  const [dbProbe, setDbProbe] = useState<adminAPI.SetupProbeResult | null>(null)
  const [cacheProbe, setCacheProbe] = useState<adminAPI.SetupProbeResult | null>(null)
  const [storageProbe, setStorageProbe] = useState<adminAPI.SetupProbeResult | null>(null)
  const [testing, setTesting] = useState<'db' | 'cache' | 'storage' | null>(null)
  const [saving, setSaving] = useState(false)

  const buildDatabase = (): adminAPI.SetupDatabaseConfig =>
    dbMode === 'embedded'
      ? { mode: 'embedded', embeddedPath: embeddedPath.trim(), name: dbName.trim() }
      : dbMode === 'postgres'
        ? {
            mode: 'postgres',
            uri: postgresUri.trim() || undefined,
            name: dbName.trim() || undefined,
          }
        : {
            mode: 'mongodb',
            uri: mongoUri.trim(),
            name: dbName.trim(),
            username: dbUsername.trim() || undefined,
            password: dbPassword || undefined,
          }

  const buildCache = (): adminAPI.SetupCacheConfig =>
    cacheMode === 'memory'
      ? { mode: 'memory' }
      : {
          mode: 'redis',
          addr: redisAddr.trim(),
          password: redisPassword || undefined,
          db: Number.isFinite(redisDb) ? redisDb : 0,
        }

  const buildStorage = (): adminAPI.SetupObjectStorageConfig =>
    storageDriver === 'local'
      ? { driver: 'local', localRoot: localRoot.trim() }
      : {
          driver: 's3',
          endpoint: s3Endpoint.trim() || undefined,
          bucket: s3Bucket.trim(),
          region: s3Region.trim() || 'auto',
          accessKeyId: s3AccessKey.trim(),
          secretAccessKey: s3SecretKey || undefined,
          pathStyle: s3PathStyle,
        }

  const requireToken = () => {
    const tok = bearerToken.trim()
    if (!tok) {
      toast.error(t('elevated.unlockRequired'))
      return null
    }
    return tok
  }

  const handleProbe = async (target: 'db' | 'cache' | 'storage') => {
    const tok = requireToken()
    if (!tok) return
    setTesting(target)
    try {
      if (target === 'db') {
        const res = await adminAPI.testAdminInfrastructureDatabase(tok, buildDatabase())
        setDbProbe(res)
        if (res.ok) toast.success(res.message)
        else toast.error(res.message)
      } else if (target === 'cache') {
        const res = await adminAPI.testAdminInfrastructureCache(tok, buildCache())
        setCacheProbe(res)
        if (res.ok) toast.success(res.message)
        else toast.error(res.message)
      } else {
        const res = await adminAPI.testAdminInfrastructureStorage(tok, buildStorage())
        setStorageProbe(res)
        if (res.ok) toast.success(res.message)
        else toast.error(res.message)
      }
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTesting(null)
    }
  }

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    const tok = requireToken()
    if (!tok) return
    setSaving(true)
    try {
      await adminAPI.updateAdminInfrastructure(tok, {
        database: buildDatabase(),
        cache: buildCache(),
        objectStorage: buildStorage(),
      })
      toast.success(t('system.infra.savedRestartToast'))
      onSaved()
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setSaving(false)
    }
  }

  return (
    <form onSubmit={(e) => void handleSave(e)} className='space-y-5'>
      {/* Database */}
      <div className='space-y-3 rounded-lg border p-3.5'>
        <div className='flex items-center justify-between'>
          <Label className='flex items-center gap-1.5 font-semibold'>
            <Database className='size-4 text-primary' />
            <span>{t('setup.stepDb')}</span>
          </Label>
          <select
            value={dbMode}
            onChange={(e) => setDbMode(e.target.value as 'embedded' | 'mongodb' | 'postgres')}
            className='h-8 rounded-md border border-input bg-background px-2 text-xs'
          >
            <option value='embedded'>{t('setup.dbEmbeddedTitle')}</option>
            <option value='mongodb'>{t('setup.dbMongoTitle')}</option>
            <option value='postgres'>PostgreSQL</option>
          </select>
        </div>

        {dbMode === 'embedded' ? (
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('setup.embeddedPathLabel')}</Label>
              <Input
                value={embeddedPath}
                onChange={(e) => setEmbeddedPath(e.target.value)}
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('setup.dbNameLabel')}</Label>
              <Input
                value={dbName}
                onChange={(e) => setDbName(e.target.value)}
                className='font-mono text-xs'
              />
            </div>
          </div>
        ) : dbMode === 'postgres' ? (
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>PostgreSQL DSN</Label>
              <Input
                type='password'
                value={postgresUri}
                onChange={(e) => setPostgresUri(e.target.value)}
                placeholder={
                  initial?.database.hasPassword
                    ? t('system.infra.secretPreservedHint')
                    : 'postgres://user:pass@127.0.0.1:5432/kanri?sslmode=disable'
                }
                className='font-mono text-xs'
              />
            </div>
          </div>
        ) : (
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('setup.mongoUriLabel')}</Label>
              <Input
                value={mongoUri}
                onChange={(e) => setMongoUri(e.target.value)}
                placeholder='mongodb://127.0.0.1:27017/?replicaSet=kanri-rs'
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('setup.dbNameLabel')}</Label>
              <Input value={dbName} onChange={(e) => setDbName(e.target.value)} />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('setup.optionalUsername')}</Label>
              <Input value={dbUsername} onChange={(e) => setDbUsername(e.target.value)} />
            </div>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('setup.optionalPassword')}</Label>
              <Input
                type='password'
                value={dbPassword}
                onChange={(e) => setDbPassword(e.target.value)}
                placeholder={
                  initial?.database.hasPassword ? t('system.infra.secretPreservedHint') : ''
                }
              />
            </div>
          </div>
        )}

        <div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={testing === 'db'}
            onClick={() => void handleProbe('db')}
          >
            {testing === 'db' && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
            {t('setup.testConnectionBtn')}
          </Button>
          <ProbeInline result={dbProbe} />
        </div>
      </div>

      {/* Cache */}
      <div className='space-y-3 rounded-lg border p-3.5'>
        <div className='flex items-center justify-between'>
          <Label className='flex items-center gap-1.5 font-semibold'>
            <Server className='size-4 text-primary' />
            <span>{t('setup.cacheSection')}</span>
          </Label>
          <select
            value={cacheMode}
            onChange={(e) => setCacheMode(e.target.value as 'memory' | 'redis')}
            className='h-8 rounded-md border border-input bg-background px-2 text-xs'
          >
            <option value='memory'>{t('setup.cacheMemory')}</option>
            <option value='redis'>Redis</option>
          </select>
        </div>

        {cacheMode === 'redis' && (
          <div className='grid gap-3 sm:grid-cols-3'>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('setup.redisAddr')}</Label>
              <Input
                value={redisAddr}
                onChange={(e) => setRedisAddr(e.target.value)}
                placeholder='127.0.0.1:6379'
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>DB</Label>
              <Input
                type='number'
                min={0}
                max={15}
                value={redisDb}
                onChange={(e) => setRedisDb(Number(e.target.value) || 0)}
              />
            </div>
            <div className='space-y-1 sm:col-span-3'>
              <Label className='text-xs'>{t('setup.optionalPassword')}</Label>
              <Input
                type='password'
                value={redisPassword}
                onChange={(e) => setRedisPassword(e.target.value)}
                placeholder={
                  initial?.cache.hasPassword ? t('system.infra.secretPreservedHint') : ''
                }
              />
            </div>
          </div>
        )}

        <div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={testing === 'cache'}
            onClick={() => void handleProbe('cache')}
          >
            {testing === 'cache' && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
            {t('setup.testCacheBtn')}
          </Button>
          <ProbeInline result={cacheProbe} />
        </div>
      </div>

      {/* Object Storage */}
      <div className='space-y-3 rounded-lg border p-3.5'>
        <div className='flex items-center justify-between'>
          <Label className='flex items-center gap-1.5 font-semibold'>
            <HardDrive className='size-4 text-primary' />
            <span>{t('setup.storageSection')}</span>
          </Label>
          <select
            value={storageDriver}
            onChange={(e) => setStorageDriver(e.target.value as 'local' | 's3')}
            className='h-8 rounded-md border border-input bg-background px-2 text-xs'
          >
            <option value='local'>{t('setup.storageLocal')}</option>
            <option value='s3'>S3 / R2 / MinIO</option>
          </select>
        </div>

        {storageDriver === 'local' ? (
          <div className='space-y-1'>
            <Label className='text-xs'>{t('setup.localRootLabel')}</Label>
            <Input
              value={localRoot}
              onChange={(e) => setLocalRoot(e.target.value)}
              className='font-mono text-xs'
            />
          </div>
        ) : (
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1 sm:col-span-2'>
              <Label className='text-xs'>{t('system.infra.s3EndpointLabel')}</Label>
              <Input
                value={s3Endpoint}
                onChange={(e) => setS3Endpoint(e.target.value)}
                placeholder='https://<account>.r2.cloudflarestorage.com'
                className='font-mono text-xs'
              />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.infra.s3BucketLabel')}</Label>
              <Input value={s3Bucket} onChange={(e) => setS3Bucket(e.target.value)} />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.infra.s3RegionLabel')}</Label>
              <Input value={s3Region} onChange={(e) => setS3Region(e.target.value)} />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.infra.s3AccessKeyLabel')}</Label>
              <Input value={s3AccessKey} onChange={(e) => setS3AccessKey(e.target.value)} />
            </div>
            <div className='space-y-1'>
              <Label className='text-xs'>{t('system.infra.s3SecretKeyLabel')}</Label>
              <Input
                type='password'
                value={s3SecretKey}
                onChange={(e) => setS3SecretKey(e.target.value)}
                placeholder={
                  initial?.objectStorage.hasSecretAccessKey
                    ? t('system.infra.secretPreservedHint')
                    : ''
                }
              />
            </div>
            <div className='flex items-center gap-2 sm:col-span-2'>
              <Switch checked={s3PathStyle} onCheckedChange={setS3PathStyle} />
              <Label className='text-xs'>{t('system.infra.pathStyleLabel')}</Label>
            </div>
          </div>
        )}

        <div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={testing === 'storage'}
            onClick={() => void handleProbe('storage')}
          >
            {testing === 'storage' && <Loader2 className='mr-1.5 size-3.5 animate-spin' />}
            {t('setup.testStorageBtn')}
          </Button>
          <ProbeInline result={storageProbe} />
        </div>
      </div>

      <DialogFooter>
        <Button type='button' variant='outline' onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        <Button type='submit' disabled={saving}>
          {saving ? (
            <Loader2 className='mr-1.5 size-4 animate-spin' />
          ) : (
            <Save className='mr-1.5 size-4' />
          )}
          {t('system.infra.saveBtn')}
        </Button>
      </DialogFooter>
    </form>
  )
}

export function InfraReconfigDialog({ open, onOpenChange }: InfraReconfigDialogProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const bearerToken = useAuthStore((s) => s.bearerToken)
  const [restartNotice, setRestartNotice] = useState(false)

  const infraQ = useQuery({
    queryKey: ['admin-infrastructure'],
    queryFn: () => adminAPI.getAdminInfrastructure(),
    enabled: open,
  })

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setRestartNotice(false)
    }
    onOpenChange(nextOpen)
  }

  const envOverrides = infraQ.data?.envOverrides ?? []

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className='max-h-[88vh] overflow-y-auto sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>{t('system.infra.dialogTitle')}</DialogTitle>
          <DialogDescription>{t('system.infra.dialogDesc')}</DialogDescription>
        </DialogHeader>

        <div className='space-y-4'>
          <ElevatedBearerBar description={t('system.infra.elevatedDesc')} />

          <div className='flex items-start gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/5 px-3 py-2.5 text-xs text-amber-800 dark:text-amber-200'>
            <AlertTriangle className='mt-0.5 size-4 shrink-0' />
            <p>{t('system.infra.migrationWarning')}</p>
          </div>

          {envOverrides.length > 0 && (
            <div className='space-y-1.5 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2.5 text-xs text-destructive'>
              <p className='font-medium'>{t('system.infra.envOverridesWarning')}</p>
              <div className='flex flex-wrap gap-1'>
                {envOverrides.map((k) => (
                  <Badge key={k} variant='destructive' className='font-mono text-[10px]'>
                    {k}
                  </Badge>
                ))}
              </div>
            </div>
          )}

          {restartNotice && (
            <div className='flex items-start gap-2.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2.5 text-xs text-emerald-800 dark:text-emerald-200'>
              <CheckCircle2 className='mt-0.5 size-4 shrink-0' />
              <p>{t('system.infra.restartRequiredBanner')}</p>
            </div>
          )}

          {infraQ.isLoading ? (
            <div className='flex justify-center py-8'>
              <Loader2 className='size-5 animate-spin text-muted-foreground' />
            </div>
          ) : (
            <InfraReconfigForm
              key={infraQ.dataUpdatedAt}
              initial={infraQ.data}
              bearerToken={bearerToken}
              onSaved={() => {
                setRestartNotice(true)
                void qc.invalidateQueries({ queryKey: ['admin-infrastructure'] })
                void qc.invalidateQueries({ queryKey: ['setup-runtime-status'] })
              }}
              onCancel={() => handleOpenChange(false)}
            />
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
