import { apiRequest, unwrapList } from './client'
import type {
  ActiveSession,
  EntranceQuizQuestion,
  EntranceQuizSubmitResult,
  MeResponse,
  MyEffectivePermissions,
  MyTeamMembership,
  RegistrationPolicy,
  SessionStatus,
  TwoFactorStatus,
  UserProfile,
  UserSettings,
} from '@kanri/contracts-sdk'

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

export async function completeForcedPasswordChange(payload: {
  changeToken: string
  newPassword: string
}): Promise<{ changed: boolean }> {
  return apiRequest('/api/v1/auth/password-change-required', {
    method: 'POST',
    body: payload,
  })
}

export async function logout(): Promise<void> {
  await apiRequest('/api/v1/auth/logout', { method: 'POST' })
}

export async function logoutAll(keepCurrent = false): Promise<void> {
  await apiRequest('/api/v1/auth/logout-all', {
    method: 'POST',
    query: keepCurrent ? { keepCurrent: 'true' } : undefined,
  })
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

export const sendVerificationEmailCode = sendEmailVerificationCode

export async function sendMy2FAEmailCode(
  purpose: string,
): Promise<{ sent: boolean; expiresInSeconds?: number; cooldownSeconds?: number }> {
  return apiRequest('/api/v1/me/2fa/email-codes', {
    method: 'POST',
    body: { purpose },
  })
}

export const sendBoundEmailCode = sendMy2FAEmailCode

export async function getMe(): Promise<MeResponse> {
  return apiRequest<MeResponse>('/api/v1/me')
}

export async function getMyPermissions(): Promise<MyEffectivePermissions> {
  return apiRequest<MyEffectivePermissions>('/api/v1/me/permissions')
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
      | 'uploadIgnore'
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

export async function trustSession(
  sessionId: string,
): Promise<{ sessionId: string; trusted: boolean }> {
  return apiRequest(`/api/v1/me/sessions/${encodeURIComponent(sessionId)}/trust`, {
    method: 'PUT',
  })
}

export async function untrustSession(
  sessionId: string,
): Promise<{ sessionId: string; trusted: boolean }> {
  return apiRequest(`/api/v1/me/sessions/${encodeURIComponent(sessionId)}/trust`, {
    method: 'DELETE',
  })
}

export async function changeMyEmail(payload: {
  oldEmail: string
  newEmail: string
  password: string
  oldVerificationCode: string
  newVerificationCode: string
}): Promise<{ email: string }> {
  return apiRequest('/api/v1/me/email', {
    method: 'PATCH',
    body: payload,
  })
}

export async function listMyTeams(signal?: AbortSignal): Promise<MyTeamMembership[]> {
  const res = await apiRequest<MyTeamMembership[] | { items?: MyTeamMembership[] }>(
    '/api/v1/me/teams',
    { signal },
  )
  return unwrapList(res)
}

export async function getRegistrationPolicy(signal?: AbortSignal): Promise<RegistrationPolicy> {
  return apiRequest<RegistrationPolicy>('/api/v1/auth/registration-policy', { signal })
}

export async function checkAccountAvailability(params: {
  email?: string
  username?: string
  invitationCode?: string
}): Promise<{ available: boolean; email?: string; username?: string }> {
  if (params.invitationCode !== undefined) {
    return apiRequest(
      `/api/v1/invitations/${encodeURIComponent(params.invitationCode.trim())}/availability`,
    )
  }
  if (params.username !== undefined) {
    return apiRequest('/api/v1/users/availability', {
      query: { username: params.username.trim() },
    })
  }
  return apiRequest('/api/v1/accounts/availability', {
    query: { email: (params.email ?? '').trim() },
  })
}

export async function getEntranceQuiz(signal?: AbortSignal): Promise<EntranceQuizQuestion[]> {
  const res = await apiRequest<{ questions?: EntranceQuizQuestion[] } | EntranceQuizQuestion[]>(
    '/api/v1/auth/entrance-quiz',
    { signal },
  )
  if (Array.isArray(res)) return res
  return res?.questions ?? []
}

export async function submitEntranceQuiz(
  answers: Record<string, number>,
): Promise<EntranceQuizSubmitResult> {
  return apiRequest<EntranceQuizSubmitResult>('/api/v1/auth/entrance-quiz/submit', {
    method: 'POST',
    body: { answers },
  })
}

export async function register(payload: {
  email: string
  username: string
  password: string
  verificationCode: string
  nickname?: string
  invitationCode?: string
  quizPassToken?: string
}): Promise<{ accountId: string; uid: number; sessionId: string; expiresAt: string }> {
  return apiRequest('/api/v1/auth/register', {
    method: 'POST',
    body: payload,
  })
}

export async function resetPassword(payload: {
  email: string
  newPassword: string
  verificationCode: string
}): Promise<{ reset: boolean }> {
  return apiRequest('/api/v1/auth/password-reset', {
    method: 'POST',
    body: payload,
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
