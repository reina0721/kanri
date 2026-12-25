import { apiRequest } from './client'

export interface DocReactionGroup {
  emoji: string
  count: number
  accountIds: string[]
  meReacted: boolean
}

export interface DocSuggestion {
  suggestionId: string
  spaceId: string
  nodeId: string
  authorAccountId: string
  quote: string
  proposedText: string
  anchorJson?: string
  status: 'open' | 'accepted' | 'rejected' | 'withdrawn'
  reviewedBy?: string
  reviewedAt?: string
  createdAt: string
  updatedAt: string
}

export interface DocPollSummary {
  pollId: string
  spaceId: string
  nodeId: string
  title?: string
  options?: string[]
  counts: Record<string, number>
  totalVotes: number
  myOption?: string
}

export interface UnfurlPreview {
  url: string
  title: string
  description: string
  siteName?: string
  favicon?: string
  image?: string
}

export async function listDocReactions(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<DocReactionGroup[]> {
  return apiRequest<DocReactionGroup[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/reactions`,
    { signal },
  )
}

export async function toggleDocReaction(
  spaceId: string,
  nodeId: string,
  emoji: string,
): Promise<DocReactionGroup[]> {
  return apiRequest<DocReactionGroup[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/reactions/toggle`,
    { method: 'POST', body: { emoji } },
  )
}

export async function listDocSuggestions(
  spaceId: string,
  nodeId: string,
  signal?: AbortSignal,
): Promise<DocSuggestion[]> {
  return apiRequest<DocSuggestion[]>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions`,
    { signal },
  )
}

export async function createDocSuggestion(
  spaceId: string,
  nodeId: string,
  payload: { quote: string; proposedText: string; anchorJson?: string },
): Promise<DocSuggestion> {
  return apiRequest<DocSuggestion>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions`,
    { method: 'POST', body: payload },
  )
}

export async function acceptDocSuggestion(
  spaceId: string,
  nodeId: string,
  suggestionId: string,
): Promise<DocSuggestion> {
  return apiRequest<DocSuggestion>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions/${encodeURIComponent(suggestionId)}/accept`,
    { method: 'POST', body: {} },
  )
}

export async function rejectDocSuggestion(
  spaceId: string,
  nodeId: string,
  suggestionId: string,
): Promise<DocSuggestion> {
  return apiRequest<DocSuggestion>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions/${encodeURIComponent(suggestionId)}/reject`,
    { method: 'POST', body: {} },
  )
}

export async function withdrawDocSuggestion(
  spaceId: string,
  nodeId: string,
  suggestionId: string,
): Promise<DocSuggestion> {
  return apiRequest<DocSuggestion>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/suggestions/${encodeURIComponent(suggestionId)}/withdraw`,
    { method: 'POST', body: {} },
  )
}

export async function getDocPoll(
  spaceId: string,
  nodeId: string,
  pollId: string,
): Promise<DocPollSummary> {
  return apiRequest<DocPollSummary>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/polls/${encodeURIComponent(pollId)}`,
  )
}

export async function upsertDocPoll(
  spaceId: string,
  nodeId: string,
  pollId: string,
  payload: { title: string; options: string[] },
): Promise<DocPollSummary> {
  return apiRequest<DocPollSummary>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/polls/${encodeURIComponent(pollId)}`,
    { method: 'PUT', body: payload },
  )
}

export async function voteDocPoll(
  spaceId: string,
  nodeId: string,
  pollId: string,
  optionKey: string,
): Promise<DocPollSummary> {
  return apiRequest<DocPollSummary>(
    `/api/v1/spaces/${encodeURIComponent(spaceId)}/nodes/${encodeURIComponent(nodeId)}/polls/${encodeURIComponent(pollId)}/vote`,
    { method: 'POST', body: { optionKey } },
  )
}

export async function unfurlUrl(url: string): Promise<UnfurlPreview> {
  return apiRequest<UnfurlPreview>('/api/v1/unfurl', {
    method: 'POST',
    body: { url },
  })
}
