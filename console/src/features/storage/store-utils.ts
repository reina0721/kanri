import type {
  ConsistencyMode,
  DomainBinding,
  DriverFieldSpec,
  DriverMeta,
  RedactedStoreSpec,
  ResolvedDomainView,
  RoleBindings,
  StorageKind,
  StorageRole,
  TopologySnapshot,
} from '@/lib/admin-api'
import { connectionSummary } from './connection-string'

export const STORAGE_KINDS: StorageKind[] = ['datastore', 'cache', 'blob', 'pubsub']

export const STORAGE_ROLES: StorageRole[] = [
  'config',
  'data',
  'audit',
  'jobs',
  'cache',
  'blob',
  'pubsub',
]

export const ROLE_EXPECTED_KIND: Record<StorageRole, StorageKind> = {
  config: 'datastore',
  data: 'datastore',
  audit: 'datastore',
  jobs: 'datastore',
  cache: 'cache',
  blob: 'blob',
  pubsub: 'pubsub',
}

export const CONTROL_PLANE_RESTART_ROLES: ReadonlySet<StorageRole> = new Set([
  'config',
  'pubsub',
])

const STORE_ID_PATTERN = /^[a-z0-9][a-z0-9_-]{0,47}$/

export function isValidStoreId(id: string): boolean {
  return STORE_ID_PATTERN.test(id.trim())
}

export function getRoleStoreId(roles: RoleBindings, role: StorageRole): string {
  switch (role) {
    case 'config':
      return (roles.config ?? '').trim()
    case 'data':
      return (roles.data ?? '').trim()
    case 'audit':
      return (roles.audit ?? '').trim()
    case 'jobs': {
      const explicit = (roles.jobs ?? '').trim()
      return explicit || (roles.data ?? '').trim()
    }
    case 'cache':
      return (roles.cache ?? '').trim()
    case 'blob':
      return (roles.blob ?? '').trim()
    case 'pubsub':
      return (roles.pubsub ?? '').trim()
  }
}

export function getExplicitRoleStoreId(roles: RoleBindings, role: StorageRole): string {
  switch (role) {
    case 'config':
      return (roles.config ?? '').trim()
    case 'data':
      return (roles.data ?? '').trim()
    case 'audit':
      return (roles.audit ?? '').trim()
    case 'jobs':
      return (roles.jobs ?? '').trim()
    case 'cache':
      return (roles.cache ?? '').trim()
    case 'blob':
      return (roles.blob ?? '').trim()
    case 'pubsub':
      return (roles.pubsub ?? '').trim()
  }
}

export function setRoleStoreId(
  roles: RoleBindings,
  role: StorageRole,
  storeId: string,
): RoleBindings {
  const value = storeId.trim()
  switch (role) {
    case 'config':
      return { ...roles, config: value }
    case 'data':
      return { ...roles, data: value }
    case 'audit':
      return { ...roles, audit: value }
    case 'jobs':
      return { ...roles, jobs: value || undefined }
    case 'cache':
      return { ...roles, cache: value }
    case 'blob':
      return { ...roles, blob: value }
    case 'pubsub':
      return { ...roles, pubsub: value }
  }
}

export function getDomainBindingKind(binding: DomainBinding | undefined, kind: StorageKind): string {
  if (!binding) return ''
  switch (kind) {
    case 'datastore':
      return (binding.datastore ?? '').trim()
    case 'cache':
      return (binding.cache ?? '').trim()
    case 'blob':
      return (binding.blob ?? '').trim()
    case 'pubsub':
      return (binding.pubsub ?? '').trim()
  }
}

export function setDomainBindingKind(
  bindings: Record<string, DomainBinding>,
  ownerId: string,
  kind: StorageKind,
  storeId: string,
): Record<string, DomainBinding> {
  const next = { ...bindings }
  const existing: DomainBinding = { ...(next[ownerId] ?? {}) }
  const trimmed = storeId.trim()
  if (trimmed) {
    existing[kind] = trimmed
  } else {
    delete existing[kind]
  }
  const hasAny = Boolean(existing.datastore || existing.cache || existing.blob || existing.pubsub)
  if (hasAny) {
    next[ownerId] = existing
  } else {
    delete next[ownerId]
  }
  return next
}

export function extractInitialBindings(snapshot: TopologySnapshot): Record<string, DomainBinding> {
  const out: Record<string, DomainBinding> = {}
  for (const domain of snapshot.domains) {
    const binding: DomainBinding = {}
    let hasAny = false
    for (const kind of STORAGE_KINDS) {
      if (domain.overridden?.[kind]) {
        const effectiveId = domain.effective?.[kind]?.trim()
        if (effectiveId) {
          binding[kind] = effectiveId
          hasAny = true
        }
      }
    }
    if (hasAny) {
      out[domain.ownerId] = binding
    }
  }
  return out
}

export function cleanDomainBindings(
  bindings: Record<string, DomainBinding>,
): Record<string, DomainBinding> {
  const out: Record<string, DomainBinding> = {}
  for (const [ownerId, binding] of Object.entries(bindings)) {
    const cleaned: DomainBinding = {}
    if (binding.datastore?.trim()) cleaned.datastore = binding.datastore.trim()
    if (binding.cache?.trim()) cleaned.cache = binding.cache.trim()
    if (binding.blob?.trim()) cleaned.blob = binding.blob.trim()
    if (binding.pubsub?.trim()) cleaned.pubsub = binding.pubsub.trim()
    if (cleaned.datastore || cleaned.cache || cleaned.blob || cleaned.pubsub) {
      out[ownerId] = cleaned
    }
  }
  return out
}

export function defaultRoleForKind(defaultRole: StorageRole, kind: StorageKind): StorageRole {
  switch (kind) {
    case 'cache':
      return 'cache'
    case 'blob':
      return 'blob'
    case 'pubsub':
      return 'pubsub'
    case 'datastore':
      return defaultRole || 'data'
  }
}

export function resolveEffectiveStore(
  roles: RoleBindings,
  bindings: Record<string, DomainBinding>,
  ownerId: string,
  defaultRole: StorageRole,
  kind: StorageKind,
): { storeId: string; overridden: boolean; inheritedRole: StorageRole } {
  const overrideId = getDomainBindingKind(bindings[ownerId], kind)
  const inheritedRole = defaultRoleForKind(defaultRole, kind)
  if (overrideId) {
    return { storeId: overrideId, overridden: true, inheritedRole }
  }
  return {
    storeId: getRoleStoreId(roles, inheritedRole),
    overridden: false,
    inheritedRole,
  }
}

export function computeDomainConsistency(
  domains: ResolvedDomainView[],
  roles: RoleBindings,
  bindings: Record<string, DomainBinding>,
  domain: ResolvedDomainView,
): { mode: ConsistencyMode; splitPartners: string[] } {
  const partners = domain.txPartners ?? []
  if (partners.length === 0 || !domain.needs.includes('datastore')) {
    return { mode: 'standalone', splitPartners: [] }
  }
  const byOwner = new Map(domains.map((d) => [d.ownerId, d]))
  const selfStore = resolveEffectiveStore(
    roles,
    bindings,
    domain.ownerId,
    domain.defaultRole,
    'datastore',
  ).storeId
  const splitPartners: string[] = []
  for (const partnerId of partners) {
    const partner = byOwner.get(partnerId)
    if (!partner) continue
    const partnerStore = resolveEffectiveStore(
      roles,
      bindings,
      partner.ownerId,
      partner.defaultRole,
      'datastore',
    ).storeId
    if (partnerStore && selfStore && partnerStore !== selfStore) {
      splitPartners.push(partnerId)
    }
  }
  if (splitPartners.length > 0) {
    return { mode: 'split_saga', splitPartners }
  }
  return { mode: 'native_acid', splitPartners: [] }
}

export function countPendingBindingChanges(
  snapshot: TopologySnapshot,
  draftRoles: RoleBindings,
  draftBindings: Record<string, DomainBinding>,
): number {
  let count = 0
  for (const role of STORAGE_ROLES) {
    if (getExplicitRoleStoreId(snapshot.roles, role) !== getExplicitRoleStoreId(draftRoles, role)) {
      count++
    }
  }
  const initialBindings = extractInitialBindings(snapshot)
  const allOwners = new Set([
    ...snapshot.domains.map((d) => d.ownerId),
    ...Object.keys(initialBindings),
    ...Object.keys(draftBindings),
  ])
  for (const ownerId of allOwners) {
    for (const kind of STORAGE_KINDS) {
      const a = getDomainBindingKind(initialBindings[ownerId], kind)
      const b = getDomainBindingKind(draftBindings[ownerId], kind)
      if (a !== b) {
        count++
      }
    }
  }
  return count
}

export function buildDefaultConfigForDriver(meta?: DriverMeta): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  if (!meta?.fields) return out
  for (const field of meta.fields) {
    if (field.default !== undefined && field.default !== null) {
      out[field.key] = field.default
    } else if (field.type === 'bool') {
      out[field.key] = false
    } else {
      out[field.key] = ''
    }
  }
  return out
}

export function prepareConfigPayload(
  meta: DriverMeta | undefined,
  values: Record<string, unknown>,
  hasSecrets?: Record<string, boolean>,
): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  const fields: DriverFieldSpec[] = meta?.fields ?? []
  const secretSet = new Set(meta?.secretFields ?? [])

  for (const field of fields) {
    const raw = values[field.key]
    const isSecret = field.type === 'secret' || Boolean(field.sensitive) || secretSet.has(field.key)

    if (field.type === 'bool') {
      out[field.key] = Boolean(raw)
      continue
    }

    if (field.type === 'int') {
      if (raw === '' || raw === null || raw === undefined) {
        if (field.default !== undefined && field.default !== null) {
          out[field.key] = Number(field.default)
        }
        continue
      }
      const parsed = Number.parseInt(String(raw), 10)
      if (!Number.isNaN(parsed)) {
        out[field.key] = parsed
      }
      continue
    }

    const str = raw === undefined || raw === null ? '' : String(raw)
    if (isSecret) {
      if (str.length > 0) {
        out[field.key] = str
      } else if (!hasSecrets?.[field.key] && field.required) {
        // Keep empty omitted so backend validation reports missing secret cleanly
      }
      continue
    }

    const trimmed = str.trim()
    if (trimmed.length > 0) {
      out[field.key] = trimmed
    }
  }

  return out
}

export function summarizeStoreConfig(
  store: RedactedStoreSpec,
  connectionFilled: string,
): Array<{ key: string; value: string; masked?: boolean }> {
  const items: Array<{ key: string; value: string; masked?: boolean }> = []
  const cfg = store.config ?? {}
  for (const [key, val] of Object.entries(cfg)) {
    if (val === undefined || val === null || val === '') continue
    const strVal = typeof val === 'boolean' ? (val ? 'true' : 'false') : String(val)
    const value = key === 'dsn' || key === 'uri' ? connectionSummary(strVal, cfg.database) ?? connectionFilled : strVal
    items.push({ key, value })
  }
  const secrets = store.hasSecrets ?? {}
  for (const [key, present] of Object.entries(secrets)) {
    if (present && !items.some((i) => i.key === key)) {
      items.push({ key, value: '••••••', masked: true })
    }
  }
  return items
}

export function domainGroupBucket(group: string): 'control' | 'business' | 'system' {
  const normalized = group.toLowerCase().trim()
  if (normalized === 'control' || normalized === 'control_plane') return 'control'
  if (normalized === 'system' || normalized === 'ops' || normalized === 'audit') return 'system'
  return 'business'
}

export function driverBadgeLabel(driver: string, drivers?: DriverMeta[]): string {
  const found = drivers?.find((d) => d.driver === driver)
  if (found) return found.displayName
  switch (driver) {
    case 'sqlite':
      return 'SQLite'
    case 'postgres':
      return 'PostgreSQL'
    case 'mongodb':
      return 'MongoDB'
    case 'redis':
      return 'Redis / Valkey'
    case 'memory':
      return 'Memory'
    case 'local':
      return 'Local FS'
    case 's3':
      return 'S3 / R2 / MinIO'
    case 'nats':
      return 'NATS Core'
    default:
      return driver
  }
}
