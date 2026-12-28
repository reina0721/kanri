import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import {
  LEGACY_THEME_STORAGE_KEYS,
  THEME_STORAGE_KEYS,
  ZERO_FOUC_INIT_SCRIPT,
} from '../../apps/web/src/lib/theme-storage'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')
const WEB_ROOT = path.join(FRONTEND_ROOT, 'apps', 'web')
const WEB_SRC_DIR = path.join(WEB_ROOT, 'src')
const WEB_STORES_DIR = path.join(WEB_SRC_DIR, 'stores')
const DESIGN_SYSTEM_DIR = path.join(FRONTEND_ROOT, 'packages', 'design-system')

describe('Workspace functional invariants', () => {
  describe('Zero-FOUC storage key parity across theme-storage.ts, vite.config.ts, index.html, and stores/ui.ts', () => {
    it('embeds every canonical and legacy Zero-FOUC storage key in ZERO_FOUC_INIT_SCRIPT', () => {
      const requiredCanonicalKeys = [
        THEME_STORAGE_KEYS.themeMode,
        THEME_STORAGE_KEYS.accentColor,
        THEME_STORAGE_KEYS.accentCustom,
        THEME_STORAGE_KEYS.reducedMotion,
        THEME_STORAGE_KEYS.locale,
      ]
      for (const key of requiredCanonicalKeys) {
        expect(ZERO_FOUC_INIT_SCRIPT).toContain(JSON.stringify(key))
      }

      const requiredLegacyKeys = [
        LEGACY_THEME_STORAGE_KEYS.themeMode,
        LEGACY_THEME_STORAGE_KEYS.accentColor,
      ]
      for (const key of requiredLegacyKeys) {
        expect(ZERO_FOUC_INIT_SCRIPT).toContain(JSON.stringify(key))
      }
    })

    it('injects ZERO_FOUC_INIT_SCRIPT via vite.config.ts into index.html without duplicating raw keys', () => {
      const viteConfigPath = path.join(WEB_ROOT, 'vite.config.ts')
      const indexHtmlPath = path.join(WEB_ROOT, 'index.html')

      const viteConfigSrc = fs.readFileSync(viteConfigPath, 'utf8')
      const indexHtmlSrc = fs.readFileSync(indexHtmlPath, 'utf8')

      expect(viteConfigSrc).toMatch(/from '\.\/src\/lib\/theme-storage(?:\.ts)?'/)
      expect(viteConfigSrc).toContain('ZERO_FOUC_INIT_SCRIPT')
      expect(viteConfigSrc).toContain('<!--KANRI_ZERO_FOUC_SCRIPT-->')
      expect(indexHtmlSrc).toContain('<!--KANRI_ZERO_FOUC_SCRIPT-->')

      for (const key of [
        ...Object.values(THEME_STORAGE_KEYS),
        ...Object.values(LEGACY_THEME_STORAGE_KEYS),
      ]) {
        expect(viteConfigSrc).not.toContain(`'${key}'`)
        expect(viteConfigSrc).not.toContain(`"${key}"`)
        expect(indexHtmlSrc).not.toContain(`'${key}'`)
        expect(indexHtmlSrc).not.toContain(`"${key}"`)
      }
    })

    it('uses THEME_STORAGE_KEYS in stores/ui.ts without raw duplicated localStorage key strings', () => {
      const uiStorePath = path.join(WEB_STORES_DIR, 'ui.ts')
      const uiStoreSrc = fs.readFileSync(uiStorePath, 'utf8')

      expect(uiStoreSrc).toContain("from '@/lib/theme-storage'")
      expect(uiStoreSrc).toContain('THEME_STORAGE_KEYS')

      for (const key of [
        ...Object.values(THEME_STORAGE_KEYS),
        ...Object.values(LEGACY_THEME_STORAGE_KEYS),
      ]) {
        expect(uiStoreSrc).not.toContain(`'${key}'`)
        expect(uiStoreSrc).not.toContain(`"${key}"`)
      }
    })
  })

  describe('CSS typography and animation integration', () => {
    it('loads @tailwindcss/typography and tw-animate-css in apps/web/src/styles/globals.css', () => {
      const globalsCssPath = path.join(WEB_SRC_DIR, 'styles', 'globals.css')
      expect(fs.existsSync(globalsCssPath)).toBe(true)
      const globalsCss = fs.readFileSync(globalsCssPath, 'utf8')

      expect(globalsCss).toMatch(/@import\s+["']tw-animate-css["']\s*;/)
      expect(globalsCss).toMatch(/@plugin\s+["']@tailwindcss\/typography["']\s*;/)
    })
  })

  describe('TanStack Router root error and not-found boundaries', () => {
    it('wires notFoundComponent and errorComponent in apps/web/src/routes/__root.tsx', () => {
      const rootRoutePath = path.join(WEB_SRC_DIR, 'routes', '__root.tsx')
      expect(fs.existsSync(rootRoutePath)).toBe(true)

      const rootRouteSrc = fs.readFileSync(rootRoutePath, 'utf8')
      expect(rootRouteSrc).toContain('notFoundComponent')
      expect(rootRouteSrc).toContain('errorComponent')
    })
  })

  describe('@kanri/design-system CSS export conditions', () => {
    it('exposes the "style" export condition for theme.css and tokens.css and points to existing files', () => {
      const pkgPath = path.join(DESIGN_SYSTEM_DIR, 'package.json')
      const pkg = JSON.parse(fs.readFileSync(pkgPath, 'utf8')) as {
        exports?: Record<string, string | Record<string, string>>
      }

      expect(pkg.exports).toBeDefined()

      for (const subpath of ['./theme.css', './tokens.css'] as const) {
        const entry = pkg.exports?.[subpath]
        expect(typeof entry).toBe('object')
        if (typeof entry === 'object' && entry !== null) {
          const styleTarget = entry.style
          expect(typeof styleTarget).toBe('string')
          if (typeof styleTarget === 'string') {
            expect(styleTarget.endsWith('.css')).toBe(true)
            expect(fs.existsSync(path.join(DESIGN_SYSTEM_DIR, styleTarget))).toBe(true)
          }
        }
      }
    })
  })
})
