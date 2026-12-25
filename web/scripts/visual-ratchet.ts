/**
 * Kanri Web 开发期光学与触觉视觉自检工具（Visual Ratchet）。
 *
 * 工作流：
 * 1. 使用 Playwright 在桌面端（1440x900 @2x）与移动端（390x844 @2x）视口下，
 *    自动采集目标路由/组件的静态态、Hover 态、复合卡片子区 Hover 礼让态、Active 按压态
 *    与 Modal 弹出态高清 PNG 截图，同时断言零浏览器控制台报错与零未捕获异常。
 * 2. 将所有视口截图与轻量 DOM 光学遥测打包为单次共享 `input`，调用 Google AI Studio
 *    `gemini-decision-2`（Decisions API，v1beta，0 output tokens），一次前向计费并发评估
 *    10 项校准判定（9 项 `noul` 校准概率 + 1 项 1–10 线性 `score` 量表）。
 * 3. 按门槛（整体器物温度与呼吸感 < 8.8、任意单项异常概率 > 0.20 或存在控制台报错）
 *    输出结构化回炉清单，并支持按轮次（默认建议跑满 2 轮爬山自检）输出与上一轮的指标变化。
 *
 * 依据文档：
 * - Google AI Studio Decisions API (v1beta, `@google/genai` >= 3.2.0, 已对照 3.12.0 `.d.ts` 核实)
 * - `web/docs/architecture/interaction-details-and-invariants.md`
 * - `.agents/skills/style-luminous-acrylic-expressive/SKILL.md`
 *
 * 运行前置（Linux 环境 `web/` 下）：
 *   pnpm add -D @google/genai playwright
 *   pnpm exec playwright install chromium
 *   export GEMINI_API_KEY="your-key"
 *
 * 示例：
 *   pnpm run visual:ratchet -- --url http://localhost:5173/spaces/demo --round 1
 *   pnpm run visual:ratchet -- --url http://localhost:5173/spaces/demo --component "[data-testid='folder-grid']" --modal-trigger "[data-testid='new-doc-btn']" --round 2
 */

import { mkdir, readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

// ---------------------------------------------------------------------------
// 1. Verified @google/genai (>=3.2.0 / 3.12.0) Decisions API Type Contracts
// ---------------------------------------------------------------------------

export type DecisionMediaResolution = 'low' | 'medium' | 'high' | 'ultra_high'

export type DecisionTextContent = {
  type: 'text'
  text: string
}

export type DecisionImageContent = {
  type: 'image'
  data?: string
  uri?: string
  mime_type?: 'image/png' | 'image/jpeg' | 'image/webp' | (string & {})
  resolution?: DecisionMediaResolution
}

export type DecisionInputContent = DecisionTextContent | DecisionImageContent

export type DecisionNoulCriteria = {
  true_description?: string
  false_description?: string
}

export type DecisionNoulQuestion = {
  type: 'noul'
  instructions: string
  criteria?: DecisionNoulCriteria
}

export type DecisionChoiceQuestion = {
  type: 'choice'
  instructions: string
  criteria: Record<string, string>
}

export type DecisionScoreQuestion = {
  type: 'score'
  instructions: string
  /**
   * 0-based ordered rubric levels from lowest (index 0) to highest (index K-1).
   * The API returns `score = sum_k (k * probabilities[k])` in `[0, K-1]`.
   */
  criteria: string[]
}

export type DecisionQuestion =
  | DecisionNoulQuestion
  | DecisionChoiceQuestion
  | DecisionScoreQuestion

export type CreateDecisionRequest = {
  model: string
  input: DecisionInputContent | DecisionInputContent[] | string
  questions: Record<string, DecisionQuestion>
}

export type DecisionNoulAnswer = {
  type: 'noul'
  /** Calibrated P(true) in [0, 1] (full [0, 1] range on gemini-decision-2). */
  noul: number
  /** Closed-world confidence max(noul, 1 - noul) in [0, 1]. */
  confidence: number
}

export type DecisionChoiceAnswer = {
  type: 'choice'
  choice: string
  probabilities: Record<string, number>
  confidence: number
}

export type DecisionScoreAnswer = {
  type: 'score'
  /** Probability-weighted expected 0-based level index in [0, criteria.length - 1]. */
  score: number
  legend: Record<string, string>
  probabilities: Record<string, number>
  /** Spread-aware confidence in [0, 1] on gemini-decision-2. */
  confidence: number
}

export type DecisionAnswer =
  | DecisionNoulAnswer
  | DecisionChoiceAnswer
  | DecisionScoreAnswer

export type DecisionModalityTokens = {
  modality?: string
  tokens?: number
}

export type DecisionUsage = {
  total_input_tokens?: number
  input_tokens_by_modality?: DecisionModalityTokens[]
  total_output_tokens?: number
  total_tokens?: number
}

export type DecisionPromptFeedback = {
  block_reason?: string
  block_reason_message?: string
}

export type CreateDecisionResponse = {
  answers?: Record<string, DecisionAnswer>
  prompt_feedback?: DecisionPromptFeedback
  usage?: DecisionUsage
}

export interface DecisionsApiClient {
  decisions: {
    create(
      params: CreateDecisionRequest & { api_version?: string },
      options?: { timeout?: number },
    ): Promise<CreateDecisionResponse>
  }
}

// ---------------------------------------------------------------------------
// 2. Capture, Telemetry, Configuration & Report Types
// ---------------------------------------------------------------------------

export type ViewportName = 'desktop' | 'mobile'

export type CaptureStateName =
  | 'static'
  | 'hover'
  | 'sub-hover'
  | 'active'
  | 'modal'

export type VisualRatchetCliConfig = {
  url: string
  routeSlug: string
  componentSelector?: string
  hoverSelector?: string
  subHoverSelector?: string
  activeSelector?: string
  modalTriggerSelector?: string
  modalSelector?: string
  waitForSelector?: string
  storageStatePath?: string
  theme: 'light' | 'dark'
  locale: string
  viewports: ViewportName[]
  resolution: DecisionMediaResolution
  model: string
  minScore: number
  maxAnomaly: number
  round: number
  recommendedRounds: number
  settleMs: number
  timeoutMs: number
  strictStates: boolean
  dryRun: boolean
  jsonOutput: boolean
  outDir: string
  allowConsolePatterns: string[]
}

export type CapturedFrame = {
  viewport: ViewportName
  viewportSize: { width: number; height: number; deviceScaleFactor: number }
  state: CaptureStateName
  selectorUsed?: string
  filePath: string
  mimeType: 'image/png'
  byteLength: number
  base64: string
  notes?: string
}

export type SkippedFrame = {
  viewport: ViewportName
  state: CaptureStateName
  reason: string
}

export type ConsoleIssue = {
  viewport: ViewportName
  kind: 'console.error' | 'pageerror'
  message: string
  location?: string
}

export type NetworkFailure = {
  viewport: ViewportName
  url: string
  method: string
  failureText: string
}

export type CjkEllipsisAudit = {
  centeredEllipsisCount: number
  baselineEllipsisCount: number
  sampleBaselineOffenders: string[]
}

export type ActiveShadowAudit = {
  selector?: string
  restBoxShadow?: string
  hoverBoxShadow?: string
  activeBoxShadow?: string
  collapsedToNone?: boolean
}

export type FocusDeferenceAudit = {
  cardSelector?: string
  subActionSelector?: string
  staticTitleColor?: string
  cardHoverTitleColor?: string
  subActionHoverTitleColor?: string
  staticCardBorder?: string
  cardHoverCardBorder?: string
  subActionHoverCardBorder?: string
  titleDeferred?: boolean
}

export type ViewportTelemetry = {
  viewport: ViewportName
  width: number
  height: number
  rootLang: string
  colorScheme: string
  rootBackground: string
  horizontalOverflowPx: number
  nestedHardBorderPanels: number
  cjkEllipsis: CjkEllipsisAudit
  activeShadow?: ActiveShadowAudit
  focusDeference?: FocusDeferenceAudit
  modalViewportClip?: {
    selector: string
    clippedLeft: boolean
    clippedRight: boolean
    clippedTop: boolean
    clippedBottom: boolean
  }
}

export type CaptureBundle = {
  url: string
  capturedAt: string
  theme: 'light' | 'dark'
  locale: string
  frames: CapturedFrame[]
  skippedFrames: SkippedFrame[]
  consoleIssues: ConsoleIssue[]
  networkFailures: NetworkFailure[]
  telemetry: ViewportTelemetry[]
}

export type CheckQuestionKey =
  | 'borderless_two_tone_tray_hierarchy'
  | 'active_press_shadow_collapse'
  | 'composite_card_focus_deference'
  | 'cjk_ellipsis_centered_alignment'
  | 'control_overlap_or_clipping'
  | 'pure_canvas_zero_tint_haze'
  | 'modal_backdrop_layer_separation'
  | 'typography_cjk_and_tabular_stability'
  | 'responsive_mobile_ergonomics'
  | 'tactile_warmth_and_breathing_score'

export type QuestionSpecMeta = {
  key: CheckQuestionKey
  label: string
  kind: 'noul' | 'score'
  /**
   * For `noul` questions:
   * - `compliant`: P(true) means the invariant holds => anomalyProbability = 1 - noul.
   * - `defect`: P(true) means the defect is present => anomalyProbability = noul.
   */
  polarity?: 'compliant' | 'defect'
  /** States required for this check to be considered applicable on the route. */
  requiredAnyStates?: CaptureStateName[]
  remediationHint: string
  invariantsRef: string
}

export type EvaluatedDimension = {
  key: CheckQuestionKey
  label: string
  kind: 'noul' | 'score'
  status: 'pass' | 'fail' | 'skipped'
  rawValue: number | null
  /** Calibrated anomaly probability in [0, 1] for `noul` checks. */
  anomalyProbability?: number
  /** Calibrated 1–10 expected score for `score` checks (API 0..9 + 1). */
  score1to10?: number
  /** Spread-aware or closed-world confidence in [0, 1]. */
  confidence: number | null
  probabilities?: Record<string, number>
  thresholdSummary: string
  skipReason?: string
  remediationHint: string
  invariantsRef: string
}

export type ReworkItem = {
  severity: 'blocker' | 'high' | 'medium'
  key: string
  title: string
  metric: string
  threshold: string
  evidence: string[]
  action: string
  invariantsRef: string
}

export type RoundDelta = {
  previousRound: number
  previousScore1to10: number | null
  scoreDelta: number | null
  resolvedKeys: string[]
  regressedKeys: string[]
  dimensionDeltas: Record<string, number>
}

export type VisualRatchetReport = {
  tool: 'kanri-visual-ratchet'
  model: string
  round: number
  recommendedRounds: number
  timestamp: string
  url: string
  routeSlug: string
  passed: boolean
  thresholds: {
    minScore: number
    maxAnomaly: number
    zeroConsoleErrors: true
  }
  overallScore1to10: number | null
  overallConfidence: number | null
  usage: {
    totalInputTokens: number
    imageInputTokens: number
    textInputTokens: number
    totalOutputTokens: number
    totalTokens: number
    estimatedUsdCost: number
  }
  consoleIssues: ConsoleIssue[]
  networkFailures: NetworkFailure[]
  capturedFrames: Array<Omit<CapturedFrame, 'base64'>>
  skippedFrames: SkippedFrame[]
  dimensions: EvaluatedDimension[]
  reworkItems: ReworkItem[]
  deltaFromPrevious?: RoundDelta
}

// ---------------------------------------------------------------------------
// 3. Constants & 10-Dimension Calibrated Rubric Specification
// ---------------------------------------------------------------------------

export const DEFAULT_MODEL = 'gemini-decision-2'
export const DEFAULT_MIN_SCORE = 8.8
export const DEFAULT_MAX_ANOMALY = 0.2
export const DEFAULT_RECOMMENDED_ROUNDS = 2
export const MAX_INLINE_BYTES = 95 * 1024 * 1024 // Safe margin under 100 MB Decisions API inline limit
export const DECISION_2_INPUT_USD_PER_MILLION = 0.1

const DESKTOP_VIEWPORT = {
  width: 1440,
  height: 900,
  deviceScaleFactor: 2,
  isMobile: false,
  hasTouch: false,
} as const

const MOBILE_VIEWPORT = {
  width: 390,
  height: 844,
  deviceScaleFactor: 2,
  isMobile: true,
  hasTouch: true,
} as const

export const SCORE_RUBRIC_1_TO_10: readonly string[] = [
  '1/10 — Broken or unreadable interface: severe clipping, colliding controls, broken layout, harsh border clutter, or muddied unreadable surfaces.',
  '2/10 — Heavy visual defects: pervasive hard boxed borders, cramped spacing, poor contrast, or visibly misaligned elements across viewports.',
  '3/10 — Rough wireframe quality: generic stacked boxes with obvious border noise, flat lifeless hierarchy, and noticeable spacing imbalances.',
  '4/10 — Substandard polish: functional layout but visually tense, noisy outlines, weak figure-ground separation, or awkward mobile reflow.',
  '5/10 — Plain utility baseline: acceptable legibility, yet feels sterile and rigid with conventional 1px boxes and little surface depth or warmth.',
  '6/10 — Clean conventional UI: tidy alignment and readable hierarchy, though surface layering, tactile states, and breathing room remain ordinary.',
  '7/10 — Good thoughtful craft: calm proportions, clear surface tiers, and mostly disciplined borders, with minor optical roughness or slight visual tension.',
  '8/10 — Strong refined polish: airy canvas, warm balanced surface layering, crisp typography, and subtle tactile cues, with only tiny micro-imperfections.',
  '9/10 — Exceptional tactile warmth and breathing room: pure unmuddied canvas, effortless borderless or whisper-light layering, refined two-tone depth, poised spacing, and harmonious CJK/Latin typography.',
  '10/10 — Masterwork optical calm and tactile precision: luminous breathing room, unmistakable object warmth, flawless micro-typography, immaculate state transitions, and zero visual friction on desktop and mobile.',
]

export const QUESTION_META: readonly QuestionSpecMeta[] = [
  {
    key: 'borderless_two_tone_tray_hierarchy',
    label: '块级原语零硬边框与温润双色调托盘层次',
    kind: 'noul',
    polarity: 'compliant',
    remediationHint:
      '移除块级容器与面板内嵌套小卡片的生硬 1px 实线描边，收敛为 <= 3 级表面纵深（L0 画布 → L1 轻分区/无框双层托盘 → L2 内凹槽），弹窗以高明度信纸阅读区 + 通透亚克力操作底托与交界微柔影区分层次。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md §1 · style-luminous-acrylic-expressive §2',
  },
  {
    key: 'active_press_shadow_collapse',
    label: 'Active 按压态阴影干净坍缩',
    kind: 'noul',
    polarity: 'compliant',
    requiredAnyStates: ['active'],
    remediationHint:
      '为实心主按钮与可按压实体控件补齐 `active:shadow-none`（按压瞬间将 `box-shadow` 收拢归零并配合轻微贴手下沉 `active:translate-y-[0.5px]` 或 `scale(0.972)`），消除按压时阴影悬空感。',
    invariantsRef:
      'web/src/components/ui/button.tsx · style-luminous-acrylic-expressive §4',
  },
  {
    key: 'composite_card_focus_deference',
    label: '复合卡片子区 Hover 焦点礼让',
    kind: 'noul',
    polarity: 'compliant',
    requiredAnyStates: ['sub-hover'],
    remediationHint:
      '为复合目录行/文件卡片容器挂载 `[&:has([data-sub-action]:hover)]` 礼让选择器：指针滑入星标、多选框、标签胶囊或更多菜单等独立兄弟子热区时，主标题与卡片高亮退回常规墨色与静息态，消除点击目标歧义。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md §2 · web/src/features/workspace/FolderView.tsx',
  },
  {
    key: 'cjk_ellipsis_centered_alignment',
    label: 'CJK 省略号垂直居中对齐（⋯⋯）',
    kind: 'noul',
    polarity: 'compliant',
    remediationHint:
      '将中文/日文文案及加载占位符中的底线省略号（`...` / `……`）统一替换为垂直居中的 `⋯⋯`（U+22EF），并确认 `:lang(zh-Hans|zh-Hant|ja|ko)` 字族栈正确生效。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md §1 · style-luminous-acrylic-expressive §4',
  },
  {
    key: 'control_overlap_or_clipping',
    label: '控件零重叠与零裁切溢出',
    kind: 'noul',
    polarity: 'defect',
    remediationHint:
      '排查重叠、碰撞或被父容器 `overflow: hidden` 误裁切的按钮、徽章、焦点光晕圈与弹窗底栏，修复横向溢出（`horizontalOverflowPx === 0`）并确保所有交互控件保持清晰安全边距。',
    invariantsRef:
      'frontend-design-mindset · web/docs/architecture/interaction-details-and-invariants.md',
  },
  {
    key: 'pure_canvas_zero_tint_haze',
    label: '主画布纯净零主题色雾与对比度健康',
    kind: 'noul',
    polarity: 'compliant',
    remediationHint:
      '保持浅色 L0 画布纯净 `#ffffff`（深色克制净曜黑 `#141416`/`#14161a`）与无色相极浅内凹输入槽，禁止将全局背景或骨架屏染上主题色雾，并核查正文与次级文案对比度。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md §1 · style-luminous-acrylic-expressive §1',
  },
  {
    key: 'modal_backdrop_layer_separation',
    label: 'Modal 弹出态层级分离与视口安全边界',
    kind: 'noul',
    polarity: 'compliant',
    requiredAnyStates: ['modal'],
    remediationHint:
      '检查弹窗遮罩通透对比、前景浮层空气柔影、右上角关闭入口可见性及移动端 `max-h-[min(90dvh,calc(100dvh-2rem))]` 安全边界，确保无硬割裂分割线且不贴边裁切。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md §5 · web/src/components/ui/dialog.tsx',
  },
  {
    key: 'typography_cjk_and_tabular_stability',
    label: '五语种 CJK 字族协调与等宽数字稳定',
    kind: 'noul',
    polarity: 'compliant',
    remediationHint:
      '核查 `:lang()` 五语种字族路由、标题 `text-wrap: balance`、图标与文字基线垂直居中对齐，以及文件大小/版本号/计数上的 `font-variant-numeric: tabular-nums`。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md §1 · web/src/index.css',
  },
  {
    key: 'responsive_mobile_ergonomics',
    label: '移动端视口舒展度与触控人体工学',
    kind: 'noul',
    polarity: 'compliant',
    remediationHint:
      '在 390px 移动端视口下检查栅格折行、操作按钮触控面积（>= 36–44px）、顶栏/抽屉留白与文字截断，消除挤压变形与不可点微小目标。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md · frontend-design-mindset',
  },
  {
    key: 'tactile_warmth_and_breathing_score',
    label: '整体器物温度与呼吸感（1–10 综合量表）',
    kind: 'score',
    remediationHint:
      '综合提升留白疏密节律、表面纵深克制感、色彩明度通透度与微交互触觉完成度，直至整体 1–10 校准得分达到 >= 8.8 且置信收敛。',
    invariantsRef:
      'web/docs/architecture/interaction-details-and-invariants.md · style-luminous-acrylic-expressive',
  },
] as const

export function buildVisualRatchetQuestions(): Record<
  CheckQuestionKey,
  DecisionQuestion
> {
  return {
    borderless_two_tone_tray_hierarchy: {
      type: 'noul',
      instructions:
        'Evaluate the attached desktop and mobile UI screenshots together with `telemetry[].nestedHardBorderPanels`. Do block-level UI primitives, content cards, and modal/dialog surfaces preserve clean borderless or whisper-light depth (at most 3 surface tiers: L0 canvas, L1 light panel/acrylic tray, L2 recessed input slot) and warm two-tone tray layering on modals, rather than harsh heavy 1px solid outlines or nested boxed cards inside panels?',
      criteria: {
        true_description:
          'Block surfaces rely on clean whitespace, subtle luminance contrast, soft ambient elevation, or warm two-tone tray layering without harsh 1px hard borders or nested card-in-card boxes.',
        false_description:
          'Multiple block elements, panels, or modals show heavy rigid 1px solid borders, hard horizontal divider cuts, or boxed cards stacked inside bordered panels.',
      },
    },
    active_press_shadow_collapse: {
      type: 'noul',
      instructions:
        'Compare the `static` / `hover` screenshots against the `active` (pointer-down press) screenshots and inspect `telemetry[].activeShadow`. When the primary interactive button is actively pressed, does its drop shadow cleanly collapse toward flush contact (box-shadow reduced to none or flush) rather than remaining suspended as a floating elevation shadow?',
      criteria: {
        true_description:
          'In the `active` capture and telemetry (`collapsedToNone: true` or visibly flattened elevation), the pressed button cleanly collapses its outer drop shadow to feel seated on the surface.',
        false_description:
          'In the `active` capture, the pressed button retains a noticeable floating drop shadow (`collapsedToNone: false`) or shows no tactile contact collapse.',
      },
    },
    composite_card_focus_deference: {
      type: 'noul',
      instructions:
        'Compare the `hover` (card body hover) screenshot against the `sub-hover` (hovering an independent sibling sub-action such as checkbox, star, tag pill, or more-actions button) screenshot, together with `telemetry[].focusDeference`. When the pointer hovers a sub-action inside a composite card, does the card primary title and card hover highlight cleanly defer back to neutral resting ink/border to avoid click-target ambiguity?',
      criteria: {
        true_description:
          'Hovering the card body highlights the primary title/card, and moving the pointer onto a `[data-sub-action]` child cleanly returns the primary title and card frame to neutral resting appearance while highlighting only the hovered sub-action.',
        false_description:
          'While hovering a sub-action inside the composite card, the primary card title or card hover border stays aggressively highlighted, creating click-target ambiguity.',
      },
    },
    cjk_ellipsis_centered_alignment: {
      type: 'noul',
      instructions:
        'Inspect all visible Chinese/Japanese text, truncation markers, and loading strings in the screenshots alongside `telemetry[].cjkEllipsis`. Where CJK ellipses appear (or if no CJK ellipsis violations exist in `baselineEllipsisCount`), are CJK ellipses vertically centered as `⋯⋯` (U+22EF) rather than sitting low on the text baseline as ASCII `...` or baseline `……`?',
      criteria: {
        true_description:
          'All visible CJK ellipses are vertically centered (`⋯⋯`, U+22EF), or no baseline CJK ellipsis defects exist (`baselineEllipsisCount === 0`).',
        false_description:
          'Visible Chinese or Japanese copy uses baseline-sunk `...` or low-aligned `……` ellipses (`baselineEllipsisCount > 0` or clearly low dots next to CJK characters).',
      },
    },
    control_overlap_or_clipping: {
      type: 'noul',
      instructions:
        'Inspect every desktop and mobile screenshot (`static`, `hover`, `sub-hover`, `active`, `modal`) and `telemetry[].horizontalOverflowPx` / `modalViewportClip`. Are there any visible UI controls, text labels, icons, badges, focus halos, or modal actions that overlap, collide, get clipped by containers or viewport edges, or cause unintended horizontal overflow?',
      criteria: {
        true_description:
          'At least one visible control, text label, icon, ring, or modal section overlaps another element, gets visibly clipped/truncated awkwardly, or causes unwanted horizontal scroll overflow.',
        false_description:
          'Every visible control, label, icon, focus ring, and modal surface has clean geometry with zero overlaps, zero unintended clipping, and zero horizontal overflow.',
      },
    },
    pure_canvas_zero_tint_haze: {
      type: 'noul',
      instructions:
        'Inspect the overall background canvas, recessed input slots, and foreground text contrast across all screenshots and `telemetry[].rootBackground`. Does the primary L0 canvas remain crisp and neutral (pure white `#ffffff` in light mode or clean neutral obsidian in dark mode) with neutral recessed input wells and zero muddy accent-tinted haze washing over the viewport?',
      criteria: {
        true_description:
          'The L0 canvas and neutral input surfaces stay crisp and unmuddied without dull color haze, accent colors stay localized and vivid, and text contrast is effortless to read.',
        false_description:
          'The background canvas, input fields, or skeletons look washed with muddy color tint haze, or low-contrast text strains legibility.',
      },
    },
    modal_backdrop_layer_separation: {
      type: 'noul',
      instructions:
        'Inspect the `modal` screenshots on desktop and mobile together with `telemetry[].modalViewportClip`. Does the open modal/dialog float cleanly over a balanced scrim with unmistakable figure-ground separation, generous internal spacing, visible close/action affordances, and comfortable viewport breathing margins on mobile?',
      criteria: {
        true_description:
          'The modal has clear scrim separation, composed header/body/footer rhythm, accessible close and primary actions, and stays cleanly inside desktop and mobile viewport bounds.',
        false_description:
          'The modal blends muddily into the page behind it, feels cramped or harshly divided, hides its close/action controls, or clips against viewport edges.',
      },
    },
    typography_cjk_and_tabular_stability: {
      type: 'noul',
      instructions:
        'Inspect all headings, body copy, CJK characters, metadata badges, numbers, and icon-text pairs across the screenshots. Does typography exhibit harmonious CJK/Latin visual weight, balanced line wrapping, crisp vertical icon-text alignment, and tidy tabular numeric alignment without jagged misalignments?',
      criteria: {
        true_description:
          'CJK and Latin typefaces harmonize cleanly in weight and baseline, icons align optically with adjacent text, and numeric metadata stays tidy and stable.',
        false_description:
          'Visible font fallback mismatch, jagged or misaligned icon-text baselines, awkward heading breaks, or jittery uneven numeric columns appear.',
      },
    },
    responsive_mobile_ergonomics: {
      type: 'noul',
      instructions:
        'Inspect all `mobile` (390x844) viewport screenshots together with mobile `telemetry`. Does the interface adapt gracefully to the narrow mobile viewport with spacious padding, readable hierarchy, adequately sized touch targets, and unobstructed primary actions?',
      criteria: {
        true_description:
          'Mobile layout reflows naturally with comfortable breathing margins, clear hierarchy, tappable controls, and zero squashed columns or cut-off toolbars.',
        false_description:
          'Mobile layout appears cramped, squashed, awkwardly wrapped, or forces tiny hard-to-tap targets or truncated primary controls.',
      },
    },
    tactile_warmth_and_breathing_score: {
      type: 'score',
      instructions:
        'Holistically rate the overall object warmth, optical calm, surface-depth restraint, typographic breathing room, and tactile craft across all captured desktop and mobile screenshots (static, hover, active, modal) on the ordered 1-to-10 rubric scale below.',
      criteria: [...SCORE_RUBRIC_1_TO_10],
    },
  }
}

// ---------------------------------------------------------------------------
// 4. Shared Multimodal Input & Decisions Request Builder
// ---------------------------------------------------------------------------

export function buildDecisionRequest(
  bundle: CaptureBundle,
  options: {
    model?: string
    resolution?: DecisionMediaResolution
  } = {},
): CreateDecisionRequest {
  const model = options.model ?? DEFAULT_MODEL
  const resolution = options.resolution ?? 'high'

  if (bundle.frames.length === 0) {
    throw new Error(
      'No screenshots were captured; Decisions API requires non-empty input.',
    )
  }

  let totalImageBytes = 0
  for (const frame of bundle.frames) {
    totalImageBytes += frame.byteLength
  }
  if (totalImageBytes > MAX_INLINE_BYTES) {
    throw new Error(
      `Captured screenshots total ${(totalImageBytes / (1024 * 1024)).toFixed(1)} MB, exceeding safe inline limit (${(MAX_INLINE_BYTES / (1024 * 1024)).toFixed(0)} MB). Reduce viewports/states or use --resolution medium.`,
    )
  }

  const telemetryPayload = {
    url: bundle.url,
    theme: bundle.theme,
    locale: bundle.locale,
    capturedStates: bundle.frames.map((frame) => ({
      viewport: frame.viewport,
      state: frame.state,
      selectorUsed: frame.selectorUsed ?? null,
      notes: frame.notes ?? null,
    })),
    skippedStates: bundle.skippedFrames,
    consoleErrorCount: bundle.consoleIssues.length,
    telemetry: bundle.telemetry,
  }

  // Per Decisions API docs: adjacent text blocks are concatenated with NO separator,
  // so every text block ends with an explicit newline `\n`.
  const input: DecisionInputContent[] = [
    {
      type: 'text',
      text:
        'Kanri Web UI visual inspection bundle. Evaluate all attached high-DPI viewport screenshots together with the measured DOM optical telemetry JSON below.\n' +
        `DOM_TELEMETRY_JSON:\n${JSON.stringify(telemetryPayload, null, 2)}\n`,
    },
  ]

  for (const frame of bundle.frames) {
    const labelParts = [
      `viewport=${frame.viewport} (${frame.viewportSize.width}x${frame.viewportSize.height}@${frame.viewportSize.deviceScaleFactor}x)`,
      `state=${frame.state}`,
    ]
    if (frame.selectorUsed) {
      labelParts.push(`selector=${frame.selectorUsed}`)
    }
    if (frame.notes) {
      labelParts.push(`notes=${frame.notes}`)
    }
    input.push({
      type: 'text',
      text: `\n[SCREENSHOT ${labelParts.join(' | ')}]\n`,
    })
    input.push({
      type: 'image',
      data: frame.base64,
      mime_type: frame.mimeType,
      resolution,
    })
  }

  return {
    model,
    input,
    questions: buildVisualRatchetQuestions(),
  }
}

// ---------------------------------------------------------------------------
// 5. Response Evaluation, Threshold Gating & Hill-Climbing Delta Engine
// ---------------------------------------------------------------------------

function round4(value: number): number {
  return Math.round(value * 10_000) / 10_000
}

function clamp01(value: number): number {
  return Math.min(1, Math.max(0, value))
}

function extractUsageSummary(usage: DecisionUsage | undefined) {
  const totalInputTokens = usage?.total_input_tokens ?? 0
  const totalOutputTokens = usage?.total_output_tokens ?? 0
  const totalTokens = usage?.total_tokens ?? totalInputTokens + totalOutputTokens

  let imageInputTokens = 0
  let textInputTokens = 0
  for (const item of usage?.input_tokens_by_modality ?? []) {
    const modality = item.modality?.toLowerCase() ?? ''
    if (modality === 'image') {
      imageInputTokens += item.tokens ?? 0
    } else if (modality === 'text') {
      textInputTokens += item.tokens ?? 0
    }
  }

  const estimatedUsdCost = round4(
    (totalInputTokens / 1_000_000) * DECISION_2_INPUT_USD_PER_MILLION,
  )

  return {
    totalInputTokens,
    imageInputTokens,
    textInputTokens,
    totalOutputTokens,
    totalTokens,
    estimatedUsdCost,
  }
}

function collectEvidenceForKey(
  key: CheckQuestionKey,
  bundle: CaptureBundle,
): string[] {
  const evidence: string[] = []
  const relatedFiles = bundle.frames
    .filter((frame) => {
      switch (key) {
        case 'active_press_shadow_collapse':
          return frame.state === 'active' || frame.state === 'static'
        case 'composite_card_focus_deference':
          return frame.state === 'hover' || frame.state === 'sub-hover'
        case 'modal_backdrop_layer_separation':
          return frame.state === 'modal'
        case 'responsive_mobile_ergonomics':
          return frame.viewport === 'mobile'
        default:
          return true
      }
    })
    .map((frame) => `${frame.viewport}/${frame.state}: ${frame.filePath}`)

  evidence.push(...relatedFiles.slice(0, 6))

  for (const t of bundle.telemetry) {
    if (
      key === 'active_press_shadow_collapse' &&
      t.activeShadow &&
      t.activeShadow.collapsedToNone === false
    ) {
      evidence.push(
        `[${t.viewport}] active box-shadow 未归零: rest=${t.activeShadow.restBoxShadow ?? 'n/a'} -> active=${t.activeShadow.activeBoxShadow ?? 'n/a'}`,
      )
    }
    if (
      key === 'composite_card_focus_deference' &&
      t.focusDeference &&
      t.focusDeference.titleDeferred === false
    ) {
      evidence.push(
        `[${t.viewport}] 子热区 Hover 未礼让主标题: static=${t.focusDeference.staticTitleColor ?? 'n/a'}, cardHover=${t.focusDeference.cardHoverTitleColor ?? 'n/a'}, subHover=${t.focusDeference.subActionHoverTitleColor ?? 'n/a'}`,
      )
    }
    if (
      key === 'cjk_ellipsis_centered_alignment' &&
      t.cjkEllipsis.baselineEllipsisCount > 0
    ) {
      evidence.push(
        `[${t.viewport}] 检测到 ${t.cjkEllipsis.baselineEllipsisCount} 处非居中 CJK 省略号样例: ${t.cjkEllipsis.sampleBaselineOffenders.join(' | ')}`,
      )
    }
    if (key === 'control_overlap_or_clipping' && t.horizontalOverflowPx > 1) {
      evidence.push(
        `[${t.viewport}] 存在横向溢出 ${t.horizontalOverflowPx}px`,
      )
    }
    if (
      key === 'borderless_two_tone_tray_hierarchy' &&
      t.nestedHardBorderPanels > 0
    ) {
      evidence.push(
        `[${t.viewport}] 检测到 ${t.nestedHardBorderPanels} 个嵌套实线边框区块`,
      )
    }
    if (
      key === 'modal_backdrop_layer_separation' &&
      t.modalViewportClip &&
      (t.modalViewportClip.clippedLeft ||
        t.modalViewportClip.clippedRight ||
        t.modalViewportClip.clippedTop ||
        t.modalViewportClip.clippedBottom)
    ) {
      evidence.push(
        `[${t.viewport}] Modal 超出视口安全区: ${JSON.stringify(t.modalViewportClip)}`,
      )
    }
  }

  return evidence
}

export function evaluateRatchetResponse(params: {
  bundle: CaptureBundle
  response: CreateDecisionResponse
  config: Pick<
    VisualRatchetCliConfig,
    | 'model'
    | 'routeSlug'
    | 'minScore'
    | 'maxAnomaly'
    | 'round'
    | 'recommendedRounds'
    | 'strictStates'
  >
  previousReport?: VisualRatchetReport | null
}): VisualRatchetReport {
  const { bundle, response, config, previousReport } = params

  if (response.prompt_feedback?.block_reason) {
    throw new Error(
      `Gemini Decisions API blocked request (${response.prompt_feedback.block_reason}): ${response.prompt_feedback.block_reason_message ?? 'no message'}`,
    )
  }

  const answers = response.answers ?? {}
  const capturedStateSet = new Set<CaptureStateName>(
    bundle.frames.map((frame) => frame.state),
  )
  const capturedViewportSet = new Set<ViewportName>(
    bundle.frames.map((frame) => frame.viewport),
  )

  const dimensions: EvaluatedDimension[] = []
  const reworkItems: ReworkItem[] = []
  let overallScore1to10: number | null = null
  let overallConfidence: number | null = null

  // 1. Console / runtime zero-error assertion (hard blocker)
  if (bundle.consoleIssues.length > 0) {
    reworkItems.push({
      severity: 'blocker',
      key: 'console_zero_errors',
      title: '浏览器控制台零报错断言失败',
      metric: `${bundle.consoleIssues.length} error(s)`,
      threshold: '0 errors',
      evidence: bundle.consoleIssues.map(
        (issue) =>
          `[${issue.viewport}][${issue.kind}] ${issue.message}${issue.location ? ` (${issue.location})` : ''}`,
      ),
      action:
        '先清零所有 console.error 与 uncaught pageerror，再进行下一轮视觉爬山验证。',
      invariantsRef: 'Playwright runtime zero-error assertion',
    })
  }

  // 2. Strict state coverage gate if requested
  if (config.strictStates && bundle.skippedFrames.length > 0) {
    reworkItems.push({
      severity: 'blocker',
      key: 'required_states_missing',
      title: '必需交互状态截图缺失（--strict-states）',
      metric: `${bundle.skippedFrames.length} skipped state(s)`,
      threshold: '0 skipped states',
      evidence: bundle.skippedFrames.map(
        (item) => `[${item.viewport}/${item.state}] ${item.reason}`,
      ),
      action:
        '通过 --hover-selector / --sub-hover-selector / --active-selector / --modal-trigger 显式指定目标元素，确保全状态覆盖。',
      invariantsRef: 'Visual ratchet full-state coverage',
    })
  }

  // 3. Evaluate all 10 Decisions API calibrated answers
  for (const meta of QUESTION_META) {
    const answer = answers[meta.key]

    // Check applicability when a state-specific check had zero captures and non-strict mode
    if (!config.strictStates && meta.requiredAnyStates?.length) {
      const hasAny = meta.requiredAnyStates.some((state) =>
        capturedStateSet.has(state),
      )
      if (!hasAny) {
        dimensions.push({
          key: meta.key,
          label: meta.label,
          kind: meta.kind,
          status: 'skipped',
          rawValue: null,
          confidence: null,
          thresholdSummary: `anomaly <= ${config.maxAnomaly.toFixed(2)}`,
          skipReason: `当前路由未发现所需状态（${meta.requiredAnyStates.join('/')}），已跳过门禁（可传 --strict-states 强制）`,
          remediationHint: meta.remediationHint,
          invariantsRef: meta.invariantsRef,
        })
        continue
      }
    }

    if (
      !config.strictStates &&
      meta.key === 'responsive_mobile_ergonomics' &&
      !capturedViewportSet.has('mobile')
    ) {
      dimensions.push({
        key: meta.key,
        label: meta.label,
        kind: meta.kind,
        status: 'skipped',
        rawValue: null,
        confidence: null,
        thresholdSummary: `anomaly <= ${config.maxAnomaly.toFixed(2)}`,
        skipReason: '本次运行未启用 mobile 视口，已跳过',
        remediationHint: meta.remediationHint,
        invariantsRef: meta.invariantsRef,
      })
      continue
    }

    if (meta.kind === 'score') {
      if (!answer || answer.type !== 'score') {
        throw new Error(
          `Expected 'score' answer for '${meta.key}', received: ${answer ? answer.type : 'missing'}`,
        )
      }
      // Decisions API ScoreQuestion is 0-indexed (0..9 for 10 rubric levels).
      // Convert expected value E[k] to 1–10 scale: E[k + 1] = E[k] + 1.
      const score1to10 = round4(answer.score + 1)
      const confidence = round4(answer.confidence)
      overallScore1to10 = score1to10
      overallConfidence = confidence

      const passed = score1to10 >= config.minScore
      dimensions.push({
        key: meta.key,
        label: meta.label,
        kind: 'score',
        status: passed ? 'pass' : 'fail',
        rawValue: round4(answer.score),
        score1to10,
        confidence,
        probabilities: answer.probabilities,
        thresholdSummary: `score >= ${config.minScore.toFixed(2)} / 10`,
        remediationHint: meta.remediationHint,
        invariantsRef: meta.invariantsRef,
      })

      if (!passed) {
        reworkItems.push({
          severity: score1to10 < config.minScore - 0.8 ? 'high' : 'medium',
          key: meta.key,
          title: meta.label,
          metric: `${score1to10.toFixed(2)} / 10 (confidence ${confidence.toFixed(2)})`,
          threshold: `>= ${config.minScore.toFixed(2)} / 10`,
          evidence: collectEvidenceForKey(meta.key, bundle),
          action: meta.remediationHint,
          invariantsRef: meta.invariantsRef,
        })
      }
      continue
    }

    // `noul` binary check
    if (!answer || answer.type !== 'noul') {
      throw new Error(
        `Expected 'noul' answer for '${meta.key}', received: ${answer ? answer.type : 'missing'}`,
      )
    }

    const rawNoul = clamp01(answer.noul)
    const anomalyProbability = round4(
      meta.polarity === 'defect' ? rawNoul : 1 - rawNoul,
    )
    const confidence = round4(clamp01(answer.confidence))
    const passed = anomalyProbability <= config.maxAnomaly

    dimensions.push({
      key: meta.key,
      label: meta.label,
      kind: 'noul',
      status: passed ? 'pass' : 'fail',
      rawValue: round4(rawNoul),
      anomalyProbability,
      confidence,
      thresholdSummary: `anomaly <= ${config.maxAnomaly.toFixed(2)}`,
      remediationHint: meta.remediationHint,
      invariantsRef: meta.invariantsRef,
    })

    if (!passed) {
      reworkItems.push({
        severity: anomalyProbability >= 0.5 ? 'high' : 'medium',
        key: meta.key,
        title: meta.label,
        metric: `P(anomaly) = ${(anomalyProbability * 100).toFixed(1)}% (confidence ${confidence.toFixed(2)})`,
        threshold: `<= ${(config.maxAnomaly * 100).toFixed(0)}%`,
        evidence: collectEvidenceForKey(meta.key, bundle),
        action: meta.remediationHint,
        invariantsRef: meta.invariantsRef,
      })
    }
  }

  // Sort rework items: blockers first, then high, then medium
  const severityRank: Record<ReworkItem['severity'], number> = {
    blocker: 0,
    high: 1,
    medium: 2,
  }
  reworkItems.sort((a, b) => severityRank[a.severity] - severityRank[b.severity])

  const usage = extractUsageSummary(response.usage)
  const passed =
    bundle.consoleIssues.length === 0 &&
    reworkItems.length === 0 &&
    overallScore1to10 !== null &&
    overallScore1to10 >= config.minScore

  const report: VisualRatchetReport = {
    tool: 'kanri-visual-ratchet',
    model: config.model,
    round: config.round,
    recommendedRounds: config.recommendedRounds,
    timestamp: new Date().toISOString(),
    url: bundle.url,
    routeSlug: config.routeSlug,
    passed,
    thresholds: {
      minScore: config.minScore,
      maxAnomaly: config.maxAnomaly,
      zeroConsoleErrors: true,
    },
    overallScore1to10,
    overallConfidence,
    usage,
    consoleIssues: bundle.consoleIssues,
    networkFailures: bundle.networkFailures,
    capturedFrames: bundle.frames.map((frame) => {
      const rest = { ...frame }
      delete (rest as Partial<CapturedFrame>).base64
      return rest
    }),
    skippedFrames: bundle.skippedFrames,
    dimensions,
    reworkItems,
  }

  if (previousReport) {
    report.deltaFromPrevious = computeRatchetDelta(previousReport, report)
  }

  return report
}

export function computeRatchetDelta(
  previous: VisualRatchetReport,
  current: VisualRatchetReport,
): RoundDelta {
  const prevMap = new Map(previous.dimensions.map((d) => [d.key, d]))
  const resolvedKeys: string[] = []
  const regressedKeys: string[] = []
  const dimensionDeltas: Record<string, number> = {}

  for (const dim of current.dimensions) {
    const prev = prevMap.get(dim.key)
    if (!prev) continue

    if (prev.status === 'fail' && dim.status === 'pass') {
      resolvedKeys.push(dim.key)
    } else if (prev.status === 'pass' && dim.status === 'fail') {
      regressedKeys.push(dim.key)
    }

    if (
      dim.kind === 'noul' &&
      dim.anomalyProbability !== undefined &&
      prev.anomalyProbability !== undefined
    ) {
      dimensionDeltas[dim.key] = round4(
        dim.anomalyProbability - prev.anomalyProbability,
      )
    } else if (
      dim.kind === 'score' &&
      dim.score1to10 !== undefined &&
      prev.score1to10 !== undefined
    ) {
      dimensionDeltas[dim.key] = round4(dim.score1to10 - prev.score1to10)
    }
  }

  const scoreDelta =
    current.overallScore1to10 !== null && previous.overallScore1to10 !== null
      ? round4(current.overallScore1to10 - previous.overallScore1to10)
      : null

  return {
    previousRound: previous.round,
    previousScore1to10: previous.overallScore1to10,
    scoreDelta,
    resolvedKeys,
    regressedKeys,
    dimensionDeltas,
  }
}

// ---------------------------------------------------------------------------
// 6. Human-Readable Report Formatter
// ---------------------------------------------------------------------------

export function formatHumanReport(report: VisualRatchetReport): string {
  const lines: string[] = []
  const verdictBadge = report.passed ? 'PASS' : 'REWORK REQUIRED'

  lines.push(
    `=== Kanri Visual Ratchet [Round ${report.round}/${report.recommendedRounds}] — ${verdictBadge} ===`,
  )
  lines.push(`Target : ${report.url}`)
  lines.push(
    `Model  : ${report.model} (v1beta Decisions API · 0 output tokens)`,
  )
  lines.push(
    `Score  : ${report.overallScore1to10 !== null ? `${report.overallScore1to10.toFixed(2)} / 10` : 'n/a'} (threshold >= ${report.thresholds.minScore.toFixed(2)}, confidence ${report.overallConfidence?.toFixed(2) ?? 'n/a'})`,
  )
  lines.push(
    `Console: ${report.consoleIssues.length} error(s) | Captured frames: ${report.capturedFrames.length} | Skipped: ${report.skippedFrames.length}`,
  )
  lines.push(
    `Tokens : input=${report.usage.totalInputTokens} (image=${report.usage.imageInputTokens}, text=${report.usage.textInputTokens}) · output=${report.usage.totalOutputTokens} · est=$${report.usage.estimatedUsdCost.toFixed(5)}`,
  )

  if (report.deltaFromPrevious) {
    const d = report.deltaFromPrevious
    const scoreArrow =
      d.scoreDelta === null
        ? 'n/a'
        : `${d.scoreDelta >= 0 ? '+' : ''}${d.scoreDelta.toFixed(2)}`
    lines.push(
      `Delta  : vs Round ${d.previousRound} -> score ${scoreArrow} | resolved=${d.resolvedKeys.length} | regressed=${d.regressedKeys.length}`,
    )
    if (d.regressedKeys.length > 0) {
      lines.push(`  [!] Regressions detected: ${d.regressedKeys.join(', ')}`)
    }
  }

  lines.push('')
  lines.push('--- 10-Dimension Calibrated Evaluation ---')

  for (const dim of report.dimensions) {
    const tag =
      dim.status === 'pass'
        ? '[PASS]'
        : dim.status === 'skipped'
          ? '[SKIP]'
          : '[FAIL]'
    if (dim.kind === 'score') {
      lines.push(
        `${tag} ${dim.key} (${dim.label}): ${dim.score1to10?.toFixed(2) ?? 'n/a'} / 10 | conf=${dim.confidence?.toFixed(2) ?? 'n/a'} | ${dim.thresholdSummary}`,
      )
    } else if (dim.status === 'skipped') {
      lines.push(
        `${tag} ${dim.key} (${dim.label}): ${dim.skipReason ?? 'skipped'}`,
      )
    } else {
      const anomalyPct =
        dim.anomalyProbability !== undefined
          ? `${(dim.anomalyProbability * 100).toFixed(1)}%`
          : 'n/a'
      const deltaVal = report.deltaFromPrevious?.dimensionDeltas[dim.key]
      const deltaSuffix =
        deltaVal !== undefined
          ? ` (Δ${deltaVal >= 0 ? '+' : ''}${(deltaVal * 100).toFixed(1)}%)`
          : ''
      lines.push(
        `${tag} ${dim.key} (${dim.label}): P(anomaly)=${anomalyPct}${deltaSuffix} | conf=${dim.confidence?.toFixed(2) ?? 'n/a'} | ${dim.thresholdSummary}`,
      )
    }
  }

  if (report.reworkItems.length > 0) {
    lines.push('')
    lines.push(`--- 具体回炉项 (${report.reworkItems.length}) ---`)
    report.reworkItems.forEach((item, index) => {
      lines.push(
        `${index + 1}. [${item.severity.toUpperCase()}] ${item.title} (${item.key})`,
      )
      lines.push(`   指标: ${item.metric} (门槛: ${item.threshold})`)
      lines.push(`   建议: ${item.action}`)
      lines.push(`   准则: ${item.invariantsRef}`)
      if (item.evidence.length > 0) {
        lines.push(`   证据: ${item.evidence.join(' ; ')}`)
      }
    })
  } else {
    lines.push('')
    lines.push('全部激活维度通过视觉与控制台门槛。')
  }

  if (report.round < report.recommendedRounds) {
    lines.push('')
    lines.push(
      `Next step: 完成回炉修复后请执行第 ${report.round + 1}/${report.recommendedRounds} 轮爬山自检（--round ${report.round + 1}）确认指标单调提升后再交付。`,
    )
  }

  return lines.join('\n')
}

// ---------------------------------------------------------------------------
// 7. Playwright Multi-Viewport & Multi-State Capture Engine
// ---------------------------------------------------------------------------

// Minimal structural types for Playwright so strict TS works even before installing `playwright`.
type PlaywrightLocator = {
  first(): PlaywrightLocator
  count(): Promise<number>
  isVisible(): Promise<boolean>
  scrollIntoViewIfNeeded(): Promise<void>
  boundingBox(): Promise<{
    x: number
    y: number
    width: number
    height: number
  } | null>
  hover(options?: { force?: boolean; timeout?: number }): Promise<void>
  click(options?: { timeout?: number }): Promise<void>
  evaluate<R>(fn: (el: Element) => R): Promise<R>
  locator(selector: string): PlaywrightLocator
}

type PlaywrightPage = {
  on(event: string, listener: (...args: unknown[]) => void): void
  goto(
    url: string,
    options?: { waitUntil?: string; timeout?: number },
  ): Promise<unknown>
  waitForLoadState(
    state?: 'load' | 'domcontentloaded' | 'networkidle',
    options?: { timeout?: number },
  ): Promise<void>
  waitForSelector(
    selector: string,
    options?: { state?: string; timeout?: number },
  ): Promise<unknown>
  waitForTimeout(ms: number): Promise<void>
  locator(selector: string): PlaywrightLocator
  mouse: {
    move(x: number, y: number): Promise<void>
    down(): Promise<void>
    up(): Promise<void>
  }
  keyboard: {
    press(key: string): Promise<void>
  }
  screenshot(options: {
    path?: string
    type?: 'png' | 'jpeg'
    fullPage?: boolean
    clip?: { x: number; y: number; width: number; height: number }
    animations?: 'disabled' | 'allow'
  }): Promise<Buffer>
  evaluate<R, A = unknown>(fn: (arg: A) => R, arg?: A): Promise<R>
  close(): Promise<void>
}

type PlaywrightBrowserContext = {
  newPage(): Promise<PlaywrightPage>
  close(): Promise<void>
}

type PlaywrightBrowser = {
  newContext(options: Record<string, unknown>): Promise<PlaywrightBrowserContext>
  close(): Promise<void>
}

type PlaywrightModule = {
  chromium: {
    launch(options?: { headless?: boolean }): Promise<PlaywrightBrowser>
  }
}

async function loadPlaywright(): Promise<PlaywrightModule> {
  const pkg = 'playwright'
  try {
    return (await import(pkg)) as unknown as PlaywrightModule
  } catch (err) {
    throw new Error(
      `Failed to import 'playwright'. Install it in Linux under web/:\n  pnpm add -D playwright && pnpm exec playwright install chromium\nOriginal error: ${err instanceof Error ? err.message : String(err)}`,
    )
  }
}

async function loadGenAIClient(apiKey: string): Promise<DecisionsApiClient> {
  const pkg = '@google/genai'
  try {
    const mod = (await import(pkg)) as {
      GoogleGenAI: new (options: {
        apiKey?: string
        apiVersion?: string
      }) => DecisionsApiClient
    }
    return new mod.GoogleGenAI({
      apiKey,
      apiVersion: 'v1beta',
    })
  } catch (err) {
    throw new Error(
      `Failed to import '@google/genai' (>= 3.2.0 required for Decisions API). Install it in Linux under web/:\n  pnpm add -D @google/genai@latest\nOriginal error: ${err instanceof Error ? err.message : String(err)}`,
    )
  }
}

async function findFirstVisibleLocator(
  page: PlaywrightPage,
  candidates: string[],
): Promise<{ locator: PlaywrightLocator; selector: string } | null> {
  for (const selector of candidates) {
    const loc = page.locator(selector).first()
    try {
      if ((await loc.count()) > 0 && (await loc.isVisible())) {
        const box = await loc.boundingBox()
        if (box && box.width >= 4 && box.height >= 4) {
          return { locator: loc, selector }
        }
      }
    } catch {
      // Try next candidate selector
    }
  }
  return null
}

async function computeCaptureClip(
  page: PlaywrightPage,
  componentSelector: string | undefined,
  viewport: { width: number; height: number },
): Promise<{ x: number; y: number; width: number; height: number } | undefined> {
  if (!componentSelector) return undefined
  const found = await findFirstVisibleLocator(page, [componentSelector])
  if (!found) return undefined
  await found.locator.scrollIntoViewIfNeeded()
  const box = await found.locator.boundingBox()
  if (!box) return undefined
  // Add 24px optical breathing padding so outer ambient shadows and glow halos are preserved
  const pad = 24
  const x = Math.max(0, Math.floor(box.x - pad))
  const y = Math.max(0, Math.floor(box.y - pad))
  const right = Math.min(viewport.width, Math.ceil(box.x + box.width + pad))
  const bottom = Math.min(viewport.height, Math.ceil(box.y + box.height + pad))
  const width = Math.max(1, right - x)
  const height = Math.max(1, bottom - y)
  return { x, y, width, height }
}

async function collectBaseViewportTelemetry(
  page: PlaywrightPage,
  viewport: ViewportName,
  dims: { width: number; height: number },
): Promise<ViewportTelemetry> {
  const result = await page.evaluate(() => {
    const root = document.documentElement
    const bodyStyle = getComputedStyle(document.body)
    const rootStyle = getComputedStyle(root)

    // 1. Horizontal overflow
    const horizontalOverflowPx = Math.max(
      0,
      Math.round(root.scrollWidth - window.innerWidth),
    )

    // 2. CJK ellipsis alignment audit (U+22EF `⋯⋯` vs baseline `...` / `…`)
    const cjkCharRe = /[\u3040-\u30ff\u3400-\u9fff\uf900-\ufaff]/
    const centeredRe = /⋯{1,2}/g
    const baselineRe = /(?:\.{3}|…+)/g
    let centeredEllipsisCount = 0
    let baselineEllipsisCount = 0
    const sampleBaselineOffenders: string[] = []

    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
    let node: Node | null = walker.nextNode()
    while (node) {
      const parent = node.parentElement
      const text = node.textContent?.trim() ?? ''
      if (text && parent && cjkCharRe.test(text)) {
        const style = getComputedStyle(parent)
        if (style.display !== 'none' && style.visibility !== 'hidden') {
          const centeredMatches = text.match(centeredRe)
          if (centeredMatches) centeredEllipsisCount += centeredMatches.length
          const baselineMatches = text.match(baselineRe)
          if (baselineMatches) {
            baselineEllipsisCount += baselineMatches.length
            if (sampleBaselineOffenders.length < 5) {
              sampleBaselineOffenders.push(text.slice(0, 48))
            }
          }
        }
      }
      node = walker.nextNode()
    }

    // 3. Heuristic count of nested hard-bordered cards inside bordered panels
    const panelSelectors = 'section, aside, article, [role="dialog"], [role="alertdialog"]'
    const panels = Array.from(document.querySelectorAll(panelSelectors))
    let nestedHardBorderPanels = 0
    const hasVisibleSolidBorder = (el: Element): boolean => {
      const s = getComputedStyle(el)
      if (s.display === 'none' || s.visibility === 'hidden') return false
      const bw = parseFloat(s.borderTopWidth || '0')
      if (bw < 1 || s.borderTopStyle !== 'solid') return false
      const m = s.borderTopColor.match(/rgba?\([^)]*,\s*([0-9.]+)\)/)
      if (m && parseFloat(m[1]) < 0.15) return false
      return true
    }
    for (const el of panels) {
      if (!hasVisibleSolidBorder(el)) continue
      const ancestor = el.parentElement?.closest(panelSelectors)
      if (ancestor && hasVisibleSolidBorder(ancestor)) {
        nestedHardBorderPanels += 1
      }
    }

    return {
      rootLang: root.lang || 'unset',
      colorScheme: rootStyle.colorScheme || 'normal',
      rootBackground: bodyStyle.backgroundColor || rootStyle.backgroundColor,
      horizontalOverflowPx,
      nestedHardBorderPanels,
      cjkEllipsis: {
        centeredEllipsisCount,
        baselineEllipsisCount,
        sampleBaselineOffenders,
      },
    }
  })

  return {
    viewport,
    width: dims.width,
    height: dims.height,
    ...result,
  }
}

export async function capturePlaywrightBundle(
  config: VisualRatchetCliConfig,
): Promise<CaptureBundle> {
  const pw = await loadPlaywright()
  const roundDir = path.join(config.outDir, config.routeSlug, `round-${config.round}`)
  await mkdir(roundDir, { recursive: true })

  const allowRegexes = config.allowConsolePatterns.map((p) => new RegExp(p))
  const frames: CapturedFrame[] = []
  const skippedFrames: SkippedFrame[] = []
  const consoleIssues: ConsoleIssue[] = []
  const networkFailures: NetworkFailure[] = []
  const telemetry: ViewportTelemetry[] = []

  const browser = await pw.chromium.launch({ headless: true })
  try {
    for (const viewportName of config.viewports) {
      const vp = viewportName === 'desktop' ? DESKTOP_VIEWPORT : MOBILE_VIEWPORT
      const contextOptions: Record<string, unknown> = {
        viewport: { width: vp.width, height: vp.height },
        deviceScaleFactor: vp.deviceScaleFactor,
        isMobile: vp.isMobile,
        hasTouch: vp.hasTouch,
        locale: config.locale,
        colorScheme: config.theme,
      }
      if (config.storageStatePath) {
        contextOptions.storageState = config.storageStatePath
      }

      const context = await browser.newContext(contextOptions)
      try {
        const page = await context.newPage()

        page.on('console', (rawMsg: unknown) => {
          const msg = rawMsg as {
            type(): string
            text(): string
            location(): { url?: string; lineNumber?: number }
          }
          if (msg.type() !== 'error') return
          const text = msg.text()
          if (allowRegexes.some((re) => re.test(text))) return
          const loc = msg.location()
          consoleIssues.push({
            viewport: viewportName,
            kind: 'console.error',
            message: text,
            location: loc?.url
              ? `${loc.url}${loc.lineNumber ? `:${loc.lineNumber}` : ''}`
              : undefined,
          })
        })

        page.on('pageerror', (rawErr: unknown) => {
          const err = rawErr as Error
          const text = err?.message ?? String(err)
          if (allowRegexes.some((re) => re.test(text))) return
          consoleIssues.push({
            viewport: viewportName,
            kind: 'pageerror',
            message: text,
          })
        })

        page.on('requestfailed', (rawReq: unknown) => {
          const req = rawReq as {
            url(): string
            method(): string
            failure(): { errorText?: string } | null
          }
          networkFailures.push({
            viewport: viewportName,
            url: req.url(),
            method: req.method(),
            failureText: req.failure()?.errorText ?? 'unknown',
          })
        })

        await page.goto(config.url, {
          waitUntil: 'domcontentloaded',
          timeout: config.timeoutMs,
        })
        // Best-effort network idle bounded to 4s so live SSE/WebSocket streams never hang capture
        await page
          .waitForLoadState('networkidle', {
            timeout: Math.min(4_000, config.timeoutMs),
          })
          .catch(() => undefined)

        // Ensure deterministic locale and theme attributes if the page respects Kanri hooks
        await page.evaluate(
          ({ locale, theme }: { locale: string; theme: 'light' | 'dark' }) => {
            if (!document.documentElement.lang) {
              document.documentElement.lang = locale
            }
            if (theme === 'dark') {
              document.documentElement.classList.add('dark')
            }
          },
          { locale: config.locale, theme: config.theme },
        )

        if (config.waitForSelector) {
          await page.waitForSelector(config.waitForSelector, {
            state: 'visible',
            timeout: config.timeoutMs,
          })
        }

        // Wait for web fonts to finish loading so CJK/Latin metrics are settled
        await page.evaluate(async () => {
          if (document.fonts && 'ready' in document.fonts) {
            await document.fonts.ready
          }
        })
        await page.waitForTimeout(config.settleMs)

        // Park pointer out of interactive targets for clean static capture
        await page.mouse.move(1, 1)
        await page.waitForTimeout(80)

        const baseTelemetry = await collectBaseViewportTelemetry(
          page,
          viewportName,
          vp,
        )
        const clip = await computeCaptureClip(
          page,
          config.componentSelector,
          vp,
        )

        const saveFrame = async (
          state: CaptureStateName,
          selectorUsed?: string,
          notes?: string,
          overrideClip?: { x: number; y: number; width: number; height: number } | null,
        ) => {
          const filePath = path.join(roundDir, `${viewportName}-${state}.png`)
          const effectiveClip =
            overrideClip === null ? undefined : (overrideClip ?? clip)
          const buf = await page.screenshot({
            path: filePath,
            type: 'png',
            fullPage: false,
            ...(effectiveClip ? { clip: effectiveClip } : {}),
          })
          frames.push({
            viewport: viewportName,
            viewportSize: {
              width: vp.width,
              height: vp.height,
              deviceScaleFactor: vp.deviceScaleFactor,
            },
            state,
            selectorUsed,
            filePath,
            mimeType: 'image/png',
            byteLength: buf.byteLength,
            base64: buf.toString('base64'),
            notes,
          })
        }

        // State 1: Static resting frame
        await saveFrame('static', config.componentSelector)

        // State 2 & 2b: Hover state (+ composite card sub-action focus deference on desktop)
        const compositeCardCandidates = config.hoverSelector
          ? [config.hoverSelector]
          : [
              '[data-testid^="folder-card-"]',
              'article:has([data-sub-action])',
              '.group:has([data-sub-action])',
              'button:not(:disabled)',
              'a[href]',
            ]
        const hoverTarget = await findFirstVisibleLocator(
          page,
          compositeCardCandidates,
        )
        if (hoverTarget) {
          await hoverTarget.locator.scrollIntoViewIfNeeded()

          // Check if target is a composite card supporting focus deference
          const subActionSelector =
            config.subHoverSelector ?? '[data-sub-action]'
          const subActionLoc = hoverTarget.locator
            .locator(subActionSelector)
            .first()
          const hasSubAction =
            viewportName === 'desktop' &&
            (await subActionLoc.count()) > 0 &&
            (await subActionLoc.isVisible())

          const readCardStyles = async () =>
            hoverTarget.locator.evaluate((el) => {
              const cardStyle = getComputedStyle(el)
              const primaryLink =
                el.querySelector('a, h1, h2, h3, [data-card-title]') ?? el
              const titleStyle = getComputedStyle(primaryLink)
              return {
                titleColor: titleStyle.color,
                borderColor: cardStyle.borderColor,
              }
            })

          const staticCardStyles = hasSubAction
            ? await readCardStyles()
            : undefined

          // Hover card primary link or safe card-body point away from sub-action
          const primaryLinkLoc = hoverTarget.locator
            .locator('a, h1, h2, h3, [data-card-title]')
            .first()
          const primaryLinkVisible =
            hasSubAction &&
            (await primaryLinkLoc.count()) > 0 &&
            (await primaryLinkLoc.isVisible())
          if (primaryLinkVisible) {
            await primaryLinkLoc.hover({ timeout: 5_000 })
          } else {
            const cardBox = await hoverTarget.locator.boundingBox()
            if (cardBox) {
              await page.mouse.move(
                cardBox.x + Math.min(cardBox.width * 0.5, cardBox.width - 8),
                cardBox.y + Math.min(cardBox.height * 0.5, cardBox.height - 8),
              )
            } else {
              await hoverTarget.locator.hover({ timeout: 5_000 })
            }
          }
          await page.waitForTimeout(180)
          const cardHoverStyles = hasSubAction
            ? await readCardStyles()
            : undefined
          await saveFrame('hover', hoverTarget.selector)

          if (hasSubAction && staticCardStyles && cardHoverStyles) {
            await subActionLoc.hover({ timeout: 5_000 })
            await page.waitForTimeout(180)
            const subHoverStyles = await readCardStyles()
            const titleChangedOnCardHover =
              cardHoverStyles.titleColor !== staticCardStyles.titleColor
            const borderChangedOnCardHover =
              cardHoverStyles.borderColor !== staticCardStyles.borderColor
            const titleDeferred = titleChangedOnCardHover
              ? subHoverStyles.titleColor === staticCardStyles.titleColor
              : borderChangedOnCardHover
                ? subHoverStyles.borderColor === staticCardStyles.borderColor
                : true

            baseTelemetry.focusDeference = {
              cardSelector: hoverTarget.selector,
              subActionSelector,
              staticTitleColor: staticCardStyles.titleColor,
              cardHoverTitleColor: cardHoverStyles.titleColor,
              subActionHoverTitleColor: subHoverStyles.titleColor,
              staticCardBorder: staticCardStyles.borderColor,
              cardHoverCardBorder: cardHoverStyles.borderColor,
              subActionHoverCardBorder: subHoverStyles.borderColor,
              titleDeferred,
            }
            await saveFrame(
              'sub-hover',
              `${hoverTarget.selector} >> ${subActionSelector}`,
              'Pointer moved onto independent sibling sub-action for focus deference check',
            )
          } else if (viewportName === 'desktop') {
            skippedFrames.push({
              viewport: viewportName,
              state: 'sub-hover',
              reason: `No visible composite card sub-action matched '${subActionSelector}'`,
            })
          }
        } else {
          skippedFrames.push({
            viewport: viewportName,
            state: 'hover',
            reason: 'No visible hoverable card or button found on route',
          })
          if (viewportName === 'desktop') {
            skippedFrames.push({
              viewport: viewportName,
              state: 'sub-hover',
              reason: 'Skipped because no hoverable composite card was found',
            })
          }
        }

        // State 3: Active press state (capture WHILE mouse is held down to inspect shadow collapse)
        const activeCandidates = config.activeSelector
          ? [config.activeSelector]
          : [
              'button.bg-primary:not(:disabled)',
              'button.bg-destructive:not(:disabled)',
              'button[type="submit"]:not(:disabled)',
              'button:not(:disabled)',
            ]
        const activeTarget = await findFirstVisibleLocator(
          page,
          activeCandidates,
        )
        if (activeTarget) {
          await activeTarget.locator.scrollIntoViewIfNeeded()
          await page.mouse.move(1, 1)
          await page.waitForTimeout(80)

          const readShadow = async () =>
            activeTarget.locator.evaluate((el) => getComputedStyle(el).boxShadow)

          const restBoxShadow = await readShadow()
          const box = await activeTarget.locator.boundingBox()
          if (box) {
            const cx = box.x + box.width / 2
            const cy = box.y + box.height / 2
            await page.mouse.move(cx, cy)
            await page.waitForTimeout(140)
            const hoverBoxShadow = await readShadow()

            await page.mouse.down()
            try {
              // Allow 95ms active press transition to settle before capturing
              await page.waitForTimeout(130)
              const activeBoxShadow = await readShadow()
              baseTelemetry.activeShadow = {
                selector: activeTarget.selector,
                restBoxShadow,
                hoverBoxShadow,
                activeBoxShadow,
                collapsedToNone:
                  activeBoxShadow === 'none' || activeBoxShadow === '',
              }
              await saveFrame(
                'active',
                activeTarget.selector,
                'Captured mid-press with pointer held down to verify shadow collapse',
              )
            } finally {
              await page.mouse.up()
              await page.mouse.move(1, 1)
              await page.waitForTimeout(120)
            }
          } else {
            skippedFrames.push({
              viewport: viewportName,
              state: 'active',
              reason: `Active target '${activeTarget.selector}' had no layout bounding box`,
            })
          }
        } else {
          skippedFrames.push({
            viewport: viewportName,
            state: 'active',
            reason: 'No visible enabled button found for active press capture',
          })
        }

        // State 4: Modal / AlertDialog open state
        const modalSelector =
          config.modalSelector ?? '[role="dialog"], [role="alertdialog"]'
        let modalVisible = false
        let modalOpenedByScript = false

        const existingModal = await findFirstVisibleLocator(page, [modalSelector])
        if (existingModal) {
          modalVisible = true
        } else {
          const triggerCandidates = config.modalTriggerSelector
            ? [config.modalTriggerSelector]
            : [
                '[data-visual-ratchet-modal-trigger]',
                'button[aria-haspopup="dialog"]:not(:disabled)',
              ]
          const trigger = await findFirstVisibleLocator(page, triggerCandidates)
          if (trigger) {
            await trigger.locator.click({ timeout: 5_000 })
            modalOpenedByScript = true
            try {
              await page.waitForSelector(modalSelector, {
                state: 'visible',
                timeout: 4_000,
              })
              await page.waitForTimeout(260) // Let entrance choreography settle
              modalVisible = true
            } catch {
              modalVisible = false
            }
          }
        }

        if (modalVisible) {
          const modalFound = await findFirstVisibleLocator(page, [modalSelector])
          if (modalFound) {
            const box = await modalFound.locator.boundingBox()
            if (box) {
              baseTelemetry.modalViewportClip = {
                selector: modalFound.selector,
                clippedLeft: box.x < 0,
                clippedTop: box.y < 0,
                clippedRight: box.x + box.width > vp.width + 1,
                clippedBottom: box.y + box.height > vp.height + 1,
              }
            }
          }
          // Always capture full viewport for modal state so scrim & layer separation are visible
          await saveFrame(
            'modal',
            modalSelector,
            'Full viewport capture showing modal tray layering and backdrop scrim',
            null,
          )
          if (modalOpenedByScript) {
            await page.keyboard.press('Escape')
            await page.waitForTimeout(180)
          }
        } else {
          skippedFrames.push({
            viewport: viewportName,
            state: 'modal',
            reason: config.modalTriggerSelector
              ? `Modal '${modalSelector}' did not become visible after clicking '${config.modalTriggerSelector}'`
              : 'No open dialog or [aria-haspopup="dialog"] trigger detected (pass --modal-trigger to test a specific modal)',
          })
        }

        telemetry.push(baseTelemetry)
        await page.close()
      } finally {
        await context.close()
      }
    }
  } finally {
    await browser.close()
  }

  return {
    url: config.url,
    capturedAt: new Date().toISOString(),
    theme: config.theme,
    locale: config.locale,
    frames,
    skippedFrames,
    consoleIssues,
    networkFailures,
    telemetry,
  }
}

// ---------------------------------------------------------------------------
// 8. CLI Argument Parsing & Orchestration
// ---------------------------------------------------------------------------

export function sanitizeRouteSlug(rawUrl: string): string {
  try {
    const parsed = new URL(rawUrl)
    const slug = `${parsed.pathname}${parsed.hash}`
      .replace(/^\/+/, '')
      .replace(/[^a-zA-Z0-9_-]+/g, '-')
      .replace(/^-+|-+$/g, '')
    return slug || 'root'
  } catch {
    return 'route'
  }
}

export function parseCliArgs(argv: string[]): {
  help: boolean
  config: VisualRatchetCliConfig
} {
  let help = false
  let url = 'http://localhost:5173/'
  let routeSlug: string | undefined
  let componentSelector: string | undefined
  let hoverSelector: string | undefined
  let subHoverSelector: string | undefined
  let activeSelector: string | undefined
  let modalTriggerSelector: string | undefined
  let modalSelector: string | undefined
  let waitForSelector: string | undefined
  let storageStatePath: string | undefined
  let theme: 'light' | 'dark' = 'light'
  let locale = 'zh-Hans'
  let viewports: ViewportName[] = ['desktop', 'mobile']
  let resolution: DecisionMediaResolution = 'high'
  let model = DEFAULT_MODEL
  let minScore = DEFAULT_MIN_SCORE
  let maxAnomaly = DEFAULT_MAX_ANOMALY
  let round = 1
  let recommendedRounds = DEFAULT_RECOMMENDED_ROUNDS
  let settleMs = 300
  let timeoutMs = 30_000
  let strictStates = false
  let dryRun = false
  let jsonOutput = false
  let outDir = path.resolve(process.cwd(), '.cache', 'visual-ratchet')
  const allowConsolePatterns: string[] = []

  const takeValue = (flag: string, idx: number): string => {
    const next = argv[idx + 1]
    if (!next || next.startsWith('--')) {
      throw new Error(`Missing value for option ${flag}`)
    }
    return next
  }

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]
    switch (arg) {
      case '-h':
      case '--help':
        help = true
        break
      case '--url':
        url = takeValue(arg, i++)
        break
      case '--slug':
        routeSlug = takeValue(arg, i++)
        break
      case '--component':
        componentSelector = takeValue(arg, i++)
        break
      case '--hover-selector':
        hoverSelector = takeValue(arg, i++)
        break
      case '--sub-hover-selector':
        subHoverSelector = takeValue(arg, i++)
        break
      case '--active-selector':
        activeSelector = takeValue(arg, i++)
        break
      case '--modal-trigger':
        modalTriggerSelector = takeValue(arg, i++)
        break
      case '--modal-selector':
        modalSelector = takeValue(arg, i++)
        break
      case '--wait-for':
        waitForSelector = takeValue(arg, i++)
        break
      case '--storage-state':
        storageStatePath = takeValue(arg, i++)
        break
      case '--theme': {
        const val = takeValue(arg, i++)
        if (val !== 'light' && val !== 'dark') {
          throw new Error(`Invalid --theme '${val}'; expected 'light' or 'dark'`)
        }
        theme = val
        break
      }
      case '--locale':
        locale = takeValue(arg, i++)
        break
      case '--viewports': {
        const parts = takeValue(arg, i++)
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
        for (const p of parts) {
          if (p !== 'desktop' && p !== 'mobile') {
            throw new Error(
              `Invalid viewport '${p}'; expected 'desktop' and/or 'mobile'`,
            )
          }
        }
        if (parts.length === 0) {
          throw new Error('--viewports must specify at least one viewport')
        }
        viewports = parts as ViewportName[]
        break
      }
      case '--resolution': {
        const val = takeValue(arg, i++)
        if (
          val !== 'low' &&
          val !== 'medium' &&
          val !== 'high' &&
          val !== 'ultra_high'
        ) {
          throw new Error(
            `Invalid --resolution '${val}'; expected low|medium|high|ultra_high`,
          )
        }
        resolution = val
        break
      }
      case '--model':
        model = takeValue(arg, i++)
        break
      case '--min-score': {
        const num = Number(takeValue(arg, i++))
        if (!Number.isFinite(num) || num < 1 || num > 10) {
          throw new Error('--min-score must be a number in [1, 10]')
        }
        minScore = num
        break
      }
      case '--max-anomaly': {
        const num = Number(takeValue(arg, i++))
        if (!Number.isFinite(num) || num < 0 || num > 1) {
          throw new Error('--max-anomaly must be a number in [0, 1]')
        }
        maxAnomaly = num
        break
      }
      case '--round': {
        const num = Number(takeValue(arg, i++))
        if (!Number.isInteger(num) || num < 1) {
          throw new Error('--round must be a positive integer')
        }
        round = num
        break
      }
      case '--recommended-rounds': {
        const num = Number(takeValue(arg, i++))
        if (!Number.isInteger(num) || num < 1) {
          throw new Error('--recommended-rounds must be a positive integer')
        }
        recommendedRounds = num
        break
      }
      case '--settle-ms': {
        const num = Number(takeValue(arg, i++))
        if (!Number.isFinite(num) || num < 0) {
          throw new Error('--settle-ms must be a non-negative number')
        }
        settleMs = num
        break
      }
      case '--timeout-ms': {
        const num = Number(takeValue(arg, i++))
        if (!Number.isFinite(num) || num < 1000) {
          throw new Error('--timeout-ms must be >= 1000')
        }
        timeoutMs = num
        break
      }
      case '--out-dir':
        outDir = path.resolve(process.cwd(), takeValue(arg, i++))
        break
      case '--allow-console':
        allowConsolePatterns.push(takeValue(arg, i++))
        break
      case '--strict-states':
        strictStates = true
        break
      case '--dry-run':
        dryRun = true
        break
      case '--json':
        jsonOutput = true
        break
      default:
        throw new Error(`Unknown CLI argument: ${arg}`)
    }
  }

  return {
    help,
    config: {
      url,
      routeSlug: routeSlug ?? sanitizeRouteSlug(url),
      componentSelector,
      hoverSelector,
      subHoverSelector,
      activeSelector,
      modalTriggerSelector,
      modalSelector,
      waitForSelector,
      storageStatePath,
      theme,
      locale,
      viewports,
      resolution,
      model,
      minScore,
      maxAnomaly,
      round,
      recommendedRounds,
      settleMs,
      timeoutMs,
      strictStates,
      dryRun,
      jsonOutput,
      outDir,
      allowConsolePatterns,
    },
  }
}

export function getUsageHelp(): string {
  return `Kanri Visual Ratchet — Playwright + Gemini Decisions API (gemini-decision-2) 开发期视觉自检工具

用法:
  pnpm --dir web run visual:ratchet -- [options]
  node web/scripts/visual-ratchet.ts [options]

核心参数:
  --url <url>                   待检路由 URL（默认: http://localhost:5173/）
  --component <css>             仅裁切指定组件区域（自动保留 24px 外部柔影安全边）
  --hover-selector <css>        指定 Hover 态与复合卡片目标选择器
  --sub-hover-selector <css>    指定复合卡片内独立兄弟子热区（默认: [data-sub-action]）
  --active-selector <css>       指定 Active 按压态按钮选择器（默认自动匹配实心主按钮）
  --modal-trigger <css>         指定唤起 Modal/AlertDialog 的触发按钮选择器
  --modal-selector <css>        指定弹窗容器选择器（默认: [role="dialog"], [role="alertdialog"]）
  --wait-for <css>              页面就绪等待选择器
  --storage-state <file>        Playwright 登录态 JSON（用于需鉴权的工作区路由）

视口与主题:
  --viewports <list>            desktop,mobile（默认双视口）
  --theme <light|dark>          主题模式（默认: light）
  --locale <lang>               界面语言标签（默认: zh-Hans，支持 zh-Hant/ja/ko/en）
  --resolution <level>          Decisions API 图像分辨率: low|medium|high|ultra_high（默认: high）

门槛与爬山轮次:
  --round <n>                   当前自检轮次（默认: 1，建议交付前跑满 2 轮）
  --min-score <float>           整体器物温度与呼吸感最低分（1–10，默认: 8.8）
  --max-anomaly <float>         单项异常概率上限（0–1，默认: 0.20）
  --strict-states               缺失任意交互态截图时直接判为回炉阻塞项
  --allow-console <regex>       允许忽略的特定控制台报错正则（可重复传入）
  --out-dir <dir>               截图与历史报告输出目录（默认: .cache/visual-ratchet）
  --dry-run                     仅执行 Playwright 截图与 DOM 光学采集，不调用 Gemini API
  --json                        输出机器可读 JSON 报告

环境变量:
  GEMINI_API_KEY                Google AI Studio API Key（非 --dry-run 时必填）
`
}

async function readPreviousReport(
  outDir: string,
  routeSlug: string,
  currentRound: number,
): Promise<VisualRatchetReport | null> {
  if (currentRound <= 1) return null
  const prevPath = path.join(
    outDir,
    routeSlug,
    `round-${currentRound - 1}.report.json`,
  )
  try {
    const raw = await readFile(prevPath, 'utf8')
    return JSON.parse(raw) as VisualRatchetReport
  } catch {
    return null
  }
}

export async function runVisualRatchet(
  config: VisualRatchetCliConfig,
  deps: {
    captureFn?: (cfg: VisualRatchetCliConfig) => Promise<CaptureBundle>
    client?: DecisionsApiClient
    apiKey?: string
  } = {},
): Promise<{ report?: VisualRatchetReport; dryRunBundle?: CaptureBundle }> {
  const captureFn = deps.captureFn ?? capturePlaywrightBundle
  const bundle = await captureFn(config)

  if (config.dryRun) {
    const request = buildDecisionRequest(bundle, {
      model: config.model,
      resolution: config.resolution,
    })
    const summaryPath = path.join(
      config.outDir,
      config.routeSlug,
      `round-${config.round}.dry-run.json`,
    )
    await mkdir(path.dirname(summaryPath), { recursive: true })
    await writeFile(
      summaryPath,
      JSON.stringify(
        {
          dryRun: true,
          url: bundle.url,
          model: request.model,
          questionCount: Object.keys(request.questions).length,
          questionKeys: Object.keys(request.questions),
          capturedFrames: bundle.frames.map((frame) => {
            const rest = { ...frame }
            delete (rest as Partial<CapturedFrame>).base64
            return rest
          }),
          skippedFrames: bundle.skippedFrames,
          consoleIssues: bundle.consoleIssues,
          telemetry: bundle.telemetry,
        },
        null,
        2,
      ),
      'utf8',
    )
    return { dryRunBundle: bundle }
  }

  const apiKey = deps.apiKey ?? process.env.GEMINI_API_KEY?.trim()
  if (!deps.client && !apiKey) {
    throw new Error(
      'Missing GEMINI_API_KEY environment variable. Export GEMINI_API_KEY or pass --dry-run to verify Playwright capture only.',
    )
  }

  const client = deps.client ?? (await loadGenAIClient(apiKey!))
  const request = buildDecisionRequest(bundle, {
    model: config.model,
    resolution: config.resolution,
  })

  // Single forward pass over shared multimodal image context (billed once, 0 output tokens)
  const response = await client.decisions.create(request, {
    timeout: config.timeoutMs,
  })

  const previousReport = await readPreviousReport(
    config.outDir,
    config.routeSlug,
    config.round,
  )

  const report = evaluateRatchetResponse({
    bundle,
    response,
    config,
    previousReport,
  })

  const slugDir = path.join(config.outDir, config.routeSlug)
  await mkdir(slugDir, { recursive: true })
  await writeFile(
    path.join(slugDir, `round-${config.round}.report.json`),
    JSON.stringify(report, null, 2),
    'utf8',
  )
  await writeFile(
    path.join(slugDir, 'latest.report.json'),
    JSON.stringify(report, null, 2),
    'utf8',
  )

  return { report }
}

async function main(): Promise<void> {
  let parsed: ReturnType<typeof parseCliArgs>
  try {
    parsed = parseCliArgs(process.argv.slice(2))
  } catch (err) {
    console.error(
      `Argument error: ${err instanceof Error ? err.message : String(err)}\n`,
    )
    console.error(getUsageHelp())
    process.exitCode = 2
    return
  }

  if (parsed.help) {
    console.log(getUsageHelp())
    return
  }

  try {
    const result = await runVisualRatchet(parsed.config)
    if (result.dryRunBundle) {
      const b = result.dryRunBundle
      console.log(
        JSON.stringify(
          {
            dryRun: true,
            url: b.url,
            frames: b.frames.map((f) => ({
              viewport: f.viewport,
              state: f.state,
              filePath: f.filePath,
              bytes: f.byteLength,
            })),
            skippedFrames: b.skippedFrames,
            consoleIssues: b.consoleIssues,
            telemetry: b.telemetry,
          },
          null,
          2,
        ),
      )
      if (b.consoleIssues.length > 0) {
        process.exitCode = 1
      }
      return
    }

    if (!result.report) return
    if (parsed.config.jsonOutput) {
      console.log(JSON.stringify(result.report, null, 2))
    } else {
      console.log(formatHumanReport(result.report))
    }

    if (!result.report.passed) {
      process.exitCode = 1
    }
  } catch (err) {
    console.error(
      `Visual ratchet failed: ${err instanceof Error ? err.message : String(err)}`,
    )
    process.exitCode = 2
  }
}

const isEntrypoint =
  process.argv[1] !== undefined &&
  path.resolve(process.argv[1]) === path.resolve(fileURLToPath(import.meta.url))

if (isEntrypoint) {
  void main()
}
