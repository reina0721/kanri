import { copyTextToClipboard } from '@/lib/clipboard'
import { NodeViewContent, NodeViewWrapper, type NodeViewProps } from '@tiptap/react'
import { Check, Copy, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

const CODE_LANGUAGES = [
  '',
  'plaintext',
  'typescript',
  'javascript',
  'go',
  'python',
  'rust',
  'java',
  'sql',
  'bash',
  'json',
  'yaml',
  'toml',
  'html',
  'css',
  'xml',
  'diff',
  'markdown',
  'mermaid',
] as const

export function CodeBlockNodeView({
  node,
  updateAttributes,
  deleteNode,
  editor,
  getPos,
}: NodeViewProps) {
  const { t } = useTranslation('editor')
  const language = String(node.attrs.language ?? '')
  const [copied, setCopied] = useState(false)

  const handleLanguageChange = (nextLang: string) => {
    if (nextLang === 'mermaid') {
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

  const handleCopy = async () => {
    const ok = await copyTextToClipboard(node.textContent)
    if (ok) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    }
  }

  return (
    <NodeViewWrapper
      className="group/code relative my-4 overflow-hidden rounded-xl border border-border/70 bg-muted/40"
      data-testid="wysiwyg-code-block"
    >
      <div
        contentEditable={false}
        className="flex items-center justify-between gap-2 border-b border-border/60 bg-muted/40 px-3 py-1.5 text-xs select-none"
      >
        <select
          value={language}
          onChange={(e) => handleLanguageChange(e.target.value)}
          aria-label={t('codeBlock.languageLabel')}
          className="h-6 rounded border border-border/60 bg-background px-1.5 font-mono text-[11px] text-foreground focus:outline-none focus:ring-1 focus:ring-primary"
          data-testid="wysiwyg-code-lang-select"
        >
          {CODE_LANGUAGES.map((lang) => (
            <option key={lang || 'auto'} value={lang}>
              {lang || t('codeBlock.autoLanguage')}
            </option>
          ))}
        </select>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => void handleCopy()}
            className="inline-flex h-6 items-center gap-1 rounded px-2 text-[11px] text-muted-foreground transition-colors hover:bg-background hover:text-foreground"
            aria-label={t('codeBlock.copy')}
          >
            {copied ? <Check className="size-3 text-emerald-600" /> : <Copy className="size-3" />}
            <span>{copied ? t('codeBlock.copied') : t('codeBlock.copy')}</span>
          </button>
          <button
            type="button"
            onClick={() => deleteNode()}
            className="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground transition-colors hover:bg-destructive/10 hover:text-destructive"
            aria-label={t('blockHandle.delete')}
          >
            <Trash2 className="size-3" />
          </button>
        </div>
      </div>

      <pre className="m-0 overflow-x-auto bg-transparent p-3.5 font-mono text-xs leading-relaxed">
        <NodeViewContent as="div" className="code-block-content" />
      </pre>
    </NodeViewWrapper>
  )
}
