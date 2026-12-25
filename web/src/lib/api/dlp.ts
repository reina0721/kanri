import { apiRequest } from './client'
import type { DLPStatusResponse, SensitivityLabel } from '@kanri/contracts-sdk'

export async function getDLPStatus(signal?: AbortSignal): Promise<DLPStatusResponse> {
  return apiRequest<DLPStatusResponse>('/api/v1/security/dlp/status', { signal })
}

export async function listSensitivityLabels(
  signal?: AbortSignal,
): Promise<{ enabled: boolean; items: SensitivityLabel[] }> {
  const res = await apiRequest<{ enabled?: boolean; items?: SensitivityLabel[] }>(
    '/api/v1/security/dlp/sensitivity-labels',
    { signal },
  )
  return {
    enabled: Boolean(res?.enabled),
    items: res?.items ?? [],
  }
}

export async function sendStepUpEmailCode(): Promise<{ sent: boolean; expiresAt?: string }> {
  return apiRequest('/api/v1/security/step-up/email-code', { method: 'POST' })
}

export async function verifyStepUpChallenge(payload: {
  method: 'totp' | 'email'
  code: string
  scope?: string
  targetId?: string
}): Promise<{ verified: boolean; method: string; expiresAt: string }> {
  return apiRequest('/api/v1/security/step-up/verify', {
    method: 'POST',
    body: payload,
  })
}
