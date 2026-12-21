import { computed } from 'vue'
import { useCityStore } from '../stores/city'
import {
  canRetryLocation,
  locateNearestCity,
  locationHint,
  locationHintTitle,
  type LocationResult
} from '../utils/location'

/**
 * 定位与当前城市的组合式封装：定位成功后写回城市 Store（首页 / 列表 / 详情 / 对话共享）。
 * 页面仍自行处理请求序号等竞态细节。
 */
export function useLocation() {
  const cityStore = useCityStore()
  const cityCode = computed({
    get: () => cityStore.cityCode,
    set: (value: string) => cityStore.setCity(value)
  })

  async function detectCity(): Promise<LocationResult> {
    const result = await locateNearestCity()
    if (result.status === 'located') cityStore.setCity(result.cityCode)
    return result
  }

  return {
    cityStore,
    cityCode,
    detectCity,
    locateNearestCity,
    canRetryLocation,
    locationHint,
    locationHintTitle
  }
}
