import { afterEach, expect, it, vi } from 'vitest'
import fixture from '../../../../backend/extensions/domains/site/runtimeconfig/testdata/public-site-config.json'
import { useSiteConfigStore } from '@/stores/siteConfig'
import i18next from '@/lib/i18n'
import { getActiveLocale } from './client'

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.removeItem('kanri-locale')
})

it('applies the complete public projection and respects an explicit language preference on refresh', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => Response.json(fixture)))
  const site = useSiteConfigStore.getState()
  const config = await site.loadSiteConfig(true)
  expect(config).toEqual(fixture.data)
  expect(config.preview.watermarkRotation).toBe(0)
  expect(document.title).toBe(fixture.data.siteName)
  expect(document.querySelector('link[data-site-icon]')?.getAttribute('href')).toBe('/favicon.ico')
  expect(i18next.language).toBe('ja')
  expect(getActiveLocale()).toBe('ja')
  expect(localStorage.getItem('kanri-locale')).toBeNull()

  localStorage.setItem('kanri-locale', 'ko')
  const restored = { ...fixture.data, siteName: 'Restored Library', faviconUrl: '' }
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ data: restored })))
  await site.loadSiteConfig(true)
  expect(document.title).toBe(restored.siteName)
  expect(document.querySelector('link[data-site-icon]')).toBeNull()
  expect(i18next.language).toBe('ko')
})
