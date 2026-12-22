import type { RouteLocationNormalized, RouteLocationRaw, Router } from 'vue-router'
import { authApi } from '../api/modules/auth'
import { setAuthRedirectTarget } from '../api/client'
import { pinia } from '../stores'
import { readStoredToken, readStoredUser, roleHome, useAuthStore } from '../stores/auth'
import { loginPromptHosted, requireLogin } from '../composables/useLoginPrompt'

type GuardResult = true | false | string | RouteLocationRaw | undefined

/**
 * 路由守卫（语义与旧 router.js 一致）：
 * - 本地有 token 却没有完整用户信息 → 视为残缺凭证，清掉；
 * - 未登录访问需登录页面：门户内原地弹登录提醒，其它情况跳 /login?redirect=…；
 * - 带 meta.roles 的路由每次导航都调 /api/auth/me，以服务端角色为准；
 * - 校验登录态遇到 401 → 清凭证回登录页；超时/断网/5xx → 不清凭证，进待确认页并保留目标地址。
 */
export function createAuthGuard(router: Router) {
  const ROLE_HOME: Record<string, string | undefined> = { ADMIN: '/admin', MERCHANT: '/merchant', CUSTOMER: '/' }

  return async function authGuard(to: RouteLocationNormalized): Promise<GuardResult> {
    let token = readStoredToken()
    let user = readStoredUser()
    const authStore = useAuthStore(pinia)

    // fail-closed：有 token 却没有完整用户信息时，不再信任这份残缺凭证
    if (token && (!user || !user.role)) {
      authStore.clearLogin()
      token = ''
      user = null
    }

    if (to.path === '/login' && token && user) return roleHome(user.role)

    if (!token) {
      if (to.meta.public) return true
      // 站内点击：留在当前页，弹出登录提醒；登录成功后接着进入刚才点的页面
      if (loginPromptHosted()) {
        requireLogin(to.meta.login || `使用「${to.meta.title}」`).then((ok) => {
          if (ok) router.push(to.fullPath)
        })
        return false
      }
      // 当前页面放不了登录提醒（直接输入地址、刷新，或人在登录页）：去登录页，登录后回到目标页
      return { path: '/login', query: { redirect: to.fullPath } }
    }

    // 有 token 且本地有用户：公共页面（首页/租车/车辆详情）只要本地角色满足路由角色约束
    // 就不再每次导航都请求 /api/auth/me；受保护页面仍以服务端 role 为准，不信任 localStorage 可被改写的 role。
    if (!to.meta.roles) return true
    if (to.meta.public && user && to.meta.roles.includes(user.role)) return true
    let me
    try {
      // 若校验登录态本身返回 401，api/client 会把这次导航的目标完整地址带到登录页。
      setAuthRedirectTarget(to.fullPath)
      me = await authApi.me()
    } catch (e) {
      // 401 已由 api/client 清理凭证并跳转登录；这里不继续进入受保护页面
      if (!readStoredToken()) return false
      if (to.meta.public) return true
      // 超时、断网、5xx 等只是“暂时无法校验登录态”，不能销毁仍然有效的凭证；
      // 进入公共的待确认页，保留原目标地址供用户重试。
      const err = e as { isNetworkError?: boolean; message?: string } | null
      return {
        path: '/session-unavailable',
        query: {
          redirect: to.fullPath,
          message: err?.isNetworkError ? '网络暂时不可用，登录状态尚未校验' : (err?.message || '暂时无法校验登录状态')
        }
      }
    } finally {
      setAuthRedirectTarget('')
    }

    const fresh = authStore.updateCurrentUser(me || {})
    if (!fresh || !fresh.role) {
      authStore.clearLogin()
      if (to.meta.public) return { path: '/login', query: { redirect: to.fullPath } }
      return { path: '/login', query: { redirect: to.fullPath } }
    }
    if (!to.meta.roles.includes(fresh.role)) {
      const home = ROLE_HOME[fresh.role]
      if (!home) {
        // 未知角色：视为无权限凭证，避免在 '/' 等路由之间循环重定向
        authStore.clearLogin()
        return { path: '/login', query: { redirect: to.fullPath } }
      }
      if (home === to.path) {
        // 理论上不会出现（角色与路由匹配），防御性放行前再次确认
        return to.path === '/' ? { path: '/login' } : true
      }
      return home
    }
    return true
  }
}
