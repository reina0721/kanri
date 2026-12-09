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

export async function requestMagicLink(email: string): Promise<{ sent: boolean }> {
  return apiRequest('/api/v1/auth/magic-link', {
    method: 'POST',
    body: { email },
  })
}

export async function verifyMagicLink(
  token: string,
): Promise<{ accountId: string; uid: number; sessionId: string; expiresAt: string }> {
  return apiRequest('/api/v1/auth/magic-link/verify', {
    method: 'POST',
    body: { token },
  })
}

export async function get2FAStatusByEmail(email: string): Promise<TwoFactorStatus> {
  return apiRequest<TwoFactorStatus>('/api/v1/auth/2fa/status', {
    query: { email },
  })
}

export async function sendEmailVerificationCode(payload: {
  email: string
  purpose: string
}): Promise<{ sent: boolean; expiresInSeconds?: number; cooldownSeconds?: number }> {
  return apiRequest('/api/v1/verification/email-codes', {
    method: 'POST',
    body: payload,
  })
}

export async function sendMy2FAEmailCode(
  purpose: string,
): Promise<{ sent: boolean; expiresInSeconds?: number }> {
  return apiRequest('/api/v1/me/2fa/email-codes', {
    method: 'POST',
    body: { purpose },
  })
}

export async function getMe(): Promise<MeResponse> {
  return apiRequest<MeResponse>('/api/v1/me')
}

export async function patchMyProfile(
  patch: Partial<
    Pick<UserProfile, 'username' | 'nickname' | 'avatar' | 'jobTitle' | 'department' | 'signature'>
  >,
): Promise<UserProfile> {
  return apiRequest<UserProfile>('/api/v1/me/profile', {
    method: 'PATCH',
    body: patch,
  })
}

export async function uploadMyAvatar(file: File): Promise<UserProfile> {
  const form = new FormData()
  form.append('avatar', file)
  return apiRequest<UserProfile>('/api/v1/me/avatar', {
    method: 'POST',
    body: form,
  })
}

export async function getMySettings(): Promise<UserSettings> {
  return apiRequest<UserSettings>('/api/v1/me/settings')
}

export async function patchMySettings(
  patch: Partial<
    Pick<
      UserSettings,
      | 'locale'
      | 'timezone'
      | 'themeType'
      | 'accentColor'
      | 'reducedMotion'
      | 'defaultViewMode'
      | 'editorMode'
    >
  >,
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
  return apiRequest<TwoFactorStatus>('/api/v1/me/2fa')
}

function enrollmentHeaders(token?: string) {
  return token ? { Authorization: `Enrollment ${token}` } : undefined
}

export async function provisionTOTP(token?: string): Promise<{ otpAuth: string }> {
  return apiRequest('/api/v1/me/2fa/totp', { method: 'POST', headers: enrollmentHeaders(token) })
}

export async function confirmTOTP(payload: {
  otpAuth: string
  totpCode: string
}, token?: string): Promise<{ backupCodes: string[]; recoveryCode: string }> {
  return apiRequest('/api/v1/me/2fa/totp/confirm', {
    method: 'POST',
    headers: enrollmentHeaders(token),
    body: payload,
  })
}

export async function disableTOTP(payload: {
  password: string
  totpCode: string
}): Promise<{ disabled: boolean }> {
  return apiRequest('/api/v1/me/2fa/totp/disable', {
    method: 'POST',
    body: payload,
  })
}

export function prepareEmail2FA(password: string, token?: string) {
  return apiRequest<{ sent: boolean; expiresInSeconds: number; cooldownSeconds: number }>('/api/v1/me/2fa/email/prepare', {
    method: 'POST', body: { password }, headers: enrollmentHeaders(token),
  })
}

export function confirmEmail2FA(verificationCode: string, token?: string) {
  return apiRequest<TwoFactorStatus>('/api/v1/me/2fa/email/confirm', {
    method: 'POST', body: { verificationCode }, headers: enrollmentHeaders(token),
  })
}

export async function disableEmail2FA(payload: {
  password: string
  verificationCode: string
}): Promise<{ disabled: boolean }> {
  return apiRequest('/api/v1/me/2fa/email/disable', {
    method: 'POST',
    body: payload,
  })
}
