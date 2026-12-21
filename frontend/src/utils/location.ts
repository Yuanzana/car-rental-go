import coordinateData from '../data/city-coordinates.json'
import { DEFAULT_CITY_CODE, cityShortName, findCity } from './regions'

export const LOCATION_TIMEOUT_MS = 6000
// 只用于“所在城市”级匹配，不用于门牌/门店导航。超出该半径视为不在服务范围。
export const MAX_MATCH_DISTANCE_KM = 450

interface CityPoint {
  cityCode: string
  lng: number
  lat: number
}

const cities = coordinateData.cities as Record<string, { lng: number; lat: number }>
const cityPoints: CityPoint[] = Object.entries(cities)
  .map(([cityCode, point]) => ({ cityCode, lng: point.lng, lat: point.lat }))
  .filter((point) => findCity(point.cityCode))

const toRadians = (degrees: number) => (degrees * Math.PI) / 180

/** Great-circle distance in kilometres between two longitude/latitude points. */
export function distanceKm(lng1: number, lat1: number, lng2: number, lat2: number): number {
  const dLat = toRadians(lat2 - lat1)
  const dLng = toRadians(lng2 - lng1)
  const a = Math.sin(dLat / 2) ** 2
    + Math.cos(toRadians(lat1)) * Math.cos(toRadians(lat2)) * Math.sin(dLng / 2) ** 2
  return 6371 * 2 * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a))
}

export interface NearestCity {
  cityCode: string
  distanceKm: number
}

/**
 * Finds the supported city whose administrative centre is nearest to the coordinates.
 * Returns null when coordinates are invalid or no city is within the service radius.
 */
export function findNearestSupportedCity(longitude: unknown, latitude: unknown): NearestCity | null {
  const lng = Number(longitude)
  const lat = Number(latitude)
  if (!Number.isFinite(lng) || !Number.isFinite(lat) || Math.abs(lng) > 180 || Math.abs(lat) > 90) {
    return null
  }
  const nearest = cityPoints.reduce<{ cityCode: string | null; distanceKm: number }>((best, point) => {
    const distance = distanceKm(lng, lat, point.lng, point.lat)
    return distance < best.distanceKm ? { cityCode: point.cityCode, distanceKm: distance } : best
  }, { cityCode: null, distanceKm: Infinity })
  return nearest.cityCode && nearest.distanceKm <= MAX_MATCH_DISTANCE_KM
    ? { cityCode: nearest.cityCode, distanceKm: nearest.distanceKm }
    : null
}

export type LocationFailureStatus = 'denied' | 'timeout' | 'unavailable' | 'unsupported' | 'insecure' | 'out-of-coverage'
export type LocationResult =
  | { status: 'located'; cityCode: string; distanceKm: number }
  | { status: LocationFailureStatus }

export interface LocationHintState {
  status: string
  cityCode?: string
}

function failure(status: LocationFailureStatus): { status: LocationFailureStatus } {
  return { status }
}

export interface LocateOptions {
  geolocation?: Geolocation | null
  secureContext?: boolean
  timeoutMs?: number
  nearest?: (lng: unknown, lat: unknown) => NearestCity | null
}

/**
 * Resolves to one of:
 *  - { status: 'located', cityCode, distanceKm }
 *  - { status: 'denied' | 'timeout' | 'unavailable' | 'unsupported' | 'insecure' | 'out-of-coverage' }
 * Never rejects; callers can always fall back to DEFAULT_CITY_CODE.
 * Options exist only to make platform checks and the timeout testable.
 */
export function locateNearestCity(options: LocateOptions = {}): Promise<LocationResult> {
  const {
    geolocation = typeof navigator !== 'undefined' ? navigator.geolocation : null,
    secureContext = typeof window !== 'undefined' ? window.isSecureContext !== false : true,
    timeoutMs = LOCATION_TIMEOUT_MS,
    nearest = findNearestSupportedCity
  } = options

  if (!secureContext) return Promise.resolve(failure('insecure'))
  if (!geolocation || typeof geolocation.getCurrentPosition !== 'function') {
    return Promise.resolve(failure('unsupported'))
  }

  return new Promise((resolve) => {
    let settled = false
    let timer: ReturnType<typeof setTimeout> | null = null
    const finish = (result: LocationResult) => {
      if (settled) return
      settled = true
      if (timer) clearTimeout(timer)
      resolve(result)
    }
    timer = setTimeout(() => finish(failure('timeout')), timeoutMs)

    try {
      geolocation.getCurrentPosition(
        (position) => {
          const matched = nearest(position?.coords?.longitude, position?.coords?.latitude)
          finish(matched ? { status: 'located', ...matched } : failure('out-of-coverage'))
        },
        (error) => {
          const byCode: Record<number, LocationFailureStatus> = { 1: 'denied', 2: 'unavailable', 3: 'timeout' }
          finish(failure(byCode[error?.code] || 'unavailable'))
        },
        { enableHighAccuracy: false, timeout: timeoutMs, maximumAge: 5 * 60 * 1000 }
      )
    } catch {
      finish(failure('unavailable'))
    }
  })
}

export function canRetryLocation(state?: LocationHintState | null): boolean {
  return !!state && ['denied', 'timeout', 'unavailable', 'out-of-coverage'].includes(state.status)
}

/** Short, truthful status text for both Home and Cars. Manual selections have no automatic hint. */
export function locationHint(state?: LocationHintState | null): string {
  const fallback = cityShortName(DEFAULT_CITY_CODE)
  switch (state?.status) {
    case 'locating':
      return '正在定位当前城市，为你匹配附近车辆…'
    case 'located':
      return `已定位到${cityShortName(state.cityCode, fallback)}，当前展示当地车辆`
    case 'denied':
      return `未获得定位权限，先展示${fallback}车辆；可重试或手动选择城市`
    case 'insecure':
      return `当前页面非 HTTPS，无法自动定位；先展示${fallback}车辆`
    case 'unsupported':
      return `当前浏览器不支持定位，先展示${fallback}车辆；可手动选择城市`
    case 'timeout':
      return `定位超时，先展示${fallback}车辆；可重试或手动选择城市`
    case 'out-of-coverage':
      return `当前位置附近暂无服务城市，先展示${fallback}车辆；可手动选择城市`
    case 'unavailable':
      return `暂时无法获取当前位置，先展示${fallback}车辆；可重试或手动选择城市`
    default:
      return ''
  }
}

export function locationHintTitle(state?: LocationHintState | null): string {
  if (state?.status === 'located') return '根据浏览器当前位置匹配最近的已开通城市中心，仅供城市级筛选，不会上传或保存位置'
  return '定位仅用于匹配所在城市，不会上传或保存位置'
}
