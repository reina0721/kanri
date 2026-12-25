import { apiRequest } from './client'
import type { RealtimeTicketGrant } from '@kanri/contracts-sdk'

export async function issueRealtimeTicket(channels?: string[]): Promise<RealtimeTicketGrant> {
  return apiRequest<RealtimeTicketGrant>('/api/v1/realtime/tickets', {
    method: 'POST',
    body: channels && channels.length > 0 ? { channels } : {},
  })
}
