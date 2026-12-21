<template>
  <div class="calendar">
    <div v-for="d in calendar" :key="d.bizDate" :class="['day', 'st' + d.status]">
      <div class="date">{{ d.bizDate.slice(5) }}</div>
      <div class="dprice">¥{{ d.price }}</div>
      <div class="dstatus">{{ statusLabel(d.status) }}</div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { CalendarDay } from '../../types/models'

defineProps<{ calendar: CalendarDay[] }>()

const statusLabel = (v: number) =>
  ({ 0: '可租', 1: '已租', 2: '锁定', 3: '维护' } as Record<number, string>)[v] || '未知'
</script>

<style scoped>
.calendar {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(92px, 1fr));
  gap: 8px;
}
.day {
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 9px;
  text-align: center;
  font-size: 12px;
}
.day .date {
  font-weight: 600;
}
.day .dprice {
  color: var(--brand-deep);
  margin: 4px 0;
}
.day.st0 {
  background: #f4fbf3;
}
.day.st1 {
  background: #f4f4f5;
  color: var(--muted-2);
}
.day.st2 {
  background: #fff8e6;
}
.day.st3 {
  background: #fef0f0;
  color: #f56c6c;
}
</style>
