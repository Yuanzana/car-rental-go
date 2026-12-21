import { request } from '../client'
import { apiDownload, type DownloadedFile } from '../download'
import type { Contract, ContractVerifyResult } from '../../types/models'

export const contractApi = {
  get: (orderNo: string) => request<Contract>(`/api/orders/${orderNo}/contract`),
  versions: (orderNo: string) => request<Contract[]>(`/api/orders/${orderNo}/contracts`),
  sign: (orderNo: string, body: { signName: string }) =>
    request<Contract>(`/api/orders/${orderNo}/contract/sign`, { method: 'POST', body }),
  verify: (orderNo: string) => request<ContractVerifyResult>(`/api/orders/${orderNo}/contract/verify`),
  downloadFile: (orderNo: string, contractId: number | string, fallbackName = 'download.pdf'): Promise<DownloadedFile> =>
    apiDownload(`/api/orders/${orderNo}/contracts/${contractId}/file`, fallbackName),
  adminContracts: (orderNo: string) =>
    request<Contract[]>(`/api/admin/orders/${orderNo}/contracts`),
  adminDownloadFile: (orderNo: string, contractId: number | string, fallbackName = 'download.pdf'): Promise<DownloadedFile> =>
    apiDownload(`/api/admin/orders/${orderNo}/contracts/${contractId}/file`, fallbackName)
}
