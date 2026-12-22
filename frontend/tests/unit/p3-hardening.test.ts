import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { RouteLocationNormalized, Router } from 'vue-router'

vi.mock('../../src/api/modules/auth', () => ({
  authApi: { me: vi.fn() }
}))

import { authApi } from '../../src/api/modules/auth'
import { ApiError, request } from '../../src/api/client'
import { chatStream, dispatchSSE } from '../../src/api/sse'
import { apiDownload } from '../../src/api/download'
import { apiUpload } from '../../src/api/upload'
import { createAuthGuard } from '../../src/router/guard'
import { TOKEN_KEY, USER_KEY, useAuthStore } from '../../src/stores/auth'
import { loginDismissed, loginPrompt } from '../../src/composables/useLoginPrompt'
import type { ChatEvent } from '../../src/types/chat'
import { backTo } from '../../src/utils/loginRedirect'

function jsonResponse(status: number, body: unknown): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    json: async () => body
  } as unknown as Response
}

function streamResponse(chunks: string[]) {
  const encoder = new TextEncoder()
  let index = 0
  const reader = {
    read: vi.fn(async () => {
      if (index >= chunks.length) return { done: true, value: undefined }
      return { done: false, value: encoder.encode(chunks[index++]) }
    }),
    cancel: vi.fn(async () => undefined)
  }
  return {
    status: 200,
    ok: true,
    body: { getReader: () => reader },
    json: vi.fn(async () => ({})),
    reader
  }
}

function setLogin(role = 'CUSTOMER') {
  localStorage.setItem(TOKEN_KEY, 'token-1')
  localStorage.setItem(USER_KEY, JSON.stringify({ userId: 1, username: 'u', nickname: 'n', role }))
}

function route(overrides: Partial<RouteLocationNormalized> = {}): RouteLocationNormalized {
  return {
    path: '/cars',
    fullPath: '/cars',
    meta: {},
    query: {},
    params: {},
    hash: '',
    name: undefined,
    matched: [],
    redirectedFrom: undefined,
    ...overrides
  } as RouteLocationNormalized
}

describe('P3 hardening', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
    loginPrompt.visible = false
    loginPrompt.action = ''
    vi.restoreAllMocks()
    vi.mocked(authApi.me).mockReset()
  })

  afterEach(() => {
    vi.useRealTimers()
    loginDismissed()
    vi.unstubAllGlobals()
  })

  it('并发 401 在首个请求清掉凭证后仍按登录失效处理', async () => {
    setLogin()
    const loc = { pathname: '/orders', search: '', hash: '', href: '' }
    vi.stubGlobal('location', loc)
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(jsonResponse(401, { code: 401, msg: '未登录或登录已过期' }))
    )
    const [a, b] = (await Promise.all([
      request('/api/orders').catch((e) => e as ApiError),
      request('/api/wallet').catch((e) => e as ApiError)
    ])) as ApiError[]
    expect(a.message).toBe('登录已失效，请重新登录')
    expect(b.message).toBe('登录已失效，请重新登录')
    expect(loginPrompt.visible).toBe(false)
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull()
    expect(loc.href).toContain('/login?expired=1')
  })

  it('已登录用户访问公共页面时不再重复调用 /api/auth/me', async () => {
    setLogin('CUSTOMER')
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(
      guard(route({ path: '/cars', fullPath: '/cars', meta: { public: true, roles: ['CUSTOMER'] } }))
    ).resolves.toBe(true)
    expect(authApi.me).not.toHaveBeenCalled()
  })

  it('SSE 支持 CRLF 帧分隔并原样传递事件', async () => {
    const events: ChatEvent[] = []
    dispatchSSE('event: message\r\ndata: {"delta":"你"}\r\n', (e) => events.push(e))
    expect(events).toEqual([{ event: 'message', data: { delta: '你' } }])

    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        streamResponse([
          'event: meta\r\ndata: {"sessionId":"s_5_1"}\r\n\r\n',
          'event: message\r\ndata: {"delta":"好"}\r\n\r\n',
          'event: done\r\ndata: {"tokens":3}\r\n\r\n'
        ])
      )
    )
    const streamed: ChatEvent[] = []
    await chatStream({ message: 'hi' }, (e) => streamed.push(e))
    expect(streamed.map((e) => e.event)).toEqual(['meta', 'message', 'done'])
  })

  it('SSE 回调抛出的错误不会被掩码成连接中断', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () =>
        streamResponse(['event: meta\ndata: {}\n\n', 'event: done\ndata: {"tokens":1}\n\n'])
      )
    )
    await expect(
      chatStream({ message: 'hi' }, () => {
        throw new Error('boom')
      })
    ).rejects.toThrow('boom')
  })

  it('SSE 空闲超时覆盖等待响应头阶段', async () => {
    vi.useFakeTimers()
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_url: string, init: RequestInit) =>
          new Promise((_resolve, reject) => {
            init.signal?.addEventListener('abort', () =>
              reject(new DOMException('aborted', 'AbortError'))
            )
          })
      )
    )
    const pending = chatStream({ message: 'hi' }, () => undefined)
    const assertion = expect(pending).rejects.toThrow('对话超时，请重试')
    await vi.advanceTimersByTimeAsync(75000)
    await assertion
  })

  it('localStorage 写入失败时登录态仍不崩溃', () => {
    const auth = useAuthStore()
    const spy = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('quota exceeded')
    })
    expect(() =>
      auth.saveLogin({ token: 't', userId: 1, username: 'alice', role: 'CUSTOMER' })
    ).not.toThrow()
    expect(auth.currentUser?.username).toBe('alice')
    expect(auth.updateCurrentUser({ id: 2, username: 'bob', role: 'MERCHANT' })).toEqual({
      userId: 2,
      username: 'bob',
      nickname: '',
      role: 'MERCHANT'
    })
    spy.mockRestore()
  })

  it('上传遇到 5xx 标记为不确定结果，超时有明确提示', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(jsonResponse(500, { code: 5001, msg: '服务器开小差了' }))
    )
    const err = (await apiUpload('/api/uploads/inspection-photo', new FormData()).catch(
      (e) => e
    )) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.isNetworkError).toBe(true)
    expect(err.status).toBe(500)

    vi.useFakeTimers()
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_url: string, init: RequestInit) =>
          new Promise((_resolve, reject) => {
            init.signal?.addEventListener('abort', () =>
              reject(new DOMException('aborted', 'AbortError'))
            )
          })
      )
    )
    const pending = apiUpload('/api/uploads/inspection-photo', new FormData(), { timeoutMs: 1000 })
    const assertion = expect(pending).rejects.toThrow('上传超时，请稍后重试')
    await vi.advanceTimersByTimeAsync(1000)
    await assertion
  })

  it('下载遇到 5xx 标记为不确定结果，超时有明确提示', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        status: 502,
        ok: false,
        headers: { get: () => '' },
        json: async () => {
          throw new SyntaxError('not json')
        }
      } as unknown as Response)
    )
    const err = (await apiDownload('/api/orders/O1/contract/file').catch((e) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.isNetworkError).toBe(true)
    expect(err.status).toBe(502)

    vi.useFakeTimers()
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_url: string, init: RequestInit) =>
          new Promise((_resolve, reject) => {
            init.signal?.addEventListener('abort', () =>
              reject(new DOMException('aborted', 'AbortError'))
            )
          })
      )
    )
    const pending = apiDownload('/api/orders/O1/contract/file', 'c.pdf', 1000)
    const assertion = expect(pending).rejects.toThrow('下载超时，请稍后重试')
    await vi.advanceTimersByTimeAsync(1000)
    await assertion
  })

  it('登录回跳排除登录页与会话待确认页', () => {
    expect(backTo('/orders?tab=all', 'CUSTOMER')).toBe('/orders?tab=all')
    expect(backTo('/session-unavailable?redirect=/orders', 'CUSTOMER')).toBe('/')
    expect(backTo('/login?redirect=/x', 'CUSTOMER')).toBe('/')
    expect(backTo('//evil.com', 'CUSTOMER')).toBe('/')
    expect(backTo('https://evil.com', 'ADMIN')).toBe('/admin')
    expect(backTo(null, 'MERCHANT')).toBe('/merchant')
  })
})
