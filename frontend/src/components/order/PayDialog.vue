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
const paying = defineModel<string>('paying', { default: '' })

/** 支付确认（ElMessageBox）+ 幂等提交；界面与原页面一致，逻辑收在独立组件 */
async function pay(row: OrderListItem): Promise<void> {
  if (paying.value) return
  const orderNo = row.orderNo
  const scope = pendingScope(orderNo, 'pay')
  paying.value = orderNo
  const pending = pendingRequest(scope, 'payType=1', `支付订单 ${orderNo}`, { orderNo })
  if (pending.blocked) {
    paying.value = ''
    ElMessage.warning(`订单还有一笔「${pending.pending?.label || '支付'}」结果待确认，请先刷新订单核对`)
    return
  }
  const key = pending.key
  try {
    await ElMessageBox.confirm(
      `确认支付订单 ${row.orderNo}？应付 ¥${row.totalAmount}，另需冻结押金 ¥${row.depositAmount}（还车后解冻）。`,
      '确认支付',
      { confirmButtonText: '确认支付', cancelButtonText: '暂不支付', type: 'warning' }
    )
  } catch {
    clearPending(scope, key)
    if (paying.value === orderNo) paying.value = ''
    return
  }
  try {
    await orderApi.pay(orderNo, { payType: 1 }, key)
    clearPending(scope, key)
    ElMessage.success('支付成功')
    await props.reload()
  } catch (e) {
    if (!isRetryableError(e)) clearPending(scope, key)
    if (isRetryableError(e)) {
      // 结果未知：拉一次权威订单。若已支付成功则对账清除 pending；未变化则保留同一 key 供安全重试
      ElMessage.error('支付结果待确认，正在刷新订单，请稍后核对状态')
      await props.reload()
    } else {
      ElMessage.error(errorMessage(e))
    }
  } finally {
    if (paying.value === orderNo) paying.value = ''
  }
}

defineExpose({ pay })
</script>
