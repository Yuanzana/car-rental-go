<template>
  <span class="doc-stage-tag" :data-stage="effectiveStage">
    <el-tag size="small" :type="tagType" effect="plain">{{ label }}</el-tag>
    <span v-if="showProgress" class="stage-progress">
      <el-progress :percentage="percent" :stroke-width="4" :show-text="false" :status="progressStatus" />
      <em class="stage-progress-text">{{ percent }}%</em>
    </span>
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  KB_LEGACY_STATUS_LABEL,
  KB_STAGE_LABEL,
  KB_STAGE_TAG_TYPE
} from '../../types/enums'
import type { TagType } from '../../types/enums'

const props = withDefaults(
  defineProps<{
    stage?: string | null
    status?: number | null
    progress?: number | null
    showProgress?: boolean
  }>(),
  { stage: null, status: null, progress: null, showProgress: true }
)

const effectiveStage = computed<string>(() => {
  if (props.stage && KB_STAGE_LABEL[props.stage]) return props.stage
  if (props.status === 1) return 'INDEXED'
  if (props.status === 2) return 'FAILED'
  if (props.status === 0) return 'UPLOADED'
  return props.stage || 'UPLOADED'
})

const label = computed(() => {
  if (props.stage && KB_STAGE_LABEL[props.stage]) return KB_STAGE_LABEL[props.stage]
  if (props.status !== null && props.status !== undefined && KB_LEGACY_STATUS_LABEL[props.status]) {
    return KB_LEGACY_STATUS_LABEL[props.status]
  }
  return KB_STAGE_LABEL[effectiveStage.value] || props.stage || '待处理'
})

const tagType = computed<TagType>(() => KB_STAGE_TAG_TYPE[effectiveStage.value] || 'info')

const percent = computed(() => {
  if (effectiveStage.value === 'INDEXED') return 100
  if (effectiveStage.value === 'UPLOADED') return 0
  const n = Number(props.progress)
  if (!Number.isFinite(n)) return 0
  return Math.min(100, Math.max(0, Math.round(n)))
})

const progressStatus = computed<'success' | 'exception' | undefined>(() => {
  if (effectiveStage.value === 'INDEXED') return 'success'
  if (effectiveStage.value === 'FAILED') return 'exception'
  return undefined
})
</script>

<style scoped>
.doc-stage-tag {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: nowrap;
}
.stage-progress {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-width: 80px;
}
.stage-progress :deep(.el-progress) {
  width: 58px;
}
.stage-progress-text {
  color: var(--muted-2);
  font-size: 10px;
  font-style: normal;
  white-space: nowrap;
}
</style>
