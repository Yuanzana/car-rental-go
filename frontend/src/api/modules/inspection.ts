import { request } from '../client'
import { apiUpload } from '../upload'
import { apiDownload, type DownloadedFile } from '../download'
import type {
  InspectionDetail,
  InspectionReviewReq,
  InspectionSubmitReq,
  InspectionUploadData
} from '../../types/models'

export type InspectionBase = '/api/merchant' | '/api/admin'

export const inspectionApi = {
  uploadPhoto: (formData: FormData) =>
    apiUpload<InspectionUploadData>('/api/uploads/inspection-photo', formData),
  submit: (orderNo: string, body: InspectionSubmitReq) =>
    request<InspectionDetail>(`/api/orders/${orderNo}/inspections`, { method: 'POST', body }),
  latest: (orderNo: string) => request<InspectionDetail | null>(`/api/orders/${orderNo}/inspections/latest`),
  pending: (base: InspectionBase) => request<InspectionDetail[]>(`${base}/inspections/pending`),
  byOrder: (base: InspectionBase, orderNo: string) =>
    request<InspectionDetail[]>(`${base}/inspections/order/${encodeURIComponent(orderNo)}`),
  review: (base: InspectionBase, id: number | string, body: InspectionReviewReq) =>
    request<InspectionDetail>(`${base}/inspections/${id}/review`, { method: 'POST', body }),
  photoFile: (photoId: number | string, fallbackName = 'inspection.jpg'): Promise<DownloadedFile> =>
    apiDownload(`/api/inspections/photos/${photoId}/file`, fallbackName)
}
