import type { TFunction } from 'i18next'

const KNOWN_GROUPS: Array<{ groupKey: string; prefixes: string[] }> = [
  { groupKey: 'workspace', prefixes: ['spaces.'] },
  { groupKey: 'users', prefixes: ['admin.users.', 'admin.accounts.', 'admin.invitations.', 'admin.identity.'] },
  { groupKey: 'teams', prefixes: ['admin.teams.'] },
  { groupKey: 'spaces', prefixes: ['admin.spaces.', 'admin.shares.', 'admin.acl.', 'admin.dlp.', 'admin.ai.'] },
  { groupKey: 'collaboration', prefixes: ['admin.feedback.'] },
  { groupKey: 'sync', prefixes: ['admin.sync.'] },
  { groupKey: 'rbac', prefixes: ['admin.rbac.'] },
  { groupKey: 'audit', prefixes: ['admin.audit.', 'admin.retention.'] },
  { groupKey: 'storage', prefixes: ['admin.storage.'] },
  {
    groupKey: 'ops',
    prefixes: ['admin.jobs.', 'admin.cluster.', 'admin.maintenance.', 'admin.search.'],
  },
  {
    groupKey: 'system',
    prefixes: [
      'admin.runtimeconfig.',
      'admin.featureflags.',
      'admin.system_update.',
      'admin.secrets.',
      'admin.webhooks.',
    ],
  },
]

function permissionGroupKey(code: string): string {
  for (const grp of KNOWN_GROUPS) {
    if (grp.prefixes.some((p) => code.startsWith(p))) {
      return grp.groupKey
    }
  }
  return 'other'
}

export function permissionLabel(t: TFunction, code: string, fallbackDesc?: string): string {
  const key = `rbac.permLabels.${code.replace(/[.-]/g, '_')}`
  const translated = t(key, { defaultValue: '' })
  if (translated) return translated
  if (fallbackDesc && fallbackDesc.trim()) return fallbackDesc
  return code
}

export function groupPermissions<T extends { code: string }>(
  items: T[],
): Array<{ groupKey: string; items: T[] }> {
  const map = new Map<string, T[]>()
  for (const item of items) {
    const gk = permissionGroupKey(item.code)
    const bucket = map.get(gk)
    if (bucket) bucket.push(item)
    else map.set(gk, [item])
  }
  const order = [...KNOWN_GROUPS.map((g) => g.groupKey), 'other']
  return order
    .filter((gk) => (map.get(gk)?.length ?? 0) > 0)
    .map((gk) => ({ groupKey: gk, items: map.get(gk) ?? [] }))
}
