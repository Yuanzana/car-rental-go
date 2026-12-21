import { readStoredToken } from '../stores/auth'
import { ApiError, handleUnauthorized } from './client'

/**
 * 上传单个 FormData（检查单照片 / 知识库文件）。
 * 不设置 Content-Type，让浏览器自动生成 multipart boundary。
 */
export async function apiUpload<T>(
  path: string,
  formData: FormData,
  options: { networkErrorMessage?: string } = {}
): Promise<T> {
  const headers: Record<string, string> = {}
  const token = readStoredToken()
  if (token) headers.Authorization = `Bearer ${token}`
  let resp: Response
  try {
    resp = await fetch(path, { method: 'POST', headers, body: formData })
  } catch {
    throw new ApiError(options.networkErrorMessage || '网络异常，照片上传失败', { isNetworkError: true })
  }
  if (resp.status === 401) throw handleUnauthorized()
  let json: unknown
  try {
    json = await resp.json()
  } catch {
    throw new ApiError('服务返回异常：HTTP ' + resp.status, { status: resp.status })
  }
  const envelope = (json && typeof json === 'object' ? json : {}) as { code?: number; msg?: string; data?: T }
  if (envelope.code !== 0) {
    throw new ApiError(envelope.msg || '上传失败', { status: resp.status })
  }
  return envelope.data as T
}
