/**
 * 幂等键工具：用于钱包充值/提现、订单下单/支付/取消/改期/续租等“同一用户意图重试不得重复生效”的接口。
 * 后端要求 HTTP 头 Idempotency-Key，长度 8–64；同 key 重试返回首次处理结果。
 * 逻辑由原 utils/idempotency.js 原样迁移并类型化。
 */

const PENDING_PREFIX = 'cr_pending_v1:'
// 待确认操作 24 小时后自动失效，避免一次未知结果永久阻塞后续操作。
const PENDING_TTL_MS = 24 * 60 * 60 * 1000
// sessionStorage 被禁用（隐私模式、部分内嵌 WebView）时的同标签页兜底。
const memoryPending = new Map<string, PendingRequest>()
// 已确认完成/放弃的幂等键墓碑。旧浏览历史条目上的 history.state 可能仍留着 pending；
// 墓碑保证退回到该条目、甚至刷新后也不会让它复活并再次提示成功。
const memoryCleared = new Set<string>()
const CLEARED_PREFIX = 'cr_pending_cleared_v1:'
// history.state 是 sessionStorage 不可用时的“刷新仍保留”兜底：只存在当前浏览历史条目上，
// 与 sessionStorage 一样按标签页隔离；Vue Router 的 state 字段原样保留，只合并我们的命名空间。
const HISTORY_STATE_KEY = '__crPendingV1'

export interface PendingRequest {
  key: string
  fingerprint: string
  label: string
  createdAt: number
  details?: unknown
}

export interface PendingResult {
  key: string
  blocked: boolean
  pending?: PendingRequest | null
}

type HistoryState = Record<string, unknown> & { __crPendingV1?: Record<string, PendingRequest> }

/** 生成幂等键：优先 crypto.randomUUID()（36 位），非安全上下文（如 HTTP 内网 IP）退回随机字节+时间戳（≥40 位） */
export function newIdempotencyKey(): string {
  const c = globalThis.crypto
  if (c && typeof c.randomUUID === 'function') {
    try {
      return c.randomUUID()
    } catch {
      /* 非安全上下文下 randomUUID 可能抛错，继续走随机字节兜底 */
    }
  }
  const bytes = new Uint8Array(16)
  if (c && typeof c.getRandomValues === 'function') {
    c.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i += 1) bytes[i] = Math.floor(Math.random() * 256)
  }
  let hex = ''
  for (const b of bytes) hex += b.toString(16).padStart(2, '0')
  return `${Date.now().toString(36)}-${hex}`
}

/** 仅网络异常/超时（请求结果未知）保留幂等键供重试；明确业务拒绝、鉴权失效等一律清除 */
export function isRetryableError(e: unknown): boolean {
  return !!(e && typeof e === 'object' && (e as { isNetworkError?: unknown }).isNetworkError === true)
}

/** 按登录用户隔离的待确认操作作用域（退出/换账号后不会复用上一位用户的 key） */
function pendingKey(scope: string): string {
  let userId: string | number = 'anonymous'
  try {
    const raw = localStorage.getItem('cr_user')
    const user: unknown = raw ? JSON.parse(raw) : null
    if (user && typeof user === 'object') {
      const id = (user as { userId?: string | number | null }).userId
      userId = id ?? 'anonymous'
    }
  } catch {
    /* localStorage 不可用时仍退回会话内存中的 sessionStorage */
  }
  return `${PENDING_PREFIX}${userId}:${scope}`
}

function isUsablePending(value: unknown): value is PendingRequest {
  if (!value || typeof value !== 'object') return false
  const v = value as Partial<PendingRequest>
  return !!(v.key && v.fingerprint && typeof v.createdAt === 'number'
    && Date.now() - v.createdAt < PENDING_TTL_MS)
}

function clearedMarkerKey(storageKey: string, key: string): string {
  return `${CLEARED_PREFIX}${storageKey}:${key}`
}

function isCleared(storageKey: string, key: string): boolean {
  const marker = clearedMarkerKey(storageKey, key)
  if (memoryCleared.has(marker)) return true
  try {
    const raw = sessionStorage.getItem(marker)
    if (!raw) return false
    if (Date.now() - Number(raw) < PENDING_TTL_MS) return true
    sessionStorage.removeItem(marker)
  } catch {
    /* 存储不可用时仍由内存墓碑拦截当前标签页内的旧条目 */
  }
  return false
}

function markCleared(storageKey: string, key: string) {
  const marker = clearedMarkerKey(storageKey, key)
  memoryCleared.add(marker)
  try {
    sessionStorage.setItem(marker, String(Date.now()))
  } catch {
    /* ignore */
  }
}

function historyPendingMap(): Record<string, PendingRequest> | null {
  try {
    const state = globalThis.history?.state as HistoryState | null | undefined
    const map = state && state[HISTORY_STATE_KEY]
    return map && typeof map === 'object' && !Array.isArray(map) ? map : null
  } catch {
    return null
  }
}

function readHistoryPending(storageKey: string): PendingRequest | undefined {
  return historyPendingMap()?.[storageKey]
}

function writeHistoryPending(storageKey: string, pending: PendingRequest) {
  try {
    const hist = globalThis.history
    if (!hist || typeof hist.replaceState !== 'function') return
    const current: HistoryState = hist.state && typeof hist.state === 'object' ? hist.state : {}
    const map = { ...(historyPendingMap() || {}), [storageKey]: pending }
    hist.replaceState({ ...current, [HISTORY_STATE_KEY]: map }, globalThis.document?.title || '')
  } catch {
    /* 浏览器限制 history.replaceState 时仍由内存/sessionStorage 尽力保留 */
  }
}

function removeHistoryPending(storageKey: string) {
  try {
    const hist = globalThis.history
    if (!hist || typeof hist.replaceState !== 'function') return
    const current = hist.state as HistoryState | null | undefined
    const old = historyPendingMap()
    if (!current || !old || !(storageKey in old)) return
    const map = { ...old }
    delete map[storageKey]
    const next: HistoryState = { ...current }
    if (Object.keys(map).length) next[HISTORY_STATE_KEY] = map
    else delete next[HISTORY_STATE_KEY]
    hist.replaceState(next, globalThis.document?.title || '')
  } catch {
    /* ignore */
  }
}

function dropStoredPending(storageKey: string) {
  memoryPending.delete(storageKey)
  try {
    sessionStorage.removeItem(storageKey)
  } catch {
    /* ignore */
  }
  removeHistoryPending(storageKey)
}

/** 读取待确认操作：{ key, fingerprint, label, createdAt }；损坏、过期或存储不可用当作没有 */
export function readPending(scope: string): PendingRequest | null {
  const storageKey = pendingKey(scope)
  let stored: unknown = null
  let hasStored = false
  try {
    const raw = sessionStorage.getItem(storageKey)
    if (raw) {
      hasStored = true
      stored = JSON.parse(raw)
    }
  } catch {
    /* sessionStorage 不可用/内容损坏时继续读取内存兜底 */
  }
  const fromMemory = memoryPending.get(storageKey)
  const fromHistory = readHistoryPending(storageKey)
  const usableMemory = isUsablePending(fromMemory) && !isCleared(storageKey, fromMemory.key) ? fromMemory : null
  const usableHistory = isUsablePending(fromHistory) && !isCleared(storageKey, fromHistory.key) ? fromHistory : null
  const usableStored = isUsablePending(stored) && !isCleared(storageKey, stored.key) ? stored : null
  // 三份记录都可能是最后一次写入：sessionStorage 限额/隐私限制失败时，历史条目仍可跨刷新。
  // 选择最新且未过期的记录；同一毫秒时优先内存（刚写入）再历史再 session。
  const candidates = [usableMemory, usableHistory, usableStored].filter((x): x is PendingRequest => !!x)
  if (candidates.length) {
    const chosen = candidates.reduce((best, item) => (item.createdAt > best.createdAt ? item : best))
    memoryPending.set(storageKey, chosen)
    return chosen
  }
  if (hasStored || stored || fromMemory || fromHistory) dropStoredPending(storageKey)
  return null
}

/**
 * 取一个用户意图对应的幂等键，并持久化在 sessionStorage：
 * - 同参数重试（网络错误、刷新、关闭重开）复用原 key（sessionStorage 不可用时用 history.state 跨刷新）；
 * - 不同参数/操作在旧结果未确认前返回 blocked，调用方不得覆盖旧 key（避免重复资金/订单动作）；
 * - 结果明确后由调用方 clearPending 释放。
 */
export function pendingRequest(scope: string, fingerprint: string, label = '', details: unknown = null): PendingResult {
  const prior = readPending(scope)
  if (prior) {
    if (prior.fingerprint === fingerprint) return { key: prior.key, blocked: false, pending: prior }
    return { key: '', blocked: true, pending: prior }
  }
  const pending: PendingRequest = { key: newIdempotencyKey(), fingerprint, label, createdAt: Date.now(), details }
  memoryPending.set(pendingKey(scope), pending)
  let storedInSession = false
  try {
    sessionStorage.setItem(pendingKey(scope), JSON.stringify(pending))
    storedInSession = true
  } catch {
    /* 隐私模式/配额用尽时仍由内存与 history.state 兜底 */
  }
  // 仅在 sessionStorage 写入失败时使用 history.state 兜底，避免同一 pending 在多个来源重复保留。
  if (!storedInSession) writeHistoryPending(pendingKey(scope), pending)
  return { key: pending.key, blocked: false, pending }
}

/** 用户已核对余额/流水/订单，明确放弃待确认操作后解除阻塞（不会命中旧结果） */
export function discardPending(scope: string) {
  const storageKey = pendingKey(scope)
  const prior = readPending(scope)
  if (prior) markCleared(storageKey, prior.key)
  dropStoredPending(storageKey)
}

/** 只清除本次请求持有的 pending；旧请求不能清掉后来新操作留下的待确认记录 */
export function clearPending(scope: string, key?: string | null) {
  const storageKey = pendingKey(scope)
  const prior = readPending(scope)
  if (!key) return
  // 即使该键已经不是当前 pending，也要留墓碑，防止旧历史条目把它带回来。
  markCleared(storageKey, key)
  if (prior && prior.key === key) dropStoredPending(storageKey)
}

export function useIdempotency() {
  return {
    newIdempotencyKey,
    isRetryableError,
    readPending,
    pendingRequest,
    discardPending,
    clearPending
  }
}
