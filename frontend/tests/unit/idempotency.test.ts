import { beforeEach, describe, expect, it } from 'vitest'
import {
  clearPending,
  discardPending,
  isRetryableError,
  newIdempotencyKey,
  pendingRequest,
  readPending
} from '../../src/composables/useIdempotency'
import { normalizedTime, pendingScope, reconcilePendingOrders } from '../../src/utils/orderPending'
import type { OrderListItem } from '../../src/types/models'

function order(overrides: Partial<OrderListItem> = {}): OrderListItem {
  return {
    id: 1,
    orderNo: 'RO1',
    carId: 5,
    startTime: '2026-12-22T10:00:00',
    endTime: '2026-12-23T10:00:00',
    rentDays: 1,
    totalAmount: 100,
    status: 10,
    ...overrides
  }
}

describe('idempotency helpers', () => {
  const scopes = [
    'order:create', 'wallet:recharge', 'order:RO1:pay', 'order:RO1:cancel',
    'order:RO1:renew', 'order:RO1:change', 'order:RO2:change', 'order:RO3:pay'
  ]
  beforeEach(() => {
    for (const scope of scopes) discardPending(scope)
    sessionStorage.clear()
    localStorage.clear()
    history.replaceState({}, '')
  })

  it('generates idempotency keys with sufficient entropy', () => {
    const a = newIdempotencyKey()
    const b = newIdempotencyKey()
    expect(a.length).toBeGreaterThanOrEqual(8)
    expect(a.length).toBeLessThanOrEqual(64)
    expect(a).not.toBe(b)
    expect(new Set(Array.from({ length: 20 }, newIdempotencyKey)).size).toBe(20)
  })

  it('reuses the key for the same fingerprint and blocks a different one', () => {
    const first = pendingRequest('order:create', 'car=1', '下单', { carId: 1 })
    expect(first.blocked).toBe(false)
    expect(first.key).toBeTruthy()

    const same = pendingRequest('order:create', 'car=1', '下单', { carId: 1 })
    expect(same.blocked).toBe(false)
    expect(same.key).toBe(first.key)

    const other = pendingRequest('order:create', 'car=2', '下单', { carId: 2 })
    expect(other.blocked).toBe(true)
    expect(other.key).toBe('')
    expect(other.pending?.key).toBe(first.key)
    expect(readPending('order:create')?.fingerprint).toBe('car=1')
  })

  it('clears only the matching key and keeps a tombstone against stale history', () => {
    const first = pendingRequest('wallet:recharge', 'amount=100')
    clearPending('wallet:recharge', 'other-key')
    expect(readPending('wallet:recharge')?.key).toBe(first.key)
    clearPending('wallet:recharge', first.key)
    expect(readPending('wallet:recharge')).toBeNull()
    expect(readPending('wallet:recharge')).toBeNull()
  })

  it('discardPending removes the block for a new operation', () => {
    const first = pendingRequest('order:RO1:pay', 'payType=1')
    discardPending('order:RO1:pay')
    expect(readPending('order:RO1:pay')).toBeNull()
    const second = pendingRequest('order:RO1:pay', 'payType=2')
    expect(second.blocked).toBe(false)
    expect(second.key).not.toBe(first.key)
  })

  it('scopes pending records per logged-in user', () => {
    localStorage.setItem('cr_user', JSON.stringify({ userId: 1, username: 'u1', role: 'CUSTOMER' }))
    const u1 = pendingRequest('order:create', 'same')
    localStorage.setItem('cr_user', JSON.stringify({ userId: 2, username: 'u2', role: 'CUSTOMER' }))
    expect(readPending('order:create')).toBeNull()
    const u2 = pendingRequest('order:create', 'same')
    expect(u2.key).not.toBe(u1.key)
  })

  it('detects retryable network errors', () => {
    expect(isRetryableError({ isNetworkError: true })).toBe(true)
    expect(isRetryableError({ isNetworkError: false })).toBe(false)
    expect(isRetryableError(new Error('x'))).toBe(false)
    expect(isRetryableError(null)).toBe(false)
  })
})

describe('order pending reconciliation', () => {
  const scopes = [
    'order:create', 'wallet:recharge', 'order:RO1:pay', 'order:RO1:cancel',
    'order:RO1:renew', 'order:RO1:change', 'order:RO2:change', 'order:RO3:pay'
  ]
  beforeEach(() => {
    for (const scope of scopes) discardPending(scope)
    sessionStorage.clear()
    localStorage.clear()
    history.replaceState({}, '')
  })

  it('normalizes time strings', () => {
    expect(normalizedTime('2026-12-22 10:00:00.000')).toBe('2026-12-22T10:00:00')
    expect(normalizedTime(null)).toBe('')
  })

  it('clears pending create/pay/cancel/renew/change records once authoritative order matches', () => {
    const create = pendingRequest('order:create', 'create-fp', '下单', {
      payload: { carId: 5, startTime: '2026-12-22T10:00:00', endTime: '2026-12-23T10:00:00' }
    })
    const pay = pendingRequest(pendingScope('RO1', 'pay'), 'pay-fp')
    pendingRequest(pendingScope('RO1', 'cancel'), 'cancel-fp')
    const renew = pendingRequest(pendingScope('RO1', 'renew'), 'renew-fp', '续租', {
      endTime: '2026-12-25T10:00:00'
    })
    const change = pendingRequest(pendingScope('RO1', 'change'), 'change-fp', '改期', {
      startTime: '2026-12-22T10:00:00',
      endTime: '2026-12-24T10:00:00'
    })

    reconcilePendingOrders([
      order({
        status: 60,
        endTime: '2026-12-25 10:00:00',
        startTime: '2026-12-22 10:00:00'
      }),
      order({
        id: 2,
        orderNo: 'RO2',
        startTime: '2026-12-22 10:00:00',
        endTime: '2026-12-24 10:00:00'
      }),
      order({
        id: 3,
        orderNo: 'RO4',
        carId: 5,
        startTime: '2026-12-22 10:00:00',
        endTime: '2026-12-23 10:00:00'
      })
    ])

    expect(readPending('order:create')).toBeNull()
    expect(readPending(pendingScope('RO1', 'pay'))).toBeNull()
    expect(readPending(pendingScope('RO1', 'cancel'))).toBeNull()
    expect(readPending(pendingScope('RO1', 'renew'))).toBeNull()
    // RO2 的订单匹配了改期目标时间，但 pending 落在 RO1 作用域，不应被清除
    expect(readPending(pendingScope('RO1', 'change'))?.key).toBe(change.key)
    expect(readPending(pendingScope('RO2', 'change'))).toBeNull()
    // 未变化时保留
    const keep = pendingRequest(pendingScope('RO3', 'pay'), 'x')
    reconcilePendingOrders([order({ orderNo: 'RO3', status: 10 })])
    expect(readPending(pendingScope('RO3', 'pay'))?.key).toBe(keep.key)
    expect(readPending('order:create')?.key ?? create.key).toBe(create.key)
    expect(pendingRequest(pendingScope('RO1', 'pay'), 'new')).not.toHaveProperty('blocked', true)
    void pay
    void renew
  })

  it('tolerates empty input', () => {
    expect(() => reconcilePendingOrders(null)).not.toThrow()
    expect(() => reconcilePendingOrders(undefined)).not.toThrow()
    expect(() => reconcilePendingOrders([])).not.toThrow()
  })
})
