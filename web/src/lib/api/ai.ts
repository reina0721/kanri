import { apiRequest, unwrapList } from './client'

export interface AiSearchHit {
  spaceId: string
  nodeId: string
  title: string
  path?: string
  snippet: string
  score: number
  vectorScore?: number
  keywordScore?: number
}

export interface AiCitation {
  index: number
  spaceId: string
  nodeId: string
  title: string
  snippet: string
  score: number
}

export interface AiAskResponse {
  answer: string
  citations: AiCitation[]
  promptTokens: number
  completionTokens: number
  model: string
}

export type AiAssistAction = 'summarize' | 'polish' | 'suggest_tags'

export interface AiAssistResponse {
  action: string
  result: string
  tags?: string[]
  promptTokens: number
  completionTokens: number
  model: string
}

export interface AiMyUsage {
  day: string
  promptTokens: number
  completionTokens: number
  totalTokens: number
  requests: number
  dailyQuota: number
}

export async function aiHybridSearch(payload: {
  query: string
  spaceId?: string
  limit?: number
}): Promise<AiSearchHit[]> {
  const data = await apiRequest<{ items?: AiSearchHit[] }>('/api/v1/ai/search', {
    method: 'POST',
    body: payload,
  })
  return unwrapList(data)
}

export async function aiAskRag(payload: {
  question: string
  spaceId?: string
}): Promise<AiAskResponse> {
  return apiRequest<AiAskResponse>('/api/v1/ai/ask', {
    method: 'POST',
    body: payload,
  })
}

export async function aiEditorAssist(payload: {
  action: AiAssistAction
  content: string
}): Promise<AiAssistResponse> {
  return apiRequest<AiAssistResponse>('/api/v1/ai/assist', {
    method: 'POST',
    body: payload,
  })
}

export async function getMyAiUsage(): Promise<AiMyUsage> {
  return apiRequest<AiMyUsage>('/api/v1/ai/usage/me')
}
