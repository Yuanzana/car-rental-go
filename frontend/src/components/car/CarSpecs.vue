<template>
  <div class="car-specs">
    <p class="description">{{ car.description || '车况良好，内饰整洁，支持在线预订、免费取消与异地还车。' }}</p>
    <div class="spec-grid">
      <div><span>车型分类</span><b>{{ categoryLabel(car.category) }}</b></div>
      <div><span>座位数</span><b>{{ car.seatNum }} 座</b></div>
      <div><span>变速箱</span><b>{{ gearboxLabel(car.gearbox) }}</b></div>
      <div><span>能源类型</span><b>{{ energyLabel(car.energy) }}</b></div>
      <div><span>排量 / 续航</span><b>{{ car.displacement || '—' }}</b></div>
      <div><span>表显里程</span><b>{{ car.mileage ? car.mileage + ' km' : '—' }}</b></div>
      <div><span>上牌日期</span><b>{{ car.registerDate || '—' }}</b></div>
      <div><span>车牌</span><b>{{ car.plateNo || '—' }}</b></div>
      <div><span>取车网点</span><b>{{ car.storeName }}</b></div>
      <div><span>网点地址</span><b>{{ car.storeAddress || '—' }}</b></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { CarDetail } from '../../types/models'

defineProps<{ car: CarDetail }>()

const categoryLabel = (v?: number | null) =>
  ({ 1: '经济型', 2: '舒适型', 3: '豪华型', 4: 'SUV', 5: 'MPV', 6: '新能源' } as Record<number, string>)[v ?? 0] || '—'
const gearboxLabel = (v?: number | null) => (v === 2 ? '手动' : '自动')
const energyLabel = (v?: number | null) => ({ 1: '汽油', 2: '纯电', 3: '混动' } as Record<number, string>)[v ?? 0] || '—'
</script>

<style scoped>
.description {
  color: var(--text);
  font-size: 14px;
  line-height: 1.9;
  margin-bottom: 20px;
}
.spec-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 1px;
  background: var(--line);
  border: 1px solid var(--line);
  border-radius: 6px;
  overflow: hidden;
}
.spec-grid div {
  background: #fff;
  padding: 14px 16px;
}
.spec-grid span {
  display: block;
  color: var(--muted-2);
  font-size: 11px;
}
.spec-grid b {
  display: block;
  margin-top: 6px;
  font-size: 13px;
  font-weight: 500;
}
@media (max-width: 992px) {
  .spec-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}
@media (max-width: 640px) {
  .spec-grid {
    grid-template-columns: 1fr;
  }
}
</style>
