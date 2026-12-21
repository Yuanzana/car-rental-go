<template>
  <article class="result-card hover-card">
    <router-link :to="`/cars/${car.id}`" class="result-cover">
      <img :src="carImage(car)" :alt="car.title" loading="lazy" />
      <span class="cover-badge">{{ categoryLabel(car.category) }}</span>
    </router-link>
    <div class="result-info">
      <router-link :to="`/cars/${car.id}`"><h3>{{ car.title }}</h3></router-link>
      <p class="specs">{{ car.seatNum }} 座 · {{ gearboxLabel(car.gearbox) }} · {{ energyLabel(car.energy) }}<template v-if="car.displacement"> · {{ car.displacement }}</template></p>
      <div class="tag-row">
        <span v-for="t in tags(car)" :key="t">{{ t }}</span>
      </div>
      <p class="store-line">取车网点：{{ car.storeName || `${cityLabel}门店` }}</p>
      <p class="rating-line">评分 {{ car.score || '5.0' }} · 已租 {{ car.rentCount || 0 }} 次</p>
    </div>
    <div class="result-price">
      <div class="price-line"><b>¥{{ car.dayPrice }}</b><i>/天</i></div>
      <p class="deposit">押金 ¥{{ car.deposit }}（还车解冻）</p>
      <el-button type="primary" style="width: 100%" @click="emit('book', car)">立即预订</el-button>
      <router-link :to="`/cars/${car.id}`" class="detail-link">查看详情 →</router-link>
    </div>
  </article>
</template>

<script setup lang="ts">
import type { CarItem } from '../../types/models'
import { carImage } from '../../utils/images'

defineProps<{ car: CarItem; cityLabel: string }>()
const emit = defineEmits<{ (e: 'book', car: CarItem): void }>()

const categoryLabel = (v?: number | null) =>
  ({ 1: '经济型', 2: '舒适型', 3: '豪华型', 4: 'SUV', 5: 'MPV', 6: '新能源' } as Record<number, string>)[v ?? 0] || '推荐'
const gearboxLabel = (v?: number | null) => (v === 2 ? '手动' : '自动')
const energyLabel = (v?: number | null) => ({ 1: '汽油', 2: '纯电', 3: '混动' } as Record<number, string>)[v ?? 0] || '汽油'
const tags = (car: CarItem) => (car.tags || '').split(',').filter(Boolean).slice(0, 4)
</script>

<style scoped>
.result-card {
  display: grid;
  grid-template-columns: 250px 1fr 180px;
  gap: 18px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 8px;
  padding: 14px;
}
.result-cover {
  position: relative;
  height: 158px;
  border-radius: 6px;
  overflow: hidden;
  background: #f3f5f8;
}
.result-cover img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  transition: transform 0.45s;
}
.result-card:hover .result-cover img {
  transform: scale(1.04);
}
.cover-badge {
  position: absolute;
  left: 8px;
  top: 8px;
  padding: 3px 8px;
  border-radius: 3px;
  background: rgba(18, 28, 39, 0.72);
  color: #fff;
  font-size: 11px;
}
.result-info {
  min-width: 0;
  padding: 4px 0;
}
.result-info h3 {
  font-size: 19px;
  font-weight: 600;
  transition: color 0.2s;
}
.result-info h3:hover {
  color: var(--brand-deep);
}
.specs {
  margin-top: 8px;
  color: var(--muted);
  font-size: 13px;
}
.tag-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 12px;
}
.tag-row span {
  padding: 3px 8px;
  border-radius: 2px;
  background: var(--bg-soft);
  color: var(--muted);
  font-size: 11px;
}
.store-line {
  margin-top: 14px;
  color: var(--muted-2);
  font-size: 12px;
}
.rating-line {
  margin-top: 6px;
  color: var(--brand-deep);
  font-size: 12px;
}
.result-price {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  justify-content: center;
  gap: 6px;
  border-left: 1px dashed var(--line);
  padding-left: 18px;
}
.price-line b {
  color: var(--ink);
  font-size: 28px;
  font-weight: 700;
}
.price-line i {
  color: var(--muted-2);
  font-size: 12px;
  font-style: normal;
}
.deposit {
  color: var(--muted-2);
  font-size: 11px;
}
.detail-link {
  color: var(--muted);
  font-size: 12px;
}
.detail-link:hover {
  color: var(--brand-deep);
}
@media (max-width: 1100px) {
  .result-card {
    grid-template-columns: 210px 1fr 160px;
  }
  .result-cover {
    height: 140px;
  }
}
@media (max-width: 640px) {
  .result-card {
    grid-template-columns: 1fr;
    gap: 12px;
  }
  .result-cover {
    height: 190px;
  }
  .result-price {
    align-items: stretch;
    border-left: none;
    border-top: 1px dashed var(--line);
    padding-left: 0;
    padding-top: 12px;
  }
  .price-line {
    text-align: right;
  }
  .deposit {
    text-align: right;
  }
  .detail-link {
    text-align: right;
  }
}
</style>
