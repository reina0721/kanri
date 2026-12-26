import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CodeBlockCard, PaywallGateCard } from './EditorialBlocks.tsx'
import { EditorialCardSubAction, EditorialPostCard } from './EditorialPostCard.tsx'
import { MathFormulaView } from './MathFormulaView.tsx'
import { MermaidDiagramView } from './MermaidDiagramView.tsx'
import { RichDocumentRenderer } from './RichDocumentRenderer.tsx'
import {
  extractRichDocumentToc,
  parseMarkdownToBlocks,
  serializeBlocksToMarkdown,
} from './markdown-codec.ts'

afterEach(() => {
  cleanup()
})

describe('Family 8 Editorial & Rich-Document Primitives', () => {
  it('protects inline and display LaTeX underscores/asterisks and preserves persistent blockIds across AST <-> Markdown round-trips', () => {
    const rawMd = [
      '## 一、时钟漂移推导',
      '',
      '在 120Hz 循环里测量 $t_{audio} = a_1 * x_i + b_0$ 不会将下标误解析为斜体。',
      '',
      '$$',
      '\\hat{y}_i = \\frac{\\sum_{k=1}^{N}(x_k - \\bar{x})(y_k - \\bar{y})}{\\sum_{k=1}^{N}(x_k - \\bar{x})^2}',
      '$$',
      '',
      '> [!IMPORTANT] 单调时钟约束',
      '> 谱面时间轴禁止倒退。',
      '',
      '```go file="clock.go" {2-3}',
      'func Sync() float64 {',
      '  slope := 1.001',
      '  return slope',
      '}',
      '```',
      '',
      '<!-- dokidoki:paywall -->',
      '',
      '::embed[video]{id="chiptune-odyssey" start="90"}',
    ].join('\n')

    const parsed1 = parseMarkdownToBlocks(rawMd)
    expect(parsed1.map(b => b.type)).toEqual([
      'heading',
      'paragraph',
      'math_block',
      'callout',
      'code',
      'paywall_divider',
      'embed',
    ])
    expect(parsed1[1]?.text).toContain('$t_{audio} = a_1 * x_i + b_0$')
    expect(parsed1[2]?.text).toContain('\\sum_{k=1}^{N}')
    expect(parsed1[4]?.filename).toBe('clock.go')
    expect(parsed1[4]?.highlightLines).toBe('2-3')
    expect(parsed1[6]?.embedKind).toBe('video')
    expect(parsed1[6]?.startSeconds).toBe(90)

    const serialized = serializeBlocksToMarkdown(parsed1)
    const parsed2 = parseMarkdownToBlocks(serialized, parsed1)
    expect(parsed2.map(b => b.id)).toEqual(parsed1.map(b => b.id))

    const toc = extractRichDocumentToc(parsed2)
    expect(toc).toHaveLength(1)
    expect(toc[0]?.text).toBe('一、时钟漂移推导')
  })

  it('renders native MathML without dangerouslySetInnerHTML and scriptless Mermaid SVG diagrams', () => {
    render(
      <div>
        <MathFormulaView
          displayMode
          latex={'\\hat{t} = \\frac{a_1 + b_2}{\\sqrt{N}}'}
          testId="unit-math"
        />
        <MermaidDiagramView
          code={'flowchart LR\n  A["采集"] --> B["滤波"]'}
          testId="unit-mermaid"
        />
        <CodeBlockCard
          language="go"
          filename="sync.go"
          highlightLines="2"
          code={'line1\nline2\nline3'}
          testId="unit-code"
        />
      </div>,
    )

    const mathRoot = screen.getByTestId('unit-math')
    expect(mathRoot.querySelector('math')).not.toBeNull()
    expect(mathRoot.querySelector('mfrac')).not.toBeNull()
    expect(mathRoot.querySelector('msqrt')).not.toBeNull()

    const mermaidRoot = screen.getByTestId('unit-mermaid')
    const svg = mermaidRoot.querySelector('svg')
    expect(svg).not.toBeNull()
    expect(mermaidRoot.textContent).toContain('采集')
    expect(mermaidRoot.textContent).toContain('滤波')

    const codeRoot = screen.getByTestId('unit-code')
    const highlightedLines = codeRoot.querySelectorAll('[data-highlighted="true"]')
    expect(highlightedLines).toHaveLength(1)
  })

  it('keeps EditorialPostCard WAI-ARIA flat (zero outer role="button") and isolates sub-actions', () => {
    const onPrimary = vi.fn()
    const onCircle = vi.fn()
    const onAuthor = vi.fn()

    render(
      <EditorialPostCard
        testId="unit-editorial-card"
        title="无封面公式讨论帖"
        publicCode="cv10042"
        hasMath
        hasCode
        onClick={onPrimary}
        circleNode={
          <EditorialCardSubAction testId="unit-circle-pill" onClick={onCircle}>
            Godot 工坊
          </EditorialCardSubAction>
        }
        authorNode={
          <EditorialCardSubAction testId="unit-author-pill" onClick={onAuthor}>
            PixelHarbor
          </EditorialCardSubAction>
        }
      />,
    )

    const card = screen.getByTestId('unit-editorial-card')
    expect(card.tagName).toBe('ARTICLE')
    expect(card.getAttribute('role')).toBeNull()

    fireEvent.click(screen.getByTestId('unit-circle-pill'))
    expect(onCircle).toHaveBeenCalledTimes(1)
    expect(onPrimary).not.toHaveBeenCalled()

    fireEvent.click(screen.getByTestId('unit-author-pill'))
    expect(onAuthor).toHaveBeenCalledTimes(1)
    expect(onPrimary).not.toHaveBeenCalled()
  })

  it('renders block-anchored margin annotation triggers and password PaywallGateCard unlock flow', async () => {
    const onAnnot = vi.fn()
    const onUnlock = vi.fn(async (pwd: string) => pwd === 'dokidoki')

    render(
      <div>
        <RichDocumentRenderer
          blocks={[
            { id: 'blk-p1', type: 'paragraph', text: '行内公式 $x_1^2$ 与 `code` 测试' },
          ]}
          annotationCounts={{ 'blk-p1': 2 }}
          onOpenBlockAnnotations={onAnnot}
        />
        <PaywallGateCard
          gate={{
            locked: true,
            gateKind: 'password',
            previewBlockCount: 1,
            hiddenBlockCount: 3,
            hiddenWordCount: 800,
            hiddenAttachmentCount: 1,
          }}
          onUnlockPassword={onUnlock}
          testId="unit-gate"
        />
      </div>,
    )

    fireEvent.click(screen.getByTestId('block-annot-btn-blk-p1'))
    expect(onAnnot).toHaveBeenCalledTimes(1)

    const pwdInput = screen.getByTestId('unit-gate-password-input')
    fireEvent.change(pwdInput, { target: { value: 'dokidoki' } })
    fireEvent.click(screen.getByTestId('unit-gate-password-submit'))
    expect(onUnlock).toHaveBeenCalledWith('dokidoki')
  })
})
