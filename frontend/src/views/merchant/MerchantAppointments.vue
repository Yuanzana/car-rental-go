<template>
  <div>
    <div class="toolbar">
      <h3 class="page-title">预约处理</h3>
      <div class="filters">
        <el-select v-model="status" clearable placeholder="全部状态" style="width: 130px" @change="load">
          <el-option label="待确认" :value="0" />
          <el-option label="已确认" :value="1" />
          <el-option label="已完成" :value="2" />
          <el-option label="已取消" :value="3" />
        </el-select>
        <el-button @click="load">刷新</el-button>
      </div>
    </div>

    <el-card shadow="never">
      <el-table :data="list" v-loading="loading" empty-text="暂无预约">
        <el-table-column prop="carTitle" label="车辆" min-width="160" show-overflow-tooltip />
        <el-table-column prop="userName" label="租客" width="110" />
        <el-table-column prop="userPhone" label="联系电话" width="130" />
        <el-table-column label="预约时间" width="170">
          <template #default="{ row }">{{ short(row.appointTime) }}</template>
        </el-table-column>
        <el-table-column label="类型" width="95">
          <template #default="{ row }">{{ row.type === 2 ? '上门试驾' : '到店看车' }}</template>
        </el-table-column>
        <el-table-column label="状态" width="95">
          <template #default="{ row }">
            <el-tag size="small" :type="tagType(row.status)">{{ STATUS[row.status] }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="备注" min-width="140" show-overflow-tooltip />
        <el-table-column label="操作" width="190">
          <template #default="{ row }">
            <el-button v-if="row.status === 0" size="small" type="primary" @click="update(row, 1)">确认</el-button>
            <el-button v-if="row.status === 1" size="small" type="success" @click="update(row, 2)">完成</el-button>
            <el-button v-if="row.status === 0 || row.status === 1" size="small" @click="update(row, 3)">取消</el-button>
            <span v-if="row.status >= 2" class="muted">—</span>
          </template>
        </el-table-column>
      </el-table>
    </el-card>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { merchantApi } from '../../api/modules/merchant'
import { APPOINTMENT_STATUS as STATUS, appointmentTagType as tagType } from '../../types/enums'
import type { MerchantAppointmentItem } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatDateTimeMinute } from '../../utils/format'

const list = ref<MerchantAppointmentItem[]>([])
const status = ref<number | null>(null)
const loading = ref(false)

const short = (v?: string | null) => formatDateTimeMinute(v, '')

async function load() {
  loading.value = true
  try {
    const data = await merchantApi.appointments({
      page: 1,
      size: 100,
      status: status.value
    })
    list.value = data.records || []
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

async function update(row: MerchantAppointmentItem, value: number) {
  try {
    await merchantApi.updateAppointmentStatus(row.id, value)
    ElMessage.success('预约状态已更新')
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
</style>
