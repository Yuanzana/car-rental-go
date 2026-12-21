/** 从 catch (e) 的 unknown 里安全取出可展示的错误文案 */
export function errorMessage(e: unknown, fallback = '请求失败'): string {
  if (e && typeof e === 'object' && 'message' in e) {
    const message = (e as { message?: unknown }).message
    if (typeof message === 'string' && message) return message
  }
  if (typeof e === 'string' && e) return e
  return fallback
}
