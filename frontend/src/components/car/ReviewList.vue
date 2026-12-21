<template>
  <div class="review-list">
    <el-empty v-if="!reviews.length" description="暂无评价，完成订单后可评价" />
    <div v-for="r in reviews" :key="r.id" class="review">
      <div class="review-avatar">{{ (r.nickname || '用').slice(0, 1) }}</div>
      <div class="review-main">
        <div class="review-head">
          <span class="nick">{{ r.nickname }}</span>
          <el-rate :model-value="r.score" disabled size="small" />
          <span class="time">{{ short(r.createTime) }}</span>
        </div>
        <div class="review-content">{{ r.content || '用户未填写评价内容' }}</div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { ReviewItem } from '../../types/models'

defineProps<{ reviews: ReviewItem[] }>()

const short = (v?: string | null) => (v ? String(v).replace('T', ' ').slice(5, 16) : '')
</script>

<style scoped>
.review {
  display: flex;
  gap: 12px;
  padding: 16px 0;
  border-bottom: 1px solid #f2f4f7;
}
.review:last-child {
  border-bottom: none;
}
.review-avatar {
  width: 36px;
  height: 36px;
  border-radius: 50%;
  background: var(--brand-soft);
  color: var(--brand-deep);
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 700;
  flex-shrink: 0;
}
.review-main {
  flex: 1;
}
.review-head {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
}
.nick {
  font-weight: 600;
}
.time {
  color: var(--muted-2);
  font-size: 11px;
}
.review-content {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
  line-height: 1.7;
}
</style>
