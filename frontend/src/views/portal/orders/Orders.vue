<template>
  <div class="orders-page">
    <div class="page-shell">
      <div class="orders-head">
        <div>
          <h1>我的订单</h1>
          <p>查看租期、费用、合同与状态时间线</p>
        </div>
        <el-button @click="load">刷新订单</el-button>
      </div>

      <div class="status-tabs">
        <button v-for="tab in tabs" :key="tab.value"
                :class="['status-tab', { active: statusFilter === tab.value }]"
                @click="statusFilter = tab.value">
          {{ tab.label }}
          <span v-if="countOf(tab.value)">{{ countOf(tab.value) }}</span>
        </button>
      </div>

      <div v-loading="loading" class="order-list">
        <article v-for="row in filteredOrders" :key="row.orderNo" class="order-card">
          <div class="order-top">
            <span class="order-no">订单号 {{ row.orderNo }}</span>
            <el-tag size="small" :type="tagType(row.status)">{{ STATUS[row.status] || row.status }}</el-tag>
          </div>
          <div class="order-body">
            <router-link :to="`/cars/${row.carId}`" class="order-img">
              <img :src="carImage({ title: row.carTitle, coverImg: row.carCover, category: row.carCategory })"
                   :alt="row.carTitle" loading="lazy" />
            </router-link>
            <div class="order-info">
              <h3>{{ row.carTitle }}</h3>
              <p class="order-date">{{ fmt(row.startTime) }} 至 {{ fmt(row.endTime) }}</p>
              <p class="order-meta">共 {{ row.rentDays }} 天 · 下单时间 {{ fmt(row.createTime) }}</p>
            </div>
            <div class="order-amount">
              <b>¥{{ row.totalAmount }}</b>
              <span>押金 ¥{{ row.depositAmount }}</span>
            </div>
          </div>
          <div class="order-actions">
            <el-button size="small" @click="openDetail(row)">订单详情</el-button>
            <el-button v-if="row.status === 10" size="small" type="primary" :loading="paying === row.orderNo"
                       :disabled="!!canceling" @click="pay(row)">立即支付</el-button>
            <el-button v-if="row.status === 10" size="small" @click="openChange(row)">改期</el-button>
            <el-button v-if="row.status === 10 || row.status === 20" size="small"
                       :loading="canceling === row.orderNo" :disabled="!!paying" @click="cancel(row)">取消</el-button>
            <el-button v-if="row.status === 20 || row.status === 30" size="small" @click="openRenew(row)">续租</el-button>
            <el-button v-if="[20, 30, 40, 50].includes(row.status)" size="small" @click="openContract(row)">合同</el-button>
            <el-button v-if="row.status === 30" size="small" type="primary" @click="router.push(`/orders/${row.orderNo}/return`)">自助还车</el-button>
            <el-button v-if="row.status === 50" size="small" type="success" @click="openReview(row)">评价</el-button>
          </div>
        </article>

        <el-empty v-if="!loading && !filteredOrders.length"
                  description="当前分类暂无订单，去首页挑选一辆车吧" />
      </div>
    </div>

    <OrderDetailDrawer v-model="detailVisible" :order="current" />

    <ContractPanel ref="contractPanelRef" />

    <ReviewDialog ref="reviewDialogRef" />

    <RenewDialog ref="renewDialogRef" :reload="load" />

    <ChangeTimeDialog ref="changeDialogRef" :reload="load" />
    <PayDialog ref="payDialogRef" v-model:paying="paying" :reload="load" />
    <CancelDialog ref="cancelDialogRef" v-model:canceling="canceling" :reload="load" />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { orderApi } from '../../../api/modules/order'
import CancelDialog from '../../../components/order/CancelDialog.vue'
import ChangeTimeDialog from '../../../components/order/ChangeTimeDialog.vue'
import ContractPanel from '../../../components/order/ContractPanel.vue'
import OrderDetailDrawer from '../../../components/order/OrderDetailDrawer.vue'
import PayDialog from '../../../components/order/PayDialog.vue'
import RenewDialog from '../../../components/order/RenewDialog.vue'
import ReviewDialog from '../../../components/order/ReviewDialog.vue'
import {
  ORDER_STATUS as STATUS,
  ORDER_STATUS_TABS as tabs,
  orderTagType as tagType
} from '../../../types/enums'
import type { OrderDetail, OrderListItem } from '../../../types/models'
import { errorMessage } from '../../../utils/error'
import { carImage } from '../../../utils/images'
import { reconcilePendingOrders } from '../../../utils/orderPending'

type ContractInstance = { open: (orderNo: string) => void }
type RenewInstance = { open: (row: OrderListItem) => void; syncPending: () => void }
type ChangeInstance = { open: (row: OrderListItem) => void; syncPending: () => void }
type ReviewInstance = { open: (row: OrderListItem) => void }
type PayInstance = { pay: (row: OrderListItem) => Promise<void> }
type CancelInstance = { cancel: (row: OrderListItem) => Promise<void> }

const orders = ref<OrderListItem[]>([])
const router = useRouter()
const loading = ref(false)
const paying = ref('')
const canceling = ref('')
const statusFilter = ref<'all' | number>('all')
const detailVisible = ref(false)
const current = ref<OrderDetail | null>(null)
const contractPanelRef = ref<ContractInstance | null>(null)
const renewDialogRef = ref<RenewInstance | null>(null)
const changeDialogRef = ref<ChangeInstance | null>(null)
const reviewDialogRef = ref<ReviewInstance | null>(null)
const payDialogRef = ref<PayInstance | null>(null)
const cancelDialogRef = ref<CancelInstance | null>(null)
let ordersSeq = 0
let detailSeq = 0

/** 弹窗里的待确认记录只读当前订单对应的作用域；刷新订单后重新同步。 */
function syncOrderPendingDialogs() {
  renewDialogRef.value?.syncPending()
  changeDialogRef.value?.syncPending()
}

const fmt = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(0, 19) : '')

const filteredOrders = computed(() => {
  if (statusFilter.value === 'all') return orders.value
  return orders.value.filter((o) => o.status === statusFilter.value)
})

function countOf(value: 'all' | number) {
  if (value === 'all') return orders.value.length
  return orders.value.filter((o) => o.status === value).length
}

async function load() {
  const seq = ++ordersSeq
  loading.value = true
  try {
    const data = await orderApi.my({ limit: 50 })
    if (seq !== ordersSeq) return
    orders.value = data || []
    reconcilePendingOrders(orders.value)
    syncOrderPendingDialogs()
  } catch (e) {
    if (seq !== ordersSeq) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === ordersSeq) loading.value = false
  }
}

async function openDetail(row: OrderListItem) {
  const seq = ++detailSeq
  try {
    const data = await orderApi.detail(row.orderNo)
    if (seq !== detailSeq) return
    current.value = data
    detailVisible.value = true
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

/** 支付会扣租金并冻结押金，先让用户确认金额；进行中的订单按钮显示加载状态，避免重复提交 */
async function pay(row: OrderListItem) {
  if (paying.value || canceling.value) return
  await payDialogRef.value?.pay(row)
}

async function cancel(row: OrderListItem) {
  if (canceling.value || paying.value) return
  await cancelDialogRef.value?.cancel(row)
}

function openContract(row: OrderListItem) {
  contractPanelRef.value?.open(row.orderNo)
}

function openReview(row: OrderListItem) {
  reviewDialogRef.value?.open(row)
}

function openRenew(row: OrderListItem) {
  renewDialogRef.value?.open(row)
}

function openChange(row: OrderListItem) {
  changeDialogRef.value?.open(row)
}

onMounted(load)
</script>

<style scoped>
.orders-page {
  background: var(--bg-soft);
  min-height: calc(100vh - 64px);
  padding-bottom: 56px;
}
.orders-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  padding: 34px 0 20px;
}
.orders-head h1 {
  font-size: 30px;
  font-weight: 500;
  letter-spacing: 0.5px;
}
.orders-head p {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.status-tabs {
  display: flex;
  gap: 4px;
  padding: 0 0 2px;
  border-bottom: 1px solid var(--line);
  overflow-x: auto;
}
.status-tab {
  position: relative;
  padding: 12px 16px;
  border: none;
  background: transparent;
  color: var(--muted);
  font-size: 14px;
  cursor: pointer;
  white-space: nowrap;
}
.status-tab span {
  margin-left: 5px;
  padding: 1px 6px;
  border-radius: 100px;
  background: var(--bg-soft);
  color: var(--muted-2);
  font-size: 11px;
}
.status-tab.active {
  color: var(--ink);
  font-weight: 600;
}
.status-tab.active::after {
  content: '';
  position: absolute;
  left: 16px;
  right: 16px;
  bottom: -1px;
  height: 3px;
  border-radius: 3px 3px 0 0;
  background: var(--brand-strong);
}
.order-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
  margin-top: 18px;
  min-height: 180px;
}
.order-card {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow: hidden;
  transition: box-shadow 0.25s, transform 0.25s;
}
.order-card:hover {
  box-shadow: var(--shadow-sm);
  transform: translateY(-2px);
}
.order-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 18px;
  background: #fafbfc;
  border-bottom: 1px solid var(--line);
}
.order-no {
  color: var(--muted);
  font-size: 12px;
  letter-spacing: 0.3px;
}
.order-body {
  display: grid;
  grid-template-columns: 150px 1fr auto;
  gap: 18px;
  align-items: center;
  padding: 16px 18px;
}
.order-img {
  height: 92px;
  border-radius: 6px;
  overflow: hidden;
  background: #f3f5f8;
}
.order-img img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.order-info h3 {
  font-size: 16px;
  font-weight: 600;
}
.order-date {
  margin-top: 8px;
  color: var(--text);
  font-size: 13px;
}
.order-meta {
  margin-top: 6px;
  color: var(--muted-2);
  font-size: 12px;
}
.order-amount {
  text-align: right;
  padding-left: 18px;
  border-left: 1px dashed var(--line);
}
.order-amount b {
  display: block;
  font-size: 24px;
  font-weight: 700;
}
.order-amount span {
  display: block;
  margin-top: 5px;
  color: var(--muted-2);
  font-size: 11px;
}
.order-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  flex-wrap: wrap;
  padding: 12px 18px;
  border-top: 1px solid var(--line);
}
.timeline-title {
  margin: 20px 0 12px;
  font-size: 14px;
}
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
.contract-state {
  padding: 28px 12px;
  text-align: center;
  color: var(--muted, #888);
  font-size: 13px;
  background: #fafafa;
  border-radius: 8px;
  margin-bottom: 12px;
}
.contract-error {
  color: #c45656;
}
.contract-error p {
  margin: 0 0 10px;
  word-break: break-word;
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
.contract {
  white-space: pre-wrap;
  font-family: inherit;
  font-size: 13px;
  line-height: 1.8;
  background: #fafafa;
  padding: 14px;
  border-radius: 8px;
  max-height: 420px;
  overflow-y: auto;
}
.sign-row {
  display: flex;
  gap: 10px;
  margin-top: 12px;
}
.contract-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f5f7fb;
  color: var(--ink-2);
  font-size: 13px;
}
.contract-meta-main,
.contract-tools {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.verify-result {
  margin-bottom: 12px;
}
.hash-line {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.7;
  word-break: break-all;
}
.hash-line code {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
}
.version-title {
  margin: 20px 0 8px;
  font-size: 15px;
  color: var(--ink);
}
.version-title small {
  margin-left: 8px;
  font-weight: 400;
  color: var(--ink-3);
  font-size: 12px;
}

@media (max-width: 768px) {
  .orders-head {
    align-items: flex-start;
    flex-direction: column;
    padding-top: 24px;
  }
  .order-body {
    grid-template-columns: 110px 1fr;
  }
  .order-amount {
    grid-column: 1 / -1;
    text-align: left;
    border-left: none;
    border-top: 1px dashed var(--line);
    padding: 10px 0 0;
  }
  .order-amount b {
    display: inline;
    font-size: 20px;
  }
  .order-amount span {
    display: inline;
    margin-left: 10px;
  }
  .order-actions {
    justify-content: flex-start;
  }
  .order-actions .el-button {
    margin-left: 0;
  }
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
