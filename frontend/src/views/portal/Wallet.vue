<template>
  <div class="wallet-page">
    <div class="page-shell">
      <div class="wallet-head">
        <div>
          <h1>我的钱包</h1>
          <p>余额、押金冻结与每一笔流水都清晰可查</p>
        </div>
        <el-button :loading="loading" :disabled="operating" @click="load">刷新</el-button>
      </div>

      <div class="wallet-grid">
        <div class="balance-card">
          <div class="balance-label">可用余额</div>
          <div class="balance-value">¥{{ balance.balance ?? '0.00' }}</div>
          <div class="balance-frozen">冻结押金 ¥{{ balance.frozen ?? '0.00' }} · 还车后自动解冻</div>
          <div class="balance-tip">押金冻结不参与消费，取消/还车后原路解冻</div>
        </div>

        <div class="wallet-side">
          <div class="side-item">
            <span>近 30 条流水充值</span>
            <b>¥{{ rechargeTotal }}</b>
          </div>
          <div class="side-item">
            <span>近 30 条流水提现</span>
            <b>¥{{ withdrawTotal }}</b>
          </div>
          <div class="side-item">
            <span>流水笔数</span>
            <b>{{ flows.length }}</b>
          </div>
        </div>
      </div>

      <el-card shadow="never" class="operation-card">
        <template #header><span>模拟充值 / 提现</span></template>
        <el-alert v-if="pendingOp" type="warning" :closable="false" show-icon class="pending-alert">
          <template #title>
            <div class="pending-title">
              <span>上一笔「{{ pendingOp.label || '钱包操作' }}」结果待确认。请先核对余额与流水；相同操作和金额重试会复用原请求，不会重复扣款/入账。</span>
              <el-button link type="primary" :disabled="busy" @click="discardPendingOp">已核对，放弃该记录</el-button>
            </div>
          </template>
        </el-alert>
        <div class="operation-row">
          <div class="quick-amounts">
            <button v-for="amount in [500, 1000, 3000, 5000]" :key="amount" :disabled="busy" @click="quick(amount)">
              + ¥{{ amount }}
            </button>
          </div>
          <div class="custom-row">
            <el-input-number v-model="custom" :min="1" :step="100" :disabled="busy" style="width: 160px" />
            <el-button type="primary" :loading="opType === 'recharge'" :disabled="busy" @click="recharge(custom)">充值</el-button>
            <el-button :loading="opType === 'withdraw'" :disabled="busy" @click="withdraw(custom)">提现</el-button>
          </div>
          <span class="muted">演示环境直接入账 / 出账，不接真实支付</span>
        </div>
      </el-card>

      <el-card shadow="never">
        <template #header>
          <div class="toolbar" style="margin: 0">
            <span>钱包流水</span>
            <span class="muted">最近 30 条</span>
          </div>
        </template>
        <el-table :data="flows" v-loading="loading" empty-text="暂无流水">
          <el-table-column label="时间" width="170">
            <template #default="{ row }">{{ short(row.createTime) }}</template>
          </el-table-column>
          <el-table-column label="类型" width="100">
            <template #default="{ row }">
              <el-tag size="small" :type="row.amount >= 0 ? 'success' : 'warning'">{{ typeLabel(row.type) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="金额" width="120">
            <template #default="{ row }">
              <span :class="row.amount >= 0 ? 'in' : 'out'">{{ row.amount >= 0 ? '+' : '' }}{{ row.amount }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="balanceAfter" label="余额" width="120" />
          <el-table-column prop="remark" label="说明" min-width="180" />
        </el-table>
      </el-card>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { walletApi } from '../../api/modules/wallet'
import {
  clearPending,
  discardPending,
  isRetryableError,
  pendingRequest,
  readPending,
  type PendingRequest
} from '../../composables/useIdempotency'
import { WALLET_FLOW_TYPE as TYPES } from '../../types/enums'
import type { WalletBalance, WalletFlowItem } from '../../types/models'
import { errorMessage } from '../../utils/error'

const balance = ref<WalletBalance>({})
const flows = ref<WalletFlowItem[]>([])
const custom = ref(1000)
const loading = ref(false)
// 充值/提现的独立操作锁：不依赖表格 loading，入口同步置位防并发双击
const opType = ref<'' | 'recharge' | 'withdraw'>('')
const operating = computed(() => !!opType.value)
const busy = computed(() => loading.value || operating.value)
// 需要用户明确“已核对后放弃”的待确认钱包操作；既显示在操作区，也避免未知结果永久阻塞。
const pendingOp = ref<PendingRequest | null>(null)
// 一次用户意图对应一个幂等键，持久化在 sessionStorage（按用户隔离）：
// 网络异常/超时后刷新或关闭重开仍复用原 key；结果确认前其他金额/操作不得覆盖它。
const WALLET_PENDING = 'wallet'
let loadSeq = 0

const typeLabel = (t: number) => TYPES[t] || '其他'
const short = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(0, 19) : '')

const rechargeTotal = computed(() => sumByType(1))
const withdrawTotal = computed(() => Math.abs(sumByType(6)))

function sumByType(type: number): number {
  const total = flows.value
    .filter((f) => f.type === type)
    .reduce((acc, f) => acc + Number(f.amount || 0), 0)
  return Number(total.toFixed(2))
}

async function load() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const [b, f] = await Promise.all([walletApi.balance(), walletApi.flows(30)])
    // 余额/流水刷新也有竞态：旧请求后到不得覆盖新结果
    if (seq !== loadSeq) return
    balance.value = b || {}
    flows.value = f || []
  } catch (e) {
    if (seq !== loadSeq) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function quick(amount: number) {
  if (busy.value) return
  custom.value = amount
  recharge(amount)
}

/** 充值 / 提现共用的提交流程：独立操作锁 + 幂等键复用，成功后重新加载余额与流水 */
async function submitOp(op: 'recharge' | 'withdraw', amount: number) {
  // loading 期间也不允许发起资金操作；operating 是充值/提现专用的独立同步锁，不能依赖表格 loading
  if (operating.value || loading.value) return
  const value = Number(amount)
  if (!value || value <= 0) {
    ElMessage.warning(op === 'recharge' ? '充值金额必须大于 0' : '提现金额必须大于 0')
    return
  }
  const label = op === 'recharge' ? `充值 ¥${value}` : `提现 ¥${value}`
  const pending = pendingRequest(WALLET_PENDING, JSON.stringify([op, value]), label)
  if (pending.blocked) {
    pendingOp.value = pending.pending || null
    ElMessage.warning(`上一笔「${pending.pending?.label || '钱包操作'}」结果待确认，请保持原操作和金额重试，或先核对余额与流水`)
    return
  }
  pendingOp.value = pending.pending || null
  const key = pending.key
  opType.value = op
  try {
    if (op === 'recharge') await walletApi.recharge(value, key)
    else await walletApi.withdraw(value, key)
    clearPending(WALLET_PENDING, key)
    pendingOp.value = null
    ElMessage.success(op === 'recharge' ? `充值 ¥${value} 成功` : `提现 ¥${value} 成功（演示）`)
    await load()
  } catch (e) {
    // 网络异常/超时：保留同一个 key，同操作同金额重试时复用，避免重复扣/退；明确业务拒绝则换新 key
    if (!isRetryableError(e)) {
      clearPending(WALLET_PENDING, key)
      pendingOp.value = null
    } else {
      pendingOp.value = readPending(WALLET_PENDING)
    }
    if (opType.value === op) opType.value = ''
    ElMessage.error(errorMessage(e))
  } finally {
    // 失败分支已提前释放锁；这里兜底正常路径，且仅释放自己持有的操作锁
    if (opType.value === op) opType.value = ''
  }
}

const recharge = (amount: number) => submitOp('recharge', amount)
const withdraw = (amount: number) => submitOp('withdraw', amount)

async function discardPendingOp() {
  if (busy.value || !pendingOp.value) return
  try {
    await ElMessageBox.confirm(
      '请确认你已在下方钱包流水中核对过这笔操作，或已刷新余额确认未生效。放弃后旧请求不再能用于重试，若原请求其实已入账，新操作可能重复处理。',
      '已核对这笔待确认操作？',
      { confirmButtonText: '已核对，放弃记录', cancelButtonText: '返回核对', type: 'warning' }
    )
  } catch {
    return
  }
  discardPending(WALLET_PENDING)
  pendingOp.value = null
  ElMessage.success('已解除待确认操作，可重新发起充值或提现')
}

onMounted(async () => {
  const pending = readPending(WALLET_PENDING)
  pendingOp.value = pending
  if (pending) {
    ElMessage.warning(`上一笔「${pending.label || '钱包操作'}」结果待确认，请用相同操作和金额重试，或先刷新核对余额与流水`)
  }
  await load()
})
</script>

<style scoped>
.wallet-page {
  background: var(--bg-soft);
  min-height: calc(100vh - 64px);
  padding-bottom: 56px;
}
.pending-alert {
  margin-bottom: 14px;
}
.pending-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  line-height: 1.55;
}
.wallet-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  padding: 34px 0 20px;
}
.wallet-head h1 {
  font-size: 30px;
  font-weight: 500;
}
.wallet-head p {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.wallet-grid {
  display: grid;
  grid-template-columns: 1.6fr 1fr;
  gap: 16px;
  margin-bottom: 16px;
}
.balance-card {
  position: relative;
  overflow: hidden;
  border-radius: 10px;
  padding: 26px 28px;
  background: linear-gradient(120deg, #121c27 0%, #1c2a3a 62%, #2b3a4d 100%);
  color: #fff;
}
.balance-card::after {
  content: '';
  position: absolute;
  right: -40px;
  top: -50px;
  width: 200px;
  height: 200px;
  border-radius: 50%;
  background: radial-gradient(circle, rgba(250, 190, 0, 0.26), transparent 65%);
}
.balance-label {
  color: rgba(255, 255, 255, 0.6);
  font-size: 13px;
}
.balance-value {
  margin-top: 8px;
  font-size: 42px;
  font-weight: 600;
  letter-spacing: 1px;
}
.balance-frozen {
  margin-top: 10px;
  color: var(--brand-strong);
  font-size: 13px;
}
.balance-tip {
  margin-top: 18px;
  color: rgba(255, 255, 255, 0.42);
  font-size: 12px;
}
.wallet-side {
  display: grid;
  grid-template-rows: repeat(3, 1fr);
  gap: 10px;
}
.side-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 20px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
}
.side-item span {
  color: var(--muted);
  font-size: 13px;
}
.side-item b {
  font-size: 20px;
  font-weight: 600;
}
.operation-card {
  margin-bottom: 16px;
}
.operation-row {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}
.quick-amounts {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.quick-amounts button {
  height: 34px;
  padding: 0 14px;
  border: 1px solid var(--line);
  border-radius: 4px;
  background: #fff;
  color: var(--text);
  font-size: 12px;
  cursor: pointer;
  transition: all 0.2s;
}
.quick-amounts button:hover:not(:disabled) {
  border-color: var(--brand);
  background: var(--brand-soft);
  color: var(--brand-deep);
}
.quick-amounts button:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.custom-row {
  display: flex;
  gap: 8px;
  align-items: center;
}
.in {
  color: var(--success);
  font-weight: 600;
}
.out {
  color: var(--brand-deep);
  font-weight: 600;
}

@media (max-width: 900px) {
  .wallet-grid {
    grid-template-columns: 1fr;
  }
  .wallet-side {
    grid-template-columns: repeat(3, 1fr);
    grid-template-rows: none;
  }
  .side-item {
    flex-direction: column;
    align-items: flex-start;
    gap: 6px;
    padding: 14px 16px;
  }
}

@media (max-width: 640px) {
  .wallet-head {
    align-items: flex-start;
    flex-direction: column;
    padding-top: 24px;
  }
  .balance-card {
    padding: 22px;
  }
  .balance-value {
    font-size: 34px;
  }
  .wallet-side {
    grid-template-columns: 1fr;
  }
  .custom-row {
    flex-wrap: wrap;
  }
}
</style>
