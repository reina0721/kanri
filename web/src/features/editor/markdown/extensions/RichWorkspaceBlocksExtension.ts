import { unfurlUrl } from '@/lib/api/interactions'
import { Mark, Node, mergeAttributes } from '@tiptap/react'

/**
 * Interactive collapsible Toggle Details block (<details><summary>...</summary>...</details>).
 */
export const ToggleDetailsExtension = Node.create({
  name: 'toggleDetails',
  group: 'block',
  content: 'block+',
  defining: true,

  addAttributes() {
    return {
      summary: {
        default: 'Toggle details',
      },
      open: {
        default: true,
      },
    }
  },

  parseHTML() {
    return [
      {
        tag: 'details',
        getAttrs: (el) => {
          const dom = el as HTMLElement
          const summaryEl = dom.querySelector('summary')
          return {
            summary: summaryEl?.textContent?.trim() || 'Toggle details',
            open: dom.hasAttribute('open'),
          }
        },
      },
    ]
  },

  renderHTML({ HTMLAttributes }) {
    const { summary, open, ...rest } = HTMLAttributes
    return [
      'details',
      mergeAttributes(rest, {
        class: 'my-2 rounded-lg border border-border/80 bg-muted/20 px-3 py-2',
        ...(open ? { open: '' } : {}),
      }),
      ['summary', { class: 'cursor-pointer font-medium text-sm select-none' }, String(summary || 'Toggle details')],
      ['div', { class: 'mt-2 pl-2 border-l-2 border-border/60' }, 0],
    ]
  },
})

/**
 * Bookmark Unfurl card block (calls SSRF-safe POST /api/v1/unfurl to hydrate OpenGraph metadata).
 */
export const BookmarkCardExtension = Node.create({
  name: 'bookmarkCard',
  group: 'block',
  atom: true,
  draggable: true,

  addAttributes() {
    return {
      url: { default: '' },
      title: { default: '' },
      description: { default: '' },
      siteName: { default: '' },
      favicon: { default: '' },
    }
  },

  parseHTML() {
    return [{ tag: 'div[data-kanri-bookmark]' }]
  },

  renderHTML({ HTMLAttributes }) {
    const url = String(HTMLAttributes.url || '')
    const title = String(HTMLAttributes.title || url || 'Bookmark')
    const desc = String(HTMLAttributes.description || '')
    return [
      'div',
      mergeAttributes(HTMLAttributes, {
        'data-kanri-bookmark': 'true',
        class:
          'my-2 flex items-center justify-between gap-3 rounded-xl border border-border bg-card p-3 transition-colors hover:border-primary/40',
      }),
      [
        'a',
        {
          href: url || '#',
          target: '_blank',
          rel: 'noopener noreferrer',
          class: 'min-w-0 flex-1 no-underline',
        },
        ['div', { class: 'truncate text-sm font-semibold text-foreground' }, title],
        ...(desc
          ? [['div', { class: 'mt-0.5 line-clamp-2 text-xs text-muted-foreground' }, desc]]
          : []),
        ['div', { class: 'mt-1 truncate text-[11px] text-primary/80' }, url],
      ],
    ]
  },

  addNodeView() {
    return ({ node, editor, getPos }) => {
      const dom = document.createElement('div')
      dom.dataset.kanriBookmark = 'true'
      dom.className =
        'my-2 flex items-center justify-between gap-3 rounded-xl border border-border bg-card p-3 transition-colors hover:border-primary/40'

      const render = (attrs: Record<string, unknown>) => {
        const url = String(attrs.url || '')
        const title = String(attrs.title || url || 'Bookmark')
        const desc = String(attrs.description || '')
        dom.innerHTML = ''
        const link = document.createElement('a')
        link.href = url || '#'
        link.target = '_blank'
        link.rel = 'noopener noreferrer'
        link.className = 'min-w-0 flex-1 no-underline'

        const titleEl = document.createElement('div')
        titleEl.className = 'truncate text-sm font-semibold text-foreground'
        titleEl.textContent = title
        link.appendChild(titleEl)

        if (desc) {
          const descEl = document.createElement('div')
          descEl.className = 'mt-0.5 line-clamp-2 text-xs text-muted-foreground'
          descEl.textContent = desc
          link.appendChild(descEl)
        }
        const urlEl = document.createElement('div')
        urlEl.className = 'mt-1 truncate text-[11px] text-primary/80'
        urlEl.textContent = url
        link.appendChild(urlEl)
        dom.appendChild(link)
      }

      render(node.attrs)

      if (node.attrs.url && !node.attrs.title) {
        void unfurlUrl(String(node.attrs.url))
          .then((preview) => {
            const pos = typeof getPos === 'function' ? getPos() : null
            if (typeof pos === 'number' && editor.isEditable) {
              editor.view.dispatch(
                editor.state.tr.setNodeMarkup(pos, undefined, {
                  ...node.attrs,
                  title: preview.title,
                  description: preview.description,
                  siteName: preview.siteName || '',
                  favicon: preview.favicon || '',
                }),
              )
            } else {
              render({ ...node.attrs, ...preview })
            }
          })
          .catch(() => {
            // Keep bare URL bookmark if remote fetch fails or is blocked by SSRF policy
          })
      }

      return {
        dom,
        update(updatedNode) {
          if (updatedNode.type.name !== 'bookmarkCard') return false
          render(updatedNode.attrs)
          return true
        },
      }
    }
  },
})

/**
 * Track-Changes Suggesting Mode marks: insert (emerald underline) and delete (rose strikethrough).
 */
export const SuggestionInsertMark = Mark.create({
  name: 'suggestionInsert',
  addAttributes() {
    return {
      suggestionId: { default: '' },
      author: { default: '' },
    }
  },
  parseHTML() {
    return [{ tag: 'ins[data-suggestion-id]' }]
  },
  renderHTML({ HTMLAttributes }) {
    return [
      'ins',
      mergeAttributes(HTMLAttributes, {
        'data-suggestion-id': HTMLAttributes.suggestionId || 'draft',
        class:
          'rounded-xs bg-emerald-500/18 text-emerald-900 dark:text-emerald-200 underline decoration-emerald-500/70 decoration-2 underline-offset-2 px-0.5',
      }),
      0,
    ]
  },
})

export const SuggestionDeleteMark = Mark.create({
  name: 'suggestionDelete',
  addAttributes() {
    return {
      suggestionId: { default: '' },
      author: { default: '' },
    }
  },
  parseHTML() {
    return [{ tag: 'del[data-suggestion-id]' }]
  },
  renderHTML({ HTMLAttributes }) {
    return [
      'del',
      mergeAttributes(HTMLAttributes, {
        'data-suggestion-id': HTMLAttributes.suggestionId || 'draft',
        class:
          'rounded-xs bg-rose-500/16 text-rose-800 dark:text-rose-200 line-through decoration-rose-500/80 px-0.5',
      }),
      0,
    ]
  },
})
