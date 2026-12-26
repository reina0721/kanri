import {
  Bookmark,
  ChevronRight,
  Edit3,
  ExternalLink,
  EyeOff,
  Film,
  Layers,
  Lock,
  MessageCircle,
  Play,
  Quote,
  Sparkles,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { Button } from '../actions/Button.tsx'
import { RollingNumber } from '../choreography/RollingNumber.tsx'
import {
  renderDesignSystemLink,
  useDesignSystemLinkRenderer,
} from '../control-contract.ts'
import { Badge } from '../display/Badge.tsx'
import { MediaImage } from '../display/MediaImage.tsx'
import { Spoiler } from '../display/Spoiler.tsx'
import { Checkbox } from '../selection/Checkbox.tsx'
import { AcrylicSurface } from '../overlays/AcrylicSurface.tsx'
import { AttachmentVaultCard, CalloutSurface, CodeBlockCard } from './EditorialBlocks.tsx'
import { MathFormulaView } from './MathFormulaView.tsx'
import { MermaidDiagramView } from './MermaidDiagramView.tsx'
import type {
  ReaderTypographyPrefs,
  RichDocumentAttachmentItem,
  RichDocumentBlock,
  RichDocumentEmbedCard,
  RichDocumentEmbedKind,
  RichSelectionActionPayload,
} from './types.ts'
import { DEFAULT_READER_TYPOGRAPHY_PREFS } from './types.ts'

/**
 * Safe inline Extended-GFM + LaTeX + Spoiler + Footnote tokenizer (zero `dangerouslySetInnerHTML`).
 */
export function renderRichInlineNodes(
  source: string,
  linkRenderer: ReturnType<typeof useDesignSystemLinkRenderer>,
  keyPrefix = 'inl',
): ReactNode[] {
  if (!source) return []
  const tokenRegex =
    /(?<!\\)\$([^\s$](?:[^$\n]*?[^\s$\\])?)\$(?!\$)|`([^`]+)`|\|\|([^|]+)\|\||\*\*([^*]+)\*\*|~~([^~]+)~~|\*([^*]+)\*|\[([^\]]+)\]\((https?:\/\/[^\s)]+|\/[^\s)]*)\)|\[\^([a-zA-Z0-9_-]+)\]/g

  const out: ReactNode[] = []
  let lastIdx = 0
  let seq = 0

  for (const match of source.matchAll(tokenRegex)) {
    const idx = match.index ?? 0
    if (idx > lastIdx) {
      out.push(source.slice(lastIdx, idx))
    }

    if (match[1] !== undefined) {
      out.push(
        <MathFormulaView
          key={`${keyPrefix}-m-${seq++}`}
          latex={match[1]}
          displayMode={false}
          showCopy={false}
        />,
      )
    } else if (match[2] !== undefined) {
      out.push(
        <code key={`${keyPrefix}-c-${seq++}`} className="dkf-rich-doc__inline-code">
          {match[2]}
        </code>,
      )
    } else if (match[3] !== undefined) {
      out.push(<Spoiler key={`${keyPrefix}-sp-${seq++}`}>{match[3]}</Spoiler>)
    } else if (match[4] !== undefined) {
      out.push(<strong key={`${keyPrefix}-b-${seq++}`}>{match[4]}</strong>)
    } else if (match[5] !== undefined) {
      out.push(<del key={`${keyPrefix}-s-${seq++}`}>{match[5]}</del>)
    } else if (match[6] !== undefined) {
      out.push(<em key={`${keyPrefix}-i-${seq++}`}>{match[6]}</em>)
    } else if (match[7] !== undefined && match[8] !== undefined) {
      const href = match[8]
      const isExternal = /^https?:\/\//i.test(href)
      out.push(
        renderDesignSystemLink(linkRenderer, {
          key: `${keyPrefix}-ln-${seq++}`,
          href,
          target: isExternal ? '_blank' : undefined,
          rel: isExternal ? 'noopener noreferrer' : undefined,
          className: 'dkf-rich-doc__link',
          children: match[7],
        } as Parameters<typeof renderDesignSystemLink>[1]),
      )
    } else if (match[9] !== undefined) {
      const fnId = match[9]
      out.push(
        <a
          key={`${keyPrefix}-fn-${seq++}`}
          href={`#fn-${fnId}`}
          className="dkf-rich-doc__fn-ref dkf-tabular"
        >
          [{fnId}]
        </a>,
      )
    }

    lastIdx = idx + match[0].length
  }

  if (lastIdx < source.length) {
    out.push(source.slice(lastIdx))
  }
  return out
}

const EMBED_KIND_LABELS: Readonly<Record<RichDocumentEmbedKind, string>> = {
  video: '视频舞台',
  moment: '社区动态',
  article: '专栏文章',
  anthology: '连载文集',
  collection: '收藏合集',
  poll: '互动投票',
  debate: '正反辩论',
  form: '征集表单',
  question: '社区问答',
  answer: '精选回答',
  visual_work: '插画图集',
  entry: '百科词条',
  circle: '同好圈子',
}

function formatVideoTimestamp(seconds?: number): string | null {
  if (!seconds || seconds <= 0) return null
  const mins = Math.floor(seconds / 60)
  const secs = Math.floor(seconds % 60)
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`
}

function resolveEmbedHref(kind: RichDocumentEmbedKind, id: string, startSeconds?: number): string {
  const enc = encodeURIComponent(id)
  if (kind === 'article') return `/articles/${enc}`
  if (kind === 'anthology') return `/anthologies/${enc}`
  if (kind === 'circle') return `/circles/${enc}`
  if (kind === 'video') {
    return startSeconds && startSeconds > 0 ? `/?q=${enc}&t=${startSeconds}` : `/?q=${enc}`
  }
  return `/?stage=community&q=${enc}`
}

export interface RichDocumentRendererProps {
  readonly blocks: readonly RichDocumentBlock[]
  readonly typography?: ReaderTypographyPrefs
  readonly attachments?: readonly RichDocumentAttachmentItem[]
  readonly embeddedCards?: readonly RichDocumentEmbedCard[]
  readonly annotationCounts?: Readonly<Record<string, number>>
  readonly activeAnnotationBlockId?: string | null
  readonly lockedAttachments?: boolean
  readonly resolveAssetUrl?: (assetKey: string) => string
  readonly onOpenBlockAnnotations?: (block: RichDocumentBlock) => void
  readonly onDownloadAttachment?: (attachment: RichDocumentAttachmentItem) => void | Promise<void>
  readonly onSelectionAnnotate?: (payload: RichSelectionActionPayload) => void
  readonly onSelectionHighlightNote?: (payload: RichSelectionActionPayload) => void
  readonly onSelectionProposeErrata?: (payload: RichSelectionActionPayload) => void
  readonly onSelectionShareQuote?: (payload: RichSelectionActionPayload) => void
  readonly annotateLabel?: string
  readonly highlightLabel?: string
  readonly errataLabel?: string
  readonly quotePosterLabel?: string
  readonly testId?: string
}

function CollapsibleDetailsBlock({
  block,
  renderChildren,
}: {
  readonly block: RichDocumentBlock
  readonly renderChildren: () => ReactNode
}) {
  const [open, setOpen] = useState(false)
  return (
    <div className="dkf-details-block" data-open={open ? 'true' : undefined} data-spoiler={block.spoiler ? 'true' : undefined}>
      <button
        {...rippleProps({ tone: 'neutral' })}
        type="button"
        className="dkf-details-block__summary"
        aria-expanded={open}
        onClick={() => setOpen(v => !v)}
      >
        <ChevronRight size={15} className="dkf-details-block__chevron" aria-hidden="true" />
        {block.spoiler ? <EyeOff size={14} aria-hidden="true" /> : null}
        <span>{block.title || '点击展开详情'}</span>
        {block.spoiler ? <Badge tone="warning">剧透折叠</Badge> : null}
      </button>
      {open ? <div className="dkf-details-block__body">{renderChildren()}</div> : null}
    </div>
  )
}

/**
 * Rich Document AST Renderer (16 Block Types + Block-Anchored Margin Annotations +
 * Selection Floating Acrylic Island + 13-Kind Polymorphic Community Embed Cards).
 */
export function RichDocumentRenderer({
  blocks,
  typography = DEFAULT_READER_TYPOGRAPHY_PREFS,
  attachments = [],
  embeddedCards = [],
  annotationCounts = {},
  activeAnnotationBlockId = null,
  lockedAttachments = false,
  resolveAssetUrl,
  onOpenBlockAnnotations,
  onDownloadAttachment,
  onSelectionAnnotate,
  onSelectionHighlightNote,
  onSelectionProposeErrata,
  onSelectionShareQuote,
  annotateLabel = '段评',
  highlightLabel = '划线笔记',
  errataLabel = '提勘误',
  quotePosterLabel = '金句卡',
  testId = 'rich-document-renderer',
}: RichDocumentRendererProps) {
  const linkRenderer = useDesignSystemLinkRenderer()
  const containerRef = useRef<HTMLDivElement | null>(null)
  const [selectionIsland, setSelectionIsland] = useState<{
    readonly text: string
    readonly blockId?: string
  } | null>(null)

  const attachmentById = useMemo(
    () => new Map(attachments.map(a => [a.attachmentId, a])),
    [attachments],
  )
  const embedByKey = useMemo(
    () => new Map(embeddedCards.map(c => [`${c.kind}:${c.id}`, c])),
    [embeddedCards],
  )

  const hasSelectionToolbar = Boolean(
    onSelectionAnnotate ||
      onSelectionHighlightNote ||
      onSelectionProposeErrata ||
      onSelectionShareQuote,
  )

  const checkSelection = useCallback(() => {
    if (!hasSelectionToolbar || typeof window === 'undefined') return
    const sel = window.getSelection()
    if (!sel || sel.isCollapsed) {
      setSelectionIsland(null)
      return
    }
    const text = sel.toString().trim()
    if (text.length < 2 || text.length > 600) {
      setSelectionIsland(null)
      return
    }
    const root = containerRef.current
    const anchorNode = sel.anchorNode
    if (!root || !anchorNode || !root.contains(anchorNode)) {
      setSelectionIsland(null)
      return
    }
    const anchorEl = anchorNode instanceof HTMLElement ? anchorNode : anchorNode.parentElement
    const blockEl = anchorEl?.closest<HTMLElement>('[data-block-id]')
    setSelectionIsland({
      text,
      blockId: blockEl?.dataset.blockId,
    })
  }, [hasSelectionToolbar])

  useEffect(() => {
    if (!hasSelectionToolbar || typeof document === 'undefined') return
    document.addEventListener('selectionchange', checkSelection)
    return () => document.removeEventListener('selectionchange', checkSelection)
  }, [checkSelection, hasSelectionToolbar])

  const renderBlockBody = (block: RichDocumentBlock, idx: number): ReactNode => {
    const keyPrefix = block.id || `blk-${idx}`
    switch (block.type) {
      case 'heading': {
        const lvl = Math.max(1, Math.min(4, block.level ?? 2))
        const content = renderRichInlineNodes(block.text ?? '', linkRenderer, keyPrefix)
        if (lvl === 1) return <h2 className="dkf-rich-doc__h1">{content}</h2>
        if (lvl === 2) return <h2 className="dkf-rich-doc__h2">{content}</h2>
        if (lvl === 3) return <h3 className="dkf-rich-doc__h3">{content}</h3>
        return <h4 className="dkf-rich-doc__h4">{content}</h4>
      }

      case 'paragraph':
        return (
          <p className="dkf-rich-doc__p">
            {renderRichInlineNodes(block.text ?? '', linkRenderer, keyPrefix)}
          </p>
        )

      case 'code':
        return (
          <CodeBlockCard
            code={block.text ?? ''}
            language={block.language}
            filename={block.filename}
            highlightLines={block.highlightLines}
            testId={block.id ? `code-block-${block.id}` : undefined}
          />
        )

      case 'math_block':
        return (
          <MathFormulaView
            latex={block.text ?? ''}
            displayMode
            testId={block.id ? `math-block-${block.id}` : undefined}
          />
        )

      case 'mermaid':
        return (
          <MermaidDiagramView
            code={block.text ?? ''}
            testId={block.id ? `mermaid-block-${block.id}` : undefined}
          />
        )

      case 'callout':
        return (
          <CalloutSurface
            kind={block.calloutKind ?? 'note'}
            title={block.title}
            testId={block.id ? `callout-block-${block.id}` : undefined}
          >
            {renderRichInlineNodes(block.text ?? '', linkRenderer, keyPrefix)}
          </CalloutSurface>
        )

      case 'details':
        return (
          <CollapsibleDetailsBlock
            block={block}
            renderChildren={() =>
              block.children && block.children.length > 0 ? (
                <div className="dkf-rich-doc__nested">
                  {block.children.map((child, cIdx) => (
                    <div key={child.id || `child-${cIdx}`}>{renderBlockBody(child, cIdx)}</div>
                  ))}
                </div>
              ) : (
                <p className="dkf-rich-doc__p">
                  {renderRichInlineNodes(block.text ?? '', linkRenderer, `${keyPrefix}-det`)}
                </p>
              )
            }
          />
        )

      case 'quote':
        return (
          <blockquote className="dkf-rich-doc__quote">
            <div className="dkf-rich-doc__quote-body">
              {renderRichInlineNodes(block.text ?? '', linkRenderer, keyPrefix)}
            </div>
            {block.attribution ? (
              <footer className="dkf-rich-doc__quote-attr">— {block.attribution}</footer>
            ) : null}
          </blockquote>
        )

      case 'list': {
        const kind = block.listKind ?? 'bullet'
        const items = block.items ?? []
        if (kind === 'task') {
          return (
            <ul className="dkf-rich-doc__task-list">
              {items.map((item, iIdx) => (
                <li key={iIdx} className="dkf-rich-doc__task-item">
                  <Checkbox
                    checked={Boolean(block.checked?.[iIdx])}
                    disabled
                    label={
                      <span>
                        {renderRichInlineNodes(item, linkRenderer, `${keyPrefix}-li-${iIdx}`)}
                      </span>
                    }
                  />
                </li>
              ))}
            </ul>
          )
        }
        const TagName = kind === 'ordered' ? 'ol' : 'ul'
        return (
          <TagName className={kind === 'ordered' ? 'dkf-rich-doc__ol' : 'dkf-rich-doc__ul'}>
            {items.map((item, iIdx) => (
              <li key={iIdx}>
                {renderRichInlineNodes(item, linkRenderer, `${keyPrefix}-li-${iIdx}`)}
              </li>
            ))}
          </TagName>
        )
      }

      case 'table': {
        const headers = block.headers ?? []
        const rows = block.rows ?? []
        return (
          <div className="dkf-rich-doc__table-wrap" role="region" tabIndex={0} aria-label="table">
            <table className="dkf-rich-doc__table">
              {headers.length > 0 ? (
                <thead>
                  <tr>
                    {headers.map((h, hIdx) => (
                      <th
                        key={hIdx}
                        style={{ textAlign: block.alignments?.[hIdx] || 'left' }}
                      >
                        {renderRichInlineNodes(h, linkRenderer, `${keyPrefix}-th-${hIdx}`)}
                      </th>
                    ))}
                  </tr>
                </thead>
              ) : null}
              <tbody>
                {rows.map((row, rIdx) => (
                  <tr key={rIdx}>
                    {row.map((cell, cIdx) => (
                      <td
                        key={cIdx}
                        style={{ textAlign: block.alignments?.[cIdx] || 'left' }}
                      >
                        {renderRichInlineNodes(cell, linkRenderer, `${keyPrefix}-td-${rIdx}-${cIdx}`)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      }

      case 'image': {
        const images =
          block.images && block.images.length > 0
            ? block.images
            : block.imageKey
              ? [{ imageKey: block.imageKey, caption: block.caption, width: block.width, height: block.height }]
              : []
        if (images.length === 0) return null
        return (
          <figure
            className="dkf-rich-doc__gallery"
            data-columns={images.length === 1 ? '1' : images.length === 2 ? '2' : '3'}
          >
            <div className="dkf-rich-doc__gallery-grid">
              {images.map((img, gIdx) => {
                const src = resolveAssetUrl ? resolveAssetUrl(img.imageKey) : img.imageKey
                return (
                  <div key={`${img.imageKey}-${gIdx}`} className="dkf-rich-doc__gallery-cell">
                    {/^https?:\/\/|^data:|^\/api\//i.test(src) ? (
                      <MediaImage
                        src={src}
                        alt={img.alt || img.caption || ''}
                        aspectRatio={
                          img.width && img.height && img.height > 0
                            ? `${img.width} / ${img.height}`
                            : images.length > 1
                              ? '4 / 3'
                              : '16 / 10'
                        }
                      />
                    ) : (
                      <div className="dkf-rich-doc__asset-placeholder">
                        <Layers size={18} aria-hidden="true" />
                        <span>{img.caption || img.imageKey}</span>
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
            {block.caption ? (
              <figcaption className="dkf-rich-doc__figcaption">{block.caption}</figcaption>
            ) : null}
          </figure>
        )
      }

      case 'embed': {
        const kind = block.embedKind ?? 'article'
        const id = block.embedId ?? ''
        const hydrated = embedByKey.get(`${kind}:${id}`)
        const timeBadge = kind === 'video' ? formatVideoTimestamp(block.startSeconds) : null
        const href = resolveEmbedHref(kind, id, block.startSeconds)
        return (
          <div className="dkf-embed-card" data-embed-kind={kind}>
            <div className="dkf-embed-card__icon" aria-hidden="true">
              {kind === 'video' ? <Film size={18} /> : <Sparkles size={18} />}
            </div>
            <div className="dkf-embed-card__body">
              <div className="dkf-embed-card__badges">
                <Badge tone="soft">{EMBED_KIND_LABELS[kind]}</Badge>
                {timeBadge ? (
                  <Badge tone="neutral">
                    <Play size={10} aria-hidden="true" />
                    <span className="dkf-tabular">@{timeBadge}</span>
                  </Badge>
                ) : null}
                <span className="dkf-embed-card__id dkf-tabular">{id}</span>
              </div>
              <div className="dkf-embed-card__title">
                {hydrated?.available === false
                  ? hydrated.reason || '引用的社区对象暂不可访问'
                  : hydrated?.title || `${EMBED_KIND_LABELS[kind]} · ${id}`}
              </div>
              {hydrated?.summary ? (
                <div className="dkf-embed-card__summary">{hydrated.summary}</div>
              ) : null}
              {hydrated?.authorName ? (
                <div className="dkf-embed-card__author">@{hydrated.authorName}</div>
              ) : null}
            </div>
            {hydrated?.available !== false && id ? (
              <Button
                size="sm"
                variant="secondary"
                shape="capsule"
                href={href}
                trailingIcon={<ExternalLink size={13} />}
              >
                前往查看
              </Button>
            ) : null}
          </div>
        )
      }

      case 'attachment': {
        const att = block.attachmentId ? attachmentById.get(block.attachmentId) : undefined
        if (!att) return null
        return (
          <AttachmentVaultCard
            attachment={att}
            locked={lockedAttachments}
            onDownload={onDownloadAttachment}
          />
        )
      }

      case 'footnote_def':
        return (
          <div id={block.footnoteId ? `fn-${block.footnoteId}` : undefined} className="dkf-rich-doc__footnote">
            <span className="dkf-rich-doc__footnote-id dkf-tabular">[{block.footnoteId}]</span>
            <span>{renderRichInlineNodes(block.text ?? '', linkRenderer, keyPrefix)}</span>
          </div>
        )

      case 'paywall_divider':
        return (
          <div className="dkf-rich-doc__paywall-marker">
            <Lock size={13} aria-hidden="true" />
            <span>以下为试读分界线之后的内容</span>
          </div>
        )

      case 'divider':
        return <div className="dkf-rich-doc__divider" role="separator" />

      default:
        return null
    }
  }

  return (
    <div
      ref={containerRef}
      data-testid={testId}
      data-font-size={typography.fontSize}
      data-line-height={typography.lineHeight}
      data-measure={typography.measure}
      className="dkf-rich-doc"
    >
      {selectionIsland && hasSelectionToolbar ? (
        <div className="dkf-rich-doc__selection-bar-wrap" data-testid={`${testId}-selection-island`}>
          <AcrylicSurface tier="floating" radius="pill" className="dkf-rich-doc__selection-bar">
            {onSelectionAnnotate ? (
              <Button
                size="sm"
                variant="secondary"
                shape="capsule"
                leadingIcon={<MessageCircle size={13} />}
                onClick={() => {
                  onSelectionAnnotate(selectionIsland)
                  setSelectionIsland(null)
                }}
              >
                {annotateLabel}
              </Button>
            ) : null}
            {onSelectionHighlightNote ? (
              <Button
                size="sm"
                variant="secondary"
                shape="capsule"
                leadingIcon={<Bookmark size={13} />}
                onClick={() => {
                  onSelectionHighlightNote(selectionIsland)
                  setSelectionIsland(null)
                }}
              >
                {highlightLabel}
              </Button>
            ) : null}
            {onSelectionProposeErrata ? (
              <Button
                size="sm"
                variant="secondary"
                shape="capsule"
                leadingIcon={<Edit3 size={13} />}
                onClick={() => {
                  onSelectionProposeErrata(selectionIsland)
                  setSelectionIsland(null)
                }}
              >
                {errataLabel}
              </Button>
            ) : null}
            {onSelectionShareQuote ? (
              <Button
                size="sm"
                variant="primary"
                shape="capsule"
                leadingIcon={<Quote size={13} />}
                onClick={() => {
                  onSelectionShareQuote(selectionIsland)
                  setSelectionIsland(null)
                }}
              >
                {quotePosterLabel}
              </Button>
            ) : null}
          </AcrylicSurface>
        </div>
      ) : null}

      <div className="dkf-rich-doc__flow">
        {blocks.map((block, idx) => {
          const blockId = block.id
          const annCount = blockId ? (annotationCounts[blockId] ?? 0) : 0
          const canAnnotateBlock =
            Boolean(onOpenBlockAnnotations && blockId) &&
            block.type !== 'divider' &&
            block.type !== 'paywall_divider'
          const isActiveBlock = Boolean(blockId && activeAnnotationBlockId === blockId)

          return (
            <div
              key={blockId || `blk-${idx}`}
              id={blockId || (block.type === 'heading' ? `heading-${idx}` : undefined)}
              data-block-id={blockId}
              data-block-type={block.type}
              data-annotation-active={isActiveBlock ? 'true' : undefined}
              className="dkf-rich-doc__block"
            >
              <div className="dkf-rich-doc__block-content">{renderBlockBody(block, idx)}</div>

              {canAnnotateBlock ? (
                <div
                  className="dkf-rich-doc__margin-anchor"
                  data-has-count={annCount > 0 ? 'true' : undefined}
                >
                  <button
                    {...rippleProps({ tone: 'tinted' })}
                    type="button"
                    className="dkf-rich-doc__annot-pill"
                    aria-label={`${annotateLabel} (${annCount})`}
                    data-testid={`block-annot-btn-${blockId}`}
                    onClick={() => onOpenBlockAnnotations?.(block)}
                  >
                    <MessageCircle size={12} aria-hidden="true" />
                    {annCount > 0 ? (
                      <span className="dkf-tabular">
                        <RollingNumber value={annCount} />
                      </span>
                    ) : (
                      <span>{annotateLabel}</span>
                    )}
                  </button>
                </div>
              ) : null}
            </div>
          )
        })}
      </div>
    </div>
  )
}
