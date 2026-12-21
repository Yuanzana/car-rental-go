<template>
  <div class="eval-panel">
    <div class="panel-toolbar">
      <div class="panel-title">
        <b>检索评测</b>
        <span class="muted">运行检索评测集，只跑检索管线（检索 → 重排 → 打分），不生成回答</span>
      </div>
      <div class="filters">
        <span class="topk-label">TopK</span>
        <el-input-number v-model="topK" :min="1" :max="10" :disabled="loading" style="width: 120px" />
        <el-button type="primary" :loading="loading" @click="runEval">运行检索评测</el-button>
      </div>
    </div>

    <el-alert v-if="error" type="error" :closable="false" show-icon :title="error" class="eval-error" />

    <template v-if="result">
      <div class="metric-grid">
        <div class="metric-card">
          <span>评测用例</span>
          <b>{{ result.cases }}</b>
        </div>
        <div class="metric-card">
          <span>Hit@{{ ranTopK }}</span>
          <b>{{ formatPercent(result.hitAtK) }}</b>
          <small>{{ Number(result.hitAtK).toFixed(4) }}</small>
        </div>
        <div class="metric-card">
          <span>MRR</span>
          <b>{{ Number(result.mrr).toFixed(4) }}</b>
        </div>
        <div class="metric-card">
          <span>nDCG@{{ ranTopK }}</span>
          <b>{{ Number(result.ndcgAtK).toFixed(4) }}</b>
          <small>{{ formatPercent(result.ndcgAtK) }}</small>
        </div>
        <div class="metric-card">
          <span>耗时</span>
          <b>{{ formatMs(result.elapsedMs) }}</b>
        </div>
      </div>

      <section class="failure-section">
        <div class="failure-head">
          <b>未命中用例</b>
          <el-tag :type="result.failures?.length ? 'warning' : 'success'" effect="plain" size="small">
            {{ result.failures?.length || 0 }} 条
          </el-tag>
        </div>
        <el-table v-if="result.failures && result.failures.length" :data="result.failures" size="small"
                  empty-text="全部用例命中">
          <el-table-column type="index" label="#" width="50" />
          <el-table-column prop="question" label="问题" min-width="260" />
          <el-table-column label="期望文档" width="180">
            <template #default="{ row }">
              <el-tag v-for="id in row.expectedDocIds || []" :key="id" size="small" type="success" effect="plain" class="doc-id-tag">
                #{{ id }}
              </el-tag>
              <span v-if="!(row.expectedDocIds || []).length" class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="实际前 {{ ranTopK }} 个文档" min-width="220">
            <template #default="{ row }">
              <el-tag v-for="(id, i) in row.topDocIds || []" :key="i" size="small"
                      :type="(row.expectedDocIds || []).includes(id) ? 'success' : 'info'" effect="plain" class="doc-id-tag">
                #{{ id }}
              </el-tag>
              <span v-if="!(row.topDocIds || []).length" class="muted">—</span>
            </template>
          </el-table-column>
        </el-table>
        <el-empty v-else description="全部用例命中" :image-size="60" />
      </section>
    </template>
    <el-empty v-else-if="!loading && !error" description="点击“运行检索评测”查看 Hit@K、MRR、nDCG 指标" :image-size="70" />
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { kbApi } from '../../api/modules/kb'
import { useAsyncTask } from '../../composables/useAsyncTask'
import type { KbEvaluateResult } from '../../types/kb'
import { formatMs, formatPercent } from '../../utils/format'

const topK = ref(5)
const ranTopK = ref(5)
const { loading, error, data: result, run } = useAsyncTask<KbEvaluateResult>(() =>
  kbApi.evaluate({ topK: topK.value })
)

async function runEval() {
  ranTopK.value = topK.value
  const res = await run()
  if (res) {
    ElMessage.success(`评测完成：${res.cases} 条用例，Hit@${ranTopK.value} ${formatPercent(res.hitAtK)}`)
  } else if (error.value) {
    ElMessage.error(error.value)
  }
}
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
.topk-label {
  color: var(--muted);
  font-size: 12px;
}
.eval-error {
  margin-bottom: 12px;
}
.metric-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
  gap: 10px;
  margin-bottom: 16px;
}
.metric-card {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px 14px;
  border: 1px solid var(--line);
  border-radius: 8px;
  background: var(--bg-warm);
}
.metric-card span {
  color: var(--muted);
  font-size: 12px;
}
.metric-card b {
  color: var(--brand-deep);
  font-size: 22px;
  font-weight: 600;
  letter-spacing: 0.3px;
}
.metric-card small {
  color: var(--muted-2);
  font-size: 10px;
}
.failure-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 13px;
}
.doc-id-tag {
  margin-right: 4px;
}
</style>
