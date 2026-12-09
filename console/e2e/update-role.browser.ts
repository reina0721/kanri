import assert from 'node:assert/strict'
import { existsSync } from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { chromium, type Page } from 'playwright'

const site = process.env.KANRI_E2E_SITE
assert.ok(site && new URL(site).hostname === '127.0.0.1', 'Run TestConsoleUpdateRole with the console_e2e build tag')
const dist = path.resolve('dist')
assert.ok(existsSync(path.join(dist, 'index.html')), 'Run pnpm build in console before the browser test')

test('a read-only update operator can save a source after the administrator grants manage', async (t) => {
  const executablePath = [
    process.env.CHROME_PATH,
    chromium.executablePath(),
    'C:/Program Files/Google/Chrome/Application/chrome.exe',
    'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
    '/usr/bin/chromium',
    '/usr/bin/google-chrome',
  ].find((candidate) => candidate && existsSync(candidate))
  const browser = await chromium.launch({ executablePath })
  t.after(() => browser.close())

  async function signIn(email: string, password: string) {
    const context = await browser.newContext({ ignoreHTTPSErrors: true })
    await context.addInitScript(() => localStorage.setItem('kanri-console-locale', 'en'))
    // Serve the production bundle at the fixture's origin. All API traffic reaches serverfull.
    await context.route((url) => url.origin === site && !url.pathname.startsWith('/api/'), (route) => {
      const pathname = new URL(route.request().url()).pathname
      if (route.request().isNavigationRequest()) return route.fulfill({ path: path.join(dist, 'index.html') })
      const asset = path.resolve(dist, '.' + pathname)
      if (!asset.startsWith(dist + path.sep) || !existsSync(asset)) return route.fallback()
      return route.fulfill({ path: asset })
    })
    const page = await context.newPage()
    await page.goto(site + '/sign-in')
    await page.getByTestId('console-login-identifier').fill(email)
    await page.getByTestId('console-login-password').fill(password)
    await page.getByTestId('console-login-submit').click()
    await page.waitForURL(site + '/')
    return page
  }

  async function saveSource(page: Page) {
    const save = page.getByRole('button', { name: 'Save Source', exact: true })
    const [response] = await Promise.all([
      page.waitForResponse(r => r.url().endsWith('/api/v1/admin/system-update/source') && r.request().method() === 'PUT'),
      save.click(),
    ])
    return response
  }

  const operator = await signIn('operator@example.test', 'TestOperatorPassword#72')
  await operator.goto(site + '/system')
  await operator.getByTestId('system-tab-update').click()
  await operator.getByTestId('elevated-unlock-trigger').click()
  await operator.getByTestId('elevated-password-input').fill('TestOperatorPassword#72')
  await operator.getByTestId('elevated-submit-btn').click()
  await operator.getByTestId('elevated-password-input').waitFor({ state: 'hidden' })
  const before = await saveSource(operator)
  assert.equal(before.status(), 403)

  const admin = await signIn('admin@example.test', 'TestAdminPassword#72')
  await admin.goto(site + '/rbac')
  await admin.getByTestId('rbac-config-perms-update_operator').click()
  const dialog = admin.getByRole('dialog')
  assert.equal(await dialog.getByRole('checkbox', { name: /admin\.system_update\.read/ }).isChecked(), true)
  await dialog.getByRole('checkbox', { name: /admin\.system_update\.manage/ }).check()
  const [grant] = await Promise.all([
    admin.waitForResponse(r => r.url().endsWith('/permissions') && r.request().method() === 'PUT'),
    admin.getByTestId('rbac-save-perms-btn').click(),
  ])
  assert.equal(grant.status(), 200)
  assert.deepEqual(grant.request().postDataJSON().permissions.sort(), ['admin.system_update.manage', 'admin.system_update.read'])
  await dialog.waitFor({ state: 'hidden' })

  await operator.getByPlaceholder('stable', { exact: true }).fill('preview')
  const saved = await saveSource(operator)
  assert.equal(saved.status(), 200, await saved.text())
  const restored = await operator.request.get(site + '/api/v1/admin/system-update/source')
  assert.equal(restored.status(), 200)
  assert.equal((await restored.json()).data.channel, 'preview')
})
