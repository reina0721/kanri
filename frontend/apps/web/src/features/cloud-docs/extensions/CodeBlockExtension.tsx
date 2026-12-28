'use client'

import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight'
import { NodeViewContent, NodeViewWrapper, ReactNodeViewRenderer, type NodeViewProps } from '@tiptap/react'
import { Check, Copy, Trash2, WrapText } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { cn, copyTextToClipboard } from '@/lib/utils'
import { lowlightInstance } from './lowlight'

const CODE_LANGUAGES = [
  '',
  'plaintext',
  'typescript',
  'javascript',
  'go',
  'python',
  'rust',
  'java',
  'c',
  'cpp',
  'sql',
  'bash',
  'json',
  'yaml',
  'html',
  'css',
  'xml',
  'diff',
  'markdown',
  'mermaid',
] as const

function CodeBlockNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  getPos,
}: NodeViewProps) {
  const { t } = useTranslation('kanri')
  const language = String(node.attrs.language ?? '')
  const [wrapped, setWrapped] = useState(false)
  const [copied, setCopied] = useState(false)
  const editable = editor.isEditable

  const handleLanguageChange = (nextLang: string) => {
    if (nextLang === 'mermaid' && editable) {
      const pos = typeof getPos === 'function' ? getPos() : undefined
      if (typeof pos === 'number') {
        const text = node.textContent
        editor
          .chain()
          .focus()
          .deleteRange({ from: pos, to: pos + node.nodeSize })
          .insertContentAt(pos, {
            type: 'mermaidBlock',
            attrs: { code: text || 'flowchart TD\n  A[Start] --> B[End]' },
          })
          .run()
        return
      }
    }
    updateAttributes({ language: nextLang || null })
  }

  const handleCopy = () => {
    copyTextToClipboard(node.textContent)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }

  return (
    <NodeViewWrapper
      className="group/code relative my-4 overflow-hidden rounded-xl border border-border/75 bg-muted/35"
      data-testid="cloud-doc-code-block"
    >
      <div
        contentEditable={false}
        className="flex items-center justify-between gap-2 border-b border-border/60 bg-muted/40 px-3 py-1.5 text-xs select-none"
      >
        {editable ? (
          <select
            value={language}
            onChange={(e) => handleLanguageChange(e.target.value)}
            aria-label={t('cloudDocs.blocks.codeLang')}
            className="h-6 rounded border border-border/60 bg-background px-1.5 font-mono text-[11px] text-foreground focus:outline-none focus:ring-1 focus:ring-primary"
          >
            {CODE_LANGUAGES.map((lang) => (
              <option key={lang || 'auto'} value={lang}>
                {lang || t('cloudDocs.blocks.codePlain')}
              </option>
            ))}
          </select>
        ) : (
          <span className="font-mono text-[11px] text-muted-foreground">
            {language || t('cloudDocs.blocks.codePlain')}
          </span>
        )}

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setWrapped((w) => !w)}
            aria-pressed={wrapped}
            className={cn(
              'inline-flex h-6 items-center gap-1 rounded px-2 text-[11px] transition-colors',
              wrapped
                ? 'bg-primary/12 text-primary'
                : 'text-muted-foreground hover:bg-background hover:text-foreground',
            )}
          >
            <WrapText className="size-3" />
            <span className="hidden sm:inline">{t('cloudDocs.blocks.codeWrap')}</span>
          </button>

          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex h-6 items-center gap-1 rounded px-2 text-[11px] text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
            aria-label={t('cloudDocs.blocks.codeCopy')}
          >
            {copied ? (
              <Check className="size-3 text-emerald-600" />
            ) : (
              <Copy className="size-3" />
            )}
            <span>{copied ? t('cloudDocs.blocks.codeCopied') : t('cloudDocs.blocks.codeCopy')}</span>
          </button>

          {editable && (
            <button
              type="button"
              onClick={() => deleteNode()}
              className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive"
              aria-label={t('cloudDocs.blocks.deleteBlock')}
            >
              <Trash2 className="size-3" />
            </button>
          )}
        </div>
      </div>

      <pre
        className={cn(
          'm-0 overflow-x-auto bg-transparent p-3.5 font-mono text-[13px] leading-relaxed',
          wrapped && 'whitespace-pre-wrap break-words',
        )}
      >
        <NodeViewContent as="div" />
      </pre>
    </NodeViewWrapper>
  )
}

export const KanriCodeBlockExtension = CodeBlockLowlight.extend({
  addNodeView() {
    return ReactNodeViewRenderer(CodeBlockNodeView)
  },
}).configure({
  lowlight: lowlightInstance,
})
