import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import i18next from './i18n'
import { RuntimeConfigPanel } from '@/features/system/runtime-config-panel'
import fixture from '../../../backend/extensions/domains/site/runtimeconfig/testdata/public-site-config.json'
import { SiteBranding, SiteFooter } from '@/components/site-branding'
import { getConsoleLocale, http } from './api-client'
import { publicSiteConfigQuery } from './site-config'

afterEach(() => {
  vi.restoreAllMocks()
  localStorage.removeItem('kanri-console-locale')
})

it('loads the public contract before login and reapplies the branding after invalidation', async () => {
  let response = fixture
  const request = vi.spyOn(http, 'request').mockImplementation(async () => ({ status: 200, data: response }))
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const screen = await render(
    <QueryClientProvider client={client}>
      <SiteBranding />
      <SiteFooter />
    </QueryClientProvider>,
  )
  await expect.element(screen.getByText(fixture.data.customFooterText)).toBeVisible()
  await expect.element(screen.getByRole('link', { name: fixture.data.supportEmail })).toHaveAttribute('href', 'mailto:' + fixture.data.supportEmail)
  expect(client.getQueryData(publicSiteConfigQuery.queryKey)).toEqual(fixture.data)
  expect(document.title).toContain(fixture.data.siteName)
  await expect.poll(() => getConsoleLocale()).toBe('ja')
  expect(localStorage.getItem('kanri-console-locale')).toBeNull()
  localStorage.setItem('kanri-console-locale', 'ko')
  response = { data: { ...fixture.data, siteName: 'Restored Library', faviconUrl: '' } }
  await client.invalidateQueries({ queryKey: publicSiteConfigQuery.queryKey })
  await expect.poll(() => document.title).toContain('Restored Library')
  expect(document.querySelector('link[data-site-icon]')).toBeNull()
  expect(getConsoleLocale()).toBe('ko')
  expect(request).toHaveBeenLastCalledWith(expect.objectContaining({
    url: '/api/v1/site/config',
    headers: expect.objectContaining({ 'Cache-Control': 'no-cache' }),
  }))
})

it('refreshes public branding from the runtime form after saving and restoring a revision', async () => {
  localStorage.setItem('kanri-console-locale', 'en')
  await i18next.changeLanguage('en')
  let version = 1
  let name = fixture.data.siteName
  const schema = {
    namespace: 'site.branding',
    fields: [
      { key: 'siteName', type: 'string', descriptionKey: 'site.branding.site_name' },
      { key: 'publicBaseUrl', type: 'string', descriptionKey: 'site.branding.public_base_url' },
    ],
  }
  const namespaceView = () => ({ schema, namespace: schema.namespace, version, values: { siteName: name } })
  const request = vi.spyOn(http, 'request').mockImplementation(async (req) => {
    let data: unknown
    switch (req.url) {
      case '/api/v1/site/config':
        data = { ...fixture.data, siteName: name }
        break
      case '/api/v1/admin/runtime-config/schemas':
        data = [schema]
        break
      case '/api/v1/admin/runtime-config/site.branding':
        if (req.method === 'PUT') {
          name = (req.data as { values: { siteName: string } }).values.siteName
          version += 1
        }
        data = namespaceView()
        break
      case '/api/v1/admin/runtime-config/site.branding/revisions':
        data = [{ version: 1, action: 'update', createdAt: '2026-12-01T00:00:00Z' }]
        break
      case '/api/v1/admin/runtime-config/site.branding/rollback':
        expect(req.data).toMatchObject({ targetVersion: 1 })
        name = fixture.data.siteName
        version += 1
        data = namespaceView()
        break
      default:
        throw new Error('Unexpected request ' + req.url)
    }
    return { status: 200, data }
  })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const screen = await render(
    <QueryClientProvider client={client}>
      <SiteBranding />
      <RuntimeConfigPanel initialNamespace='site.branding' />
    </QueryClientProvider>,
  )
  await expect.element(screen.getByRole('textbox', { name: 'Public web URL' })).toHaveAccessibleDescription(/For local or intranet use, you can leave this empty/)
  await userEvent.fill(screen.getByRole('textbox', { name: 'Site name' }), 'Ocean Archive')
  await userEvent.click(screen.getByRole('button', { name: 'Save & Apply' }))
  await expect.poll(() => document.title).toContain('Ocean Archive')
  await userEvent.click(screen.getByRole('button', { name: 'Rollback to Here' }))
  expect(version).toBe(2)
  await userEvent.click(
    screen.getByRole('alertdialog').getByRole('button', { name: 'Rollback to Here' }),
  )
  await expect.poll(() => document.title).toContain(fixture.data.siteName)
  expect(version).toBe(3)
  expect(request.mock.calls.filter(([req]) => req.url === '/api/v1/site/config')).toHaveLength(3)
})
