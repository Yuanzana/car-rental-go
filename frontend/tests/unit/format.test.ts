import { describe, expect, it } from 'vitest'
import {
  displayMoney,
  formatAmount,
  formatDate,
  formatDateTime,
  formatDateTimeMinute,
  formatFileSize,
  formatMoney,
  formatMs,
  formatPercent,
  formatShortDateTime
} from '../../src/utils/format'
import { errorMessage } from '../../src/utils/error'
import { isHttpUrl } from '../../src/utils/url'
import { carImage, CTA_IMAGE, HERO_IMAGE, LOGIN_IMAGE } from '../../src/utils/images'

describe('format utils', () => {
  it('formats money with two decimals and fallbacks', () => {
    expect(formatMoney(12)).toBe('12.00')
    expect(formatMoney('12.345')).toBe('12.35')
    expect(formatMoney(null)).toBe('0.00')
    expect(formatMoney('', '--')).toBe('--')
    expect(formatMoney('abc', '--')).toBe('--')
    expect(displayMoney(12.5)).toBe('12.5')
    expect(displayMoney(undefined, '—')).toBe('—')
    expect(formatAmount('3.1')).toBe('3.10')
    expect(formatAmount(undefined)).toBe('0.00')
  })

  it('formats dates and times', () => {
    expect(formatDateTime('2026-12-21T14:03:04.000+08:00')).toBe('2026-12-21 14:03:04')
    expect(formatDateTime('')).toBe('')
    expect(formatDateTimeMinute('2026-12-21T14:03:04')).toBe('2026-12-21 14:03')
    expect(formatDateTimeMinute(null)).toBe('—')
    expect(formatShortDateTime('2026-12-21T14:03:04')).toBe('12-21 14:03')
    expect(formatShortDateTime(null)).toBe('')
    expect(formatDate('2026-12-21T14:03:04')).toBe('2026-12-21')
    expect(formatDate(null, '—')).toBe('—')
  })

  it('formats percent, milliseconds and file size', () => {
    expect(formatPercent(0.93)).toBe('93.0%')
    expect(formatPercent(0.1234, 2)).toBe('12.34%')
    expect(formatPercent('bad')).toBe('—')
    expect(formatMs(0)).toBe('0 ms')
    expect(formatMs(999)).toBe('999 ms')
    expect(formatMs(1500)).toBe('1.50 s')
    expect(formatMs(null)).toBe('—')
    expect(formatFileSize(512)).toBe('512 B')
    expect(formatFileSize(2048)).toBe('2.0 KB')
    expect(formatFileSize(8 * 1024 * 1024)).toBe('8.00 MB')
    expect(formatFileSize(-1)).toBe('—')
  })
})

describe('error and url utils', () => {
  it('extracts messages safely', () => {
    expect(errorMessage(new Error('boom'))).toBe('boom')
    expect(errorMessage({ message: '对象错误' })).toBe('对象错误')
    expect(errorMessage('字符串错误')).toBe('字符串错误')
    expect(errorMessage({})).toBe('请求失败')
    expect(errorMessage(null, '兜底')).toBe('兜底')
  })

  it('only accepts http(s) urls', () => {
    expect(isHttpUrl('https://example.com/path')).toBe(true)
    expect(isHttpUrl(' http://example.com ')).toBe(true)
    expect(isHttpUrl('javascript:alert(1)')).toBe(false)
    expect(isHttpUrl('ftp://example.com')).toBe(false)
    expect(isHttpUrl('')).toBe(false)
    expect(isHttpUrl(null)).toBe(false)
  })
})

describe('image helpers', () => {
  it('prefers coverImg and falls back by category', () => {
    expect(carImage({ coverImg: '/uploads/a.jpg', category: 1 })).toBe('/uploads/a.jpg')
    expect(carImage({ category: 4 })).toBe('/img/cars/cat-4.webp')
    expect(carImage({ category: '6' })).toBe('/img/cars/cat-6.webp')
    expect(carImage({ category: null })).toBe('/img/cars/cat-2.webp')
    expect(carImage({ category: 999 })).toBe('/img/cars/cat-2.webp')
    expect(carImage(null)).toBe('/img/cars/cat-2.webp')
    expect(HERO_IMAGE).toBe('/img/site/hero.webp')
    expect(LOGIN_IMAGE).toBe('/img/site/login.webp')
    expect(CTA_IMAGE).toBe('/img/site/cta.webp')
  })
})
