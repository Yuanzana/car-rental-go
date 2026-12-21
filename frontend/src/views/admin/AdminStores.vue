<template>
  <div>
    <div class="toolbar">
      <h3 class="page-title">网点管理</h3>
      <div class="filters">
        <el-button @click="load">刷新</el-button>
        <el-button type="primary" @click="openCreate">新增网点</el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table :data="stores" v-loading="loading" empty-text="还没有取还车网点">
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="网点名称" min-width="150" show-overflow-tooltip />
        <el-table-column prop="merchantName" label="所属车商" min-width="130" show-overflow-tooltip />
        <el-table-column label="所在城市" width="150" show-overflow-tooltip>
          <template #default="{ row }">{{ cityName(row.cityCode, row.cityCode || '未知') }}</template>
        </el-table-column>
        <el-table-column prop="address" label="地址" min-width="200" show-overflow-tooltip />
        <el-table-column prop="phone" label="电话" width="130" />
        <el-table-column label="营业时间" width="110">
          <template #default="{ row }">{{ row.openTime }} - {{ row.closeTime }}</template>
        </el-table-column>
        <el-table-column label="异地还车" width="95">
          <template #default="{ row }">
            <el-tag size="small" :type="row.supportReturn === 1 ? 'success' : 'info'">
              {{ row.supportReturn === 1 ? '支持' : '不支持' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="85">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : 'danger'">
              {{ row.status === 1 ? '营业' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90">
          <template #default="{ row }">
            <el-button size="small" @click="openEdit(row)">编辑</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination layout="total, prev, pager, next" :total="total" :page-size="size"
                       :current-page="page" @current-change="changePage" />
      </div>
    </el-card>

    <el-dialog v-model="visible" :title="editing ? '编辑网点' : '新增网点'" width="620px">
      <el-form label-width="96px">
        <el-form-item label="所属车商" required>
          <el-select v-model="form.merchantId" filterable placeholder="选择车商" style="width: 100%">
            <el-option v-for="m in merchants" :key="m.id" :value="m.id"
                       :label="`${m.name}（#${m.id}）`" />
          </el-select>
        </el-form-item>
        <el-row :gutter="10">
          <el-col :span="14">
            <el-form-item label="网点名称" required>
              <el-input v-model="form.name" placeholder="如：虹桥机场店" />
            </el-form-item>
          </el-col>
          <el-col :span="10">
            <el-form-item label="所在城市" required>
              <RegionPicker v-model="form.cityCode" placeholder="请选择省 / 市" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="地址">
          <el-input v-model="form.address" placeholder="详细地址" />
        </el-form-item>
        <el-row :gutter="10">
          <el-col :span="12">
            <el-form-item label="联系电话">
              <el-input v-model="form.phone" placeholder="021-00000000" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="经度" label-width="50px">
              <el-input v-model="form.lng" placeholder="121.4737" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="纬度" label-width="50px">
              <el-input v-model="form.lat" placeholder="31.2304" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="10">
          <el-col :span="10">
            <el-form-item label="开门时间">
              <el-input v-model="form.openTime" placeholder="08:00" />
            </el-form-item>
          </el-col>
          <el-col :span="10">
            <el-form-item label="关门时间">
              <el-input v-model="form.closeTime" placeholder="20:00" />
            </el-form-item>
          </el-col>
          <el-col :span="4">
            <el-form-item label="状态" label-width="50px">
              <el-select v-model="form.status">
                <el-option label="营业" :value="1" />
                <el-option label="停用" :value="0" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="异地还车">
          <el-switch v-model="form.supportReturn" :active-value="1" :inactive-value="0" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submit">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { adminApi } from '../../api/modules/admin'
import RegionPicker from '../../components/car/RegionPicker.vue'
import type { AdminMerchantItem, AdminStoreItem, AdminStoreReq } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { cityName } from '../../utils/regions'

interface StoreForm {
  merchantId: number | null
  name: string
  cityCode: string
  address: string
  phone: string
  lng: string
  lat: string
  openTime: string
  closeTime: string
  supportReturn: number
  status: number
}

const stores = ref<AdminStoreItem[]>([])
const merchants = ref<AdminMerchantItem[]>([])
const loading = ref(false)
const page = ref(1)
const size = 20
const total = ref(0)
const visible = ref(false)
const saving = ref(false)
const editing = ref<AdminStoreItem | null>(null)
const form = reactive<StoreForm>({
  merchantId: null,
  name: '',
  cityCode: '310100',
  address: '',
  phone: '',
  lng: '',
  lat: '',
  openTime: '08:00',
  closeTime: '20:00',
  supportReturn: 1,
  status: 1
})

async function load() {
  loading.value = true
  try {
    const data = await adminApi.stores({ page: page.value, size })
    stores.value = data.records || []
    total.value = data.total || 0
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

function changePage(value: number) {
  page.value = value
  load()
}

async function loadMerchants() {
  try {
    const data = await adminApi.merchants({ page: 1, size: 100 })
    merchants.value = data.records || []
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

function resetForm() {
  Object.assign(form, {
    merchantId: merchants.value[0]?.id ?? null,
    name: '',
    cityCode: '310100',
    address: '',
    phone: '',
    lng: '',
    lat: '',
    openTime: '08:00',
    closeTime: '20:00',
    supportReturn: 1,
    status: 1
  })
}

function openCreate() {
  editing.value = null
  resetForm()
  visible.value = true
}

function openEdit(row: AdminStoreItem) {
  editing.value = row
  Object.assign(form, {
    merchantId: row.merchantId,
    name: row.name || '',
    cityCode: row.cityCode || '310100',
    address: row.address || '',
    phone: row.phone || '',
    lng: row.lng == null ? '' : String(row.lng),
    lat: row.lat == null ? '' : String(row.lat),
    openTime: row.openTime || '08:00',
    closeTime: row.closeTime || '20:00',
    supportReturn: row.supportReturn === 1 ? 1 : 0,
    status: row.status === 0 ? 0 : 1
  })
  visible.value = true
}

const toCoord = (v: string): number | null => {
  const text = String(v ?? '').trim()
  if (!text) return null
  const num = Number(text)
  return Number.isFinite(num) ? num : NaN
}

async function submit() {
  if (!form.merchantId || !form.name.trim() || !form.cityCode.trim()) {
    ElMessage.warning('所属车商、网点名称与所在城市不能为空')
    return
  }
  const lng = toCoord(form.lng)
  const lat = toCoord(form.lat)
  if (Number.isNaN(lng) || Number.isNaN(lat)) {
    ElMessage.warning('经纬度必须是数字，或留空')
    return
  }
  const body: AdminStoreReq = {
    merchantId: form.merchantId,
    name: form.name.trim(),
    cityCode: form.cityCode.trim(),
    address: form.address.trim() || null,
    phone: form.phone.trim() || null,
    lng,
    lat,
    openTime: form.openTime || '08:00',
    closeTime: form.closeTime || '20:00',
    supportReturn: form.supportReturn,
    status: form.status
  }
  saving.value = true
  try {
    if (editing.value) {
      await adminApi.updateStore(editing.value.id, body)
      ElMessage.success('网点已更新')
    } else {
      await adminApi.createStore(body)
      ElMessage.success('网点已创建')
    }
    visible.value = false
    load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    saving.value = false
  }
}

onMounted(() => {
  load()
  loadMerchants()
})
</script>

<style scoped>
.filters {
  display: flex;
  gap: 8px;
}
.pager {
  display: flex;
  justify-content: center;
  margin-top: 16px;
}
</style>
