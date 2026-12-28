'use client'

import { Node, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'

function MentionNodeView({ node }: NodeViewProps) {
  const label = String(node.attrs.label || node.attrs.username || 'user')
  return (
    <NodeViewWrapper as="span" className="inline-flex align-baseline">
      <span
        contentEditable={false}
        className="mx-0.5 inline-flex items-center rounded-md bg-accent px-1.5 py-0.5 text-[0.92em] font-medium text-accent-foreground"
        data-account-id={String(node.attrs.accountId ?? '')}
      >
        @{label}
      </span>
    </NodeViewWrapper>
  )
}

const MENTION_MD_RE = /^@\[([^\]\r\n]+)\]\(kanri-user:\/\/([a-zA-Z0-9_-]+)\)/

export const MentionExtension = Node.create({
  name: 'mentionChip',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: true,
  priority: 125,

  addAttributes() {
    return {
      accountId: { default: '' },
      label: { default: '' },
      username: { default: '' },
    }
  },

  parseHTML() {
    return [{ tag: 'span[data-kanri-mention]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['span', mergeAttributes(HTMLAttributes, { 'data-kanri-mention': 'true' })]
  },

  markdownTokenizer: {
    name: 'mentionChip',
    level: 'inline',
    start(src: string) {
      return src.indexOf('@[')
    },
    tokenize(src: string) {
      const m = MENTION_MD_RE.exec(src)
      if (!m) return undefined
      return {
        type: 'mentionChip',
        raw: m[0],
        label: m[1]!,
        accountId: m[2]!,
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { label?: string; accountId?: string }
    return helpers.createNode('mentionChip', {
      accountId: t.accountId ?? '',
      label: t.label ?? '',
      username: t.label ?? '',
    })
  },

  renderMarkdown(node) {
    const label = String(node.attrs?.label || node.attrs?.username || 'user').replace(/[\]]/g, '')
    const accountId = String(node.attrs?.accountId ?? '').trim()
    return accountId ? `@[${label}](kanri-user://${accountId})` : `@${label}`
  },

  addNodeView() {
    return ReactNodeViewRenderer(MentionNodeView)
  },
})
