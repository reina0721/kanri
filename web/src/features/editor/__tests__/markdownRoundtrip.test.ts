import {
  applyFrontmatterPatch,
  parseEditableFrontmatter,
  splitMarkdownFrontmatter,
} from '@/features/editor/markdown/frontmatterModel'
import { createKanriMarkdownExtensions } from '@/features/editor/markdown/markdownExtensionsFactory'
import { MarkdownManager } from '@tiptap/markdown'
import { describe, expect, it } from 'vitest'

function roundtripMarkdown(input: string): string {
  const manager = new MarkdownManager({
    extensions: createKanriMarkdownExtensions({ includeUiPlugins: false }),
    markedOptions: { gfm: true, breaks: false },
  })
  const parsed = manager.parse(input)
  return manager.serialize(parsed)
}

describe('Markdown visual editor lossless round-trip & frontmatter CST', () => {
  it('preserves YAML frontmatter comments, key ordering, and nested objects on single-field update', () => {
    const doc = [
      '---',
      '# Header comment kept intact',
      'title: Original Title',
      'width: reading',
      'seo:',
      '  canonical: https://kanri.example/docs',
      'tags:',
      '  - engineering',
      '  - wiki',
      '---',
      '',
      '# Body Heading',
    ].join('\n')

    const split = splitMarkdownFrontmatter(doc)
    expect(split.hasFrontmatter).toBe(true)
    const parsed = parseEditableFrontmatter(doc)
    expect(parsed.title).toBe('Original Title')
    expect(parsed.width).toBe('reading')
    expect(parsed.protectedKeys).toContain('seo')

    const updatedHead = applyFrontmatterPatch(split.rawHead, split.eol, {
      title: 'Updated Title',
      width: 'wide',
    })
    expect(updatedHead).toContain('# Header comment kept intact')
    expect(updatedHead).toContain('title: Updated Title')
    expect(updatedHead).toContain('width: wide')
    expect(updatedHead).toContain('canonical: https://kanri.example/docs')
  })

  it('round-trips wikilinks without escaping brackets', () => {
    const md = 'See [[Architecture Overview]] and [[Release Guide#Checklist|Release Steps]].'
    const out = roundtripMarkdown(md)
    expect(out).toContain('[[Architecture Overview]]')
    expect(out).toContain('[[Release Guide#Checklist|Release Steps]]')
    expect(out).not.toContain('\\[\\[')
  })

  it('round-trips GitHub [!KIND] callouts and Kanri :::kind containers while preserving plain blockquotes', () => {
    const md = [
      '> [!WARNING] Careful',
      '> Backup before migrating.',
      '',
      ':::tip Fast Tip',
      'Use Ctrl+K to link pages.',
      ':::',
      '',
      '> Plain blockquote remains a blockquote.',
    ].join('\n')

    const out = roundtripMarkdown(md)
    expect(out).toContain('> [!WARNING] Careful')
    expect(out).toContain('Backup before migrating.')
    expect(out).toContain(':::tip Fast Tip')
    expect(out).toContain('> Plain blockquote remains a blockquote.')
  })

  it('round-trips Mermaid diagrams, block/inline KaTeX math, and preserves plain currency', () => {
    const md = [
      'Budget is $100 today, and formula is $E = mc^2$.',
      '',
      '$$',
      '\\sum_{i=1}^{n} i = \\frac{n(n+1)}{2}',
      '$$',
      '',
      '```mermaid',
      'flowchart TD',
      '  A[Start] --> B[End]',
      '```',
    ].join('\n')

    const out = roundtripMarkdown(md)
    expect(out).toContain('$100')
    expect(out).toContain('$E = mc^2$')
    expect(out).toContain('$$')
    expect(out).toContain('\\frac{n(n+1)}{2}')
    expect(out).toContain('```mermaid')
    expect(out).toContain('A[Start] --> B[End]')
  })

  it('round-trips sized kanri-node:// images with {width=N%}', () => {
    const md = '![Diagram](kanri-node://sp-1/nd-9){width=50%}'
    const out = roundtripMarkdown(md)
    expect(out).toContain('![Diagram](kanri-node://sp-1/nd-9){width=50%}')
  })

  it('preserves raw HTML blocks, HTML comments, footnotes, and inline HTML verbatim', () => {
    const md = [
      'Paragraph with footnote[^1] and <kbd>Ctrl</kbd> shortcut.',
      '',
      '<!-- internal reviewer note -->',
      '',
      '<details>',
      '<summary>Advanced</summary>',
      'Hidden detail body',
      '</details>',
      '',
      '[^1]: Footnote explanation text.',
    ].join('\n')

    const out = roundtripMarkdown(md)
    expect(out).toContain('[^1]')
    expect(out).toContain('<kbd>Ctrl</kbd>')
    expect(out).toContain('<!-- internal reviewer note -->')
    expect(out).toContain('<details>')
    expect(out).toContain('<summary>Advanced</summary>')
    expect(out).toContain('[^1]: Footnote explanation text.')
  })
})
