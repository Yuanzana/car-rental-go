import regionData from '../data/regions.json'

export interface RegionCity {
  code: string
  name: string
  shortName: string
}

export interface RegionProvince {
  code: string
  name: string
  shortName: string
  cities: RegionCity[]
}

export interface CityInfo extends RegionCity {
  provinceCode: string
  provinceName: string
  provinceShortName: string
}

export const DEFAULT_CITY_CODE = '310100'
export const REGION_OPTIONS = regionData as RegionProvince[]

const cityIndex = new Map<string, CityInfo>()
for (const province of REGION_OPTIONS) {
  for (const city of province.cities) {
    cityIndex.set(city.code, {
      ...city,
      provinceCode: province.code,
      provinceName: province.name,
      provinceShortName: province.shortName
    })
  }
}

export function findCity(code: string | number | null | undefined): CityInfo | null {
  return cityIndex.get(String(code || '')) || null
}

export function cityName(code: string | number | null | undefined, fallback = '全国'): string {
  return findCity(code)?.name || fallback
}

export function cityShortName(code: string | number | null | undefined, fallback = '全国'): string {
  return findCity(code)?.shortName || fallback
}

export function provinceName(code: string | number | null | undefined, fallback = ''): string {
  return findCity(code)?.provinceName || fallback
}
