import { readStoredToken } from '../stores/auth'
import { ApiError, handleUnauthorized } from './client'

export interface DownloadedFile {
  blob: Blob
  name: string
}

/** 下载受保护的归档文件（如合同 PDF）；返回浏览器可直接保存的 Blob 与文件名。 */
export async function apiDownload(path: string, fallbackName = 'download.pdf'): Promise<DownloadedFile> {
  const headers: Record<string, string> = {}
  const token = readStoredToken()
  if (token) headers.Authorization = `Bearer ${token}`
  let resp: Response
  try {
    resp = await fetch(path, { headers })
  } catch {
    throw new ApiError('网络异常，文件下载失败', { isNetworkError: true })
  }
  if (resp.status === 401) throw handleUnauthorized()
  if (!resp.ok) {
    let msg = '文件下载失败（HTTP ' + resp.status + '）'
    try {
      const json = (await resp.json()) as { msg?: string }
      if (json && json.msg) msg = json.msg
    } catch {
      /* 非 JSON 错误响应 */
    }
    throw new ApiError(msg, { status: resp.status })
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
  return { blob: await resp.blob(), name }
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
