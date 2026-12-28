import type {
  RichDocumentBlock,
  RichDocumentBlockType,
  RichDocumentCalloutKind,
  RichDocumentEmbedKind,
  RichDocumentGalleryImage,
  RichDocumentTableAlignment,
  RichDocumentTocItem,
} from './types.ts'

const VALID_CALLOUT_KINDS = new Set<RichDocumentCalloutKind>([
  'note',
  'tip',
  'important',
  'warning',
  'caution',
])

const VALID_EMBED_KINDS = new Set<RichDocumentEmbedKind>([
  'video',
  'moment',
  'article',
  'anthology',
  'collection',
  'poll',
  'debate',
  'form',
  'question',
  'answer',
  'visual_work',
  'entry',
  'circle',
])

let blockIdCounter = 0

export function allocateRichBlockId(seedHint?: string): string {
  if (seedHint && /^blk-[a-z0-9_-]{3,48}$/i.test(seedHint)) {
    return seedHint
  }
  blockIdCounter = (blockIdCounter + 1) % 1_000_000
  const stamp = Date.now().toString(36).slice(-5)
  return `blk-${stamp}-${blockIdCounter.toString(36)}`
}

interface MathVault {
  readonly protectedSource: string
  restore: (input: string) => string
}

/**
 * Protects `$inline$` and `$$display$$` LaTeX segments prior to Extended GFM line tokenization
 * so underscores, asterisks, pipes, and backslashes inside formulas are never mangled.
 */
export function protectLatexSegments(rawMarkdown: string): MathVault {
  const displaySlots: string[] = []
  const inlineSlots: string[] = []

  // Skip fenced code blocks while protecting math
  const fencedRegex = /(^|\n)(```|~~~)[^\n]*\n[\s\S]*?\n\2(?=\n|$)/g
  const codeSpans: Array<{ readonly start: number; readonly end: number }> = []
  for (const m of rawMarkdown.matchAll(fencedRegex)) {
    const start = m.index ?? 0
    codeSpans.push({ start, end: start + m[0].length })
  }
  const inFencedCode = (idx: number) => codeSpans.some(span => idx >= span.start && idx < span.end)

  const withDisplayProtected = rawMarkdown.replace(/\$\$([\s\S]+?)\$\$/g, (full, body: string, offset: number) => {
    if (inFencedCode(offset)) return full
    const slot = displaySlots.length
    displaySlots.push(body.trim())
    return `\n@@DKF_MATH_BLOCK_${slot}@@\n`
  })

  const withInlineProtected = withDisplayProtected.replace(
    /(^|[^\\$])\$([^\s$](?:[^$\n]*?[^\s$\\])?)\$(?!\$)/g,
    (full, prefix: string, expr: string) => {
      const slot = inlineSlots.length
      inlineSlots.push(expr)
      return `${prefix}@@DKF_MATH_INLINE_${slot}@@`
    },
  )

  const restore = (text: string): string =>
    text
      .replace(/@@DKF_MATH_INLINE_(\d+)@@/g, (_m, idxStr: string) => {
        const expr = inlineSlots[Number(idxStr)]
        return expr !== undefined ? `$${expr}$` : _m
      })
      .replace(/@@DKF_MATH_BLOCK_(\d+)@@/g, (_m, idxStr: string) => {
        const expr = displaySlots[Number(idxStr)]
        return expr !== undefined ? expr : _m
      })

  return {
    protectedSource: withInlineProtected,
    restore,
  }
}

function fingerprintBlock(block: RichDocumentBlock): string {
  return `${block.type}:${(block.text ?? block.title ?? block.embedId ?? block.attachmentId ?? block.imageKey ?? (block.items ?? []).join('|')).slice(0, 96)}`
}

function assignStableBlockIds(
  nextBlocks: readonly Omit<RichDocumentBlock, 'id'>[],
  previousBlocks?: readonly RichDocumentBlock[],
): RichDocumentBlock[] {
  const prevByFp = new Map<string, string[]>()
  if (previousBlocks) {
    for (const prev of previousBlocks) {
      if (!prev.id) continue
      const fp = fingerprintBlock(prev)
      const list = prevByFp.get(fp) ?? []
      list.push(prev.id)
      prevByFp.set(fp, list)
    }
  }
  const usedIds = new Set<string>()
  return nextBlocks.map((blk, idx) => {
    const fp = fingerprintBlock(blk as RichDocumentBlock)
    const matchingQueue = prevByFp.get(fp)
    let chosenId = matchingQueue?.shift()
    if (!chosenId || usedIds.has(chosenId)) {
      const positional = previousBlocks?.[idx]
      if (positional?.id && positional.type === blk.type && !usedIds.has(positional.id)) {
        chosenId = positional.id
      }
    }
    if (!chosenId || usedIds.has(chosenId)) {
      chosenId = allocateRichBlockId()
    }
    usedIds.add(chosenId)
    return { ...blk, id: chosenId }
  })
}

function parseCodeFenceMeta(metaRaw: string): {
  readonly language?: string
  readonly filename?: string
  readonly highlightLines?: string
} {
  const trimmed = metaRaw.trim()
  if (!trimmed) return {}
  const titleMatch = /(?:title|filename|file)\s*=\s*"([^"]+)"/.exec(trimmed)
  const rangeMatch = /\{([0-9,\s-]+)\}/.exec(trimmed)
  const firstToken = trimmed.split(/\s+/)[0]?.replace(/\{.*$/, '')
  const language =
    firstToken && !firstToken.includes('=') ? firstToken.slice(0, 40) : undefined
  return {
    language,
    filename: titleMatch?.[1]?.trim(),
    highlightLines: rangeMatch?.[1]?.trim(),
  }
}

function parseTableCells(rowLine: string, restore: (s: string) => string): string[] {
  const stripped = rowLine.trim().replace(/^\|/, '').replace(/\|$/, '')
  return stripped.split('|').map(cell => restore(cell.trim()))
}

function isTableAlignmentRow(line: string): boolean {
  const trimmed = line.trim()
  if (!trimmed.includes('|') && !trimmed.includes('-')) return false
  const cells = trimmed.replace(/^\|/, '').replace(/\|$/, '').split('|')
  return cells.length >= 1 && cells.every(c => /^\s*:?-{2,}:?\s*$/.test(c))
}

function parseAlignments(line: string): RichDocumentTableAlignment[] {
  return line
    .trim()
    .replace(/^\|/, '')
    .replace(/\|$/, '')
    .split('|')
    .map(cell => {
      const c = cell.trim()
      if (c.startsWith(':') && c.endsWith(':')) return 'center'
      if (c.endsWith(':')) return 'right'
      if (c.startsWith(':')) return 'left'
      return ''
    })
}

/**
 * Parses Extended GFM Markdown (with pre-parse LaTeX protection, callouts, details/spoilers,
 * Mermaid diagrams, code metadata, tables, task lists, polymorphic embeds, attachments,
 * galleries, footnotes, and paywall dividers) into persistent-ID `RichDocumentBlock[]`.
 */
export function parseMarkdownToBlocks(
  rawMarkdown: string,
  previousBlocks?: readonly RichDocumentBlock[],
): RichDocumentBlock[] {
  const normalized = rawMarkdown.replace(/\r\n/g, '\n')
  if (!normalized.trim()) return []

  const vault = protectLatexSegments(normalized)
  const lines = vault.protectedSource.split('\n')
  const rawBlocks: Array<Omit<RichDocumentBlock, 'id'>> = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i] ?? ''
    const trimmed = line.trim()

    if (!trimmed) {
      i += 1
      continue
    }

    // 1. Protected Display Math Slot
    const mathSlotMatch = /^@@DKF_MATH_BLOCK_(\d+)@@$/.exec(trimmed)
    if (mathSlotMatch) {
      rawBlocks.push({
        type: 'math_block',
        text: vault.restore(trimmed),
      })
      i += 1
      continue
    }

    // 2. Paywall Trial-Preview Divider
    if (/^(?:<!--\s*(?:dokidoki:)?paywall\s*-->|---\s*paywall\s*---|::paywall(?:\{\})?)$/i.test(trimmed)) {
      if (!rawBlocks.some(b => b.type === 'paywall_divider')) {
        rawBlocks.push({ type: 'paywall_divider' })
      }
      i += 1
      continue
    }

    // 3. Horizontal Divider
    if (/^(?:-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      rawBlocks.push({ type: 'divider' })
      i += 1
      continue
    }

    // 4. Fenced Code / Mermaid / Math Block
    const fenceMatch = /^(```|~~~)(.*)$/.exec(trimmed)
    if (fenceMatch) {
      const fenceMarker = fenceMatch[1] ?? '```'
      const meta = parseCodeFenceMeta(fenceMatch[2] ?? '')
      const bodyLines: string[] = []
      i += 1
      while (i < lines.length && !(lines[i] ?? '').trim().startsWith(fenceMarker)) {
        bodyLines.push(lines[i] ?? '')
        i += 1
      }
      if (i < lines.length) i += 1
      const codeBody = vault.restore(bodyLines.join('\n'))
      const langLower = (meta.language ?? '').toLowerCase()
      if (langLower === 'mermaid') {
        rawBlocks.push({
          type: 'mermaid',
          text: codeBody,
        })
      } else if (langLower === 'math' || langLower === 'latex') {
        rawBlocks.push({
          type: 'math_block',
          text: codeBody,
        })
      } else {
        rawBlocks.push({
          type: 'code',
          language: meta.language,
          filename: meta.filename,
          highlightLines: meta.highlightLines,
          text: codeBody,
        })
      }
      continue
    }

    // 5. Heading (# .. ######)
    const headingMatch = /^(#{1,6})\s+(.+)$/.exec(trimmed)
    if (headingMatch) {
      rawBlocks.push({
        type: 'heading',
        level: headingMatch[1]?.length ?? 2,
        text: vault.restore((headingMatch[2] ?? '').trim()),
      })
      i += 1
      continue
    }

    // 6. Collapsible Details (`:::details [spoiler] Title` ... `:::`)
    const detailsOpen = /^:::details(?:\s+\[(spoiler)\])?(?:\s+(.*))?$/i.exec(trimmed)
    if (detailsOpen) {
      const spoiler = Boolean(detailsOpen[1])
      const title = vault.restore((detailsOpen[2] ?? '').trim()) || '展开详情'
      const innerLines: string[] = []
      i += 1
      while (i < lines.length && (lines[i] ?? '').trim() !== ':::') {
        innerLines.push(lines[i] ?? '')
        i += 1
      }
      if (i < lines.length) i += 1
      const innerText = vault.restore(innerLines.join('\n').trim())
      const children = innerText ? parseMarkdownToBlocks(innerText) : []
      rawBlocks.push({
        type: 'details',
        title,
        spoiler,
        text: innerText,
        children,
      })
      continue
    }

    // 7. Polymorphic Embed Directive `::embed[video]{id="DK1..." start=90}`
    const embedMatch = /^::embed\[([a-z_]+)\]\{([^}]*)\}$/i.exec(trimmed)
    if (embedMatch) {
      const rawKind = (embedMatch[1] ?? '').toLowerCase() as RichDocumentEmbedKind
      const attrs = embedMatch[2] ?? ''
      const idMatch = /id\s*=\s*"([^"]+)"/.exec(attrs)
      const startMatch = /start\s*=\s*"?(\d+)"?/.exec(attrs)
      if (VALID_EMBED_KINDS.has(rawKind) && idMatch?.[1]) {
        rawBlocks.push({
          type: 'embed',
          embedKind: rawKind,
          embedId: idMatch[1],
          startSeconds: startMatch?.[1] ? Number(startMatch[1]) : undefined,
        })
        i += 1
        continue
      }
    }

    // 8. Controlled Attachment Directive `::attachment{id="att-1"}`
    const attMatch = /^::attachment\{id\s*=\s*"([^"]+)"\}$/i.exec(trimmed)
    if (attMatch?.[1]) {
      rawBlocks.push({
        type: 'attachment',
        attachmentId: attMatch[1],
      })
      i += 1
      continue
    }

    // 9. Footnote Definition `[^fn1]: Explanation`
    const footnoteMatch = /^\[\^([a-zA-Z0-9_-]+)\]:\s*(.+)$/.exec(trimmed)
    if (footnoteMatch?.[1]) {
      rawBlocks.push({
        type: 'footnote_def',
        footnoteId: footnoteMatch[1],
        text: vault.restore((footnoteMatch[2] ?? '').trim()),
      })
      i += 1
      continue
    }

    // 10. Callout (`> [!NOTE] Optional title`) or Blockquote (`> ...`)
    if (trimmed.startsWith('>')) {
      const quoteLines: string[] = []
      while (i < lines.length && (lines[i] ?? '').trim().startsWith('>')) {
        quoteLines.push((lines[i] ?? '').trim().replace(/^>\s?/, ''))
        i += 1
      }
      const firstLine = quoteLines[0] ?? ''
      const calloutHeader = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:\s+(.*))?$/i.exec(firstLine)
      if (calloutHeader) {
        const rawKind = (calloutHeader[1] ?? 'note').toLowerCase() as RichDocumentCalloutKind
        const calloutKind = VALID_CALLOUT_KINDS.has(rawKind) ? rawKind : 'note'
        const title = vault.restore((calloutHeader[2] ?? '').trim()) || undefined
        const body = vault.restore(quoteLines.slice(1).join('\n').trim())
        rawBlocks.push({
          type: 'callout',
          calloutKind,
          title,
          text: body,
        })
      } else {
        const lastLine = quoteLines.at(-1) ?? ''
        const attrMatch = /^—\s+(.+)$/.exec(lastLine)
        const bodyLines = attrMatch && quoteLines.length > 1 ? quoteLines.slice(0, -1) : quoteLines
        rawBlocks.push({
          type: 'quote',
          text: vault.restore(bodyLines.join('\n').trim()),
          attribution: attrMatch?.[1] ? vault.restore(attrMatch[1].trim()) : undefined,
        })
      }
      continue
    }

    // 11. GFM Table
    if (trimmed.includes('|') && i + 1 < lines.length && isTableAlignmentRow(lines[i + 1] ?? '')) {
      const headers = parseTableCells(trimmed, vault.restore)
      const alignments = parseAlignments(lines[i + 1] ?? '')
      const rows: string[][] = []
      i += 2
      while (i < lines.length && (lines[i] ?? '').trim().includes('|')) {
        rows.push(parseTableCells(lines[i] ?? '', vault.restore))
        i += 1
      }
      rawBlocks.push({
        type: 'table',
        headers,
        alignments,
        rows,
      })
      continue
    }

    // 12. Image / Multi-Image Consecutive Gallery (`![alt](imageKey "caption")`)
    const imageLineRegex = /^!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)$/
    const firstImg = imageLineRegex.exec(trimmed)
    if (firstImg) {
      const collected: RichDocumentGalleryImage[] = []
      while (i < lines.length && collected.length < 12) {
        const m = imageLineRegex.exec((lines[i] ?? '').trim())
        if (!m) break
        collected.push({
          imageKey: m[2] ?? '',
          alt: vault.restore(m[1] ?? '') || undefined,
          caption: m[3] ? vault.restore(m[3]) : undefined,
        })
        i += 1
      }
      if (collected.length === 1) {
        const only = collected[0]!
        rawBlocks.push({
          type: 'image',
          imageKey: only.imageKey,
          caption: only.caption ?? only.alt,
          images: collected,
        })
      } else {
        rawBlocks.push({
          type: 'image',
          imageKey: collected[0]?.imageKey,
          caption: collected[0]?.caption,
          images: collected,
        })
      }
      continue
    }

    // 13. Lists (`task`, `ordered`, `bullet`)
    const taskMatch = /^[-*+]\s+\[([ xX])\]\s+(.+)$/.exec(trimmed)
    const bulletMatch = !taskMatch ? /^[-*+]\s+(.+)$/.exec(trimmed) : null
    const orderedMatch = /^\d+\.\s+(.+)$/.exec(trimmed)
    if (taskMatch || bulletMatch || orderedMatch) {
      const listKind = taskMatch ? 'task' : orderedMatch ? 'ordered' : 'bullet'
      const items: string[] = []
      const checked: boolean[] = []
      while (i < lines.length) {
        const cur = (lines[i] ?? '').trim()
        if (listKind === 'task') {
          const tm = /^[-*+]\s+\[([ xX])\]\s+(.+)$/.exec(cur)
          if (!tm) break
          checked.push((tm[1] ?? '').toLowerCase() === 'x')
          items.push(vault.restore(tm[2] ?? ''))
        } else if (listKind === 'ordered') {
          const om = /^\d+\.\s+(.+)$/.exec(cur)
          if (!om) break
          items.push(vault.restore(om[1] ?? ''))
        } else {
          if (/^[-*+]\s+\[[ xX]\]\s+/.test(cur)) break
          const bm = /^[-*+]\s+(.+)$/.exec(cur)
          if (!bm) break
          items.push(vault.restore(bm[1] ?? ''))
        }
        i += 1
      }
      rawBlocks.push({
        type: 'list',
        listKind,
        items,
        checked: listKind === 'task' ? checked : undefined,
      })
      continue
    }

    // 14. Standard Paragraph (collect consecutive plain lines)
    const paraLines: string[] = []
    while (i < lines.length) {
      const cur = (lines[i] ?? '').trim()
      if (
        !cur ||
        cur.startsWith('#') ||
        cur.startsWith('```') ||
        cur.startsWith('~~~') ||
        cur.startsWith('>') ||
        cur.startsWith(':::') ||
        cur.startsWith('::embed[') ||
        cur.startsWith('::attachment{') ||
        cur.startsWith('@@DKF_MATH_BLOCK_') ||
        /^(?:-{3,}|\*{3,}|_{3,}|<!--\s*(?:dokidoki:)?paywall\s*-->|---\s*paywall\s*---|::paywall)$/i.test(cur) ||
        /^!\[[^\]]*\]\([^)]+\)$/.test(cur) ||
        /^(?:[-*+]\s+|\d+\.\s+)/.test(cur) ||
        /^\[\^[a-zA-Z0-9_-]+\]:/.test(cur)
      ) {
        break
      }
      paraLines.push(lines[i] ?? '')
      i += 1
    }
    if (paraLines.length > 0) {
      rawBlocks.push({
        type: 'paragraph',
        text: vault.restore(paraLines.join('\n').trim()),
      })
    } else {
      i += 1
    }
  }

  return assignStableBlockIds(rawBlocks, previousBlocks)
}

/**
 * Serializes `RichDocumentBlock[]` back into canonical Extended GFM Markdown
 * without losing LaTeX formulas, code filename/line-highlight metadata, callouts,
 * collapsible details/spoilers, Mermaid diagrams, tables, embeds, or paywall dividers.
 */
export function serializeBlocksToMarkdown(blocks: readonly RichDocumentBlock[]): string {
  const chunks: string[] = []

  for (const block of blocks) {
    switch (block.type) {
      case 'heading': {
        const lvl = Math.max(1, Math.min(6, block.level ?? 2))
        chunks.push(`${'#'.repeat(lvl)} ${(block.text ?? '').trim()}`)
        break
      }
      case 'paragraph': {
        if ((block.text ?? '').trim()) {
          chunks.push((block.text ?? '').trim())
        }
        break
      }
      case 'code': {
        const metaParts: string[] = []
        if (block.language?.trim()) metaParts.push(block.language.trim())
        if (block.filename?.trim()) metaParts.push(`title="${block.filename.trim()}"`)
        if (block.highlightLines?.trim()) metaParts.push(`{${block.highlightLines.trim()}}`)
        chunks.push(`\`\`\`${metaParts.join(' ')}\n${block.text ?? ''}\n\`\`\``)
        break
      }
      case 'math_block': {
        chunks.push(`$$\n${(block.text ?? '').trim()}\n$$`)
        break
      }
      case 'mermaid': {
        chunks.push(`\`\`\`mermaid\n${(block.text ?? '').trim()}\n\`\`\``)
        break
      }
      case 'callout': {
        const tag = (block.calloutKind ?? 'note').toUpperCase()
        const header = `> [!${tag}]${block.title?.trim() ? ` ${block.title.trim()}` : ''}`
        const bodyLines = (block.text ?? '')
          .split('\n')
          .map(l => `> ${l}`)
          .join('\n')
        chunks.push(bodyLines.trim() ? `${header}\n${bodyLines}` : header)
        break
      }
      case 'details': {
        const openTag = `:::details${block.spoiler ? ' [spoiler]' : ''} ${(block.title ?? '展开详情').trim()}`
        const inner =
          block.children && block.children.length > 0
            ? serializeBlocksToMarkdown(block.children)
            : (block.text ?? '').trim()
        chunks.push(`${openTag}\n${inner}\n:::`)
        break
      }
      case 'quote': {
        const lines = (block.text ?? '')
          .split('\n')
          .map(l => `> ${l}`)
        if (block.attribution?.trim()) {
          lines.push(`> — ${block.attribution.trim()}`)
        }
        chunks.push(lines.join('\n'))
        break
      }
      case 'list': {
        const kind = block.listKind ?? 'bullet'
        const items = block.items ?? []
        const lines = items.map((item, idx) => {
          if (kind === 'task') {
            return `- [${block.checked?.[idx] ? 'x' : ' '}] ${item}`
          }
          if (kind === 'ordered') {
            return `${idx + 1}. ${item}`
          }
          return `- ${item}`
        })
        if (lines.length > 0) chunks.push(lines.join('\n'))
        break
      }
      case 'table': {
        const headers = block.headers && block.headers.length > 0 ? block.headers : ['列 1', '列 2']
        const aligns = headers.map((_, idx) => {
          const a = block.alignments?.[idx] ?? ''
          if (a === 'center') return ':---:'
          if (a === 'right') return '---:'
          if (a === 'left') return ':---'
          return '---'
        })
        const rows = (block.rows ?? []).map(r => `| ${headers.map((_, cIdx) => r[cIdx] ?? '').join(' | ')} |`)
        chunks.push([`| ${headers.join(' | ')} |`, `| ${aligns.join(' | ')} |`, ...rows].join('\n'))
        break
      }
      case 'image': {
        const list =
          block.images && block.images.length > 0
            ? block.images
            : block.imageKey
              ? [{ imageKey: block.imageKey, caption: block.caption }]
              : []
        if (list.length > 0) {
          chunks.push(
            list
              .map(img =>
                img.caption
                  ? `![${img.alt ?? img.caption}](${img.imageKey} "${img.caption}")`
                  : `![${img.alt ?? ''}](${img.imageKey})`,
              )
              .join('\n'),
          )
        }
        break
      }
      case 'embed': {
        if (block.embedKind && block.embedId) {
          const startAttr =
            block.embedKind === 'video' && block.startSeconds && block.startSeconds > 0
              ? ` start=${Math.floor(block.startSeconds)}`
              : ''
          chunks.push(`::embed[${block.embedKind}]{id="${block.embedId}"${startAttr}}`)
        }
        break
      }
      case 'attachment': {
        if (block.attachmentId) {
          chunks.push(`::attachment{id="${block.attachmentId}"}`)
        }
        break
      }
      case 'footnote_def': {
        if (block.footnoteId) {
          chunks.push(`[^${block.footnoteId}]: ${(block.text ?? '').trim()}`)
        }
        break
      }
      case 'paywall_divider': {
        chunks.push('<!-- paywall -->')
        break
      }
      case 'divider': {
        chunks.push('---')
        break
      }
    }
  }

  return chunks.join('\n\n')
}

export function extractTocFromBlocks(blocks: readonly RichDocumentBlock[]): RichDocumentTocItem[] {
  const toc: RichDocumentTocItem[] = []
  blocks.forEach((blk, idx) => {
    if (blk.type === 'heading' && (blk.text ?? '').trim()) {
      const id = blk.id || `heading-${idx}`
      toc.push({
        id,
        blockId: blk.id,
        level: Math.max(1, Math.min(6, blk.level ?? 2)),
        text: (blk.text ?? '').trim(),
      })
    }
  })
  return toc
}

export const extractRichDocumentToc = extractTocFromBlocks

export function createDefaultRichBlock(type: RichDocumentBlockType): RichDocumentBlock {
  const id = allocateRichBlockId()
  switch (type) {
    case 'heading':
      return { id, type: 'heading', level: 2, text: '' }
    case 'code':
      return { id, type: 'code', language: 'go', filename: '', text: '' }
    case 'math_block':
      return { id, type: 'math_block', text: '\\sum_{i=1}^{n} x_i = \\frac{n(n+1)}{2}' }
    case 'callout':
      return { id, type: 'callout', calloutKind: 'note', title: '', text: '' }
    case 'details':
      return { id, type: 'details', title: '点击展开补充推导', spoiler: false, text: '' }
    case 'table':
      return {
        id,
        type: 'table',
        headers: ['维度', '方案 A', '方案 B'],
        alignments: ['left', 'left', 'left'],
        rows: [['延迟', '0.4 ms', '1.8 ms']],
      }
    case 'mermaid':
      return {
        id,
        type: 'mermaid',
        text: 'flowchart LR\n  Draft[工作草稿] --> Review[分级发布]\n  Review --> Live[正式版本 v1]',
      }
    case 'list':
      return { id, type: 'list', listKind: 'bullet', items: [''] }
    case 'quote':
      return { id, type: 'quote', text: '', attribution: '' }
    case 'image':
      return { id, type: 'image', imageKey: '', caption: '', images: [] }
    case 'embed':
      return { id, type: 'embed', embedKind: 'video', embedId: '' }
    case 'attachment':
      return { id, type: 'attachment', attachmentId: '' }
    case 'footnote_def':
      return { id, type: 'footnote_def', footnoteId: '1', text: '' }
    case 'paywall_divider':
      return { id, type: 'paywall_divider' }
    case 'divider':
      return { id, type: 'divider' }
    case 'paragraph':
    default:
      return { id, type: 'paragraph', text: '' }
  }
}
