import { apiRequest, unwrapList } from './client'
import type {
  ACLCapabilityInfo,
  ACLExplainResponse,
  ACLPreset,
  ACLRule,
  Capability,
  NodeACLPolicyResponse,
  NodeACLResponse,
  SpaceACLResponse,
} from '@kanri/contracts-sdk'

export async function listACLCapabilities(): Promise<ACLCapabilityInfo[]> {
  const data = await apiRequest<ACLCapabilityInfo[] | { items?: ACLCapabilityInfo[] }>(
    '/api/v1/acl/capabilities',
  )
  return unwrapList(data)
}

export async function listACLPresets(): Promise<ACLPreset[]> {
  const data = await apiRequest<ACLPreset[] | { items?: ACLPreset[] }>('/api/v1/acl/presets')
  return unwrapList(data)
}

export interface AclRoleOption {
  roleId: string
  name: string
  description?: string
}

export async function listRbacRolesForAcl(): Promise<AclRoleOption[]> {
  try {
    const data = await apiRequest<AclRoleOption[] | { items?: AclRoleOption[] }>(
      '/api/v1/admin/rbac/roles',
      { query: { page: 1, pageSize: 100 } },
    )
    return unwrapList(data)
  } catch {
    return []
  }
}

export async function getSpaceACL(spaceId: string): Promise<SpaceACLResponse> {
  return apiRequest<SpaceACLResponse>(`/api/v1/spaces/${encodeURIComponent(spaceId)}/acl`)
}

export async function getNodeACL(spaceId: string, nodeId: string): Promise<NodeACLResponse> {
  return apiRequest<NodeACLResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl`,
  )
}

export async function setNodeACLInheritance(
  spaceId: string,
  nodeId: string,
  inheritParent: boolean,
): Promise<{ spaceId: string; nodeId: string; inheritParent: boolean; updatedAt: string }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/inheritance`,
    {
      method: 'PUT',
      body: { inheritParent },
    },
  )
}

export async function getNodeACLPolicy(
  spaceId: string,
  nodeId: string,
): Promise<NodeACLPolicyResponse> {
  return apiRequest<NodeACLPolicyResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/policy`,
  )
}

export async function updateNodeACLPolicy(
  spaceId: string,
  nodeId: string,
  payload: {
    inheritParent?: boolean
    requireStepUp2FA?: boolean
    approvalRequired?: boolean
    allowedCidrs?: string[]
  },
): Promise<NodeACLPolicyResponse> {
  return apiRequest<NodeACLPolicyResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/policy`,
    {
      method: 'PUT',
      body: payload,
    },
  )
}

export interface CreateACLRuleInput {
  principalKind: 'user' | 'team' | 'role' | 'all_users'
  principalId?: string
  includeSubteams?: boolean
  teamRoleScope?: 'any' | 'manager_and_above' | 'owner_only'
  presetKey?: string
  effect?: 'allow' | 'deny'
  capabilities?: Capability[]
  inheritToChildren?: boolean
  expiresAt?: string | null
  note?: string
}

export interface UpdateACLRuleInput {
  effect?: 'allow' | 'deny'
  capabilities?: Capability[]
  inheritToChildren?: boolean
  includeSubteams?: boolean
  teamRoleScope?: 'any' | 'manager_and_above' | 'owner_only'
  expiresAt?: string | null
  note?: string
}

export async function createSpaceACLRule(
  spaceId: string,
  payload: CreateACLRuleInput,
): Promise<{ rules: ACLRule[] }> {
  return apiRequest(`/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules`, {
    method: 'POST',
    body: payload,
  })
}

export async function createNodeACLRule(
  spaceId: string,
  nodeId: string,
  payload: CreateACLRuleInput,
): Promise<{ rules: ACLRule[] }> {
  return apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/rules`,
    {
      method: 'POST',
      body: payload,
    },
  )
}

export async function updateACLRule(
  spaceId: string,
  ruleId: string,
  payload: UpdateACLRuleInput,
): Promise<ACLRule> {
  return apiRequest<ACLRule>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules/${encodeURIComponent(ruleId)}`,
    {
      method: 'PATCH',
      body: payload,
    },
  )
}

export async function deleteACLRule(spaceId: string, ruleId: string): Promise<void> {
  await apiRequest(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/rules/${encodeURIComponent(ruleId)}`,
    { method: 'DELETE' },
  )
}

export async function explainSpaceACL(
  spaceId: string,
  accountId?: string,
): Promise<ACLExplainResponse> {
  return apiRequest<ACLExplainResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/acl/effective`,
    { query: { accountId } },
  )
}

export async function explainNodeACL(
  spaceId: string,
  nodeId: string,
  accountId?: string,
): Promise<ACLExplainResponse> {
  return apiRequest<ACLExplainResponse>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/acl/effective`,
    { query: { accountId } },
  )
}
