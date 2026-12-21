<template>
  <el-dialog :model-value="modelValue" title="确认租期与费用" width="580px"
             @update:model-value="(v: boolean) => emit('update:modelValue', v)" @closed="invalidateQuote">
    <div v-if="car" class="book-wrap">
      <div class="book-car">
        <img :src="carImage(car)" :alt="car.title" />
        <div class="book-car-info">
          <h3>{{ car.title }}</h3>
          <p>{{ car.seatNum }} 座 · {{ car.storeName || '所选门店' }}</p>
          <div class="book-car-price">¥{{ car.dayPrice }}<i>/天</i></div>
        </div>
      </div>

      <el-alert v-if="stuckPending" type="warning" :closable="false" show-icon>
        <template #title>
          <div class="pending-title">
            <span>上一笔下单「{{ stuckPending.label || '订单创建' }}」结果待确认。请先到「我的订单」核对；恢复原车辆、日期和选项提交会复用原请求，不会重复下单。</span>
            <el-button link type="primary" :disabled="submitting" @click="discardStuckPending">已核对，放弃此待确认操作</el-button>
          </div>
        </template>
      </el-alert>

      <el-form label-position="top" class="book-form">
        <el-form-item label="取还日期（统一 10:00 取车 / 10:00 还车）">
          <el-date-picker v-model="form.range" type="daterange" value-format="YYYY-MM-DD"
                          start-placeholder="取车日期" end-placeholder="还车日期" style="width: 100%"
                          :disabled="submitting" @change="preview" />
          <div class="coupon-tip">取车、还车时间固定为 10:00，按租期日期整天计费。</div>
        </el-form-item>
        <el-form-item label="保险套餐">
          <el-select v-model="form.insuranceId" clearable placeholder="不购买额外保险" style="width: 100%"
                     :disabled="submitting" @change="preview">
            <el-option v-for="i in insurances" :key="i.id" :value="i.id"
                       :label="`${i.name}（¥${i.price}/天）`" />
          </el-select>
        </el-form-item>
        <el-form-item label="会员优惠券">
          <el-select v-model="form.couponId" clearable placeholder="不使用优惠券" style="width: 100%"
                     :disabled="submitting" @change="preview">
            <el-option v-for="c in eligibleCoupons" :key="c.id" :value="c.id"
                       :label="`${c.name}｜减 ¥${c.amount}｜满 ¥${c.minSpend} 可用`" />
          </el-select>
          <div class="coupon-tip">
            <span>优惠券在支付前锁定；取消或全额退款会自动退回。</span>
            <router-link to="/benefits" @click="emit('update:modelValue', false)">去领券中心 →</router-link>
          </div>
        </el-form-item>
        <el-button size="small" :loading="quoting" :disabled="submitting" @click="preview">重新试算</el-button>
      </el-form>

      <div v-if="quote" class="benefit-line">
        <el-tag type="warning" effect="plain">{{ quote.memberLevelName || '普通会员' }}</el-tag>
        <span v-if="Number(quote.memberDiscount) > 0">会员已省 ¥{{ quote.memberDiscount }}</span>
        <span v-if="Number(quote.couponDiscount) > 0">「{{ quote.couponName }}」再减 ¥{{ quote.couponDiscount }}</span>
        <span v-if="Number(quote.memberDiscount) <= 0 && Number(quote.couponDiscount) <= 0">本单暂无会员折扣，可用优惠券</span>
      </div>
      <div v-if="quote" class="quote-grid">
        <div class="quote-cell">
          <span>租期</span>
          <b>{{ quote.days }} 天</b>
        </div>
        <div class="quote-cell">
          <span>租金</span>
          <b>¥{{ quote.rentAmount }}</b>
        </div>
        <div class="quote-cell">
          <span>保险</span>
          <b>¥{{ quote.insuranceAmount }}</b>
        </div>
        <div class="quote-cell total">
          <span>应付合计</span>
          <b>¥{{ quote.totalAmount }}</b>
        </div>
      </div>
      <div v-if="quote" class="quote-foot">
        <span>另需冻结押金 ¥{{ quote.depositAmount }}</span>
        <span>还车验车后自动解冻，不计入消费</span>
      </div>
      <el-alert v-if="quote" type="info" :closable="false" show-icon
                :title="`支付时钱包可用余额需 ≥ ¥${needBalance}（租金 + 押金冻结），押金在还车后解冻`" />
    </div>
    <template #footer>
      <el-button :disabled="submitting" @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="submitting" :disabled="submitting || !quoteReady" @click="submit">确认下单并支付</el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { benefitApi } from '../../api/modules/benefit'
import { orderApi } from '../../api/modules/order'
import { publicApi } from '../../api/modules/public'
import type { BenefitCoupon, CarDetail, CarItem, InsurancePackage, OrderCreateReq, OrderPreview } from '../../types/models'
import { carImage } from '../../utils/images'
import { clearPending, discardPending, isRetryableError, pendingRequest, readPending, type PendingRequest } from '../../composables/useIdempotency'
import { errorMessage } from '../../utils/error'

const props = withDefaults(
  defineProps<{
    modelValue?: boolean
    car?: CarItem | CarDetail | null
    initialRange?: string[]
    initialInsuranceId?: number | string | null
  }>(),
  {
    modelValue: false,
    car: null,
    initialRange: () => [],
    initialInsuranceId: null
  }
)
const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'success'): void
}>()

const form = reactive<{ range: string[]; insuranceId: number | string | null; couponId: number | string | null }>({
  range: [],
  insuranceId: null,
  couponId: null
})
const quote = ref<OrderPreview | null>(null)
const quoting = ref(false)
const submitting = ref(false)
const insurances = ref<InsurancePackage[]>([])
const coupons = ref<BenefitCoupon[]>([])
// 试算请求序号：只接受最新一次试算；报价快照用于提交前比对参数是否仍一致
let quoteSeq = 0
// 弹窗会话代次：关闭/重开/换车后旧提交不得关闭或改写新弹窗的按钮状态
let dialogSession = 0
const quotedKey = ref('')
// 旧下单的未知结果可能属于另一辆车/日期：持久提示并允许用户核对订单后明确解除阻塞。
const stuckPending = ref<PendingRequest | null>(null)

const baseBeforeBenefit = computed(() => {
  if (!quote.value) return 0
  return Number(quote.value.rentAmount || 0) + Number(quote.value.insuranceAmount || 0)
    + Number(quote.value.oneWayFee || 0)
})
const eligibleCoupons = computed(() => coupons.value.filter((c) => baseBeforeBenefit.value >= Number(c.minSpend || 0)))

/** 支付要求：先扣租金再冻结押金，所以余额必须 ≥ 应付 + 押金（R-18） */
const needBalance = computed(() => {
  if (!quote.value) return '0.00'
  const total = Number(quote.value.totalAmount) || 0
  const deposit = Number(quote.value.depositAmount) || 0
  return (total + deposit).toFixed(2)
})

const pad = (n: number) => String(n).padStart(2, '0')
const fmt = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`

function defaultRange(): string[] {
  const a = new Date()
  a.setDate(a.getDate() + 1)
  const b = new Date(a)
  b.setDate(a.getDate() + 2)
  return [fmt(a), fmt(b)]
}

function reset() {
  dialogSession += 1
  submitting.value = false
  invalidateQuote()
  form.range = props.initialRange?.length === 2 ? [...props.initialRange] : defaultRange()
  form.insuranceId = props.initialInsuranceId || null
  form.couponId = null
  stuckPending.value = readPending('order:create')
}

function payload(): OrderCreateReq {
  return {
    carId: props.car!.id,
    startTime: `${form.range[0]}T10:00:00`,
    endTime: `${form.range[1]}T10:00:00`,
    insuranceId: form.insuranceId || null,
    couponId: form.couponId || null
  }
}

function quoteKeyOf(p: OrderCreateReq) {
  return JSON.stringify([p.carId, p.startTime, p.endTime, p.insuranceId, p.couponId])
}

/** 当前表单参数对应的报价标识；日期不完整时为空串 */
function currentQuoteKey() {
  if (!props.car || !form.range || form.range.length !== 2) return ''
  return quoteKeyOf(payload())
}

const quoteReady = computed(() => {
  const key = currentQuoteKey()
  return !quoting.value && !!quote.value && !!key && quotedKey.value === key
})

function invalidateQuote() {
  quoteSeq += 1
  quoting.value = false
  quote.value = null
  quotedKey.value = ''
}

async function loadCoupons() {
  coupons.value = []
  try {
    coupons.value = await benefitApi.coupons('UNUSED')
  } catch {
    coupons.value = []
  }
}

async function preview() {
  // 无论是否能试算，先让旧报价与在途请求失效，避免旧价格被继续提交
  const seq = ++quoteSeq
  quote.value = null
  quotedKey.value = ''
  quoting.value = false
  // 没有车辆就没有可试算的参数；避免在弹窗切换的短暂窗口里访问 props.car.id 抛错
  if (!props.car || !props.car.id) return
  if (!form.range || form.range.length !== 2) {
    ElMessage.warning('请选择租期')
    return
  }
  const p = payload()
  const key = quoteKeyOf(p)
  quoting.value = true
  try {
    const data = await orderApi.preview(p)
    if (seq !== quoteSeq) return
    quote.value = data
    quotedKey.value = key
  } catch (e) {
    if (seq !== quoteSeq) return
    quote.value = null
    quotedKey.value = ''
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === quoteSeq) quoting.value = false
  }
}

async function submit() {
  if (submitting.value) return
  if (!form.range || form.range.length !== 2) {
    ElMessage.warning('请选择租期')
    return
  }
  if (!quoteReady.value) {
    ElMessage.warning(quoting.value ? '正在重新试算，请稍候' : '报价已失效或参数已变更，请重新试算')
    return
  }
  const p = payload()
  const key = quoteKeyOf(p)
  if (quotedKey.value !== key) {
    invalidateQuote()
    ElMessage.warning('报价已失效或参数已变更，请重新试算')
    return
  }
  // 下单与“立即支付”各有独立幂等键并持久化在 sessionStorage：
  // 超时/断网后同参数重试复用同一 key；旧下单尚未对账时不允许被不同参数覆盖。
  const pending = pendingRequest('order:create', key,
    `${props.car?.title || '车辆'} ${p.startTime.slice(0, 10)} ~ ${p.endTime.slice(0, 10)}`, { payload: p })
  if (pending.blocked) {
    stuckPending.value = pending.pending || null
    ElMessage.warning(`上一笔下单（${pending.pending?.label || '订单创建'}）结果待确认，请先到「我的订单」核对，或恢复原车辆、日期和选项后重试`)
    return
  }
  stuckPending.value = pending.pending || null
  const createKey = pending.key
  const session = dialogSession
  submitting.value = true
  let order
  try {
    order = await orderApi.create(p, createKey)
    clearPending('order:create', createKey)
    stuckPending.value = null
  } catch (e) {
    if (!isRetryableError(e)) {
      clearPending('order:create', createKey)
      stuckPending.value = null
    } else {
      stuckPending.value = readPending('order:create')
    }
    if (session === dialogSession) {
      if (isRetryableError(e)) {
        ElMessage.error('下单结果待确认：请先到「我的订单」核对，或保持当前车辆、日期和选项再次提交（不会重复下单）')
      } else {
        ElMessage.error(errorMessage(e, '下单失败'))
      }
    }
    return
  } finally {
    if (session === dialogSession) submitting.value = false
  }
  if (session !== dialogSession) {
    // 弹窗已关闭或已重开：旧请求只提示结果，绝不关闭新弹窗/重置新弹窗的 submitting
    ElMessage.success('上一笔订单已创建，可在「我的订单」中查看并支付')
    return
  }
  emit('update:modelValue', false)
  emit('success')

  const payScope = `order:${order.orderNo}:pay`
  const payPending = pendingRequest(payScope, 'payType=1', `支付订单 ${order.orderNo}`, { orderNo: order.orderNo })
  if (payPending.blocked) {
    ElMessage.warning(`订单已创建；另有一笔「${payPending.pending?.label || '支付'}」结果待确认，请到「我的订单」核对`)
    return
  }
  const payKey = payPending.key
  try {
    await ElMessageBox.confirm(
      `订单 ${order.orderNo} 已创建，应付 ¥${order.totalAmount}，是否立即支付？`,
      '下单成功',
      { confirmButtonText: '立即支付', cancelButtonText: '稍后支付', type: 'success' }
    )
  } catch {
    clearPending(payScope, payKey)
    ElMessage.info('订单已保留 30 分钟，可在订单页支付')
    return
  }
  try {
    await orderApi.pay(order.orderNo, { payType: 1 }, payKey)
    clearPending(payScope, payKey)
    ElMessage.success('支付成功，可在订单页查看取车凭证')
  } catch (e) {
    if (!isRetryableError(e)) clearPending(payScope, payKey)
    if (isRetryableError(e)) {
      ElMessage.error('支付结果待确认，请到「我的订单」核对；可在订单页再次支付，同一请求不会重复扣款')
    } else {
      ElMessage.error(errorMessage(e))
    }
  }
}

async function discardStuckPending() {
  if (submitting.value || !stuckPending.value) return
  try {
    await ElMessageBox.confirm(
      '请先到「我的订单」核对是否已生成相同车辆、日期和选项的订单。放弃后旧请求不再能用于安全重试；若服务端其实已创建订单，新提交可能再创建一个订单。',
      '已核对上一笔下单结果？',
      { confirmButtonText: '已核对，放弃旧记录', cancelButtonText: '返回核对', type: 'warning' }
    )
  } catch {
    return
  }
  discardPending('order:create')
  stuckPending.value = null
  ElMessage.success('已解除待确认下单记录，可重新选择车辆、日期和选项')
}

watch(() => props.modelValue, (v) => {
  if (v) {
    reset()
    loadCoupons()
    preview()
  } else {
    dialogSession += 1
    submitting.value = false
    invalidateQuote()
  }
})

// 打开状态下切换车辆时，旧车报价不可复用
watch(() => props.car?.id, (id, oldId) => {
  if (id === oldId) return
  invalidateQuote()
  if (props.modelValue && id) {
    reset()
    loadCoupons()
    preview()
  }
})

onMounted(async () => {
  stuckPending.value = readPending('order:create')
  try {
    insurances.value = await publicApi.insurance()
  } catch {
    insurances.value = []
  }
})
</script>

<style scoped>
.book-wrap {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.pending-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  line-height: 1.55;
}
.book-car {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 12px;
  border-radius: 8px;
  background: var(--bg-soft);
}
.book-car img {
  width: 112px;
  height: 74px;
  border-radius: 6px;
  object-fit: cover;
  flex-shrink: 0;
}
.book-car-info h3 {
  font-size: 15px;
  font-weight: 600;
}
.book-car-info p {
  margin-top: 4px;
  color: var(--muted);
  font-size: 12px;
}
.book-car-price {
  margin-top: 6px;
  font-size: 20px;
  font-weight: 700;
}
.book-car-price i {
  color: var(--muted-2);
  font-size: 11px;
  font-style: normal;
}
.book-form :deep(.el-form-item) {
  margin-bottom: 10px;
}
.coupon-tip {
  width: 100%;
  display: flex;
  justify-content: space-between;
  gap: 8px;
  margin-top: 4px;
  color: var(--muted-2);
  font-size: 11px;
}
.coupon-tip a {
  color: var(--brand-deep);
  white-space: nowrap;
}
.benefit-line {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  padding: 9px 11px;
  border-radius: 6px;
  background: var(--brand-soft);
  color: var(--muted);
  font-size: 12px;
}
.quote-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 1px;
  background: var(--line);
  border: 1px solid var(--line);
  border-radius: 6px;
  overflow: hidden;
}
.quote-cell {
  background: #fff;
  padding: 12px;
}
.quote-cell span {
  display: block;
  color: var(--muted-2);
  font-size: 11px;
}
.quote-cell b {
  display: block;
  margin-top: 5px;
  font-size: 15px;
  font-weight: 600;
}
.quote-cell.total {
  background: var(--bg-warm);
}
.quote-cell.total b {
  color: var(--brand-deep);
  font-size: 20px;
}
.quote-foot {
  display: flex;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  color: var(--muted-2);
  font-size: 11px;
}
@media (max-width: 640px) {
  .quote-grid {
    grid-template-columns: repeat(2, 1fr);
  }
  .book-car img {
    width: 90px;
    height: 62px;
  }
}
</style>
