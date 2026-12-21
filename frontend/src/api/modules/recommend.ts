import { request } from '../client'
import type { RecommendCard } from '../../types/models'

export const recommendApi = {
  home: (query: { cityCode?: string; limit?: number } = {}) =>
    request<RecommendCard[]>('/api/recommend/home', {
      query: { cityCode: query.cityCode || '', limit: query.limit ?? 6 }
    }),
  similar: (query: { carId: number | string; limit?: number }) =>
    request<RecommendCard[]>('/api/recommend/similar', {
      query: { carId: query.carId, limit: query.limit ?? 4 }
    })
}
