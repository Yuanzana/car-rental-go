import { request } from '../client'
import type { Brand, InsurancePackage, PublicStore } from '../../types/models'

export const publicApi = {
  config: () => request<Record<string, string>>('/api/public/config'),
  brands: () => request<Brand[]>('/api/public/brands'),
  stores: (query: { cityCode?: string } = {}) =>
    request<PublicStore[]>('/api/public/stores', { query: { cityCode: query.cityCode || '' } }),
  insurance: () => request<InsurancePackage[]>('/api/public/insurance'),
  regions: () => request<unknown[]>('/api/public/regions')
}
