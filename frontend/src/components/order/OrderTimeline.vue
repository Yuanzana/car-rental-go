<template>
  <div class="order-timeline">
    <h4 class="timeline-title">状态时间线</h4>
    <el-timeline>
      <el-timeline-item v-for="(t, i) in timeline || []" :key="i"
                        :timestamp="fmt(t.createTime)" placement="top">
        {{ t.reason || (STATUS[t.toStatus ?? 0] || '状态更新') }}
        <span class="muted"> · {{ t.operatorType }}</span>
      </el-timeline-item>
    </el-timeline>
  </div>
</template>

<script setup lang="ts">
import { ORDER_STATUS as STATUS } from '../../types/enums'
import type { OrderTimelineItem } from '../../types/models'

defineProps<{ timeline?: OrderTimelineItem[] | null }>()

const fmt = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(0, 19) : '')
</script>

<style scoped>
.timeline-title {
  margin: 20px 0 12px;
  font-size: 14px;
}
</style>
