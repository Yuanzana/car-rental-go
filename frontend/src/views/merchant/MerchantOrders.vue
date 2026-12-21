<template>
  <div>
    <div class="toolbar">
      <h3 class="page-title">订单核销</h3>
      <div class="filters">
        <el-select v-model="status" clearable placeholder="全部状态" style="width: 130px" @change="search">
          <el-option v-for="(label, code) in STATUS" :key="code" :label="label" :value="Number(code)" />
        </el-select>
        <el-input v-model="keyword" placeholder="订单号 / 车辆 / 租客" clearable style="width: 200px"
                  @keyup.enter="search" />
        <el-button type="primary" @click="search">查询</el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table :data="orders" v-loading="loading" empty-text="暂无订单">
        <el-table-column prop="orderNo" label="订单号" width="190" />
        <el-table-column prop="carTitle" label="车辆" min-width="150" show-overflow-tooltip />
        <el-table-column label="租客" width="120">
          <template #default="{ row }">{{ row.userName }}<br /><span class="muted">{{ row.userPhone }}</span></template>
        </el-table-column>
        <el-table-column label="租期" width="200">
          <template #default="{ row }">{{ short(row.startTime) }} ~ {{ short(row.endTime) }}</template>
        </el-table-column>
        <el-table-column label="金额" width="95">
          <template #default="{ row }">¥{{ row.totalAmount }}</template>
        </el-table-column>
        <el-table-column label="状态" width="95">
          <template #default="{ row }">
            <el-tag size="small" :type="tagType(row.status)">{{ STATUS[row.status] || row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="170">
          <template #default="{ row }">
            <el-button v-if="row.status === 20" size="small" type="primary" @click="openAction(row, 'pickup')">取车核销</el-button>
            <el-button v-if="row.status === 30 || row.status === 40 || row.status === 90" size="small" type="success"
                       @click="goInspection(row)">{{ row.status === 90 ? '审核检查单' : '查看检查单' }}</el-button>
            <span v-if="![20, 30, 40, 90].includes(row.status)" class="muted">—</span>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination layout="prev, pager, next" :total="total" :page-size="size"
                       :current-page="page" @current-change="changePage" />
      </div>
    </el-card>

    <el-dialog v-model="actionVisible" title="取车核销" width="420px">
      <el-form label-width="90px">
        <el-form-item label="订单号">{{ actionRow?.orderNo }}</el-form-item>
        <el-form-item label="车辆">{{ actionRow?.carTitle }}</el-form-item>
        <el-form-item label="取车里程" required>
          <el-input-number v-model="actionForm.mileage" :min="0" :step="100" style="width: 100%" />
          <span class="muted">km</span>
        </el-form-item>
        <el-form-item label="取车油/电量" required>
          <el-slider v-model="actionForm.energyLevel" :min="0" :max="100" show-input />
        </el-form-item>
        <el-alert type="info" :closable="false"
                  title="请如实登记取车里程与电量；还车由租客提交带照片的检查单，异常单需商家审核。" />
      </el-form>
      <template #footer>
        <el-button @click="actionVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitAction">确认</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useRouter } from 'vue-router'
import { merchantApi } from '../../api/modules/merchant'
import { ORDER_STATUS as STATUS, orderTagType as tagType } from '../../types/enums'
import type { MerchantOrderItem } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatShortDateTime } from '../../utils/format'

const orders = ref<MerchantOrderItem[]>([])
const loading = ref(false)
const status = ref<number | null>(null)
const keyword = ref('')
const page = ref(1)
const size = 10
const total = ref(0)

const actionVisible = ref(false)
const actionRow = ref<MerchantOrderItem | null>(null)
const submitting = ref(false)
const actionForm = reactive<{ mileage: number | null; energyLevel: number }>({ mileage: null, energyLevel: 80 })
const router = useRouter()

const short = (v?: string | null) => formatShortDateTime(v, '')

async function load() {
  loading.value = true
  try {
    const data = await merchantApi.orders({
      page: page.value,
      size,
      status: status.value,
      keyword: keyword.value
    })
    orders.value = data.records || []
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

function openAction(row: MerchantOrderItem, _m?: string) {
  actionRow.value = row
  actionForm.mileage = null
  actionForm.energyLevel = 80
  actionVisible.value = true
}

function goInspection(row: MerchantOrderItem) {
  router.push({ path: '/merchant/inspections', query: { orderNo: row.orderNo } })
}

async function submitAction() {
  if (!actionRow.value) return
  const mileage = actionForm.mileage
  if (mileage === null || !Number.isInteger(mileage) || mileage < 0) {
    ElMessage.warning('请填写有效的取车里程（整数 km）')
    return
  }
  if (!Number.isInteger(actionForm.energyLevel) || actionForm.energyLevel < 0 || actionForm.energyLevel > 100) {
    ElMessage.warning('请填写 0–100 的取车油/电量')
    return
  }
  submitting.value = true
  try {
    await merchantApi.pickup(actionRow.value.orderNo, {
      mileage,
      energyLevel: actionForm.energyLevel
    })
    ElMessage.success('取车核销完成，订单进入租用中')
    actionVisible.value = false
    load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    submitting.value = false
  }
}

onMounted(load)
</script>

<style scoped>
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
</style>
