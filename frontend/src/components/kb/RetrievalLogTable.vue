<template>
  <div class="retrieval-log-table">
    <div class="panel-toolbar">
      <div class="panel-title">
        <b>检索日志</b>
        <span class="muted">对话中的知识库检索记录：每个候选的完整轨迹</span>
      </div>
      <div class="filters">
        <el-checkbox v-model="onlyWeb" @change="search">只看走了外网</el-checkbox>
        <el-input v-model="sessionIdFilter" placeholder="会话 ID" clearable style="width: 160px"
                  @keyup.enter="search" />
        <el-button type="primary" @click="search">查询</el-button>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
    </div>

    <el-table :data="logs" v-loading="loading" row-key="id" empty-text="暂无检索日志">
      <el-table-column type="expand">
        <template #default="{ row }">
          <div class="log-expand">
            <div v-if="row.rewrittenQueries?.length" class="expand-line">
              <b>改写查询：</b>
              <el-tag v-for="(q, i) in row.rewrittenQueries" :key="i" size="small" effect="plain" class="rewrite-tag">{{ q }}</el-tag>
            </div>
            <div v-if="row.keptChunkIds?.length" class="expand-line">
              <b>最终保留片段：</b>
              <el-tag v-for="id in row.keptChunkIds" :key="id" size="small" type="success" effect="plain" class="rewrite-tag">#{{ id }}</el-tag>
            </div>
            <div v-if="row.webSources?.length" class="expand-line">
              <b>外网来源：</b>
              <span v-for="(w, i) in row.webSources" :key="i" class="web-source">
                <template v-if="isHttpUrl(w.url)">
                  <a :href="w.url" rel="noopener noreferrer" target="_blank">{{ w.title || w.site }}</a>
                </template>
                <template v-else>{{ w.title || w.site }}</template>
                <span v-if="w.site" class="muted">（{{ w.site }}）</span>
              </span>
            </div>
            <div v-if="row.hits?.length" class="trajectory">
              <b>候选轨迹（{{ row.hits.length }} 条）：</b>
              <el-table :data="row.hits" size="small" class="trajectory-table">
                <el-table-column prop="chunkId" label="片段" width="80" />
                <el-table-column prop="docId" label="文档" width="76" />
                <el-table-column label="向量排名" width="86"><template #default="{ row: h }">{{ h.denseRank ?? '—' }}</template></el-table-column>
                <el-table-column label="关键词排名" width="94"><template #default="{ row: h }">{{ h.sparseRank ?? '—' }}</template></el-table-column>
                <el-table-column label="融合排名" width="86"><template #default="{ row: h }">{{ h.fusedRank ?? '—' }}</template></el-table-column>
                <el-table-column label="重排分" width="90"><template #default="{ row: h }">{{ h.rerankScore != null ? Number(h.rerankScore).toFixed(4) : '—' }}</template></el-table-column>
                <el-table-column label="相关性" width="100">
                  <template #default="{ row: h }">
                    <el-tag v-if="h.grade" size="small" :type="kbGradeTagType(h.grade)" effect="plain">{{ KB_GRADE_LABEL[h.grade] || h.grade }}</el-tag>
                    <span v-else class="muted">—</span>
                  </template>
                </el-table-column>
              </el-table>
            </div>
            <div v-else class="muted">无候选轨迹</div>
            <div v-if="timingText(row)" class="expand-line muted">耗时：{{ timingText(row) }}</div>
          </div>
        </template>
      </el-table-column>
      <el-table-column prop="id" label="ID" width="66" />
      <el-table-column label="时间" width="160">
        <template #default="{ row }">{{ time(row.createTime) }}</template>
      </el-table-column>
      <el-table-column prop="userId" label="用户" width="72" />
      <el-table-column prop="question" label="问题" min-width="220" show-overflow-tooltip />
      <el-table-column label="改写次数" width="86">
        <template #default="{ row }">{{ row.rewrites ?? 0 }}</template>
      </el-table-column>
      <el-table-column label="外网兜底" width="96">
        <template #default="{ row }">
          <el-tag size="small" :type="isWebFallback(row) ? 'warning' : 'info'" effect="plain">
            {{ isWebFallback(row) ? '走了外网' : '未走外网' }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="回答有据" width="104">
        <template #default="{ row }">
          <el-tag size="small" :type="groundedTag(row).type" effect="plain">{{ groundedTag(row).label }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="候选数" width="76">
        <template #default="{ row }">{{ row.hits?.length || 0 }}</template>
      </el-table-column>
      <el-table-column label="耗时" width="86">
        <template #default="{ row }">{{ formatMs(row.latencyMs) }}</template>
      </el-table-column>
      <el-table-column label="会话" width="140" show-overflow-tooltip>
        <template #default="{ row }">
          <span class="muted">{{ row.sessionId || '—' }}</span>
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
import { onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { kbApi } from '../../api/modules/kb'
import { KB_GRADE_LABEL, kbGradeTagType } from '../../types/enums'
import type { KbRetrievalLog } from '../../types/kb'
import { errorMessage } from '../../utils/error'
import { formatDateTime, formatMs } from '../../utils/format'
import { isHttpUrl } from '../../utils/url'

const logs = ref<KbRetrievalLog[]>([])
const total = ref(0)
const page = ref(1)
const size = 20
const loading = ref(false)
const onlyWeb = ref(false)
const sessionIdFilter = ref('')
let loadSeq = 0

const time = (v?: string | null) => formatDateTime(v, '—')

function isWebFallback(row: KbRetrievalLog): boolean {
  return row.webFallback === 1 || row.webFallback === true
}

function groundedTag(row: KbRetrievalLog): { label: string; type: 'success' | 'warning' | 'info' } {
  if (row.grounded === null || row.grounded === undefined) return { label: '未自检', type: 'info' }
  if (row.grounded === 1 || row.grounded === true) return { label: '有据', type: 'success' }
  return { label: '有无据内容', type: 'warning' }
}

function timingText(row: KbRetrievalLog): string {
  const t = row.timings
  if (!t) return ''
  const parts: string[] = []
  const labels: Array<[keyof typeof t, string]> = [
    ['retrieveMs', '检索'],
    ['rerankMs', '重排'],
    ['gradeMs', '打分'],
    ['rewriteMs', '改写'],
    ['webMs', '外网']
  ]
  for (const [key, label] of labels) {
    const value = t[key]
    if (typeof value === 'number' && value > 0) parts.push(`${label} ${formatMs(value)}`)
  }
  if (typeof t.totalMs === 'number') parts.push(`合计 ${formatMs(t.totalMs)}`)
  return parts.join(' / ')
}

async function load() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const data = await kbApi.retrievalLogs({
      page: page.value,
      size,
      webFallback: onlyWeb.value ? 1 : '',
      sessionId: sessionIdFilter.value.trim()
    })
    if (seq !== loadSeq) return
    logs.value = data.records || []
    total.value = data.total || 0
  } catch (e) {
    if (seq !== loadSeq) return
    ElMessage.error(errorMessage(e))
  } finally {
    if (seq === loadSeq) loading.value = false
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

onMounted(load)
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
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.log-expand {
  padding: 6px 12px 8px 46px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--text);
}
.expand-line {
  margin-bottom: 4px;
}
.rewrite-tag {
  margin: 0 4px 2px 0;
}
.web-source {
  margin-right: 10px;
}
.web-source a {
  color: var(--brand-deep);
  text-decoration: underline;
}
.trajectory {
  margin: 6px 0;
}
.trajectory-table {
  margin-top: 6px;
}
.pager {
  display: flex;
  justify-content: center;
  margin-top: 12px;
}
</style>
