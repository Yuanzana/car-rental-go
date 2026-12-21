<template>
  <div>
    <div class="toolbar">
      <h3 class="page-title">订单监管</h3>
      <div class="filters">
        <el-select v-model="status" clearable placeholder="全部状态" style="width: 130px" @change="search">
          <el-option v-for="(label, code) in STATUS" :key="code" :label="label" :value="Number(code)" />
        </el-select>
        <el-input v-model="keyword" placeholder="订单号 / 车辆 / 租客" clearable style="width: 210px"
                  @keyup.enter="search" />
        <el-button @click="search">查询</el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table :data="orders" v-loading="loading">
        <el-table-column prop="orderNo" label="订单号" width="190" />
        <el-table-column prop="carTitle" label="车辆" min-width="150" show-overflow-tooltip />
        <el-table-column prop="userName" label="租客" width="100" />
        <el-table-column prop="merchantName" label="车商" width="140" show-overflow-tooltip />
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
        <el-table-column label="操作" width="130">
          <template #default="{ row }">
            <el-button v-if="row.status === 20" size="small" type="danger" @click="refund(row)">退款</el-button>
            <span v-else class="muted">—</span>
          </template>
        </el-table-column>
      </el-table>
      <div class="pager">
        <el-pagination layout="prev, pager, next" :total="total" :page-size="size"
                       :current-page="page" @current-change="changePage" />
      </div>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { adminApi } from '../../api/modules/admin'
import { ORDER_STATUS as STATUS, orderTagType as tagType } from '../../types/enums'
import type { AdminOrderItem } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatShortDateTime } from '../../utils/format'

const orders = ref<AdminOrderItem[]>([])
const loading = ref(false)
const status = ref<number | null>(null)
const keyword = ref('')
const page = ref(1)
const size = 10
const total = ref(0)

const short = (v?: string | null) => formatShortDateTime(v, '')

async function load() {
  loading.value = true
  try {
    const data = await adminApi.orders({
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

async function refund(row: AdminOrderItem) {
  let reason = ''
  try {
    const res = await ElMessageBox.prompt(
      `确认对订单 ${row.orderNo} 退款 ¥${row.totalAmount}（押金同步解冻）？`,
      '平台退款',
      { inputPlaceholder: '退款原因', type: 'warning' }
    )
    reason = res.value || '平台退款'
  } catch {
    return
  }
  try {
    await adminApi.refundOrder(row.orderNo, { reason })
    ElMessage.success('退款完成')
    load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(load)
</script>

<style scoped>
.filters {
  display: flex;
  gap: 8px;
}
.pager {
  display: flex;
  justify-content: center;
  margin-top: 10px;
}
</style>
