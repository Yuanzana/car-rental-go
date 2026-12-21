<template>
  <div>
    <div class="toolbar">
      <h3 class="page-title">车辆管理</h3>
      <div class="filters">
        <el-select v-model="status" clearable placeholder="全部状态" style="width: 130px" @change="search">
          <el-option label="下架" :value="0" />
          <el-option label="上架" :value="1" />
          <el-option label="维护中" :value="2" />
        </el-select>
        <el-input v-model="keyword" placeholder="车名 / 车牌" clearable style="width: 180px"
                  @keyup.enter="search" />
        <el-button @click="search">查询</el-button>
        <el-button type="primary" @click="openCreate">发布车辆</el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table :data="cars" v-loading="loading" empty-text="还没有车辆，点击右上角发布">
        <el-table-column prop="title" label="车辆" min-width="170" show-overflow-tooltip />
        <el-table-column prop="plateNo" label="车牌" width="110" />
        <el-table-column prop="storeName" label="网点" width="130" />
        <el-table-column label="日租金" width="95">
          <template #default="{ row }">¥{{ row.dayPrice }}</template>
        </el-table-column>
        <el-table-column label="押金" width="95">
          <template #default="{ row }">¥{{ row.deposit }}</template>
        </el-table-column>
        <el-table-column label="上架状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 1 ? 'success' : row.status === 2 ? 'warning' : 'info'">
              {{ STATUS[row.status] }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column label="审核" width="110">
          <template #default="{ row }">
            <el-tooltip :content="row.auditRemark || '平台审核结果'" placement="top">
              <el-tag size="small" :type="row.auditStatus === 1 ? 'success' : row.auditStatus === 2 ? 'danger' : 'warning'">
                {{ AUDIT[row.auditStatus] }}
              </el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="310">
          <template #default="{ row }">
            <el-button size="small" @click="openEdit(row)">编辑</el-button>
            <el-button size="small" @click="openCalendar(row)">日历</el-button>
            <el-button size="small" @click="aiDescription(row)">AI 文案</el-button>
            <el-dropdown @command="(cmd: number | string) => changeStatus(row, Number(cmd))" style="margin-left: 8px">
              <el-button size="small">状态 ▾</el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item :command="1">上架</el-dropdown-item>
                  <el-dropdown-item :command="0">下架</el-dropdown-item>
                  <el-dropdown-item :command="2">维护中</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination layout="prev, pager, next" :total="total" :page-size="size"
                       :current-page="page" @current-change="changePage" />
      </div>
    </el-card>

    <CarForm ref="carFormRef" :stores="stores" :brands="brands" @saved="load" />
    <CalendarDialog ref="calendarDialogRef" @updated="load" />
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { merchantApi } from '../../../api/modules/merchant'
import { publicApi } from '../../../api/modules/public'
import CalendarDialog from '../../../components/merchant/CalendarDialog.vue'
import CarForm from '../../../components/merchant/CarForm.vue'
import { AUDIT_STATUS as AUDIT, CAR_STATUS_LABEL as STATUS } from '../../../types/enums'
import type { Brand, MerchantCarItem, MerchantStore } from '../../../types/models'
import { errorMessage } from '../../../utils/error'

const cars = ref<MerchantCarItem[]>([])
const loading = ref(false)
const status = ref<number | null>(null)
const keyword = ref('')
const page = ref(1)
const size = 10
const total = ref(0)
const stores = ref<MerchantStore[]>([])
const brands = ref<Brand[]>([])

type CarFormInstance = {
  openCreate: () => void
  openEdit: (row: MerchantCarItem, ai?: boolean) => Promise<void>
}
type CalendarDialogInstance = { open: (row: MerchantCarItem) => void }
const carFormRef = ref<CarFormInstance | null>(null)
const calendarDialogRef = ref<CalendarDialogInstance | null>(null)

async function load() {
  loading.value = true
  try {
    const data = await merchantApi.cars({
      page: page.value,
      size,
      status: status.value,
      keyword: keyword.value
    })
    cars.value = data.records || []
    total.value = data.total || 0
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

function search() {
  page.value = 1
  load()
}

function changePage(p: number) {
  page.value = p
  load()
}

function openCreate() {
  carFormRef.value?.openCreate()
}

function openEdit(row: MerchantCarItem) {
  void carFormRef.value?.openEdit(row)
}

function aiDescription(row: MerchantCarItem) {
  // openEdit 内部已捕获并提示错误
  void carFormRef.value?.openEdit(row, true)
}

function openCalendar(row: MerchantCarItem) {
  calendarDialogRef.value?.open(row)
}

async function changeStatus(row: MerchantCarItem, value: number) {
  try {
    await merchantApi.changeCarStatus(row.id, value)
    ElMessage.success('状态已更新')
    load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(async () => {
  try {
    const profile = await merchantApi.profile()
    stores.value = profile.stores || []
  } catch {
    stores.value = []
  }
  try {
    brands.value = await publicApi.brands()
  } catch {
    brands.value = []
  }
  load()
})
</script>

<style scoped>
.audit-tip {
  margin-bottom: 12px;
}
.filters {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.pager {
  display: flex;
  justify-content: center;
  margin-top: 10px;
}
.field-tip {
  width: 100%;
  margin-top: 4px;
  color: var(--muted, #909399);
  font-size: 11px;
  line-height: 1.5;
}
</style>
