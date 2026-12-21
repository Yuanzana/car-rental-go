import { request } from '../client'
import type {
  MerchantApplyReq,
  MerchantAppointmentItem,
  MerchantCarCalendarReq,
  MerchantCarDetail,
  MerchantCarItem,
  MerchantCarReq,
  MerchantDashboard,
  MerchantOrderItem,
  MerchantProfile,
  PageResult,
  PickupReq
} from '../../types/models'

export const merchantApi = {
  apply: (body: MerchantApplyReq) => request<MerchantProfile>('/api/merchant/apply', { method: 'POST', body }),
  profile: () => request<MerchantProfile>('/api/merchant/profile'),
  dashboard: () => request<MerchantDashboard>('/api/merchant/dashboard'),
  cars: (query: { page?: number; size?: number; status?: number | null; keyword?: string } = {}) =>
    request<PageResult<MerchantCarItem>>('/api/merchant/cars', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 10,
        status: query.status ?? '',
        keyword: query.keyword || ''
      }
    }),
  createCar: (body: MerchantCarReq) =>
    request<MerchantCarDetail>('/api/merchant/cars', { method: 'POST', body }),
  carDetail: (id: number | string) => request<MerchantCarDetail>(`/api/merchant/cars/${id}`),
  updateCar: (id: number | string, body: MerchantCarReq) =>
    request<MerchantCarDetail>(`/api/merchant/cars/${id}`, { method: 'PUT', body }),
  changeCarStatus: (id: number | string, status: number) =>
    request<void>(`/api/merchant/cars/${id}/status`, { method: 'PUT', body: { status } }),
  setCalendar: (id: number | string, body: MerchantCarCalendarReq) =>
    request<{ days: number; updated: number }>(`/api/merchant/cars/${id}/calendar`, { method: 'POST', body }),
  orders: (query: { page?: number; size?: number; status?: number | null; keyword?: string } = {}) =>
    request<PageResult<MerchantOrderItem>>('/api/merchant/orders', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 10,
        status: query.status ?? '',
        keyword: query.keyword || ''
      }
    }),
  pickup: (orderNo: string, body: PickupReq) =>
    request<MerchantOrderItem>(`/api/merchant/orders/${orderNo}/pickup`, { method: 'PUT', body }),
  /**
   * 死接口（14 · 接口 12）：后端有意关闭“车商一键还车”，固定返回 5001
   * “请由租客提交还车检查单；异常单审核通过后系统自动结算并解冻押金”。UI 不调用，仅保留契约映射。
   */
  returnOrder: (orderNo: string) =>
    request<never>(`/api/merchant/orders/${orderNo}/return`, { method: 'PUT' }),
  appointments: (query: { page?: number; size?: number; status?: number | null } = {}) =>
    request<PageResult<MerchantAppointmentItem>>('/api/merchant/appointments', {
      query: {
        page: query.page ?? 1,
        size: query.size ?? 100,
        status: query.status ?? ''
      }
    }),
  updateAppointmentStatus: (id: number | string, status: number) =>
    request<void>(`/api/merchant/appointments/${id}/status`, { method: 'PUT', body: { status } }),
  aiDescription: (carId: number | string) =>
    request<{ text: string }>('/api/merchant/ai/description', { method: 'POST', body: { carId } })
}
