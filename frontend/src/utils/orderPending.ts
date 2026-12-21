import { clearPending, readPending } from '../composables/useIdempotency'
import type { OrderListItem } from '../types/models'

export const pendingScope = (orderNo: string, op: string) => `order:${orderNo}:${op}`

export const normalizedTime = (v?: string | null) => (v ? String(v).replace(' ', 'T').slice(0, 19) : '')

/**
 * 页面重新拉取到权威订单后，核对上一轮结果未知的幂等操作：
 * 订单/时间已经达到目标状态 => 清除待确认记录；仍未变化则保留 key 供安全重试。
 */
export function reconcilePendingOrders(rows: OrderListItem[] | null | undefined) {
  if (!Array.isArray(rows)) return
  const created = readPending('order:create')
  const createdPayload = (created?.details as { payload?: { carId?: number | string; startTime?: string; endTime?: string } } | undefined)?.payload
  if (created && createdPayload && rows.some((o) => String(o.carId) === String(createdPayload.carId)
    && normalizedTime(o.startTime) === normalizedTime(createdPayload.startTime)
    && normalizedTime(o.endTime) === normalizedTime(createdPayload.endTime))) {
    clearPending('order:create', created.key)
  }
  for (const o of rows) {
    if (!o?.orderNo) continue
    let pending = readPending(pendingScope(o.orderNo, 'pay'))
    if (pending && o.status !== 10) clearPending(pendingScope(o.orderNo, 'pay'), pending.key)
    pending = readPending(pendingScope(o.orderNo, 'cancel'))
    if (pending && [60, 70, 80].includes(o.status)) clearPending(pendingScope(o.orderNo, 'cancel'), pending.key)
    pending = readPending(pendingScope(o.orderNo, 'renew'))
    const renewDetails = pending?.details as { endTime?: string } | undefined
    if (renewDetails?.endTime && normalizedTime(o.endTime) >= normalizedTime(renewDetails.endTime)) {
      clearPending(pendingScope(o.orderNo, 'renew'), pending!.key)
    }
    pending = readPending(pendingScope(o.orderNo, 'change'))
    const changeDetails = pending?.details as { startTime?: string; endTime?: string } | undefined
    if (changeDetails?.startTime && normalizedTime(o.startTime) === normalizedTime(changeDetails.startTime)
      && normalizedTime(o.endTime) === normalizedTime(changeDetails.endTime)) {
      clearPending(pendingScope(o.orderNo, 'change'), pending!.key)
    }
  }
}
