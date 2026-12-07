import { useEffect, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import {
  ArrowLeft,
  ArrowRight,
  BookOpenCheck,
  Check,
  CheckCircle2,
  Database,
  HardDrive,
  KeyRound,
  Loader2,
  RefreshCw,
  Rocket,
  Server,
  ServerOff,
  ShieldCheck,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { LanguageSwitcher } from '@/components/language-switcher'
import { ThemeSwitch } from '@/components/theme-switch'

type StepIndex = 0 | 1 | 2 | 3

function ProbeBadge({ result }: { result: adminAPI.SetupProbeResult | null }) {
  if (!result) return null
  return (
    <div
      className={cn(
        'flex items-start gap-2 rounded-lg border px-3 py-2 text-xs',
        result.ok
          ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
          : 'border-destructive/30 bg-destructive/10 text-destructive'
      )}
      data-testid='setup-probe-result'
    >
      {result.ok ? (
        <CheckCircle2 className='size-4 shrink-0 mt-0.5' />
      ) : (
        <XCircle className='size-4 shrink-0 mt-0.5' />
      )}
      <div className='space-y-0.5'>
        <p className='font-medium'>{result.message}</p>
        <p className='opacity-80'>
          {result.code} · {result.latencyMs}ms
        </p>
      </div>
    </div>
  )
}

export function SetupWizardPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const bootstrapAuth = useAuthStore((s) => s.auth.bootstrap)

  const [loadingStatus, setLoadingStatus] = useState(true)
  const [unreachable, setUnreachable] = useState(false)
  const [status, setStatus] = useState<adminAPI.SetupStatus | null>(null)

  const [step, setStep] = useState<StepIndex>(0)

  // Step 1: Database
  const [dbMode, setDbMode] = useState<'embedded' | 'mongodb'>('embedded')
  const [embeddedPath, setEmbeddedPath] = useState('.data/kanri.embedded.db')
  const [mongoUri, setMongoUri] = useState('mongodb://127.0.0.1:27017/?replicaSet=kanri-rs')
  const [dbName, setDbName] = useState('kanri')
  const [dbUsername, setDbUsername] = useState('')
  const [dbPassword, setDbPassword] = useState('')
  const [testingDb, setTestingDb] = useState(false)
  const [dbProbe, setDbProbe] = useState<adminAPI.SetupProbeResult | null>(null)

  // Step 2: Cache & Object Storage
  const [cacheMode, setCacheMode] = useState<'memory' | 'redis'>('memory')
  const [redisAddr, setRedisAddr] = useState('127.0.0.1:6379')
  const [redisPassword, setRedisPassword] = useState('')
  const [redisDb, setRedisDb] = useState('0')
  const [testingCache, setTestingCache] = useState(false)
  const [cacheProbe, setCacheProbe] = useState<adminAPI.SetupProbeResult | null>(null)

  const [storageDriver, setStorageDriver] = useState<'local' | 's3'>('local')
  const [localRoot, setLocalRoot] = useState('.data/blobs')
  const [s3Endpoint, setS3Endpoint] = useState('')
  const [s3Bucket, setS3Bucket] = useState('')
  const [s3Region, setS3Region] = useState('us-east-1')
  const [s3AccessKey, setS3AccessKey] = useState('')
  const [s3SecretKey, setS3SecretKey] = useState('')
  const [s3PathStyle, setS3PathStyle] = useState(true)
  const [testingStorage, setTestingStorage] = useState(false)
  const [storageProbe, setStorageProbe] = useState<adminAPI.SetupProbeResult | null>(null)

  // Step 3: Super Admin & Setup Token (only when non-loopback)
  const [adminEmail, setAdminEmail] = useState('')
  const [adminUsername, setAdminUsername] = useState('admin')
  const [adminNickname, setAdminNickname] = useState('')
  const [adminPassword, setAdminPassword] = useState('')
  const [adminPasswordConfirm, setAdminPasswordConfirm] = useState('')
  const [setupToken, setSetupToken] = useState('')

  // Step 4: Applying
  const [applying, setApplying] = useState(false)

  const loadStatus = async () => {
    setLoadingStatus(true)
    setUnreachable(false)
    try {
      const st = await adminAPI.getSetupStatus()
      if (st.configured) {
        await bootstrapAuth()
        const currentProfile = useAuthStore.getState().profile
        void navigate({ to: currentProfile ? '/' : '/sign-in', replace: true })
        return
      }
      setStatus(st)
      if (st.defaults) {
        setEmbeddedPath(st.defaults.embeddedPath || '.data/kanri.embedded.db')
        setDbName(st.defaults.dbName || 'kanri')
        setLocalRoot(st.defaults.localRoot || '.data/blobs')
      }
    } catch {
      setUnreachable(true)
    } finally {
      setLoadingStatus(false)
    }
  }

  useEffect(() => {
    void loadStatus()
  }, [])

  const buildDatabaseConfig = (): adminAPI.SetupDatabaseConfig =>
    dbMode === 'embedded'
      ? {
          mode: 'embedded',
          embeddedPath: embeddedPath.trim(),
          name: dbName.trim() || 'kanri',
        }
      : {
          mode: 'mongodb',
          uri: mongoUri.trim(),
          name: dbName.trim() || 'kanri',
          username: dbUsername.trim() || undefined,
          password: dbPassword || undefined,
        }

  const buildCacheConfig = (): adminAPI.SetupCacheConfig =>
    cacheMode === 'memory'
      ? { mode: 'memory' }
      : {
          mode: 'redis',
          addr: redisAddr.trim(),
          password: redisPassword || undefined,
          db: Number.parseInt(redisDb, 10) || 0,
        }

  const buildStorageConfig = (): adminAPI.SetupObjectStorageConfig =>
    storageDriver === 'local'
      ? { driver: 'local', localRoot: localRoot.trim() }
      : {
          driver: 's3',
          endpoint: s3Endpoint.trim() || undefined,
          bucket: s3Bucket.trim(),
          region: s3Region.trim() || 'us-east-1',
          accessKeyId: s3AccessKey.trim(),
          secretAccessKey: s3SecretKey,
          pathStyle: s3PathStyle,
        }

  const handleTestDatabase = async () => {
    setTestingDb(true)
    setDbProbe(null)
    try {
      const res = await adminAPI.testSetupDatabase(buildDatabaseConfig(), setupToken)
      setDbProbe(res)
      if (res.ok) toast.success(res.message)
      else toast.error(res.message)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTestingDb(false)
    }
  }

  const handleTestCache = async () => {
    setTestingCache(true)
    setCacheProbe(null)
    try {
      const res = await adminAPI.testSetupCache(buildCacheConfig(), setupToken)
      setCacheProbe(res)
      if (res.ok) toast.success(res.message)
      else toast.error(res.message)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTestingCache(false)
    }
  }

  const handleTestStorage = async () => {
    setTestingStorage(true)
    setStorageProbe(null)
    try {
      const res = await adminAPI.testSetupStorage(buildStorageConfig(), setupToken)
      setStorageProbe(res)
      if (res.ok) toast.success(res.message)
      else toast.error(res.message)
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setTestingStorage(false)
    }
  }

  const canProceedFromStep = (): boolean => {
    if (step === 0) {
      if (dbMode === 'embedded') return embeddedPath.trim().length > 0
      return mongoUri.trim().length > 0 && dbName.trim().length > 0
    }
    if (step === 1) {
      if (cacheMode === 'redis' && redisAddr.trim().length === 0) return false
      if (storageDriver === 'local') return localRoot.trim().length > 0
      return (
        s3Bucket.trim().length > 0 &&
        s3AccessKey.trim().length > 0 &&
        s3SecretKey.length > 0
      )
    }
    if (step === 2) {
      if (!adminEmail.trim().includes('@')) return false
      if (adminUsername.trim().length < 2) return false
      if (adminPassword.length < 8) return false
      if (adminPassword !== adminPasswordConfirm) return false
      if (status?.requiresSetupToken && setupToken.trim().length === 0) return false
      return true
    }
    return true
  }

  const handleNext = () => {
    if (step === 2) {
      if (status?.requiresSetupToken && setupToken.trim().length === 0) {
        toast.error(t('setup.tokenRequired'))
        return
      }
      if (!adminEmail.trim().includes('@')) {
        toast.error(t('setup.invalidEmail'))
        return
      }
      if (adminUsername.trim().length < 2) {
        toast.error(t('setup.usernameTooShort'))
        return
      }
      if (adminPassword.length < 8) {
        toast.error(t('setup.passwordTooShort'))
        return
      }
      if (adminPassword !== adminPasswordConfirm) {
        toast.error(t('setup.passwordMismatch'))
        return
      }
    } else if (!canProceedFromStep()) {
      toast.error(t('setup.fillRequired'))
      return
    }
    setStep((s) => Math.min(3, s + 1) as StepIndex)
  }

  const handleApply = async () => {
    setApplying(true)
    try {
      const res = await adminAPI.applySetup(
        {
          database: buildDatabaseConfig(),
          cache: buildCacheConfig(),
          objectStorage: buildStorageConfig(),
          admin: {
            email: adminEmail.trim(),
            username: adminUsername.trim(),
            nickname: adminNickname.trim() || undefined,
            password: adminPassword,
          },
        },
        setupToken
      )
      await bootstrapAuth()
      if (res.alreadyBootstrapped) {
        toast.info(t('setup.appliedExistingDb'))
        void navigate({ to: '/sign-in', replace: true })
      } else {
        toast.success(t('setup.appliedSuccess'))
        void navigate({ to: '/', replace: true })
      }
    } catch (err) {
      toast.error(parseAdminError(err).message)
    } finally {
      setApplying(false)
    }
  }

  const steps = [
    { id: 0, label: t('setup.stepDb'), icon: Database },
    { id: 1, label: t('setup.stepStorage'), icon: HardDrive },
    { id: 2, label: t('setup.stepAdmin'), icon: ShieldCheck },
    { id: 3, label: t('setup.stepReview'), icon: Rocket },
  ] as const

  if (loadingStatus) {
    return (
      <div className='flex min-h-screen items-center justify-center bg-background'>
        <Loader2 className='size-6 animate-spin text-muted-foreground' />
      </div>
    )
  }

  if (unreachable) {
    return (
      <div className='relative flex min-h-screen items-center justify-center bg-background p-4'>
        <div className='absolute top-4 right-4 flex items-center gap-2'>
          <LanguageSwitcher />
          <ThemeSwitch />
        </div>
        <Card className='w-full max-w-md'>
          <CardHeader className='space-y-2 text-center'>
            <div className='mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-destructive/10 text-destructive'>
              <ServerOff className='size-6' />
            </div>
            <CardTitle>{t('setup.unreachableTitle')}</CardTitle>
            <CardDescription>{t('setup.unreachableDesc')}</CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <code className='block rounded-md border bg-muted/50 px-3 py-2 text-xs font-mono'>
              cd backend &amp;&amp; make run
            </code>
            <Button className='w-full' onClick={() => void loadStatus()}>
              <RefreshCw className='mr-2 size-4' />
              {t('setup.retryButton')}
            </Button>
          </CardContent>
        </Card>
      </div>
    )
  }

  return (
    <div className='relative flex min-h-screen flex-col items-center justify-center bg-background px-4 py-10'>
      <div className='absolute top-4 right-4 flex items-center gap-2'>
        <LanguageSwitcher />
        <ThemeSwitch />
      </div>

      <div className='w-full max-w-2xl space-y-6'>
        <div className='text-center space-y-2'>
          <div className='mx-auto flex h-12 w-12 items-center justify-center rounded-xl bg-primary/10 text-primary'>
            <BookOpenCheck className='size-6' />
          </div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('setup.wizardTitle')}</h1>
          <p className='text-sm text-muted-foreground'>{t('setup.wizardSubtitle')}</p>
        </div>

        {/* Stepper */}
        <ol className='grid grid-cols-4 gap-2'>
          {steps.map((s) => {
            const Icon = s.icon
            const active = step === s.id
            const done = step > s.id
            return (
              <li
                key={s.id}
                className={cn(
                  'flex items-center gap-2 rounded-lg border px-3 py-2 text-xs font-medium transition-colors',
                  active
                    ? 'border-primary bg-primary/5 text-primary'
                    : done
                      ? 'border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-300'
                      : 'border-border bg-card text-muted-foreground'
                )}
              >
                <span className='flex size-5 shrink-0 items-center justify-center rounded-full bg-background border'>
                  {done ? <Check className='size-3' /> : <Icon className='size-3' />}
                </span>
                <span className='truncate'>{s.label}</span>
              </li>
            )
          })}
        </ol>

        <Card>
          <CardHeader>
            <CardTitle className='text-lg'>{steps[step].label}</CardTitle>
            <CardDescription>
              {step === 0 && t('setup.stepDbDesc')}
              {step === 1 && t('setup.stepStorageDesc')}
              {step === 2 && t('setup.stepAdminDesc')}
              {step === 3 && t('setup.stepReviewDesc')}
            </CardDescription>
          </CardHeader>

          <CardContent className='space-y-5'>
            {/* Step 1: Database */}
            {step === 0 && (
              <>
                <div className='grid gap-3 sm:grid-cols-2'>
                  <button
                    type='button'
                    onClick={() => {
                      setDbMode('embedded')
                      setDbProbe(null)
                    }}
                    className={cn(
                      'flex flex-col items-start gap-1.5 rounded-xl border p-4 text-left transition-all',
                      dbMode === 'embedded'
                        ? 'border-primary bg-primary/5 ring-1 ring-primary'
                        : 'border-border hover:bg-muted/40'
                    )}
                    data-testid='setup-db-embedded'
                  >
                    <div className='flex w-full items-center justify-between'>
                      <span className='font-semibold text-sm'>{t('setup.dbEmbeddedTitle')}</span>
                      <Badge variant='secondary'>{t('setup.recommended')}</Badge>
                    </div>
                    <p className='text-xs text-muted-foreground leading-relaxed'>
                      {t('setup.dbEmbeddedDesc')}
                    </p>
                  </button>

                  <button
                    type='button'
                    onClick={() => {
                      setDbMode('mongodb')
                      setDbProbe(null)
                    }}
                    className={cn(
                      'flex flex-col items-start gap-1.5 rounded-xl border p-4 text-left transition-all',
                      dbMode === 'mongodb'
                        ? 'border-primary bg-primary/5 ring-1 ring-primary'
                        : 'border-border hover:bg-muted/40'
                    )}
                    data-testid='setup-db-mongodb'
                  >
                    <div className='flex w-full items-center justify-between'>
                      <span className='font-semibold text-sm'>{t('setup.dbMongoTitle')}</span>
                      <Badge variant='outline'>{t('setup.productionCluster')}</Badge>
                    </div>
                    <p className='text-xs text-muted-foreground leading-relaxed'>
                      {t('setup.dbMongoDesc')}
                    </p>
                  </button>
                </div>

                {dbMode === 'embedded' ? (
                  <div className='grid gap-4 sm:grid-cols-2'>
                    <div className='space-y-1.5 sm:col-span-2'>
                      <Label htmlFor='setup-embedded-path'>{t('setup.embeddedPathLabel')}</Label>
                      <Input
                        id='setup-embedded-path'
                        value={embeddedPath}
                        onChange={(e) => setEmbeddedPath(e.target.value)}
                        data-testid='setup-embedded-path'
                      />
                    </div>
                    <div className='space-y-1.5'>
                      <Label htmlFor='setup-db-name-emb'>{t('setup.dbNameLabel')}</Label>
                      <Input
                        id='setup-db-name-emb'
                        value={dbName}
                        onChange={(e) => setDbName(e.target.value)}
                      />
                    </div>
                  </div>
                ) : (
                  <div className='grid gap-4 sm:grid-cols-2'>
                    <div className='space-y-1.5 sm:col-span-2'>
                      <Label htmlFor='setup-mongo-uri'>{t('setup.mongoUriLabel')}</Label>
                      <Input
                        id='setup-mongo-uri'
                        value={mongoUri}
                        onChange={(e) => setMongoUri(e.target.value)}
                        placeholder='mongodb://127.0.0.1:27017/?replicaSet=kanri-rs'
                        data-testid='setup-mongo-uri'
                      />
                    </div>
                    <div className='space-y-1.5'>
                      <Label htmlFor='setup-db-name'>{t('setup.dbNameLabel')}</Label>
                      <Input
                        id='setup-db-name'
                        value={dbName}
                        onChange={(e) => setDbName(e.target.value)}
                      />
                    </div>
                    <div className='space-y-1.5'>
                      <Label htmlFor='setup-db-user'>{t('setup.optionalUsername')}</Label>
                      <Input
                        id='setup-db-user'
                        value={dbUsername}
                        onChange={(e) => setDbUsername(e.target.value)}
                      />
                    </div>
                    <div className='space-y-1.5 sm:col-span-2'>
                      <Label htmlFor='setup-db-pwd'>{t('setup.optionalPassword')}</Label>
                      <Input
                        id='setup-db-pwd'
                        type='password'
                        value={dbPassword}
                        onChange={(e) => setDbPassword(e.target.value)}
                      />
                    </div>
                  </div>
                )}

                {status?.requiresSetupToken && (
                  <div className='space-y-1.5 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3'>
                    <Label htmlFor='setup-token-early' className='flex items-center gap-1.5'>
                      <KeyRound className='size-3.5 text-amber-600' />
                      {t('setup.tokenLabel')}
                    </Label>
                    <Input
                      id='setup-token-early'
                      value={setupToken}
                      onChange={(e) => setSetupToken(e.target.value)}
                      placeholder={t('setup.tokenPlaceholder')}
                    />
                  </div>
                )}

                <div className='flex items-center gap-3'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    onClick={() => void handleTestDatabase()}
                    disabled={testingDb}
                    data-testid='setup-test-db'
                  >
                    {testingDb && <Loader2 className='mr-2 size-3.5 animate-spin' />}
                    {dbMode === 'embedded' ? t('setup.checkPathBtn') : t('setup.testConnectionBtn')}
                  </Button>
                </div>
                <ProbeBadge result={dbProbe} />
              </>
            )}

            {/* Step 2: Cache & Object Storage */}
            {step === 1 && (
              <div className='space-y-6'>
                {/* Cache */}
                <div className='space-y-3'>
                  <div className='flex items-center justify-between'>
                    <Label className='text-sm font-semibold'>{t('setup.cacheSection')}</Label>
                    <div className='flex gap-2'>
                      <Button
                        type='button'
                        size='sm'
                        variant={cacheMode === 'memory' ? 'default' : 'outline'}
                        onClick={() => {
                          setCacheMode('memory')
                          setCacheProbe(null)
                        }}
                      >
                        {t('setup.cacheMemory')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant={cacheMode === 'redis' ? 'default' : 'outline'}
                        onClick={() => {
                          setCacheMode('redis')
                          setCacheProbe(null)
                        }}
                      >
                        Redis
                      </Button>
                    </div>
                  </div>
                  {cacheMode === 'redis' && (
                    <div className='grid gap-3 sm:grid-cols-3 rounded-lg border p-3'>
                      <div className='space-y-1 sm:col-span-2'>
                        <Label>{t('setup.redisAddr')}</Label>
                        <Input value={redisAddr} onChange={(e) => setRedisAddr(e.target.value)} />
                      </div>
                      <div className='space-y-1'>
                        <Label>DB</Label>
                        <Input value={redisDb} onChange={(e) => setRedisDb(e.target.value)} />
                      </div>
                      <div className='space-y-1 sm:col-span-3'>
                        <Label>{t('setup.optionalPassword')}</Label>
                        <Input
                          type='password'
                          value={redisPassword}
                          onChange={(e) => setRedisPassword(e.target.value)}
                        />
                      </div>
                      <div className='sm:col-span-3'>
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => void handleTestCache()}
                          disabled={testingCache}
                        >
                          {testingCache && <Loader2 className='mr-2 size-3.5 animate-spin' />}
                          {t('setup.testCacheBtn')}
                        </Button>
                      </div>
                    </div>
                  )}
                  <ProbeBadge result={cacheProbe} />
                </div>

                {/* Object Storage */}
                <div className='space-y-3 border-t pt-4'>
                  <div className='flex items-center justify-between'>
                    <Label className='text-sm font-semibold'>{t('setup.storageSection')}</Label>
                    <div className='flex gap-2'>
                      <Button
                        type='button'
                        size='sm'
                        variant={storageDriver === 'local' ? 'default' : 'outline'}
                        onClick={() => {
                          setStorageDriver('local')
                          setStorageProbe(null)
                        }}
                      >
                        {t('setup.storageLocal')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant={storageDriver === 's3' ? 'default' : 'outline'}
                        onClick={() => {
                          setStorageDriver('s3')
                          setStorageProbe(null)
                        }}
                      >
                        S3 / MinIO / R2
                      </Button>
                    </div>
                  </div>

                  {storageDriver === 'local' ? (
                    <div className='space-y-2'>
                      <Label htmlFor='setup-local-root'>{t('setup.localRootLabel')}</Label>
                      <Input
                        id='setup-local-root'
                        value={localRoot}
                        onChange={(e) => setLocalRoot(e.target.value)}
                        data-testid='setup-local-root'
                      />
                    </div>
                  ) : (
                    <div className='grid gap-3 sm:grid-cols-2 rounded-lg border p-3'>
                      <div className='space-y-1 sm:col-span-2'>
                        <Label>Endpoint URL</Label>
                        <Input
                          value={s3Endpoint}
                          onChange={(e) => setS3Endpoint(e.target.value)}
                          placeholder='http://127.0.0.1:9000'
                        />
                      </div>
                      <div className='space-y-1'>
                        <Label>Bucket</Label>
                        <Input value={s3Bucket} onChange={(e) => setS3Bucket(e.target.value)} />
                      </div>
                      <div className='space-y-1'>
                        <Label>Region</Label>
                        <Input value={s3Region} onChange={(e) => setS3Region(e.target.value)} />
                      </div>
                      <div className='space-y-1'>
                        <Label>Access Key ID</Label>
                        <Input value={s3AccessKey} onChange={(e) => setS3AccessKey(e.target.value)} />
                      </div>
                      <div className='space-y-1'>
                        <Label>Secret Access Key</Label>
                        <Input
                          type='password'
                          value={s3SecretKey}
                          onChange={(e) => setS3SecretKey(e.target.value)}
                        />
                      </div>
                      <div className='flex items-center gap-2 sm:col-span-2'>
                        <Switch checked={s3PathStyle} onCheckedChange={setS3PathStyle} />
                        <Label className='text-xs'>Force Path Style (MinIO / Self-hosted S3)</Label>
                      </div>
                    </div>
                  )}

                  <Button
                    type='button'
                    size='sm'
                    variant='outline'
                    onClick={() => void handleTestStorage()}
                    disabled={testingStorage}
                    data-testid='setup-test-storage'
                  >
                    {testingStorage && <Loader2 className='mr-2 size-3.5 animate-spin' />}
                    {t('setup.testStorageBtn')}
                  </Button>
                  <ProbeBadge result={storageProbe} />
                </div>
              </div>
            )}

            {/* Step 3: Initial Super Admin & Loopback/Remote Token */}
            {step === 2 && (
              <div className='space-y-4'>
                {status?.isLoopbackRequest && !status.requiresSetupToken ? (
                  <div
                    className='flex items-center gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300'
                    data-testid='setup-loopback-exempt-badge'
                  >
                    <CheckCircle2 className='size-4 shrink-0' />
                    <span>{t('setup.loopbackExemptNotice')}</span>
                  </div>
                ) : (
                  <div className='space-y-1.5 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3'>
                    <Label htmlFor='setup-token-input' className='flex items-center gap-1.5'>
                      <KeyRound className='size-3.5 text-amber-600' />
                      {t('setup.tokenLabel')}
                    </Label>
                    <Input
                      id='setup-token-input'
                      value={setupToken}
                      onChange={(e) => setSetupToken(e.target.value)}
                      placeholder={t('setup.tokenPlaceholder')}
                      required
                      data-testid='setup-token-input'
                    />
                    <p className='text-xs text-muted-foreground'>{t('setup.tokenHelp')}</p>
                  </div>
                )}

                <div className='grid gap-4 sm:grid-cols-2'>
                  <div className='space-y-1.5'>
                    <Label htmlFor='setup-admin-email'>{t('users.email')}</Label>
                    <Input
                      id='setup-admin-email'
                      type='email'
                      value={adminEmail}
                      onChange={(e) => setAdminEmail(e.target.value)}
                      placeholder='admin@kanri.local'
                      required
                      data-testid='setup-admin-email'
                    />
                  </div>
                  <div className='space-y-1.5'>
                    <Label htmlFor='setup-admin-username'>{t('users.username')}</Label>
                    <Input
                      id='setup-admin-username'
                      value={adminUsername}
                      onChange={(e) => setAdminUsername(e.target.value)}
                      required
                      data-testid='setup-admin-username'
                    />
                  </div>
                  <div className='space-y-1.5 sm:col-span-2'>
                    <Label htmlFor='setup-admin-nickname'>{t('users.nickname')}</Label>
                    <Input
                      id='setup-admin-nickname'
                      value={adminNickname}
                      onChange={(e) => setAdminNickname(e.target.value)}
                      placeholder={t('auth.nicknamePlaceholder')}
                      data-testid='setup-admin-nickname'
                    />
                  </div>
                  <div className='space-y-1.5'>
                    <Label htmlFor='setup-admin-password'>{t('users.password')}</Label>
                    <Input
                      id='setup-admin-password'
                      type='password'
                      value={adminPassword}
                      onChange={(e) => setAdminPassword(e.target.value)}
                      placeholder={t('setup.passwordHint')}
                      minLength={8}
                      required
                      data-testid='setup-admin-password'
                    />
                    <p className='text-xs text-muted-foreground'>{t('setup.passwordHint')}</p>
                  </div>
                  <div className='space-y-1.5'>
                    <Label htmlFor='setup-admin-confirm'>{t('setup.confirmPassword')}</Label>
                    <Input
                      id='setup-admin-confirm'
                      type='password'
                      value={adminPasswordConfirm}
                      onChange={(e) => setAdminPasswordConfirm(e.target.value)}
                      placeholder={t('setup.passwordHint')}
                      minLength={8}
                      required
                      data-testid='setup-admin-confirm'
                    />
                  </div>
                </div>
              </div>
            )}

            {/* Step 4: Review & Apply */}
            {step === 3 && (
              <div className='space-y-4'>
                <div className='rounded-xl border divide-y text-sm'>
                  <div className='flex items-center justify-between px-4 py-3'>
                    <span className='text-muted-foreground flex items-center gap-2'>
                      <Database className='size-4' />
                      {t('setup.stepDb')}
                    </span>
                    <span className='font-medium text-right'>
                      {dbMode === 'embedded'
                        ? `${t('setup.dbEmbeddedTitle')} (${embeddedPath})`
                        : `MongoDB (${dbName})`}
                    </span>
                  </div>
                  <div className='flex items-center justify-between px-4 py-3'>
                    <span className='text-muted-foreground flex items-center gap-2'>
                      <Server className='size-4' />
                      {t('setup.cacheSection')}
                    </span>
                    <span className='font-medium'>
                      {cacheMode === 'memory' ? t('setup.cacheMemory') : `Redis (${redisAddr})`}
                    </span>
                  </div>
                  <div className='flex items-center justify-between px-4 py-3'>
                    <span className='text-muted-foreground flex items-center gap-2'>
                      <HardDrive className='size-4' />
                      {t('setup.storageSection')}
                    </span>
                    <span className='font-medium'>
                      {storageDriver === 'local'
                        ? `${t('setup.storageLocal')} (${localRoot})`
                        : `S3 (${s3Bucket})`}
                    </span>
                  </div>
                  <div className='flex items-center justify-between px-4 py-3'>
                    <span className='text-muted-foreground flex items-center gap-2'>
                      <ShieldCheck className='size-4' />
                      {t('setup.stepAdmin')}
                    </span>
                    <span className='font-medium'>
                      {adminUsername} ({adminEmail})
                    </span>
                  </div>
                </div>
                <p className='text-xs text-muted-foreground'>{t('setup.applyNote')}</p>
              </div>
            )}
          </CardContent>

          <CardFooter className='flex items-center justify-between border-t pt-4'>
            <Button
              type='button'
              variant='outline'
              onClick={() => setStep((s) => Math.max(0, s - 1) as StepIndex)}
              disabled={step === 0 || applying}
            >
              <ArrowLeft className='mr-2 size-4' />
              {t('setup.prevStep')}
            </Button>

            {step < 3 ? (
              <Button
                type='button'
                onClick={handleNext}
                data-testid='setup-next-step'
              >
                {t('setup.nextStep')}
                <ArrowRight className='ml-2 size-4' />
              </Button>
            ) : (
              <Button
                type='button'
                onClick={() => void handleApply()}
                disabled={applying}
                data-testid='setup-apply-submit'
              >
                {applying ? (
                  <Loader2 className='mr-2 size-4 animate-spin' />
                ) : (
                  <Rocket className='mr-2 size-4' />
                )}
                {applying ? t('setup.applying') : t('setup.applyButton')}
              </Button>
            )}
          </CardFooter>
        </Card>
      </div>
    </div>
  )
}
