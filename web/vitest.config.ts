import react from '@vitejs/plugin-react'
import path from 'path'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    globals: true,
    testTimeout: 30_000,
    setupFiles: ['./src/test-setup.ts'],
    include: [
      'src/**/*.test.{ts,tsx}',
      'packages/**/*.test.{ts,tsx}',
      'tests/arch/**/*.test.ts',
      'scripts/**/*.test.ts',
      'vite.config.test.ts',
    ],
    coverage: {
      provider: 'v8',
      reporter: ['text', 'lcov'],
      include: ['src/**/*.{ts,tsx}', 'packages/**/*.{ts,tsx}'],
      exclude: ['src/**/*.test.{ts,tsx}', 'src/test-setup.ts', 'src/main.tsx'],
    },
  },
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
      '@kanri/design-system/office': path.resolve(import.meta.dirname, './packages/design-system/src/primitives/office/index.ts'),
      '@kanri/design-system/boot-script': path.resolve(import.meta.dirname, './packages/design-system/src/tokens/boot-script.ts'),
      '@kanri/design-system/theme.css': path.resolve(import.meta.dirname, './packages/design-system/src/styles/theme.css'),
      '@kanri/design-system': path.resolve(import.meta.dirname, './packages/design-system/src/index.ts'),
      '@kanri/host-ports': path.resolve(import.meta.dirname, './packages/host-ports/src/index.ts'),
      '@kanri/i18n': path.resolve(import.meta.dirname, './packages/i18n/src/index.ts'),
      '@kanri/contracts-sdk': path.resolve(import.meta.dirname, './packages/contracts-sdk/src/index.ts'),
      '@kanri/app-shell': path.resolve(import.meta.dirname, './packages/app-shell/src/index.ts'),
    },
  },
})
