import { readStoredToken } from '../stores/auth'
import { ApiError, handleUnauthorized } from './client'

export interface DownloadedFile {
  blob: Blob
  name: string
}

/** 下载受保护的归档文件（如合同 PDF）；返回浏览器可直接保存的 Blob 与文件名。 */
export async function apiDownload(
  path: string,
  fallbackName = 'download.pdf',
  timeoutMs = 60000
): Promise<DownloadedFile> {
  const headers: Record<string, string> = {}
  const token = readStoredToken()
  const hadToken = !!token
  if (token) headers.Authorization = `Bearer ${token}`
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  try {
    let resp: Response
    try {
      resp = await fetch(path, { headers, signal: controller.signal })
    } catch (e) {
      const err = e as { name?: string } | null
      throw new ApiError(
        err?.name === 'AbortError' ? '下载超时，请稍后重试' : '网络异常，文件下载失败',
        { isNetworkError: true }
      )
    }
    if (resp.status === 401) throw handleUnauthorized(hadToken)
    if (!resp.ok) {
      let msg = '文件下载失败（HTTP ' + resp.status + '）'
      try {
        const json = (await resp.json()) as { msg?: string }
        if (json && json.msg) msg = json.msg
      } catch {
        /* 非 JSON 错误响应 */
      }
      throw new ApiError(msg, { status: resp.status, isNetworkError: resp.status >= 500 })
    }
    const disposition = resp.headers.get('Content-Disposition') || ''
    const star = /filename\*=UTF-8''([^;]+)/i.exec(disposition)
    let name = fallbackName
    if (star) {
      try {
        name = decodeURIComponent(star[1].replace(/^"|"$/g, ''))
      } catch {
        /* 保留默认文件名 */
      }
    }
    let blob: Blob
    try {
      blob = await resp.blob()
    } catch {
      throw new ApiError('文件下载中断，请重试', { isNetworkError: true })
    }
    return { blob, name }
  } finally {
    clearTimeout(timer)
  }
}

export function saveBlobFile({ blob, name }: DownloadedFile) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
