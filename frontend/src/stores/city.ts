import { ref } from 'vue'
import { defineStore } from 'pinia'
import { DEFAULT_CITY_CODE } from '../utils/regions'

/** 当前城市：首页 / 列表 / 详情 / 对话共享 */
export const useCityStore = defineStore('city', () => {
  const cityCode = ref(DEFAULT_CITY_CODE)

  function setCity(code: string | number | null | undefined) {
    if (code === null || code === undefined || code === '') return
    cityCode.value = String(code)
  }

  return { cityCode, setCity }
})
