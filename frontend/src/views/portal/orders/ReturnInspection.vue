<template>
  <div class="inspection-page">
    <div class="inspection-shell">
      <div class="inspection-head">
        <div>
          <span class="eyebrow">SELF-SERVICE RETURN</span>
          <h1>自助还车检查</h1>
          <p>拍摄车辆外观和仪表，如实填写车况；正常车况提交后自动完成结算。</p>
        </div>
        <el-button @click="router.push('/orders')"><el-icon><ArrowLeft /></el-icon>返回我的订单</el-button>
      </div>

      <el-skeleton v-if="loading" :rows="5" animated />
      <el-alert v-else-if="loadError" type="error" :closable="false" show-icon :title="`订单加载失败：${loadError}`">
        <template #default><el-button size="small" @click="load">重新加载</el-button></template>
      </el-alert>
      <el-skeleton v-else-if="!order" :rows="5" animated />
      <el-alert v-else-if="order.status !== 30" type="warning" :closable="false" show-icon
                :title="order.status === 90 ? '订单正在等待还车异常审核，暂时无法重复提交检查单' : '只有租用中的订单可以提交还车检查单'">
        <template #default><el-button size="small" @click="router.push('/orders')">查看我的订单</el-button></template>
      </el-alert>

      <template v-else>
        <section class="order-brief">
          <img :src="carImage({ title: order.carTitle, coverImg: order.carCover, category: order.carCategory })" :alt="order.carTitle" />
          <div class="brief-main">
            <b>{{ order.carTitle }}</b>
            <span>订单 {{ order.orderNo }}</span>
            <span>取车里程 {{ order.pickupMileage ?? '—' }} km · 取车油/电量 {{ order.pickupEnergy ?? '—' }}%</span>
          </div>
          <div class="brief-time">
            <b>租期</b>
            <span>{{ fmt(order.startTime) }}</span>
            <span>至 {{ fmt(order.endTime) }}</span>
          </div>
        </section>

        <el-card shadow="never" class="step-card">
          <template #header>
            <div class="step-title"><span class="step-num">01</span><div><b>车辆照片</b><small>至少 6 张：车身四面、仪表盘、油/电量各 1 张；单张 ≤ 8MB，支持 JPG / PNG / WEBP</small></div></div>
          </template>
          <PhotoUploader ref="photoUploaderRef" :order-no="orderNo" variant="grid" :disabled="submitting"
                           @uploading-change="gridUploading = $event" />
          <el-alert type="info" :closable="false" show-icon title="照片用于还车验收和平台存档。请确保光线充足、画面清晰；异常车况将转车商或平台人工审核。" />
        </el-card>

        <el-card shadow="never" class="step-card">
          <template #header>
            <div class="step-title"><span class="step-num">02</span><div><b>还车车况</b><small>请如实填写，虚假申报可能影响押金解冻</small></div></div>
          </template>
          <el-form label-width="112px" class="inspection-form">
            <el-form-item label="还车里程（km）" required>
              <el-input-number v-model="form.mileage" :min="order.pickupMileage || 0" :max="2000000" :step="1" :precision="0" controls-position="right" />
              <span class="field-tip">不得少于取车里程 {{ order.pickupMileage ?? 0 }} km</span>
            </el-form-item>
            <el-form-item label="油量 / 电量" required>
              <div class="energy-field">
                <el-slider v-model="form.energyLevel" :min="0" :max="100" :step="1" show-input />
                <span class="field-tip">按仪表显示填写百分比；低于取车油/电量将按费用规则计收能源补给费。</span>
              </div>
            </el-form-item>
            <el-form-item label="车辆清洁情况" required>
              <el-radio-group v-model="form.cleanliness">
                <el-radio-button value="CLEAN">整洁，无需整备</el-radio-button>
                <el-radio-button value="DIRTY">明显脏污，需清洁整备</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item label="是否存在车损" required>
              <el-switch v-model="form.damageFlag" active-text="有车损 / 新划痕" inactive-text="无车损" />
            </el-form-item>
            <template v-if="form.damageFlag">
              <el-form-item label="车损说明" required>
                <el-input v-model="form.damageDesc" type="textarea" :rows="3" maxlength="500" show-word-limit
                          placeholder="请描述损伤部位、程度以及发现经过，例如：右前保险杠新划痕约 10cm" />
              </el-form-item>
              <el-form-item label="车损照片" required>
                <PhotoUploader ref="damageUploaderRef" :order-no="orderNo" variant="single" :disabled="submitting"
                                 @uploading-change="damageUploading = $event" />
                <span class="field-tip">车损、脏污将提交人工审核，押金在审核通过后解冻。</span>
              </el-form-item>
            </template>
            <el-form-item v-else label="车损说明">
              <span class="field-tip">如发现新划痕、玻璃裂纹或部件损坏，请打开上方“是否存在车损”。</span>
            </el-form-item>
          </el-form>
          <div class="submit-row">
            <div class="submit-note">提交即表示您确认以上车况真实。审核期间押金继续冻结；驳回后可重新检查。</div>
            <el-button type="primary" size="large" :loading="submitting" :disabled="submitting || uploadingPhotos > 0" @click="submit">
              {{ uploadingPhotos ? '照片上传中…' : '提交还车检查' }}
            </el-button>
          </div>
        </el-card>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { ArrowLeft } from '@element-plus/icons-vue'
import { inspectionApi } from '../../../api/modules/inspection'
import { orderApi } from '../../../api/modules/order'
import PhotoUploader from '../../../components/inspection/PhotoUploader.vue'
import type { OrderDetail, PhotoUploaderExpose } from '../../../types/models'
import { errorMessage } from '../../../utils/error'
import { formatDateTimeMinute } from '../../../utils/format'
import { carImage } from '../../../utils/images'

const route = useRoute()
const router = useRouter()
const orderNo = String(route.params.orderNo || '')
const order = ref<OrderDetail | null>(null)
const loading = ref(true)
const loadError = ref('')
const submitting = ref(false)
const photoUploaderRef = ref<PhotoUploaderExpose | null>(null)
const damageUploaderRef = ref<PhotoUploaderExpose | null>(null)
const gridUploading = ref(0)
const damageUploading = ref(0)
const uploadingPhotos = computed(() => gridUploading.value + damageUploading.value)

const form = reactive<{
  mileage: number | null
  energyLevel: number
  cleanliness: string
  damageFlag: boolean
  damageDesc: string
}>({ mileage: null, energyLevel: 50, cleanliness: 'CLEAN', damageFlag: false, damageDesc: '' })

const fmt = (v?: string | null) => formatDateTimeMinute(v, '—')

async function load() {
  if (submitting.value) return
  loading.value = true
  loadError.value = ''
  order.value = null
  try {
    const data = await orderApi.detail(orderNo)
    order.value = data
    if (data.status === 30) {
      form.mileage = data.pickupMileage ?? null
      form.energyLevel = data.pickupEnergy ?? 50
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
    loadError.value = errorMessage(e, '请检查网络后重试')
  } finally {
    loading.value = false
  }
}

function validate(): string {
  // 更换照片时旧 objectKey 仍在，但新图还没上传完成；此时必须阻止提交，避免把旧图当新图归档。
  const gridState = photoUploaderRef.value?.getState()
  const damageState = damageUploaderRef.value?.getState()
  const uploading = [...(gridState?.uploading || []), ...(damageState?.uploading || [])]
  if (uploading.length) return `照片仍在上传，请等待完成：${uploading.map((s) => s.title).join('、')}`
  if (form.mileage === null || !Number.isInteger(form.mileage)) return '请填写整数还车里程'
  const pickupMileage = order.value?.pickupMileage || 0
  if (form.mileage < pickupMileage) return `还车里程不能小于取车里程 ${pickupMileage} km`
  if (form.mileage > 2000000) return '还车里程超出允许范围'
  const slots = gridState?.slots || []
  const missing = slots.filter((s) => !s.objectKey)
  if (missing.length) return `请先上传：${missing.map((s) => s.title).join('、')}`
  if (form.damageFlag && !form.damageDesc.trim()) return '存在车损时请填写车损说明'
  if (form.damageFlag && !damageState?.slots?.[0]?.objectKey) return '存在车损时请上传车损部位照片'
  return ''
}

async function submit() {
  // 入口同步锁：确认框打开期间也必须锁住，快速双击不能弹出两个确认框/提交两次。
  if (submitting.value) return
  const error = validate()
  if (error) {
    ElMessage.warning(error)
    return
  }
  submitting.value = true
  try {
    await ElMessageBox.confirm('确认提交还车检查单？提交后车辆车况将进入结算或人工审核。', '提交还车检查', {
      type: 'warning',
      confirmButtonText: '确认提交',
      cancelButtonText: '再检查一下'
    })
  } catch {
    submitting.value = false
    return
  }
  // 确认框期间页面状态可能已被刷新：再次校验当前表单/订单仍可用
  const confirmError = validate()
  if (confirmError) {
    submitting.value = false
    ElMessage.warning(confirmError)
    return
  }
  try {
    const gridSlots = photoUploaderRef.value?.getState().slots || []
    const photos = gridSlots.map((s) => ({ category: s.category, objectKey: s.objectKey }))
    const damageSlot = damageUploaderRef.value?.getState().slots?.[0]
    if (form.damageFlag && damageSlot?.objectKey) photos.push({ category: 'DAMAGE', objectKey: damageSlot.objectKey })
    const result = await inspectionApi.submit(orderNo, {
      type: 'RETURN',
      mileage: form.mileage as number,
      energyLevel: form.energyLevel,
      cleanliness: form.cleanliness,
      damageFlag: form.damageFlag,
      damageDesc: form.damageDesc.trim(),
      photos
    })
    if (result.autoSettled) {
      await ElMessageBox.alert('车况检查通过，订单已自动完成结算，押金已按规则解冻。', '还车成功', { type: 'success' })
        .catch(() => {})
    } else {
      await ElMessageBox.alert('检查单已提交。车辆存在车损或脏污，押金继续冻结，等待车商或平台审核；审核结果可在订单详情查看。', '已提交人工审核', { type: 'info' })
        .catch(() => {})
    }
    router.push('/orders')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.inspection-page { background: var(--bg-soft); min-height: calc(100vh - 64px); padding: 0 20px 56px; }
.inspection-shell { max-width: var(--container); margin: 0 auto; }
.inspection-head { display: flex; justify-content: space-between; align-items: flex-end; gap: 16px; padding: 32px 0 22px; }
.eyebrow { color: var(--brand-deep); font-size: 11px; letter-spacing: 2px; font-weight: 600; }
.inspection-head h1 { font-size: 30px; font-weight: 500; margin-top: 6px; }
.inspection-head p { color: var(--muted); font-size: 13px; margin-top: 8px; }
.order-brief { display: flex; align-items: center; gap: 16px; background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 14px 18px; margin-bottom: 14px; }
.order-brief img { width: 104px; height: 66px; object-fit: cover; border-radius: 8px; }
.brief-main { display: flex; flex-direction: column; gap: 4px; flex: 1; min-width: 0; }
.brief-main b { font-size: 16px; }
.brief-main span, .brief-time span { font-size: 12px; color: var(--muted); }
.brief-time { display: flex; flex-direction: column; gap: 4px; text-align: right; border-left: 1px solid var(--line); padding-left: 18px; }
.brief-time b { font-size: 12px; color: var(--muted); }
.step-card { border-radius: 12px; border: 1px solid var(--line); margin-bottom: 14px; }
.step-card :deep(.el-card__header) { padding: 18px 22px; border-bottom-color: var(--line); }
.step-card :deep(.el-card__body) { padding: 22px; }
.step-title { display: flex; align-items: center; gap: 10px; }
.step-num { color: var(--brand-deep); font-size: 13px; font-weight: 700; letter-spacing: 1px; }
.step-title div { display: flex; flex-direction: column; gap: 3px; }
.step-title b { font-size: 15px; }
.step-title small { color: var(--muted); font-size: 11px; }
.photo-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 16px 20px; margin-bottom: 18px; }
.photo-uploader { width: 100%; display: block; }
.photo-uploader :deep(.el-upload) { width: 100%; display: block; }
.photo-box { position: relative; aspect-ratio: 16 / 10; border: 1px dashed #c9d0dc; border-radius: 10px; overflow: hidden; background: #f7f9fc; cursor: pointer; transition: border-color 0.2s; }
.photo-box:hover { border-color: var(--brand); }
.photo-box.filled { border-style: solid; }
.photo-box.loading { opacity: 0.55; }
.photo-box > img, .damage-upload > img { width: 100%; height: 100%; object-fit: cover; display: block; }
.photo-placeholder { height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; color: #8b98aa; font-size: 12px; }
.photo-change { position: absolute; inset: auto 0 0; padding: 6px; text-align: center; color: #fff; background: rgba(17, 24, 39, 0.55); font-size: 11px; display: flex; align-items: center; justify-content: center; gap: 4px; }
.photo-ok { position: absolute; left: 8px; top: 8px; display: inline-flex; align-items: center; gap: 3px; color: #fff; background: rgba(24, 160, 88, 0.9); border-radius: 20px; padding: 2px 8px; font-size: 10px; }
.photo-label { display: flex; flex-direction: column; gap: 3px; margin-top: 7px; }
.photo-label b { font-size: 13px; font-weight: 500; }
.photo-label span { font-size: 11px; color: var(--muted-2); }
.inspection-form :deep(.el-form-item) { margin-bottom: 22px; }
.field-tip { color: var(--muted); font-size: 12px; margin-left: 12px; line-height: 1.6; }
.energy-field { width: 100%; }
.energy-field .field-tip { display: block; margin: 4px 0 0; }
.damage-upload { position: relative; width: 220px; aspect-ratio: 16 / 10; border: 1px dashed #c9d0dc; border-radius: 10px; overflow: hidden; background: #f7f9fc; cursor: pointer; }
.submit-row { display: flex; align-items: center; justify-content: flex-end; gap: 24px; border-top: 1px solid var(--line); padding-top: 20px; }
.submit-note { flex: 1; color: var(--muted); font-size: 12px; line-height: 1.7; }
@media (max-width: 760px) {
  .inspection-page { padding: 0 12px 40px; }
  .inspection-head { flex-direction: column; align-items: flex-start; }
  .photo-grid { grid-template-columns: repeat(2, 1fr); gap: 12px; }
  .order-brief { flex-wrap: wrap; }
  .brief-time { border-left: none; padding-left: 0; text-align: left; flex-basis: 100%; flex-direction: row; gap: 10px; }
  .step-card :deep(.el-card__body) { padding: 16px; }
  .inspection-form { margin-left: -12px; }
  .inspection-form :deep(.el-form-item) { flex-direction: column; align-items: flex-start; }
  .inspection-form :deep(.el-form-item__label) { justify-content: flex-start; }
  .field-tip { display: block; margin: 6px 0 0; }
  .submit-row { flex-direction: column; align-items: stretch; }
}
</style>
