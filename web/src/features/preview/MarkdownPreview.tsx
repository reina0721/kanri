import { useDesignModeStore } from '@/features/designtoggle/designmode'
import type { NodeLink } from '@kanri/contracts-sdk'
import { normalizeAssetSrc } from '@/lib/assetSrc'
import {
  buildWikiTitleIndex,
  preprocessWikilinks,
} from '@/lib/preprocessWikilinks'
import { useTreeStore } from '@/stores/tree'
import 'katex/dist/katex.min.css'
import {
  AnchorHTMLAttributes,
  AudioHTMLAttributes,
  BlockquoteHTMLAttributes,
  ClassAttributes,
  createContext,
  HTMLAttributes,
  ImgHTMLAttributes,
  RefObject,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  VideoHTMLAttributes,
} from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import { JSX } from 'react/jsx-runtime'
import rehypeHighlight from 'rehype-highlight'
import rehypeKatex from 'rehype-katex'
import rehypeRaw from 'rehype-raw'
import rehypeSanitize from 'rehype-sanitize'
import remarkFlexibleMarkers from 'remark-flexible-markers'
import remarkFrontmatter from 'remark-frontmatter'
import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Flame,
  Info,
  Lightbulb,
  StickyNote,
} from 'lucide-react'
import { extractTocEntries } from './extractTocEntries'
import Headline from './Headline'
import MarkdownCodeBlock from './MarkdownCodeBlock'
import MarkdownInlineCode from './MarkdownInlineCode'
import { parseKanriNodeUri } from '@/lib/nodeUri'
import { MarkdownNodeAttachment } from './MarkdownNodeAttachment'
import { SharedAttachmentContext } from './nodeAttachmentContext'
import { MarkdownImage } from './MarkdownImage'
import { MarkdownLink } from './MarkdownLink'
import { MarkdownPdfEmbed } from './MarkdownPdfEmbed'
import './markdownPreviewCodeTheme.css'
import MermaidBlock from './MermaidBlock'
import { normalizeMarkdownListIndentation } from './normalizeMarkdownListIndentation'
import { normalizeMarkdownBlocks } from './normalizeMarkdownBlocks'
import { rehypeCodeFenceLineNumbers } from './rehypeCodeFenceLineNumbers'
import { rehypeLineNumber } from './rehypeLineNumber'
import { rehypeWhitelistStyles } from './rehypeWhitelistStyles'
import { syntaxHighlightLanguages } from './syntaxHighlightLanguages'
import { TocDropdownButton } from './TocDropdownButton'
import { useHeadingsSection } from './useHeadingsSection'
import { remarkImageSize } from './remarkImageSize'
import { MarkdownPreviewErrorBoundary } from './MarkdownPreviewErrorBoundary'
import {
  findScrollParent,
  getSemanticShoutoutTitle,
  getShoutoutConfig,
  isPdfSrc,
  isPlainListParagraph,
  normalizeFootnoteHref,
  stripShoutoutMarkerFromChildren,
  transformMarkdownUrl,
  type MarkdownNodeProp,
} from './previewHelpers'
import { previewSanitizeSchema } from './previewSanitizeSchema'

type Props = {
  content: string
  path?: string
  resolveAssetUrl?: (src: string) => string
  enableHeadlineLinks?: boolean
  showToc?: boolean
  tocClickable?: boolean
  onStickyTocChange?: (show: boolean) => void
  outgoingLinks?: NodeLink[]
  onCreateMissingPage?: (title: string) => void
}

type MarkdownPreviewRenderContextValue = {
  path?: string
  resolveAssetUrl?: (src: string) => string
  onCreateMissingPage?: (title: string) => void
  enableHeadlineLinks: boolean
  resolvedMode: 'light' | 'dark'
  mermaidSandboxRef: RefObject<HTMLDivElement | null>
}

const MarkdownPreviewRenderContext =
  createContext<MarkdownPreviewRenderContextValue>({
    enableHeadlineLinks: true,
    resolvedMode: 'light',
    mermaidSandboxRef: { current: null },
  })

function MarkdownLinkRenderer({
  node,
  ...props
}: MarkdownNodeProp &
  ClassAttributes<HTMLAnchorElement> &
  AnchorHTMLAttributes<HTMLAnchorElement>) {
  void node
  const { path, resolveAssetUrl, onCreateMissingPage } = useContext(
    MarkdownPreviewRenderContext,
  )
  return (
    <MarkdownLink
      path={path}
      resolveAssetUrl={resolveAssetUrl}
      onCreateMissingPage={onCreateMissingPage}
      {...props}
      href={normalizeFootnoteHref(props.href)}
    />
  )
}

function MarkdownImgRenderer({
  node,
  ...props
}: MarkdownNodeProp &
  ClassAttributes<HTMLImageElement> &
  ImgHTMLAttributes<HTMLImageElement>) {
  void node
  const { resolveAssetUrl } = useContext(MarkdownPreviewRenderContext)
  const ref = parseKanriNodeUri(props.src)
  if (ref) {
    return (
      <MarkdownNodeAttachment
        {...ref}
        embed
        label={props.alt}
        width={props.width}
      />
    )
  }
  if (isPdfSrc(props.src)) {
    return <MarkdownPdfEmbed {...props} resolveAssetUrl={resolveAssetUrl} />
  }
  return <MarkdownImage {...props} resolveAssetUrl={resolveAssetUrl} />
}

function MarkdownAudioRenderer({
  node,
  ...props
}: MarkdownNodeProp & AudioHTMLAttributes<HTMLAudioElement>) {
  void node
  const { resolveAssetUrl } = useContext(MarkdownPreviewRenderContext)
  const resolvedSrc = resolveAssetUrl?.(props.src ?? '') ?? props.src
  return (
    <audio
      {...props}
      src={resolvedSrc ? normalizeAssetSrc(resolvedSrc) : resolvedSrc}
    />
  )
}

function MarkdownVideoRenderer({
  node,
  ...props
}: MarkdownNodeProp & VideoHTMLAttributes<HTMLVideoElement>) {
  void node
  const { resolveAssetUrl } = useContext(MarkdownPreviewRenderContext)
  const resolvedSrc = resolveAssetUrl?.(props.src ?? '') ?? props.src
  return (
    <video
      {...props}
      src={resolvedSrc ? normalizeAssetSrc(resolvedSrc) : resolvedSrc}
    />
  )
}

function MarkdownSectionRenderer({
  children,
  node,
  className,
  ...props
}: MarkdownNodeProp &
  HTMLAttributes<HTMLElement> & {
    'data-footnotes'?: boolean | string
  }) {
  void node
  if ('data-footnotes' in props) {
    return (
      <div
        {...props}
        className={`markdown-footnotes ${className ?? ''}`.trim()}
      >
        {children}
      </div>
    )
  }
  return (
    <section {...props} className={className}>
      {children}
    </section>
  )
}

function MarkdownListItemRenderer({
  children,
  node,
  ...props
}: MarkdownNodeProp &
  ClassAttributes<HTMLLIElement> &
  HTMLAttributes<HTMLLIElement>) {
  void node
  const childArray = Array.isArray(children) ? children : [children]
  const meaningfulChildren = childArray.filter(
    (child) => child !== null && child !== undefined && child !== false,
  )
  const onlyChild = meaningfulChildren[0]

  if (meaningfulChildren.length === 1 && isPlainListParagraph(onlyChild)) {
    return <li {...props}>{onlyChild.props.children}</li>
  }

  return <li {...props}>{children}</li>
}

function MarkdownBlockquoteRenderer({
  children,
  node,
  className,
  'data-line': dataLine,
  ...props
}: MarkdownNodeProp &
  ClassAttributes<HTMLQuoteElement> &
  BlockquoteHTMLAttributes<HTMLQuoteElement> & {
    'data-line'?: string
  }) {
  void node
  const shoutoutConfig = getShoutoutConfig(children)

  if (!shoutoutConfig) {
    return (
      <blockquote {...props} data-line={dataLine} className={className}>
        {children}
      </blockquote>
    )
  }

  const contentChildren = stripShoutoutMarkerFromChildren(
    children,
    shoutoutConfig,
  )

  const title = shoutoutConfig.customTitle || getSemanticShoutoutTitle(shoutoutConfig.kind)
  const CalloutIcon = (() => {
    switch (shoutoutConfig.kind) {
      case 'tip':
        return Lightbulb
      case 'important':
        return AlertCircle
      case 'warning':
      case 'orange':
        return AlertTriangle
      case 'caution':
      case 'error':
      case 'red':
        return Flame
      case 'success':
      case 'green':
        return CheckCircle2
      case 'note':
        return StickyNote
      default:
        return Info
    }
  })()

  return (
    <aside
      {...props}
      data-line={dataLine}
      data-callout={shoutoutConfig.kind}
      className={`markdown-shoutout markdown-shoutout--${shoutoutConfig.kind} ${className ?? ''}`.trim()}
    >
      {title ? (
        <p className="markdown-shoutout__title">
          <CalloutIcon className="markdown-shoutout__icon size-4 shrink-0" aria-hidden="true" />
          <span>{title}</span>
        </p>
      ) : null}
      <div className="markdown-shoutout__content">{contentChildren}</div>
    </aside>
  )
}

type HeadingRendererProps = MarkdownNodeProp &
  ClassAttributes<HTMLHeadingElement> &
  HTMLAttributes<HTMLHeadingElement> & {
    'data-kanri-generated-id'?: string
  }

function createHeadingRenderer(level: 1 | 2 | 3 | 4 | 5 | 6) {
  return function MarkdownHeadingRenderer({
    node,
    children,
    'data-kanri-generated-id': generatedId,
    ...props
  }: HeadingRendererProps) {
    void node
    const { enableHeadlineLinks } = useContext(MarkdownPreviewRenderContext)
    if (enableHeadlineLinks) {
      return (
        <Headline
          level={level}
          data-kanri-generated-id={generatedId}
          {...props}
        >
          {children}
        </Headline>
      )
    }
    const Tag = `h${level}` as const
    return <Tag {...props}>{children}</Tag>
  }
}

const MarkdownH1Renderer = createHeadingRenderer(1)
const MarkdownH2Renderer = createHeadingRenderer(2)
const MarkdownH3Renderer = createHeadingRenderer(3)
const MarkdownH4Renderer = createHeadingRenderer(4)
const MarkdownH5Renderer = createHeadingRenderer(5)
const MarkdownH6Renderer = createHeadingRenderer(6)

function MarkdownTableRenderer({
  node,
  ...props
}: MarkdownNodeProp &
  ClassAttributes<HTMLTableElement> &
  HTMLAttributes<HTMLTableElement>) {
  void node
  return (
    <div className="table-wrapper custom-scrollbar">
      <table
        {...props}
        className={`custom-scrollbar ${props.className ?? ''}`.trim()}
      />
    </div>
  )
}

function MarkdownCodeRenderer({
  node,
  ...props
}: MarkdownNodeProp &
  JSX.IntrinsicAttributes &
  ClassAttributes<HTMLElement> &
  HTMLAttributes<HTMLElement> & {
    'data-line'?: string
    'data-line-numbers'?: string | boolean
  }) {
  void node
  const { resolvedMode, mermaidSandboxRef } = useContext(
    MarkdownPreviewRenderContext,
  )
  const { className, children, 'data-line': dataLine } = props
  if (className?.includes('language-mermaid')) {
    const code = String(children ?? '').trim()
    return (
      <MermaidBlock
        code={code}
        dataLine={dataLine}
        theme={resolvedMode === 'dark' ? 'dark' : 'default'}
        sandboxRef={mermaidSandboxRef}
      />
    )
  }

  if (className?.includes('language-')) {
    return (
      <code data-line={dataLine} className={className} {...props}>
        {children}
      </code>
    )
  }
  if (children && typeof children === 'string' && children.includes('\n')) {
    return <code data-line={dataLine}>{children}</code>
  }
  return (
    <MarkdownInlineCode data-line={dataLine} className={className}>
      {children}
    </MarkdownInlineCode>
  )
}

// Static module-level component map so ReactMarkdown NEVER changes element component
// identities across parent re-renders, scroll events, theme flips, or callback updates.
const MARKDOWN_COMPONENTS: Components = {
  a: MarkdownLinkRenderer,
  img: MarkdownImgRenderer,
  audio: MarkdownAudioRenderer,
  video: MarkdownVideoRenderer,
  section: MarkdownSectionRenderer,
  li: MarkdownListItemRenderer,
  blockquote: MarkdownBlockquoteRenderer,
  h1: MarkdownH1Renderer,
  h2: MarkdownH2Renderer,
  h3: MarkdownH3Renderer,
  h4: MarkdownH4Renderer,
  h5: MarkdownH5Renderer,
  h6: MarkdownH6Renderer,
  table: MarkdownTableRenderer,
  pre: MarkdownCodeBlock,
  code: MarkdownCodeRenderer,
}

const REMARK_PLUGINS: React.ComponentProps<typeof ReactMarkdown>['remarkPlugins'] = [
  remarkFrontmatter,
  [remarkMath, { singleDollarTextMath: true }],
  remarkGfm,
  remarkFlexibleMarkers,
  remarkImageSize,
]

const REHYPE_PLUGINS: React.ComponentProps<typeof ReactMarkdown>['rehypePlugins'] = [
  rehypeRaw,
  rehypeLineNumber,
  rehypeCodeFenceLineNumbers,
  rehypeWhitelistStyles,
  [rehypeSanitize, previewSanitizeSchema],
  [rehypeKatex, { output: 'html', strict: 'ignore' }],
  [
    rehypeHighlight,
    {
      languages: syntaxHighlightLanguages,
    },
  ],
]

export default function MarkdownPreview({
  content,
  path,
  resolveAssetUrl,
  enableHeadlineLinks = true,
  showToc = false,
  tocClickable = true,
  onStickyTocChange,
  outgoingLinks,
  onCreateMissingPage,
}: Props) {
  const share = useContext(SharedAttachmentContext)
  const treeById = useTreeStore((s) => share ? null : s.byId)
  const designMode = useDesignModeStore((state) => state.mode)
  const prefersLight = useSyncExternalStore(
    (onStoreChange) => {
      if (
        typeof window === 'undefined' ||
        typeof window.matchMedia !== 'function' ||
        designMode !== 'system'
      ) {
        return () => {}
      }

      const mediaQuery = window.matchMedia('(prefers-color-scheme: light)')
      mediaQuery.addEventListener('change', onStoreChange)
      return () => {
        mediaQuery.removeEventListener('change', onStoreChange)
      }
    },
    () => {
      if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return true
      }
      return window.matchMedia('(prefers-color-scheme: light)').matches
    },
    () => true,
  )

  // Where mermaid measures labels before the SVG goes into its block.
  const mermaidSandboxRef = useRef<HTMLDivElement>(null)

  const resolvedMode =
    designMode === 'system' ? (prefersLight ? 'light' : 'dark') : designMode

  const renderContextValue = useMemo<MarkdownPreviewRenderContextValue>(
    () => ({
      path,
      resolveAssetUrl,
      onCreateMissingPage,
      enableHeadlineLinks,
      resolvedMode,
      mermaidSandboxRef,
    }),
    [path, resolveAssetUrl, onCreateMissingPage, enableHeadlineLinks, resolvedMode],
  )

  const wikiTitleIndex = useMemo(
    () => buildWikiTitleIndex(treeById ?? {}),
    [treeById],
  )

  const normalizedContent = useMemo(
    () =>
      normalizeMarkdownListIndentation(
        normalizeMarkdownBlocks(
          preprocessWikilinks(
            content,
            (title) => wikiTitleIndex.get(title.toLowerCase()) ?? [],
            outgoingLinks,
          ),
        ),
      ),
    [content, wikiTitleIndex, outgoingLinks],
  )

  const tocEntries = useMemo(
    () => (showToc ? extractTocEntries(normalizedContent) : []),
    [showToc, normalizedContent],
  )

  const inFlowRef = useRef<HTMLDivElement>(null)
  const [showStickyToc, setShowStickyToc] = useState(false)
  const showInlineToc = showToc && tocEntries.length > 3 && !showStickyToc
  // Feed the headings only while the inline dropdown is mounted, so its
  // scroll spy listens exactly as long as the dropdown is visible.
  const inlineTocEntries = useMemo(
    () => (showInlineToc ? tocEntries : []),
    [showInlineToc, tocEntries],
  )
  const inlineTocSection = useHeadingsSection(inlineTocEntries, {
    clickable: tocClickable,
  })
  const inlineTocSections = useMemo(
    () => [inlineTocSection],
    [inlineTocSection],
  )

  useEffect(() => {
    if (!showToc || tocEntries.length <= 3) return
    const el = inFlowRef.current
    if (!el) return
    const root = findScrollParent(el)
    const observer = new IntersectionObserver(
      ([entry]) => {
        const sticky = !entry.isIntersecting
        setShowStickyToc(sticky)
        onStickyTocChange?.(sticky)
      },
      { root, threshold: 0 },
    )
    observer.observe(el)
    return () => observer.disconnect()
  }, [showToc, tocEntries.length, onStickyTocChange])

  // Memoized on the resolved markdown string + static MARKDOWN_COMPONENTS: tree updates,
  // scroll events, or callback identity updates never re-parse or unmount embedded children.
  const markdownBody = useMemo(
    () => (
      <MarkdownPreviewErrorBoundary resetKey={`${path ?? ''}:${content}`}>
        <div data-markdown-gallery-root="">
          <ReactMarkdown
            remarkPlugins={REMARK_PLUGINS}
            rehypePlugins={REHYPE_PLUGINS}
            components={MARKDOWN_COMPONENTS}
            urlTransform={transformMarkdownUrl}
          >
            {normalizedContent}
          </ReactMarkdown>
          <div ref={mermaidSandboxRef}></div>
        </div>
      </MarkdownPreviewErrorBoundary>
    ),
    [normalizedContent, path, content],
  )

  if (!showToc || tocEntries.length <= 3) {
    return (
      <MarkdownPreviewRenderContext.Provider value={renderContextValue}>
        {markdownBody}
      </MarkdownPreviewRenderContext.Provider>
    )
  }

  return (
    <MarkdownPreviewRenderContext.Provider value={renderContextValue}>
      <div ref={inFlowRef} className="print:hidden">
        {!showStickyToc && (
          <div className="markdown-preview__toc-inline mb-2 flex sm:mb-4">
            <TocDropdownButton sections={inlineTocSections} />
          </div>
        )}
      </div>
      {markdownBody}
    </MarkdownPreviewRenderContext.Provider>
  )
}
