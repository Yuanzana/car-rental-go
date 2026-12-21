<template>
  <div class="gallery">
    <div class="title-row">
      <div>
        <h1>{{ car.title }}</h1>
        <div class="tag-row">
          <span v-for="t in tags" :key="t">{{ t }}</span>
        </div>
      </div>
      <div class="rating">
        <b>{{ car.score || '5.0' }}</b>
        <span>分</span>
        <i>已租 {{ car.rentCount || 0 }} 次</i>
      </div>
    </div>

    <div class="main-img">
      <img :src="mainImage" :alt="car.title" />
      <span class="img-badge">实车拍摄 · {{ car.storeName }}</span>
    </div>

    <div class="thumb-row">
      <div v-for="f in galleryFeatures" :key="f.label" class="thumb"
           :style="{ backgroundImage: `url(${mainImage})`, backgroundPosition: f.pos }">
        <span>{{ f.label }}</span>
      </div>
    </div>

    <div class="quick-specs">
      <div><span>座位</span><b>{{ car.seatNum }} 座</b></div>
      <div><span>变速箱</span><b>{{ gearboxLabel(car.gearbox) }}</b></div>
      <div><span>能源</span><b>{{ energyLabel(car.energy) }}</b></div>
      <div><span>排量/续航</span><b>{{ car.displacement || '—' }}</b></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { CarDetail } from '../../types/models'
import { carImage } from '../../utils/images'

const props = defineProps<{ car: CarDetail }>()

const mainImage = computed(() => carImage(props.car))
const tags = computed(() => (props.car.tags || '').split(',').filter(Boolean))
const galleryFeatures = [
  { label: '外观', pos: '30% 50%' },
  { label: '侧面', pos: '60% 50%' },
  { label: '细节', pos: '85% 50%' }
]

const gearboxLabel = (v?: number | null) => (v === 2 ? '手动' : '自动')
const energyLabel = (v?: number | null) => ({ 1: '汽油', 2: '纯电', 3: '混动' } as Record<number, string>)[v ?? 0] || '—'
</script>

<style scoped>
.gallery {
  min-width: 0;
}
.title-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
}
.title-row h1 {
  font-size: 26px;
  font-weight: 600;
  letter-spacing: 0.3px;
}
.tag-row {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  margin-top: 10px;
}
.tag-row span {
  padding: 3px 8px;
  border-radius: 3px;
  background: var(--bg-soft);
  color: var(--muted);
  font-size: 11px;
}
.rating {
  text-align: right;
  flex-shrink: 0;
}
.rating b {
  color: var(--brand-deep);
  font-size: 28px;
  font-weight: 700;
}
.rating span {
  color: var(--brand-deep);
  font-size: 12px;
}
.rating i {
  display: block;
  margin-top: 2px;
  color: var(--muted-2);
  font-size: 11px;
  font-style: normal;
}
.main-img {
  position: relative;
  aspect-ratio: 16 / 9;
  border-radius: 8px;
  overflow: hidden;
  background: #f3f5f8;
}
.main-img img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.img-badge {
  position: absolute;
  left: 12px;
  bottom: 12px;
  padding: 5px 10px;
  border-radius: 3px;
  background: rgba(18, 28, 39, 0.72);
  color: #fff;
  font-size: 11px;
  backdrop-filter: blur(4px);
}
.thumb-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 10px;
  margin-top: 10px;
}
.thumb {
  position: relative;
  height: 66px;
  border-radius: 6px;
  background-size: 300% auto;
  background-repeat: no-repeat;
  overflow: hidden;
  cursor: pointer;
}
.thumb::after {
  content: '';
  position: absolute;
  inset: 0;
  background: rgba(18, 28, 39, 0.34);
}
.thumb span {
  position: absolute;
  left: 10px;
  bottom: 8px;
  z-index: 1;
  color: #fff;
  font-size: 11px;
}
.quick-specs {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 10px;
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--line);
}
.quick-specs div {
  text-align: center;
}
.quick-specs span {
  display: block;
  color: var(--muted-2);
  font-size: 11px;
}
.quick-specs b {
  display: block;
  margin-top: 5px;
  font-size: 13px;
  font-weight: 600;
}
@media (max-width: 640px) {
  .title-row {
    flex-direction: column;
  }
  .rating {
    text-align: left;
  }
  .quick-specs {
    grid-template-columns: repeat(2, 1fr);
    gap: 14px;
  }
}
</style>
