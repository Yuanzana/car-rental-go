<template>
  <div class="detail-page" v-loading="loading">
    <div class="crumb-bar">
      <div class="page-shell crumb-inner">
        <router-link to="/">首页</router-link>
        <span>/</span>
        <router-link to="/cars">租车</router-link>
        <span>/</span>
        <b>{{ car?.title || '车辆详情' }}</b>
      </div>
    </div>

    <div v-if="car" class="page-shell detail-main">
      <div class="top-card">
        <CarGallery :car="car" />
        <BookingSide
          :car="car"
          v-model:range="range"
          v-model:insuranceId="insuranceId"
          :insurances="insurances"
          :quote="quote"
          :quote-loading="quoteLoading"
          :quote-error="quoteError"
          :favorited="favorited"
          :favorite-busy="favoriteBusy"
          :loading="loading"
          @book="book"
          @toggle-favorite="toggleFavorite"
          @open-appointment="openAppointment"
        />
      </div>

      <div class="content-card">
        <el-tabs v-model="activeTab">
          <el-tab-pane label="车辆信息" name="info">
            <CarSpecs :car="car" />
          </el-tab-pane>

          <el-tab-pane :label="`价格日历`" name="calendar">
            <PriceCalendar :calendar="calendar" />
          </el-tab-pane>

          <el-tab-pane :label="`用户评价（${reviewTotal}）`" name="reviews">
            <ReviewList :reviews="reviews" />
          </el-tab-pane>
        </el-tabs>
      </div>

      <section v-if="similar.length" class="similar-section">
        <div class="section-head">
          <div>
            <h2 class="section-title">相似车辆</h2>
            <p class="section-sub">同级别、同价位车型推荐</p>
          </div>
        </div>
        <div class="similar-grid">
          <router-link v-for="s in similar" :key="s.id" :to="`/cars/${s.id}`" class="sim-card hover-card">
            <img :src="carImage(s)" :alt="s.title" loading="lazy" />
            <div class="sim-body">
              <b>{{ s.title }}</b>
              <span>{{ s.seatNum }} 座 · {{ categoryLabel(s.category) }}</span>
              <div class="sim-price">¥{{ s.dayPrice }}<i>/天</i></div>
            </div>
          </router-link>
        </div>
      </section>
    </div>

    <BookingDialog v-model="bookingVisible" :car="car" :initial-range="range"
                   :initial-insurance-id="insuranceId" @success="reload" />

    <el-dialog v-model="appointmentVisible" title="预约看车 / 试驾" width="460px">
      <el-form label-width="90px">
        <el-form-item label="车辆">{{ car?.title }}</el-form-item>
        <el-form-item label="到店时间">
          <el-date-picker v-model="appointForm.appointTime" type="datetime"
                          value-format="YYYY-MM-DDTHH:mm:ss" style="width: 100%" />
        </el-form-item>
        <el-form-item label="类型">
          <el-radio-group v-model="appointForm.type">
            <el-radio :value="1">到店看车</el-radio>
            <el-radio :value="2">上门试驾</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="appointForm.remark" type="textarea" :rows="2" placeholder="选填" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="appointmentVisible = false">取消</el-button>
        <el-button type="primary" :loading="appointing" @click="submitAppointment">提交预约</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import { storeToRefs } from 'pinia'
import { appointmentApi } from '../../../api/modules/appointment'
import { carApi } from '../../../api/modules/car'
import { favoriteApi } from '../../../api/modules/favorite'
import { orderApi } from '../../../api/modules/order'
import { publicApi } from '../../../api/modules/public'
import BookingDialog from '../../../components/car/BookingDialog.vue'
import BookingSide from '../../../components/car/BookingSide.vue'
import CarGallery from '../../../components/car/CarGallery.vue'
import CarSpecs from '../../../components/car/CarSpecs.vue'
import PriceCalendar from '../../../components/car/PriceCalendar.vue'
import ReviewList from '../../../components/car/ReviewList.vue'
import { useAuthStore } from '../../../stores/auth'
import { useCityStore } from '../../../stores/city'
import { useLoginPrompt } from '../../../composables/useLoginPrompt'
import type {
  CalendarDay,
  CarDetail,
  CarItem,
  InsurancePackage,
  OrderPreview,
  ReviewItem
} from '../../../types/models'
import { errorMessage } from '../../../utils/error'
import { carImage } from '../../../utils/images'

const route = useRoute()
// 从"相似车辆"进入另一辆车时路由参数变化但组件被复用，id 必须在参数变化时重新读取
let id = String(route.params.id || '')
const auth = useAuthStore()
const { currentUser } = storeToRefs(auth)
const cityStore = useCityStore()
const { requireLogin } = useLoginPrompt()
const loading = ref(false)
const car = ref<CarDetail | null>(null)
const calendar = ref<CalendarDay[]>([])
const reviews = ref<ReviewItem[]>([])
const reviewTotal = ref(0)
const similar = ref<CarItem[]>([])
const favorited = ref(false)
const insurances = ref<InsurancePackage[]>([])
const insuranceId = ref<number | string | null>(null)
const range = ref<string[]>([])
const quote = ref<OrderPreview | null>(null)
const bookingVisible = ref(false)
const appointmentVisible = ref(false)
const appointing = ref(false)
const activeTab = ref('info')
const appointForm = reactive<{ appointTime: string; type: number; remark: string }>({
  appointTime: '',
  type: 1,
  remark: ''
})
const quoteLoading = ref(false)
const quoteError = ref('')
const favoriteBusy = ref(false)
// 详情/日历/评论/相似/收藏共用一个“当前车辆”序号；试算另有独立序号；
// 快速切换车辆时旧序号立即失效，旧响应不得再写入任何状态或替新请求收尾 loading。
let detailSeq = 0
let quoteSeq = 0

function isCurrentCar(carId: string | number, seq: number) {
  return seq === detailSeq && String(carId) === String(id)
}

const categoryLabel = (v?: number | null) =>
  ({ 1: '经济型', 2: '舒适型', 3: '豪华型', 4: 'SUV', 5: 'MPV', 6: '新能源' } as Record<number, string>)[v ?? 0] || '—'

const pad = (n: number) => String(n).padStart(2, '0')
const fmt = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`

function defaultRange(): string[] {
  const a = new Date()
  a.setDate(a.getDate() + 1)
  const b = new Date(a)
  b.setDate(a.getDate() + 2)
  return [fmt(a), fmt(b)]
}

async function preview() {
  const seq = ++quoteSeq
  const carId = id
  const ownerSeq = detailSeq
  quote.value = null
  quoteError.value = ''
  quoteLoading.value = false
  const dates = range.value
  if (!dates || dates.length !== 2 || !dates[0] || !dates[1]) return
  quoteLoading.value = true
  try {
    const data = await orderApi.preview({
      carId: Number(carId),
      startTime: `${dates[0]}T10:00:00`,
      endTime: `${dates[1]}T10:00:00`,
      insuranceId: insuranceId.value || null
    })
    if (seq !== quoteSeq || ownerSeq !== detailSeq) return
    quote.value = data
  } catch (e) {
    if (seq !== quoteSeq || ownerSeq !== detailSeq) return
    quote.value = null
    quoteError.value = errorMessage(e, '请稍后重试')
  } finally {
    if (seq === quoteSeq) quoteLoading.value = false
  }
}

async function loadCar(carId: string | number, seq: number) {
  const data = await carApi.detail(carId)
  if (!isCurrentCar(carId, seq)) return
  car.value = data
  if (data.cityCode) cityStore.setCity(data.cityCode)
}

async function loadCalendar(carId: string | number, seq: number) {
  const data = await carApi.calendar(carId)
  if (!isCurrentCar(carId, seq)) return
  calendar.value = Array.isArray(data) ? data : []
  if (!range.value.length) {
    // 预订固定 10:00 取车（后端只留 15 分钟宽限）：过了这个点当天就不能取车，默认取车日顺延到下一个可租日
    const now = new Date()
    const todayBookable = now.getHours() < 10 || (now.getHours() === 10 && now.getMinutes() <= 15)
    const today = fmt(now)
    const free = calendar.value.find((d) => d.status === 0 && (d.bizDate !== today || todayBookable))
    if (free) {
      const start = new Date(free.bizDate)
      const end = new Date(start)
      end.setDate(start.getDate() + 1)
      range.value = [fmt(start), fmt(end)]
    } else {
      range.value = defaultRange()
    }
  }
}

async function loadReviews(carId: string | number, seq: number) {
  const data = await carApi.reviews(carId, { page: 1, size: 10 })
  if (!isCurrentCar(carId, seq)) return
  reviews.value = data.records || []
  reviewTotal.value = data.total || 0
}

async function loadSimilar(carId: string | number, seq: number) {
  try {
    const data = await carApi.similar(carId, 4)
    if (!isCurrentCar(carId, seq)) return
    similar.value = data || []
  } catch {
    if (!isCurrentCar(carId, seq)) return
    similar.value = []
  }
}

// 收藏状态需要登录；游客一律显示"未收藏"
async function loadFavorite(carId: string | number, seq: number) {
  if (!auth.isLoggedIn()) {
    if (isCurrentCar(carId, seq)) favorited.value = false
    return
  }
  try {
    const data = await favoriteApi.status(carId)
    if (!isCurrentCar(carId, seq)) return
    favorited.value = !!data?.favorited
  } catch {
    if (!isCurrentCar(carId, seq)) return
    favorited.value = false
  }
}

async function loadInsurances() {
  try {
    insurances.value = await publicApi.insurance()
  } catch {
    insurances.value = []
  }
}

/** 切换车辆 / 首次加载前，立即作废旧序号并清空上一辆车的全部异步状态 */
function resetDetailState() {
  detailSeq += 1
  quoteSeq += 1
  quoteLoading.value = false
  quoteError.value = ''
  quote.value = null
  car.value = null
  calendar.value = []
  reviews.value = []
  reviewTotal.value = 0
  similar.value = []
  favorited.value = false
  favoriteBusy.value = false
  range.value = []
  bookingVisible.value = false
  appointmentVisible.value = false
  appointing.value = false
}

async function reload() {
  const carId = id
  resetDetailState()
  const seq = detailSeq
  activeTab.value = 'info'
  loading.value = true
  try {
    const results = await Promise.allSettled([
      loadCar(carId, seq),
      loadCalendar(carId, seq),
      loadReviews(carId, seq),
      loadSimilar(carId, seq),
      loadFavorite(carId, seq)
    ])
    if (!isCurrentCar(carId, seq)) return
    const failed = results.find((r): r is PromiseRejectedResult => r.status === 'rejected')
    if (failed) ElMessage.error(errorMessage(failed.reason, '车辆信息加载失败，请稍后重试'))
    preview()
  } finally {
    // 只有当前车辆的最新一轮加载负责收尾 loading
    if (seq === detailSeq) loading.value = false
  }
}

/** 预订、收藏、预约都要有账号：游客先弹出登录提醒，登录成功后接着做原来的操作 */
async function book() {
  if (await requireLogin('预订车辆')) {
    if (loading.value || !car.value) return
    bookingVisible.value = true
  }
}

async function openAppointment() {
  if (!(await requireLogin('预约看车'))) return
  // 等待登录期间可能已切换到其他车辆，不能对旧车辆打开预约弹窗
  if (loading.value || !car.value) return
  appointmentVisible.value = true
}

async function toggleFavorite() {
  if (favoriteBusy.value) return
  if (!(await requireLogin('收藏车型'))) return
  if (favoriteBusy.value) return
  if (!car.value) return
  const carId = id
  const seq = detailSeq
  favoriteBusy.value = true
  try {
    const data = await favoriteApi.toggle(carId)
    if (!isCurrentCar(carId, seq)) return
    favorited.value = !!data?.favorited
    ElMessage.success(data?.favorited ? '已加入收藏' : '已取消收藏')
  } catch (e) {
    if (!isCurrentCar(carId, seq)) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === detailSeq) favoriteBusy.value = false
  }
}

// 在登录提醒里登录后页面不会刷新，这里补上收藏状态
watch(currentUser, (user) => {
  if (user) loadFavorite(id, detailSeq)
})

async function submitAppointment() {
  if (appointing.value) return
  if (!appointForm.appointTime) {
    ElMessage.warning('请选择到店时间')
    return
  }
  const carId = id
  const seq = detailSeq
  const storeId = car.value?.storeId || null
  appointing.value = true
  try {
    await appointmentApi.create({
      carId: Number(carId),
      storeId,
      appointTime: appointForm.appointTime,
      type: appointForm.type,
      remark: appointForm.remark
    })
    if (!isCurrentCar(carId, seq)) return
    ElMessage.success('预约已提交，车商确认后会通知你')
    appointmentVisible.value = false
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === detailSeq) appointing.value = false
  }
}

watch(range, preview, { deep: true })
watch(insuranceId, preview)

watch(() => route.params.id, (newId) => {
  const next = String(newId || '')
  if (!next || next === id) return
  id = next
  activeTab.value = 'info'
  reload()
})

onMounted(async () => {
  await loadInsurances()
  await reload()
})
</script>

<style scoped>
.detail-page {
  background: var(--bg-soft);
  min-height: calc(100vh - 64px);
  padding-bottom: 56px;
}
.crumb-bar {
  background: #fff;
  border-bottom: 1px solid var(--line);
}
.crumb-inner {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 48px;
  color: var(--muted-2);
  font-size: 12px;
}
.crumb-inner a:hover {
  color: var(--brand-deep);
}
.crumb-inner b {
  color: var(--ink);
  font-weight: 500;
}
.detail-main {
  padding-top: 22px;
}
.top-card {
  display: grid;
  grid-template-columns: minmax(0, 1.55fr) 360px;
  gap: 22px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 20px;
}
.gallery {
  min-width: 0;
}
.title-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
}
.title-row h1 {
  font-size: 26px;
  font-weight: 600;
  letter-spacing: 0.3px;
}
.tag-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 10px;
}
.tag-row span {
  padding: 3px 8px;
  border-radius: 3px;
  background: var(--bg-soft);
  color: var(--muted);
  font-size: 11px;
}
.rating {
  text-align: right;
  flex-shrink: 0;
}
.rating b {
  color: var(--brand-deep);
  font-size: 28px;
  font-weight: 700;
}
.rating span {
  color: var(--brand-deep);
  font-size: 12px;
}
.rating i {
  display: block;
  margin-top: 2px;
  color: var(--muted-2);
  font-size: 11px;
  font-style: normal;
}
.main-img {
  position: relative;
  aspect-ratio: 16 / 9;
  border-radius: 8px;
  overflow: hidden;
  background: #f3f5f8;
}
.main-img img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.img-badge {
  position: absolute;
  left: 12px;
  bottom: 12px;
  padding: 5px 10px;
  border-radius: 3px;
  background: rgba(18, 28, 39, 0.72);
  color: #fff;
  font-size: 11px;
  backdrop-filter: blur(4px);
}
.thumb-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  margin-top: 10px;
}
.thumb {
  position: relative;
  height: 66px;
  border-radius: 6px;
  background-size: 300% auto;
  background-repeat: no-repeat;
  overflow: hidden;
  cursor: pointer;
}
.thumb::after {
  content: '';
  position: absolute;
  inset: 0;
  background: rgba(18, 28, 39, 0.34);
}
.thumb span {
  position: absolute;
  left: 10px;
  bottom: 8px;
  z-index: 1;
  color: #fff;
  font-size: 11px;
}
.quick-specs {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 10px;
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.quick-specs div {
  text-align: center;
}
.quick-specs span {
  display: block;
  color: var(--muted-2);
  font-size: 11px;
}
.quick-specs b {
  display: block;
  margin-top: 5px;
  font-size: 13px;
  font-weight: 600;
}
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
.content-card {
  margin-top: 20px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 8px 22px 24px;
}
.description {
  color: var(--text);
  font-size: 14px;
  line-height: 1.9;
  margin-bottom: 20px;
}
.spec-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 1px;
  background: var(--line);
  border: 1px solid var(--line);
  border-radius: 6px;
  overflow: hidden;
}
.spec-grid div {
  background: #fff;
  padding: 14px 16px;
}
.spec-grid span {
  display: block;
  color: var(--muted-2);
  font-size: 11px;
}
.spec-grid b {
  display: block;
  margin-top: 6px;
  font-size: 13px;
  font-weight: 500;
}
.calendar {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(92px, 1fr));
  gap: 8px;
}
.day {
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 9px;
  text-align: center;
  font-size: 12px;
}
.day .date {
  font-weight: 600;
}
.day .dprice {
  color: var(--brand-deep);
  margin: 4px 0;
}
.day.st0 {
  background: #f4fbf3;
}
.day.st1 {
  background: #f4f4f5;
  color: var(--muted-2);
}
.day.st2 {
  background: #fff8e6;
}
.day.st3 {
  background: #fef0f0;
  color: #f56c6c;
}
.review {
  display: flex;
  gap: 12px;
  padding: 16px 0;
  border-bottom: 1px solid #f2f4f7;
}
.review:last-child {
  border-bottom: none;
}
.review-avatar {
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: var(--brand-soft);
  color: var(--brand-deep);
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  flex-shrink: 0;
}
.review-main {
  flex: 1;
}
.review-head {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
}
.nick {
  font-weight: 600;
}
.time {
  color: var(--muted-2);
  font-size: 11px;
}
.review-content {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.7;
}
.similar-section {
  margin-top: 28px;
}
.similar-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 16px;
}
.sim-card {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow: hidden;
}
.sim-card img {
  width: 100%;
  aspect-ratio: 16 / 10;
  object-fit: cover;
}
.sim-body {
  padding: 12px 14px 14px;
}
.sim-body b {
  display: block;
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.sim-body span {
  display: block;
  margin-top: 5px;
  color: var(--muted-2);
  font-size: 11px;
}
.sim-price {
  margin-top: 8px;
  color: var(--ink);
  font-size: 19px;
  font-weight: 700;
}
.sim-price i {
  color: var(--muted-2);
  font-size: 11px;
  font-style: normal;
}

@media (max-width: 1100px) {
  .top-card {
    grid-template-columns: minmax(0, 1fr) 320px;
  }
}

@media (max-width: 992px) {
  .top-card {
    grid-template-columns: 1fr;
  }
  .booking-side {
    border-left: none;
    border-top: 1px solid var(--line);
    padding-left: 0;
    padding-top: 18px;
  }
  .similar-grid {
    grid-template-columns: repeat(2, 1fr);
  }
  .spec-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}

@media (max-width: 640px) {
  .title-row {
    flex-direction: column;
  }
  .rating {
    text-align: left;
  }
  .quick-specs {
    grid-template-columns: repeat(2, 1fr);
    gap: 14px;
  }
  .similar-grid {
    grid-template-columns: 1fr;
  }
  .spec-grid {
    grid-template-columns: 1fr;
  }
  .content-card {
    padding: 6px 14px 18px;
  }
}
</style>
