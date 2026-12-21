import { request } from '../client'
import type { AppointmentCreateReq, AppointmentItem } from '../../types/models'

export const appointmentApi = {
  create: (body: AppointmentCreateReq) =>
    request<{ id: number; status: number }>('/api/appointments', { method: 'POST', body }),
  my: () => request<AppointmentItem[]>('/api/appointments/my'),
  cancel: (id: number | string) =>
    request<void>(`/api/appointments/${id}/cancel`, { method: 'PUT' })
}
