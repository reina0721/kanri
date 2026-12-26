import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

describe('Optical compositor safety & dokidoki sakura pink invariants', () => {
  it('preserves pure white #ffffff canvas and #f06e8e sakura pink default accent', () => {
    const webCss = fs.readFileSync(path.join(FRONTEND_ROOT, 'apps', 'web', 'src', 'styles.css'), 'utf8')
    const shellCss = fs.readFileSync(path.join(FRONTEND_ROOT, 'packages', 'app-shell', 'src', 'chrome', 'app-shell.css'), 'utf8')
    expect(webCss).toContain('#f06e8e')
    expect(shellCss).toContain('#ffffff')
    expect(shellCss).toContain('backdrop-filter: blur(20px) saturate(180%)')
  })
})
