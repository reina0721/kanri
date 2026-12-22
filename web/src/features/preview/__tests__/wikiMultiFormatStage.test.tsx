import { extractStructuredOutline } from '@/features/preview/extractStructuredOutline'
import { sanitizeHtmlToReact, sanitizeSvgMarkup } from '@/features/preview/sanitizeMarkup'
import { StructuredDataTree } from '@/features/preview/StructuredDataTree'
import { classifyFileTaxonomy } from '@/lib/fileTaxonomy'
import { contentWidthMaxClass, nextContentWidth, toContentWidth } from '@/lib/contentWidth'
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

describe('Wiki Multi-Format Stage & Viewers', () => {
  it('classifies diverse file types with appropriate badges and default viewport widths', () => {
    expect(classifyFileTaxonomy('guide.md').defaultWidth).toBe('reading')
    expect(classifyFileTaxonomy('handler.go').category).toBe('code')
    expect(classifyFileTaxonomy('handler.go').defaultWidth).toBe('wide')
    expect(classifyFileTaxonomy('metrics.csv').defaultWidth).toBe('full')
    expect(classifyFileTaxonomy('.kanriignore').category).toBe('ignore_rules')
    expect(classifyFileTaxonomy('deck.pptx').category).toBe('presentation')
    expect(classifyFileTaxonomy('photo.png').category).toBe('image')
    expect(classifyFileTaxonomy('archive.zip').defaultWidth).toBe('full')
  })

  it('cycles 3-tier adaptive content widths and maps legacy default alias', () => {
    expect(toContentWidth('default')).toBe('reading')
    expect(nextContentWidth('reading')).toBe('wide')
    expect(nextContentWidth('wide')).toBe('full')
    expect(nextContentWidth('full')).toBe('reading')
    expect(contentWidthMaxClass('reading')).toBe('max-w-[860px]')
    expect(contentWidthMaxClass('wide')).toBe('max-w-[1240px]')
    expect(contentWidthMaxClass('full')).toBe('max-w-none')
  })

  it('extracts structured outlines for Go, TypeScript, JSON, YAML, CSV, and Diff', () => {
    const goOutline = extractStructuredOutline(
      'server.go',
      'package main\ntype Config struct {}\nfunc Start() {}\nfunc (c *Config) Load() {}',
    )
    expect(goOutline.map((o) => o.label)).toEqual(['Config', 'Start', 'Load'])

    const jsonOutline = extractStructuredOutline(
      'config.json',
      '{\n  "server": {\n    "port": 8080\n  },\n  "storage": {}\n}',
    )
    expect(jsonOutline.map((o) => o.label)).toContain('server')
    expect(jsonOutline.map((o) => o.label)).toContain('storage')

    const csvOutline = extractStructuredOutline('sales.csv', 'Region,Revenue,Quarter\nAPAC,120,Q1')
    expect(csvOutline.map((o) => o.label)).toEqual(['Region', 'Revenue', 'Quarter'])

    const diffOutline = extractStructuredOutline(
      'fix.patch',
      'diff --git a/src/app.ts b/src/app.ts\n@@ -1,2 +1,2 @@\n-old\n+new',
    )
    expect(diffOutline[0]?.label).toBe('src/app.ts')
  })

  it('sanitizes executable vectors from SVG and HTML previews', () => {
    const dirty =
      '<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><rect onclick="evil()" width="10" height="10"/><a href="javascript:alert(2)"><text>x</text></a></svg>'
    const clean = sanitizeSvgMarkup(dirty)
    expect(clean).not.toContain('<script')
    expect(clean).not.toContain('onclick')
    expect(clean).not.toContain('javascript:')
    expect(clean).toContain('<rect')

    const { container } = render(
      <div>
        {sanitizeHtmlToReact(
          '<h1>Report</h1><script>alert(1)</script><a href="javascript:alert(2)">Bad</a><a href="https://example.com">Good</a>',
        )}
      </div>,
    )
    expect(container.querySelector('script')).toBeNull()
    expect(container.querySelector('h1')?.textContent).toBe('Report')
    const links = Array.from(container.querySelectorAll('a'))
    expect(links.some((a) => (a.getAttribute('href') ?? '').startsWith('javascript:'))).toBe(false)
    expect(links.find((a) => a.textContent === 'Good')?.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('renders interactive structured data tree for JSON payloads', () => {
    render(<StructuredDataTree data={{ app: 'kanri', version: 2, features: ['wiki', 'ignore'] }} />)
    expect(screen.getByTestId('structured-data-tree')).toBeInTheDocument()
    expect(screen.getByText('app')).toBeInTheDocument()
    expect(screen.getByText('"kanri"')).toBeInTheDocument()
  })
})
