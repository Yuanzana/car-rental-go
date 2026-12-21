import { request } from '../client'
import type { FeeRuleItem } from '../../types/models'

export const feeRuleApi = {
  list: () => request<FeeRuleItem[]>('/api/admin/fee-rules'),
  publicList: () => request<FeeRuleItem[]>('/api/fee-rules'),
  update: (
    id: number | string,
    body: { value: number; enabled: boolean; description: string }
  ) => request<FeeRuleItem>(`/api/admin/fee-rules/${id}`, { method: 'PUT', body })
}
