import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const WEB_ROOT = path.resolve(import.meta.dirname, '../..')

describe('architecture: optical compositor safety & CJK font routing', () => {
  it('declares five-locale :lang() CJK typography routing and dual-track reduced-motion rules', () => {
    const bridgeCss = fs.readFileSync(path.join(WEB_ROOT, 'packages/design-system/src/styles/kanri-bridge.css'), 'utf8')
    for (const lang of ['zh-Hans', 'zh-Hant', 'ja', 'ko', 'en']) {
      expect(bridgeCss).toContain(`:lang(${lang})`)
    }
    const motionCss = fs.readFileSync(
      path.join(WEB_ROOT, 'packages/design-system/src/styles/interactions-and-reduced-motion.css'),
      'utf8',
    )
    expect(motionCss).toContain('prefers-reduced-motion: reduce')
  })

  it('ships Zero-FOUC critical boot CSS and theme script in index.html', () => {
    const html = fs.readFileSync(path.join(WEB_ROOT, 'index.html'), 'utf8')
    expect(html).toContain('data-kanri-critical="true"')
    expect(html).toContain('#141416')
    expect(html).toContain('kanri:web:prefs:visual:v2')
  })
})
