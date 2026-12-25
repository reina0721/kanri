import { TooltipWrapper } from '@/components/TooltipWrapper'
import { Button } from '@kanri/design-system/office'
import { useWatermarkProtection } from '@/components/watermarkProtectionContext'
import { cn } from '@/lib/utils'
import { Check, Copy, WrapText } from 'lucide-react'
import {
  ClassAttributes,
  HTMLAttributes,
  ReactNode,
  isValidElement,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { splitHighlightedLines } from './splitHighlightedLines'
import { readTextContent, useCodeCopy } from './useCodeCopy'

type CodeElementProps = {
  className?: string
  children?: ReactNode
  'data-line-numbers'?: string | boolean
}

const LANGUAGE_DISPLAY_NAMES: Record<string, string> = {
  ts: 'TypeScript',
  tsx: 'TSX',
  typescript: 'TypeScript',
  js: 'JavaScript',
  jsx: 'JSX',
  javascript: 'JavaScript',
  go: 'Go',
  golang: 'Go',
  py: 'Python',
  python: 'Python',
  rs: 'Rust',
  rust: 'Rust',
  java: 'Java',
  sh: 'Shell',
  bash: 'Bash',
  zsh: 'Zsh',
  shell: 'Shell',
  powershell: 'PowerShell',
  ps1: 'PowerShell',
  sql: 'SQL',
  json: 'JSON',
  yaml: 'YAML',
  yml: 'YAML',
  toml: 'TOML',
  xml: 'XML',
  html: 'HTML',
  css: 'CSS',
  scss: 'SCSS',
  md: 'Markdown',
  markdown: 'Markdown',
  dockerfile: 'Dockerfile',
  docker: 'Dockerfile',
  c: 'C',
  cpp: 'C++',
  csharp: 'C#',
  cs: 'C#',
  php: 'PHP',
  ruby: 'Ruby',
  rb: 'Ruby',
  swift: 'Swift',
  kotlin: 'Kotlin',
  diff: 'Diff',
  plaintext: 'Plain Text',
  text: 'Plain Text',
}

function hasLineNumbers(props: CodeElementProps): boolean {
  const flag = props['data-line-numbers']
  if (flag === true || flag === 'true' || flag === '') {
    return true
  }
  return (props.className ?? '').split(/\s+/).some((cls) => cls.endsWith('='))
}

function extractLanguageLabel(className: string): string {
  for (const token of className.split(/\s+/)) {
    if (token.startsWith('language-')) {
      const raw = token.slice('language-'.length).replace(/=+$/, '').toLowerCase()
      if (!raw) continue
      return LANGUAGE_DISPLAY_NAMES[raw] ?? raw.toUpperCase()
    }
  }
  return 'Code'
}

export default function MarkdownCodeBlock(
  props: ClassAttributes<HTMLPreElement> &
    HTMLAttributes<HTMLPreElement> & { children?: ReactNode; node?: unknown },
) {
  const { t } = useTranslation('viewer')
  const { disableDownload } = useWatermarkProtection()
  const { children, node, ...preProps } = props
  void node
  const [wrapped, setWrapped] = useState(false)
  const child = Array.isArray(children) ? children[0] : children
  const childIsCodeElement = isValidElement<CodeElementProps>(child)
  const className = childIsCodeElement ? (child.props.className ?? '') : ''
  const code = childIsCodeElement ? readTextContent(child.props.children) : ''
  const { copied, copyCode } = useCodeCopy(code)

  if (!childIsCodeElement) {
    return <pre {...preProps}>{children}</pre>
  }

  const showLineNumbers = hasLineNumbers(child.props)
  const isCodeBlock = className.includes('language-') || code.includes('\n')
  if (!isCodeBlock) {
    return <pre {...preProps}>{children}</pre>
  }

  const langLabel = extractLanguageLabel(className)
  const highlightedChildren = child.props.children
  const lines = showLineNumbers
    ? splitHighlightedLines(highlightedChildren)
    : null

  return (
    <div
      className={cn(
        'markdown-code-block',
        showLineNumbers && 'markdown-code-block--line-numbers',
        wrapped && 'markdown-code-block--wrapped',
      )}
    >
      <div className="markdown-code-block__header">
        <span className="markdown-code-block__lang">{langLabel}</span>
        <div className="markdown-code-block__toolbar">
          <TooltipWrapper label={t('codeBlock.wrapTooltip', { defaultValue: 'Toggle word wrap' })}>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className={cn(
                'markdown-code-block__header-btn',
                wrapped && 'bg-foreground/10 text-foreground',
              )}
              onClick={() => setWrapped((v) => !v)}
              aria-pressed={wrapped}
              aria-label={t('codeBlock.wrapTooltip', { defaultValue: 'Toggle word wrap' })}
            >
              <WrapText className="size-3.5" />
            </Button>
          </TooltipWrapper>
          {!disableDownload && (
            <TooltipWrapper
              label={copied ? t('codeBlock.copiedTooltip') : t('codeBlock.copyTooltip')}
            >
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="markdown-code-block__copy-inline"
                onClick={copyCode}
                aria-label={
                  copied ? t('codeBlock.copiedAriaLabel') : t('codeBlock.copyAriaLabel')
                }
                data-testid="markdown-code-copy-button"
              >
                {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
                <span>
                  {copied
                    ? t('codeBlock.copiedShort', { defaultValue: 'Copied' })
                    : t('codeBlock.copyShort', { defaultValue: 'Copy' })}
                </span>
              </Button>
            </TooltipWrapper>
          )}
        </div>
      </div>
      <pre
        {...preProps}
        className={`custom-scrollbar ${preProps.className ?? ''}`.trim()}
      >
        {showLineNumbers && lines ? (
          <code className={className} data-line-numbers="true">
            <span className="markdown-code-block__lines">
              {lines.map((line, index) => (
                <span
                  key={`code-line-${index + 1}`}
                  className="markdown-code-block__line"
                >
                  <span
                    className="markdown-code-block__line-number"
                    aria-hidden="true"
                  >
                    {index + 1}
                  </span>
                  <span className="markdown-code-block__line-content">
                    {line.length > 0 ? line : '\n'}
                  </span>
                </span>
              ))}
            </span>
          </code>
        ) : (
          children
        )}
      </pre>
    </div>
  )
}
