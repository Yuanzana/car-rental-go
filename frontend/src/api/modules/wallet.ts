import { request } from '../client'
import type { WalletBalance, WalletFlowItem } from '../../types/models'

export const walletApi = {
  balance: () => request<WalletBalance>('/api/wallet'),
  flows: (limit = 30) => request<WalletFlowItem[]>('/api/wallet/flows', { query: { limit } }),
  recharge: (amount: number, idempotencyKey: string) =>
    request<WalletBalance>('/api/wallet/recharge', {
      method: 'POST',
      body: { amount },
      headers: { 'Idempotency-Key': idempotencyKey }
    }),
  withdraw: (amount: number, idempotencyKey: string) =>
    request<WalletBalance>('/api/wallet/withdraw', {
      method: 'POST',
      body: { amount },
      headers: { 'Idempotency-Key': idempotencyKey }
    })
}
