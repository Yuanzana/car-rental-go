import { request } from '../client'
import type { LoginReq, MeData, RegisterReq, TokenPayload } from '../../types/models'

export const authApi = {
  login: (body: LoginReq) => request<TokenPayload>('/api/auth/login', { method: 'POST', body }),
  register: (body: RegisterReq) => request<TokenPayload>('/api/auth/register', { method: 'POST', body }),
  me: () => request<MeData>('/api/auth/me'),
  logout: () => request<void>('/api/auth/logout', { method: 'POST' })
}
