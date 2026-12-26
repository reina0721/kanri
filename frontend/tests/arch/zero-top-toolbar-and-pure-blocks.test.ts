import fs from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'

const FRONTEND_ROOT = path.resolve(import.meta.dirname, '../..')

function listFiles(dir: string): string[] {
  if (!fs.existsSync(dir)) return []
  const out: string[] = []
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...listFiles(full))
    else if (/\.(ts|tsx)$/.test(entry.name)) out.push(full)
  }
  return out
}

describe('Zero top format toolbar & pure React NodeView blocks', () => {
  it('forbids top format toolbar components and raw :::directive insertions in cloud-docs', () => {
    const cloudDocsDir = path.join(FRONTEND_ROOT, 'packages', 'domains', 'cloud-docs', 'src')
    const files = listFiles(cloudDocsDir)
    const violations: string[] = []
    for (const f of files) {
      const src = fs.readFileSync(f, 'utf8')
      if (/PinnableFormatBar|MarkdownToolbar|WysiwygFormatToolbar/.test(src)) {
        violations.push(`${path.relative(FRONTEND_ROOT, f)}: forbidden top format toolbar`)
      }
      if (/['"`]:::(columns|poll|synced|bitable-embed|whiteboard)/.test(src)) {
        violations.push(`${path.relative(FRONTEND_ROOT, f)}: forbidden raw directive text insertion`)
      }
    }
    expect(violations).toEqual([])
  })
})
