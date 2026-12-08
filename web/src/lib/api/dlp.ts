import { apiRequest } from './client'
import type { DLPStatusResponse } from './types'

export async function getDLPStatus(): Promise<DLPStatusResponse> {
  return apiRequest<DLPStatusResponse>('/api/v1/security/dlp/status')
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
