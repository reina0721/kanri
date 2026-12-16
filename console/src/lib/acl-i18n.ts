import type { TFunction } from 'i18next'
import type { ACLPreset, Space, Team, UserProfile } from '@/lib/admin-api'

const BUILTIN_PRESET_KEYS = new Set([
  'hidden',
  'viewer',
  'online_viewer',
  'reader',
  'contributor_append',
  'editor',
  'sync_editor',
  'manager',
])

export function capabilityLabel(t: TFunction, cap: string): string {
  return t(`acl.caps.${cap}`, { defaultValue: cap })
}

export function presetLabel(t: TFunction, preset: Pick<ACLPreset, 'key' | 'name' | 'builtin'>): string {
  if (preset.builtin || BUILTIN_PRESET_KEYS.has(preset.key)) {
    const localized = t(`acl.presets.${preset.key}.name`, { defaultValue: '' })
    if (localized) return localized
  }
  return preset.name || preset.key
}

export function presetKeyLabel(
  t: TFunction,
  presetKey: string,
  presets: readonly ACLPreset[] = [],
): string {
  const matched = presets.find((p) => p.key === presetKey)
  if (matched) return presetLabel(t, matched)
  if (BUILTIN_PRESET_KEYS.has(presetKey)) {
    const localized = t(`acl.presets.${presetKey}.name`, { defaultValue: '' })
    if (localized) return localized
  }
  return presetKey
}

export function presetDescription(
  t: TFunction,
  preset: Pick<ACLPreset, 'key' | 'description' | 'builtin'>,
): string {
  if (preset.builtin || BUILTIN_PRESET_KEYS.has(preset.key)) {
    const localized = t(`acl.presets.${preset.key}.desc`, { defaultValue: '' })
    if (localized) return localized
  }
  if (preset.description && !preset.description.startsWith('preset.')) {
    return preset.description
  }
  return ''
}

export function effectLabel(t: TFunction, effect: string): string {
  if (effect === 'deny') return t('acl.effects.deny')
  if (effect === 'allow') return t('acl.effects.allow')
  return effect
}

export function principalKindLabel(t: TFunction, kind: string): string {
  if (kind === 'user') return t('acl.principalKinds.user')
  if (kind === 'team') return t('acl.principalKinds.team')
  if (kind === 'role') return t('acl.principalKinds.role')
  if (kind === 'all_users' || kind === 'authenticated') return t('acl.principalKinds.all_users')
  return kind
}

export function teamRoleScopeLabel(t: TFunction, scope?: string): string {
  const s = scope || 'any'
  return t(`acl.teamRoleScopes.${s}`, { defaultValue: s })
}

export function resolvePrincipalDisplay(
  t: TFunction,
  kind: string,
  principalId: string | undefined,
  users: readonly UserProfile[],
  teams: readonly Team[],
  hydrated?: { name?: string; subtitle?: string },
): string {
  if (kind === 'all_users' || kind === 'authenticated') {
    return t('acl.principalKinds.all_users')
  }
  const id = principalId?.trim() || ''
  if (hydrated?.name) {
    if (kind === 'team' && hydrated.subtitle) {
      const kindText =
        hydrated.subtitle === 'department' || hydrated.subtitle === 'organization'
          ? t('teams.department')
          : t('teams.group')
      return `${hydrated.name} (${kindText})`
    }
    if (kind === 'role') {
      return `${t('acl.principalKinds.role')}: ${hydrated.name}`
    }
    return hydrated.subtitle ? `${hydrated.name} (${hydrated.subtitle})` : hydrated.name
  }
  if (kind === 'role') {
    return `${t('acl.principalKinds.role')}: ${id || t('acl.allPrincipals')}`
  }
  if (kind === 'user') {
    const found = users.find((u) => u.accountId === id)
    if (found) {
      const display = found.nickname || found.username
      return found.email ? `${display} (${found.email})` : display
    }
    return `${t('acl.principalKinds.user')}: ${id || t('acl.allPrincipals')}`
  }
  if (kind === 'team') {
    const found = teams.find((tm) => tm.teamId === id)
    if (found) {
      const kindText = found.kind === 'department' ? t('teams.department') : t('teams.group')
      return `${found.name} (${kindText})`
    }
    return `${t('acl.principalKinds.team')}: ${id || t('acl.allPrincipals')}`
  }
  return `${principalKindLabel(t, kind)}: ${id || t('acl.allPrincipals')}`
}

export function resolveSpaceDisplay(spaceId: string, spaces: readonly Space[]): string {
  const found = spaces.find((s) => s.spaceId === spaceId)
  return found ? `${found.name} (${found.slug})` : spaceId
}

export function describeTeamScopeSummary(
  t: TFunction,
  teamLabel: string,
  includeSubteams: boolean,
  roleScope: string,
): string {
  const target = teamLabel || t('acl.selectTeam')
  const scopeKey =
    roleScope === 'owner_only'
      ? 'owner_only'
      : roleScope === 'manager_and_above'
        ? 'manager_and_above'
        : 'any'
  return t(
    includeSubteams
      ? `acl.teamScopePreview.withSubteams.${scopeKey}`
      : `acl.teamScopePreview.directOnly.${scopeKey}`,
    { team: target },
  )
}

export function hasBroadExplicitDenyConflict(params: {
  principalKind: string
  ruleMode: 'preset' | 'custom'
  presetKey: string
  effect: 'allow' | 'deny'
  presets: readonly ACLPreset[]
  existingRules: readonly { effect: string; capabilities: readonly string[] }[]
}): boolean {
  const isBroad = params.principalKind === 'all_users' || params.principalKind === 'team'
  if (!isBroad) return false
  let hasDeny = false
  if (params.ruleMode === 'custom') {
    hasDeny = params.effect === 'deny'
  } else {
    const matched = params.presets.find((p) => p.key === params.presetKey)
    if (matched) {
      hasDeny = (matched.denyCapabilities?.length ?? 0) > 0
    } else if (params.presetKey === 'online_viewer' || params.presetKey === 'hidden') {
      hasDeny = true
    }
  }
  if (!hasDeny) return false
  return params.existingRules.some(
    (r) =>
      r.effect === 'allow' &&
      (r.capabilities.includes('manage_acl') || r.capabilities.includes('download')),
  )
}
