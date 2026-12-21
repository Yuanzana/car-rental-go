// 金额 / 日期 / 文本格式化：页面展示格式与旧前端保持一致

type Stringish = string | number | null | undefined

/** 金额两位小数（不参与计算的展示场景）；空值按 0 处理，与原页面 `Number(v || 0).toFixed(2)` 一致 */
export function formatMoney(value: Stringish, fallback = '0.00'): string {
  if (value === null || value === undefined || value === '') return fallback
  const n = Number(value)
  return Number.isFinite(n) ? n.toFixed(2) : fallback
}

/** 原始金额展示：空值返回 fallback，否则原样转字符串（后端已返回两位小数的数字） */
export function displayMoney(value: Stringish, fallback = '0.00'): string {
  if (value === null || value === undefined || value === '') return fallback
  return String(value)
}

/** ISO 本地时间转展示文本：yyyy-MM-dd HH:mm:ss（截断到 19 位） */
export function formatDateTime(value: Stringish, fallback = ''): string {
  if (!value) return fallback
  return String(value).replace('T', ' ').slice(0, 19)
}

/** yyyy-MM-dd HH:mm（截断到 16 位） */
export function formatDateTimeMinute(value: Stringish, fallback = '—'): string {
  if (!value) return fallback
  return String(value).replace('T', ' ').slice(0, 16)
}

/** MM-dd HH:mm（原订单/后台列表的 short 格式，slice(5, 16)） */
export function formatShortDateTime(value: Stringish, fallback = ''): string {
  if (!value) return fallback
  return String(value).replace('T', ' ').slice(5, 16)
}

/** yyyy-MM-dd */
export function formatDate(value: Stringish, fallback = ''): string {
  if (!value) return fallback
  return String(value).replace('T', ' ').slice(0, 10)
}

/** 数字保留两位小数（用于金额计算展示） */
export function formatAmount(value: Stringish): string {
  return Number(value || 0).toFixed(2)
}

/** 百分比文本（0.93 → 93.0%），digits 默认 1 */
export function formatPercent(value: Stringish, digits = 1): string {
  const n = Number(value)
  if (!Number.isFinite(n)) return '—'
  return `${(n * 100).toFixed(digits)}%`
}

/** 毫秒耗时文本 */
export function formatMs(value: Stringish, fallback = '—'): string {
  if (value === null || value === undefined || value === '') return fallback
  const n = Number(value)
  if (!Number.isFinite(n)) return fallback
  return n >= 1000 ? `${(n / 1000).toFixed(2)} s` : `${Math.round(n)} ms`
}

/** 文件大小文本：B / KB / MB */
export function formatFileSize(bytes: number | null | undefined): string {
  const n = Number(bytes)
  if (!Number.isFinite(n) || n < 0) return '—'
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(2)} MB`
}
