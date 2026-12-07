import { apiRequest } from './client'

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
  dbMode?: string
  cacheMode?: string
  storageDriver?: string
  configuredAt?: string
  defaults?: SetupDefaults
}

export async function getSetupStatus(): Promise<SetupStatus> {
  return apiRequest<SetupStatus>('/api/v1/system/setup/status')
}
