<template>
  <span v-if="false" />
</template>

<script setup lang="ts">
import { ElMessage, ElMessageBox } from 'element-plus'
import { orderApi } from '../../api/modules/order'
import {
  clearPending,
  isRetryableError,
  pendingRequest
} from '../../composables/useIdempotency'
import type { OrderListItem } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { pendingScope } from '../../utils/orderPending'

const props = defineProps<{ reload: () => Promise<void> }>()
const canceling = defineModel<string>('canceling', { default: '' })

/** 取消确认（ElMessageBox）+ 幂等提交 */
async function cancel(row: OrderListItem): Promise<void> {
  if (canceling.value) return
  const orderNo = row.orderNo
  const scope = pendingScope(orderNo, 'cancel')
  canceling.value = orderNo
  const pending = pendingRequest(scope, 'reason=user-cancel', `取消订单 ${orderNo}`, { orderNo })
  if (pending.blocked) {
    canceling.value = ''
    ElMessage.warning(`订单还有一笔「${pending.pending?.label || '取消'}」结果待确认，请先刷新订单核对`)
    return
  }
  const key = pending.key
  try {
    await ElMessageBox.confirm(`确认取消订单 ${orderNo}？已支付订单将原路退款并解冻押金。`, '提示', { type: 'warning' })
  } catch {
    clearPending(scope, key)
    if (canceling.value === orderNo) canceling.value = ''
    return
  }
  try {
    await orderApi.cancel(orderNo, { reason: '用户取消' }, key)
    clearPending(scope, key)
    ElMessage.success('已取消')
    await props.reload()
  } catch (e) {
    if (!isRetryableError(e)) clearPending(scope, key)
    if (isRetryableError(e)) {
      ElMessage.error('取消结果待确认，正在刷新订单，请稍后核对状态')
      await props.reload()
    } else {
      ElMessage.error(errorMessage(e))
    }
  } finally {
    if (canceling.value === orderNo) canceling.value = ''
  }
}

defineExpose({ cancel })
</script>
