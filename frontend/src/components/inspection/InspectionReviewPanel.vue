<template>
  <div class="review-page">
    <div class="review-head">
      <div>
        <span class="eyebrow">{{ isAdmin ? 'PLATFORM INSPECTION' : 'MERCHANT INSPECTION' }}</span>
        <h2>还车异常审核</h2>
        <p>审核租客提交的还车检查单：正常单已自动结算；车损、脏污单需人工确认，审核通过后才可完成结算并解冻押金。</p>
      </div>
      <el-button :loading="loading" @click="loadPending"><el-icon><Refresh /></el-icon>刷新待审核</el-button>
    </div>

    <el-card shadow="never" class="review-card">
      <template #header>
        <div class="card-head"><b>待审核检查单</b><el-tag type="warning" effect="plain" round>{{ pending.length }} 单</el-tag></div>
      </template>
      <el-table :data="pending" v-loading="loading" empty-text="暂无待审核的异常还车单">
        <el-table-column prop="orderNo" label="订单号" min-width="205" />
        <el-table-column prop="mileage" label="还车里程" width="105">
          <template #default="{ row }">{{ row.mileage ?? '—' }} km</template>
        </el-table-column>
        <el-table-column label="油/电量" width="90"><template #default="{ row }">{{ row.energyLevel ?? '—' }}%</template></el-table-column>
        <el-table-column label="问题类型" width="150">
          <template #default="{ row }">
            <el-tag v-if="row.damageFlag" type="danger" effect="plain" size="small">车损</el-tag>
            <el-tag v-if="row.cleanliness === 'DIRTY'" type="warning" effect="plain" size="small" style="margin-left: 4px">脏污</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="提交时间" width="160"><template #default="{ row }">{{ time(row.createTime) }}</template></el-table-column>
        <el-table-column label="车损金额" width="110">
          <template #default="{ row }">{{ damageAmountText(row) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <el-button type="primary" link @click="openDetail(row)">查看检查单</el-button>
            <el-button type="danger" link @click="openDetail(row)">审核</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" class="review-card">
      <template #header>
        <div class="card-head"><b>按订单查询审核历史</b><small>可查询当前账号权限范围内的全部检查单（含已通过、已驳回）</small></div>
      </template>
      <div class="search-row">
        <el-input v-model.trim="orderNo" clearable placeholder="输入订单号，例如 RO2026…" style="max-width: 360px"
                  @keyup.enter="searchHistory" />
        <el-button type="primary" :loading="searching" @click="searchHistory">查询历史</el-button>
      </div>
      <el-table v-if="history.length" :data="history" class="history-table" empty-text="没有检查单记录">
        <el-table-column prop="id" label="编号" width="74" />
        <el-table-column prop="orderNo" label="订单号" min-width="205" />
        <el-table-column label="车况" min-width="180">
          <template #default="{ row }">
            {{ row.cleanliness === 'DIRTY' ? '脏污' : '整洁' }}
            <span v-if="row.damageFlag"> · 车损：{{ row.damageDesc || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="95">
          <template #default="{ row }"><el-tag size="small" :type="statusType(row.status)">{{ statusLabel(row.status) }}</el-tag></template>
        </el-table-column>
        <el-table-column label="车损金额" width="110">
          <template #default="{ row }">{{ damageAmountText(row) }}</template>
        </el-table-column>
        <el-table-column label="提交时间" width="160"><template #default="{ row }">{{ time(row.createTime) }}</template></el-table-column>
        <el-table-column label="审核备注" min-width="150"><template #default="{ row }">{{ row.reviewRemark || '—' }}</template></el-table-column>
        <el-table-column label="操作" width="90"><template #default="{ row }"><el-button link type="primary" @click="openDetail(row)">详情</el-button></template></el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="detailVisible" title="还车检查单详情" width="760px" @closed="releasePhotos"
               :close-on-click-modal="!reviewing" :close-on-press-escape="!reviewing" :show-close="!reviewing">
      <template v-if="current">
        <div class="detail-top">
          <div>
            <span class="detail-label">订单号</span>
            <b>{{ current.orderNo }}</b>
          </div>
          <el-tag :type="statusType(current.status)" effect="dark">{{ statusLabel(current.status) }}</el-tag>
        </div>
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item label="提交时间">{{ time(current.createTime) }}</el-descriptions-item>
          <el-descriptions-item label="检查照片">{{ current.photoCount }} 张</el-descriptions-item>
          <el-descriptions-item label="还车里程">{{ current.mileage ?? '—' }} km</el-descriptions-item>
          <el-descriptions-item label="还车油/电量">{{ current.energyLevel ?? '—' }}%</el-descriptions-item>
          <el-descriptions-item label="车辆清洁">{{ current.cleanliness === 'DIRTY' ? '明显脏污' : '整洁' }}</el-descriptions-item>
          <el-descriptions-item label="是否存在车损">{{ current.damageFlag ? '是' : '否' }}</el-descriptions-item>
          <el-descriptions-item v-if="current.damageFlag" label="车损说明" :span="2">{{ current.damageDesc || '—' }}</el-descriptions-item>
          <el-descriptions-item v-if="current.damageFlag" label="车损维修/赔偿金额">
            {{ damageAmountText(current) }}
          </el-descriptions-item>
          <el-descriptions-item v-if="current.reviewTime" label="审核时间">{{ time(current.reviewTime) }}</el-descriptions-item>
          <el-descriptions-item v-if="current.reviewRemark" label="审核备注" :span="current.reviewTime ? 1 : 2">{{ current.reviewRemark }}</el-descriptions-item>
        </el-descriptions>

        <h4 class="photo-title">检查照片 <small>点击照片可放大查看</small></h4>
        <div v-if="current.photos?.length" class="photo-grid">
          <div v-for="p in current.photos" :key="p.id" class="photo-item">
            <el-image v-if="photoUrls[p.id]" :src="photoUrls[p.id]" :preview-src-list="[photoUrls[p.id]]"
                      fit="cover" class="photo-img" :alt="categoryLabel(p.category)" />
            <div v-else class="photo-loading"><el-icon class="is-loading"><Loading /></el-icon></div>
            <span>{{ categoryLabel(p.category) }}</span>
          </div>
        </div>
        <el-empty v-else description="无照片" :image-size="60" />

        <template v-if="current.status === 'PENDING'">
          <div class="review-box">
            <label>审核备注 <small>驳回时必填；通过时选填</small></label>
            <el-input v-model="remark" type="textarea" :rows="3" maxlength="500" show-word-limit
                      :disabled="reviewing"
                      placeholder="填写审核意见或要求租客重新检查的原因…" />
            <template v-if="current.damageFlag">
              <label class="damage-label">车损维修/赔偿金额（元） <small>车损单审核通过时必填，需明确输入 0–100000，最多两位小数（填 0 表示本次不收车损费）</small></label>
              <el-input-number v-model="damageAmount" :min="0" :max="100000" :precision="2" :step="100"
                               :disabled="reviewing" controls-position="right" class="damage-input"
                               placeholder="请输入车损维修/赔偿金额" />
              <p class="damage-tip">金额将计入本次还车结算并从租客押金/钱包中扣除（0 除外），请核对后提交。</p>
            </template>
          </div>
        </template>
      </template>
      <template #footer>
        <template v-if="current?.status === 'PENDING'">
          <el-button :disabled="reviewing" @click="detailVisible = false">取消</el-button>
          <el-button type="danger" :loading="reviewing" :disabled="reviewing" @click="review(false)">驳回并退回重检</el-button>
          <el-button type="primary" :loading="reviewing" :disabled="reviewing" @click="review(true)">审核通过并结算</el-button>
        </template>
        <el-button v-else :disabled="reviewing" @click="detailVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Loading, Refresh } from '@element-plus/icons-vue'
import { inspectionApi, type InspectionBase } from '../../api/modules/inspection'
import {
  INSPECTION_CATEGORY_LABEL as CATEGORIES,
  INSPECTION_STATUS as STATUS,
  inspectionStatusTagType as statusType
} from '../../types/enums'
import type { InspectionDetail, InspectionPhoto, InspectionReviewReq } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatDateTimeMinute } from '../../utils/format'

const props = withDefaults(defineProps<{ base: InspectionBase; admin?: boolean }>(), { admin: false })
const route = useRoute()
const isAdmin = computed(() => !!props.admin)
const base = computed(() => props.base)
const pending = ref<InspectionDetail[]>([])
const history = ref<InspectionDetail[]>([])
const loading = ref(false)
const searching = ref(false)
const orderNo = ref(String(route.query.orderNo || ''))
const detailVisible = ref(false)
const current = ref<InspectionDetail | null>(null)
const remark = ref('')
// 车损维修/赔偿金额：默认 null 表示“尚未填写”，0 是有效的显式金额
const damageAmount = ref<number | null>(null)
const reviewing = ref(false)
const photoUrls = reactive<Record<number, string>>({})
const loadingPhotos = new Set<number>()
// 详情请求代次：慢响应只能写回它所属的那次打开；关闭弹窗同步作废在途请求。
let detailSeq = 0

const statusLabel = (s: string) => STATUS[s] || s
const categoryLabel = (c: string) => CATEGORIES[c] || c
const time = (v?: string | null) => formatDateTimeMinute(v, '—')
const hasAmount = (v: unknown) => v !== null && v !== undefined && v !== '' && Number.isFinite(Number(v))
const money = (v: unknown) => `¥${Number(v).toFixed(2)}`

/** 列表/详情统一展示后端返回的 damageAmount；待审核车损单尚未录入（含 DB 默认 0）时显示 — */
function damageAmountText(row?: InspectionDetail | null): string {
  if (!row || !row.damageFlag || !hasAmount(row.damageAmount)) return '—'
  if (row.status === 'PENDING' && Number(row.damageAmount) === 0) return '—'
  return money(row.damageAmount)
}

/** 校验并规范车损金额：车损单审核通过时必填，范围 0–100000，最多两位小数；空/非法返回 null */
function validatedDamageAmount(): number | null {
  const raw = damageAmount.value
  if (raw === null || raw === undefined) {
    ElMessage.warning('该检查单存在车损，请填写车损维修/赔偿金额（0–100000，最多两位小数；填 0 表示不收取车损费）')
    return null
  }
  const n = Number(raw)
  if (!Number.isFinite(n) || n < 0 || n > 100000) {
    ElMessage.warning('车损维修/赔偿金额需在 0–100000 元之间')
    return null
  }
  if (Math.abs(n * 100 - Math.round(n * 100)) > 1e-6) {
    ElMessage.warning('车损维修/赔偿金额最多保留两位小数')
    return null
  }
  return Math.round(n * 100) / 100
}

async function loadPending() {
  loading.value = true
  try {
    pending.value = await inspectionApi.pending(base.value)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

async function searchHistory() {
  if (!orderNo.value) {
    ElMessage.warning('请输入要查询的订单号')
    return
  }
  searching.value = true
  try {
    history.value = await inspectionApi.byOrder(base.value, orderNo.value)
    if (!history.value.length) ElMessage.info('该订单暂无还车检查单记录')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    searching.value = false
  }
}

async function openDetail(row: InspectionDetail) {
  const seq = ++detailSeq
  try {
    const list = await inspectionApi.byOrder(base.value, row.orderNo)
    if (seq !== detailSeq) return
    current.value = (list || []).find((x) => x.id === row.id) || row
    remark.value = ''
    damageAmount.value = null
    detailVisible.value = true
    loadPhotos(current.value.photos || [])
  } catch (e) {
    if (seq === detailSeq) ElMessage.error(errorMessage(e))
  }
}

async function loadPhotos(photos: InspectionPhoto[]) {
  for (const p of photos) {
    if (photoUrls[p.id] || loadingPhotos.has(p.id)) continue
    loadingPhotos.add(p.id)
    try {
      const { blob } = await inspectionApi.photoFile(p.id, p.originName || 'inspection.jpg')
      photoUrls[p.id] = URL.createObjectURL(blob)
    } catch {
      ElMessage.warning(`照片加载失败：${p.originName || p.id}`)
    } finally {
      loadingPhotos.delete(p.id)
    }
  }
}

function releasePhotos() {
  Object.values(photoUrls).forEach((url) => URL.revokeObjectURL(url))
  Object.keys(photoUrls).forEach((key) => delete photoUrls[Number(key)])
  current.value = null
}

// flush: 'sync' 确保点击关闭/审核成功置 false 的那一刻就作废旧详情请求，不给慢响应重新弹窗的窗口。
watch(detailVisible, (visible) => {
  if (!visible) detailSeq += 1
}, { flush: 'sync' })

async function review(approved: boolean) {
  if (reviewing.value) return
  if (!current.value || current.value.status !== 'PENDING') return
  const inspection = current.value
  const inspectionId = inspection.id
  const note = remark.value.trim()
  if (!approved && !note) {
    ElMessage.warning('驳回检查单时请填写原因，便于租客重新检查')
    return
  }
  // 请求体：普通审核只带 approved/remark；只有“车损单审核通过”才携带 damageAmount
  const body: InspectionReviewReq = { approved, remark: note }
  if (approved && inspection.damageFlag) {
    const amount = validatedDamageAmount()
    if (amount === null) return
    body.damageAmount = amount
  }
  const amountText = approved && inspection.damageFlag ? `本次车损维修/赔偿金额：${money(body.damageAmount)}。` : ''
  try {
    await ElMessageBox.confirm(
      approved
        ? `确认审核通过？${amountText}订单将完成还车结算并解冻押金，操作不可撤销。`
        : '确认驳回该检查单？订单将退回“租用中”，租客可重新提交还车检查。',
      approved ? '审核通过' : '驳回检查单',
      { type: approved ? 'success' : 'warning', confirmButtonText: '确认', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  // 确认弹窗期间状态可能变化：再次校验并锁定
  if (reviewing.value || !current.value || current.value.id !== inspectionId || current.value.status !== 'PENDING') return
  reviewing.value = true
  try {
    await inspectionApi.review(base.value, inspectionId, body)
    ElMessage.success(approved ? '审核通过，订单已结算' : '已驳回，订单已退回租用中')
    // 审核已成功：刷新当前详情（按本次审核的 inspectionId 归属校验），失败不回滚成功状态
    try {
      const freshList = await inspectionApi.byOrder(base.value, inspection.orderNo)
      const fresh = (freshList || []).find((x) => x.id === inspectionId)
      if (fresh && current.value?.id === inspectionId) current.value = fresh
    } catch {
      // 列表刷新会覆盖详情展示；此处静默，详情在重新打开时会再次从服务端加载
    }
    detailVisible.value = false
    await loadPending()
    if (orderNo.value) await searchHistory()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    reviewing.value = false
  }
}

onMounted(async () => {
  await loadPending()
  if (orderNo.value) await searchHistory()
})
onBeforeUnmount(releasePhotos)
</script>

<style scoped>
.review-page { display: flex; flex-direction: column; gap: 16px; }
.review-head { display: flex; justify-content: space-between; align-items: flex-end; gap: 16px; }
.eyebrow { color: var(--brand-deep); font-size: 11px; font-weight: 600; letter-spacing: 2px; }
.review-head h2 { margin-top: 4px; font-size: 24px; font-weight: 500; }
.review-head p { color: var(--muted); font-size: 12px; margin-top: 8px; line-height: 1.7; max-width: 680px; }
.review-card { border-radius: 12px; border: 1px solid var(--line); }
.review-card :deep(.el-card__header) { padding: 15px 18px; border-bottom-color: var(--line); }
.review-card :deep(.el-card__body) { padding: 16px 18px; }
.card-head { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.card-head b { font-size: 14px; }
.card-head small { color: var(--muted); font-size: 11px; }
.search-row { display: flex; gap: 10px; align-items: center; margin-bottom: 14px; flex-wrap: wrap; }
.history-table { margin-top: 4px; }
.detail-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px; }
.detail-top div { display: flex; flex-direction: column; gap: 3px; }
.detail-label { color: var(--muted); font-size: 11px; }
.detail-top b { font-size: 16px; letter-spacing: 0.4px; }
.photo-title { margin: 20px 0 10px; font-size: 14px; }
.photo-title small { color: var(--muted); font-weight: 400; font-size: 11px; margin-left: 8px; }
.photo-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; }
.photo-item { display: flex; flex-direction: column; gap: 4px; }
.photo-item span { color: var(--muted); font-size: 11px; }
.photo-img, .photo-loading { width: 100%; aspect-ratio: 1 / 0.75; border-radius: 7px; background: #f5f7fa; }
.photo-loading { display: flex; align-items: center; justify-content: center; color: var(--muted-2); font-size: 22px; }
.review-box { margin-top: 18px; padding-top: 16px; border-top: 1px solid var(--line); }
.review-box label { display: block; margin-bottom: 7px; font-size: 13px; font-weight: 600; }
.review-box label small { color: var(--muted); font-size: 11px; font-weight: 400; margin-left: 6px; }
.review-box .damage-label { margin-top: 14px; line-height: 1.7; }
.review-box .damage-label small { display: block; margin-left: 0; line-height: 1.6; }
.damage-input { width: 100%; max-width: 320px; margin-top: 6px; }
.damage-tip { color: var(--muted); font-size: 11px; line-height: 1.6; margin-top: 6px; }
@media (max-width: 720px) {
  .review-head { flex-direction: column; align-items: flex-start; }
  .photo-grid { grid-template-columns: repeat(2, 1fr); }
}
</style>
