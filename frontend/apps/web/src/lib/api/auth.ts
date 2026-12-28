import type {
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import { apiRequest, resolveApiUrl, unwrapList } from './client'
import type {
  ActiveSession,
  DLPStatusResponse,
  EntranceQuizQuestion,
  EntranceQuizSubmitResult,
  MeResponse,
  MyEffectivePermissions,
  MyTeamMembership,
  OfflineSession,
  PATScopeInfo,
  PasskeyCredential,
  PersonalAccessToken,
  RegistrationPolicy,
  SessionStatus,
  SyncClient,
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

export async function sendMy2FAEmailCode(
  purpose: string,
): Promise<{ sent: boolean; expiresInSeconds?: number; cooldownSeconds?: number }> {
  return apiRequest('/api/v1/me/2fa/email-codes', {
    method: 'POST',
    body: { purpose },
  })
}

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
  form.append('file', file)
  return apiRequest<UserProfile>('/api/v1/me/avatar', {
    method: 'POST',
    body: form,
  })
}

export async function getMySettings(): Promise<UserSettings> {
  return apiRequest<UserSettings>('/api/v1/me/settings')
}

export async function patchMySettings(patch: Partial<UserSettings>): Promise<UserSettings> {
  const body: Partial<UserSettings> = { ...patch }
  if (body.uploadIgnore) {
    const { presets, enabledPresets, ...rest } = body.uploadIgnore
    body.uploadIgnore = {
      ...rest,
      ...(enabledPresets !== undefined
        ? { enabledPresets }
        : presets !== undefined
          ? { enabledPresets: presets }
          : {}),
    }
  }
  return apiRequest<UserSettings>('/api/v1/me/settings', {
    method: 'PATCH',
    body,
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

export async function listMyTeams(signal?: AbortSignal): Promise<MyTeamMembership[]> {
  type RawMembership = Partial<MyTeamMembership> & {
    team?: { teamId: string; name: string; kind?: string; parentTeamId?: string }
  }
  const res = await apiRequest<RawMembership[] | { items?: RawMembership[] }>(
    '/api/v1/me/teams',
    { signal },
  )
  return unwrapList(res).map((m) => ({
    teamId: m.team?.teamId ?? m.teamId ?? '',
    name: m.team?.name ?? m.name ?? '',
    kind: m.team?.kind ?? m.kind,
    parentTeamId: m.team?.parentTeamId ?? m.parentTeamId,
    role: m.role ?? 'member',
  }))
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

type RawEntranceQuizQuestion = Partial<EntranceQuizQuestion> & {
  questionId?: string
  id?: string
}

export async function getEntranceQuiz(signal?: AbortSignal): Promise<EntranceQuizQuestion[]> {
  const res = await apiRequest<
    { questions?: RawEntranceQuizQuestion[] } | RawEntranceQuizQuestion[]
  >('/api/v1/auth/entrance-quiz', { signal })
  const list = Array.isArray(res) ? res : (res?.questions ?? [])
  return list.map((q) => {
    const questionId = q.questionId ?? q.id ?? ''
    return {
      questionId,
      id: questionId,
      prompt: q.prompt ?? '',
      options: Array.isArray(q.options) ? q.options : [],
    }
  })
}

export async function submitEntranceQuiz(
  answers: Record<string, number>,
): Promise<EntranceQuizSubmitResult> {
  const raw = await apiRequest<
    Partial<EntranceQuizSubmitResult> & {
      scorePercent?: number
      quizPassToken?: string
      passToken?: string
    }
  >('/api/v1/auth/entrance-quiz/submit', {
    method: 'POST',
    body: { answers },
  })
  const score = raw.scorePercent ?? raw.score ?? 0
  const quizPassToken = raw.quizPassToken ?? raw.passToken
  return {
    passed: Boolean(raw.passed),
    score,
    scorePercent: score,
    correct: raw.correct,
    total: raw.total,
    quizPassToken,
    passToken: quizPassToken,
    expiresAt: raw.expiresAt,
  }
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

// 2FA management
function enrollmentHeaders(token?: string) {
  return token ? { Authorization: `Enrollment ${token}` } : undefined
}

export async function get2FAStatus(): Promise<TwoFactorStatus> {
  return apiRequest<TwoFactorStatus>('/api/v1/me/2fa')
}

export async function provisionTOTP(token?: string): Promise<{ otpAuth: string }> {
  return apiRequest('/api/v1/me/2fa/totp', {
    method: 'POST',
    headers: enrollmentHeaders(token),
  })
}

export async function confirmTOTP(
  payload: { otpAuth: string; totpCode: string },
  token?: string,
): Promise<{ backupCodes: string[]; recoveryCode: string }> {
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

export async function prepareEmail2FA(
  password: string,
  token?: string,
): Promise<{ sent: boolean; expiresInSeconds: number; cooldownSeconds: number }> {
  return apiRequest('/api/v1/me/2fa/email/prepare', {
    method: 'POST',
    body: { password },
    headers: enrollmentHeaders(token),
  })
}

export async function confirmEmail2FA(
  verificationCode: string,
  token?: string,
): Promise<TwoFactorStatus> {
  return apiRequest('/api/v1/me/2fa/email/confirm', {
    method: 'POST',
    body: { verificationCode },
    headers: enrollmentHeaders(token),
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

// Passkeys & SSO & LDAP
interface BeginResponse<T> {
  challengeId: string
  options: { publicKey: T }
}

export function isPasskeySupported(): boolean {
  return typeof window !== 'undefined' && typeof window.PublicKeyCredential !== 'undefined'
}

export async function listMyPasskeys(): Promise<PasskeyCredential[]> {
  const data = await apiRequest<{ items?: PasskeyCredential[] } | PasskeyCredential[]>(
    '/api/v1/me/passkeys',
  )
  return unwrapList(data)
}

export async function registerPasskey(name: string): Promise<PasskeyCredential> {
  const begin = await apiRequest<BeginResponse<PublicKeyCredentialCreationOptionsJSON>>(
    '/api/v1/me/passkeys/register/begin',
    { method: 'POST', body: {} },
  )
  const { startRegistration } = await import('@simplewebauthn/browser')
  const attestation = await startRegistration({ optionsJSON: begin.options.publicKey })
  return apiRequest<PasskeyCredential>('/api/v1/me/passkeys/register/finish', {
    method: 'POST',
    body: {
      challengeId: begin.challengeId,
      name: name.trim() || 'Passkey',
      credential: attestation,
    },
  })
}

export async function deleteMyPasskey(credentialId: string): Promise<void> {
  await apiRequest<void>(`/api/v1/me/passkeys/${encodeURIComponent(credentialId)}`, {
    method: 'DELETE',
  })
}

export async function loginWithPasskey(email?: string): Promise<{
  accountId: string
  uid: number
  sessionId: string
  factor: string
  expiresAt: string
}> {
  const begin = await apiRequest<BeginResponse<PublicKeyCredentialRequestOptionsJSON>>(
    '/api/v1/auth/passkey/login/begin',
    {
      method: 'POST',
      body: email?.trim() ? { email: email.trim() } : {},
    },
  )
  const { startAuthentication } = await import('@simplewebauthn/browser')
  const assertion = await startAuthentication({ optionsJSON: begin.options.publicKey })
  return apiRequest('/api/v1/auth/passkey/login/finish', {
    method: 'POST',
    body: {
      challengeId: begin.challengeId,
      credential: assertion,
    },
  })
}

export async function loginWithLdap(payload: {
  providerId?: string
  username: string
  password: string
}): Promise<{ accountId: string; uid: number; sessionId: string; expiresAt: string }> {
  return apiRequest('/api/v1/auth/ldap/login', {
    method: 'POST',
    body: payload,
  })
}

export function buildSsoStartUrl(providerId: string, redirect = '/'): string {
  const base = resolveApiUrl(`/api/v1/auth/sso/${encodeURIComponent(providerId)}/start`)
  const qs = new URLSearchParams({ redirect })
  return `${base}?${qs.toString()}`
}

// Step-Up 2FA & DLP
export async function getDLPStatus(signal?: AbortSignal): Promise<DLPStatusResponse> {
  return apiRequest<DLPStatusResponse>('/api/v1/security/dlp/status', { signal })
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

export async function verifyStepUpWithPasskey(): Promise<{
  verified: boolean
  method: string
  expiresAt: number
}> {
  const begin = await apiRequest<BeginResponse<PublicKeyCredentialRequestOptionsJSON>>(
    '/api/v1/security/step-up/passkey/begin',
    { method: 'POST', body: {} },
  )
  const { startAuthentication } = await import('@simplewebauthn/browser')
  const assertion = await startAuthentication({ optionsJSON: begin.options.publicKey })
  return apiRequest('/api/v1/security/step-up/passkey/finish', {
    method: 'POST',
    body: {
      challengeId: begin.challengeId,
      credential: assertion,
    },
  })
}

type RawPersonalAccessToken = Partial<PersonalAccessToken> & {
  id?: string
  tokenPrefix?: string
}

function normalizePAT(item: RawPersonalAccessToken): PersonalAccessToken {
  const tokenId = item.tokenId ?? item.id ?? ''
  const prefix = item.prefix ?? item.tokenPrefix
  return {
    ...item,
    tokenId,
    id: tokenId,
    name: item.name ?? '',
    prefix,
    tokenPrefix: prefix,
    scopes: Array.isArray(item.scopes) ? item.scopes : [],
  }
}

// PATs & Sync Clients & Offline Sessions
export async function listMyPATs(): Promise<PersonalAccessToken[]> {
  const data = await apiRequest<{ items?: RawPersonalAccessToken[] } | RawPersonalAccessToken[]>(
    '/api/v1/me/tokens',
  )
  return unwrapList(data).map(normalizePAT)
}

export async function listPATScopes(signal?: AbortSignal): Promise<PATScopeInfo[]> {
  const data = await apiRequest<{ scopes?: PATScopeInfo[] } | PATScopeInfo[]>(
    '/api/v1/pats/scopes',
    { signal },
  )
  return Array.isArray(data) ? data : (data?.scopes ?? [])
}

export async function createMyPAT(payload: {
  name: string
  scopes: string[]
  expiresInDays?: number
}): Promise<{ item: PersonalAccessToken; token: string }> {
  const res = await apiRequest<{ item: RawPersonalAccessToken; token: string }>('/api/v1/me/tokens', {
    method: 'POST',
    body: payload,
  })
  return {
    item: normalizePAT(res.item),
    token: res.token,
  }
}

export async function revokeMyPAT(tokenId: string): Promise<void> {
  await apiRequest(`/api/v1/me/tokens/${encodeURIComponent(tokenId)}`, {
    method: 'DELETE',
  })
}

export async function listMySyncClients(): Promise<SyncClient[]> {
  const data = await apiRequest<{ items?: SyncClient[] } | SyncClient[]>('/api/v1/sync/clients')
  return unwrapList(data)
}

export async function revokeMySyncClient(clientId: string): Promise<void> {
  await apiRequest(`/api/v1/sync/clients/${encodeURIComponent(clientId)}`, {
    method: 'DELETE',
  })
}

export async function listMyOfflineSessions(): Promise<OfflineSession[]> {
  const data = await apiRequest<{ items?: OfflineSession[] } | OfflineSession[]>(
    '/api/v1/sync/offline-sessions',
  )
  return unwrapList(data)
}

export async function revokeMyOfflineSession(sessionId: string): Promise<void> {
  await apiRequest(`/api/v1/sync/offline-sessions/${encodeURIComponent(sessionId)}`, {
    method: 'DELETE',
  })
}
