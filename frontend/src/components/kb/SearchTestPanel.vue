<template>
  <div class="search-test-panel">
    <div class="search-row">
      <el-input v-model="question" placeholder="例如：押金多久能退？" style="width: 420px; max-width: 100%"
                clearable @keyup.enter="searchTest" />
      <span class="topk-label">TopK</span>
      <el-input-number v-model="topK" :min="1" :max="10" style="width: 120px" />
      <el-button type="primary" :loading="searching" @click="searchTest">检索</el-button>
    </div>

    <el-alert v-if="error" type="error" :closable="false" show-icon :title="error" class="search-error" />

    <template v-if="result">
      <div class="result-summary">
        <span>问题：<b>{{ result.question }}</b></span>
        <span v-if="result.contextChars !== undefined && result.contextChars !== null">上下文 <b>{{ result.contextChars }}</b> 字</span>
        <span v-if="totalMsText">总耗时 <b>{{ totalMsText }}</b></span>
        <span v-if="queries.length > 1">改写 <b>{{ queries.length - 1 }}</b> 次</span>
      </div>

      <section class="stage-section">
        <h4><span class="stage-no">①</span> 执行的查询</h4>
        <div class="query-list">
          <el-tag v-for="(q, i) in queries" :key="i" :type="i === 0 ? 'primary' : 'warning'" effect="plain" size="small">
            {{ i === 0 ? '原问题' : `改写 ${i}` }}：{{ q }}
          </el-tag>
        </div>
      </section>

      <section class="stage-section">
        <h4><span class="stage-no">②</span> 混合检索与候选轨迹</h4>
        <div class="stage-meta">
          <span>向量 Top {{ retrieval?.denseTop ?? '—' }}</span>
          <span>关键词 Top {{ retrieval?.sparseTop ?? '—' }}</span>
          <span>融合 Top {{ retrieval?.fusedTop ?? '—' }}</span>
          <span v-if="rerank">
            重排：<template v-if="rerank.used">模型 {{ rerank.model || '—' }} · {{ rerank.results?.length || 0 }} 条</template>
            <template v-else>未启用或调用失败，已跳过</template>
          </span>
          <span v-if="grade">相关性判定：{{ grade.used === false ? '未启用' : `${grade.results?.length || 0} 条` }}</span>
        </div>
        <el-table v-if="candidateRows.length" :data="candidateRows" size="small" class="candidate-table"
                  :row-class-name="rowClassName">
          <el-table-column label="候选片段" min-width="210">
            <template #default="{ row }">
              <div class="candidate-title">
                <b>#{{ row.chunkId }}</b>
                <span>{{ row.title || '未命名文档' }}</span>
              </div>
              <div v-if="row.sectionPath" class="candidate-section">{{ row.sectionPath }}</div>
            </template>
          </el-table-column>
          <el-table-column prop="denseRank" label="向量排名" width="82" />
          <el-table-column prop="sparseRank" label="关键词排名" width="90" />
          <el-table-column prop="fusedRank" label="融合排名" width="82" />
          <el-table-column prop="fusedScore" label="融合分" width="82" />
          <el-table-column prop="rerankRank" label="重排排名" width="82" />
          <el-table-column prop="rerankScore" label="重排分" width="86" />
          <el-table-column label="相关性" width="96">
            <template #default="{ row }">
              <el-tag v-if="row.grade" size="small" :type="kbGradeTagType(row.grade)" effect="plain">
                {{ KB_GRADE_LABEL[row.grade] || row.grade }}
              </el-tag>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="结果" width="84">
            <template #default="{ row }">
              <el-tag v-if="row.kept === true" size="small" type="success">保留</el-tag>
              <el-tag v-else-if="row.kept === false" size="small" type="danger" effect="plain">未保留</el-tag>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="判定理由" min-width="190">
            <template #default="{ row }">
              <span v-if="row.reason" class="reason-text">{{ row.reason }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>
        <div v-else class="muted stage-empty">没有返回候选片段</div>
      </section>

      <section class="stage-section">
        <h4><span class="stage-no">③</span> 外网兜底</h4>
        <template v-if="web?.used">
          <div class="web-results">
            <div v-for="(w, i) in web.results || []" :key="i" class="web-result">
              <b>{{ w.title || '网络资料' }}</b>
              <span v-if="w.site" class="muted"> · {{ w.site }}</span>
              <span v-if="w.score !== undefined && w.score !== null" class="muted"> · 分数 {{ w.score }}</span>
              <div v-if="w.snippet" class="web-snippet">{{ w.snippet }}</div>
            </div>
          </div>
        </template>
        <div v-else class="muted stage-empty">未触发外网兜底</div>
      </section>

      <section class="stage-section">
        <h4><span class="stage-no">④</span> 最终保留的片段</h4>
        <div v-if="keptList.length" class="kept-list">
          <div v-for="(k, i) in keptList" :key="k.chunkId" class="kept-item">
            <span class="kept-index">资料 {{ i + 1 }}</span>
            <span class="kept-title">{{ k.title || `文档 #${k.docId}` }}</span>
            <span v-if="k.sectionPath" class="kept-section">{{ k.sectionPath }}</span>
            <el-tag v-if="k.grade" size="small" :type="kbGradeTagType(k.grade)" effect="plain">
              {{ KB_GRADE_LABEL[k.grade] || k.grade }}
            </el-tag>
            <span v-if="k.rerankScore !== null && k.rerankScore !== undefined" class="muted">
              重排分 {{ Number(k.rerankScore).toFixed(4) }}
            </span>
          </div>
        </div>
        <div v-if="hits.length" class="hits">
          <div v-for="(h, i) in hits" :key="i" class="hit">
            <div class="hit-head">
              <el-tag size="small">资料 {{ i + 1 }}</el-tag>
              <span class="source">{{ h.source }}</span>
              <span v-if="h.score !== undefined && h.score !== null" class="muted">分数 {{ h.score }}</span>
              <span v-if="h.distance !== undefined && h.distance !== null" class="muted">距离 {{ h.distance }}</span>
            </div>
            <div class="hit-content">{{ h.content }}</div>
          </div>
        </div>
        <el-empty v-if="!hasAny" description="没有命中片段" :image-size="70" />
      </section>

      <section class="stage-section">
        <h4><span class="stage-no">⑤</span> 各步耗时</h4>
        <div class="timing-grid">
          <div v-for="item in timingItems" :key="item.key" class="timing-cell">
            <span>{{ item.label }}</span>
            <b>{{ item.text }}</b>
          </div>
        </div>
      </section>
    </template>

    <el-empty v-else-if="searched && !error && !searching" description="没有命中片段" :image-size="70" />
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { kbApi } from '../../api/modules/kb'
import { KB_GRADE_LABEL, kbGradeTagType } from '../../types/enums'
import type { KbSearchTestResult } from '../../types/kb'
import { errorMessage } from '../../utils/error'
import { formatMs } from '../../utils/format'

interface CandidateRow {
  chunkId: number
  docId: number
  title: string
  sectionPath: string
  denseRank: number | string
  sparseRank: number | string
  fusedRank: number | string
  fusedScore: string
  rerankRank: number | string
  rerankScore: string
  grade: string
  reason: string
  kept: boolean | null
}

const question = ref('')
const topK = ref(4)
const searching = ref(false)
const searched = ref(false)
const error = ref('')
const result = ref<KbSearchTestResult | null>(null)

const queries = computed(() => {
  const r = result.value
  if (!r) return []
  return r.stages?.queries?.length ? r.stages.queries : [r.question]
})
const retrieval = computed(() => result.value?.stages?.retrieval)
const rerank = computed(() => result.value?.stages?.rerank)
const grade = computed(() => result.value?.stages?.grade)
const web = computed(() => result.value?.stages?.web)
const keptList = computed(() => result.value?.kept || [])
const hits = computed(() => result.value?.hits || [])
const hasAny = computed(() => candidateRows.value.length > 0 || keptList.value.length > 0 || hits.value.length > 0)
const totalMsText = computed(() => {
  const t = result.value?.stages?.timings
  if (!t || t.totalMs === undefined || t.totalMs === null) return ''
  return formatMs(t.totalMs)
})
const timingItems = computed(() => {
  const t = result.value?.stages?.timings || {}
  return [
    { key: 'retrieveMs', label: '检索', value: t.retrieveMs },
    { key: 'rerankMs', label: '重排', value: t.rerankMs },
    { key: 'gradeMs', label: '相关性判定', value: t.gradeMs },
    { key: 'rewriteMs', label: '改写', value: t.rewriteMs },
    { key: 'webMs', label: '外网兜底', value: t.webMs },
    { key: 'totalMs', label: '合计', value: t.totalMs }
  ].map((item) => ({ ...item, text: formatMs(item.value) }))
})

const candidateRows = computed<CandidateRow[]>(() => {
  const r = result.value
  if (!r) return []
  const stages = r.stages
  const keptSet = new Set((r.kept || []).map((k) => k.chunkId))
  const hasKeptList = !!(r.kept && r.kept.length)
  const rerankMap = new Map((stages?.rerank?.results || []).map((x) => [x.chunkId, x]))
  const gradeMap = new Map((stages?.grade?.results || []).map((x) => [x.chunkId, x]))
  const rows: CandidateRow[] = []
  const seen = new Set<number>()
  const pushRow = (base: {
    chunkId: number
    docId: number
    title?: string
    sectionPath?: string | null
    denseRank?: number | null
    sparseRank?: number | null
    fusedRank?: number | null
    fusedScore?: number | null
  }) => {
    if (seen.has(base.chunkId)) return
    seen.add(base.chunkId)
    const rr = rerankMap.get(base.chunkId)
    const gr = gradeMap.get(base.chunkId)
    const gradeValue = gr?.grade || ''
    const kept = hasKeptList
      ? keptSet.has(base.chunkId)
      : gradeValue
        ? gradeValue !== 'irrelevant'
        : null
    rows.push({
      chunkId: base.chunkId,
      docId: base.docId,
      title: base.title || '',
      sectionPath: base.sectionPath || '',
      denseRank: base.denseRank ?? '—',
      sparseRank: base.sparseRank ?? '—',
      fusedRank: base.fusedRank ?? '—',
      fusedScore: base.fusedScore !== null && base.fusedScore !== undefined ? Number(base.fusedScore).toFixed(4) : '—',
      rerankRank: rr?.rerankRank ?? '—',
      rerankScore: rr?.rerankScore !== null && rr?.rerankScore !== undefined ? Number(rr.rerankScore).toFixed(4) : '—',
      grade: gradeValue,
      reason: gr?.reason || '',
      kept
    })
  }
  for (const c of stages?.retrieval?.candidates || []) {
    pushRow(c)
  }
  for (const k of r.kept || []) {
    pushRow({ chunkId: k.chunkId, docId: k.docId, title: k.title, sectionPath: k.sectionPath })
  }
  return rows
})

function rowClassName({ row }: { row: CandidateRow }) {
  if (row.kept === true) return 'row-kept'
  if (row.kept === false || row.grade === 'irrelevant') return 'row-dropped'
  return ''
}

async function searchTest() {
  if (!question.value.trim()) {
    ElMessage.warning('请输入测试问题')
    return
  }
  searching.value = true
  searched.value = true
  error.value = ''
  result.value = null
  try {
    result.value = await kbApi.searchTest({ question: question.value.trim(), topK: topK.value })
  } catch (e) {
    error.value = errorMessage(e)
    result.value = null
    ElMessage.error(error.value)
  } finally {
    searching.value = false
  }
}
</script>

<style scoped>
.search-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.topk-label {
  color: var(--muted);
  font-size: 12px;
}
.search-error {
  margin-bottom: 12px;
}
.result-summary {
  display: flex;
  gap: 18px;
  flex-wrap: wrap;
  padding: 9px 12px;
  margin-bottom: 14px;
  border-radius: 6px;
  background: var(--bg-soft);
  color: var(--muted);
  font-size: 12px;
}
.result-summary b {
  color: var(--ink);
}
.stage-section {
  border-top: 1px solid var(--line);
  padding: 12px 0 4px;
}
.stage-section h4 {
  margin: 0 0 8px;
  font-size: 13px;
  color: var(--ink);
}
.stage-no {
  color: var(--brand-deep);
  margin-right: 4px;
}
.stage-meta {
  display: flex;
  gap: 8px 16px;
  flex-wrap: wrap;
  margin-bottom: 8px;
  color: var(--muted);
  font-size: 12px;
}
.stage-empty {
  padding: 4px 0 6px;
  font-size: 12px;
}
.query-list {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.candidate-title {
  display: flex;
  gap: 6px;
  align-items: baseline;
  font-size: 12px;
}
.candidate-title b {
  color: var(--brand-deep);
  flex-shrink: 0;
}
.candidate-section {
  margin-top: 2px;
  color: var(--muted-2);
  font-size: 11px;
}
.reason-text {
  font-size: 12px;
  color: var(--text);
  line-height: 1.6;
}
.candidate-table :deep(.row-kept > td.el-table__cell) {
  background: #f0f9eb;
}
.candidate-table :deep(.row-dropped > td.el-table__cell) {
  background: #fef4f4;
  color: var(--muted);
}
.web-results {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.web-result {
  font-size: 12px;
  line-height: 1.6;
}
.web-snippet {
  color: var(--muted);
  font-size: 11px;
}
.kept-list {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-bottom: 8px;
}
.kept-item {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  padding: 6px 9px;
  border: 1px solid #d9f0d1;
  border-radius: 5px;
  background: #f6fbf4;
  font-size: 12px;
}
.kept-index {
  color: var(--brand-deep);
  font-weight: 600;
}
.kept-title {
  color: var(--ink);
  font-weight: 600;
}
.kept-section {
  color: var(--muted);
}
.hit {
  border-top: 1px solid #f2f6fc;
  padding: 10px 0;
}
.hit-head {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
}
.source {
  font-weight: 600;
}
.hit-content {
  color: #606266;
  font-size: 13px;
  line-height: 1.7;
  margin-top: 6px;
  white-space: pre-wrap;
}
.timing-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(110px, 1fr));
  gap: 8px;
}
.timing-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 8px 10px;
  border: 1px solid var(--line);
  border-radius: 6px;
  background: #fff;
}
.timing-cell span {
  color: var(--muted-2);
  font-size: 11px;
}
.timing-cell b {
  color: var(--ink);
  font-size: 13px;
}
</style>
