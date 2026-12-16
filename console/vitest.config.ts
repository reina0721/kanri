import fs from 'node:fs'
import { playwright } from '@vitest/browser-playwright'
import { chromium } from 'playwright'
import { defineConfig, mergeConfig } from 'vitest/config'
import viteConfig from './vite.config'

function resolveLaunchOptions() {
  try {
    if (fs.existsSync(chromium.executablePath())) {
      return undefined
    }
  } catch {
    // Fall back to system Chromium/Chrome/Edge if Playwright browser is not downloaded yet.
  }
  const candidates = [
    process.env.CHROME_PATH,
    'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
    'C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ].filter((p): p is string => Boolean(p))

  for (const executablePath of candidates) {
    if (fs.existsSync(executablePath)) {
      return { executablePath }
    }
  }
  return undefined
}

const testConfig = defineConfig({
  optimizeDeps: {
    include: [
      '@dnd-kit/core',
      '@dnd-kit/utilities',
      '@radix-ui/react-popover',
      '@radix-ui/react-checkbox',
      '@radix-ui/react-select',
      '@radix-ui/react-switch',
      '@radix-ui/react-tabs',
      '@radix-ui/react-dialog',
      '@radix-ui/react-dropdown-menu',
      'cmdk',
    ],
  },
  test: {
    browser: {
      enabled: true,
      provider: playwright({
        launchOptions: resolveLaunchOptions(),
      }),
      instances: [{ browser: 'chromium' }],
    },
  },
})

export default defineConfig((env) => mergeConfig(viteConfig(env), testConfig))
