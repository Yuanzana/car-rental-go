<template>
  <div class="cars-page">
    <!-- search band -->
    <section class="list-hero">
      <div class="page-shell">
        <div class="list-title">
          <div>
            <span class="crumb">租车 / {{ cityLabel }}</span>
            <h1>{{ cityLabel }}租车</h1>
            <p>全国多城可选 · 门店自取或送车上门 · 支持异地还车 · 免费取消</p>
          </div>
          <div v-if="locationHint(locationState)" class="location-status" :class="`is-${locationState.status}`"
               role="status" aria-live="polite" :title="locationHintTitle(locationState)">
            <span class="location-pin" aria-hidden="true">
              <svg viewBox="0 0 24 24" width="14" height="14" fill="currentColor"><path d="M12 2C8.13 2 5 5.13 5 9c0 5.25 7 13 7 13s7-7.75 7-13c0-3.87-3.13-7-7-7zm0 9.5A2.5 2.5 0 1 1 12 6.5a2.5 2.5 0 0 1 0 5z"/></svg>
            </span>
            <span class="location-text">{{ locationHint(locationState) }}</span>
            <button v-if="canRetryLocation(locationState)" type="button" class="location-retry" @click="retryLocation">重新定位</button>
          </div>
        </div>
        <div class="search-card">
          <div class="search-field">
            <label>取车城市</label>
            <RegionPicker v-model="query.cityCode" size="large" @change="onCityChange" />
          </div>
          <div class="search-field wide">
            <label>取还日期（10:00 取车 / 10:00 还车）</label>
            <el-date-picker v-model="range" type="daterange" value-format="YYYY-MM-DD"
                            start-placeholder="取车" end-placeholder="还车" size="large"
                            style="width: 100%" @change="onRangeChange" />
          </div>
          <div class="search-field wide">
            <label>关键词</label>
            <el-input v-model="query.keyword" placeholder="车型 / 品牌，如 宝马、GL8"
                      size="large" clearable @keyup.enter="search" />
          </div>
          <el-button type="primary" size="large" class="search-btn" @click="search">搜索车辆</el-button>
          <el-button size="large" class="filter-btn" @click="filterDrawer = true">筛选</el-button>
        </div>
      </div>
    </section>

    <div class="page-shell list-body">
      <aside class="filter-side">
        <div class="filter-card">
          <div class="filter-card-head">筛选条件</div>
          <CarFilters :query="query" :brands="brands" @apply="applyFilters" @reset="applyFilters" />
        </div>
      </aside>

      <div class="result-main">
        <div v-if="recommended.length" class="rec-strip">
          <div class="rec-head">
            <b>{{ recTitle }}</b>
            <span>{{ recTip }}</span>
          </div>
          <div class="rec-grid">
            <router-link v-for="car in recommended" :key="'r' + car.id" :to="`/cars/${car.id}`" class="rec-card">
              <img :src="carImage(car)" :alt="car.title" loading="lazy" />
              <div class="rec-info">
                <b>{{ car.title }}</b>
                <span>¥{{ car.dayPrice }}/天 · {{ car.seatNum }} 座</span>
              </div>
            </router-link>
          </div>
        </div>

        <div class="result-toolbar">
          <div class="result-count">
            <template v-if="locationState.status === 'locating' && loading && !cars.length">
              正在匹配附近城市的车辆…
            </template>
            <template v-else>
              共 <b>{{ total }}</b> 辆可租车辆
              <span v-if="range.length === 2" class="range-tip">{{ range[0] }} 10:00 取车 至 {{ range[1] }} 10:00 还车</span>
            </template>
          </div>
          <el-select v-model="query.sort" size="small" style="width: 140px" @change="search">
            <el-option label="推荐排序" value="" />
            <el-option label="价格从低到高" value="price,asc" />
            <el-option label="价格从高到低" value="price,desc" />
            <el-option label="评分优先" value="score,desc" />
          </el-select>
        </div>

        <div v-loading="loading" class="result-list">
          <CarCard v-for="car in cars" :key="car.id" :car="car" :city-label="cityLabel" @book="openBooking" />

          <el-empty v-if="!loading && !cars.length" description="该条件下暂无可租车辆，换个日期或筛选条件试试" />
        </div>

        <div class="pager" v-if="total > size">
          <el-pagination background layout="prev, pager, next" :total="total" :page-size="size"
                         :current-page="page" @current-change="changePage" />
        </div>
      </div>
    </div>

    <BookingDialog v-model="bookingVisible" :car="current" :initial-range="range" @success="load" />

    <el-drawer v-model="filterDrawer" title="筛选条件" direction="rtl" size="80%">
      <CarFilters :query="query" :brands="brands" @apply="applyFilters" @reset="applyFilters" />
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import { storeToRefs } from 'pinia'
import { carApi } from '../../../api/modules/car'
import { publicApi } from '../../../api/modules/public'
import { recommendApi } from '../../../api/modules/recommend'
import BookingDialog from '../../../components/car/BookingDialog.vue'
import CarCard from '../../../components/car/CarCard.vue'
import CarFilters, { type CarFilterQuery } from '../../../components/car/CarFilters.vue'
import RegionPicker from '../../../components/car/RegionPicker.vue'
import { useAuthStore } from '../../../stores/auth'
import { useCityStore } from '../../../stores/city'
import { useLoginPrompt } from '../../../composables/useLoginPrompt'
import type { Brand, CarItem } from '../../../types/models'
import { errorMessage } from '../../../utils/error'
import { carImage } from '../../../utils/images'
import {
  canRetryLocation,
  locateNearestCity,
  locationHint,
  locationHintTitle,
  type LocationHintState
} from '../../../utils/location'
import { DEFAULT_CITY_CODE, cityShortName, findCity } from '../../../utils/regions'

const route = useRoute()
const auth = useAuthStore()
const { currentUser } = storeToRefs(auth)
const cityStore = useCityStore()
const { requireLogin } = useLoginPrompt()
const loading = ref(false)
const cars = ref<CarItem[]>([])
const total = ref(0)
const page = ref(1)
const size = 8
const range = ref<string[]>([])
const recommended = ref<CarItem[]>([])
const brands = ref<Brand[]>([])
const filterDrawer = ref(false)
const bookingVisible = ref(false)
const current = ref<CarItem | null>(null)
// "猜你喜欢"需要登录：游客用公开的车辆搜索展示评分最高的几辆。
// 登录状态要读响应式的 currentUser，弹窗里登录后标题才会跟着换
const recTitle = computed(() => (currentUser.value ? '猜你喜欢' : '热门车型'))
const recTip = computed(() => (currentUser.value ? '基于你的浏览与下单行为' : '评分最高的车型，登录后为你推荐更合口味的'))
const cityLabel = computed(() => cityShortName(query.cityCode))
const locationState = ref<LocationHintState>({ status: 'locating' })
let locateToken = 0

interface CarListQuery extends CarFilterQuery {
  cityCode: string
  keyword: string
}

const query = reactive<CarListQuery>({
  cityCode: cityStore.cityCode || DEFAULT_CITY_CODE,
  category: null,
  brandId: null,
  seats: 0,
  minPrice: null,
  maxPrice: null,
  keyword: '',
  sort: ''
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

function queryString(value: unknown): string {
  if (typeof value === 'string') return value
  if (Array.isArray(value)) return String(value[0] ?? '')
  return ''
}

function initFromRoute(): boolean {
  const q = route.query
  let hasExplicitCity = false
  const cityParam = queryString(q.cityCode)
  if (cityParam && findCity(cityParam)) {
    query.cityCode = cityParam
    cityStore.setCity(cityParam)
    hasExplicitCity = true
  }
  if (q.seats) query.seats = Number(q.seats)
  const startDate = queryString(q.startDate)
  const endDate = queryString(q.endDate)
  if (startDate && endDate) {
    range.value = [startDate, endDate]
  } else if (!range.value.length) {
    range.value = defaultRange()
  }
  return hasExplicitCity
}

async function loadBrands() {
  try {
    brands.value = await publicApi.brands()
  } catch {
    brands.value = []
  }
}

async function detectInitialCity() {
  const token = ++locateToken
  locationState.value = { status: 'locating' }
  loading.value = true
  const result = await locateNearestCity()
  if (token !== locateToken) return
  if (result.status === 'located') {
    query.cityCode = result.cityCode
    cityStore.setCity(result.cityCode)
    locationState.value = { status: 'located', cityCode: result.cityCode }
  } else {
    locationState.value = { status: result.status }
  }
  page.value = 1
  load()
  loadRecommend()
}

async function retryLocation() {
  const token = ++locateToken
  const previousCity = query.cityCode
  locationState.value = { status: 'locating' }
  const result = await locateNearestCity()
  if (token !== locateToken) return
  if (result.status === 'located') {
    query.cityCode = result.cityCode
    cityStore.setCity(result.cityCode)
    locationState.value = { status: 'located', cityCode: result.cityCode }
    if (result.cityCode !== previousCity) {
      page.value = 1
      load()
      loadRecommend()
    }
  } else {
    locationState.value = { status: result.status }
  }
}

// 列表请求序号：筛选、排序、分页、城市、日期变化时只接受最后一次请求的结果
let loadSeq = 0
async function load() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const data = await carApi.list({
      cityCode: query.cityCode,
      category: query.category || null,
      brandId: query.brandId || null,
      seats: query.seats || 0,
      minPrice: query.minPrice || null,
      maxPrice: query.maxPrice || null,
      keyword: query.keyword,
      sort: query.sort,
      startDate: range.value?.[0] || '',
      endDate: range.value?.[1] || '',
      page: page.value,
      size
    })
    if (seq !== loadSeq) return
    cars.value = data.records || []
    total.value = data.total || 0
  } catch (e) {
    if (seq !== loadSeq) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

let recSeq = 0
async function loadRecommend() {
  const seq = ++recSeq
  try {
    if (!currentUser.value) {
      const data = await carApi.list({ cityCode: query.cityCode, sort: 'score,desc', page: 1, size: 4 })
      if (seq !== recSeq) return
      recommended.value = data.records || []
      return
    }
    const data = await recommendApi.home({ cityCode: query.cityCode, limit: 4 })
    if (seq !== recSeq) return
    recommended.value = data || []
  } catch {
    if (seq !== recSeq) return
    recommended.value = []
  }
}

function search() {
  page.value = 1
  filterDrawer.value = false
  load()
}

// 日期变化也立即按最新日期重新查询；清空日期时归一化为 []，避免模板读取 range.length 报错
function onRangeChange(value: string[] | null) {
  range.value = Array.isArray(value) ? value.slice() : []
  page.value = 1
  load()
}

function onCityChange() {
  locateToken++
  locationState.value = { status: 'manual' }
  cityStore.setCity(query.cityCode)
  search()
  loadRecommend()
}

function applyFilters() {
  filterDrawer.value = false
  search()
}

function changePage(p: number) {
  page.value = p
  load()
}

async function openBooking(car: CarItem) {
  if (!(await requireLogin('预订车辆'))) return
  current.value = car
  bookingVisible.value = true
}

// 在登录提醒里登录后页面不会刷新，"热门车型"换成按这个用户算出的"猜你喜欢"
watch(currentUser, (user) => {
  if (user) loadRecommend()
})

watch(() => route.query, () => {
  const hasExplicitCity = initFromRoute()
  page.value = 1
  if (hasExplicitCity) {
    locateToken++
    locationState.value = { status: 'manual' }
    load()
    loadRecommend()
  } else {
    detectInitialCity()
  }
})

onBeforeUnmount(() => {
  locateToken++
  loadSeq++
  recSeq++
})

onMounted(async () => {
  const hasExplicitCity = initFromRoute()
  loadBrands()
  if (hasExplicitCity) {
    locationState.value = { status: 'manual' }
    page.value = 1
    load()
    loadRecommend()
  } else {
    detectInitialCity()
  }
})
</script>

<style scoped>
.cars-page {
  background: var(--bg-soft);
  min-height: calc(100vh - 64px);
}

/* ---------- search band ---------- */
.list-hero {
  background: var(--dark);
  padding: 34px 0 0;
  color: #fff;
}
.list-title {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  padding-bottom: 20px;
}
.crumb {
  color: rgba(255, 255, 255, 0.45);
  font-size: 12px;
  letter-spacing: 1px;
}
.list-title h1 {
  margin-top: 8px;
  font-size: 32px;
  font-weight: 500;
  letter-spacing: 1px;
}
.list-title p {
  margin-top: 8px;
  color: rgba(255, 255, 255, 0.56);
  font-size: 13px;
}
.location-status {
  display: flex;
  align-items: center;
  gap: 7px;
  max-width: 470px;
  margin: 0 0 3px 24px;
  padding: 8px 12px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  border-radius: 100px;
  background: rgba(255, 255, 255, 0.06);
  color: rgba(255, 255, 255, 0.76);
  font-size: 12px;
  line-height: 1.5;
}
.location-pin {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  background: rgba(255, 199, 93, 0.16);
  color: var(--brand);
}
.location-status.is-located .location-pin {
  color: #9ee6ae;
  background: rgba(47, 158, 68, 0.22);
}
.location-status.is-locating .location-pin {
  animation: locate-pulse 1.3s ease-in-out infinite;
}
.location-status .location-text {
  min-width: 0;
}
.location-status .location-retry {
  flex: 0 0 auto;
  padding: 0 2px;
  border: 0;
  background: transparent;
  color: var(--brand);
  font: inherit;
  font-weight: 700;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 3px;
  white-space: nowrap;
}
@keyframes locate-pulse {
  0%, 100% { opacity: 1; transform: scale(1); }
  50% { opacity: 0.5; transform: scale(0.9); }
}
.search-card {
  display: grid;
  grid-template-columns: 0.8fr 1.5fr 1.4fr auto;
  gap: 12px;
  align-items: end;
  background: #fff;
  color: var(--ink);
  border-radius: 10px 10px 0 0;
  padding: 18px 22px;
  box-shadow: 0 -4px 24px rgba(0, 0, 0, 0.08);
}
.search-field label {
  display: block;
  margin-bottom: 6px;
  color: var(--muted-2);
  font-size: 11px;
}
.search-btn {
  height: 40px;
  padding: 0 28px;
}
.filter-btn {
  display: none;
  height: 40px;
}

/* ---------- layout ---------- */
.list-body {
  display: flex;
  gap: 22px;
  padding-top: 24px;
  padding-bottom: 56px;
  align-items: flex-start;
}
.filter-side {
  width: 236px;
  flex-shrink: 0;
  position: sticky;
  top: 84px;
}
.filter-card {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 18px 16px;
}
.filter-card-head {
  margin-bottom: 16px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--line);
  font-size: 15px;
  font-weight: 600;
}
.result-main {
  flex: 1;
  min-width: 0;
}

/* ---------- recommend ---------- */
.rec-strip {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 14px 16px;
  margin-bottom: 18px;
}
.rec-head {
  display: flex;
  align-items: baseline;
  gap: 10px;
  margin-bottom: 12px;
}
.rec-head b {
  font-size: 15px;
}
.rec-head span {
  color: var(--muted-2);
  font-size: 12px;
}
.rec-grid {
  display: grid;
  /* minmax(0, 1fr)：列的最小宽度默认取内容宽度，不换行的长标题会把列撑开、溢出白框 */
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}
.rec-card {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 6px;
  border-radius: 6px;
  transition: background 0.2s;
}
.rec-card:hover {
  background: var(--bg-soft);
}
.rec-card img {
  width: 64px;
  height: 48px;
  border-radius: 5px;
  object-fit: cover;
  flex-shrink: 0;
}
.rec-info {
  min-width: 0;
}
.rec-info b {
  display: -webkit-box;
  font-size: 12px;
  line-height: 1.4;
  /* 最多两行，优先在空格处换行；单个词过长时才允许从中间断开 */
  word-break: keep-all;
  overflow-wrap: anywhere;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 2;
  overflow: hidden;
}
.rec-info span {
  display: block;
  margin-top: 4px;
  color: var(--brand-deep);
  font-size: 12px;
}

/* ---------- results ---------- */
.result-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}
.result-count {
  color: var(--muted);
  font-size: 13px;
}
.result-count b {
  color: var(--ink);
  font-size: 16px;
}
.range-tip {
  margin-left: 10px;
  padding: 3px 8px;
  border-radius: 3px;
  background: #fff;
  border: 1px solid var(--line);
  color: var(--muted);
  font-size: 11px;
}
.result-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-height: 160px;
}
.result-card {
  display: grid;
  grid-template-columns: 250px 1fr 180px;
  gap: 18px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 14px;
}
.result-cover {
  position: relative;
  height: 158px;
  border-radius: 6px;
  overflow: hidden;
  background: #f3f5f8;
}
.result-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  transition: transform 0.45s;
}
.result-card:hover .result-cover img {
  transform: scale(1.04);
}
.cover-badge {
  position: absolute;
  left: 8px;
  top: 8px;
  padding: 3px 8px;
  border-radius: 3px;
  background: rgba(18, 28, 39, 0.72);
  color: #fff;
  font-size: 11px;
}
.result-info {
  min-width: 0;
  padding: 4px 0;
}
.result-info h3 {
  font-size: 19px;
  font-weight: 600;
  transition: color 0.2s;
}
.result-info h3:hover {
  color: var(--brand-deep);
}
.specs {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.tag-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 12px;
}
.tag-row span {
  padding: 3px 8px;
  border-radius: 2px;
  background: var(--bg-soft);
  color: var(--muted);
  font-size: 11px;
}
.store-line {
  margin-top: 14px;
  color: var(--muted-2);
  font-size: 12px;
}
.rating-line {
  margin-top: 6px;
  color: var(--brand-deep);
  font-size: 12px;
}
.result-price {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  justify-content: center;
  gap: 6px;
  border-left: 1px dashed var(--line);
  padding-left: 18px;
}
.price-line b {
  color: var(--ink);
  font-size: 28px;
  font-weight: 700;
}
.price-line i {
  color: var(--muted-2);
  font-size: 12px;
  font-style: normal;
}
.deposit {
  color: var(--muted-2);
  font-size: 11px;
}
.detail-link {
  color: var(--muted);
  font-size: 12px;
}
.detail-link:hover {
  color: var(--brand-deep);
}
.pager {
  display: flex;
  justify-content: center;
  margin-top: 24px;
}

/* 4 列放不下完整标题（每列约 200px 以下）时改为两列 */
@media (max-width: 1279px) {
  .rec-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 1100px) {
  .result-card {
    grid-template-columns: 210px 1fr 160px;
  }
  .result-cover {
    height: 140px;
  }
}

@media (max-width: 992px) {
  .search-card {
    grid-template-columns: 1fr 1fr;
  }
  .search-btn,
  .filter-btn {
    display: block;
    width: 100%;
  }
  .filter-btn {
    display: inline-flex;
  }
  .filter-side {
    display: none;
  }
  .list-body {
    display: block;
  }
  .list-title {
    flex-direction: column;
    align-items: flex-start;
    gap: 12px;
  }
  .location-status {
    max-width: 100%;
    margin-left: 0;
  }
}

@media (max-width: 640px) {
  .list-hero {
    padding-top: 22px;
  }
  .list-title h1 {
    font-size: 25px;
  }
  .search-card {
    grid-template-columns: 1fr;
    padding: 14px;
    border-radius: 8px 8px 0 0;
  }
  .result-card {
    grid-template-columns: 1fr;
    gap: 12px;
  }
  .result-cover {
    height: 190px;
  }
  .result-price {
    align-items: stretch;
    border-left: none;
    border-top: 1px dashed var(--line);
    padding-left: 0;
    padding-top: 12px;
  }
  .price-line {
    text-align: right;
  }
  .deposit {
    text-align: right;
  }
  .detail-link {
    text-align: right;
  }
  .rec-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
