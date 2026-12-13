import { apiRequest } from './client'

export interface DesktopAuthSessionView {
  sessionId: string
  deviceName: string
  platform: string
  osVersion?: string
  arch?: string
  appVersion?: string
  scopes: string[]
  status: 'pending' | 'approved' | 'denied' | 'consumed' | string
  hasCallback: boolean
  expiresAt: number
}

export interface DesktopAuthApproveResult {
  sessionId: string
  status: string
  redirectUrl?: string
  manualCode: string
  expiresAt: number
}

export interface DesktopAuthDenyResult {
  sessionId: string
  status: string
}

export async function getDesktopAuthSession(
  sessionId: string,
  signal?: AbortSignal,
): Promise<DesktopAuthSessionView> {
  return apiRequest<DesktopAuthSessionView>(
    `/api/v1/sync/auth/sessions/${encodeURIComponent(sessionId)}`,
    { signal },
  )
}

export async function approveDesktopAuthSession(
  sessionId: string,
): Promise<DesktopAuthApproveResult> {
  return apiRequest<DesktopAuthApproveResult>(
    `/api/v1/sync/auth/sessions/${encodeURIComponent(sessionId)}/approve`,
    { method: 'POST' },
  )
}

export async function denyDesktopAuthSession(
  sessionId: string,
): Promise<DesktopAuthDenyResult> {
  return apiRequest<DesktopAuthDenyResult>(
    `/api/v1/sync/auth/sessions/${encodeURIComponent(sessionId)}/deny`,
    { method: 'POST' },
  )
}
