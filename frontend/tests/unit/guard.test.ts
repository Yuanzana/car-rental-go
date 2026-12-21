import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import type { RouteLocationNormalized, Router } from 'vue-router'
import { routes } from '../../src/router/routes'

vi.mock('../../src/api/modules/auth', () => ({
  authApi: { me: vi.fn() }
}))

import { authApi } from '../../src/api/modules/auth'
import { createAuthGuard } from '../../src/router/guard'
import { TOKEN_KEY, USER_KEY } from '../../src/stores/auth'
import { pinia } from '../../src/stores'

function route(overrides: Partial<RouteLocationNormalized> = {}): RouteLocationNormalized {
  return {
    path: '/orders',
    fullPath: '/orders?x=1',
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

function setLogin(role: string) {
  localStorage.setItem(TOKEN_KEY, 'token-1')
  localStorage.setItem(USER_KEY, JSON.stringify({ userId: 1, username: 'u', nickname: 'n', role }))
}

describe('route table', () => {
  it('registers the expected portal, merchant and admin pages', () => {
    const flat = routes.flatMap((r) => {
      const base = r.path === '/' ? '' : r.path
      return [r.path, ...(r.children || []).map((c) => (c.path ? `${base}/${c.path}` : base || '/'))]
    })
    expect(flat).toContain('/login')
    expect(flat).toContain('/cars/:id')
    expect(flat).toContain('/orders/:orderNo/return')
    expect(flat).toContain('/merchant')
    expect(flat).toContain('/merchant/inspections')
    expect(flat).toContain('/admin/kb')
    expect(flat).toContain('/admin/stores')
    const portal = routes.find((r) => r.path === '/')
    expect(portal?.children?.length).toBe(11)
    const merchant = routes.find((r) => r.path === '/merchant')
    expect(merchant?.children?.length).toBe(5)
    const admin = routes.find((r) => r.path === '/admin')
    expect(admin?.children?.length).toBe(9)
    const publicPaths = (portal?.children || []).filter((c) => c.meta?.public).map((c) => c.path)
    expect(publicPaths).toEqual(['', 'cars', 'cars/:id'])
  })
})

describe('auth guard', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
    vi.mocked(authApi.me).mockReset()
  })

  it('allows guests on public pages and redirects protected pages to login', async () => {
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard(route({ path: '/cars', meta: { public: true } }))).resolves.toBe(true)
    await expect(guard(route({ path: '/orders', fullPath: '/orders', meta: { title: '我的订单' } }))).resolves.toEqual({
      path: '/login',
      query: { redirect: '/orders' }
    })
  })

  it('clears incomplete credentials and redirects to login', async () => {
    localStorage.setItem(TOKEN_KEY, 'only-token')
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard(route())).resolves.toEqual({ path: '/login', query: { redirect: '/orders?x=1' } })
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull()
  })

  it('redirects logged-in users away from /login by role home', async () => {
    setLogin('ADMIN')
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard(route({ path: '/login', meta: { public: true } }))).resolves.toBe('/admin')
  })

  it('uses /api/auth/me as the source of truth for role checks', async () => {
    setLogin('ADMIN') // 本地伪造角色
    vi.mocked(authApi.me).mockResolvedValue({ id: 2, username: 'u', role: 'CUSTOMER' })
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard(route({ path: '/admin', meta: { roles: ['ADMIN'] } }))).resolves.toBe('/')
    expect(JSON.parse(localStorage.getItem(USER_KEY) || '{}').role).toBe('CUSTOMER')

    vi.mocked(authApi.me).mockResolvedValue({ id: 2, username: 'u', role: 'MERCHANT' })
    const guard2 = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard2(route({ path: '/merchant', meta: { roles: ['MERCHANT'] } }))).resolves.toBe(true)
    await expect(guard2(route({ path: '/admin', meta: { roles: ['ADMIN'] } }))).resolves.toBe('/merchant')
  })

  it('sends users to the session-unavailable page on network failures without clearing credentials', async () => {
    setLogin('CUSTOMER')
    vi.mocked(authApi.me).mockRejectedValue({ isNetworkError: true, message: '网络异常' })
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard(route({ path: '/orders', meta: { roles: ['CUSTOMER'] } }))).resolves.toEqual({
      path: '/session-unavailable',
      query: { redirect: '/orders?x=1', message: '网络暂时不可用，登录状态尚未校验' }
    })
    expect(localStorage.getItem(TOKEN_KEY)).toBe('token-1')
  })

  it('treats an unknown role as an invalid credential', async () => {
    setLogin('CUSTOMER')
    vi.mocked(authApi.me).mockResolvedValue({ id: 1, username: 'u', role: 'GHOST' as never })
    const guard = createAuthGuard({ push: vi.fn() } as unknown as Router)
    await expect(guard(route({ path: '/orders', meta: { roles: ['CUSTOMER'] } }))).resolves.toEqual({
      path: '/login',
      query: { redirect: '/orders?x=1' }
    })
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull()
    void pinia
  })
})
