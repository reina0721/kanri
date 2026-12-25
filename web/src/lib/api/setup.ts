import { apiRequest } from './client'
import type { PublicSiteConfig, SessionStatus, UserProfile, UserSettings } from '@kanri/contracts-sdk'

export interface SetupDefaults {
  dataDir: string
  configPath: string
  dbMode: 'embedded' | 'mongodb'
  embeddedPath: string
  dbName: string
  cacheMode: 'memory' | 'redis'
  storageDriver: 'local' | 's3'
  localRoot: string
  consoleUrlHint?: string
}

export interface SetupStatus {
  configured: boolean
  mode: 'setup' | 'running'
  isLoopbackRequest: boolean
  requiresSetupToken: boolean
  sessionCookieSecure?: boolean
  dbMode?: string
  cacheMode?: string
  storageDriver?: string
  configuredAt?: string
  defaults?: SetupDefaults
}

export interface BootstrapSnapshot {
  setup: SetupStatus
  bootstrapped: boolean
  siteConfig: PublicSiteConfig | null
  session: SessionStatus
  me: { profile: UserProfile; settings: UserSettings } | null
  permissions?: {
    accountId: string
    roleNames: string[]
    permissions: string[]
    isSuperAdmin: boolean
  } | null
}

export async function getSetupStatus(): Promise<SetupStatus> {
  return apiRequest<SetupStatus>('/api/v1/system/setup/status')
}

export async function getBootstrapSnapshot(): Promise<BootstrapSnapshot> {
  return apiRequest<BootstrapSnapshot>('/api/v1/bootstrap')
}
