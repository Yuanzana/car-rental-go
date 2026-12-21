import { request } from '../client'
import type { AIMessage, AISession } from '../../types/models'

export const aiApi = {
  sessions: () => request<AISession[]>('/api/ai/sessions'),
  messages: (sessionId: string) =>
    request<AIMessage[]>(`/api/ai/sessions/${encodeURIComponent(sessionId)}/messages`),
  deleteSession: (sessionId: string) =>
    request<void>(`/api/ai/sessions/${encodeURIComponent(sessionId)}`, { method: 'DELETE' })
}
