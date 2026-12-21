<template>
  <div v-if="steps.length" class="retrieval-steps">
    <div v-if="collapsed" class="retrieval-summary" role="button" tabindex="0"
         @click="expanded = !expanded" @keyup.enter="expanded = !expanded">
      <span class="summary-check">✓</span>
      <span class="summary-text">{{ summary || defaultSummary }}</span>
      <span class="summary-toggle">{{ expanded ? '收起步骤' : '查看步骤' }}</span>
    </div>
    <ol v-if="showSteps" class="step-list">
      <li v-for="(step, i) in steps" :key="i" :class="['step', { current: isCurrent(i), done: !isCurrent(i) }]">
        <span class="step-icon">{{ isCurrent(i) ? '…' : '✓' }}</span>
        <span class="step-message">{{ step.message || stageLabel(step.stage) }}</span>
        <span v-if="step.query" class="step-query">“{{ step.query }}”</span>
        <span v-if="hasNumber(step.hits)" class="step-meta">{{ step.hits }} 条候选</span>
        <span v-if="hasNumber(step.kept)" class="step-meta">保留 {{ step.kept }} 条</span>
      </li>
    </ol>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { RetrievalProgress } from '../../types/chat'

const props = withDefaults(
  defineProps<{
    steps: RetrievalProgress[]
    collapsed?: boolean
    summary?: string
  }>(),
  { collapsed: false, summary: '' }
)

const expanded = ref(false)

const showSteps = computed(() => !props.collapsed || expanded.value)
const lastIndex = computed(() => props.steps.length - 1)

function isCurrent(index: number) {
  // 回答开始后（collapsed）全部步骤视为已完成；检索进行中高亮最后一个收到的步骤
  return !props.collapsed && index === lastIndex.value
}

const retrieveCount = computed(() => props.steps.filter((s) => s.stage === 'retrieve').length)
const keptCount = computed(() => {
  let kept = 0
  for (const step of props.steps) {
    if (hasNumber(step.kept)) kept = Number(step.kept)
  }
  return kept
})
const defaultSummary = computed(
  () => `查了 ${Math.max(retrieveCount.value, 1)} 次知识库，保留 ${keptCount.value} 条`
)

const STAGE_LABELS: Record<string, string> = {
  retrieve: '正在检索知识库',
  rerank: '正在精排候选内容',
  grade: '正在判断内容是否相关',
  rewrite: '正在改写查询',
  web: '正在查找网络公开资料',
  assemble: '正在整理结果'
}
function stageLabel(stage?: string) {
  return STAGE_LABELS[stage || ''] || '正在检索知识库'
}
function hasNumber(v: unknown): boolean {
  return typeof v === 'number' && Number.isFinite(v)
}
</script>

<style scoped>
.retrieval-steps {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--muted);
}
.retrieval-summary {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 9px;
  border-radius: 100px;
  background: var(--bg-soft);
  border: 1px solid var(--line);
  cursor: pointer;
  user-select: none;
  line-height: 1.6;
}
.summary-check {
  color: var(--success);
  font-weight: 700;
}
.summary-text {
  color: var(--muted);
}
.summary-toggle {
  color: var(--brand-deep);
  font-size: 11px;
}
.step-list {
  list-style: none;
  margin: 0;
  padding: 0 0 0 2px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.step {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 6px;
  line-height: 1.55;
}
.step-icon {
  flex: 0 0 auto;
  width: 14px;
  color: var(--success);
  font-weight: 700;
}
.step.current {
  color: var(--ink);
  font-weight: 600;
}
.step.current .step-icon {
  color: var(--brand-deep);
}
.step-message {
  min-width: 0;
}
.step-query {
  color: var(--brand-deep);
}
.step-meta {
  color: var(--muted-2);
}
</style>
