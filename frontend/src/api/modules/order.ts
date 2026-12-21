import { request } from '../client'
import type {
  OrderCreateReq,
  OrderDetail,
  OrderListItem,
  OrderPreview,
  OrderPreviewReq,
  OrderRenewPreview
} from '../../types/models'

export const orderApi = {
  preview: (body: OrderPreviewReq) => request<OrderPreview>('/api/orders/preview', { method: 'POST', body }),
  create: (body: OrderCreateReq, idempotencyKey: string) =>
    request<OrderDetail>('/api/orders', {
      method: 'POST',
      body,
      headers: { 'Idempotency-Key': idempotencyKey }
    }),
  my: (query: { limit?: number; status?: number } = {}) =>
    request<OrderListItem[]>('/api/orders/my', {
      query: { limit: query.limit ?? 50, status: query.status ?? '' }
    }),
  detail: (orderNo: string) => request<OrderDetail>(`/api/orders/${orderNo}`),
  pay: (orderNo: string, body: { payType?: number }, idempotencyKey: string) =>
    request<OrderDetail>(`/api/orders/${orderNo}/pay`, {
      method: 'POST',
      headers: { 'Idempotency-Key': idempotencyKey },
      body
    }),
  cancel: (orderNo: string, body: { reason?: string }, idempotencyKey: string) =>
    request<OrderDetail>(`/api/orders/${orderNo}/cancel`, {
      method: 'PUT',
      headers: { 'Idempotency-Key': idempotencyKey },
      body
    }),
  changeTime: (
    orderNo: string,
    body: { startTime: string; endTime: string },
    idempotencyKey: string
  ) =>
    request<OrderDetail>(`/api/orders/${orderNo}/change-time`, {
      method: 'PUT',
      headers: { 'Idempotency-Key': idempotencyKey },
      body
    }),
  renewPreview: (orderNo: string, body: { endTime: string }) =>
    request<OrderRenewPreview>(`/api/orders/${orderNo}/renew/preview`, { method: 'POST', body }),
  renew: (orderNo: string, body: { endTime: string }, idempotencyKey: string) =>
    request<OrderDetail>(`/api/orders/${orderNo}/renew`, {
      method: 'PUT',
      headers: { 'Idempotency-Key': idempotencyKey },
      body
    })
}
