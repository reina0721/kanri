import react from '@vitejs/plugin-react'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vitest/config'

const root = path.dirname(fileURLToPath(import.meta.url))

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': path.join(root, 'apps/web/src'),
      '@kanri/host-ports': path.join(root, 'packages/host-ports/src/index.ts'),
      '@kanri/i18n': path.join(root, 'packages/i18n/src/index.ts'),
      '@kanri/contracts-sdk': path.join(root, 'packages/contracts-sdk/src/index.ts'),
      '@kanri/design-system': path.join(root, 'packages/design-system/src/index.ts'),
      '@kanri/app-shell': path.join(root, 'packages/app-shell/src/index.ts'),
      '@kanri/domain-cloud-docs': path.join(root, 'packages/domains/cloud-docs/src/index.ts'),
      '@kanri/domain-forms-studio': path.join(root, 'packages/domains/forms-studio/src/index.ts'),
      '@kanri/domain-bitable': path.join(root, 'packages/domains/bitable/src/index.ts'),
      '@kanri/domain-sheets': path.join(root, 'packages/domains/sheets/src/index.ts'),
      '@kanri/domain-whiteboard': path.join(root, 'packages/domains/whiteboard/src/index.ts'),
      '@kanri/domain-mindnotes': path.join(root, 'packages/domains/mindnotes/src/index.ts'),
      '@kanri/domain-presentation': path.join(root, 'packages/domains/presentation/src/index.ts'),
      '@kanri/domain-ai-agent': path.join(root, 'packages/domains/ai-agent/src/index.ts'),
      '@kanri/domain-drive': path.join(root, 'packages/domains/drive/src/index.ts'),
      '@kanri/domain-office-preview': path.join(root, 'packages/domains/office-preview/src/index.ts'),
      '@kanri/domain-calendar-tasks': path.join(root, 'packages/domains/calendar-tasks/src/index.ts'),
      '@kanri/domain-inbox': path.join(root, 'packages/domains/inbox/src/index.ts'),
      '@kanri/domain-templates': path.join(root, 'packages/domains/templates/src/index.ts'),
      '@kanri/domain-auth-settings': path.join(root, 'packages/domains/auth-settings/src/index.ts'),
    },
  },
  test: {
    environment: 'happy-dom',
    globals: true,
    pool: 'threads',
    maxWorkers: 1,
    isolate: false,
    include: [
      'packages/**/*.test.{ts,tsx}',
      'apps/**/*.test.{ts,tsx}',
      'tests/arch/**/*.test.ts',
    ],
  },
})
