import { ref } from 'vue'
import { defineStore } from 'pinia'
import type { AuthUser, MeData, Role, TokenPayload } from '../types/models'

export const TOKEN_KEY = 'cr_token'
export const USER_KEY = 'cr_user'

/** 从 localStorage 读取用户信息（不依赖 Pinia，便于工具与守卫使用） */
export function readStoredUser(): AuthUser | null {
  try {
    const raw = localStorage.getItem(USER_KEY)
    const parsed: unknown = raw ? JSON.parse(raw) : null
    if (!parsed || typeof parsed !== 'object') return null
    return parsed as AuthUser
  } catch {
    return null
  }
}

export function readStoredToken(): string {
  try {
    return localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function roleHome(role?: Role | string | null): string {
  if (role === 'ADMIN') return '/admin'
  if (role === 'MERCHANT') return '/merchant'
  return '/'
}

/**
 * 登录状态：token 与当前用户。
 * localStorage 键 cr_token / cr_user 保持不变（8088 与 8090 同源不同端口，按源隔离）。
 */
export const useAuthStore = defineStore('auth', () => {
  const currentUser = ref<AuthUser | null>(readStoredUser())

  const getToken = () => readStoredToken()
  const isLoggedIn = () => !!getToken()
  const getUser = () => readStoredUser()

  /** 登录 / 注册成功后保存凭证 */
  function saveLogin(data: TokenPayload) {
    const user: AuthUser = {
      userId: data.userId,
      username: data.username,
      nickname: data.nickname ?? '',
      role: data.role
    }
    try {
      localStorage.setItem(TOKEN_KEY, data.token)
      localStorage.setItem(USER_KEY, JSON.stringify(user))
    } catch {
      /* 隐私模式/配额耗尽等导致 localStorage 不可写时不让登录流程崩溃 */
    }
    currentUser.value = user
  }

  function clearLogin() {
    try {
      localStorage.removeItem(TOKEN_KEY)
      localStorage.removeItem(USER_KEY)
    } catch {
      /* localStorage 不可用时仍清空内存态 */
    }
    currentUser.value = null
  }

  /**
   * 以服务端返回的用户信息为准刷新本地登录态（路由守卫调用 /api/auth/me 后使用）。
   * 同时兼容 id / userId 两种主键字段，只保留本地需要的字段。
   */
  function updateCurrentUser(data: MeData | null | undefined): AuthUser | null {
    if (!data || !data.role) return null
    const old = readStoredUser() || ({} as Partial<AuthUser>)
    const user: AuthUser = {
      userId: data.userId ?? data.id ?? old.userId ?? null,
      username: data.username ?? old.username ?? '',
      nickname: data.nickname ?? old.nickname ?? '',
      role: data.role
    }
    try {
      localStorage.setItem(USER_KEY, JSON.stringify(user))
    } catch {
      /* localStorage 不可写时仍更新内存态 */
    }
    currentUser.value = user
    return user
  }

  return {
    currentUser,
    getToken,
    isLoggedIn,
    getUser,
    saveLogin,
    clearLogin,
    updateCurrentUser
  }
})
