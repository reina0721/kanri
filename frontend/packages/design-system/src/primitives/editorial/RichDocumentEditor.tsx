import {
  ArrowDown,
  ArrowUp,
  Bold,
  Code2,
  Columns2,
  Copy,
  EyeOff,
  FileCode2,
  FileText,
  Heading2,
  Image as ImageIcon,
  Info,
  Italic,
  Layers,
  List,
  Lock,
  Minus,
  Paperclip,
  Plus,
  Quote,
  Smile,
  Sparkles,
  Strikethrough,
  Table,
  Trash2,
} from 'lucide-react'
import { useCallback, useMemo, useRef, useState, type ReactNode } from 'react'
import { createLazyPreloadable } from '../../motion/async-timing.ts'
import { Button } from '../actions/Button.tsx'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { MorphSwap } from '../choreography/MorphSwap.tsx'
import { useImeGuard } from '../control-contract.ts'
import { Badge } from '../display/Badge.tsx'
import { Textarea } from '../forms/Textarea.tsx'
import { TextField } from '../forms/TextField.tsx'
import { PillSwitcher } from '../navigation/PillSwitcher.tsx'
import { Segmented } from '../navigation/Segmented.tsx'
import { EmojiKaomojiPicker } from '../overlays/EmojiKaomojiPicker.tsx'
import { Popover } from '../overlays/Popover.tsx'
import { Checkbox } from '../selection/Checkbox.tsx'
import { Select, type SelectOption } from '../selection/Select.tsx'
import { Switch } from '../selection/Switch.tsx'
import { MathFormulaView } from './MathFormulaView.tsx'
import { MermaidDiagramView } from './MermaidDiagramView.tsx'
import { RichDocumentRenderer } from './RichDocumentRenderer.tsx'
import {
  allocateRichBlockId,
  createDefaultRichBlock,
  parseMarkdownToBlocks,
  serializeBlocksToMarkdown,
} from './markdown-codec.ts'
import type {
  RichDocumentAttachmentItem,
  RichDocumentBlock,
  RichDocumentBlockType,
  RichDocumentCalloutKind,
  RichDocumentEmbedCard,
  RichDocumentEmbedKind,
  RichDocumentListKind,
} from './types.ts'

export type RichEditorMode = 'ast' | 'markdown'

interface SlashBlockCommand {
  readonly type: RichDocumentBlockType
  readonly label: string
  readonly hint: string
  readonly icon: ReactNode
}

const SLASH_BLOCK_COMMANDS: readonly SlashBlockCommand[] = [
  { type: 'paragraph', label: '正文段落', hint: '支持行内 LaTeX、黑幕与微排版', icon: <FileText size={15} /> },
  { type: 'heading', label: '章节标题', hint: 'H1–H4 自动生成悬浮目录锚点', icon: <Heading2 size={15} /> },
  { type: 'code', label: '代码块', hint: '语言、文件名与高亮行区间', icon: <FileCode2 size={15} /> },
  { type: 'math_block', label: 'LaTeX 公式块', hint: '原生 MathML 排版与源码保护', icon: <Sparkles size={15} /> },
  { type: 'callout', label: '五级提示块', hint: '说明 / 技巧 / 重点 / 注意 / 警示', icon: <Info size={15} /> },
  { type: 'details', label: '折叠 / 剧透块', hint: '支持可选剧透折叠保护', icon: <EyeOff size={15} /> },
  { type: 'mermaid', label: 'Mermaid 架构图', hint: '沙盒无脚本 SVG 流程图与时序图', icon: <Layers size={15} /> },
  { type: 'table', label: 'GFM 数据表格', hint: '可视化行列增删编辑', icon: <Table size={15} /> },
  { type: 'list', label: '列表 / 任务清单', hint: '无序、有序与可勾选清单', icon: <List size={15} /> },
  { type: 'quote', label: '引文摘录', hint: '支持署名出处', icon: <Quote size={15} /> },
  { type: 'image', label: '插图 / 多图画廊', hint: '单图或 1..12 图并排画廊', icon: <ImageIcon size={15} /> },
  { type: 'embed', label: '社区内嵌卡片', hint: '视频空降秒数、投票、圈子等 13 类', icon: <Sparkles size={15} /> },
  { type: 'attachment', label: '受控附件引用', hint: '引用已校验的 PDF / 压缩包 / 源码包', icon: <Paperclip size={15} /> },
  { type: 'paywall_divider', label: '试读分界线', hint: '服务端物理截断试读边界（限 1 处）', icon: <Lock size={15} /> },
  { type: 'footnote_def', label: '学术脚注定义', hint: '对应正文 [^id] 引用角标', icon: <FileText size={15} /> },
  { type: 'divider', label: '章节分隔符', hint: '留白呼吸分隔', icon: <Minus size={15} /> },
]

const CODE_LANGUAGE_OPTIONS: readonly SelectOption[] = [
  { value: 'go', label: 'Go' },
  { value: 'typescript', label: 'TypeScript' },
  { value: 'tsx', label: 'TSX / React' },
  { value: 'rust', label: 'Rust' },
  { value: 'python', label: 'Python' },
  { value: 'glsl', label: 'GLSL / Shader' },
  { value: 'sql', label: 'SQL' },
  { value: 'json', label: 'JSON' },
  { value: 'yaml', label: 'YAML' },
  { value: 'bash', label: 'Shell' },
  { value: 'text', label: 'Plain Text' },
]

const CALLOUT_KIND_OPTIONS: readonly SelectOption[] = [
  { value: 'note', label: '说明 (Note)' },
  { value: 'tip', label: '技巧 (Tip)' },
  { value: 'important', label: '重点 (Important)' },
  { value: 'warning', label: '注意 (Warning)' },
  { value: 'caution', label: '警示 (Caution)' },
]

const EMBED_KIND_OPTIONS: readonly SelectOption[] = [
  { value: 'video', label: '视频舞台（支持空降秒数）' },
  { value: 'article', label: '专栏文章 (cv / DA1)' },
  { value: 'circle', label: '同好圈子' },
  { value: 'anthology', label: '连载文集' },
  { value: 'moment', label: '社区动态' },
  { value: 'visual_work', label: '插画图集' },
  { value: 'poll', label: '互动投票' },
  { value: 'debate', label: '正反辩论' },
  { value: 'form', label: '征集表单' },
  { value: 'question', label: '社区问答' },
  { value: 'answer', label: '精选回答' },
  { value: 'entry', label: '百科词条' },
  { value: 'collection', label: '收藏合集' },
]

const BLOCK_TYPE_LABELS: Readonly<Record<RichDocumentBlockType, string>> = {
  heading: '标题',
  paragraph: '段落',
  code: '代码',
  math_block: 'LaTeX',
  quote: '引用',
  list: '列表',
  callout: '提示块',
  details: '折叠块',
  table: '表格',
  mermaid: 'Mermaid',
  image: '图集',
  embed: '内嵌卡片',
  attachment: '附件卡',
  footnote_def: '脚注',
  paywall_divider: '试读分界',
  divider: '分隔线',
}

export interface RichDocumentEditorProps {
  readonly mode: RichEditorMode
  readonly onModeChange: (nextMode: RichEditorMode) => void
  readonly blocks: readonly RichDocumentBlock[]
  readonly markdown: string
  readonly onChange: (payload: {
    readonly blocks: readonly RichDocumentBlock[]
    readonly markdown: string
    readonly format: RichEditorMode
  }) => void
  readonly attachments?: readonly RichDocumentAttachmentItem[]
  readonly embeddedCards?: readonly RichDocumentEmbedCard[]
  readonly onRequestImageUpload?: () => Promise<string | null>
  readonly disabled?: boolean
  readonly placeholder?: string
  readonly astModeLabel?: string
  readonly markdownModeLabel?: string
  readonly splitPreviewLabel?: string
  readonly insertBlockLabel?: string
  readonly testId?: string
}

/**
 * Dual-Mode Rich Document Workbench (**Visual Block AST ⇄ Extended GFM Markdown**):
 * - Zero-loss bidirectional conversion preserving persistent `blockId` anchors and pre-parse
 *   LaTeX math protection (`$inline$` & `$$display$$`).
 * - `/`-Slash `.dkf-acrylic` block command menu, inline formatting bar, live MathML & scriptless
 *   Mermaid SVG previews, interactive GFM table & checklist editors, and CJK IME `!isComposing` guard.
 */
export function RichDocumentEditor({
  mode,
  onModeChange,
  blocks,
  markdown,
  onChange,
  attachments = [],
  embeddedCards = [],
  onRequestImageUpload,
  disabled = false,
  placeholder = '输入正文内容，或在空行输入 / 唤起富文档块菜单⋯⋯',
  astModeLabel = '结构化块编辑',
  markdownModeLabel = 'GFM Markdown 源码',
  splitPreviewLabel = '实时双栏预览',
  insertBlockLabel = '插入富文档块',
  testId = 'rich-document-editor',
}: RichDocumentEditorProps) {
  const ime = useImeGuard()
  const mdTextareaRef = useRef<HTMLTextAreaElement | null>(null)
  const [splitPreview, setSplitPreview] = useState(true)
  const [slashPopoverOpen, setSlashPopoverOpen] = useState(false)
  const [slashInsertAfterIdx, setSlashInsertAfterIdx] = useState<number>(-1)
  const [activeBlockIdx, setActiveBlockIdx] = useState<number>(0)

  const ensuredBlocks = useMemo<readonly RichDocumentBlock[]>(() => {
    if (blocks.length > 0) {
      return blocks.map(b => (b.id ? b : { ...b, id: allocateRichBlockId() }))
    }
    if (markdown.trim()) {
      return parseMarkdownToBlocks(markdown)
    }
    return [createDefaultRichBlock('paragraph')]
  }, [blocks, markdown])

  const hasPaywallDivider = useMemo(
    () => ensuredBlocks.some(b => b.type === 'paywall_divider'),
    [ensuredBlocks],
  )

  const commitBlocks = useCallback(
    (nextBlocks: readonly RichDocumentBlock[]) => {
      const normalized =
        nextBlocks.length > 0
          ? nextBlocks.map(b => (b.id ? b : { ...b, id: allocateRichBlockId() }))
          : [createDefaultRichBlock('paragraph')]
      const nextMd = serializeBlocksToMarkdown(normalized)
      onChange({
        blocks: normalized,
        markdown: nextMd,
        format: mode,
      })
    },
    [mode, onChange],
  )

  const commitMarkdown = useCallback(
    (nextMarkdown: string) => {
      const parsedBlocks = parseMarkdownToBlocks(nextMarkdown, ensuredBlocks)
      onChange({
        blocks: parsedBlocks,
        markdown: nextMarkdown,
        format: 'markdown',
      })
    },
    [ensuredBlocks, onChange],
  )

  const handleModeSwitch = (nextMode: RichEditorMode) => {
    if (nextMode === mode) return
    if (nextMode === 'markdown') {
      const syncedMd = serializeBlocksToMarkdown(ensuredBlocks)
      onModeChange('markdown')
      onChange({
        blocks: ensuredBlocks,
        markdown: syncedMd,
        format: 'markdown',
      })
    } else {
      const parsed = parseMarkdownToBlocks(markdown, ensuredBlocks)
      const safeBlocks = parsed.length > 0 ? parsed : [createDefaultRichBlock('paragraph')]
      onModeChange('ast')
      onChange({
        blocks: safeBlocks,
        markdown: serializeBlocksToMarkdown(safeBlocks),
        format: 'ast',
      })
    }
  }

  const updateBlockAt = (idx: number, patch: Partial<RichDocumentBlock>) => {
    const next = ensuredBlocks.map((b, i) => (i === idx ? { ...b, ...patch } : b))
    commitBlocks(next)
  }

  const insertBlockAfter = (afterIdx: number, type: RichDocumentBlockType) => {
    if (type === 'paywall_divider' && hasPaywallDivider) return
    const created = createDefaultRichBlock(type)
    const next = [...ensuredBlocks]
    const current = next[afterIdx]
    // Replace an empty slash-triggered paragraph cleanly in place
    if (
      current &&
      current.type === 'paragraph' &&
      (!(current.text ?? '').trim() || (current.text ?? '').trim() === '/')
    ) {
      next[afterIdx] = { ...created, id: current.id || created.id }
      commitBlocks(next)
      setActiveBlockIdx(afterIdx)
      return
    }
    const targetPos = afterIdx < 0 ? next.length : afterIdx + 1
    next.splice(targetPos, 0, created)
    commitBlocks(next)
    setActiveBlockIdx(targetPos)
  }

  const moveBlock = (idx: number, delta: -1 | 1) => {
    const target = idx + delta
    if (target < 0 || target >= ensuredBlocks.length) return
    const next = [...ensuredBlocks]
    const [item] = next.splice(idx, 1)
    if (!item) return
    next.splice(target, 0, item)
    commitBlocks(next)
    setActiveBlockIdx(target)
  }

  const duplicateBlock = (idx: number) => {
    const src = ensuredBlocks[idx]
    if (!src || src.type === 'paywall_divider') return
    const copy: RichDocumentBlock = { ...src, id: allocateRichBlockId() }
    const next = [...ensuredBlocks]
    next.splice(idx + 1, 0, copy)
    commitBlocks(next)
    setActiveBlockIdx(idx + 1)
  }

  const removeBlock = (idx: number) => {
    if (ensuredBlocks.length <= 1) {
      commitBlocks([createDefaultRichBlock('paragraph')])
      setActiveBlockIdx(0)
      return
    }
    const next = ensuredBlocks.filter((_, i) => i !== idx)
    commitBlocks(next)
    setActiveBlockIdx(Math.max(0, idx - 1))
  }

  const applyInlineToken = (before: string, after: string, sample: string) => {
    if (mode === 'markdown') {
      const el = mdTextareaRef.current
      if (!el) {
        commitMarkdown(`${markdown}${before}${sample}${after}`)
        return
      }
      const start = el.selectionStart ?? markdown.length
      const end = el.selectionEnd ?? markdown.length
      const selected = markdown.slice(start, end) || sample
      const next = `${markdown.slice(0, start)}${before}${selected}${after}${markdown.slice(end)}`
      commitMarkdown(next)
      requestAnimationFrame(() => {
        el.focus()
        el.setSelectionRange(start + before.length, start + before.length + selected.length)
      })
      return
    }

    const blk = ensuredBlocks[activeBlockIdx]
    if (!blk) return
    const curText = blk.text ?? ''
    updateBlockAt(activeBlockIdx, { text: `${curText}${before}${sample}${after}` })
  }

  const attachmentOptions = useMemo<readonly SelectOption[]>(
    () =>
      attachments.map(a => ({
        value: a.attachmentId,
        label: `${a.filename} (${a.mimeType})`,
      })),
    [attachments],
  )

  return (
    <div className="dkf-rich-editor" data-testid={testId} data-mode={mode}>
      {/* Top Dual-Mode Switcher & Formatting Bar */}
      <div className="dkf-rich-editor__toolbar">
        <div className="dkf-rich-editor__mode-wrap">
          <Segmented<RichEditorMode>
            size="sm"
            ariaLabel="Rich document editor mode"
            value={mode}
            onValueChange={handleModeSwitch}
            disabled={disabled}
            testId={`${testId}-mode-segmented`}
            options={[
              { id: 'ast', label: astModeLabel, icon: <Layers size={14} /> },
              { id: 'markdown', label: markdownModeLabel, icon: <Code2 size={14} /> },
            ]}
          />

          <MorphSwap stateKey={mode}>
            <Badge tone="soft">{mode === 'ast' ? `${ensuredBlocks.length} blocks` : 'Extended GFM + LaTeX'}</Badge>
          </MorphSwap>
        </div>

        <div className="dkf-rich-editor__actions">
          <SoftIconButton
            size="sm"
            label="加粗"
            disabled={disabled}
            testId={`${testId}-fmt-bold`}
            onClick={() => applyInlineToken('**', '**', '重点内容')}
          >
            <Bold size={14} />
          </SoftIconButton>
          <SoftIconButton
            size="sm"
            label="斜体"
            disabled={disabled}
            testId={`${testId}-fmt-italic`}
            onClick={() => applyInlineToken('*', '*', '强调文本')}
          >
            <Italic size={14} />
          </SoftIconButton>
          <SoftIconButton
            size="sm"
            label="删除线"
            disabled={disabled}
            onClick={() => applyInlineToken('~~', '~~', '修订文本')}
          >
            <Strikethrough size={14} />
          </SoftIconButton>
          <SoftIconButton
            size="sm"
            label="行内代码"
            disabled={disabled}
            onClick={() => applyInlineToken('`', '`', 'identifier')}
          >
            <Code2 size={14} />
          </SoftIconButton>
          <SoftIconButton
            size="sm"
            label="行内 LaTeX 公式"
            disabled={disabled}
            testId={`${testId}-fmt-math`}
            onClick={() => applyInlineToken('$', '$', 'E = mc^2')}
          >
            <Sparkles size={14} />
          </SoftIconButton>
          <SoftIconButton
            size="sm"
            label="剧透黑幕"
            disabled={disabled}
            onClick={() => applyInlineToken('||', '||', '隐藏剧透')}
          >
            <EyeOff size={14} />
          </SoftIconButton>
          <EmojiKaomojiPicker
            onSelect={tok => applyInlineToken('', '', tok)}
            trigger={
              <SoftIconButton size="sm" label="颜文字与表情" disabled={disabled}>
                <Smile size={14} />
              </SoftIconButton>
            }
          />

          {mode === 'ast' ? (
            <Popover
              open={slashPopoverOpen}
              onOpenChange={setSlashPopoverOpen}
              align="end"
              testId={`${testId}-slash-popover`}
              trigger={
                <Button
                  size="sm"
                  variant="secondary"
                  shape="capsule"
                  disabled={disabled}
                  leadingIcon={<Plus size={14} />}
                  testId={`${testId}-insert-block-btn`}
                  onClick={() => {
                    setSlashInsertAfterIdx(activeBlockIdx)
                  }}
                >
                  {insertBlockLabel}
                </Button>
              }
            >
              <div className="dkf-slash-menu" data-testid={`${testId}-slash-menu`}>
                {SLASH_BLOCK_COMMANDS.map(cmd => {
                  const cmdDisabled =
                    disabled || (cmd.type === 'paywall_divider' && hasPaywallDivider)
                  return (
                    <Button
                      key={cmd.type}
                      size="sm"
                      variant="tertiary"
                      disabled={cmdDisabled}
                      className="dkf-slash-menu__item"
                      testId={`${testId}-slash-${cmd.type}`}
                      onClick={() => {
                        insertBlockAfter(
                          slashInsertAfterIdx >= 0 ? slashInsertAfterIdx : ensuredBlocks.length - 1,
                          cmd.type,
                        )
                        setSlashPopoverOpen(false)
                      }}
                    >
                      <span className="dkf-slash-menu__icon">{cmd.icon}</span>
                      <span className="dkf-slash-menu__copy">
                        <span className="dkf-slash-menu__label">{cmd.label}</span>
                        <span className="dkf-slash-menu__hint">{cmd.hint}</span>
                      </span>
                    </Button>
                  )
                })}
              </div>
            </Popover>
          ) : (
            <span className="dkf-rich-editor__split-toggle">
              <Switch
                size="sm"
                ariaLabel={splitPreviewLabel}
                checked={splitPreview}
                onCheckedChange={setSplitPreview}
                testId={`${testId}-split-preview-switch`}
              />
              <span>
                <Columns2 size={13} aria-hidden="true" /> {splitPreviewLabel}
              </span>
            </span>
          )}
        </div>
      </div>

      {/* Mode 1: Structured Block AST Canvas */}
      {mode === 'ast' ? (
        <div className="dkf-rich-editor__ast-list" data-testid={`${testId}-ast-canvas`}>
          {ensuredBlocks.map((block, idx) => {
            const isSelected = activeBlockIdx === idx
            return (
              <div
                key={block.id || `ast-${idx}`}
                data-testid={`${testId}-block-${idx}`}
                data-block-type={block.type}
                data-active={isSelected ? 'true' : undefined}
                className="dkf-ast-item"
                onFocusCapture={() => setActiveBlockIdx(idx)}
                onClick={() => setActiveBlockIdx(idx)}
              >
                <div className="dkf-ast-item__bar">
                  <div className="dkf-ast-item__meta">
                    <Badge tone={isSelected ? 'soft' : 'neutral'}>
                      {BLOCK_TYPE_LABELS[block.type]}
                    </Badge>
                    {block.id ? (
                      <span className="dkf-ast-item__id dkf-tabular">#{block.id}</span>
                    ) : null}
                  </div>
                  <div className="dkf-ast-item__controls">
                    <SoftIconButton
                      size="xs"
                      label="上移块"
                      disabled={disabled || idx === 0}
                      onClick={() => moveBlock(idx, -1)}
                    >
                      <ArrowUp size={13} />
                    </SoftIconButton>
                    <SoftIconButton
                      size="xs"
                      label="下移块"
                      disabled={disabled || idx === ensuredBlocks.length - 1}
                      onClick={() => moveBlock(idx, 1)}
                    >
                      <ArrowDown size={13} />
                    </SoftIconButton>
                    {block.type !== 'paywall_divider' ? (
                      <SoftIconButton
                        size="xs"
                        label="复制块"
                        disabled={disabled}
                        onClick={() => duplicateBlock(idx)}
                      >
                        <Copy size={13} />
                      </SoftIconButton>
                    ) : null}
                    <SoftIconButton
                      size="xs"
                      label="在下方插入段落"
                      disabled={disabled}
                      onClick={() => insertBlockAfter(idx, 'paragraph')}
                    >
                      <Plus size={13} />
                    </SoftIconButton>
                    <SoftIconButton
                      size="xs"
                      label="删除块"
                      disabled={disabled}
                      onClick={() => removeBlock(idx)}
                    >
                      <Trash2 size={13} />
                    </SoftIconButton>
                  </div>
                </div>

                {/* Per-Block Specialized Editor */}
                {block.type === 'heading' ? (
                  <div className="dkf-ast-item__stack">
                    <PillSwitcher<'1' | '2' | '3' | '4'>
                      size="sm"
                      tone="soft"
                      ariaLabel="标题层级"
                      value={String(Math.max(1, Math.min(4, block.level ?? 2))) as '1' | '2' | '3' | '4'}
                      onValueChange={lvl => updateBlockAt(idx, { level: Number(lvl) })}
                      disabled={disabled}
                      options={[
                        { id: '1', label: 'H1' },
                        { id: '2', label: 'H2' },
                        { id: '3', label: 'H3' },
                        { id: '4', label: 'H4' },
                      ]}
                    />
                    <TextField
                      value={block.text ?? ''}
                      onValueChange={text => updateBlockAt(idx, { text })}
                      placeholder="输入章节标题⋯⋯"
                      disabled={disabled}
                      testId={`${testId}-heading-input-${idx}`}
                    />
                  </div>
                ) : null}

                {block.type === 'paragraph' ? (
                  <Textarea
                    value={block.text ?? ''}
                    onValueChange={val => {
                      updateBlockAt(idx, { text: val })
                      if (val === '/') {
                        setSlashInsertAfterIdx(idx)
                        setSlashPopoverOpen(true)
                      }
                    }}
                    onCompositionEnd={ime.onCompositionEnd}
                    onKeyDown={e => {
                      if (disabled || ime.isImeEvent(e)) return
                      if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
                        e.preventDefault()
                        insertBlockAfter(idx, 'paragraph')
                      }
                    }}
                    placeholder={placeholder}
                    minRows={2}
                    maxRows={10}
                    disabled={disabled}
                    testId={`${testId}-paragraph-input-${idx}`}
                  />
                ) : null}

                {block.type === 'code' ? (
                  <div className="dkf-ast-item__stack">
                    <div className="dkf-ast-item__row">
                      <Select
                        size="sm"
                        ariaLabel="代码语言"
                        value={block.language || 'go'}
                        onValueChange={language => updateBlockAt(idx, { language })}
                        options={CODE_LANGUAGE_OPTIONS}
                        disabled={disabled}
                      />
                      <div className="dkf-ast-item__flex">
                        <TextField
                          size="sm"
                          value={block.filename ?? ''}
                          onValueChange={filename => updateBlockAt(idx, { filename })}
                          placeholder="文件名（如 handler.go）"
                          disabled={disabled}
                        />
                      </div>
                      <div className="dkf-ast-item__highlight-input">
                        <TextField
                          size="sm"
                          value={block.highlightLines ?? ''}
                          onValueChange={highlightLines => updateBlockAt(idx, { highlightLines })}
                          placeholder="高亮行 1,3-5"
                          disabled={disabled}
                        />
                      </div>
                    </div>
                    <Textarea
                      value={block.text ?? ''}
                      onValueChange={text => updateBlockAt(idx, { text })}
                      placeholder="粘贴或编写代码片段⋯⋯"
                      minRows={4}
                      maxRows={16}
                      disabled={disabled}
                      className="dkf-ast-item__mono"
                      testId={`${testId}-code-input-${idx}`}
                    />
                  </div>
                ) : null}

                {block.type === 'math_block' ? (
                  <div className="dkf-ast-item__stack">
                    <Textarea
                      value={block.text ?? ''}
                      onValueChange={text => updateBlockAt(idx, { text })}
                      placeholder="输入 LaTeX 公式（如 \int_0^\infty e^{-x^2} dx = \frac{\sqrt{\pi}}{2}）"
                      minRows={2}
                      maxRows={8}
                      disabled={disabled}
                      className="dkf-ast-item__mono"
                      testId={`${testId}-math-input-${idx}`}
                    />
                    {(block.text ?? '').trim() ? (
                      <MathFormulaView latex={block.text ?? ''} displayMode showCopy={false} />
                    ) : null}
                  </div>
                ) : null}

                {block.type === 'mermaid' ? (
                  <div className="dkf-ast-item__stack">
                    <Textarea
                      value={block.text ?? ''}
                      onValueChange={text => updateBlockAt(idx, { text })}
                      placeholder="flowchart LR&#10;  A[起点] --> B[终点]"
                      minRows={3}
                      maxRows={10}
                      disabled={disabled}
                      className="dkf-ast-item__mono"
                      testId={`${testId}-mermaid-input-${idx}`}
                    />
                    {(block.text ?? '').trim() ? (
                      <MermaidDiagramView code={block.text ?? ''} />
                    ) : null}
                  </div>
                ) : null}

                {block.type === 'callout' ? (
                  <div className="dkf-ast-item__stack">
                    <div className="dkf-ast-item__row">
                      <Select
                        size="sm"
                        ariaLabel="提示块级别"
                        value={block.calloutKind ?? 'note'}
                        onValueChange={k =>
                          updateBlockAt(idx, { calloutKind: k as RichDocumentCalloutKind })
                        }
                        options={CALLOUT_KIND_OPTIONS}
                        disabled={disabled}
                      />
                      <div className="dkf-ast-item__flex">
                        <TextField
                          size="sm"
                          value={block.title ?? ''}
                          onValueChange={title => updateBlockAt(idx, { title })}
                          placeholder="可选自定义提示标题⋯⋯"
                          disabled={disabled}
                        />
                      </div>
                    </div>
                    <Textarea
                      value={block.text ?? ''}
                      onValueChange={text => updateBlockAt(idx, { text })}
                      placeholder="输入提示正文⋯⋯"
                      minRows={2}
                      maxRows={8}
                      disabled={disabled}
                    />
                  </div>
                ) : null}

                {block.type === 'details' ? (
                  <div className="dkf-ast-item__stack">
                    <div className="dkf-ast-item__row">
                      <div className="dkf-ast-item__flex">
                        <TextField
                          size="sm"
                          value={block.title ?? ''}
                          onValueChange={title => updateBlockAt(idx, { title })}
                          placeholder="折叠区摘要标题⋯⋯"
                          disabled={disabled}
                        />
                      </div>
                      <span className="dkf-rich-editor__split-toggle">
                        <Switch
                          size="sm"
                          ariaLabel="剧透保护"
                          checked={Boolean(block.spoiler)}
                          onCheckedChange={spoiler => updateBlockAt(idx, { spoiler })}
                          disabled={disabled}
                        />
                        <span>剧透保护</span>
                      </span>
                    </div>
                    <Textarea
                      value={block.text ?? ''}
                      onValueChange={text =>
                        updateBlockAt(idx, {
                          text,
                          children: text.trim() ? parseMarkdownToBlocks(text) : [],
                        })
                      }
                      placeholder="折叠面板内部内容（支持嵌套 Markdown 与公式）⋯⋯"
                      minRows={3}
                      maxRows={10}
                      disabled={disabled}
                    />
                  </div>
                ) : null}

                {block.type === 'quote' ? (
                  <div className="dkf-ast-item__stack">
                    <Textarea
                      value={block.text ?? ''}
                      onValueChange={text => updateBlockAt(idx, { text })}
                      placeholder="引用段落正文⋯⋯"
                      minRows={2}
                      maxRows={8}
                      disabled={disabled}
                    />
                    <TextField
                      size="sm"
                      value={block.attribution ?? ''}
                      onValueChange={attribution => updateBlockAt(idx, { attribution })}
                      placeholder="可选出处署名⋯⋯"
                      disabled={disabled}
                    />
                  </div>
                ) : null}

                {block.type === 'list' ? (
                  <div className="dkf-ast-item__stack">
                    <PillSwitcher<RichDocumentListKind>
                      size="sm"
                      tone="soft"
                      ariaLabel="列表类型"
                      value={block.listKind ?? 'bullet'}
                      onValueChange={listKind =>
                        updateBlockAt(idx, {
                          listKind,
                          checked:
                            listKind === 'task'
                              ? (block.items ?? ['']).map((_, i) => Boolean(block.checked?.[i]))
                              : undefined,
                        })
                      }
                      disabled={disabled}
                      options={[
                        { id: 'bullet', label: '无序列表' },
                        { id: 'ordered', label: '有序编号' },
                        { id: 'task', label: '任务清单' },
                      ]}
                    />
                    {(block.items ?? ['']).map((item, itemIdx) => (
                      <div key={itemIdx} className="dkf-ast-item__row">
                        {block.listKind === 'task' ? (
                          <Checkbox
                            checked={Boolean(block.checked?.[itemIdx])}
                            disabled={disabled}
                            onCheckedChange={nextChecked => {
                              const nextArr = (block.items ?? ['']).map((_, i) =>
                                i === itemIdx ? Boolean(nextChecked) : Boolean(block.checked?.[i]),
                              )
                              updateBlockAt(idx, { checked: nextArr })
                            }}
                          />
                        ) : null}
                        <div className="dkf-ast-item__flex">
                          <TextField
                            size="sm"
                            value={item}
                            onValueChange={val => {
                              const nextItems = [...(block.items ?? [''])]
                              nextItems[itemIdx] = val
                              updateBlockAt(idx, { items: nextItems })
                            }}
                            placeholder={`列表项 #${itemIdx + 1}`}
                            disabled={disabled}
                          />
                        </div>
                        <SoftIconButton
                          size="xs"
                          label="移除列表项"
                          disabled={disabled || (block.items?.length ?? 1) <= 1}
                          onClick={() => {
                            const nextItems = (block.items ?? []).filter((_, i) => i !== itemIdx)
                            const nextChecked = block.checked?.filter((_, i) => i !== itemIdx)
                            updateBlockAt(idx, { items: nextItems, checked: nextChecked })
                          }}
                        >
                          <Trash2 size={13} />
                        </SoftIconButton>
                      </div>
                    ))}
                    <div>
                      <Button
                        size="sm"
                        variant="secondary"
                        shape="capsule"
                        leadingIcon={<Plus size={13} />}
                        disabled={disabled}
                        onClick={() => {
                          const nextItems = [...(block.items ?? []), '']
                          const nextChecked =
                            block.listKind === 'task' ? [...(block.checked ?? []), false] : undefined
                          updateBlockAt(idx, { items: nextItems, checked: nextChecked })
                        }}
                      >
                        添加列表项
                      </Button>
                    </div>
                  </div>
                ) : null}

                {block.type === 'table' ? (
                  <div className="dkf-ast-item__stack">
                    <div className="dkf-ast-table-editor">
                      <div
                        className="dkf-ast-table-editor__grid"
                        style={{
                          gridTemplateColumns: `repeat(${Math.max(1, block.headers?.length ?? 2)}, minmax(110px, 1fr))`,
                        }}
                      >
                        {(block.headers ?? ['列 1', '列 2']).map((h, hIdx) => (
                          <TextField
                            key={`th-${hIdx}`}
                            size="sm"
                            value={h}
                            onValueChange={val => {
                              const nextHeaders = [...(block.headers ?? ['列 1', '列 2'])]
                              nextHeaders[hIdx] = val
                              updateBlockAt(idx, { headers: nextHeaders })
                            }}
                            placeholder={`表头 ${hIdx + 1}`}
                            disabled={disabled}
                          />
                        ))}
                        {(block.rows ?? []).map((row, rIdx) =>
                          (block.headers ?? ['列 1', '列 2']).map((_, cIdx) => (
                            <TextField
                              key={`td-${rIdx}-${cIdx}`}
                              size="sm"
                              value={row[cIdx] ?? ''}
                              onValueChange={val => {
                                const nextRows = (block.rows ?? []).map((r, ri) => {
                                  if (ri !== rIdx) return r
                                  const copy = [...r]
                                  copy[cIdx] = val
                                  return copy
                                })
                                updateBlockAt(idx, { rows: nextRows })
                              }}
                              placeholder={`行 ${rIdx + 1} · 列 ${cIdx + 1}`}
                              disabled={disabled}
                            />
                          )),
                        )}
                      </div>
                    </div>
                    <div className="dkf-ast-item__row">
                      <Button
                        size="sm"
                        variant="secondary"
                        shape="capsule"
                        leadingIcon={<Plus size={13} />}
                        disabled={disabled}
                        onClick={() => {
                          const cols = block.headers?.length ?? 2
                          updateBlockAt(idx, {
                            rows: [...(block.rows ?? []), Array.from({ length: cols }, () => '')],
                          })
                        }}
                      >
                        添加行
                      </Button>
                      <Button
                        size="sm"
                        variant="secondary"
                        shape="capsule"
                        leadingIcon={<Plus size={13} />}
                        disabled={disabled || (block.headers?.length ?? 2) >= 8}
                        onClick={() => {
                          const nextColIdx = (block.headers?.length ?? 2) + 1
                          updateBlockAt(idx, {
                            headers: [...(block.headers ?? ['列 1', '列 2']), `列 ${nextColIdx}`],
                            rows: (block.rows ?? []).map(r => [...r, '']),
                          })
                        }}
                      >
                        添加列
                      </Button>
                    </div>
                  </div>
                ) : null}

                {block.type === 'image' ? (
                  <div className="dkf-ast-item__stack">
                    <div className="dkf-ast-item__row">
                      <div className="dkf-ast-item__flex">
                        <TextField
                          size="sm"
                          value={block.imageKey ?? ''}
                          onValueChange={imageKey =>
                            updateBlockAt(idx, {
                              imageKey,
                              images: imageKey
                                ? [
                                    { imageKey, caption: block.caption },
                                    ...(block.images?.slice(1) ?? []),
                                  ]
                                : block.images,
                            })
                          }
                          placeholder="图片资源 Key 或 URL⋯⋯"
                          disabled={disabled}
                        />
                      </div>
                      {onRequestImageUpload ? (
                        <Button
                          size="sm"
                          variant="secondary"
                          shape="capsule"
                          leadingIcon={<ImageIcon size={13} />}
                          disabled={disabled}
                          onAsyncClick={async () => {
                            const uploadedKey = await onRequestImageUpload()
                            if (uploadedKey) {
                              const nextImages = [
                                ...(block.images ?? []),
                                { imageKey: uploadedKey },
                              ].slice(0, 12)
                              updateBlockAt(idx, {
                                imageKey: block.imageKey || uploadedKey,
                                images: nextImages,
                              })
                            }
                          }}
                        >
                          上传插图
                        </Button>
                      ) : null}
                    </div>
                    <TextField
                      size="sm"
                      value={block.caption ?? ''}
                      onValueChange={caption => updateBlockAt(idx, { caption })}
                      placeholder="图注说明（可选）⋯⋯"
                      disabled={disabled}
                    />
                  </div>
                ) : null}

                {block.type === 'embed' ? (
                  <div className="dkf-ast-item__row">
                    <Select
                      size="sm"
                      ariaLabel="内嵌对象类型"
                      value={block.embedKind ?? 'video'}
                      onValueChange={k =>
                        updateBlockAt(idx, { embedKind: k as RichDocumentEmbedKind })
                      }
                      options={EMBED_KIND_OPTIONS}
                      disabled={disabled}
                    />
                    <div className="dkf-ast-item__flex">
                      <TextField
                        size="sm"
                        value={block.embedId ?? ''}
                        onValueChange={embedId => updateBlockAt(idx, { embedId })}
                        placeholder="目标短码或 ID（如 DK1... / cv10042 / 圈子 slug）"
                        disabled={disabled}
                      />
                    </div>
                    {block.embedKind === 'video' ? (
                      <div className="dkf-ast-item__highlight-input">
                        <TextField
                          size="sm"
                          value={block.startSeconds ? String(block.startSeconds) : ''}
                          onValueChange={raw => {
                            const parsed = Number.parseInt(raw, 10)
                            updateBlockAt(idx, {
                              startSeconds: Number.isFinite(parsed) && parsed > 0 ? parsed : undefined,
                            })
                          }}
                          placeholder="空降秒数（如 90）"
                          disabled={disabled}
                        />
                      </div>
                    ) : null}
                  </div>
                ) : null}

                {block.type === 'attachment' ? (
                  <div className="dkf-ast-item__row">
                    {attachmentOptions.length > 0 ? (
                      <Select
                        size="sm"
                        ariaLabel="选择已绑定附件"
                        value={block.attachmentId ?? attachmentOptions[0]?.value ?? ''}
                        onValueChange={attachmentId => updateBlockAt(idx, { attachmentId })}
                        options={attachmentOptions}
                        disabled={disabled}
                      />
                    ) : (
                      <div className="dkf-ast-item__flex">
                        <TextField
                          size="sm"
                          value={block.attachmentId ?? ''}
                          onValueChange={attachmentId => updateBlockAt(idx, { attachmentId })}
                          placeholder="先在发布面板上传附件，或填写附件 ID⋯⋯"
                          disabled={disabled}
                        />
                      </div>
                    )}
                  </div>
                ) : null}

                {block.type === 'footnote_def' ? (
                  <div className="dkf-ast-item__row">
                    <div className="dkf-ast-item__highlight-input">
                      <TextField
                        size="sm"
                        value={block.footnoteId ?? '1'}
                        onValueChange={footnoteId => updateBlockAt(idx, { footnoteId })}
                        placeholder="角标 ID"
                        disabled={disabled}
                      />
                    </div>
                    <div className="dkf-ast-item__flex">
                      <TextField
                        size="sm"
                        value={block.text ?? ''}
                        onValueChange={text => updateBlockAt(idx, { text })}
                        placeholder="脚注说明内容⋯⋯"
                        disabled={disabled}
                      />
                    </div>
                  </div>
                ) : null}

                {block.type === 'paywall_divider' ? (
                  <div className="dkf-rich-doc__paywall-marker">
                    <Lock size={14} aria-hidden="true" />
                    <span>试读分界线：未解锁读者仅收到此线之前的预览块（服务端物理截断）</span>
                  </div>
                ) : null}

                {block.type === 'divider' ? (
                  <div className="dkf-rich-doc__divider" role="separator" />
                ) : null}
              </div>
            )
          })}
        </div>
      ) : (
        /* Mode 2: Extended GFM Markdown + Optional Split Live Renderer */
        <div
          className="dkf-rich-editor__md-stage"
          data-split={splitPreview ? 'true' : undefined}
          data-testid={`${testId}-markdown-stage`}
        >
          <div className="dkf-rich-editor__md-pane">
            <Textarea
              ref={mdTextareaRef}
              value={markdown}
              onValueChange={commitMarkdown}
              onCompositionEnd={ime.onCompositionEnd}
              placeholder={placeholder}
              minRows={14}
              maxRows={32}
              disabled={disabled}
              className="dkf-ast-item__mono"
              testId={`${testId}-markdown-textarea`}
            />
          </div>

          {splitPreview ? (
            <div className="dkf-rich-editor__preview-pane" data-testid={`${testId}-live-preview`}>
              <RichDocumentRenderer
                blocks={ensuredBlocks}
                attachments={attachments}
                embeddedCards={embeddedCards}
              />
            </div>
          ) : null}
        </div>
      )}
    </div>
  )
}

export const LazyRichDocumentEditor = createLazyPreloadable(() =>
  Promise.resolve({ default: RichDocumentEditor }),
)

export default RichDocumentEditor
