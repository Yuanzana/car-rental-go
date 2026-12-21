<template>
  <aside class="booking-side">
    <div class="side-price">
      <div class="price-line"><b>¥{{ car.dayPrice }}</b><i>/天</i></div>
      <p>押金 ¥{{ car.deposit }}，还车验车后解冻</p>
    </div>

    <div class="side-form">
      <label>取还日期（10:00 取车 / 10:00 还车）</label>
      <el-date-picker v-model="rangeProxy" type="daterange" value-format="YYYY-MM-DD"
                      start-placeholder="取车日期" end-placeholder="还车日期" style="width: 100%" />
      <div class="quote-tip time-tip">取车、还车时间固定为 10:00，按租期日期整天计费</div>
      <label style="margin-top: 12px">保险套餐</label>
      <el-select v-model="insuranceProxy" clearable placeholder="不购买额外保险" style="width: 100%">
        <el-option v-for="i in insurances" :key="i.id" :value="i.id"
                   :label="`${i.name}（¥${i.price}/天）`" />
      </el-select>
    </div>

    <div v-if="quote" class="quote-box">
      <div class="quote-row"><span>{{ quote.days }} 天租金</span><b>¥{{ quote.rentAmount }}</b></div>
      <div class="quote-row"><span>保险费用</span><b>¥{{ quote.insuranceAmount }}</b></div>
      <div class="quote-row total"><span>应付合计</span><b>¥{{ quote.totalAmount }}</b></div>
      <div class="quote-tip">另需冻结押金 ¥{{ quote.depositAmount }}，还车后解冻</div>
    </div>
    <div v-else-if="quoteLoading" class="quote-box quote-loading">正在试算…</div>
    <div v-else-if="quoteError" class="quote-box quote-loading quote-error">试算失败：{{ quoteError }}</div>
    <div v-else class="quote-box quote-loading">选择日期后自动试算</div>

    <el-button type="primary" size="large" style="width: 100%" :disabled="loading || !car" @click="emit('book')">立即预订</el-button>
    <div class="side-actions">
      <el-button :type="favorited ? 'warning' : 'default'" :loading="favoriteBusy" :disabled="favoriteBusy || loading || !car" @click="emit('toggle-favorite')">
        {{ favorited ? '已收藏' : '收藏' }}
      </el-button>
      <el-button @click="emit('open-appointment')">预约看车</el-button>
    </div>
    <router-link :to="{ path: '/chat', query: { carId: car.id } }" class="ai-ask">
      让 AI 助手分析这辆车 →
    </router-link>

    <ul class="promise-list">
      <li>免费取消 · 取车前可退</li>
      <li>押金还车解冻，不计入消费</li>
      <li>7×24 小时客服与道路救援</li>
    </ul>
  </aside>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { CarDetail, InsurancePackage, OrderPreview } from '../../types/models'

const props = defineProps<{
  car: CarDetail
  range: string[]
  insuranceId: number | string | null
  insurances: InsurancePackage[]
  quote: OrderPreview | null
  quoteLoading: boolean
  quoteError: string
  favorited: boolean
  favoriteBusy: boolean
  loading: boolean
}>()

const emit = defineEmits<{
  (e: 'update:range', value: string[]): void
  (e: 'update:insuranceId', value: number | string | null): void
  (e: 'book'): void
  (e: 'toggle-favorite'): void
  (e: 'open-appointment'): void
}>()

const rangeProxy = computed({
  get: () => props.range,
  set: (value: string[]) => emit('update:range', Array.isArray(value) ? value.slice() : [])
})
const insuranceProxy = computed({
  get: () => props.insuranceId,
  set: (value: number | string | null) => emit('update:insuranceId', value)
})
</script>

<style scoped>
.booking-side {
  border-left: 1px solid var(--line);
  padding-left: 22px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.side-price {
  padding-bottom: 14px;
  border-bottom: 1px dashed var(--line);
}
.side-price .price-line b {
  font-size: 34px;
  font-weight: 700;
}
.side-price .price-line i {
  color: var(--muted-2);
  font-size: 13px;
  font-style: normal;
}
.side-price p {
  margin-top: 6px;
  color: var(--muted);
  font-size: 12px;
}
.side-form label {
  display: block;
  margin-bottom: 6px;
  color: var(--muted);
  font-size: 12px;
}
.quote-box {
  background: var(--bg-warm);
  border: 1px solid #ffedc2;
  border-radius: 6px;
  padding: 12px 14px;
}
.quote-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
  color: var(--muted);
  font-size: 12px;
}
.quote-row b {
  color: var(--ink);
  font-weight: 600;
}
.quote-row.total {
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px dashed #ffdf9e;
}
.quote-row.total b {
  color: var(--brand-deep);
  font-size: 20px;
}
.quote-tip {
  color: var(--muted-2);
  font-size: 11px;
}
.quote-loading {
  color: var(--muted-2);
  font-size: 12px;
  text-align: center;
}
.quote-error {
  color: #c45656;
}
.time-tip {
  margin-top: 6px;
  line-height: 1.5;
}
.side-actions {
  display: flex;
  gap: 8px;
}
.side-actions .el-button {
  flex: 1;
}
.ai-ask {
  display: block;
  margin-top: 10px;
  color: var(--brand-deep);
  font-size: 12px;
  text-align: center;
}
.ai-ask:hover {
  text-decoration: underline;
}
.promise-list {
  margin: 0;
  padding: 12px 0 0;
  border-top: 1px solid var(--line);
  list-style: none;
}
.promise-list li {
  position: relative;
  padding-left: 14px;
  margin-bottom: 7px;
  color: var(--muted);
  font-size: 12px;
}
.promise-list li::before {
  content: '';
  position: absolute;
  left: 0;
  top: 6px;
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--brand-strong);
}
@media (max-width: 992px) {
  .booking-side {
    border-left: none;
    border-top: 1px solid var(--line);
    padding-left: 0;
    padding-top: 18px;
  }
}
</style>
