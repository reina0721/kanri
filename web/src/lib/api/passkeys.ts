import {
  browserSupportsWebAuthn,
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import { apiRequest, resolveApiUrl, unwrapList } from './client'

export interface PasskeyCredential {
  credentialId: string
  name: string
  transports?: string[]
  backupEligible?: boolean
  backupState?: boolean
  createdAt: number
  lastUsedAt?: number
}

interface BeginResponse<T> {
  challengeId: string
  options: {
    publicKey: T
  }
}

export function isPasskeySupported(): boolean {
  try {
    return browserSupportsWebAuthn()
  } catch {
    return false
  }
}

export async function listMyPasskeys(): Promise<PasskeyCredential[]> {
  const data = await apiRequest<{ items?: PasskeyCredential[] }>('/api/v1/me/passkeys')
  return unwrapList(data)
}

export async function registerPasskey(name: string): Promise<PasskeyCredential> {
  const begin = await apiRequest<BeginResponse<PublicKeyCredentialCreationOptionsJSON>>(
    '/api/v1/me/passkeys/register/begin',
    { method: 'POST', body: {} },
  )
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
  const assertion = await startAuthentication({ optionsJSON: begin.options.publicKey })
  return apiRequest('/api/v1/auth/passkey/login/finish', {
    method: 'POST',
    body: {
      challengeId: begin.challengeId,
      credential: assertion,
    },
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
  const assertion = await startAuthentication({ optionsJSON: begin.options.publicKey })
  return apiRequest('/api/v1/security/step-up/passkey/finish', {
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
