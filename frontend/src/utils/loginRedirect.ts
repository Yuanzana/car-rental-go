import type { Role } from '../types/enums'
import { roleHome } from '../stores/auth'

/**
 * 登录后去哪：redirect 只接受站内路径，避免登录链接被用来跳到外部站点；
 * 登录页与“登录状态待确认”页不能作为回跳目标，避免循环跳转。
 */
export function backTo(redirect: unknown, role: Role): string {
  if (
    typeof redirect === 'string' &&
    /^\/(?![/\\])/.test(redirect) &&
    !redirect.startsWith('/login') &&
    !redirect.startsWith('/session-unavailable')
  ) {
    return redirect
  }
  return roleHome(role)
}
