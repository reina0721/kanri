'use client'

import type * as DocxModule from 'docx'
import type TurndownService from 'turndown'
import { splitMarkdownFrontmatter } from './frontmatter'

function stripExtension(name: string): string {
  const idx = name.lastIndexOf('.')
  return idx > 0 ? name.slice(0, idx) : name
}

function triggerBlobDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function exportPureMarkdown(filename: string, markdown: string): string {
  const outName = `${stripExtension(filename || 'document')}.md`
  const blob = new Blob([markdown], { type: 'text/markdown;charset=utf-8' })
  triggerBlobDownload(blob, outName)
  return outName
}

function escapeHtml(text: string): string {
  return text
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}

const STANDALONE_HTML_STYLES = `
  :root { color-scheme: light; }
  body {
    margin: 0;
    padding: 40px 24px 80px;
    font-family: -apple-system, BlinkMacSystemFont, "Inter", "PingFang SC", "Hiragino Sans", "Noto Sans SC", sans-serif;
    font-size: 15px;
    line-height: 1.75;
    color: #111827;
    background: #ffffff;
  }
  main { max-width: 780px; margin: 0 auto; }
  h1, h2, h3, h4 { line-height: 1.3; font-weight: 700; margin-top: 1.6em; }
  h2 { border-bottom: 1px solid #e5e7eb; padding-bottom: 0.25rem; }
  code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; background: #f3f4f6; padding: 2px 5px; border-radius: 4px; font-size: 0.88em; }
  pre { background: #f8fafc; border: 1px solid #e2e8f0; padding: 14px; border-radius: 8px; overflow-x: auto; }
  pre code { background: transparent; padding: 0; }
  blockquote { border-left: 3px solid #3370ff; margin: 1em 0; padding: 4px 0 4px 16px; color: #4b5563; }
  table { border-collapse: collapse; width: 100%; margin: 1.2em 0; }
  th, td { border: 1px solid #e5e7eb; padding: 8px 12px; text-align: left; }
  th { background: #f9fafb; font-weight: 600; }
  img { max-width: 100%; border-radius: 8px; }
`

export function exportStandaloneHtml(
  filename: string,
  title: string,
  contentElement: HTMLElement | null,
  fallbackMarkdown = '',
): string {
  const outName = `${stripExtension(filename || 'document')}.html`
  let bodyHtml = `<pre>${escapeHtml(fallbackMarkdown)}</pre>`
  if (contentElement) {
    const clone = contentElement.cloneNode(true) as HTMLElement
    clone
      .querySelectorAll('button, [data-export-ignore="true"], .print\\:hidden')
      .forEach((el) => el.remove())
    bodyHtml = clone.innerHTML
  }
  const html = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>${escapeHtml(title || outName)}</title>
  <style>${STANDALONE_HTML_STYLES}</style>
</head>
<body>
  <main>
    <h1>${escapeHtml(title || stripExtension(filename))}</h1>
    ${bodyHtml}
  </main>
</body>
</html>
`
  triggerBlobDownload(new Blob([html], { type: 'text/html;charset=utf-8' }), outName)
  return outName
}

export function printOrExportPdf(): void {
  if (typeof window !== 'undefined') {
    window.print()
  }
}

function parseInlineRuns(
  docx: typeof DocxModule,
  text: string,
): Array<DocxModule.TextRun | DocxModule.ExternalHyperlink> {
  const { ExternalHyperlink, TextRun } = docx
  const tokens: Array<DocxModule.TextRun | DocxModule.ExternalHyperlink> = []
  const pattern =
    /(\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|\*\*\*([^*]+)\*\*\*|\*\*([^*]+)\*\*|\*([^*]+)\*|~~([^~]+)~~|`([^`]+)`)/g
  let last = 0
  let match: RegExpExecArray | null
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > last) {
      tokens.push(new TextRun({ text: text.slice(last, match.index) }))
    }
    if (match[2] && match[3]) {
      tokens.push(
        new ExternalHyperlink({
          link: match[3],
          children: [new TextRun({ text: match[2], style: 'Hyperlink' })],
        }),
      )
    } else if (match[4]) {
      tokens.push(new TextRun({ text: match[4], bold: true, italics: true }))
    } else if (match[5]) {
      tokens.push(new TextRun({ text: match[5], bold: true }))
    } else if (match[6]) {
      tokens.push(new TextRun({ text: match[6], italics: true }))
    } else if (match[7]) {
      tokens.push(new TextRun({ text: match[7], strike: true }))
    } else if (match[8]) {
      tokens.push(new TextRun({ text: match[8], font: 'Consolas' }))
    }
    last = match.index + match[0].length
  }
  if (last < text.length) {
    tokens.push(new TextRun({ text: text.slice(last) }))
  }
  return tokens.length > 0 ? tokens : [new TextRun({ text })]
}

export async function exportMarkdownToDocxBlob(
  markdown: string,
  title = 'Document',
): Promise<Blob> {
  const docx = await import('docx')
  const {
    AlignmentType,
    BorderStyle,
    Document,
    HeadingLevel,
    Packer,
    Paragraph,
    ShadingType,
    Table,
    TableCell,
    TableRow,
    TextRun,
    WidthType,
  } = docx
  const headingMap: Record<number, (typeof HeadingLevel)[keyof typeof HeadingLevel]> = {
    1: HeadingLevel.HEADING_1,
    2: HeadingLevel.HEADING_2,
    3: HeadingLevel.HEADING_3,
    4: HeadingLevel.HEADING_4,
    5: HeadingLevel.HEADING_5,
    6: HeadingLevel.HEADING_6,
  }
  const { body } = splitMarkdownFrontmatter(markdown)
  const children: Array<DocxModule.Paragraph | DocxModule.Table> = []
  const lines = body.replace(/\r\n/g, '\n').split('\n')

  let i = 0
  while (i < lines.length) {
    const line = lines[i]!
    if (line.trim().startsWith('```')) {
      const codeLines: string[] = []
      i += 1
      while (i < lines.length && !lines[i]!.trim().startsWith('```')) {
        codeLines.push(lines[i]!)
        i += 1
      }
      i += 1
      children.push(
        new Paragraph({
          shading: { type: ShadingType.CLEAR, fill: 'F3F4F6' },
          spacing: { before: 80, after: 80 },
          children: codeLines.map(
            (cl, idx) =>
              new TextRun({ text: cl, font: 'Consolas', size: 18, break: idx > 0 ? 1 : 0 }),
          ),
        }),
      )
      continue
    }

    if (
      line.trim().startsWith('|') &&
      i + 1 < lines.length &&
      /^\|[\s:|-]+\|/.test(lines[i + 1]!.trim())
    ) {
      const tableLines: string[] = [line]
      i += 2
      while (i < lines.length && lines[i]!.trim().startsWith('|')) {
        tableLines.push(lines[i]!)
        i += 1
      }
      const rows = tableLines.map((tl, rIdx) => {
        const cells = tl
          .trim()
          .replace(/^\|/, '')
          .replace(/\|$/, '')
          .split('|')
          .map((c) => c.trim())
        return new TableRow({
          tableHeader: rIdx === 0,
          children: cells.map(
            (cell) =>
              new TableCell({
                shading: rIdx === 0 ? { type: ShadingType.CLEAR, fill: 'EEF2FF' } : undefined,
                children: [
                  new Paragraph({
                    children:
                      rIdx === 0
                        ? [new TextRun({ text: cell, bold: true })]
                        : parseInlineRuns(docx, cell),
                  }),
                ],
              }),
          ),
        })
      })
      children.push(
        new Table({
          width: { size: 100, type: WidthType.PERCENTAGE },
          rows,
        }),
      )
      continue
    }

    const hMatch = /^(#{1,6})\s+(.+)$/.exec(line)
    if (hMatch) {
      children.push(
        new Paragraph({
          heading: headingMap[hMatch[1]!.length] ?? HeadingLevel.HEADING_3,
          spacing: { before: 180, after: 80 },
          children: parseInlineRuns(docx, hMatch[2]!.trim()),
        }),
      )
      i += 1
      continue
    }

    const taskMatch = /^\s*[-*+]\s+\[([ xX])\]\s+(.+)$/.exec(line)
    if (taskMatch) {
      const checked = taskMatch[1]!.toLowerCase() === 'x'
      children.push(
        new Paragraph({
          bullet: { level: 0 },
          children: [
            new TextRun({ text: checked ? '☑ ' : '☐ ' }),
            ...parseInlineRuns(docx, taskMatch[2]!),
          ],
        }),
      )
      i += 1
      continue
    }

    const bulletMatch = /^\s*[-*+]\s+(.+)$/.exec(line)
    if (bulletMatch) {
      children.push(
        new Paragraph({
          bullet: { level: 0 },
          children: parseInlineRuns(docx, bulletMatch[1]!),
        }),
      )
      i += 1
      continue
    }

    const orderedMatch = /^\s*(\d+\.)\s+(.+)$/.exec(line)
    if (orderedMatch) {
      children.push(
        new Paragraph({
          children: [
            new TextRun({ text: `${orderedMatch[1]} ` }),
            ...parseInlineRuns(docx, orderedMatch[2]!),
          ],
        }),
      )
      i += 1
      continue
    }

    const quoteMatch = /^\s*>\s?(.*)$/.exec(line)
    if (quoteMatch) {
      children.push(
        new Paragraph({
          indent: { left: 420 },
          border: {
            left: { color: '3370FF', size: 12, space: 8, style: BorderStyle.SINGLE },
          },
          children: parseInlineRuns(docx, quoteMatch[1]!),
        }),
      )
      i += 1
      continue
    }

    if (line.trim() === '') {
      children.push(new Paragraph({ text: '' }))
      i += 1
      continue
    }

    children.push(
      new Paragraph({
        alignment: AlignmentType.LEFT,
        spacing: { after: 100 },
        children: parseInlineRuns(docx, line),
      }),
    )
    i += 1
  }

  const doc = new Document({
    title,
    sections: [{ children }],
  })
  return Packer.toBlob(doc)
}

export async function downloadMarkdownAsDocx(
  filename: string,
  markdown: string,
  title?: string,
): Promise<string> {
  const outName = `${stripExtension(filename || 'document')}.docx`
  const blob = await exportMarkdownToDocxBlob(markdown, title || stripExtension(filename))
  triggerBlobDownload(blob, outName)
  return outName
}

export async function convertDocxArrayBufferToMarkdown(
  buffer: ArrayBuffer,
  options?: {
    uploadImage?: (file: File) => Promise<string | null>
  },
): Promise<string> {
  const [mammothMod, turndownMod, gfmMod] = await Promise.all([
    import('mammoth'),
    import('turndown'),
    import('turndown-plugin-gfm'),
  ])
  const mammoth = mammothMod.default ?? mammothMod
  const TurndownCtor = (
    'default' in turndownMod && typeof turndownMod.default === 'function'
      ? turndownMod.default
      : turndownMod
  ) as unknown as typeof TurndownService
  const { gfm } = gfmMod

  let imgIdx = 0
  const result = await mammoth.convertToHtml(
    { arrayBuffer: buffer },
    {
      convertImage: mammoth.images.imgElement(async (image) => {
        const base64 = await image.read('base64')
        if (options?.uploadImage) {
          try {
            const bin = atob(base64)
            const bytes = new Uint8Array(bin.length)
            for (let i = 0; i < bin.length; i += 1) bytes[i] = bin.charCodeAt(i)
            const ext = (image.contentType?.split('/')[1] || 'png').replace(/[^a-z0-9]/gi, '')
            const file = new File([bytes], `docx-image-${++imgIdx}.${ext}`, {
              type: image.contentType || 'image/png',
            })
            const url = await options.uploadImage(file)
            if (url) return { src: url }
          } catch {
            // fallback
          }
        }
        return { src: `data:${image.contentType || 'image/png'};base64,${base64}` }
      }),
    },
  )

  const td = new TurndownCtor({
    headingStyle: 'atx',
    codeBlockStyle: 'fenced',
    bulletListMarker: '-',
  })
  td.use(gfm)
  return `${td.turndown(result.value).trim()}\n`
}
