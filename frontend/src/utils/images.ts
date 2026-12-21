// 站点与车辆图片全部放在本地（public/img）。

export interface CarImageSource {
  title?: string | null
  coverImg?: string | null
  category?: number | string | null
}

// 车商没有设置封面图时，按车型分类使用默认图
const CATEGORY_IMAGE: Record<string, string> = {
  1: '/img/cars/cat-1.webp', // 经济型
  2: '/img/cars/cat-2.webp', // 舒适型
  3: '/img/cars/cat-3.webp', // 豪华型
  4: '/img/cars/cat-4.webp', // SUV
  5: '/img/cars/cat-5.webp', // MPV
  6: '/img/cars/cat-6.webp' // 新能源
}

/** 车辆图片：优先车商设置的封面图（coverImg），否则按车型分类取本地图 */
export function carImage(car?: CarImageSource | null): string {
  if (car?.coverImg) return car.coverImg
  const key = car?.category === null || car?.category === undefined ? '' : String(car.category)
  return CATEGORY_IMAGE[key] || CATEGORY_IMAGE[2]
}

export const HERO_IMAGE = '/img/site/hero.webp'
export const LOGIN_IMAGE = '/img/site/login.webp'
export const CTA_IMAGE = '/img/site/cta.webp'
