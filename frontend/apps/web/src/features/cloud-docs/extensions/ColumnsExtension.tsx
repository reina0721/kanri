'use client'

import { Node, mergeAttributes, type AnyExtension } from '@tiptap/react'

export type ColumnCount = 2 | 3 | 4

function clampColumnCount(raw: unknown): ColumnCount {
  const n = Number(raw)
  if (n >= 4) return 4
  if (n === 3) return 3
  return 2
}

declare module '@tiptap/react' {
  interface Commands<ReturnType> {
    columnList: {
      insertColumns: (cols?: ColumnCount) => ReturnType
      setColumnCount: (cols: ColumnCount) => ReturnType
    }
  }
}

export const ColumnExtension = Node.create({
  name: 'column',
  content: 'block+',
  isolating: true,
  defining: true,

  parseHTML() {
    return [{ tag: 'div[data-type="column"]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-type': 'column',
        class: 'kanri-column',
      }),
      0,
    ]
  },

  renderMarkdown(node, helpers) {
    const inner = helpers.renderChildren(node.content ?? [], '\n\n').trim()
    return `:::column\n${inner}\n:::`
  },
})

const COLUMNS_OPEN_RE = /^:::columns(?:\{([^}\r\n]*)\})?[ \t]*(?:\r?\n|$)/
const COLUMN_OPEN_RE = /^:::column\b[^\r\n]*$/
const FENCE_CLOSE_RE = /^:::[ \t]*$/
const NESTED_FENCE_OPEN_RE = /^:::[a-zA-Z][\w-]*/

interface ParsedColumnToken {
  type: 'columnList'
  raw: string
  cols: ColumnCount
  columns: Array<unknown[]>
}

function parseColsFromAttrString(attrStr: string | undefined): number | null {
  if (!attrStr) return null
  const m = /\bcols\s*=\s*["']?(\d+)["']?/i.exec(attrStr)
  if (!m) return null
  return Number(m[1])
}

export const ColumnListExtension = Node.create({
  name: 'columnList',
  group: 'block',
  content: 'column{2,4}',
  defining: true,
  isolating: true,
  priority: 150,

  addAttributes() {
    return {
      cols: {
        default: 2 as ColumnCount,
        parseHTML: (el) => clampColumnCount(el.getAttribute('data-cols') ?? '2'),
        renderHTML: (attrs) => ({
          'data-cols': String(clampColumnCount(attrs.cols)),
        }),
      },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-type="columnList"]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-type': 'columnList',
        class: 'kanri-columns',
      }),
      0,
    ]
  },

  markdownTokenName: 'columnList',

  markdownTokenizer: {
    name: 'columnList',
    level: 'block',
    start(src: string) {
      const m = /^:::columns(?:\{[^}\r\n]*\})?[ \t]*(?:\r?\n|$)/m.exec(src)
      return m ? m.index : -1
    },
    tokenize(src: string, _tokens, lexer) {
      const openMatch = COLUMNS_OPEN_RE.exec(src)
      if (!openMatch) return undefined

      const declaredCols = parseColsFromAttrString(openMatch[1])
      const lines = src.split(/\r?\n/)
      let cursor = openMatch[0].length
      let lineIdx = 1

      // Depth 1 = inside :::columns, depth 2 = inside :::column, depth >= 3 = nested container inside column
      let depth = 1
      const columnBodies: string[] = []
      let currentColLines: string[] | null = null
      let closed = false

      while (lineIdx < lines.length) {
        const line = lines[lineIdx]!
        const lineWithBreak = lineIdx < lines.length - 1 ? `${line}\n` : line
        cursor += lineWithBreak.length
        lineIdx += 1

        if (depth === 1) {
          if (FENCE_CLOSE_RE.test(line)) {
            closed = true
            break
          }
          if (COLUMN_OPEN_RE.test(line)) {
            depth = 2
            currentColLines = []
          }
          continue
        }

        if (depth === 2) {
          if (FENCE_CLOSE_RE.test(line)) {
            columnBodies.push((currentColLines ?? []).join('\n'))
            currentColLines = null
            depth = 1
            continue
          }
          if (COLUMN_OPEN_RE.test(line)) {
            // Forgivingly close previous column when another :::column starts directly
            columnBodies.push((currentColLines ?? []).join('\n'))
            currentColLines = []
            continue
          }
          if (NESTED_FENCE_OPEN_RE.test(line)) {
            depth += 1
          }
          currentColLines?.push(line)
          continue
        }

        // depth >= 3 (nested container such as :::note inside a column)
        if (FENCE_CLOSE_RE.test(line)) {
          depth -= 1
        } else if (NESTED_FENCE_OPEN_RE.test(line)) {
          depth += 1
        }
        currentColLines?.push(line)
      }

      if (!closed) {
        if (currentColLines !== null) {
          columnBodies.push(currentColLines.join('\n'))
        }
      }

      if (columnBodies.length === 0) return undefined

      // Compute exact consumed raw slice preserving CRLF/LF
      const consumedLineCount = lineIdx
      const rawLines = src.match(/[^\r\n]*(?:\r?\n|$)/g) ?? []
      const raw = rawLines.slice(0, consumedLineCount).join('')

      const effectiveCols = clampColumnCount(declaredCols ?? columnBodies.length)
      const columns = columnBodies.slice(0, 4).map((body) => lexer.blockTokens(body.trim()))

      const token: ParsedColumnToken = {
        type: 'columnList',
        raw: raw || src.slice(0, cursor),
        cols: effectiveCols,
        columns,
      }
      return token
    },
  },

  parseMarkdown(token, helpers) {
    const parsed = token as unknown as ParsedColumnToken
    const rawCols = Array.isArray(parsed.columns) ? parsed.columns : []
    const colNodes = rawCols.map((colTokens) => {
      const children = helpers.parseChildren(
        colTokens as Parameters<typeof helpers.parseChildren>[0],
      )
      return helpers.createNode(
        'column',
        {},
        children.length > 0 ? children : [helpers.createNode('paragraph', {}, [])],
      )
    })

    const targetCount = clampColumnCount(parsed.cols ?? colNodes.length)
    while (colNodes.length < Math.max(2, targetCount)) {
      colNodes.push(helpers.createNode('column', {}, [helpers.createNode('paragraph', {}, [])]))
    }

    return helpers.createNode('columnList', { cols: clampColumnCount(colNodes.length) }, colNodes.slice(0, 4))
  },

  renderMarkdown(node, helpers) {
    const children = node.content ?? []
    const cols = clampColumnCount(node.attrs?.cols ?? children.length)
    const renderedCols = children
      .map((child) => {
        const inner = helpers.renderChildren(child.content ?? [], '\n\n').trim()
        return inner ? `:::column\n${inner}\n:::` : `:::column\n\n:::`
      })
      .join('\n')
    return `:::columns{cols=${cols}}\n${renderedCols}\n:::`
  },

  addCommands() {
    return {
      insertColumns:
        (cols: ColumnCount = 2) =>
        ({ commands }) => {
          const count = clampColumnCount(cols)
          return commands.insertContent({
            type: this.name,
            attrs: { cols: count },
            content: Array.from({ length: count }, () => ({
              type: 'column',
              content: [{ type: 'paragraph' }],
            })),
          })
        },

      setColumnCount:
        (cols: ColumnCount) =>
        ({ state, tr, dispatch }) => {
          const count = clampColumnCount(cols)
          const { $from } = state.selection
          for (let d = $from.depth; d > 0; d -= 1) {
            const ancestor = $from.node(d)
            if (ancestor.type.name === this.name) {
              const pos = $from.before(d)
              if (dispatch) {
                const existingChildren: Array<typeof ancestor> = []
                ancestor.forEach((child) => {
                  existingChildren.push(child)
                })
                const colType = state.schema.nodes.column
                const paraType = state.schema.nodes.paragraph
                if (!colType || !paraType) return false

                const nextChildren = existingChildren.slice(0, count)
                while (nextChildren.length < count) {
                  nextChildren.push(colType.create(null, paraType.create()))
                }
                const replacement = ancestor.type.create({ ...ancestor.attrs, cols: count }, nextChildren)
                tr.replaceWith(pos, pos + ancestor.nodeSize, replacement)
                dispatch(tr)
              }
              return true
            }
          }
          return false
        },
    }
  },
})

export const ColumnsExtension: AnyExtension[] = [ColumnExtension, ColumnListExtension]
