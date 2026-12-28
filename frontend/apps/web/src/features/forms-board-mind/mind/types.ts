export type MindLayout = 'right' | 'mindmap' | 'org'
export type MindViewMode = 'outline' | 'mindmap' | 'dual'
export type MindTodoState = 'none' | 'unchecked' | 'checked'

export interface MindNode {
  id: string
  text: string
  note?: string
  color?: string
  todo?: MindTodoState
  collapsed?: boolean
  children: MindNode[]
}

export interface MindDocument {
  version: number
  layout?: MindLayout
  root: MindNode
}

export const MIND_COLORS: Array<{ id: string; hex: string }> = [
  { id: 'none', hex: '' },
  { id: 'blue', hex: '#3370ff' },
  { id: 'sakura', hex: '#e8567f' },
  { id: 'violet', hex: '#7c3aed' },
  { id: 'emerald', hex: '#059669' },
  { id: 'amber', hex: '#d97706' },
  { id: 'cyan', hex: '#0891b2' },
]

export function makeMindId(): string {
  return `mn_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`
}

export function createDefaultMindDocument(rootTitle = 'Central Topic'): MindDocument {
  return {
    version: 1,
    layout: 'mindmap',
    root: {
      id: 'root',
      text: rootTitle,
      color: '#3370ff',
      children: [
        {
          id: makeMindId(),
          text: 'Core Goals',
          color: '#059669',
          children: [
            { id: makeMindId(), text: 'Key Milestone 1', todo: 'unchecked', children: [] },
            { id: makeMindId(), text: 'Key Milestone 2', todo: 'unchecked', children: [] },
          ],
        },
        {
          id: makeMindId(),
          text: 'Action Plan',
          color: '#7c3aed',
          children: [
            { id: makeMindId(), text: 'Research & Spec', todo: 'checked', children: [] },
            { id: makeMindId(), text: 'Implementation', todo: 'unchecked', children: [] },
          ],
        },
      ],
    },
  }
}

function normalizeNode(raw: unknown): MindNode {
  const obj = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const childrenRaw = Array.isArray(obj.children) ? obj.children : []
  return {
    id: typeof obj.id === 'string' && obj.id ? obj.id : makeMindId(),
    text: typeof obj.text === 'string' ? obj.text : '',
    note: typeof obj.note === 'string' ? obj.note : undefined,
    color: typeof obj.color === 'string' ? obj.color : undefined,
    todo:
      obj.todo === 'checked' || obj.todo === 'unchecked' || obj.todo === 'none'
        ? obj.todo
        : undefined,
    collapsed: Boolean(obj.collapsed),
    children: childrenRaw.map(normalizeNode),
  }
}

export function parseMindDocument(rawContent: string | undefined, fallbackTitle: string): MindDocument {
  if (!rawContent || !rawContent.trim()) {
    return createDefaultMindDocument(fallbackTitle)
  }
  try {
    const parsed = JSON.parse(rawContent) as Partial<MindDocument>
    if (parsed && parsed.root && typeof parsed.root === 'object') {
      const root = normalizeNode(parsed.root)
      if (!root.text) root.text = fallbackTitle
      return {
        version: typeof parsed.version === 'number' ? parsed.version : 1,
        layout:
          parsed.layout === 'right' || parsed.layout === 'mindmap' || parsed.layout === 'org'
            ? parsed.layout
            : 'mindmap',
        root,
      }
    }
  } catch {
    // Fallback: parse simple markdown headings/bullets into tree
    const lines = rawContent
      .split(/\r?\n/)
      .map((l) => l.trim())
      .filter(Boolean)
    if (lines.length > 0) {
      const firstLine = lines[0] ?? ''
      const rootTitle = firstLine.replace(/^#+\s*/, '') || fallbackTitle
      const children: MindNode[] = lines.slice(1).map((line) => ({
        id: makeMindId(),
        text: line.replace(/^[-*•#]+\s*/, ''),
        children: [],
      }))
      return {
        version: 1,
        layout: 'mindmap',
        root: { id: 'root', text: rootTitle, children },
      }
    }
  }
  return createDefaultMindDocument(fallbackTitle)
}

export function countMindNodes(node: MindNode): number {
  let count = 1
  for (const child of node.children) {
    count += countMindNodes(child)
  }
  return count
}

export function updateMindNode(
  root: MindNode,
  targetId: string,
  patch: Partial<Omit<MindNode, 'id' | 'children'>>,
): MindNode {
  if (root.id === targetId) {
    return { ...root, ...patch }
  }
  return {
    ...root,
    children: root.children.map((c) => updateMindNode(c, targetId, patch)),
  }
}

export function insertChildNode(
  root: MindNode,
  parentId: string,
  newNode: MindNode,
): MindNode {
  if (root.id === parentId) {
    return {
      ...root,
      collapsed: false,
      children: [...root.children, newNode],
    }
  }
  return {
    ...root,
    children: root.children.map((c) => insertChildNode(c, parentId, newNode)),
  }
}

export function insertSiblingAfter(
  root: MindNode,
  targetId: string,
  newNode: MindNode,
): MindNode {
  if (root.id === targetId) {
    return insertChildNode(root, root.id, newNode)
  }
  const idx = root.children.findIndex((c) => c.id === targetId)
  if (idx >= 0) {
    const next = [...root.children]
    next.splice(idx + 1, 0, newNode)
    return { ...root, children: next }
  }
  return {
    ...root,
    children: root.children.map((c) => insertSiblingAfter(c, targetId, newNode)),
  }
}

export function deleteMindNode(root: MindNode, targetId: string): MindNode {
  if (root.id === targetId) return root
  return {
    ...root,
    children: root.children
      .filter((c) => c.id !== targetId)
      .map((c) => deleteMindNode(c, targetId)),
  }
}

export function indentMindNode(root: MindNode, targetId: string): MindNode {
  if (root.id === targetId) return root
  const idx = root.children.findIndex((c) => c.id === targetId)
  if (idx > 0) {
    const prevSibling = root.children[idx - 1]
    const moving = root.children[idx]
    if (!prevSibling || !moving) return root
    const nextChildren = [...root.children]
    nextChildren[idx - 1] = {
      ...prevSibling,
      collapsed: false,
      children: [...prevSibling.children, moving],
    }
    nextChildren.splice(idx, 1)
    return { ...root, children: nextChildren }
  }
  return {
    ...root,
    children: root.children.map((c) => indentMindNode(c, targetId)),
  }
}

export function outdentMindNode(root: MindNode, targetId: string): MindNode {
  for (let i = 0; i < root.children.length; i += 1) {
    const parent = root.children[i]
    if (!parent) continue
    const childIdx = parent.children.findIndex((c) => c.id === targetId)
    if (childIdx >= 0) {
      const moving = parent.children[childIdx]
      if (!moving) continue
      const updatedParent: MindNode = {
        ...parent,
        children: parent.children.filter((_, j) => j !== childIdx),
      }
      const nextChildren = [...root.children]
      nextChildren[i] = updatedParent
      nextChildren.splice(i + 1, 0, moving)
      return { ...root, children: nextChildren }
    }
  }
  return {
    ...root,
    children: root.children.map((c) => outdentMindNode(c, targetId)),
  }
}

export function flattenVisibleNodeIds(root: MindNode): string[] {
  const ids: string[] = [root.id]
  if (!root.collapsed) {
    for (const child of root.children) {
      ids.push(...flattenVisibleNodeIds(child))
    }
  }
  return ids
}

export function mindToMarkdown(doc: MindDocument): string {
  const lines: string[] = []
  const walk = (node: MindNode, depth: number) => {
    const title = node.text.trim() || 'Untitled'
    const todoPrefix =
      node.todo === 'checked' ? '[x] ' : node.todo === 'unchecked' ? '[ ] ' : ''
    if (depth === 0) {
      lines.push(`# ${title}`, '')
    } else if (depth === 1) {
      lines.push(`## ${todoPrefix}${title}`, '')
    } else if (depth === 2) {
      lines.push(`### ${todoPrefix}${title}`, '')
    } else {
      const indent = '  '.repeat(depth - 3)
      lines.push(`${indent}- ${todoPrefix}${title}`)
    }
    if (node.note?.trim()) {
      const indent = depth >= 3 ? '  '.repeat(depth - 2) : ''
      lines.push(`${indent}> ${node.note.trim().replace(/\r?\n/g, `\n${indent}> `)}`)
      if (depth < 3) lines.push('')
    }
    for (const child of node.children) {
      walk(child, depth + 1)
    }
    if (depth === 1) lines.push('')
  }
  walk(doc.root, 0)
  return lines.join('\n').replace(/\n{3,}/g, '\n\n').trim() + '\n'
}

function escapeXml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

export function mindToFreeMindXml(doc: MindDocument): string {
  const renderNode = (node: MindNode, depth: number, position?: 'left' | 'right'): string => {
    const indent = '  '.repeat(depth + 1)
    const attrs = [`ID="${escapeXml(node.id)}"`, `TEXT="${escapeXml(node.text || '')}"`]
    if (position) attrs.push(`POSITION="${position}"`)
    if (node.color) attrs.push(`COLOR="${escapeXml(node.color)}"`)
    const childrenXml: string[] = []
    if (node.note?.trim()) {
      childrenXml.push(
        `${indent}  <richcontent TYPE="NOTE"><html><body><p>${escapeXml(node.note.trim())}</p></body></html></richcontent>`,
      )
    }
    node.children.forEach((child, idx) => {
      const pos = depth === 0 ? (idx % 2 === 0 ? 'right' : 'left') : undefined
      childrenXml.push(renderNode(child, depth + 1, pos))
    })
    if (childrenXml.length === 0) {
      return `${indent}<node ${attrs.join(' ')}/>`
    }
    return `${indent}<node ${attrs.join(' ')}>\n${childrenXml.join('\n')}\n${indent}</node>`
  }

  return `<?xml version="1.0" encoding="UTF-8"?>\n<map version="1.0.1">\n${renderNode(doc.root, 0)}\n</map>\n`
}

export function mindToSvg(doc: MindDocument): string {
  interface LaidOut {
    node: MindNode
    x: number
    y: number
    w: number
    h: number
    parent?: LaidOut
  }
  const items: LaidOut[] = []
  const rowHeight = 46
  const colStep = 230
  let cursorY = 40

  const place = (node: MindNode, depth: number, parent?: LaidOut): LaidOut => {
    const startY = cursorY
    const placedChildren: LaidOut[] = []
    if (!node.collapsed && node.children.length > 0) {
      for (const child of node.children) {
        placedChildren.push(place(child, depth + 1))
      }
    } else {
      cursorY += rowHeight
    }
    const firstPlaced = placedChildren[0]
    const lastPlaced = placedChildren[placedChildren.length - 1]
    const y = firstPlaced && lastPlaced ? (firstPlaced.y + lastPlaced.y) / 2 : startY
    const textLen = Math.min(28, Math.max(6, (node.text || 'Topic').length))
    const w = Math.max(120, textLen * 9 + 34)
    const h = 34
    const cur: LaidOut = { node, x: 40 + depth * colStep, y, w, h, parent }
    for (const c of placedChildren) c.parent = cur
    items.push(cur)
    return cur
  }

  place(doc.root, 0)
  const maxX = Math.max(...items.map((it) => it.x + it.w)) + 60
  const maxY = Math.max(...items.map((it) => it.y + it.h)) + 60

  const edgesSvg = items
    .filter((it) => it.parent)
    .map((it) => {
      const p = it.parent!
      const x1 = p.x + p.w
      const y1 = p.y + p.h / 2
      const x2 = it.x
      const y2 = it.y + it.h / 2
      const mx = (x1 + x2) / 2
      return `<path d="M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}" fill="none" stroke="${escapeXml(it.node.color || '#94a3b8')}" stroke-width="2"/>`
    })
    .join('\n  ')

  const nodesSvg = items
    .map((it) => {
      const stroke = it.node.color || (it.node.id === doc.root.id ? '#3370ff' : '#cbd5e1')
      const fill = it.node.id === doc.root.id ? '#eef3ff' : '#ffffff'
      const label = escapeXml((it.node.text || 'Topic').slice(0, 32))
      return `<g transform="translate(${it.x}, ${it.y})">
    <rect width="${it.w}" height="${it.h}" rx="10" fill="${fill}" stroke="${escapeXml(stroke)}" stroke-width="1.8"/>
    <text x="14" y="22" font-family="sans-serif" font-size="13" fill="#111827">${label}</text>
  </g>`
    })
    .join('\n  ')

  return `<svg xmlns="http://www.w3.org/2000/svg" width="${maxX}" height="${maxY}" viewBox="0 0 ${maxX} ${maxY}">
  <rect width="100%" height="100%" fill="#ffffff"/>
  ${edgesSvg}
  ${nodesSvg}
</svg>`
}
