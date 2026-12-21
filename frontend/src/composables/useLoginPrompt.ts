import { reactive } from 'vue'
import { readStoredToken } from '../stores/auth'

export const loginPrompt = reactive({ visible: false, action: '' })

let resume: ((ok: boolean) => void) | null = null
// 登录提醒弹窗只在租客门户里渲染（见 LoginPrompt）；其它页面（登录页、控制台）没有它，调用方据此改去登录页
let hosted = false

function finish(ok: boolean) {
  const done = resume
  resume = null
  if (done) done(ok)
}

/**
 * 进入需要登录的操作前调用。
 * 已登录：resolve(true)。未登录：弹出登录提醒，在弹窗里登录成功后 resolve(true)，关闭弹窗 resolve(false)。
 *
 *   if (await requireLogin('预订车辆')) { ...继续原来的操作... }
 */
export function requireLogin(action = ''): Promise<boolean> {
  if (readStoredToken()) return Promise.resolve(true)
  finish(false)
  loginPrompt.action = action
  loginPrompt.visible = true
  return new Promise((resolve) => {
    resume = resolve
  })
}

/** 当前页面是否能显示登录提醒 */
export const loginPromptHosted = (): boolean => hosted

/** 弹窗挂载 / 卸载时由 LoginPrompt 调用 */
export function hostLoginPrompt() {
  hosted = true
}

export function unhostLoginPrompt() {
  hosted = false
  loginPrompt.visible = false
  finish(false)
}

/** 弹窗里登录成功 / 弹窗被关闭，由 LoginPrompt 调用 */
export function loginSucceeded() {
  loginPrompt.visible = false
  finish(true)
}

export function loginDismissed() {
  loginPrompt.visible = false
  finish(false)
}

/** 组合式封装：把宿主状态与待恢复 Promise 收在同一个模块里，页面统一从这里取 */
export function useLoginPrompt() {
  return {
    loginPrompt,
    requireLogin,
    loginPromptHosted,
    hostLoginPrompt,
    unhostLoginPrompt,
    loginSucceeded,
    loginDismissed
  }
}
