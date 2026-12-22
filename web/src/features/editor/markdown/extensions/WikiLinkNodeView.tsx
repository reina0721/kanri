import { NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import { FileText } from 'lucide-react'
import type { WikiLinkOptions } from './WikiLinkExtension'

export function WikiLinkNodeView({ node, getPos, extension }: NodeViewProps) {
  const target = String(node.attrs.target ?? '')
  const anchor = node.attrs.anchor ? String(node.attrs.anchor) : null
  const alias = node.attrs.alias ? String(node.attrs.alias) : null
  const label = alias || (anchor ? `${target} › ${anchor}` : target)

  const handleClick = (e: React.MouseEvent) => {
    e.preventDefault()
    e.stopPropagation()
    const pos = typeof getPos === 'function' ? getPos() : undefined
    if (typeof pos === 'number') {
      const opts = extension.options as WikiLinkOptions
      opts.onClickWikiLink?.({ target, anchor, alias, pos })
    }
  }

  return (
    <NodeViewWrapper as="span" className="inline-flex align-baseline">
      <button
        type="button"
        contentEditable={false}
        onClick={handleClick}
        className="mx-0.5 inline-flex items-center gap-1 rounded-md border border-primary/25 bg-primary/10 px-1.5 py-0.5 text-[0.92em] font-medium text-primary transition-colors hover:bg-primary/15"
        data-testid="wysiwyg-wikilink-chip"
        title={`[[${target}${anchor ? `#${anchor}` : ''}${alias ? `|${alias}` : ''}]]`}
      >
        <FileText className="size-3 shrink-0 opacity-80" />
        <span>{label}</span>
      </button>
    </NodeViewWrapper>
  )
}
