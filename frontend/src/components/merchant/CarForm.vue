<template>
<el-dialog v-model="formVisible" :title="form.id ? '编辑车辆' : '发布车辆'" width="720px">
      <el-alert v-if="form.auditStatus === 2" type="error" :closable="false" show-icon class="audit-tip"
                :title="`审核驳回${form.auditRemark ? '：' + form.auditRemark : ''}，修改后保存将重新提交审核`" />
      <el-alert v-else-if="form.id && form.auditStatus === 1" type="info" :closable="false" show-icon class="audit-tip"
                title="编辑保存后车辆将下架并重新进入平台审核" />
      <el-form label-width="100px">
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="车辆名称">
              <el-input v-model="form.title" maxlength="120" show-word-limit
                        placeholder="宝马 3系 2023款 325Li（最多 120 个字符）" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="车牌" required>
              <el-input v-model="form.plateNo" placeholder="沪A·D8888（唯一）" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="取车网点">
              <el-select v-model="form.storeId" style="width: 100%" placeholder="请选择网点"
                         @change="syncCityFromStore">
                <el-option v-for="s in cityStores" :key="s.id" :label="s.name" :value="s.id" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="所在城市">
              <RegionPicker v-model="form.cityCode" @change="syncStoreFromCity" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="品牌">
              <el-select v-model="form.brandId" clearable style="width: 100%">
                <el-option v-for="b in brands" :key="b.id" :label="b.name" :value="b.id" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="车型分类">
              <el-select v-model="form.category" style="width: 100%">
                <el-option label="经济" :value="1" />
                <el-option label="舒适" :value="2" />
                <el-option label="豪华" :value="3" />
                <el-option label="SUV" :value="4" />
                <el-option label="MPV" :value="5" />
                <el-option label="新能源" :value="6" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="座位数">
              <el-input-number v-model="form.seatNum" :min="1" :max="9" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="变速箱">
              <el-select v-model="form.gearbox" style="width: 100%">
                <el-option label="自动" :value="1" />
                <el-option label="手动" :value="2" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="能源">
              <el-select v-model="form.energy" style="width: 100%">
                <el-option label="汽油" :value="1" />
                <el-option label="纯电" :value="2" />
                <el-option label="混动" :value="3" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="日租金">
              <el-input-number v-model="form.dayPrice" :min="1" :step="50" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="押金">
              <el-input-number v-model="form.deposit" :min="0" :step="500" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="表显里程">
              <el-input-number v-model="form.mileage" :min="0" :step="1000" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="排量/续航">
              <el-input v-model="form.displacement" placeholder="2.0T / CLTC 605km" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="标签">
              <el-input v-model="form.tags" maxlength="255" show-word-limit
                        placeholder="免费取消,不限里程（逗号分隔）" />
              <div class="field-tip">最多 10 个标签，每个不超过 20 个字符，总长度不超过 255 个字符</div>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="上牌日期">
              <el-date-picker v-model="form.registerDate" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="保险到期">
              <el-date-picker v-model="form.insuranceExpire" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="年检到期">
              <el-date-picker v-model="form.inspectExpire" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
            </el-form-item>
          </el-col>
          <el-col :span="24">
            <el-form-item label="封面图">
              <el-input v-model="form.coverImg" placeholder="图片地址，留空则按车型使用默认图" />
            </el-form-item>
          </el-col>
          <el-col :span="24">
            <el-form-item label="车辆描述">
              <el-input v-model="form.description" type="textarea" :rows="5" maxlength="2000" show-word-limit
                        placeholder="可点击列表中的「AI 文案」自动生成" />
            </el-form-item>
          </el-col>
        </el-row>
      </el-form>
      <el-alert type="info" :closable="false"
                title="发布或编辑后需平台审核，审核通过并上架后才会出现在租客端" />
      <template #footer>
        <el-button :disabled="saving" @click="formVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="saving" @click="submitForm">保存</el-button>
      </template>
    </el-dialog>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { merchantApi } from '../../api/modules/merchant'
import RegionPicker from '../car/RegionPicker.vue'
import type { Brand, MerchantCarItem, MerchantCarReq, MerchantStore } from '../../types/models'
import { errorMessage } from '../../utils/error'

const props = withDefaults(
  defineProps<{
    stores?: MerchantStore[]
    brands?: Brand[]
  }>(),
  { stores: () => [], brands: () => [] }
)
const emit = defineEmits<{ (e: 'saved'): void }>()

interface CarFormState {
  id: number | null
  auditStatus?: number
  auditRemark?: string | null
  title: string
  storeId: number | null
  cityCode: string
  brandId: number | null
  seriesId: number | null
  category: number
  plateNo: string
  seatNum: number
  gearbox: number
  energy: number
  displacement: string
  dayPrice: number | null
  deposit: number | null
  mileage: number | null
  registerDate: string | null
  insuranceExpire: string | null
  inspectExpire: string | null
  coverImg: string
  description: string
  tags: string
}

const formVisible = ref(false)
const saving = ref(false)
const form = reactive<CarFormState>({
  id: null,
  title: '',
  storeId: null,
  cityCode: '310100',
  brandId: null,
  seriesId: null,
  category: 1,
  plateNo: '',
  seatNum: 5,
  gearbox: 1,
  energy: 1,
  displacement: '',
  dayPrice: 199,
  deposit: 1000,
  mileage: 0,
  registerDate: null,
  insuranceExpire: null,
  inspectExpire: null,
  coverImg: '',
  description: '',
  tags: '免费取消,含基础保险'
})
const cityStores = computed(() => props.stores.filter((store) => store.cityCode === form.cityCode))

function resetForm() {
  const firstStore = props.stores[0]
  Object.assign(form, {
    id: null,
    auditStatus: undefined,
    auditRemark: undefined,
    title: '',
    storeId: firstStore?.id || null,
    cityCode: firstStore?.cityCode || '310100',
    brandId: null,
    seriesId: null,
    category: 1,
    plateNo: '',
    seatNum: 5,
    gearbox: 1,
    energy: 1,
    displacement: '',
    dayPrice: 199,
    deposit: 1000,
    mileage: 0,
    registerDate: null,
    insuranceExpire: null,
    inspectExpire: null,
    coverImg: '',
    description: '',
    tags: '免费取消,含基础保险'
  })
}

function syncCityFromStore(storeId: number | null) {
  const store = props.stores.find((item) => item.id === storeId)
  if (store) form.cityCode = store.cityCode
}

function syncStoreFromCity() {
  form.storeId = cityStores.value[0]?.id || null
}

function openCreate() {
  resetForm()
  formVisible.value = true
}

async function openEdit(row: MerchantCarItem, ai = false) {
  try {
    // 车商专用详情：公开的 /api/cars/{id} 只返回已上架车且不含车牌，
    // 用它会导致下架 / 待审 / 被驳回的车打不开编辑，且每次保存都会清空车牌（R-03）
    const detail = await merchantApi.carDetail(row.id)
    resetForm()
    Object.assign(form, {
      id: row.id,
      auditStatus: detail.auditStatus ?? row.auditStatus,
      auditRemark: detail.auditRemark ?? row.auditRemark,
      title: detail.title,
      storeId: detail.storeId,
      cityCode: detail.cityCode,
      brandId: detail.brandId || null,
      seriesId: detail.seriesId || null,
      category: detail.category || 1,
      plateNo: detail.plateNo || '',
      seatNum: detail.seatNum || 5,
      gearbox: detail.gearbox || 1,
      energy: detail.energy || 1,
      displacement: detail.displacement || '',
      dayPrice: Number(detail.dayPrice),
      deposit: Number(detail.deposit),
      mileage: detail.mileage || 0,
      registerDate: detail.registerDate ? String(detail.registerDate).slice(0, 10) : null,
      insuranceExpire: detail.insuranceExpire ? String(detail.insuranceExpire).slice(0, 10) : null,
      inspectExpire: detail.inspectExpire ? String(detail.inspectExpire).slice(0, 10) : null,
      coverImg: detail.coverImg || '',
      description: detail.description || '',
      tags: detail.tags || ''
    })
    formVisible.value = true
    if (ai) await generateDescription(row.id)
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

async function submitForm() {
  if (saving.value) return
  const title = String(form.title || '').trim()
  if (!title) {
    ElMessage.warning('请填写车辆名称')
    return
  }
  if (title.length > 120) {
    ElMessage.warning('车辆名称长度不能超过 120 个字符')
    return
  }
  const description = String(form.description || '')
  if (description.length > 2000) {
    ElMessage.warning('车辆描述不能超过 2000 字')
    return
  }
  // 后端约定：tags 为逗号分隔字符串，总长 ≤255、最多 10 个；前端再限制单标签 ≤20 字符
  const rawTags = String(form.tags || '').trim()
  if (rawTags.length > 255) {
    ElMessage.warning('车辆标签总长度不能超过 255 个字符')
    return
  }
  const tagList = rawTags.split(/[,，]/).map((s) => s.trim()).filter(Boolean)
  if (tagList.length > 10) {
    ElMessage.warning('车辆标签最多 10 个')
    return
  }
  const longTag = tagList.find((t) => t.length > 20)
  if (longTag) {
    ElMessage.warning(`单个车辆标签不能超过 20 个字符：${longTag.slice(0, 24)}${longTag.length > 24 ? '…' : ''}`)
    return
  }
  if (!String(form.plateNo || '').trim()) {
    ElMessage.warning('请填写车牌号')
    return
  }
  if (!form.storeId) {
    ElMessage.warning('当前城市暂无可用网点，请选择已有网点的城市，或先联系平台新增网点')
    return
  }
  saving.value = true
  try {
    const payload: MerchantCarReq = {
      title,
      storeId: form.storeId,
      cityCode: form.cityCode,
      brandId: form.brandId,
      seriesId: form.seriesId,
      category: form.category,
      plateNo: form.plateNo,
      seatNum: form.seatNum,
      gearbox: form.gearbox,
      energy: form.energy,
      displacement: form.displacement,
      dayPrice: form.dayPrice,
      deposit: form.deposit,
      mileage: form.mileage,
      registerDate: form.registerDate,
      insuranceExpire: form.insuranceExpire,
      inspectExpire: form.inspectExpire,
      coverImg: form.coverImg,
      description,
      tags: tagList.join(',')
    }
    if (form.id) {
      await merchantApi.updateCar(form.id, payload)
      ElMessage.success('已保存，等待平台重新审核')
    } else {
      await merchantApi.createCar(payload)
      ElMessage.success('已提交，等待平台审核')
    }
    formVisible.value = false
    emit('saved')
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

async function generateDescription(carId: number) {
  try {
    const data = await merchantApi.aiDescription(carId)
    form.description = data.text || form.description
    ElMessage.success('文案已生成，可直接修改后保存')
    if (String(form.description || '').length > 2000) {
      ElMessage.warning('生成的文案超过 2000 字，请删减后再保存')
    }
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

defineExpose({ openCreate, openEdit })
void onBeforeUnmount
</script>

<style scoped>
.audit-tip {
  margin-bottom: 12px;
}
.field-tip {
  width: 100%;
  margin-top: 4px;
  color: var(--muted, #909399);
  font-size: 11px;
  line-height: 1.5;
}
</style>
