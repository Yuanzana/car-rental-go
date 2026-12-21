<template>
<el-dialog v-model="renewVisible" title="续租" width="460px">
      <el-alert v-if="renewPending" type="warning" :closable="false" show-icon class="pending-alert">
        <template #title>
          <div class="pending-title">
            <span>上一笔「{{ renewPending.label || '续租' }}」结果待确认。请先刷新订单核对；确认未生效后可放弃旧记录。</span>
            <el-button link type="primary" :disabled="renewing" @click="discardRenewPending">已核对，放弃该记录</el-button>
          </div>
        </template>
      </el-alert>
      <el-form label-width="90px">
        <el-form-item label="当前还车">{{ fmt(renewOrder?.endTime) }}</el-form-item>
        <el-form-item label="新的还车时间">
          <el-date-picker v-model="renewEnd" type="datetime" value-format="YYYY-MM-DDTHH:mm:ss"
                          :disabled-date="isDisabledDate"
                          :disabled="renewing" style="width: 100%" @change="previewRenew" />
        </el-form-item>
      </el-form>
      <div v-if="renewQuoting" class="renew-quote renew-quoting">正在试算续租费用…</div>
      <div v-else-if="renewQuote" class="renew-quote">
        <div class="renew-row"><span>日租金</span><b>¥{{ renewQuote.dayPrice }}</b></div>
        <div class="renew-row"><span>新增天数</span><b>{{ renewQuote.extraDays }} 天</b></div>
        <div class="renew-row"><span>租金</span><b>¥{{ renewQuote.rentAmount }}</b></div>
        <div class="renew-row"><span>保险</span><b>¥{{ renewQuote.insuranceAmount }}</b></div>
        <div class="renew-row total"><span>应付合计</span><b>¥{{ renewQuote.payableAmount }}</b></div>
      </div>
      <el-alert v-if="renewError" type="error" :closable="false" :title="renewError" />
      <el-alert v-else-if="renewQuote && !renewQuote.available" type="warning" :closable="false" title="该时间段已被预订，请换个还车时间" />
      <el-alert v-else-if="renewQuote" type="info" :closable="false" title="确认后将立即从钱包扣除上述费用，押金不变" />
      <template #footer>
        <el-button :disabled="renewing" @click="renewVisible = false">取消</el-button>
        <el-button type="primary" :loading="renewing" :disabled="renewing || renewQuoting || !renewQuoteReady" @click="submitRenew">
          确认续租
        </el-button>
      </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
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
import type { OrderListItem, OrderRenewPreview } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { pendingScope } from '../../utils/orderPending'

const props = defineProps<{ reload: () => Promise<void> }>()

const renewVisible = ref(false)
const renewOrder = ref<OrderListItem | null>(null)
const renewEnd = ref('')
const renewQuote = ref<OrderRenewPreview | null>(null)
const renewError = ref('')
const renewing = ref(false)
const renewQuoting = ref(false)
const renewQuoteKey = ref('')
const renewPending = ref<PendingRequest | null>(null)
let renewSeq = 0
let renewToken = 0

function isDisabledDate(d: Date) {
  return d.getTime() < Date.now() - 86400000
}

const fmt = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(0, 19) : '')

function open(row: OrderListItem) {
  renewSeq += 1
  renewToken += 1
  renewing.value = false
  renewOrder.value = row
  renewPending.value = readPending(pendingScope(row.orderNo, 'renew'))
  const d = new Date(String(row.endTime).replace(' ', 'T'))
  d.setDate(d.getDate() + 1)
  const pad = (n: number) => String(n).padStart(2, '0')
  renewEnd.value = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T10:00:00`
  renewQuote.value = null
  renewQuoteKey.value = ''
  renewError.value = ''
  renewQuoting.value = false
  renewVisible.value = true
  previewRenew()
}

function renewParams() {
  const order = renewOrder.value
  if (!order || !order.orderNo || !renewEnd.value) return null
  return { orderNo: order.orderNo, endTime: renewEnd.value }
}
function renewKeyOf(p: { orderNo: string; endTime: string }) {
  return JSON.stringify([p.orderNo, p.endTime])
}
/** 报价存在、可续租、未在试算/提交，且报价参数与当前弹窗参数完全一致时才允许提交 */
const renewQuoteReady = computed(() => {
  const p = renewParams()
  if (!p || !renewQuote.value || renewQuoting.value) return false
  return renewQuoteKey.value === renewKeyOf(p) && !!renewQuote.value.available
})

/** 续租前先试算：展示新增天数与应付金额，用户确认后再真正扣款（R-06） */
async function previewRenew() {
  // 每次试算自增序号：发出前清空旧报价，只接受最新请求的结果；旧请求不得关闭新请求的 loading
  const seq = ++renewSeq
  renewQuote.value = null
  renewQuoteKey.value = ''
  renewError.value = ''
  renewQuoting.value = false
  const p = renewParams()
  if (!p) return
  const key = renewKeyOf(p)
  renewQuoting.value = true
  try {
    const data = await orderApi.renewPreview(p.orderNo, { endTime: p.endTime })
    if (seq !== renewSeq) return
    renewQuote.value = data
    renewQuoteKey.value = key
  } catch (e) {
    if (seq !== renewSeq) return
    renewQuote.value = null
    renewQuoteKey.value = ''
    renewError.value = errorMessage(e, '续租试算失败，请稍后重试')
  } finally {
    if (seq === renewSeq) renewQuoting.value = false
  }
}

async function submitRenew() {
  if (renewing.value || renewQuoting.value) return
  const p = renewParams()
  if (!p || !renewQuote.value || renewQuoteKey.value !== renewKeyOf(p)) {
    // 报价不存在或与当前还车时间不一致：阻止提交，避免按旧价续租
    ElMessage.warning('续租报价已失效或参数已变更，请重新试算')
    if (p) previewRenew()
    return
  }
  if (!renewQuote.value.available) {
    ElMessage.warning('该时间段已被预订，请换个还车时间')
    return
  }
  const token = renewToken
  const scope = pendingScope(p.orderNo, 'renew')
  const pending = pendingRequest(scope, `endTime=${p.endTime}`, `续租至 ${p.endTime}`, { orderNo: p.orderNo, endTime: p.endTime })
  if (pending.blocked) {
    renewPending.value = pending.pending || readPending(scope)
    ElMessage.warning(`该订单有一笔「${pending.pending?.label || '续租'}」结果待确认，请先刷新订单核对，不要发起新的续租`)
    return
  }
  const key = pending.key
  renewing.value = true
  try {
    // 提交使用与报价快照完全一致的 orderNo / endTime
    await orderApi.renew(p.orderNo, { endTime: p.endTime }, key)
    clearPending(scope, key)
    ElMessage.success('续租成功')
    if (token === renewToken && renewOrder.value?.orderNo === p.orderNo) renewVisible.value = false
    await props.reload()
  } catch (e) {
    if (!isRetryableError(e)) clearPending(scope, key)
    if (token === renewToken) {
      if (isRetryableError(e)) {
        ElMessage.error('续租结果待确认，正在刷新订单，请稍后核对状态')
        await props.reload()
      } else {
        ElMessage.error(errorMessage(e))
        // 明确失败后旧报价不再可信：重新试算（本次失败结果不影响重试本身的展示）
        if (renewOrder.value?.orderNo === p.orderNo && renewEnd.value === p.endTime) previewRenew()
      }
    }
  } finally {
    if (token === renewToken) renewing.value = false
    syncPending()
  }
}

async function discardRenewPending() {
  const orderNo = renewOrder.value?.orderNo
  if (!orderNo || renewing.value || !renewPending.value) return
  try {
    await ElMessageBox.confirm(
      '请先刷新订单核对还车时间和金额：若续租其实已成功，界面上的还车时间应已达到新的日期。放弃后旧请求不再用于安全重试，若原请求其实已生效，重新提交可能重复扣款。',
      '已核对上一笔续租结果？',
      { confirmButtonText: '已核对，放弃记录', cancelButtonText: '返回核对', type: 'warning' }
    )
  } catch {
    return
  }
  discardPending(pendingScope(orderNo, 'renew'))
  renewPending.value = null
  ElMessage.success('已解除待确认续租记录，可重新发起续租')
  await props.reload()
}

/** 弹窗里的待确认记录只读当前订单对应的作用域；刷新订单、submit 收尾后重新同步。 */
function syncPending() {
  const renewNo = renewOrder.value?.orderNo
  renewPending.value = renewNo ? readPending(pendingScope(renewNo, 'renew')) : null
}

// 续租弹窗关闭时作废在途试算；提交中的 renewing 由请求自己收尾
watch(renewVisible, (visible) => {
  if (!visible) {
    renewSeq += 1
    renewToken += 1
    renewing.value = false
    renewQuoting.value = false
    renewQuote.value = null
    renewQuoteKey.value = ''
    renewError.value = ''
  }
})

defineExpose({ open, syncPending })
</script>

<style scoped>
.renew-quote {
  background: #fafafa;
  border-radius: 8px;
  padding: 10px 14px;
  margin-bottom: 12px;
}
.renew-quoting {
  color: var(--muted, #888);
  font-size: 13px;
}
.renew-row {
  display: flex;
  justify-content: space-between;
  font-size: 13px;
  color: var(--text-2, #666);
  line-height: 26px;
}
.renew-row b {
  color: #1f2937;
}
.renew-row.total {
  border-top: 1px solid var(--line);
  margin-top: 4px;
  padding-top: 4px;
  font-size: 14px;
}
.renew-row.total b {
  color: var(--primary, #c8102e);
  font-size: 16px;
}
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
