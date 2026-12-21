import { request } from '../client'
import type {
  AdminAiData,
  AdminCarItem,
  AdminCategoryItem,
  AdminCityItem,
  AdminConfigItem,
  AdminMerchantItem,
  AdminOrderItem,
  AdminOverview,
  AdminStoreItem,
  AdminStoreReq,
  AdminTrendItem,
  AdminUserItem,
  AuditReq,
  PageResult
} from '../../types/models'

export const adminApi = {
  dashboardOverview: () => request<AdminOverview>('/api/admin/dashboard/overview'),
  dashboardTrend: (days = 30) => request<AdminTrendItem[]>('/api/admin/dashboard/trend', { query: { days } }),
  dashboardCategory: () => request<AdminCategoryItem[]>('/api/admin/dashboard/category'),
  dashboardCity: () => request<AdminCityItem[]>('/api/admin/dashboard/city'),
  dashboardAi: () => request<AdminAiData>('/api/admin/dashboard/ai'),

  merchants: (query: { page?: number; size?: number; auditStatus?: number | null } = {}) =>
    request<PageResult<AdminMerchantItem>>('/api/admin/merchants', {
      query: { page: query.page ?? 1, size: query.size ?? 10, auditStatus: query.auditStatus ?? '' }
    }),
  auditMerchant: (id: number | string, body: AuditReq) =>
    request<void>(`/api/admin/merchants/${id}/audit`, { method: 'PUT', body }),

  cars: (query: { page?: number; size?: number; keyword?: string; auditStatus?: number | null } = {}) =>
    request<PageResult<AdminCarItem>>('/api/admin/cars', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 10,
        keyword: query.keyword || '',
        auditStatus: query.auditStatus ?? ''
      }
    }),
  auditCar: (id: number | string, body: AuditReq) =>
    request<void>(`/api/admin/cars/${id}/audit`, { method: 'PUT', body }),

  orders: (query: { page?: number; size?: number; status?: number | null; keyword?: string } = {}) =>
    request<PageResult<AdminOrderItem>>('/api/admin/orders', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 10,
        status: query.status ?? '',
        keyword: query.keyword || ''
      }
    }),
  refundOrder: (orderNo: string, body: { reason?: string }) =>
    request<unknown>(`/api/admin/orders/${orderNo}/refund`, { method: 'PUT', body }),

  users: (query: { page?: number; size?: number; role?: string; keyword?: string } = {}) =>
    request<PageResult<AdminUserItem>>('/api/admin/users', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 10,
        role: query.role || '',
        keyword: query.keyword || ''
      }
    }),
  updateUserStatus: (id: number | string, status: number) =>
    request<void>(`/api/admin/users/${id}/status`, { method: 'PUT', body: { status } }),
  resetUserPassword: (id: number | string, password?: string) =>
    request<{ password: string; generated: boolean }>(`/api/admin/users/${id}/password`, {
      method: 'PUT',
      body: { password: password ?? '' }
    }),

  configs: () => request<AdminConfigItem[]>('/api/admin/config'),
  updateConfig: (key: string, value: string) =>
    request<void>('/api/admin/config', { method: 'PUT', body: { key, value } }),

  stores: (query: { page?: number; size?: number } = {}) =>
    request<PageResult<AdminStoreItem>>('/api/admin/stores', {
      query: { page: query.page ?? 1, size: query.size ?? 20 }
    }),
  createStore: (body: AdminStoreReq) => request<void>('/api/admin/stores', { method: 'POST', body }),
  updateStore: (id: number | string, body: AdminStoreReq) =>
    request<void>(`/api/admin/stores/${id}`, { method: 'PUT', body })
}
