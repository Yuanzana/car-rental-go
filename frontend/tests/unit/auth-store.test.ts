import { beforeEach, describe, expect, it } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import {
  readStoredToken,
  readStoredUser,
  roleHome,
  TOKEN_KEY,
  USER_KEY,
  useAuthStore
} from '../../src/stores/auth'

describe('auth store', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
  })

  it('saves and reads login credentials', () => {
    const auth = useAuthStore()
    expect(auth.isLoggedIn()).toBe(false)
    auth.saveLogin({
      token: 'jwt-token',
      userId: 7,
      username: 'alice',
      nickname: '小爱',
      role: 'CUSTOMER'
    })
    expect(localStorage.getItem(TOKEN_KEY)).toBe('jwt-token')
    expect(readStoredToken()).toBe('jwt-token')
    expect(readStoredUser()).toEqual({ userId: 7, username: 'alice', nickname: '小爱', role: 'CUSTOMER' })
    expect(auth.currentUser?.role).toBe('CUSTOMER')
    expect(auth.isLoggedIn()).toBe(true)
  })

  it('handles missing nickname and clears login', () => {
    const auth = useAuthStore()
    auth.saveLogin({ token: 't', userId: '9', username: 'bob', role: 'MERCHANT' })
    expect(readStoredUser()?.nickname).toBe('')
    auth.clearLogin()
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull()
    expect(localStorage.getItem(USER_KEY)).toBeNull()
    expect(auth.currentUser).toBeNull()
    expect(auth.isLoggedIn()).toBe(false)
  })

  it('updates current user from /api/auth/me while preserving local fields', () => {
    const auth = useAuthStore()
    auth.saveLogin({ token: 't', userId: 1, username: 'old', nickname: '旧昵称', role: 'CUSTOMER' })
    const updated = auth.updateCurrentUser({ id: 10, username: 'new', role: 'MERCHANT' })
    expect(updated).toEqual({ userId: 10, username: 'new', nickname: '旧昵称', role: 'MERCHANT' })
    expect(readStoredUser()?.role).toBe('MERCHANT')
    expect(auth.updateCurrentUser({ username: 'x' })).toBeNull()
    expect(auth.updateCurrentUser(null)).toBeNull()
  })

  it('reads corrupted local storage as null', () => {
    localStorage.setItem(USER_KEY, '{bad json')
    expect(readStoredUser()).toBeNull()
  })

  it('maps roles to home pages', () => {
    expect(roleHome('ADMIN')).toBe('/admin')
    expect(roleHome('MERCHANT')).toBe('/merchant')
    expect(roleHome('CUSTOMER')).toBe('/')
    expect(roleHome(undefined)).toBe('/')
  })
})
