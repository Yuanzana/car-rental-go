import { readStoredToken, useAuthStore } from '../stores/auth'
import { pinia } from '../stores'
import { requireLogin } from '../composables/useLoginPrompt'

export type HttpMethod = 'GET' | 'POST' | 'PUT' | 'DELETE' | 'PATCH'

export interface ApiOptions {
  method?: HttpMethod
  body?: unknown
  query?: Record<string, unknown>
  headers?: Record<string, string>
  timeoutMs?: number
}

export class ApiError extends Error {
  status?: number
  isNetworkError = false

  constructor(message: string, init?: { status?: number; isNetworkError?: boolean }) {
    super(message)
    this.name = 'ApiError'
    this.status = init?.status
    if (init?.isNetworkError) this.isNetworkError = true
  }
}

interface ApiEnvelope<T> {
  code: number
  msg?: string
  data?: T
}

// 路由守卫校验新页面期间，由 router 临时提供“登录成功后要回到的完整站内地址”。
let pendingAuthTarget = ''

export function setAuthRedirectTarget(path = '') {
  pendingAuthTarget = typeof path === 'string' ? path : ''
}

/**
 * 登录态失效（401）：清理本地凭证并回到登录页。带上 expired 标记及当前页完整地址（含查询/哈希），
 * 重新登录后由 Login.vue 回到原页面继续刚才的操作——账号被禁用、密码被重置、角色变更均可能触发。
 */
export function redirectToLogin() {
  useAuthStore(pinia).clearLogin()
  if (location.pathname.startsWith('/login')) return
  const target = pendingAuthTarget || `${location.pathname}${location.search}${location.hash}`
  pendingAuthTarget = ''
  const query = new URLSearchParams({ expired: '1' })
  // 只带站内业务页面；登录页/会话待确认页不能作为回跳目标，避免循环跳转。
  if (target && target.startsWith('/') && !target.startsWith('/login') && !target.startsWith('/session-unavailable')) {
    query.set('redirect', target)
  }
  location.href = `/login?${query.toString()}`
}

/** 401：没带凭证的是游客，留在当前页弹出登录提醒；带凭证的是登录态已失效，回登录页。
 *  hadToken 允许调用方传入发请求时是否携带凭证：并发请求同时 401 时，
 *  第一个请求已清掉 localStorage，后续请求仍按“登录态失效”处理，不会被误判成游客。
 */
export function handleUnauthorized(hadToken?: boolean): ApiError {
  const authenticated = hadToken ?? !!readStoredToken()
  if (!authenticated) {
    requireLogin()
    return new ApiError('请先登录')
  }
  redirectToLogin()
  return new ApiError('登录已失效，请重新登录')
}

/**
 * fetch 封装：
 * - 自动带 Bearer token、默认 15 s 超时；
 * - 空查询参数自动剔除；
 * - Authorization / Content-Type 为受保护头，调用方传入的同名头（任意大小写）一律忽略；
 * - 响应必须是 {code,msg,data}，code !== 0 抛 ApiError（带 status）；
 * - 401 走登录提醒 / 清凭证回登录页；
 * - 网络异常与 HTTP 5xx 标记 isNetworkError，供幂等调用方决定是否重试。
 */
export async function request<T>(path: string, options: ApiOptions = {}): Promise<T> {
  const { method = 'GET', body, query, headers: extraHeaders, timeoutMs = 15000 } = options
  let url = path
  if (query) {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) {
      if (value !== '' && value !== null && value !== undefined) {
        params.append(key, String(value))
      }
    }
    const qs = params.toString()
    if (qs) url += '?' + qs
  }

  const headers: Record<string, string> = {}
  if (extraHeaders && typeof extraHeaders === 'object') {
    for (const [k, v] of Object.entries(extraHeaders)) {
      if (v !== undefined && v !== null) headers[k] = String(v)
    }
  }
  // 认证与 JSON 头由封装统一维护，调用方传入的同名头（任意大小写）一律忽略
  for (const k of Object.keys(headers)) {
    if (k.toLowerCase() === 'authorization' || k.toLowerCase() === 'content-type') delete headers[k]
  }
  if (body) headers['Content-Type'] = 'application/json'
  const token = readStoredToken()
  const hadToken = !!token
  if (token) headers.Authorization = `Bearer ${token}`

  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  let resp: Response
  try {
    resp = await fetch(url, {
      method,
      headers,
      body: body ? JSON.stringify(body) : undefined,
      signal: controller.signal
    })
  } catch (e) {
    const err = e as { name?: string } | null
    const error = new ApiError(err?.name === 'AbortError' ? '请求超时，请稍后重试' : '网络异常，请检查连接', {
      isNetworkError: true
    })
    throw error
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
  const envelope = (json && typeof json === 'object' ? json : {}) as Partial<ApiEnvelope<T>>
  if (envelope.code !== 0) {
    const error = new ApiError(envelope.msg || '请求失败', {
      status: resp.status,
      // HTTP 5xx 即使带了 JSON 错误体，也可能是服务端在处理后才失败，结果未必已回滚干净；
      // 保留为不确定结果，让带幂等键的调用方用同一 key 安全重试并刷新确认。
      isNetworkError: resp.status >= 500
    })
    throw error
  }
  return envelope.data as T
}
