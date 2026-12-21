import { describe, expect, it } from 'vitest'
import {
  cityName,
  cityShortName,
  DEFAULT_CITY_CODE,
  findCity,
  provinceName,
  REGION_OPTIONS
} from '../../src/utils/regions'
import {
  canRetryLocation,
  distanceKm,
  findNearestSupportedCity,
  locateNearestCity,
  locationHint,
  locationHintTitle,
  MAX_MATCH_DISTANCE_KM
} from '../../src/utils/location'

describe('regions', () => {
  it('loads the national province/city dataset', () => {
    expect(REGION_OPTIONS.length).toBeGreaterThanOrEqual(34)
    const cities = REGION_OPTIONS.flatMap((p) => p.cities)
    expect(cities.length).toBeGreaterThanOrEqual(340)
    expect(findCity(DEFAULT_CITY_CODE)?.name).toContain('上海')
  })

  it('resolves city and province names with fallbacks', () => {
    expect(cityName('310100')).toContain('上海')
    expect(cityShortName('310100')).toBeTruthy()
    expect(provinceName('310100')).toBeTruthy()
    expect(findCity('999999')).toBeNull()
    expect(cityName('999999')).toBe('全国')
    expect(cityName(null, '未知')).toBe('未知')
    expect(cityShortName(undefined, '—')).toBe('—')
    expect(provinceName(null)).toBe('')
  })
})

describe('location utilities', () => {
  it('computes great-circle distance', () => {
    expect(distanceKm(121.4737, 31.2304, 121.4737, 31.2304)).toBeCloseTo(0, 5)
    // 上海 → 北京 约 1060–1100 km
    const d = distanceKm(121.4737, 31.2304, 116.4074, 39.9042)
    expect(d).toBeGreaterThan(1000)
    expect(d).toBeLessThan(1150)
  })

  it('finds the nearest supported city and rejects invalid or far coordinates', () => {
    const shanghai = findNearestSupportedCity(121.4737, 31.2304)
    expect(shanghai?.cityCode).toBe('310100')
    expect(shanghai?.distanceKm).toBeLessThan(50)
    expect(findNearestSupportedCity(0, 0)).toBeNull()
    expect(findNearestSupportedCity('abc', 31)).toBeNull()
    expect(findNearestSupportedCity(200, 31)).toBeNull()
    expect(findNearestSupportedCity(121, 100)).toBeNull()
  })

  it('resolves geolocation outcomes without rejecting', async () => {
    const ok = await locateNearestCity({
      secureContext: true,
      geolocation: {
        getCurrentPosition: (success: PositionCallback) =>
          success({ coords: { longitude: 121.4737, latitude: 31.2304 } } as GeolocationPosition)
      } as unknown as Geolocation
    })
    expect(ok.status).toBe('located')
    if (ok.status === 'located') expect(ok.cityCode).toBe('310100')

    const outside = await locateNearestCity({
      secureContext: true,
      geolocation: {
        getCurrentPosition: (success: PositionCallback) =>
          success({ coords: { longitude: 0, latitude: 0 } } as GeolocationPosition)
      } as unknown as Geolocation
    })
    expect(outside).toEqual({ status: 'out-of-coverage' })

    const denied = await locateNearestCity({
      secureContext: true,
      geolocation: {
        getCurrentPosition: (_s: PositionCallback, error?: PositionErrorCallback) =>
          error?.({ code: 1 } as GeolocationPositionError)
      } as unknown as Geolocation
    })
    expect(denied).toEqual({ status: 'denied' })

    const unsupported = await locateNearestCity({ secureContext: true, geolocation: null })
    expect(unsupported).toEqual({ status: 'unsupported' })

    const insecure = await locateNearestCity({ secureContext: false })
    expect(insecure).toEqual({ status: 'insecure' })

    expect(
      await locateNearestCity({
        secureContext: true,
        geolocation: {
          getCurrentPosition: () => {
            throw new Error('blocked')
          }
        } as unknown as Geolocation
      })
    ).toEqual({ status: 'unavailable' })
  })

  it('times out when geolocation never settles', async () => {
    const result = await locateNearestCity({
      secureContext: true,
      timeoutMs: 10,
      geolocation: { getCurrentPosition: () => undefined } as unknown as Geolocation
    })
    expect(result).toEqual({ status: 'timeout' })
  })

  it('builds truthful hint text and retryability', () => {
    expect(locationHint({ status: 'locating' })).toContain('正在定位')
    expect(locationHint({ status: 'located', cityCode: '310100' })).toContain('上海')
    expect(locationHint({ status: 'denied' })).toContain('未获得定位权限')
    expect(locationHint({ status: 'manual' })).toBe('')
    expect(locationHintTitle({ status: 'located' })).toContain('不会上传或保存位置')
    expect(locationHintTitle({ status: 'denied' })).toContain('不会上传或保存位置')
    expect(canRetryLocation({ status: 'denied' })).toBe(true)
    expect(canRetryLocation({ status: 'timeout' })).toBe(true)
    expect(canRetryLocation({ status: 'located' })).toBe(false)
    expect(canRetryLocation(null)).toBe(false)
    expect(MAX_MATCH_DISTANCE_KM).toBe(450)
  })
})
