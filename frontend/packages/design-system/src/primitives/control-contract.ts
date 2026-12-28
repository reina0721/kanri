import { DirectionProvider as BaseDirectionProvider } from '@base-ui/react/direction-provider'
import {
  createContext,
  createElement,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type AriaAttributes,
  type CSSProperties,
  type MouseEventHandler,
  type ReactNode,
  type Ref,
} from 'react'
import {
  ensureDocumentRippleDelegation,
  isReducedMotionPreferred,
} from '../motion/ripple.ts'

export type ControlSize = 'sm' | 'md' | 'lg'

export interface DirectionProviderProps {
  readonly direction: 'ltr' | 'rtl'
  readonly children: ReactNode
}

/**
 * Encapsulates `@base-ui/react/direction-provider` inside `@kanri/design-system`
 * so consumer workspaces (`app-shell`, `domains`, `apps`) inherit LTR/RTL popup & roving
 * keyboard geometry without importing `@base-ui/react` directly.
 */
export function DirectionProvider({ direction, children }: DirectionProviderProps) {
  return createElement(BaseDirectionProvider, { direction }, children)
}

export interface DesignSystemLinkRenderProps {
  readonly id?: string
  readonly title?: string
  readonly href: string
  readonly target?: string
  readonly rel?: string
  readonly className?: string
  readonly style?: CSSProperties
  readonly onClick?: MouseEventHandler<HTMLAnchorElement>
  readonly 'aria-label'?: string
  readonly 'aria-disabled'?: boolean
  readonly 'aria-busy'?: boolean
  readonly 'aria-current'?: AriaAttributes['aria-current']
  readonly tabIndex?: number
  readonly 'data-testid'?: string
  readonly 'data-loading'?: string
  readonly 'data-dkf-ripple'?: string
  readonly 'data-dkf-ripple-host'?: string
  readonly 'data-dkf-ripple-tone'?: string
  readonly 'data-dkf-ripple-centered'?: string
  readonly 'data-dkf-ripple-layer'?: string
  readonly 'data-dkf-ripple-passthrough'?: 'true'
  readonly 'data-interactive'?: string
  readonly 'data-checked'?: string
  readonly 'data-duplicate'?: string
  readonly ref?: Ref<HTMLAnchorElement>
  readonly children: ReactNode
}

export type DesignSystemLinkRenderer = (props: DesignSystemLinkRenderProps) => ReactNode

const DesignSystemLinkContext = createContext<DesignSystemLinkRenderer | null>(null)

export function DesignSystemLinkProvider({
  renderLink,
  children,
}: {
  readonly renderLink: DesignSystemLinkRenderer | null
  readonly children: ReactNode
}) {
  return createElement(DesignSystemLinkContext.Provider, { value: renderLink }, children)
}

export function useDesignSystemLinkRenderer(): DesignSystemLinkRenderer | null {
  return useContext(DesignSystemLinkContext)
}

export function isExternalHref(href: string, target?: string): boolean {
  if (target && target !== '_self') return true
  if (href.startsWith('#')) return true
  return /^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(href)
}

/**
 * Renders an internal SPA link via the host router's `renderLink` adapter when available,
 * and falls back cleanly to a native `<a>` element for external URLs, anchors, or SSR tests.
 */
export function renderDesignSystemLink(
  renderLink: DesignSystemLinkRenderer | null,
  props: DesignSystemLinkRenderProps,
): ReactNode {
  if (renderLink && !isExternalHref(props.href, props.target)) {
    return renderLink(props)
  }
  return createElement('a', props, props.children)
}

export interface DesignSystemMessages {
  readonly close: string
  readonly cancel: string
  readonly confirm: string
  readonly retry: string
  readonly clear: string
  readonly copy: string
  readonly copied: string
  readonly loading: string
  readonly showPassword: string
  readonly hidePassword: string
  readonly sendCode: string
  readonly resendCode: string
  readonly noMatches: string
  readonly searchPlaceholder: string
  readonly prevPage: string
  readonly nextPage: string
  readonly jumpToPage: string
  readonly fastPrevPages: string
  readonly fastNextPages: string
  readonly paginationLabel: string
  readonly spoilerHint: string
  readonly tagPlaceholder: string
  readonly addTag: string
  readonly removeTag: string
  readonly duplicateTagHint: string
  readonly maxTagsHint: string
  readonly dropFileHint: string
  readonly rechooseFile: string
  readonly removeFile: string
  readonly fileTooLarge: string
  readonly decrease: string
  readonly increase: string
  readonly kaomojiTab: string
  readonly sparkleTab: string
  readonly emojiTab: string
  readonly recentTab: string
  readonly zoomIn: string
  readonly zoomOut: string
  readonly resetZoom: string
  readonly lightboxHint: string
  readonly today: string
  readonly now: string
  readonly hours: string
  readonly minutes: string
  readonly seconds: string
  readonly cropRotate: string
  readonly cropReset: string
  readonly cropConfirm: string
  readonly writeTab: string
  readonly previewTab: string
  readonly bold: string
  readonly italic: string
  readonly strikethrough: string
  readonly spoiler: string
  readonly mention: string
  readonly timecode: string
  readonly mediaLoadError: string
  readonly mediaRevealSpoiler: string
  readonly discardChangesTitle: string
  readonly discardChangesDesc: string
  readonly discardChangesConfirm: string
  readonly keepEditing: string
  readonly holdToConfirmHint: string
  readonly stageBooting: string
  readonly stageRefreshing: string
  readonly feedLoadMore: string
  readonly feedLoadingMore: string
  readonly feedLoadMoreError: string
  readonly feedReachedEnd: string
  readonly emptyClearFilters: string
  readonly errorSectionTitle: string
  readonly errorSectionDesc: string
  readonly errorVersionSkewTitle: string
  readonly errorVersionSkewDesc: string
  readonly errorReloadApp: string
  readonly alertTitle: string
  readonly calendarView: string
  readonly wheelView: string
  readonly datePickerLabel: string
  readonly datePickerModeLabel: string
  readonly clockTimeLabel: string
  readonly mediaTimecodeLabel: string
  readonly commentPlaceholder: string
  readonly commentModeLabel: string
  readonly commentDefaultText: string
  readonly commentBoldText: string
  readonly commentItalicText: string
  readonly commentStrikeText: string
  readonly commentSpoilerText: string
  readonly selectPlaceholder: string
  readonly comboboxLabel: string
  readonly checkboxLabel: string
  readonly selectableCardLabel: string
  readonly toggleSwitchLabel: string
  readonly sliderLabel: string
  readonly sliderRangeStart: string
  readonly sliderRangeEnd: string
  readonly verificationCodeLabel: string
  readonly tagInputLabel: string
  readonly numberInputLabel: string
  readonly selectedFileLabel: string
  readonly breadcrumbLabel: string
  readonly sortOrderLabel: string
  readonly kaomojiCategoriesLabel: string
  readonly progressLabel: string
  readonly tagDefaultPlaceholder: string
  readonly editTagLabel: string
  readonly colorPlaneLabel: string
  readonly colorHueLabel: string
  readonly colorOpacityLabel: string
  readonly colorModelLabel: string
  readonly colorRedLabel: string
  readonly colorGreenLabel: string
  readonly colorBlueLabel: string
  readonly colorHueDegLabel: string
  readonly colorSaturationLabel: string
  readonly colorLightnessLabel: string
  readonly colorBrightnessLabel: string
  readonly colorHexLabel: string
  readonly cropSourceAlt: string
  readonly cropBoxLabel: string
  readonly cropAspectLabel: string
  readonly cropZoomLabel: string
  readonly cropAspectAvatar: string
  readonly cropAspectCover: string
  readonly cropAspectBanner: string
  readonly cropAspectFree: string
}

export const DEFAULT_DESIGN_SYSTEM_MESSAGES: DesignSystemMessages = {
  close: '关闭',
  cancel: '取消',
  confirm: '确认',
  retry: '重试',
  clear: '清空输入',
  copy: '复制',
  copied: '已复制',
  loading: '加载中⋯⋯',
  showPassword: '显示密码',
  hidePassword: '隐藏密码',
  sendCode: '获取验证码',
  resendCode: '重新发送',
  noMatches: '没有找到匹配项',
  searchPlaceholder: '搜索或选择⋯⋯',
  prevPage: '上一页',
  nextPage: '下一页',
  jumpToPage: '跳转至指定页码',
  fastPrevPages: '向前快退 5 页',
  fastNextPages: '向后快进 5 页',
  paginationLabel: '分页导航',
  spoilerHint: '点击或悬停揭开剧透内容',
  tagPlaceholder: '输入标签后按回车添加⋯⋯',
  addTag: '添加标签',
  removeTag: '移除标签',
  duplicateTagHint: '该标签已存在',
  maxTagsHint: '已达标签数量上限',
  dropFileHint: '点击选择或将文件拖拽至此处',
  rechooseFile: '重新选择',
  removeFile: '移除文件',
  fileTooLarge: '文件体积超出上限',
  decrease: '减少',
  increase: '增加',
  kaomojiTab: '颜文字',
  sparkleTab: '应援',
  emojiTab: '表情',
  recentTab: '最近',
  zoomIn: '放大画面',
  zoomOut: '缩小画面',
  resetZoom: '还原缩放',
  lightboxHint: '← / → 切换 · 滚轮或双击焦点缩放 · 拖拽平移',
  today: '今天',
  now: '此刻',
  hours: '时',
  minutes: '分',
  seconds: '秒',
  cropRotate: '旋转 90°',
  cropReset: '重置选区',
  cropConfirm: '应用裁剪',
  writeTab: '编辑',
  previewTab: '预览',
  bold: '加粗',
  italic: '斜体',
  strikethrough: '删除线',
  spoiler: '剧透黑幕',
  mention: '提及创作者',
  timecode: '插入时间点',
  mediaLoadError: '画面暂不可用',
  mediaRevealSpoiler: '点击查看敏感/剧透画面',
  discardChangesTitle: '放弃未保存的修改？',
  discardChangesDesc: '直接关闭会丢失当前已填写的内容。',
  discardChangesConfirm: '放弃并关闭',
  keepEditing: '继续编辑',
  holdToConfirmHint: '按住按钮直至进度条填满以确认操作',
  stageBooting: '正在准备创作舞台⋯⋯',
  stageRefreshing: '正在同步最新内容⋯⋯',
  feedLoadMore: '加载更多作品',
  feedLoadingMore: '正在探索下一批创作⋯⋯',
  feedLoadMoreError: '下一页加载遇到了一点波折，已保留当前已刷出的作品',
  feedReachedEnd: '已经逛到这片星空的尽头啦 ✦ 不妨换个分区继续探索',
  emptyClearFilters: '清空全部筛选',
  errorSectionTitle: '该区块暂时出了点小状况',
  errorSectionDesc: '外层导航与其他内容仍可正常使用，点击下方按钮即可原位重新加载',
  errorVersionSkewTitle: '检测到舞台已发布新版本',
  errorVersionSkewDesc: '页面资源已完成更新，轻点刷新即可平滑续接当前浏览位置',
  errorReloadApp: '立即刷新继续',
  alertTitle: 'DokiDoki 提示您',
  calendarView: '日历',
  wheelView: '滚轮',
  datePickerLabel: '日期选择器',
  datePickerModeLabel: '日期选择模式',
  clockTimeLabel: '时钟时间',
  mediaTimecodeLabel: '媒体时间码',
  commentPlaceholder: '写下你的高能评论、分镜考据或时间点打卡⋯⋯',
  commentModeLabel: '评论编辑模式',
  commentDefaultText: '文本',
  commentBoldText: '重点',
  commentItalicText: '斜体',
  commentStrikeText: '划掉',
  commentSpoilerText: '剧透内容',
  selectPlaceholder: '请选择⋯⋯',
  comboboxLabel: '组合选择器',
  checkboxLabel: '复选框',
  selectableCardLabel: '可选卡片',
  toggleSwitchLabel: '切换开关',
  sliderLabel: '滑动调节',
  sliderRangeStart: '范围起点',
  sliderRangeEnd: '范围终点',
  verificationCodeLabel: '验证码',
  tagInputLabel: '标签输入',
  numberInputLabel: '数值输入',
  selectedFileLabel: '已选文件',
  breadcrumbLabel: '面包屑导航',
  sortOrderLabel: '排序方式',
  kaomojiCategoriesLabel: '颜文字与表情分类',
  progressLabel: '进度',
  tagDefaultPlaceholder: '标签⋯⋯',
  editTagLabel: '编辑标签',
  colorPlaneLabel: '饱和度与明度平面',
  colorHueLabel: '色相',
  colorOpacityLabel: '不透明度',
  colorModelLabel: '色彩空间模式',
  colorRedLabel: '红色通道',
  colorGreenLabel: '绿色通道',
  colorBlueLabel: '蓝色通道',
  colorHueDegLabel: '色相角度',
  colorSaturationLabel: '饱和度',
  colorLightnessLabel: '亮度',
  colorBrightnessLabel: '明度',
  colorHexLabel: 'HEX 色值',
  cropSourceAlt: '待裁剪图片',
  cropBoxLabel: '裁剪选区',
  cropAspectLabel: '裁剪比例',
  cropZoomLabel: '画面缩放',
  cropAspectAvatar: '1:1 头像',
  cropAspectCover: '16:9 封面',
  cropAspectBanner: '3:1 头图',
  cropAspectFree: '自由',
}

const DesignSystemMessagesContext = createContext<DesignSystemMessages>(
  DEFAULT_DESIGN_SYSTEM_MESSAGES,
)

export function DesignSystemMessagesProvider({
  messages,
  children,
}: {
  readonly messages: Partial<DesignSystemMessages>
  readonly children: ReactNode
}) {
  const merged = useMemo<DesignSystemMessages>(
    () => ({ ...DEFAULT_DESIGN_SYSTEM_MESSAGES, ...messages }),
    [messages],
  )
  return createElement(DesignSystemMessagesContext.Provider, { value: merged }, children)
}

export function useDesignSystemMessages(): DesignSystemMessages {
  return useContext(DesignSystemMessagesContext)
}

export interface DesignSystemRuntimeConfig {
  readonly shouldBypassViewTransition?: () => boolean
  readonly confirmDiscardChanges?: (options: {
    readonly title: string
    readonly description: string
    readonly confirmLabel: string
    readonly cancelLabel: string
  }) => Promise<boolean>
}

const DesignSystemRuntimeContext = createContext<DesignSystemRuntimeConfig>({})

export function useDesignSystemRuntime(): DesignSystemRuntimeConfig {
  return useContext(DesignSystemRuntimeContext)
}

export interface DesignSystemProviderProps {
  readonly direction?: 'ltr' | 'rtl'
  readonly locale?: string
  readonly ports?: unknown
  readonly messages?: Partial<DesignSystemMessages>
  readonly renderLink?: DesignSystemLinkRenderer | null
  readonly runtime?: DesignSystemRuntimeConfig
  readonly children: ReactNode
}

/**
 * Top-level design-system runtime provider bridging RTL directionality, localized messages,
 * client-side SPA link navigation (`renderLink`), view-transition/confirm hooks, and O(1) ripple delegation.
 */
export function DesignSystemProvider({
  direction = 'ltr',
  messages,
  renderLink = null,
  runtime,
  children,
}: DesignSystemProviderProps) {
  useEffect(() => {
    ensureDocumentRippleDelegation(document)
    document.documentElement.dataset.dkfHydrated = 'true'
  }, [])

  const runtimeValue = useMemo<DesignSystemRuntimeConfig>(() => runtime ?? {}, [runtime])

  let content: ReactNode = children
  content = createElement(DesignSystemRuntimeContext.Provider, { value: runtimeValue, children: content })
  if (renderLink !== null) {
    content = createElement(DesignSystemLinkProvider, { renderLink, children: content })
  }
  if (messages) {
    content = createElement(DesignSystemMessagesProvider, { messages, children: content })
  }
  return createElement(DirectionProvider, { direction, children: content })
}

export interface DkfFieldContextValue {
  readonly controlId: string
  readonly labelId: string
  readonly descriptionId?: string
  readonly errorId?: string
  readonly errorText?: string
  readonly invalid: boolean
  readonly disabled: boolean
  readonly required: boolean
  readonly setFocusTarget: (el: HTMLElement | null) => void
}

export const DkfFieldContext = createContext<DkfFieldContextValue | null>(null)

export interface UseFieldControlOptions {
  readonly id?: string
  readonly invalid?: boolean | string
  readonly disabled?: boolean
  readonly required?: boolean
  readonly ariaDescribedBy?: string
}

export interface ResolvedFieldControlProps {
  readonly id: string | undefined
  readonly labelId: string | undefined
  readonly invalid: boolean
  readonly inlineErrorText: string | undefined
  readonly disabled: boolean
  readonly required: boolean
  readonly ariaDescribedBy: string | undefined
  readonly bindFocusTarget: (el: HTMLElement | null) => void
}

/**
 * Bridges native & composite controls (`TextField`, `Textarea`, `Select`, `Combobox`,
 * `Autocomplete`, `NumberField`, `OtpInput`, `TagInput`, `DateTimePicker`, `FileDropzone`)
 * with `<Field>`:
 * - Clicking `<Field label>` deterministically focuses the inner primary control element.
 * - `invalid`, `disabled`, `required`, and `aria-describedby` propagate automatically without duplicate props.
 */
export function useFieldControl(options: UseFieldControlOptions = {}): ResolvedFieldControlProps {
  const ctx = useContext(DkfFieldContext)
  const targetRef = useRef<HTMLElement | null>(null)

  const id = options.id ?? ctx?.controlId
  const invalid = Boolean(options.invalid) || Boolean(ctx?.invalid)
  const inlineErrorText =
    typeof options.invalid === 'string' && options.invalid.trim().length > 0
      ? options.invalid
      : ctx?.errorText
  const disabled = Boolean(options.disabled) || Boolean(ctx?.disabled)
  const required = Boolean(options.required) || Boolean(ctx?.required)

  const describedByParts = [
    options.ariaDescribedBy,
    ctx?.errorId,
    ctx?.descriptionId,
  ].filter((part): part is string => Boolean(part))
  const ariaDescribedBy = describedByParts.length > 0 ? describedByParts.join(' ') : undefined

  const bindFocusTarget = useCallback(
    (el: HTMLElement | null) => {
      targetRef.current = el
      ctx?.setFocusTarget(el)
    },
    [ctx],
  )

  useEffect(() => {
    return () => {
      ctx?.setFocusTarget(null)
    }
  }, [ctx])

  return {
    id,
    labelId: ctx?.labelId,
    invalid,
    inlineErrorText,
    disabled,
    required,
    ariaDescribedBy,
    bindFocusTarget,
  }
}

/**
 * Shared validation headshake parity hook consumed across all form & selection primitives.
 * Alternates `'odd' | 'even'` keyframes so repeated validation failures re-trigger with zero reflow.
 */
export function useValidationShake(externalTrigger = 0): {
  readonly shakeParity: 'odd' | 'even' | undefined
  readonly triggerShake: () => void
} {
  const [internalCount, setInternalCount] = useState(0)
  const triggerShake = useCallback(() => {
    setInternalCount(c => c + 1)
  }, [])
  const total = internalCount + (externalTrigger > 0 ? externalTrigger : 0)
  const shakeParity = total > 0 ? (total % 2 === 1 ? 'odd' : 'even') : undefined
  return { shakeParity, triggerShake }
}

let activeVkbConsumers = 0

/**
 * Tracks mobile soft-keyboard occlusion via `window.visualViewport` while a modal/drawer is open,
 * writing `--dkf-vkb-inset` onto `document.documentElement` so inputs and footers stay clear of the keyboard.
 */
export function useVisualViewportOffset(active: boolean): void {
  useEffect(() => {
    if (!active || typeof window === 'undefined' || !window.visualViewport) return
    const vv = window.visualViewport
    const root = document.documentElement
    activeVkbConsumers += 1

    const sync = () => {
      const keyboardHeight = Math.max(
        0,
        Math.round(window.innerHeight - vv.height - vv.offsetTop),
      )
      // Ignore trivial browser chrome resize jitter (< 96px)
      const inset = keyboardHeight >= 96 ? keyboardHeight : 0
      root.style.setProperty('--dkf-vkb-inset', `${inset}px`)
    }

    sync()
    vv.addEventListener('resize', sync)
    vv.addEventListener('scroll', sync)
    return () => {
      vv.removeEventListener('resize', sync)
      vv.removeEventListener('scroll', sync)
      activeVkbConsumers = Math.max(0, activeVkbConsumers - 1)
      if (activeVkbConsumers === 0) {
        root.style.setProperty('--dkf-vkb-inset', '0px')
      }
    }
  }, [active])
}

export function isElementRtl(el: HTMLElement | null): boolean {
  if (!el) return false
  if (el.closest('[dir="rtl"]')) return true
  if (typeof window !== 'undefined' && typeof window.getComputedStyle === 'function') {
    return window.getComputedStyle(el).direction === 'rtl'
  }
  return false
}

export function resolveTestId(
  testId?: string,
  restProps?: Readonly<Record<string, unknown>>,
  fallback?: string,
): string | undefined {
  if (testId) return testId
  const raw = restProps?.['data-testid']
  if (typeof raw === 'string' && raw.length > 0) return raw
  return fallback
}

/**
 * Zero-CLS bold label width reservation shared by `ToggleButton`, `PillSwitcher`,
 * and `Segmented`: overlays visible text over an `aria-hidden` bold sizer in a `1 / 1`
 * inline-grid cell so font-weight transitions never cause horizontal layout shift.
 */
export function LabelReserve({
  children,
  className,
}: {
  readonly children: ReactNode
  readonly className?: string
}) {
  return createElement(
    'span',
    { className: className ? `dkf-label-reserve ${className}` : 'dkf-label-reserve' },
    createElement('span', { className: 'dkf-label-reserve__text' }, children),
    createElement('span', { 'aria-hidden': 'true', className: 'dkf-label-reserve__sizer' }, children),
  )
}

export interface ImeGuardHandle {
  readonly onCompositionEnd: () => void
  readonly isImeEvent: (event: {
    readonly nativeEvent: Event
    readonly keyCode?: number
  }) => boolean
}

/**
 * Shared CJK IME composition guard consumed across all text-input primitives.
 * Protects `Enter` / `Escape` / formatting shortcuts against premature firing while
 * composing (`isComposing`, legacy `keyCode === 229`, and a 16ms Safari/WebKit tail window).
 */
export function useImeGuard(tailWindowMs = 16): ImeGuardHandle {
  const compositionEndedAtRef = useRef(-1000)

  const onCompositionEnd = useCallback(() => {
    compositionEndedAtRef.current = performance.now()
  }, [])

  const isImeEvent = useCallback(
    (event: { readonly nativeEvent: Event; readonly keyCode?: number }) => {
      const nativeEvent = event.nativeEvent as globalThis.KeyboardEvent
      const recentlyEndedIme = performance.now() - compositionEndedAtRef.current < tailWindowMs
      return Boolean(nativeEvent.isComposing || event.keyCode === 229 || recentlyEndedIme)
    },
    [tailWindowMs],
  )

  return useMemo(() => ({ onCompositionEnd, isImeEvent }), [onCompositionEnd, isImeEvent])
}

function shallowEqualOverlayValue<T>(a: T, b: T): boolean {
  if (Object.is(a, b)) return true
  if (typeof a !== 'object' || a === null || typeof b !== 'object' || b === null) return false
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false
    for (let i = 0; i < a.length; i += 1) {
      if (!Object.is(a[i], b[i])) return false
    }
    return true
  }
  const recA = a as Record<string, unknown>
  const recB = b as Record<string, unknown>
  const keysA = Object.keys(recA)
  if (keysA.length !== Object.keys(recB).length) return false
  for (const key of keysA) {
    if (!Object.is(recA[key], recB[key])) return false
  }
  return true
}

/**
 * Retains the last open presentation snapshot (record, array, or primitive) while an overlay
 * or transient surface plays its `[data-ending-style]` exit transition (`open === false`),
 * preventing template fallback flashes or root swaps mid-exit.
 * Invoke `clearRetained()` from `onOpenChangeComplete(false)` to release memory once unmounted.
 */
export function useRetainedOverlayValue<T>(
  open: boolean,
  live: T,
): { readonly value: T; readonly clearRetained: () => void } {
  const [retained, setRetained] = useState<T | null>(() => (open ? live : null))

  if (open && (retained === null || !shallowEqualOverlayValue(retained, live))) {
    setRetained(live)
  }

  const clearRetained = useCallback(() => {
    setRetained(null)
  }, [])

  return {
    value: open ? live : (retained ?? live),
    clearRetained,
  }
}

/**
 * Shared render-time guard for React 19 `<ViewTransition>` primitives (`SharedStageElement`,
 * `FluidCollection`, `FluidItem`): returns `true` when browser back-swipe/popstate bypass is
 * active or reduced-motion is preferred.
 */
export function useViewTransitionBypass(): boolean {
  const runtime = useDesignSystemRuntime()
  return (
    Boolean(runtime.shouldBypassViewTransition?.()) ||
    (typeof document !== 'undefined' && isReducedMotionPreferred(document))
  )
}

export interface PointerDragCaptureHandle {
  readonly acquire: (el: HTMLElement | null, pointerId: number) => void
  readonly release: (el?: HTMLElement | null, pointerId?: number) => void
  readonly isCaptured: (el: HTMLElement | null, pointerId: number) => boolean
  readonly hasActiveCapture: () => boolean
}

/**
 * Shared pointer-capture lifecycle hook for direct-drag controls (`Switch`, `CapsuleSlider`,
 * `ColorPicker`, `ImageCropper`, `Lightbox`):
 * - Wraps `setPointerCapture` / `releasePointerCapture` safely for synthetic test events.
 * - Listens to `window.blur` and unmount so switching tabs or losing OS focus never leaves
 *   a stuck drag session or stale transform behind.
 */
export function usePointerDragCapture(onAbort?: () => void): PointerDragCaptureHandle {
  const capturesRef = useRef(new Map<number, HTMLElement>())
  const onAbortRef = useRef(onAbort)
  onAbortRef.current = onAbort

  const release = useCallback((el?: HTMLElement | null, pointerId?: number) => {
    if (pointerId !== undefined) {
      const target = el ?? capturesRef.current.get(pointerId) ?? null
      capturesRef.current.delete(pointerId)
      try {
        if (target?.hasPointerCapture?.(pointerId)) {
          target.releasePointerCapture?.(pointerId)
        }
      } catch {
        // Safe cleanup for synthetic or already-released pointer ids
      }
      return
    }
    for (const [id, target] of capturesRef.current) {
      try {
        if (target.hasPointerCapture?.(id)) {
          target.releasePointerCapture?.(id)
        }
      } catch {
        // Safe cleanup for synthetic pointers
      }
    }
    capturesRef.current.clear()
  }, [])

  const acquire = useCallback((el: HTMLElement | null, pointerId: number) => {
    if (!el) return
    capturesRef.current.set(pointerId, el)
    try {
      el.setPointerCapture?.(pointerId)
    } catch {
      // Ignore synthetic pointer ids in unit tests
    }
  }, [])

  const isCaptured = useCallback((el: HTMLElement | null, pointerId: number) => {
    return Boolean(capturesRef.current.has(pointerId) || el?.hasPointerCapture?.(pointerId))
  }, [])

  const hasActiveCapture = useCallback(() => capturesRef.current.size > 0, [])

  useEffect(() => {
    if (typeof window === 'undefined') return
    const handleWindowBlur = () => {
      if (capturesRef.current.size === 0) return
      release()
      onAbortRef.current?.()
    }
    window.addEventListener('blur', handleWindowBlur)
    return () => {
      window.removeEventListener('blur', handleWindowBlur)
      release()
    }
  }, [release])

  return useMemo(
    () => ({ acquire, release, isCaptured, hasActiveCapture }),
    [acquire, hasActiveCapture, isCaptured, release],
  )
}
