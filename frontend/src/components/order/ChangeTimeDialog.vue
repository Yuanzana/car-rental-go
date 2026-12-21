<template>
<el-dialog v-model="changeVisible" title="订单改期" width="420px">
      <el-alert v-if="changePending" type="warning" :closable="false" show-icon class="pending-alert">
        <template #title>
          <div class="pending-title">
            <span>上一笔「{{ changePending.label || '改期' }}」结果待确认。请先刷新订单核对；确认未生效后可放弃旧记录。</span>
            <el-button link type="primary" :disabled="changing" @click="discardChangePending">已核对，放弃该记录</el-button>
          </div>
        </template>
      </el-alert>
      <el-form label-width="90px">
        <el-form-item label="当前租期">{{ short(changeOrder?.startTime) }} ~ {{ short(changeOrder?.endTime) }}</el-form-item>
        <el-form-item label="新租期（10:00 取车 / 10:00 还车）">
          <el-date-picker v-model="changeRange" type="daterange" value-format="YYYY-MM-DD"
                          start-placeholder="取车日期" end-placeholder="还车日期" :disabled="changing"
                          style="width: 100%" />
        </el-form-item>
        <el-alert type="info" :closable="false" title="改期后的取车、还车时间固定为 10:00；改期会释放原档期并重新占位，金额按当前租金重算" />
      </el-form>
      <template #footer>
        <el-button :disabled="changing" @click="changeVisible = false">取消</el-button>
        <el-button type="primary" :loading="changing" :disabled="changing" @click="submitChange">确认改期</el-button>
      </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { orderApi } from '../../api/modules/order'
import {
  clearPending,
  discardPending,
  isRetryableError,
  pendingRequest,
  readPending,
  type PendingRequest
} from '../../composables/useIdempotency'
import type { OrderListItem } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatShortDateTime } from '../../utils/format'
import { pendingScope } from '../../utils/orderPending'

const props = defineProps<{ reload: () => Promise<void> }>()

const changeVisible = ref(false)
const changeOrder = ref<OrderListItem | null>(null)
const changeRange = ref<string[]>([])
const changing = ref(false)
const changePending = ref<PendingRequest | null>(null)
let changeToken = 0

const short = (v?: string | null) => formatShortDateTime(v, '')

function open(row: OrderListItem) {
  changeToken += 1
  changing.value = false
  changeOrder.value = row
  changePending.value = readPending(pendingScope(row.orderNo, 'change'))
  changeRange.value = [String(row.startTime).slice(0, 10), String(row.endTime).slice(0, 10)]
  changeVisible.value = true
}

async function submitChange() {
  if (changing.value || !changeVisible.value) return
  const token = changeToken
  if (!changeRange.value || changeRange.value.length !== 2 || !changeRange.value[0] || !changeRange.value[1]) {
    ElMessage.warning('请选择新租期')
    return
  }
  if (changeRange.value[0] > changeRange.value[1]) {
    ElMessage.warning('还车日期不能早于取车日期')
    return
  }
  const orderNo = changeOrder.value?.orderNo
  if (!orderNo) return
  // 同一用户意图（订单 + 新旧日期一致）并发/重试复用同一幂等键；参数变化即换新键
  const p = { orderNo, startDate: changeRange.value[0], endDate: changeRange.value[1] }
  const scope = pendingScope(orderNo, 'change')
  const startTime = `${p.startDate}T10:00:00`
  const endTime = `${p.endDate}T10:00:00`
  const pending = pendingRequest(scope, `${startTime}|${endTime}`, `改期至 ${p.startDate} ~ ${p.endDate}`, { startTime, endTime })
  if (pending.blocked) {
    changePending.value = pending.pending || readPending(scope)
    ElMessage.warning(`该订单有一笔「${pending.pending?.label || '改期'}」结果待确认，请先刷新订单核对，不要发起新的改期`)
    return
  }
  const key = pending.key
  changing.value = true
  try {
    await orderApi.changeTime(p.orderNo, { startTime, endTime }, key)
    clearPending(scope, key)
    if (token === changeToken && changeOrder.value?.orderNo === p.orderNo) {
      ElMessage.success('改期成功，金额已重算')
      changeVisible.value = false
    } else {
      ElMessage.info('上一笔改期已成功，请核对订单列表')
    }
    await props.reload()
  } catch (e) {
    // 网络异常/超时：保留同一个 key，同订单同日期重试时复用避免重复改期；明确业务拒绝后换新 key
    if (!isRetryableError(e)) clearPending(scope, key)
    if (token === changeToken) {
      if (isRetryableError(e)) {
        ElMessage.error('改期结果待确认，正在刷新订单，请稍后核对状态')
      } else {
        ElMessage.error(errorMessage(e))
      }
    }
    if (isRetryableError(e)) {
      await props.reload()
    }
  } finally {
    if (token === changeToken) changing.value = false
    syncPending()
  }
}

async function discardChangePending() {
  const orderNo = changeOrder.value?.orderNo
  if (!orderNo || changing.value || !changePending.value) return
  try {
    await ElMessageBox.confirm(
      '请先刷新订单核对租期和金额：若改期其实已成功，界面上的取还车日期应已变为目标日期。放弃后旧请求不再用于安全重试，若原请求其实已生效，重新提交可能重复扣款。',
      '已核对上一笔改期结果？',
      { confirmButtonText: '已核对，放弃记录', cancelButtonText: '返回核对', type: 'warning' }
    )
  } catch {
    return
  }
  discardPending(pendingScope(orderNo, 'change'))
  changePending.value = null
  ElMessage.success('已解除待确认改期记录，可重新发起改期')
  await props.reload()
}

/** 弹窗里的待确认记录只读当前订单对应的作用域；刷新订单、submit 收尾后重新同步。 */
function syncPending() {
  const changeNo = changeOrder.value?.orderNo
  changePending.value = changeNo ? readPending(pendingScope(changeNo, 'change')) : null
}

// 改期弹窗关闭/重开时作废在途提交；旧响应不得关闭或污染新的改期弹窗。
watch(changeVisible, (visible) => {
  if (!visible) {
    changeToken += 1
    changing.value = false
  }
})

defineExpose({ open, syncPending })
</script>

<style scoped>
.pending-alert {
  margin-bottom: 14px;
}
.pending-title {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  line-height: 1.6;
}
</style>
