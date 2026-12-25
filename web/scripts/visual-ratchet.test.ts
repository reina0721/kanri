// @vitest-environment node
import { mkdtemp, rm } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { describe, expect, it, vi } from 'vitest'
import {
  DEFAULT_MAX_ANOMALY,
  DEFAULT_MIN_SCORE,
  DEFAULT_MODEL,
  QUESTION_META,
  SCORE_RUBRIC_1_TO_10,
  buildDecisionRequest,
  buildVisualRatchetQuestions,
  computeRatchetDelta,
  evaluateRatchetResponse,
  formatHumanReport,
  parseCliArgs,
  runVisualRatchet,
  type CaptureBundle,
  type CheckQuestionKey,
  type CreateDecisionResponse,
  type DecisionsApiClient,
} from './visual-ratchet'

function makeSampleBundle(overrides: Partial<CaptureBundle> = {}): CaptureBundle {
  const base64Png = Buffer.from('fake-png-bytes').toString('base64')
  return {
    url: 'http://localhost:5173/spaces/demo',
    capturedAt: '2026-12-25T08:30:00.000Z',
    theme: 'light',
    locale: 'zh-Hans',
    frames: [
      {
        viewport: 'desktop',
        viewportSize: { width: 1440, height: 900, deviceScaleFactor: 2 },
        state: 'static',
        filePath: '/tmp/desktop-static.png',
        mimeType: 'image/png',
        byteLength: 14,
        base64: base64Png,
      },
      {
        viewport: 'desktop',
        viewportSize: { width: 1440, height: 900, deviceScaleFactor: 2 },
        state: 'hover',
        selectorUsed: '[data-testid^="folder-card-"]',
        filePath: '/tmp/desktop-hover.png',
        mimeType: 'image/png',
        byteLength: 14,
        base64: base64Png,
      },
      {
        viewport: 'desktop',
        viewportSize: { width: 1440, height: 900, deviceScaleFactor: 2 },
        state: 'sub-hover',
        selectorUsed: '[data-testid^="folder-card-"] >> [data-sub-action]',
        filePath: '/tmp/desktop-sub-hover.png',
        mimeType: 'image/png',
        byteLength: 14,
        base64: base64Png,
      },
      {
        viewport: 'desktop',
        viewportSize: { width: 1440, height: 900, deviceScaleFactor: 2 },
        state: 'active',
        selectorUsed: 'button.bg-primary:not(:disabled)',
        filePath: '/tmp/desktop-active.png',
        mimeType: 'image/png',
        byteLength: 14,
        base64: base64Png,
      },
      {
        viewport: 'desktop',
        viewportSize: { width: 1440, height: 900, deviceScaleFactor: 2 },
        state: 'modal',
        selectorUsed: '[role="dialog"]',
        filePath: '/tmp/desktop-modal.png',
        mimeType: 'image/png',
        byteLength: 14,
        base64: base64Png,
      },
      {
        viewport: 'mobile',
        viewportSize: { width: 390, height: 844, deviceScaleFactor: 2 },
        state: 'static',
        filePath: '/tmp/mobile-static.png',
        mimeType: 'image/png',
        byteLength: 14,
        base64: base64Png,
      },
    ],
    skippedFrames: [],
    consoleIssues: [],
    networkFailures: [],
    telemetry: [
      {
        viewport: 'desktop',
        width: 1440,
        height: 900,
        rootLang: 'zh-Hans',
        colorScheme: 'light',
        rootBackground: 'rgb(255, 255, 255)',
        horizontalOverflowPx: 0,
        nestedHardBorderPanels: 0,
        cjkEllipsis: {
          centeredEllipsisCount: 2,
          baselineEllipsisCount: 0,
          sampleBaselineOffenders: [],
        },
        activeShadow: {
          selector: 'button.bg-primary',
          restBoxShadow: '0px 1px 2px rgba(0, 0, 0, 0.2)',
          hoverBoxShadow: '0px 2px 6px rgba(0, 0, 0, 0.28)',
          activeBoxShadow: 'none',
          collapsedToNone: true,
        },
        focusDeference: {
          cardSelector: '[data-testid="folder-card-readme"]',
          subActionSelector: '[data-sub-action]',
          staticTitleColor: 'rgb(31, 35, 40)',
          cardHoverTitleColor: 'rgb(37, 99, 235)',
          subActionHoverTitleColor: 'rgb(31, 35, 40)',
          titleDeferred: true,
        },
      },
    ],
    ...overrides,
  }
}

function makePassingDecisionResponse(
  overrides: Partial<Record<CheckQuestionKey, CreateDecisionResponse['answers'][string]>> = {},
): CreateDecisionResponse {
  const answers: NonNullable<CreateDecisionResponse['answers']> = {
    borderless_two_tone_tray_hierarchy: {
      type: 'noul',
      noul: 0.94,
      confidence: 0.94,
    },
    active_press_shadow_collapse: {
      type: 'noul',
      noul: 0.96,
      confidence: 0.96,
    },
    composite_card_focus_deference: {
      type: 'noul',
      noul: 0.92,
      confidence: 0.92,
    },
    cjk_ellipsis_centered_alignment: {
      type: 'noul',
      noul: 0.97,
      confidence: 0.97,
    },
    control_overlap_or_clipping: {
      type: 'noul',
      noul: 0.03,
      confidence: 0.97,
    },
    pure_canvas_zero_tint_haze: {
      type: 'noul',
      noul: 0.95,
      confidence: 0.95,
    },
    modal_backdrop_layer_separation: {
      type: 'noul',
      noul: 0.93,
      confidence: 0.93,
    },
    typography_cjk_and_tabular_stability: {
      type: 'noul',
      noul: 0.91,
      confidence: 0.91,
    },
    responsive_mobile_ergonomics: {
      type: 'noul',
      noul: 0.9,
      confidence: 0.9,
    },
    // 0-based index 8.15 -> 9.15 / 10 on 1–10 scale
    tactile_warmth_and_breathing_score: {
      type: 'score',
      score: 8.15,
      legend: Object.fromEntries(
        SCORE_RUBRIC_1_TO_10.map((desc, idx) => [String(idx), desc]),
      ),
      probabilities: { '7': 0.1, '8': 0.65, '9': 0.25 },
      confidence: 0.89,
    },
  }

  for (const [k, v] of Object.entries(overrides)) {
    if (v) answers[k] = v
  }

  return {
    answers,
    usage: {
      total_input_tokens: 4820,
      input_tokens_by_modality: [
        { modality: 'image', tokens: 3840 },
        { modality: 'text', tokens: 980 },
      ],
      total_output_tokens: 0,
      total_tokens: 4820,
    },
  }
}

describe('visual-ratchet Decisions API schema & gating', () => {
  it('builds exactly 10 Decisions API questions conforming to key and criteria rules', () => {
    const questions = buildVisualRatchetQuestions()
    const keys = Object.keys(questions)
    expect(keys).toHaveLength(10)
    expect(QUESTION_META).toHaveLength(10)

    const validKeyRe = /^[A-Za-z0-9_-]{1,64}$/
    for (const key of keys) {
      expect(key).toMatch(validKeyRe)
    }

    const scoreQ = questions.tactile_warmth_and_breathing_score
    expect(scoreQ.type).toBe('score')
    if (scoreQ.type === 'score') {
      expect(Array.isArray(scoreQ.criteria)).toBe(true)
      expect(scoreQ.criteria).toHaveLength(10)
      expect(scoreQ.criteria.every((c) => c.trim().length > 0)).toBe(true)
    }
  })

  it('packs shared multimodal image + text blocks using Interactions content schema', () => {
    const bundle = makeSampleBundle()
    const req = buildDecisionRequest(bundle, {
      model: DEFAULT_MODEL,
      resolution: 'high',
    })

    expect(req.model).toBe('gemini-decision-2')
    expect(Array.isArray(req.input)).toBe(true)
    if (Array.isArray(req.input)) {
      const imageBlocks = req.input.filter((b) => b.type === 'image')
      expect(imageBlocks).toHaveLength(bundle.frames.length)
      for (const img of imageBlocks) {
        if (img.type === 'image') {
          expect(img.mime_type).toBe('image/png')
          expect(img.resolution).toBe('high')
          expect(typeof img.data).toBe('string')
        }
      }
      // Every text block ends with a newline so adjacent blocks never merge without separator
      const textBlocks = req.input.filter((b) => b.type === 'text')
      expect(textBlocks.every((t) => t.type === 'text' && t.text.endsWith('\n'))).toBe(
        true,
      )
    }
  })

  it('converts 0-based Decisions score to 1–10 scale and enforces >= 8.8 threshold', () => {
    const bundle = makeSampleBundle()
    const baseCfg = {
      model: DEFAULT_MODEL,
      routeSlug: 'spaces-demo',
      minScore: DEFAULT_MIN_SCORE,
      maxAnomaly: DEFAULT_MAX_ANOMALY,
      round: 1,
      recommendedRounds: 2,
      strictStates: false,
    }

    // Raw 7.79 -> 8.79 / 10 => MUST FAIL (< 8.8)
    const belowReport = evaluateRatchetResponse({
      bundle,
      response: makePassingDecisionResponse({
        tactile_warmth_and_breathing_score: {
          type: 'score',
          score: 7.79,
          legend: {},
          probabilities: { '7': 0.21, '8': 0.79 },
          confidence: 0.84,
        },
      }),
      config: baseCfg,
    })
    expect(belowReport.overallScore1to10).toBe(8.79)
    expect(belowReport.passed).toBe(false)
    expect(
      belowReport.reworkItems.some(
        (item) => item.key === 'tactile_warmth_and_breathing_score',
      ),
    ).toBe(true)

    // Raw 7.80 -> 8.80 / 10 => MUST PASS (>= 8.8)
    const passReport = evaluateRatchetResponse({
      bundle,
      response: makePassingDecisionResponse({
        tactile_warmth_and_breathing_score: {
          type: 'score',
          score: 7.8,
          legend: {},
          probabilities: { '7': 0.2, '8': 0.8 },
          confidence: 0.85,
        },
      }),
      config: baseCfg,
    })
    expect(passReport.overallScore1to10).toBe(8.8)
    expect(passReport.passed).toBe(true)
    expect(passReport.usage.totalOutputTokens).toBe(0)
  })

  it('flags noul anomalies > 0.20 across both compliant and defect polarities', () => {
    const bundle = makeSampleBundle()
    const report = evaluateRatchetResponse({
      bundle,
      response: makePassingDecisionResponse({
        // compliant polarity: noul=0.75 => anomaly=0.25 > 0.20 (FAIL)
        active_press_shadow_collapse: {
          type: 'noul',
          noul: 0.75,
          confidence: 0.75,
        },
        // defect polarity: noul=0.32 => anomaly=0.32 > 0.20 (FAIL)
        control_overlap_or_clipping: {
          type: 'noul',
          noul: 0.32,
          confidence: 0.68,
        },
      }),
      config: {
        model: DEFAULT_MODEL,
        routeSlug: 'spaces-demo',
        minScore: DEFAULT_MIN_SCORE,
        maxAnomaly: DEFAULT_MAX_ANOMALY,
        round: 1,
        recommendedRounds: 2,
        strictStates: false,
      },
    })

    expect(report.passed).toBe(false)
    const failedKeys = report.reworkItems.map((i) => i.key)
    expect(failedKeys).toContain('active_press_shadow_collapse')
    expect(failedKeys).toContain('control_overlap_or_clipping')

    const formatted = formatHumanReport(report)
    expect(formatted).toContain('REWORK REQUIRED')
    expect(formatted).toContain('具体回炉项')
    expect(formatted).toContain('第 2/2 轮爬山自检')
  })

  it('blocks delivery when browser console errors exist even if all visual scores pass', () => {
    const bundle = makeSampleBundle({
      consoleIssues: [
        {
          viewport: 'desktop',
          kind: 'console.error',
          message: 'Uncaught TypeError: cannot read properties of undefined',
        },
      ],
    })
    const report = evaluateRatchetResponse({
      bundle,
      response: makePassingDecisionResponse(),
      config: {
        model: DEFAULT_MODEL,
        routeSlug: 'spaces-demo',
        minScore: DEFAULT_MIN_SCORE,
        maxAnomaly: DEFAULT_MAX_ANOMALY,
        round: 2,
        recommendedRounds: 2,
        strictStates: false,
      },
    })

    expect(report.passed).toBe(false)
    expect(report.reworkItems[0]?.key).toBe('console_zero_errors')
    expect(report.reworkItems[0]?.severity).toBe('blocker')
  })

  it('tracks Round 1 -> Round 2 hill-climbing deltas and persists reports via mock client', async () => {
    const tmpDir = await mkdtemp(path.join(os.tmpdir(), 'kanri-ratchet-test-'))
    try {
      const bundle = makeSampleBundle()
      const createMock = vi
        .fn()
        .mockResolvedValueOnce(
          makePassingDecisionResponse({
            cjk_ellipsis_centered_alignment: {
              type: 'noul',
              noul: 0.62,
              confidence: 0.62,
            },
            tactile_warmth_and_breathing_score: {
              type: 'score',
              score: 7.4,
              legend: {},
              probabilities: { '7': 0.6, '8': 0.4 },
              confidence: 0.81,
            },
          }),
        )
        .mockResolvedValueOnce(makePassingDecisionResponse())

      const mockClient: DecisionsApiClient = {
        decisions: {
          create: createMock,
        },
      }

      const { config: r1Config } = parseCliArgs([
        '--url',
        'http://localhost:5173/spaces/demo',
        '--round',
        '1',
        '--out-dir',
        tmpDir,
      ])
      const r1 = await runVisualRatchet(r1Config, {
        captureFn: async () => bundle,
        client: mockClient,
      })
      expect(r1.report?.passed).toBe(false)
      expect(r1.report?.overallScore1to10).toBe(8.4)

      const { config: r2Config } = parseCliArgs([
        '--url',
        'http://localhost:5173/spaces/demo',
        '--round',
        '2',
        '--out-dir',
        tmpDir,
      ])
      const r2 = await runVisualRatchet(r2Config, {
        captureFn: async () => bundle,
        client: mockClient,
      })

      expect(createMock).toHaveBeenCalledTimes(2)
      expect(r2.report?.passed).toBe(true)
      expect(r2.report?.overallScore1to10).toBe(9.15)
      expect(r2.report?.deltaFromPrevious?.previousRound).toBe(1)
      expect(r2.report?.deltaFromPrevious?.scoreDelta).toBe(0.75)
      expect(r2.report?.deltaFromPrevious?.resolvedKeys).toContain(
        'cjk_ellipsis_centered_alignment',
      )
      expect(r2.report?.deltaFromPrevious?.regressedKeys).toHaveLength(0)

      // Direct delta regression check
      const regressedDelta = computeRatchetDelta(r2.report!, r1.report!)
      expect(regressedDelta.regressedKeys).toContain(
        'cjk_ellipsis_centered_alignment',
      )
    } finally {
      await rm(tmpDir, { recursive: true, force: true })
    }
  })
})
