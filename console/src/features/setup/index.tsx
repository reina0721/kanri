import { useQueryClient } from '@tanstack/react-query'
import { publicSiteConfigQuery } from '@/lib/site-config'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  BookOpenCheck,
  Check,
  CheckCircle2,
  Cpu,
  Database,
  HardDrive,
  KeyRound,
  Layers,
  Loader2,
  Radio,
  RefreshCw,
  Rocket,
  ServerOff,
  ShieldCheck,
  SlidersHorizontal,
  XCircle,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as adminAPI from '@/lib/admin-api'
import type {
  DriverMeta,
  StorageKind,
  StorageProbeResult,
  StoreSpec,
  TopologyDocument,
} from '@/lib/admin-api'
import { parseAdminError } from '@/lib/api-client'
import { isBrowserInsecureForSecureCookie } from '@/lib/session-transport'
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
import { InsecureHttpSessionAlert } from '@/components/insecure-http-session-alert'
import { LanguageSwitcher } from '@/components/language-switcher'
import { ThemeSwitch } from '@/components/theme-switch'
import { DriverFieldsForm } from '@/features/storage/driver-fields-form'
import { connectionSummary } from '@/features/storage/connection-string'
import {
  buildDefaultConfigForDriver,
  driverBadgeLabel,
  prepareConfigPayload,
} from '@/features/storage/store-utils'

type StepIndex = 0 | 1 | 2 | 3
type SetupTopologyMode = 'recommended' | 'custom'
type SetupSlotKey = 'config' | 'data' | 'audit' | 'cache' | 'blob' | 'pubsub'

interface SlotDraft {
  id: string
  kind: StorageKind
  driver: string
  label: string
  config: Record<string, unknown>
}

const FALLBACK_DRIVERS: DriverMeta[] = [
  {
    driver: 'sqlite',
    kind: 'datastore',
    displayName: 'SQLite (Embedded)',
    fields: [
      { key: 'path', type: 'string', required: true, placeholder: '.data/data.db' },
      { key: 'busyTimeoutMs', type: 'int', default: 5000, placeholder: '5000' },
    ],
  },
  {
    driver: 'postgres',
    kind: 'datastore',
    displayName: 'PostgreSQL',
    secretFields: ['password', 'tlsKeyBase64'],
    fields: [
      {
        key: 'dsn',
        type: 'string',
        required: true,
        placeholder: 'postgres://user@127.0.0.1:5432/kanri?sslmode=disable',
      },
      { key: 'password', type: 'secret', sensitive: true, placeholder: 'Optional password' },
      { key: 'schema', type: 'string', default: 'public', placeholder: 'public' },
      { key: 'maxConns', type: 'int', default: 25, placeholder: '25' },
    ],
  },
  {
    driver: 'mongodb',
    kind: 'datastore',
    displayName: 'MongoDB',
    secretFields: ['password', 'tlsKeyBase64'],
    fields: [
      {
        key: 'uri',
        type: 'string',
        required: true,
        placeholder: 'mongodb://127.0.0.1:27017/?replicaSet=kanri-rs',
      },
      { key: 'database', type: 'string', required: true, default: 'kanri', placeholder: 'kanri' },
      { key: 'username', type: 'string', placeholder: 'Optional username' },
      { key: 'password', type: 'secret', sensitive: true, placeholder: 'Optional password' },
    ],
  },
  {
    driver: 'memory',
    kind: 'cache',
    displayName: 'In-Process Memory',
    fields: [],
  },
  {
    driver: 'redis',
    kind: 'cache',
    displayName: 'Redis / Valkey',
    secretFields: ['password'],
    fields: [
      { key: 'addr', type: 'string', required: true, placeholder: '127.0.0.1:6379' },
      { key: 'password', type: 'secret', sensitive: true, placeholder: 'Optional password' },
      { key: 'db', type: 'int', default: 0, placeholder: '0' },
      { key: 'keyPrefix', type: 'string', placeholder: 'kanri:' },
    ],
  },
  {
    driver: 'local',
    kind: 'blob',
    displayName: 'Local Filesystem',
    fields: [
      { key: 'root', type: 'string', required: true, placeholder: '.data/blobs' },
    ],
  },
  {
    driver: 's3',
    kind: 'blob',
    displayName: 'S3 / R2 / MinIO',
    secretFields: ['secretAccessKey'],
    fields: [
      { key: 'endpoint', type: 'string', placeholder: 'http://127.0.0.1:9000' },
      { key: 'bucket', type: 'string', required: true, placeholder: 'kanri-blobs' },
      { key: 'region', type: 'string', default: 'auto', placeholder: 'auto' },
      { key: 'accessKeyId', type: 'string', required: true, placeholder: 'Access Key ID' },
      {
        key: 'secretAccessKey',
        type: 'secret',
        required: true,
        sensitive: true,
        placeholder: 'Secret Access Key',
      },
      { key: 'pathStyle', type: 'bool', default: true },
    ],
  },
  {
    driver: 'memory',
    kind: 'pubsub',
    displayName: 'In-Process Pub/Sub',
    fields: [],
  },
  {
    driver: 'redis',
    kind: 'pubsub',
    displayName: 'Redis Pub/Sub',
    secretFields: ['password'],
    fields: [
      { key: 'addr', type: 'string', required: true, placeholder: '127.0.0.1:6379' },
      { key: 'password', type: 'secret', sensitive: true, placeholder: 'Optional password' },
      { key: 'db', type: 'int', default: 0, placeholder: '0' },
      { key: 'channelPrefix', type: 'string', placeholder: 'kanri:' },
    ],
  },
  {
    driver: 'nats',
    kind: 'pubsub',
    displayName: 'NATS Core',
    fields: [
      { key: 'addr', type: 'string', required: true, placeholder: 'nats://127.0.0.1:4222' },
      { key: 'channelPrefix', type: 'string', placeholder: 'kanri.' },
    ],
  },
]

function buildFallbackTopology(defaults?: adminAPI.SetupDefaults): TopologyDocument {
  const dataDir = defaults?.dataDir || '.data'
  const localRoot = defaults?.localRoot || `${dataDir}/blobs`
  return {
    version: 2,
    stores: {
      'sqlite-config': {
        kind: 'datastore',
        driver: 'sqlite',
        label: 'Control Plane Config (SQLite)',
        config: { path: `${dataDir}/config.db`, busyTimeoutMs: 5000 },
      },
      'sqlite-data': {
        kind: 'datastore',
        driver: 'sqlite',
        label: 'Business Data (SQLite)',
        config: { path: `${dataDir}/data.db`, busyTimeoutMs: 5000 },
      },
      'sqlite-audit': {
        kind: 'datastore',
        driver: 'sqlite',
        label: 'Audit Facts (SQLite)',
        config: { path: `${dataDir}/audit.db`, busyTimeoutMs: 5000 },
      },
      'mem-cache': {
        kind: 'cache',
        driver: 'memory',
        label: 'In-Process Cache',
        config: {},
      },
      'local-blobs': {
        kind: 'blob',
        driver: 'local',
        label: 'Local Object Storage',
        config: { root: localRoot },
      },
      'mem-pubsub': {
        kind: 'pubsub',
        driver: 'memory',
        label: 'In-Process Event Bus',
        config: {},
      },
    },
    roles: {
      config: 'sqlite-config',
      data: 'sqlite-data',
      audit: 'sqlite-audit',
      jobs: 'sqlite-data',
      cache: 'mem-cache',
      blob: 'local-blobs',
      pubsub: 'mem-pubsub',
    },
    bindings: {},
  }
}

function initSlotsFromTopology(topo: TopologyDocument): Record<SetupSlotKey, SlotDraft> {
  const resolveSlot = (
    slot: SetupSlotKey,
    fallbackId: string,
    kind: StorageKind,
    fallbackDriver: string,
    fallbackLabel: string,
  ): SlotDraft => {
    const roleStoreId = topo.roles[slot] || fallbackId
    const spec = topo.stores[roleStoreId]
    return {
      id: roleStoreId,
      kind,
      driver: spec?.driver || fallbackDriver,
      label: spec?.label || fallbackLabel,
      config: { ...(spec?.config ?? {}) },
    }
  }

  return {
    config: resolveSlot('config', 'sqlite-config', 'datastore', 'sqlite', 'Control Plane Config'),
    data: resolveSlot('data', 'sqlite-data', 'datastore', 'sqlite', 'Business Data'),
    audit: resolveSlot('audit', 'sqlite-audit', 'datastore', 'sqlite', 'Audit Logs'),
    cache: resolveSlot('cache', 'mem-cache', 'cache', 'memory', 'Cache Engine'),
    blob: resolveSlot('blob', 'local-blobs', 'blob', 'local', 'Object Storage'),
    pubsub: resolveSlot('pubsub', 'mem-pubsub', 'pubsub', 'memory', 'Event Bus'),
  }
}

function slotSummaryLine(spec: StoreSpec, connectionFilled: string): string {
  const cfg = spec.config ?? {}
  for (const key of ['path', 'dsn', 'uri', 'addr', 'root', 'bucket', 'endpoint']) {
    const val = cfg[key]
    if (typeof val === 'string' && val.trim().length > 0) {
      if (key === 'dsn' || key === 'uri') return connectionSummary(val, cfg.database) ?? connectionFilled
      return val.trim()
    }
  }
  return spec.driver
}

function ProbeBadge({
  result,
  showHighRttWarning = false,
}: {
  result: StorageProbeResult | null | undefined
  showHighRttWarning?: boolean
}) {
  const { t } = useTranslation()
  if (!result) return null
  return (
    <div className='space-y-2'>
      <div
        className={cn(
          'flex items-start gap-2 rounded-lg border px-3 py-2 text-xs',
          result.ok
            ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
            : 'border-destructive/30 bg-destructive/10 text-destructive',
        )}
        data-testid='setup-probe-result'
      >
        {result.ok ? (
          <CheckCircle2 className='mt-0.5 size-4 shrink-0' />
        ) : (
          <XCircle className='mt-0.5 size-4 shrink-0' />
        )}
        <div className='space-y-0.5'>
          <p className='font-medium'>{result.message}</p>
          <p className='font-mono text-[11px] opacity-80'>
            {result.code} · {result.latencyMs}ms
            {result.engineVersion ? ` · ${result.engineVersion}` : ''}
          </p>
        </div>
      </div>
      {showHighRttWarning && result.ok && result.latencyMs > 30 && (
        <div
          className='flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200'
          data-testid='high-rtt-warning'
        >
          <AlertTriangle className='mt-0.5 size-4 shrink-0 text-amber-600 dark:text-amber-400' />
          <div className='space-y-0.5'>
            <p className='font-medium'>
              {t('storage.highRttWarningTitle', { latencyMs: result.latencyMs })}
            </p>
            <p className='text-[11px] opacity-90'>{t('storage.highRttWarningDesc')}</p>
          </div>
        </div>
      )}
    </div>
  )
}

export function SetupWizardPage() {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const bootstrapAuth = useAuthStore((s) => s.auth.bootstrap)

  const [loadingStatus, setLoadingStatus] = useState(true)
  const [unreachable, setUnreachable] = useState(false)
  const [status, setStatus] = useState<adminAPI.SetupStatus | null>(null)
  const [drivers, setDrivers] = useState<DriverMeta[]>(FALLBACK_DRIVERS)

  const [step, setStep] = useState<StepIndex>(0)
  const [topologyMode, setTopologyMode] = useState<SetupTopologyMode>('recommended')
  const [slots, setSlots] = useState<Record<SetupSlotKey, SlotDraft>>(() =>
    initSlotsFromTopology(buildFallbackTopology()),
  )
  const [probes, setProbes] = useState<Partial<Record<SetupSlotKey, StorageProbeResult>>>({})
  const [probingSlot, setProbingSlot] = useState<SetupSlotKey | 'all' | null>(null)
  const activeProbe = useRef<{ slot: SetupSlotKey | 'all' } | null>(null)

  // Step 2: Super Admin, Setup Token & Optional Site Branding
  const [adminEmail, setAdminEmail] = useState('')
  const [adminUsername, setAdminUsername] = useState('admin')
  const [adminNickname, setAdminNickname] = useState('')
  const [adminPassword, setAdminPassword] = useState('')
  const [adminPasswordConfirm, setAdminPasswordConfirm] = useState('')
  const [setupToken, setSetupToken] = useState('')
  const [siteName, setSiteName] = useState('')
  const [sitePublicUrl, setSitePublicUrl] = useState('')
  const [siteDefaultLocale, setSiteDefaultLocale] = useState(() => {
    const lang = i18n.language || 'zh-Hans'
    return ['zh-Hans', 'zh-Hant', 'en', 'ja', 'ko'].includes(lang) ? lang : 'zh-Hans'
  })

  // Step 3: Applying
  const [applying, setApplying] = useState(false)
  const [customWait, setCustomWait] = useState(false)
  const [waitInput, setWaitInput] = useState('')
  const [applyError, setApplyError] = useState('')
  const [statusUncertain, setStatusUncertain] = useState(false)
  const [reloadNonce, setReloadNonce] = useState(0)

  useEffect(() => {
    let cancelled = false

    const load = async () => {
      try {
        const cachedSetup = reloadNonce === 0 ? useAuthStore.getState().setupStatus : null
        const [st, fetchedDrivers] = await Promise.all([
          cachedSetup && !cachedSetup.configured
            ? Promise.resolve(cachedSetup)
            : adminAPI.getSetupStatus(),
          adminAPI.listSetupStorageDrivers().catch(() => [] as DriverMeta[]),
        ])
        if (cancelled) return
        if (st.configured) {
          await bootstrapAuth()
          if (cancelled) return
          const currentProfile = useAuthStore.getState().profile
          void navigate({ to: currentProfile ? '/' : '/sign-in', replace: true })
          return
        }
        const effectiveTopo = st.defaultTopology ?? buildFallbackTopology(st.defaults)
        setStatus(st)
        setUnreachable(false)
        if (fetchedDrivers.length > 0) {
          setDrivers(fetchedDrivers)
        }
        setSlots(initSlotsFromTopology(effectiveTopo))
      } catch {
        if (!cancelled) setUnreachable(true)
      } finally {
        if (!cancelled) setLoadingStatus(false)
      }
    }

    void load()
    return () => {
      cancelled = true
    }
  }, [bootstrapAuth, navigate, reloadNonce])

  const defaultTopology = useMemo(
    () => status?.defaultTopology ?? buildFallbackTopology(status?.defaults),
    [status],
  )

  const findDriverMeta = (kind: StorageKind, driver: string): DriverMeta | undefined =>
    drivers.find((d) => d.kind === kind && d.driver === driver)

  const buildSlotSpec = (slotKey: SetupSlotKey): StoreSpec => {
    const slot = slots[slotKey]
    const meta = findDriverMeta(slot.kind, slot.driver)
    return {
      kind: slot.kind,
      driver: slot.driver,
      label: slot.label,
      config: prepareConfigPayload(meta, slot.config),
    }
  }

  const buildTopologyDocument = (): TopologyDocument => {
    if (topologyMode === 'recommended') {
      return defaultTopology
    }
    const configId = `config-${slots.config.driver}`
    const dataId = `data-${slots.data.driver}`
    const auditId = `audit-${slots.audit.driver}`
    const cacheId = `cache-${slots.cache.driver}`
    const blobId = `blob-${slots.blob.driver}`
    const pubsubId = `pubsub-${slots.pubsub.driver}`

    return {
      version: 2,
      stores: {
        [configId]: buildSlotSpec('config'),
        [dataId]: buildSlotSpec('data'),
        [auditId]: buildSlotSpec('audit'),
        [cacheId]: buildSlotSpec('cache'),
        [blobId]: buildSlotSpec('blob'),
        [pubsubId]: buildSlotSpec('pubsub'),
      },
      roles: {
        config: configId,
        data: dataId,
        audit: auditId,
        jobs: dataId,
        cache: cacheId,
        blob: blobId,
        pubsub: pubsubId,
      },
      bindings: {},
    }
  }

  const updateSlotDriver = (slotKey: SetupSlotKey, nextDriver: string) => {
    if (activeProbe.current?.slot === slotKey) activeProbe.current = null
    const current = slots[slotKey]
    const meta = findDriverMeta(current.kind, nextDriver)
    const defaults = buildDefaultConfigForDriver(meta)
    // Preserve sensible SQLite filenames per role when switching back to sqlite
    if (current.kind === 'datastore' && nextDriver === 'sqlite') {
      const dir = status?.defaults?.dataDir || '.data'
      defaults.path = `${dir}/${slotKey}.db`
    }
    if (current.kind === 'blob' && nextDriver === 'local') {
      defaults.root = status?.defaults?.localRoot || '.data/blobs'
    }
    setSlots((prev) => ({
      ...prev,
      [slotKey]: {
        ...prev[slotKey],
        driver: nextDriver,
        config: defaults,
      },
    }))
    setProbes((prev) => ({ ...prev, [slotKey]: undefined }))
  }

  const updateSlotConfig = (slotKey: SetupSlotKey, nextConfig: Record<string, unknown>) => {
    if (activeProbe.current?.slot === slotKey) activeProbe.current = null
    setSlots((prev) => ({
      ...prev,
      [slotKey]: {
        ...prev[slotKey],
        config: nextConfig,
      },
    }))
    setProbes((prev) => ({ ...prev, [slotKey]: undefined }))
  }

  const handleProbeSlot = async (slotKey: SetupSlotKey) => {
    const request = { slot: slotKey }
    activeProbe.current = request
    setProbingSlot(slotKey)
    try {
      const spec =
        topologyMode === 'recommended'
          ? defaultTopology.stores[defaultTopology.roles[slotKey] || '']
          : buildSlotSpec(slotKey)
      if (!spec) return
      const res = await adminAPI.probeSetupStorageStore({
        setupToken: setupToken.trim() || undefined,
        spec,
      })
      if (activeProbe.current !== request) return
      setProbes((prev) => ({ ...prev, [slotKey]: res }))
      if (res.ok) toast.success(res.message)
      else toast.error(res.message)
    } catch (err) {
      if (activeProbe.current === request) toast.error(parseAdminError(err).message)
    } finally {
      setProbingSlot(null)
    }
  }

  const handleProbeRecommendedAll = async () => {
    const request = { slot: 'all' } as const
    activeProbe.current = request
    setProbingSlot('all')
    try {
      const keys: SetupSlotKey[] = ['config', 'data', 'audit', 'blob']
      const nextProbes: Partial<Record<SetupSlotKey, StorageProbeResult>> = {}
      let allOk = true
      for (const k of keys) {
        const storeId = defaultTopology.roles[k]
        const spec = storeId ? defaultTopology.stores[storeId] : undefined
        if (!spec) continue
        const res = await adminAPI.probeSetupStorageStore({
          setupToken: setupToken.trim() || undefined,
          spec,
        })
        nextProbes[k] = res
        if (activeProbe.current !== request) return
        if (!res.ok) allOk = false
      }
      setProbes((prev) => ({ ...prev, ...nextProbes }))
      if (allOk) toast.success(t('setup.topology.verifyAllSuccess'))
      else toast.error(t('setup.topology.verifySomeFailed'))
    } catch (err) {
      if (activeProbe.current === request) toast.error(parseAdminError(err).message)
    } finally {
      setProbingSlot(null)
    }
  }

  const isSlotValid = (slotKey: SetupSlotKey): boolean => {
    const slot = slots[slotKey]
    const meta = findDriverMeta(slot.kind, slot.driver)
    for (const field of meta?.fields ?? []) {
      if (!field.required) continue
      const val = slot.config[field.key]
      if (val === undefined || val === null || String(val).trim().length === 0) {
        return false
      }
    }
    return true
  }

  const changeTopologyMode = (next: SetupTopologyMode) => {
    if (next === topologyMode) return
    activeProbe.current = null
    setProbes({})
    setTopologyMode(next)
  }

  const canProceedFromStep = (): boolean => {
    if (step === 0) {
      if (topologyMode === 'recommended') return true
      return isSlotValid('config') && isSlotValid('data') && isSlotValid('audit')
    }
    if (step === 1) {
      if (topologyMode === 'recommended') return true
      return isSlotValid('cache') && isSlotValid('blob') && isSlotValid('pubsub')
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

  const checkActivation = async (showResult = false) => {
    const latest = await adminAPI.getSetupStatus().catch(() => null)
    if (latest?.configured) {
      await bootstrapAuth()
      void navigate({ to: useAuthStore.getState().profile ? '/' : '/sign-in', replace: true })
      return true
    }
    if (showResult) setApplyError(t(latest ? 'setup.wait.pending' : 'setup.wait.unknown'))
    return false
  }

  const waitPolicy = status?.timeoutPolicy
  const override = waitPolicy && customWait ? Number(waitInput) : undefined
  const validWait = override === undefined || (
    Number.isSafeInteger(override) && override >= 1 && override <= (waitPolicy?.maxTimeoutSeconds ?? 0)
  )

  const handleApply = async () => {
    if (!validWait || applying) return
    setApplying(true)
    setApplyError('')
    setStatusUncertain(false)
    try {
      const topology = buildTopologyDocument()
      const res = await adminAPI.applySetup(
        {
          topology,
          timeoutSeconds: override,
          admin: {
            email: adminEmail.trim(),
            username: adminUsername.trim(),
            nickname: adminNickname.trim() || undefined,
            password: adminPassword,
          },
        },
        setupToken,
      )
      await bootstrapAuth()
      if (res.alreadyBootstrapped) {
        toast.info(t('setup.appliedExistingDb'))
        void navigate({ to: '/sign-in', replace: true })
      } else if (!useAuthStore.getState().profile) {
        toast.warning(
          t(
            isBrowserInsecureForSecureCookie()
              ? 'setup.sessionCookieRejectedInsecureHttp'
              : 'setup.sessionCookieRejected',
          ),
        )
        void navigate({ to: '/sign-in', replace: true })
      } else {
        if (siteName.trim() || sitePublicUrl.trim() || siteDefaultLocale) {
          try {
            const current = await adminAPI.getRuntimeConfigNamespace('site.branding')
            await adminAPI.putRuntimeConfigNamespace(
              'site.branding',
              {
                ...(current.values ?? {}),
                ...(siteName.trim() ? { siteName: siteName.trim() } : {}),
                ...(sitePublicUrl.trim() ? { publicBaseUrl: sitePublicUrl.trim() } : {}),
                ...(siteDefaultLocale ? { defaultLocale: siteDefaultLocale } : {}),
              },
              t('auth.bootstrapBrandingChangeNote'),
            )
            await queryClient.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
          } catch {
            toast.warning(t('setup.brandingWriteFailed'))
          }
        }
        toast.success(t('setup.appliedSuccess'))
        void navigate({ to: '/', replace: true })
      }
    } catch (err) {
      const failure = parseAdminError(err)
      const ambiguous = !failure.status || ['http.502', 'http.503', 'http.504'].includes(failure.code)
      const recheck = ambiguous || failure.code === 'setup.already_configured'
      if (recheck && await checkActivation()) return
      setStatusUncertain(recheck)
      let message = ambiguous ? t('setup.wait.unknown') : failure.message
      if (failure.code === 'setup.timeout' && typeof failure.params?.timeoutSeconds === 'number') {
        const key = String(failure.params.stage ?? '')
        const stage = t(`setup.wait.stage.${key}`, { defaultValue: t('setup.wait.stage.unknown') })
        message = t('setup.wait.timeout', { stage, seconds: failure.params.timeoutSeconds })
        if (typeof failure.params.target === 'string') message += ` (${failure.params.target})`
      }
      setApplyError(failure.requestId ? `${message} (${failure.requestId})` : message)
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

  const renderCustomSlotCard = (
    slotKey: SetupSlotKey,
    title: string,
    description: string,
    icon: React.ReactNode,
  ) => {
    const slot = slots[slotKey]
    const compatibleDrivers = drivers.filter((d) => d.kind === slot.kind)
    const activeDriver = findDriverMeta(slot.kind, slot.driver) ?? compatibleDrivers[0]
    const probing = probingSlot === slotKey

    return (
      <div
        key={slotKey}
        className='space-y-3 rounded-xl border p-4'
        data-testid={`setup-slot-${slotKey}`}
      >
        <div className='flex flex-wrap items-start justify-between gap-2'>
          <div className='space-y-0.5'>
            <div className='flex items-center gap-2 text-sm font-semibold'>
              {icon}
              <span>{title}</span>
            </div>
            <p className='text-xs text-muted-foreground'>{description}</p>
          </div>
          <select
            aria-label={title}
            value={activeDriver?.driver ?? slot.driver}
            onChange={(e) => updateSlotDriver(slotKey, e.target.value)}
            className='h-8 rounded-md border border-input bg-background px-2.5 text-xs'
            data-testid={`setup-driver-${slotKey}`}
          >
            {compatibleDrivers.map((d) => (
              <option key={d.driver} value={d.driver}>
                {d.displayName}
              </option>
            ))}
          </select>
        </div>

        <DriverFieldsForm
          driver={activeDriver}
          values={slot.config}
          onChange={(next) => updateSlotConfig(slotKey, next)}
          idPrefix={`setup-${slotKey}`}
        />

        <div className='space-y-2 pt-1'>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => void handleProbeSlot(slotKey)}
            disabled={probingSlot !== null || !isSlotValid(slotKey)}
            data-testid={`setup-probe-${slotKey}`}
          >
            {probing ? (
              <Loader2 className='mr-1.5 size-3.5 animate-spin' />
            ) : (
              <Activity className='mr-1.5 size-3.5' />
            )}
            {t('setup.testConnectionBtn')}
          </Button>
          <ProbeBadge
            result={probes[slotKey]}
            showHighRttWarning={
              slot.kind === 'datastore' && (activeDriver?.driver ?? slot.driver) !== 'sqlite'
            }
          />
        </div>
      </div>
    )
  }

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
            <code className='block rounded-md border bg-muted/50 px-3 py-2 font-mono text-xs'>
              cd backend &amp;&amp; make run
            </code>
            <Button
              className='w-full'
              onClick={() => {
                setLoadingStatus(true)
                setUnreachable(false)
                setReloadNonce((n) => n + 1)
              }}
            >
              <RefreshCw className='mr-2 size-4' />
              {t('setup.retryButton')}
            </Button>
          </CardContent>
        </Card>
      </div>
    )
  }

  const reviewTopology = buildTopologyDocument()
  const automaticWait = waitPolicy && Math.min(
    waitPolicy.maxTimeoutSeconds,
    waitPolicy.startupSeconds + waitPolicy.finalizeSeconds +
      Object.keys(reviewTopology.stores).length * waitPolicy.probePerStoreSeconds,
  )

  return (
    <div className='relative flex min-h-screen flex-col items-center justify-center bg-background px-4 py-10'>
      <div className='absolute top-4 right-4 flex items-center gap-2'>
        <LanguageSwitcher />
        <ThemeSwitch />
      </div>

      <div className='w-full max-w-3xl space-y-6'>
        <div className='space-y-2 text-center'>
          <div className='mx-auto flex h-12 w-12 items-center justify-center rounded-xl bg-primary/10 text-primary'>
            <BookOpenCheck className='size-6' />
          </div>
          <h1 className='text-2xl font-bold tracking-tight'>{t('setup.wizardTitle')}</h1>
          <p className='text-sm text-muted-foreground'>{t('setup.wizardSubtitle')}</p>
        </div>

        <InsecureHttpSessionAlert sessionCookieSecure={status?.sessionCookieSecure} />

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
                      : 'border-border bg-card text-muted-foreground',
                )}
              >
                <span className='flex size-5 shrink-0 items-center justify-center rounded-full border bg-background'>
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
            {/* Step 0: Topology Mode & Datastores */}
            {step === 0 && (
              <>
                <div className='grid gap-3 sm:grid-cols-2'>
                  <button
                    type='button'
                    onClick={() => changeTopologyMode('recommended')}
                    className={cn(
                      'flex flex-col items-start gap-1.5 rounded-xl border p-4 text-left transition-all',
                      topologyMode === 'recommended'
                        ? 'border-primary bg-primary/5 ring-1 ring-primary'
                        : 'border-border hover:bg-muted/40',
                    )}
                    data-testid='setup-mode-recommended'
                  >
                    <div className='flex w-full items-center justify-between gap-2'>
                      <span className='flex items-center gap-1.5 text-sm font-semibold'>
                        <Layers className='size-4 text-primary' />
                        {t('setup.topology.recommendedTitle')}
                      </span>
                      <Badge variant='secondary'>{t('setup.recommended')}</Badge>
                    </div>
                    <p className='text-xs leading-relaxed text-muted-foreground'>
                      {t('setup.topology.recommendedDesc')}
                    </p>
                  </button>

                  <button
                    type='button'
                    onClick={() => changeTopologyMode('custom')}
                    className={cn(
                      'flex flex-col items-start gap-1.5 rounded-xl border p-4 text-left transition-all',
                      topologyMode === 'custom'
                        ? 'border-primary bg-primary/5 ring-1 ring-primary'
                        : 'border-border hover:bg-muted/40',
                    )}
                    data-testid='setup-mode-custom'
                  >
                    <div className='flex w-full items-center justify-between gap-2'>
                      <span className='flex items-center gap-1.5 text-sm font-semibold'>
                        <SlidersHorizontal className='size-4 text-primary' />
                        {t('setup.topology.customTitle')}
                      </span>
                      <Badge variant='outline'>{t('setup.productionCluster')}</Badge>
                    </div>
                    <p className='text-xs leading-relaxed text-muted-foreground'>
                      {t('setup.topology.customDesc')}
                    </p>
                  </button>
                </div>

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

                {topologyMode === 'recommended' ? (
                  <div className='space-y-3 rounded-xl border bg-muted/25 p-4'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <p className='text-xs font-semibold'>
                        {t('setup.topology.isolatedPreviewTitle')}
                      </p>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        onClick={() => void handleProbeRecommendedAll()}
                        disabled={probingSlot !== null}
                        data-testid='setup-verify-recommended-btn'
                      >
                        {probingSlot === 'all' ? (
                          <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                        ) : (
                          <Activity className='mr-1.5 size-3.5' />
                        )}
                        {t('setup.checkPathBtn')}
                      </Button>
                    </div>

                    <div className='grid gap-2.5 sm:grid-cols-3'>
                      {(['config', 'data', 'audit'] as const).map((roleKey) => {
                        const storeId = defaultTopology.roles[roleKey]
                        const spec = storeId ? defaultTopology.stores[storeId] : undefined
                        const pr = probes[roleKey]
                        return (
                          <div
                            key={roleKey}
                            className='space-y-1.5 rounded-lg border bg-card p-3 text-xs'
                          >
                            <div className='flex items-center justify-between gap-1'>
                              <span className='font-semibold'>
                                {t(`setup.topology.slot.${roleKey}`)}
                              </span>
                              <Badge variant='secondary' className='text-[10px]'>
                                {spec ? driverBadgeLabel(spec.driver, drivers) : 'SQLite'}
                              </Badge>
                            </div>
                            <p className='truncate font-mono text-[11px] text-muted-foreground'>
                              {spec ? slotSummaryLine(spec, t('storage.connection.filled')) : `${roleKey}.db`}
                            </p>
                            {pr && (
                              <div
                                className={cn(
                                  'flex items-center gap-1 text-[10px]',
                                  pr.ok
                                    ? 'text-emerald-600 dark:text-emerald-400'
                                    : 'text-destructive',
                                )}
                              >
                                {pr.ok ? (
                                  <CheckCircle2 className='size-3' />
                                ) : (
                                  <XCircle className='size-3' />
                                )}
                                <span className='truncate'>
                                  {pr.latencyMs}ms · {pr.code}
                                </span>
                              </div>
                            )}
                          </div>
                        )
                      })}
                    </div>
                  </div>
                ) : (
                  <div className='space-y-4'>
                    {renderCustomSlotCard(
                      'config',
                      t('setup.topology.slot.config'),
                      t('setup.topology.slotDesc.config'),
                      <Database className='size-4 text-primary' />,
                    )}
                    {renderCustomSlotCard(
                      'data',
                      t('setup.topology.slot.data'),
                      t('setup.topology.slotDesc.data'),
                      <Database className='size-4 text-primary' />,
                    )}
                    {renderCustomSlotCard(
                      'audit',
                      t('setup.topology.slot.audit'),
                      t('setup.topology.slotDesc.audit'),
                      <Database className='size-4 text-primary' />,
                    )}
                  </div>
                )}
              </>
            )}

            {/* Step 1: Cache, Object Storage & Pub/Sub */}
            {step === 1 &&
              (topologyMode === 'recommended' ? (
                <div className='space-y-4'>
                  <div className='grid gap-3 sm:grid-cols-3'>
                    {(['cache', 'blob', 'pubsub'] as const).map((slotKey) => {
                      const storeId = defaultTopology.roles[slotKey]
                      const spec = storeId ? defaultTopology.stores[storeId] : undefined
                      return (
                        <div
                          key={slotKey}
                          className='space-y-1.5 rounded-xl border bg-muted/25 p-3.5 text-xs'
                        >
                          <div className='flex items-center justify-between gap-1'>
                            <span className='font-semibold'>
                              {t(`setup.topology.slot.${slotKey}`)}
                            </span>
                            <Badge variant='secondary' className='text-[10px]'>
                              {spec ? driverBadgeLabel(spec.driver, drivers) : slotKey}
                            </Badge>
                          </div>
                          <p className='truncate font-mono text-[11px] text-muted-foreground'>
                            {spec ? slotSummaryLine(spec, t('storage.connection.filled')) : '—'}
                          </p>
                        </div>
                      )
                    })}
                  </div>

                  <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border bg-card px-3.5 py-2.5 text-xs'>
                    <span className='text-muted-foreground'>
                      {t('setup.topology.recommendedRuntimeHint')}
                    </span>
                    <div className='flex items-center gap-2'>
                      <Button
                        type='button'
                        size='sm'
                        variant='outline'
                        onClick={() => void handleProbeSlot('blob')}
                        disabled={probingSlot !== null}
                        data-testid='setup-test-storage'
                      >
                        {probingSlot === 'blob' && (
                          <Loader2 className='mr-1.5 size-3.5 animate-spin' />
                        )}
                        {t('setup.testStorageBtn')}
                      </Button>
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        onClick={() => changeTopologyMode('custom')}
                      >
                        {t('setup.topology.switchToCustomBtn')}
                      </Button>
                    </div>
                  </div>
                  <ProbeBadge result={probes.blob} />
                </div>
              ) : (
                <div className='space-y-4'>
                  {renderCustomSlotCard(
                    'cache',
                    t('setup.topology.slot.cache'),
                    t('setup.topology.slotDesc.cache'),
                    <Cpu className='size-4 text-primary' />,
                  )}
                  {renderCustomSlotCard(
                    'blob',
                    t('setup.topology.slot.blob'),
                    t('setup.topology.slotDesc.blob'),
                    <HardDrive className='size-4 text-primary' />,
                  )}
                  {renderCustomSlotCard(
                    'pubsub',
                    t('setup.topology.slot.pubsub'),
                    t('setup.topology.slotDesc.pubsub'),
                    <Radio className='size-4 text-primary' />,
                  )}
                </div>
              ))}

            {/* Step 2: Initial Super Admin & Loopback/Remote Token */}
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

                <div className='space-y-3 rounded-xl border bg-muted/20 p-4'>
                  <div className='space-y-0.5'>
                    <p className='text-xs font-semibold'>{t('setup.brandingSectionTitle')}</p>
                    <p className='text-xs text-muted-foreground'>{t('setup.brandingSectionDesc')}</p>
                  </div>
                  <div className='grid gap-3 sm:grid-cols-3'>
                    <div className='space-y-1'>
                      <Label htmlFor='setup-site-name' className='text-xs'>
                        {t('auth.brandingSiteName')}
                      </Label>
                      <Input
                        id='setup-site-name'
                        value={siteName}
                        onChange={(e) => setSiteName(e.target.value)}
                        placeholder='Kanri'
                        data-testid='setup-site-name'
                      />
                    </div>
                    <div className='space-y-1'>
                      <Label htmlFor='setup-site-url' className='text-xs'>
                        {t('auth.brandingPublicUrl')}
                      </Label>
                      <Input
                        id='setup-site-url'
                        type='url'
                        value={sitePublicUrl}
                        onChange={(e) => setSitePublicUrl(e.target.value)}
                        aria-describedby='setup-site-url-hint'
                        data-testid='setup-site-url'
                      />
                      <p id='setup-site-url-hint' className='text-xs text-muted-foreground'>{t('auth.brandingPublicUrlHelp')}</p>
                    </div>
                    <div className='space-y-1'>
                      <Label htmlFor='setup-site-locale' className='text-xs'>
                        {t('auth.brandingDefaultLocale')}
                      </Label>
                      <select
                        id='setup-site-locale'
                        value={siteDefaultLocale}
                        onChange={(e) => setSiteDefaultLocale(e.target.value)}
                        className='flex h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs'
                        data-testid='setup-site-locale'
                      >
                        <option value='zh-Hans'>简体中文 (zh-Hans)</option>
                        <option value='zh-Hant'>繁體中文 (zh-Hant)</option>
                        <option value='en'>English (en)</option>
                        <option value='ja'>日本語 (ja)</option>
                        <option value='ko'>한국어 (ko)</option>
                      </select>
                    </div>
                  </div>
                </div>
              </div>
            )}

            {/* Step 3: Review & Apply */}
            {step === 3 && (
              <div className='space-y-4'>
                <div className='flex items-center justify-between rounded-lg border bg-muted/35 px-4 py-2.5 text-xs'>
                  <span className='text-muted-foreground'>
                    {t('setup.topology.selectedModeLabel')}
                  </span>
                  <Badge variant='secondary'>
                    {topologyMode === 'recommended'
                      ? t('setup.topology.recommendedTitle')
                      : t('setup.topology.customTitle')}
                  </Badge>
                </div>

                <div className='divide-y rounded-xl border text-sm'>
                  {(['config', 'data', 'audit', 'cache', 'blob', 'pubsub'] as const).map(
                    (roleKey) => {
                      const storeId = reviewTopology.roles[roleKey]
                      const spec = storeId ? reviewTopology.stores[storeId] : undefined
                      return (
                        <div
                          key={roleKey}
                          className='flex flex-wrap items-center justify-between gap-2 px-4 py-2.5'
                        >
                          <span className='text-xs text-muted-foreground'>
                            {t(`setup.topology.slot.${roleKey}`)}
                          </span>
                          <div className='flex items-center gap-2 text-right'>
                            <Badge variant='outline' className='text-[10px]'>
                              {spec ? driverBadgeLabel(spec.driver, drivers) : '—'}
                            </Badge>
                            <span className='max-w-[260px] truncate font-mono text-xs font-medium'>
                              {spec ? slotSummaryLine(spec, t('storage.connection.filled')) : '—'}
                            </span>
                          </div>
                        </div>
                      )
                    },
                  )}

                  <div className='flex items-center justify-between px-4 py-3'>
                    <span className='flex items-center gap-2 text-xs text-muted-foreground'>
                      <ShieldCheck className='size-4' />
                      {t('setup.stepAdmin')}
                    </span>
                    <span className='text-xs font-medium'>
                      {adminUsername} ({adminEmail})
                    </span>
                  </div>
                </div>
                {waitPolicy && (
                  <div className='space-y-2 rounded-lg border px-4 py-3 text-sm'>
                    <Label htmlFor='setup-wait-mode'>{t('setup.wait.label')}</Label>
                    <select
                      id='setup-wait-mode'
                      value={customWait ? 'custom' : 'auto'}
                      disabled={applying}
                      onChange={(event) => {
                        setCustomWait(event.target.value === 'custom')
                        if (!waitInput) setWaitInput(String(Math.min(Math.ceil(automaticWait ?? 1), Math.floor(waitPolicy.maxTimeoutSeconds))))
                      }}
                      className='flex h-9 w-full rounded-md border border-input bg-background px-2 text-sm'
                    >
                      <option value='auto'>{t('setup.wait.auto', {
                        seconds: automaticWait?.toLocaleString(i18n.language, { maximumFractionDigits: 9 }),
                      })}</option>
                      <option value='custom'>{t('setup.wait.custom')}</option>
                    </select>
                    {customWait && (
                      <>
                        <Label htmlFor='setup-wait-seconds'>{t('setup.wait.range', { max: Math.floor(waitPolicy.maxTimeoutSeconds) })}</Label>
                        <Input id='setup-wait-seconds' type='number' min={1} step={1}
                          max={Math.floor(waitPolicy.maxTimeoutSeconds)} value={waitInput} disabled={applying}
                          aria-invalid={!validWait} onChange={(event) => setWaitInput(event.target.value)} />
                      </>
                    )}
                  </div>
                )}
                {applyError && (
                  <div role='alert' className='space-y-2 rounded-lg border px-4 py-3 text-sm'>
                    <p>{applyError}</p>
                    {statusUncertain && (
                      <Button type='button' variant='outline' onClick={() => void checkActivation(true)}>{t('setup.wait.check')}</Button>
                    )}
                  </div>
                )}
                <p className='text-xs text-muted-foreground'>{t('setup.topology.applyNote')}</p>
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
              <Button type='button' onClick={handleNext} data-testid='setup-next-step'>
                {t('setup.nextStep')}
                <ArrowRight className='ml-2 size-4' />
              </Button>
            ) : (
              <Button
                type='button'
                onClick={() => void handleApply()}
                disabled={applying || !validWait}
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
