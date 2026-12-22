import { readStoredToken } from '../stores/auth'
import { ApiError, handleUnauthorized } from './client'

/**
 * 上传单个 FormData（检查单照片 / 知识库文件）。
 * 不设置 Content-Type，让浏览器自动生成 multipart boundary。
 */
export async function apiUpload<T>(
  path: string,
  formData: FormData,
  options: { networkErrorMessage?: string; timeoutMs?: number } = {}
): Promise<T> {
  const headers: Record<string, string> = {}
  const token = readStoredToken()
  const hadToken = !!token
  if (token) headers.Authorization = `Bearer ${token}`
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), options.timeoutMs ?? 60000)
  let resp: Response
  try {
    resp = await fetch(path, { method: 'POST', headers, body: formData, signal: controller.signal })
  } catch (e) {
    const err = e as { name?: string } | null
    const message =
      err?.name === 'AbortError'
        ? '上传超时，请稍后重试'
        : options.networkErrorMessage || '网络异常，照片上传失败'
    throw new ApiError(message, { isNetworkError: true })
  } finally {
    clearTimeout(timer)
  }
  if (resp.status === 401) throw handleUnauthorized(hadToken)
  let json: unknown
  try {
    json = await resp.json()
  } catch {
    throw new ApiError('服务返回异常：HTTP ' + resp.status, {
      status: resp.status,
      isNetworkError: resp.status >= 500
    })
  }
  const envelope = (json && typeof json === 'object' ? json : {}) as { code?: number; msg?: string; data?: T }
  if (envelope.code !== 0) {
    throw new ApiError(envelope.msg || '上传失败', {
      status: resp.status,
      isNetworkError: resp.status >= 500
    })
  }
  return envelope.data as T
}
