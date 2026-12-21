import { request } from '../client'
import type { CalendarDay, CarDetail, CarItem, CarQuery, PageResult, RecommendCard, ReviewItem } from '../../types/models'

export const carApi = {
  list: (query: CarQuery = {}) =>
    request<PageResult<CarItem>>('/api/cars', {
      query: {
        cityCode: query.cityCode || '',
        category: query.category ?? '',
        brandId: query.brandId ?? '',
        seats: query.seats || '',
        minPrice: query.minPrice ?? '',
        maxPrice: query.maxPrice ?? '',
        keyword: query.keyword || '',
        sort: query.sort || '',
        startDate: query.startDate || '',
        endDate: query.endDate || '',
        page: query.page ?? 1,
        size: query.size ?? 10
      }
    }),
  detail: (id: number | string) => request<CarDetail>(`/api/cars/${id}`),
  calendar: (id: number | string) => request<CalendarDay[]>(`/api/cars/${id}/calendar`),
  similar: (id: number | string, limit = 4) =>
    request<RecommendCard[]>(`/api/cars/${id}/similar`, { query: { limit } }),
  reviews: (id: number | string, query: { page?: number; size?: number } = {}) =>
    request<PageResult<ReviewItem>>(`/api/cars/${id}/reviews`, {
      query: { page: query.page ?? 1, size: query.size ?? 10 }
    }),
  publicReviews: (id: number | string, query: { page?: number; size?: number } = {}) =>
    request<PageResult<ReviewItem>>(`/api/cars/${id}/reviews`, {
      query: { page: query.page ?? 1, size: query.size ?? 10 }
    })
}
