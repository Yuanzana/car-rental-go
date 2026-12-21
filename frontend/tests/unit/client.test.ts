import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { request, ApiError, handleUnauthorized } from '../../src/api/client'
import { loginDismissed, loginPrompt } from '../../src/composables/useLoginPrompt'
import { TOKEN_KEY, USER_KEY } from '../../src/stores/auth'

function jsonResponse(status: number, body: unknown): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    json: async () => body
  } as unknown as Response
}

describe('api request', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
    loginPrompt.visible = false
    loginPrompt.action = ''
    vi.restoreAllMocks()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    loginDismissed()
  })

  it('returns envelope data and drops empty query params', async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(200, { code: 0, msg: 'ok', data: { id: 7 } }))
    vi.stubGlobal('fetch', fetchMock)
    const data = await request<{ id: number }>('/api/cars/7', {
      query: { a: 1, empty: '', nil: null, missing: undefined, zero: 0 }
    })
    expect(data).toEqual({ id: 7 })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/cars/7?a=1&zero=0')
    expect(init.method).toBe('GET')
    expect(init.body).toBeUndefined()
  })

  it('ignores caller Authorization / Content-Type headers in any case', async () => {
    localStorage.setItem(TOKEN_KEY, 'token-1')
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(200, { code: 0, msg: 'ok', data: null }))
    vi.stubGlobal('fetch', fetchMock)
    await request('/api/orders', {
      method: 'POST',
      body: { carId: 1 },
      headers: {
        authorization: 'Bearer evil',
        AUTHORIZATION: 'Bearer evil2',
        'content-type': 'text/plain',
        'Idempotency-Key': 'key-123456'
      }
    })
    const [, init] = fetchMock.mock.calls[0]
    expect(init.headers.Authorization).toBe('Bearer token-1')
    expect(init.headers['Content-Type']).toBe('application/json')
    expect(init.headers['Idempotency-Key']).toBe('key-123456')
    expect(Object.keys(init.headers).filter((k) => k.toLowerCase() === 'authorization')).toEqual([
      'Authorization'
    ])
  })

  it('throws ApiError on business error envelope', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(jsonResponse(200, { code: 5001, msg: '余额不足', data: null }))
    )
    const err = (await request('/api/orders').catch((e) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.message).toBe('余额不足')
    expect(err.status).toBe(200)
    expect(err.isNetworkError).toBe(false)
  })

  it('marks HTTP 5xx with JSON envelope as isNetworkError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(jsonResponse(500, { code: 5001, msg: '服务器开小差了，请稍后重试' }))
    )
    const err = (await request('/api/cars').catch((e) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(500)
    expect(err.isNetworkError).toBe(true)
  })

  it('marks non-JSON 5xx and network failures as isNetworkError', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({
        status: 502,
        ok: false,
        json: async () => {
          throw new SyntaxError('not json')
        }
      } as unknown as Response)
    )
    const badGateway = (await request('/api/cars').catch((e) => e)) as ApiError
    expect(badGateway).toBeInstanceOf(ApiError)
    expect(badGateway.status).toBe(502)
    expect(badGateway.isNetworkError).toBe(true)

    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('failed to fetch')))
    const network = (await request('/api/cars').catch((e) => e)) as ApiError
    expect(network).toBeInstanceOf(ApiError)
    expect(network.isNetworkError).toBe(true)
    expect(network.message).toContain('网络异常')
  })

  it('handles 401 for a guest by opening the login prompt', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(jsonResponse(401, { code: 401, msg: '未登录或登录已过期' })))
    const err = (await request('/api/orders').catch((e) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.message).toBe('请先登录')
    expect(loginPrompt.visible).toBe(true)
  })

  it('handles 401 for a logged-in user by clearing credentials and redirecting to login', async () => {
    localStorage.setItem(TOKEN_KEY, 'token-1')
    localStorage.setItem(USER_KEY, JSON.stringify({ userId: 1, username: 'u', role: 'CUSTOMER' }))
    const loc = { pathname: '/orders', search: '?tab=all', hash: '', href: '' }
    vi.stubGlobal('location', loc)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(jsonResponse(401, { code: 401, msg: '未登录或登录已过期' })))
    const err = (await request('/api/orders').catch((e) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.message).toBe('登录已失效，请重新登录')
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull()
    expect(localStorage.getItem(USER_KEY)).toBeNull()
    expect(loc.href).toBe('/login?expired=1&redirect=%2Forders%3Ftab%3Dall')
  })

  it('does not redirect twice on the login page and exposes handleUnauthorized', () => {
    const loc = { pathname: '/login', search: '', hash: '', href: '' }
    vi.stubGlobal('location', loc)
    localStorage.setItem(TOKEN_KEY, 'token-1')
    const err = handleUnauthorized()
    expect(err.message).toBe('登录已失效，请重新登录')
    expect(loc.href).toBe('')
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull()
  })
})
