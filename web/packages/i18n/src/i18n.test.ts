import { describe, expect, it } from 'vitest'
import {
  BASE_MESSAGES,
  SUPPORTED_LOCALES,
  formatByteSize,
  formatDistance,
  negotiateAcceptLanguage,
  normalizeLocale,
  resolveTextDirection,
  tBase,
} from './index.ts'

describe('i18n foundation', () => {
  it('negotiates RFC Accept-Language weights and normalizes variants across all 5 locales', () => {
    expect(normalizeLocale('zh_TW')).toBe('zh-Hant')
    expect(normalizeLocale('zh-CN')).toBe('zh-Hans')
    expect(normalizeLocale('ja-JP')).toBe('ja')
    expect(negotiateAcceptLanguage('fr-FR;q=0.9, ja;q=0.8, en-US;q=0.7')).toBe('ja')
    expect(negotiateAcceptLanguage('zh-HK, zh-Hans;q=0.8')).toBe('zh-Hant')
    expect(resolveTextDirection('ar-SA')).toBe('rtl')
    expect(resolveTextDirection('zh-Hans')).toBe('ltr')
  })

  it('interpolates parameters cleanly and formats units/bytes', () => {
    expect(tBase('zh-Hans', 'auth.continueAfterLogin', { action: '点赞' })).toBe(
      '完成登录后将自动继续「点赞」',
    )
    expect(tBase('en', 'realtime.connected', { channels: 3, shards: 1 })).toBe(
      'Realtime connected (3 active channels / 1 shards)',
    )
    expect(formatDistance(1609.344, 'imperial', 'en')).toBe('1 mi')
    expect(formatDistance(2500, 'metric', 'zh-Hans')).toBe('2.5 km')
    expect(formatByteSize(1536, 'en')).toBe('1.5 KiB')
    expect(Object.keys(BASE_MESSAGES)).toEqual([...SUPPORTED_LOCALES])
  })
})
