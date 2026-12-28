'use client'

import { Extension, Node, NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, mergeAttributes, type NodeViewProps } from '@tiptap/react'
import { AlertCircle, AlertTriangle, Check, ChevronDown, Flame, Info, Lightbulb, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

export type CalloutKind = 'note' | 'tip' | 'important' | 'warning' | 'caution'

const CALLOUT_KINDS: CalloutKind[] = ['note', 'tip', 'important', 'warning', 'caution']

const CALLOUT_META: Record<
  CalloutKind,
  {
    icon: typeof Info
    labelKey: string
    containerClass: string
    badgeClass: string
  }
> = {
  note: {
    icon: Info,
    labelKey: 'cloudDocs.blocks.calloutNote',
    containerClass: 'border-blue-500/30 bg-blue-500/[0.06] dark:bg-blue-500/[0.10]',
    badgeClass: 'text-blue-700 dark:text-blue-300',
  },
  tip: {
    icon: Lightbulb,
    labelKey: 'cloudDocs.blocks.calloutTip',
    containerClass: 'border-emerald-500/30 bg-emerald-500/[0.06] dark:bg-emerald-500/[0.10]',
    badgeClass: 'text-emerald-700 dark:text-emerald-300',
  },
  important: {
    icon: AlertCircle,
    labelKey: 'cloudDocs.blocks.calloutImportant',
    containerClass: 'border-violet-500/30 bg-violet-500/[0.06] dark:bg-violet-500/[0.10]',
    badgeClass: 'text-violet-700 dark:text-violet-300',
  },
  warning: {
    icon: AlertTriangle,
    labelKey: 'cloudDocs.blocks.calloutWarning',
    containerClass: 'border-amber-500/35 bg-amber-500/[0.07] dark:bg-amber-500/[0.11]',
    badgeClass: 'text-amber-700 dark:text-amber-300',
  },
  caution: {
    icon: Flame,
    labelKey: 'cloudDocs.blocks.calloutCaution',
    containerClass: 'border-rose-500/35 bg-rose-500/[0.07] dark:bg-rose-500/[0.11]',
    badgeClass: 'text-rose-700 dark:text-rose-300',
  },
}

function normalizeKind(raw: string): CalloutKind {
  const lower = raw.toLowerCase()
  if (lower === 'info') return 'note'
  if (lower === 'danger') return 'caution'
  if (
    lower === 'note' ||
    lower === 'tip' ||
    lower === 'important' ||
    lower === 'warning' ||
    lower === 'caution'
  ) {
    return lower
  }
  return 'note'
}

function CalloutNodeView({ node, updateAttributes, deleteNode, editor }: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const kind = normalizeKind(String(node.attrs.kind ?? 'note'))
  const title = String(node.attrs.title ?? '')
  const [menuOpen, setMenuOpen] = useState(false)
  const meta = CALLOUT_META[kind]
  const Icon = meta.icon
  const editable = editor.isEditable

  return (
    <NodeViewWrapper
      className={cn(
        'group/callout relative my-4 rounded-xl border px-4 py-3 transition-colors',
        meta.containerClass,
      )}
      data-testid="cloud-doc-callout"
    >
      <div
        contentEditable={false}
        className="mb-1.5 flex items-center justify-between gap-2 select-none"
      >
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <div className="relative">
            <button
              type="button"
              disabled={!editable}
              onMouseDown={(e) => {
                e.preventDefault()
                e.stopPropagation()
              }}
              onClick={() => editable && setMenuOpen((o) => !o)}
              className={cn(
                'inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 text-xs font-semibold tracking-wide transition-colors',
                editable && 'hover:bg-background/60',
                meta.badgeClass,
              )}
            >
              <Icon className="size-3.5 shrink-0" />
              <span>{t(meta.labelKey)}</span>
              {editable && <ChevronDown className="size-3 opacity-70" />}
            </button>

            {menuOpen && editable && (
              <div
                role="menu"
                className="absolute left-0 top-full z-40 mt-1 w-36 rounded-lg border border-border bg-popover p-1 text-popover-foreground shadow-lg"
              >
                {CALLOUT_KINDS.map((k) => {
                  const KIcon = CALLOUT_META[k].icon
                  return (
                    <button
                      key={k}
                      type="button"
                      role="menuitem"
                      onMouseDown={(e) => {
                        e.preventDefault()
                        e.stopPropagation()
                      }}
                      onClick={() => {
                        updateAttributes({ kind: k })
                        setMenuOpen(false)
                      }}
                      className={cn(
                        'flex w-full items-center justify-between gap-2 rounded-md px-2 py-1.5 text-left text-xs transition-colors hover:bg-muted',
                        k === kind && 'bg-primary/10 font-medium',
                      )}
                    >
                      <span className="inline-flex items-center gap-2">
                        <KIcon className={cn('size-3.5', CALLOUT_META[k].badgeClass)} />
                        <span>{t(CALLOUT_META[k].labelKey)}</span>
                      </span>
                      {k === kind && <Check className="size-3 text-primary" />}
                    </button>
                  )
                })}
              </div>
            )}
          </div>

          {editable ? (
            <input
              type="text"
              value={title}
              onChange={(e) => updateAttributes({ title: e.target.value })}
              placeholder={t('cloudDocs.blocks.calloutTitlePlaceholder')}
              className="min-w-0 flex-1 bg-transparent text-xs font-medium text-foreground placeholder:text-muted-foreground/60 focus:outline-none"
            />
          ) : (
            title && <span className="truncate text-xs font-medium text-foreground">{title}</span>
          )}
        </div>

        {editable && (
          <button
            type="button"
            onClick={() => deleteNode()}
            aria-label={t('cloudDocs.blocks.deleteBlock')}
            className="rounded p-1 text-muted-foreground opacity-0 transition-opacity hover:bg-background/70 hover:text-destructive group-hover/callout:opacity-100 group-focus-within/callout:opacity-100"
          >
            <Trash2 className="size-3.5" />
          </button>
        )}
      </div>

      <NodeViewContent className="text-sm leading-relaxed" />
    </NodeViewWrapper>
  )
}

const GITHUB_CALLOUT_RE = /^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:[ \t]+([^\r\n]*))?/i
const CONTAINER_CALLOUT_RE =
  /^:::(note|tip|important|warning|caution|info|danger)(?:[ \t]+([^\r\n]*))?\r?\n([\s\S]*?)\r?\n:::(?:\r?\n|$)/i

export const CalloutExtension = Node.create({
  name: 'callout',
  group: 'block',
  content: 'block+',
  defining: true,
  priority: 130,

  addAttributes() {
    return {
      kind: { default: 'note' },
      title: { default: '' },
      syntax: { default: 'github' },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-callout]' }]
  },

  renderHTML({ HTMLAttributes }) {
    return ['div', mergeAttributes(HTMLAttributes, { 'data-callout': 'true' }), 0]
  },

  markdownTokenName: 'blockquote',

  parseMarkdown(token, helpers) {
    if (token.type !== 'blockquote') {
      return null as unknown as ReturnType<typeof helpers.createNode>
    }
    const rawText = typeof token.text === 'string' ? token.text : ''
    const firstLineEnd = rawText.indexOf('\n')
    const firstLine = (firstLineEnd >= 0 ? rawText.slice(0, firstLineEnd) : rawText).trim()
    const match = GITHUB_CALLOUT_RE.exec(firstLine)
    if (!match) {
      return null as unknown as ReturnType<typeof helpers.createNode>
    }
    const kind = normalizeKind(match[1]!)
    const title = (match[2] ?? '').trim()
    const restMarkdown = firstLineEnd >= 0 ? rawText.slice(firstLineEnd + 1) : ''

    const clonedTokens = (token.tokens ?? []).map((tk) => ({ ...tk }))
    if (clonedTokens.length > 0 && clonedTokens[0]!.type === 'paragraph') {
      const firstPara = clonedTokens[0]!
      const paraText = String(firstPara.text ?? '')
      const stripped = paraText.replace(GITHUB_CALLOUT_RE, '').replace(/^\r?\n/, '')
      if (!stripped.trim()) {
        clonedTokens.shift()
      } else {
        const restLines = stripped.trimStart()
        clonedTokens[0] = {
          ...firstPara,
          text: restLines,
          raw: restLines,
          tokens: [{ type: 'text', raw: restLines, text: restLines }],
        }
      }
    }
    const content = helpers.parseChildren(clonedTokens)
    if (content.length === 0 && restMarkdown.trim()) {
      content.push(
        helpers.createNode('paragraph', {}, [helpers.createTextNode(restMarkdown.trim())]),
      )
    }
    return helpers.createNode(
      'callout',
      { kind, title, syntax: 'github' },
      content.length > 0 ? content : [helpers.createNode('paragraph', {}, [])],
    )
  },

  renderMarkdown(node, helpers) {
    const kind = normalizeKind(String(node.attrs?.kind ?? 'note'))
    const title = String(node.attrs?.title ?? '').trim()
    const inner = helpers.renderChildren(node.content ?? [], '\n\n').trim()
    const header = title ? `> [!${kind.toUpperCase()}] ${title}` : `> [!${kind.toUpperCase()}]`
    if (!inner) return header
    const quotedLines = inner
      .split('\n')
      .map((ln) => (ln.trim() ? `> ${ln}` : '>'))
      .join('\n')
    return `${header}\n${quotedLines}`
  },

  addNodeView() {
    return ReactNodeViewRenderer(CalloutNodeView)
  },
})

export const ContainerCalloutExtension = Extension.create({
  name: 'calloutContainer',
  priority: 155,
  markdownTokenName: 'calloutContainer',

  markdownTokenizer: {
    name: 'calloutContainer',
    level: 'block',
    start(src: string) {
      const m = /^:::(?:note|tip|important|warning|caution|info|danger)/im.exec(src)
      return m ? m.index : -1
    },
    tokenize(src: string, _tokens, lexer) {
      const m = CONTAINER_CALLOUT_RE.exec(src)
      if (!m) return undefined
      return {
        type: 'calloutContainer',
        raw: m[0],
        kind: normalizeKind(m[1]!),
        title: (m[2] ?? '').trim(),
        tokens: lexer.blockTokens(m[3] ?? ''),
      }
    },
  },

  parseMarkdown(token, helpers) {
    const t = token as { kind?: string; title?: string; tokens?: typeof token.tokens }
    const content = helpers.parseChildren(t.tokens || [])
    return helpers.createNode(
      'callout',
      { kind: normalizeKind(t.kind || 'note'), title: t.title || '', syntax: 'github' },
      content.length > 0 ? content : [helpers.createNode('paragraph', {}, [])],
    )
  },
})
