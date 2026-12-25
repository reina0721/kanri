import {
  AlignmentType,
  BorderStyle,
  Document,
  ExternalHyperlink,
  HeadingLevel,
  Packer,
  Paragraph,
  ShadingType,
  Table,
  TableCell,
  TableRow,
  TextRun,
  WidthType,
} from 'docx'
import mammoth from 'mammoth'

function htmlToMarkdown(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')

  const walk = (node: Node): string => {
    if (node.nodeType === Node.TEXT_NODE) {
      return node.textContent ?? ''
    }
    if (node.nodeType !== Node.ELEMENT_NODE) return ''
    const el = node as HTMLElement
    const tag = el.tagName.toLowerCase()
    const inner = () => Array.from(el.childNodes).map(walk).join('')

    switch (tag) {
      case 'h1':
        return `# ${inner().trim()}\n\n`
      case 'h2':
        return `## ${inner().trim()}\n\n`
      case 'h3':
        return `### ${inner().trim()}\n\n`
      case 'h4':
        return `#### ${inner().trim()}\n\n`
      case 'h5':
        return `##### ${inner().trim()}\n\n`
      case 'h6':
        return `###### ${inner().trim()}\n\n`
      case 'p': {
        const text = inner().trim()
        return text ? `${text}\n\n` : ''
      }
      case 'br':
        return '\n'
      case 'strong':
      case 'b': {
        const t = inner()
        return t ? `**${t}**` : ''
      }
      case 'em':
      case 'i': {
        const t = inner()
        return t ? `*${t}*` : ''
      }
      case 's':
      case 'del': {
        const t = inner()
        return t ? `~~${t}~~` : ''
      }
      case 'code':
        return `\`${inner()}\``
      case 'pre':
        return `\`\`\`\n${el.textContent ?? ''}\n\`\`\`\n\n`
      case 'blockquote': {
        const lines = inner()
          .trim()
          .split('\n')
          .map((l) => `> ${l}`)
        return `${lines.join('\n')}\n\n`
      }
      case 'a': {
        const href = el.getAttribute('href') ?? ''
        const text = inner().trim() || href
        return href ? `[${text}](${href})` : text
      }
      case 'img': {
        const src = el.getAttribute('src') ?? ''
        const alt = el.getAttribute('alt') ?? 'image'
        return src ? `![${alt}](${src})` : ''
      }
      case 'ul': {
        const items = Array.from(el.children)
          .filter((c) => c.tagName.toLowerCase() === 'li')
          .map((li) => `- ${walk(li).trim()}`)
        return items.length ? `${items.join('\n')}\n\n` : ''
      }
      case 'ol': {
        const items = Array.from(el.children)
          .filter((c) => c.tagName.toLowerCase() === 'li')
          .map((li, i) => `${i + 1}. ${walk(li).trim()}`)
        return items.length ? `${items.join('\n')}\n\n` : ''
      }
      case 'li':
        return inner()
      case 'table': {
        const trs = Array.from(el.querySelectorAll('tr'))
        if (trs.length === 0) return ''
        const matrix = trs.map((tr) =>
          Array.from(tr.children).map((cell) =>
            walk(cell).replace(/\s+/g, ' ').trim().replaceAll('|', '\\|'),
          ),
        )
        const cols = Math.max(1, ...matrix.map((r) => r.length))
        const rowStr = (r: string[]) =>
          `| ${Array.from({ length: cols }, (_, i) => r[i] ?? '').join(' | ')} |`
        const out = [
          rowStr(matrix[0]!),
          `| ${Array.from({ length: cols }, () => '---').join(' | ')} |`,
          ...matrix.slice(1).map(rowStr),
        ]
        return `${out.join('\n')}\n\n`
      }
      default:
        return inner()
    }
  }

  return Array.from(doc.body.childNodes)
    .map(walk)
    .join('')
    .replace(/\n{3,}/g, '\n\n')
    .trim() + '\n'
}

/**
 * High-fidelity .docx -> Markdown converter backed by Mammoth (BSD-2-Clause).
 * Preserves headings, lists, GFM tables, links, formatting, and uploads embedded images via CAS callback.
 */
export async function convertDocxArrayBufferToMarkdown(
  buffer: ArrayBuffer,
  options?: {
    uploadImage?: (file: File) => Promise<string | null>
  },
): Promise<string> {
  let imgIdx = 0
  const result = await mammoth.convertToHtml(
    { arrayBuffer: buffer },
    {
      convertImage: mammoth.images.imgElement(async (image) => {
        if (options?.uploadImage) {
          try {
            const base64 = await image.read('base64')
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
            // fallback to inline data URI if upload fails
          }
        }
        const b64 = await image.read('base64')
        return { src: `data:${image.contentType || 'image/png'};base64,${b64}` }
      }),
    },
  )
  return htmlToMarkdown(result.value)
}

function parseInlineRuns(text: string): Array<TextRun | ExternalHyperlink> {
  const tokens: Array<TextRun | ExternalHyperlink> = []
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

const HEADING_MAP: Record<number, (typeof HeadingLevel)[keyof typeof HeadingLevel]> = {
  1: HeadingLevel.HEADING_1,
  2: HeadingLevel.HEADING_2,
  3: HeadingLevel.HEADING_3,
  4: HeadingLevel.HEADING_4,
  5: HeadingLevel.HEADING_5,
  6: HeadingLevel.HEADING_6,
}

/**
 * High-fidelity Markdown -> .docx (OOXML) generator backed by `docx` (MIT).
 * Preserves headings, inline styles, hyperlinks, lists, blockquotes, code blocks, and GFM tables.
 */
export async function exportMarkdownToDocxBlob(markdown: string, title = 'Document'): Promise<Blob> {
  const children: Array<Paragraph | Table> = []
  const lines = markdown.replace(/\r\n/g, '\n').split('\n')

  let i = 0
  while (i < lines.length) {
    const line = lines[i]!

    // Fenced code block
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
              new TextRun({
                text: cl,
                font: 'Consolas',
                size: 18,
                break: idx > 0 ? 1 : 0,
              }),
          ),
        }),
      )
      continue
    }

    // GFM Table
    if (
      line.trim().startsWith('|') &&
      i + 1 < lines.length &&
      /^\|[\s:|-]+\|/.test(lines[i + 1]!.trim())
    ) {
      const tableLines: string[] = [line]
      i += 2 // skip separator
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
                    children: rIdx === 0 ? [new TextRun({ text: cell, bold: true })] : parseInlineRuns(cell),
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
      const lvl = hMatch[1]!.length
      children.push(
        new Paragraph({
          heading: HEADING_MAP[lvl] ?? HeadingLevel.HEADING_3,
          spacing: { before: 180, after: 80 },
          children: parseInlineRuns(hMatch[2]!.trim()),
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
          children: [new TextRun({ text: checked ? '☑ ' : '☐ ' }), ...parseInlineRuns(taskMatch[2]!)],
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
          children: parseInlineRuns(bulletMatch[1]!),
        }),
      )
      i += 1
      continue
    }

    const orderedMatch = /^\s*\d+\.\s+(.+)$/.exec(line)
    if (orderedMatch) {
      children.push(
        new Paragraph({
          children: [new TextRun({ text: line.trim().split(/\s+/)[0] + ' ' }), ...parseInlineRuns(orderedMatch[1]!)],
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
            left: { color: '6366F1', size: 12, space: 8, style: BorderStyle.SINGLE },
          },
          children: parseInlineRuns(quoteMatch[1]!),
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
        children: parseInlineRuns(line),
      }),
    )
    i += 1
  }

  const doc = new Document({
    title,
    creator: 'Kanri Workspace',
    sections: [{ children }],
  })
  return Packer.toBlob(doc)
}
