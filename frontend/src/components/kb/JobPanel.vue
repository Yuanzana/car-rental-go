<template>
  <div class="job-panel">
    <div class="panel-toolbar">
      <div class="panel-title">
        <b>入库任务</b>
        <span class="muted">最近任务 · 进行中每 3 秒自动刷新</span>
      </div>
      <div class="filters">
        <el-select v-model="statusFilter" clearable placeholder="全部状态" style="width: 130px" @change="search">
          <el-option v-for="(label, code) in KB_JOB_STATUS_LABEL" :key="code" :label="label" :value="code" />
        </el-select>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
    </div>

    <el-table :data="jobs" v-loading="loading" empty-text="暂无任务记录">
      <el-table-column prop="id" label="ID" width="68" />
      <el-table-column label="类型" width="104">
        <template #default="{ row }">{{ KB_JOB_TYPE_LABEL[row.jobType] || row.jobType }}</template>
      </el-table-column>
      <el-table-column label="文档" min-width="170" show-overflow-tooltip>
        <template #default="{ row }">
          <span v-if="row.docId">#{{ row.docId }} {{ row.docTitle || '' }}</span>
          <span v-else class="muted">全部文档</span>
        </template>
      </el-table-column>
      <el-table-column label="状态" width="92">
        <template #default="{ row }">
          <el-tag size="small" :type="kbJobStatusTagType(row.status)">{{ KB_JOB_STATUS_LABEL[row.status] || row.status }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="尝试次数" width="88">
        <template #default="{ row }">{{ row.attempts }} / {{ row.maxAttempts }}</template>
      </el-table-column>
      <el-table-column label="错误" min-width="200" show-overflow-tooltip>
        <template #default="{ row }">
          <span :class="{ 'error-text': !!row.error }">{{ row.error || '—' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="创建时间" width="160">
        <template #default="{ row }">{{ time(row.createTime) }}</template>
      </el-table-column>
      <el-table-column label="结束时间" width="160">
        <template #default="{ row }">{{ time(row.finishTime) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="86" fixed="right">
        <template #default="{ row }">
          <el-button v-if="row.status === 'FAILED'" size="small" type="primary"
                     :loading="retryingId === row.id" @click="retry(row)">重试</el-button>
          <span v-else class="muted">—</span>
        </template>
      </el-table-column>
    </el-table>
    <div v-if="total > size" class="pager">
      <el-pagination layout="prev, pager, next" :total="total" :page-size="size"
                     :current-page="page" @current-change="changePage" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { kbApi } from '../../api/modules/kb'
import {
  KB_JOB_STATUS_LABEL,
  KB_JOB_TYPE_LABEL,
  kbJobStatusTagType
} from '../../types/enums'
import type { KbJob } from '../../types/kb'
import { errorMessage } from '../../utils/error'
import { formatDateTimeMinute } from '../../utils/format'

const emit = defineEmits<{ (e: 'retried'): void }>()

const jobs = ref<KbJob[]>([])
const total = ref(0)
const page = ref(1)
const size = 20
const statusFilter = ref('')
const loading = ref(false)
const retryingId = ref<number | null>(null)
let pollTimer: ReturnType<typeof setTimeout> | null = null
let loadSeq = 0
let unmounted = false

const hasActive = computed(() => jobs.value.some((j) => j.status === 'PENDING' || j.status === 'RUNNING'))

function time(v?: string | null) {
  return formatDateTimeMinute(v, '—')
}

function stopPolling() {
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
}

function schedulePolling() {
  stopPolling()
  if (unmounted || !hasActive.value) return
  pollTimer = setTimeout(() => {
    pollTimer = null
    void load()
  }, 3000)
}

async function load() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const data = await kbApi.jobs({ page: page.value, size, status: statusFilter.value })
    if (seq !== loadSeq) return
    jobs.value = data.records || []
    total.value = data.total || 0
  } catch (e) {
    if (seq !== loadSeq) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === loadSeq) {
      loading.value = false
      schedulePolling()
    }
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

async function retry(job: KbJob) {
  if (retryingId.value !== null) return
  retryingId.value = job.id
  try {
    await kbApi.retryJob(job.id)
    ElMessage.success(`已重试任务 #${job.id}`)
    emit('retried')
    await load()
  } catch (e) {
    ElMessage.error(errorMessage(e))
  } finally {
    retryingId.value = null
  }
}

onMounted(load)
onBeforeUnmount(() => {
  unmounted = true
  stopPolling()
})

defineExpose({ reload: load })
</script>

<style scoped>
.panel-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.panel-title {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-wrap: wrap;
}
.panel-title b {
  font-size: 14px;
}
.filters {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.error-text {
  color: var(--danger);
}
.pager {
  display: flex;
  justify-content: center;
  margin-top: 12px;
}
</style>
