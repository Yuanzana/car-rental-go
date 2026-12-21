<template>
  <div class="appointments-page">
    <div class="page-shell">
      <div class="page-head">
        <div>
          <h1>我的预约</h1>
          <p>到店看车与上门试驾预约，可在这里查看进度或取消</p>
        </div>
        <el-button @click="load">刷新</el-button>
      </div>

      <div v-loading="loading" class="appt-list">
        <article v-for="a in list" :key="a.id" class="appt-card">
          <router-link :to="`/cars/${a.carId}`" class="appt-cover">
            <img :src="carImage({ title: a.carTitle, coverImg: a.coverImg })"
                 :alt="a.carTitle" loading="lazy" />
          </router-link>
          <div class="appt-body">
            <div class="appt-top">
              <router-link :to="`/cars/${a.carId}`"><h3>{{ a.carTitle }}</h3></router-link>
              <el-tag size="small" :type="tagType(a.status)">{{ STATUS[a.status] ?? a.status }}</el-tag>
            </div>
            <p class="appt-meta">
              {{ a.type === 2 ? '上门试驾' : '到店看车' }} · {{ short(a.appointTime) }}
            </p>
            <p class="appt-meta">{{ a.storeName || '门店以车商确认为准' }}</p>
            <p v-if="a.remark" class="appt-remark">备注：{{ a.remark }}</p>
            <div class="appt-foot">
              <span class="muted">提交于 {{ short(a.createTime) }}</span>
              <div class="appt-actions">
                <el-button size="small" @click="$router.push(`/cars/${a.carId}`)">查看车辆</el-button>
                <el-button v-if="a.status === 0 || a.status === 1" size="small" type="danger" plain
                           @click="cancel(a)">取消预约</el-button>
              </div>
            </div>
          </div>
        </article>
        <el-empty v-if="!loading && !list.length" description="还没有预约，去车辆详情页预约看车吧">
          <el-button type="primary" @click="$router.push('/cars')">去选车</el-button>
        </el-empty>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { appointmentApi } from '../../api/modules/appointment'
import { APPOINTMENT_STATUS as STATUS, appointmentTagType as tagType } from '../../types/enums'
import type { AppointmentItem } from '../../types/models'
import { errorMessage } from '../../utils/error'
import { formatDateTimeMinute } from '../../utils/format'
import { carImage } from '../../utils/images'

const list = ref<AppointmentItem[]>([])
const loading = ref(false)

const short = (v?: string | null) => formatDateTimeMinute(v, '')

async function load() {
  loading.value = true
  try {
    list.value = await appointmentApi.my()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    loading.value = false
  }
}

async function cancel(a: AppointmentItem) {
  try {
    await ElMessageBox.confirm(`确认取消《${a.carTitle}》${short(a.appointTime)} 的预约？`, '提示', { type: 'warning' })
  } catch {
    return
  }
  try {
    await appointmentApi.cancel(a.id)
    ElMessage.success('预约已取消')
    load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  }
}

onMounted(load)
</script>

<style scoped>
.appointments-page {
  background: var(--bg-soft);
  min-height: calc(100vh - 64px);
  padding-bottom: 56px;
}
.page-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  padding: 34px 0 20px;
}
.page-head h1 {
  font-size: 30px;
  font-weight: 500;
}
.page-head p {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.appt-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-height: 180px;
}
.appt-card {
  display: flex;
  gap: 18px;
  padding: 16px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
}
.appt-cover {
  width: 190px;
  flex-shrink: 0;
  aspect-ratio: 16 / 10;
  border-radius: 6px;
  overflow: hidden;
  background: #f3f5f8;
}
.appt-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.appt-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.appt-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.appt-top h3 {
  font-size: 17px;
  font-weight: 600;
  color: var(--ink);
}
.appt-meta {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.appt-remark {
  margin-top: 6px;
  color: var(--text);
  font-size: 13px;
}
.appt-foot {
  margin-top: auto;
  padding-top: 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.appt-actions {
  display: flex;
  gap: 8px;
}
@media (max-width: 640px) {
  .appt-card {
    flex-direction: column;
  }
  .appt-cover {
    width: 100%;
  }
  .appt-foot {
    flex-direction: column;
    align-items: flex-start;
  }
}
</style>
