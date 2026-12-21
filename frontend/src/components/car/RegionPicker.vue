<template>
  <el-cascader
    v-model="city"
    class="region-picker"
    :options="REGION_OPTIONS"
    :props="cascaderProps"
    :placeholder="placeholder"
    :disabled="disabled"
    :clearable="false"
    :show-all-levels="false"
    filterable
    :size="size"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { DEFAULT_CITY_CODE, REGION_OPTIONS, findCity, type CityInfo } from '../../utils/regions'

const props = withDefaults(
  defineProps<{
    modelValue?: string
    placeholder?: string
    disabled?: boolean
    size?: 'large' | 'default' | 'small'
  }>(),
  {
    modelValue: DEFAULT_CITY_CODE,
    placeholder: '请选择省市',
    disabled: false,
    size: 'default'
  }
)
const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'change', city: CityInfo | { code: string; name: string; shortName: string }): void
}>()

// 只提交城市编码（上海市为 310100），与后端 cityCode 字段和既有链接保持兼容。
const cascaderProps = {
  value: 'code',
  label: 'name',
  children: 'cities',
  emitPath: false,
  expandTrigger: 'hover' as const
}

const city = computed({
  get: () => props.modelValue || DEFAULT_CITY_CODE,
  set: (value: string) => {
    if (!value) return
    emit('update:modelValue', String(value))
    emit('change', findCity(value) || { code: String(value), name: String(value), shortName: String(value) })
  }
})
</script>

<style scoped>
.region-picker {
  width: 100%;
}
</style>
