import { apiRequest, unwrapList } from './client'
import type {
  ActiveSession,
  MeResponse,
  SessionStatus,
  TwoFactorStatus,
  UserProfile,
  UserSettings,
} from './types'

export async function getSessionStatus(): Promise<SessionStatus> {
  return apiRequest<SessionStatus>('/api/v1/auth/session')
}

export async function login(payload: {
  email?: string
  identifier?: string
  password: string
  totpCode?: string
  verificationCode?: string
}): Promise<{ accountId: string; uid: number; sessionId: string; expiresAt: string }> {
  return apiRequest('/api/v1/auth/login', {
    method: 'POST',
    body: payload,
  })
}

export async function logout(): Promise<void> {
  await apiRequest('/api/v1/auth/logout', { method: 'POST' })
}

export async function getMe(): Promise<MeResponse> {
  return apiRequest<MeResponse>('/api/v1/me')
}

export async function patchMyProfile(
  patch: Partial<Pick<UserProfile, 'username' | 'nickname' | 'avatar' | 'jobTitle' | 'department' | 'signature'>>,
): Promise<UserProfile> {
  return apiRequest<UserProfile>('/api/v1/me/profile', {
    method: 'PATCH',
    body: patch,
  })
}

export async function getMySettings(): Promise<UserSettings> {
  return apiRequest<UserSettings>('/api/v1/me/settings')
}

export async function patchMySettings(
  patch: Partial<Pick<UserSettings, 'locale' | 'timezone' | 'themeType' | 'accentColor' | 'reducedMotion' | 'defaultViewMode' | 'editorMode'>>,
): Promise<UserSettings> {
  return apiRequest<UserSettings>('/api/v1/me/settings', {
    method: 'PATCH',
    body: patch,
  })
}

export async function changeMyPassword(payload: {
  oldPassword: string
  newPassword: string
  verificationCode?: string
}): Promise<{ updated: boolean }> {
  return apiRequest('/api/v1/me/password', {
    method: 'PATCH',
    body: payload,
  })
}

export async function listMySessions(): Promise<ActiveSession[]> {
  const res = await apiRequest<ActiveSession[] | { items?: ActiveSession[] }>('/api/v1/me/sessions')
  return unwrapList(res)
}

export async function revokeMySession(sessionId: string): Promise<void> {
  await apiRequest(`/api/v1/me/sessions/${encodeURIComponent(sessionId)}`, {
    method: 'DELETE',
  })
}

export async function get2FAStatus(): Promise<TwoFactorStatus> {
  return apiRequest<TwoFactorStatus>('/api/v1/me/2fa/status')
}

export async function provisionTOTP(): Promise<{ otpAuth: string }> {
  return apiRequest('/api/v1/me/2fa/totp/provision', { method: 'POST' })
}

export async function confirmTOTP(payload: {
  otpAuth: string
  totpCode: string
}): Promise<{ backupCodes: string[]; recoveryCode: string }> {
  return apiRequest('/api/v1/me/2fa/totp/confirm', {
    method: 'POST',
    body: payload,
  })
}

export async function disableTOTP(payload: {
  password: string
  totpCode: string
}): Promise<{ disabled: boolean }> {
  return apiRequest('/api/v1/me/2fa/totp', {
    method: 'DELETE',
    body: payload,
  })
}
