import fs from 'node:fs'
import path from 'node:path'
import postcss from 'postcss'
import { describe, expect, it } from 'vitest'

const stylesheet = postcss.parse(fs.readFileSync(path.resolve(__dirname, 'index.css'), 'utf8'))

function luminance(hsl: string) {
  const sample = document.createElement('span')
  sample.style.color = `hsl(${hsl})`
  document.body.append(sample)
  const rgb = getComputedStyle(sample).color
  sample.remove()
  const channels = rgb.match(/^rgb\((\d+), (\d+), (\d+)\)$/)
  if (!channels) throw new Error(`Expected an sRGB colour for ${hsl}, got ${rgb}`)
  const [r, g, b] = channels.slice(1).map((channel) => {
    const value = Number(channel) / 255
    return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  })
  return r * 0.2126 + g * 0.7152 + b * 0.0722
}

describe('muted surface and text tokens', () => {
  it.each([':root', '.dark', 'html.dark, body.dark, .dark'])('%s preserves text contrast', (selector) => {
    const values = new Map<string, string>()
    stylesheet.walkRules((rule) => {
      if (rule.selectors.join(', ') === selector) {
        rule.walkDecls((decl) => {
          values.set(decl.prop, decl.value)
        })
      }
    })
    const foreground = luminance(values.get('--muted-foreground') ?? '')
    for (const base of ['--muted', '--card', '--background', '--popover']) {
      const surface = luminance(values.get(base) ?? '')
      const contrast = (Math.max(surface, foreground) + 0.05) / (Math.min(surface, foreground) + 0.05)
      expect(contrast, base).toBeGreaterThanOrEqual(4.5)
    }
    expect(values.get('--muted-surface')).toBe('var(--muted)')
  })
})
