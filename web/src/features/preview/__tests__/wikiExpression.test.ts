import { describe, expect, it } from 'vitest'
import {
  computeReadingStats,
  formatWikiDisplayTitle,
  parseWikiFrontmatter,
} from '@/lib/wikiFrontmatter'
import { normalizeMarkdownBlocks } from '../normalizeMarkdownBlocks'

describe('Wiki Content Expression & Frontmatter (Phase 2)', () => {
  it('parses YAML frontmatter metadata safely and rejects unsafe cover schemes', () => {
    const md = [
      '---',
      'title: "Architecture Handbook"',
      'subtitle: Core system design principles',
      'icon: 📘',
      'cover: https://cdn.example.com/banner.jpg',
      'width: wide',
      '---',
      '',
      '# Intro',
      'Hello world 你好世界',
    ].join('\n')

    const { frontmatter, body } = parseWikiFrontmatter(md)
    expect(frontmatter.title).toBe('Architecture Handbook')
    expect(frontmatter.subtitle).toBe('Core system design principles')
    expect(frontmatter.icon).toBe('📘')
    expect(frontmatter.cover).toBe('https://cdn.example.com/banner.jpg')
    expect(frontmatter.width).toBe('wide')
    expect(body.trim().startsWith('# Intro')).toBe(true)

    const unsafe = parseWikiFrontmatter('---\ncover: javascript:alert(1)\n---\nBody')
    expect(unsafe.frontmatter.cover).toBeUndefined()
  })

  it('strips .md extension for display titles and computes CJK+Latin reading stats', () => {
    expect(formatWikiDisplayTitle('onboarding-guide.md')).toBe('onboarding-guide')
    expect(formatWikiDisplayTitle('onboarding-guide.md', 'Custom Title')).toBe('Custom Title')

    const stats = computeReadingStats('---\ntitle: Test\n---\n这是一个测试文档 with some English words.')
    expect(stats.words).toBeGreaterThan(8)
    expect(stats.minutes).toBe(1)
  })

  it('preserves distinct tip/caution kinds and custom titles in container callouts', () => {
    const input = ':::tip Pro Tip\nUse TipTap WYSIWYG\n:::\n\n:::caution Watch Out\nDanger ahead\n:::'
    const out = normalizeMarkdownBlocks(input)
    expect(out).toContain('> [!TIP] Pro Tip')
    expect(out).toContain('> [!CAUTION] Watch Out')
  })
})
