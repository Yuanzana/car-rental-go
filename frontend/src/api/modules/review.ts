import { request } from '../client'

export interface ReviewSubmitReq {
  score: number
  content?: string
  images?: string
}

export interface ReviewSubmitResult {
  orderNo: string
  score: number
  carScore: number
}

export const reviewApi = {
  submit: (orderNo: string, body: ReviewSubmitReq) =>
    request<ReviewSubmitResult>(`/api/orders/${orderNo}/review`, { method: 'POST', body })
}
