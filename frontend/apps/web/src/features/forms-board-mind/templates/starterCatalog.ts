import type { FormDefinition } from '../forms/types'
import { COVER_GRADIENT_PRESETS, buildMatrixOptions, makeId } from '../forms/types'
import type { MindDocument } from '../mind/types'

export type TemplateSuite = 'doc' | 'form' | 'bitable' | 'sheet' | 'whiteboard' | 'mindnote'

export type LocalizedString = {
  'zh-Hans': string
  'zh-Hant': string
  en: string
  ja: string
  ko: string
}

export interface BitableStarterSeed {
  tableName: string
  description: string
  fields: Array<{
    name: string
    type: string
    width?: number
    config?: Record<string, unknown>
  }>
  sampleRows: Array<Record<string, unknown>>
}

export interface StarterTemplateItem {
  id: string
  suite: TemplateSuite
  category: LocalizedString
  name: LocalizedString
  description: LocalizedString
  tags: string[]
  defaultFilename: string
  previewMarkdown: LocalizedString
  buildContent: (vars: TemplateVars, lang: string) => string
  buildFormDef?: (vars: TemplateVars, lang: string) => Partial<FormDefinition>
  buildBitableSeed?: (vars: TemplateVars, lang: string) => BitableStarterSeed
}

export interface TemplateVars {
  title: string
  date: string
  author: string
  space: string
}

export function pickLocalized(loc: LocalizedString, lang: string): string {
  const lower = (lang || 'zh-Hans').toLowerCase()
  if (lower.startsWith('zh-hant') || lower.startsWith('zh-tw') || lower.startsWith('zh-hk')) {
    return loc['zh-Hant']
  }
  if (lower.startsWith('zh')) return loc['zh-Hans']
  if (lower.startsWith('ja')) return loc.ja
  if (lower.startsWith('ko')) return loc.ko
  return loc.en
}

export function interpolateTemplateVars(raw: string, vars: TemplateVars): string {
  return raw
    .replace(/\{\{title\}\}/g, vars.title)
    .replace(/\{\{date\}\}/g, vars.date)
    .replace(/\{\{author\}\}/g, vars.author)
    .replace(/\{\{space\}\}/g, vars.space)
}

function makeBoardRect(
  id: string,
  x: number,
  y: number,
  width: number,
  height: number,
  bg: string,
  stroke: string,
  label?: string,
) {
  const base: Record<string, unknown>[] = [
    {
      id,
      type: 'rectangle',
      x,
      y,
      width,
      height,
      angle: 0,
      strokeColor: stroke,
      backgroundColor: bg,
      fillStyle: 'solid',
      strokeWidth: 2,
      strokeStyle: 'solid',
      roughness: 1,
      opacity: 100,
      groupIds: [],
      frameId: null,
      roundness: { type: 3 },
      seed: Math.floor(Math.random() * 100000),
      version: 1,
      versionNonce: 1,
      isDeleted: false,
      boundElements: label ? [{ type: 'text', id: `${id}_txt` }] : null,
      updated: Date.now(),
      link: null,
      locked: false,
    },
  ]
  if (label) {
    base.push({
      id: `${id}_txt`,
      type: 'text',
      x: x + 12,
      y: y + height / 2 - 10,
      width: width - 24,
      height: 24,
      angle: 0,
      strokeColor: '#1e293b',
      backgroundColor: 'transparent',
      fillStyle: 'solid',
      strokeWidth: 1,
      strokeStyle: 'solid',
      roughness: 0,
      opacity: 100,
      groupIds: [],
      frameId: null,
      roundness: null,
      seed: Math.floor(Math.random() * 100000),
      version: 1,
      versionNonce: 1,
      isDeleted: false,
      boundElements: null,
      updated: Date.now(),
      link: null,
      locked: false,
      text: label,
      fontSize: 16,
      fontFamily: 1,
      textAlign: 'center',
      verticalAlign: 'middle',
      containerId: id,
      originalText: label,
      autoResize: true,
      lineHeight: 1.25,
    })
  }
  return base
}

export const STARTER_TEMPLATES: StarterTemplateItem[] = [
  // =========================================================================
  // 1-3: CLOUD DOC (.md)
  // =========================================================================
  {
    id: 'starter-doc-prd',
    suite: 'doc',
    category: {
      'zh-Hans': '产品研发',
      'zh-Hant': '產品研發',
      en: 'Product',
      ja: 'プロダクト',
      ko: '제품 기획',
    },
    name: {
      'zh-Hans': '产品需求文档 (PRD)',
      'zh-Hant': '產品需求文件 (PRD)',
      en: 'Product Requirements Doc (PRD)',
      ja: 'プロダクト要件定義書 (PRD)',
      ko: '제품 요구사항 정의서 (PRD)',
    },
    description: {
      'zh-Hans': '包含背景目标、用户故事、验收标准与发布里程碑的标准 PRD 模板。',
      'zh-Hant': '包含背景目標、使用者故事、驗收標準與發佈里程碑的標準 PRD 範本。',
      en: 'Structured PRD with context, goals, user stories, acceptance criteria, and rollout plan.',
      ja: '背景・目的・ユーザーストーリー・受入基準・リリース計画を網羅した PRD。',
      ko: '배경, 목표, 사용자 스토리, 인수 조건 및 출시 일정을 담은 표준 PRD 템플릿.',
    },
    tags: ['prd', 'product', 'spec'],
    defaultFilename: '{{title}}.md',
    previewMarkdown: {
      'zh-Hans': '# {{title}}\n\n> 空间：{{space}} · 作者：{{author}} · 日期：{{date}}\n\n## 1. 背景与目标\n- 解决的核心用户痛点\n- 可量化的成功指标 (KPI)\n\n## 2. 功能范围与验收标准\n- [ ] 核心主流程闭环\n- [ ] 边界异常与降级策略\n\n## 3. 排期与风险',
      'zh-Hant': '# {{title}}\n\n> 空間：{{space}} · 作者：{{author}} · 日期：{{date}}\n\n## 1. 背景與目標\n- 解決的核心使用者痛點\n- 可量化的成功指標 (KPI)\n\n## 2. 功能範圍與驗收標準\n- [ ] 核心主流程閉環\n- [ ] 邊界異常與降級策略',
      en: '# {{title}}\n\n> Space: {{space}} · Author: {{author}} · Date: {{date}}\n\n## 1. Problem & Goals\n- Core user friction to solve\n- Measurable success metrics\n\n## 2. Scope & Acceptance Criteria\n- [ ] Primary end-to-end flow\n- [ ] Edge cases & fallback handling\n\n## 3. Rollout & Risks',
      ja: '# {{title}}\n\n> スペース：{{space}} · 作成者：{{author}} · 日付：{{date}}\n\n## 1. 背景と目的\n- 解決すべきユーザー課題\n- 成功指標 (KPI)\n\n## 2. 機能範囲と受入基準\n- [ ] 主要フロー実装\n- [ ] 例外・フォールバック設計',
      ko: '# {{title}}\n\n> 스페이스: {{space}} · 작성자: {{author}} · 날짜: {{date}}\n\n## 1. 배경 및 목표\n- 해결할 핵심 사용자 문제\n- 정량적 성공 지표 (KPI)\n\n## 2. 범위 및 인수 조건\n- [ ] 핵심 플로우 구현\n- [ ] 예외 및 폴백 처리',
    },
    buildContent: (vars, lang) =>
      interpolateTemplateVars(pickLocalized(STARTER_TEMPLATES[0]!.previewMarkdown, lang), vars),
  },
  {
    id: 'starter-doc-weekly-sync',
    suite: 'doc',
    category: {
      'zh-Hans': '会议纪要',
      'zh-Hant': '會議紀要',
      en: 'Meetings',
      ja: '議事録',
      ko: '회의록',
    },
    name: {
      'zh-Hans': '团队周会纪要与行动项',
      'zh-Hant': '團隊週會紀要與行動項',
      en: 'Weekly Sync & Action Items',
      ja: '週次定例ミーティング議事録',
      ko: '주간 팀 회의록 및 액션 아이템',
    },
    description: {
      'zh-Hans': '清晰沉淀进展同步、核心决策与负责人跟进清单，杜绝会后失焦。',
      'zh-Hant': '清晰沉澱進展同步、核心決策與負責人跟進清單，杜絕會後失焦。',
      en: 'Capture weekly highlights, blockers, decisions, and owner-assigned next actions.',
      ja: '進捗共有・決定事項・担当者別アクションアイテムを簡潔に記録。',
      ko: '주간 진행 현황, 의사결정 및 담당자별 후속 과제를 깔끔하게 정리합니다.',
    },
    tags: ['meeting', 'weekly', 'notes'],
    defaultFilename: '{{title}}-{{date}}.md',
    previewMarkdown: {
      'zh-Hans': '# {{title}} ({{date}})\n\n- **所属空间**：{{space}}\n- **记录人**：{{author}}\n\n## 本周关键进展\n- \n\n## 关键决策\n1. \n\n## 待办行动项 (Action Items)\n- [ ] @负责人 — 任务内容（截止：）',
      'zh-Hant': '# {{title}} ({{date}})\n\n- **所屬空間**：{{space}}\n- **記錄人**：{{author}}\n\n## 本週關鍵進展\n- \n\n## 關鍵決策\n1. \n\n## 待辦行動項\n- [ ] @負責人 — 任務內容（截止：）',
      en: '# {{title}} ({{date}})\n\n- **Space**: {{space}}\n- **Facilitator**: {{author}}\n\n## Highlights\n- \n\n## Decisions Made\n1. \n\n## Action Items\n- [ ] @Owner — Next step (Due: )',
      ja: '# {{title}} ({{date}})\n\n- **スペース**：{{space}}\n- **記録者**：{{author}}\n\n## 今週のハイライト\n- \n\n## 決定事項\n1. \n\n## アクションアイテム\n- [ ] @担当 — タスク内容（期限：）',
      ko: '# {{title}} ({{date}})\n\n- **스페이스**: {{space}}\n- **작성자**: {{author}}\n\n## 금주 주요 성과\n- \n\n## 의사결정\n1. \n\n## 액션 아이템\n- [ ] @담당자 — 실행 항목 (기한: )',
    },
    buildContent: (vars, lang) =>
      interpolateTemplateVars(pickLocalized(STARTER_TEMPLATES[1]!.previewMarkdown, lang), vars),
  },
  {
    id: 'starter-doc-adr',
    suite: 'doc',
    category: {
      'zh-Hans': '工程架构',
      'zh-Hant': '工程架構',
      en: 'Engineering',
      ja: 'エンジニアリング',
      ko: '엔지니어링',
    },
    name: {
      'zh-Hans': '架构决策记录 (ADR)',
      'zh-Hant': '架構決策記錄 (ADR)',
      en: 'Architecture Decision Record (ADR)',
      ja: 'アーキテクチャ決定記録 (ADR)',
      ko: '아키텍처 의사결정 기록 (ADR)',
    },
    description: {
      'zh-Hans': '规范记录技术背景、备选方案权衡、最终决策及长期后果。',
      'zh-Hant': '規範記錄技術背景、備選方案權衡、最終決策及長期後果。',
      en: 'Document technical context, considered options, decision rationale, and consequences.',
      ja: '技術的背景・選択肢の比較・採用理由・影響範囲を構造化して記録。',
      ko: '기술 배경, 대안 비교, 최종 결정 근거 및 장기적 영향을 문서화합니다.',
    },
    tags: ['adr', 'architecture', 'engineering'],
    defaultFilename: 'ADR-{{date}}-{{title}}.md',
    previewMarkdown: {
      'zh-Hans': '# ADR: {{title}}\n\n- **状态**：Proposed\n- **日期**：{{date}}\n- **作者**：{{author}}\n- **空间**：{{space}}\n\n## 背景与约束\n\n## 备选方案对比\n| 方案 | 优势 | 权衡与成本 |\n|---|---|---|\n| 方案 A | | |\n| 方案 B | | |\n\n## 决策结论\n\n## 影响与回滚策略',
      'zh-Hant': '# ADR: {{title}}\n\n- **狀態**：Proposed\n- **日期**：{{date}}\n- **作者**：{{author}}\n- **空間**：{{space}}\n\n## 背景與約束\n\n## 備選方案對比\n\n## 決策結論\n\n## 影響與回滾策略',
      en: '# ADR: {{title}}\n\n- **Status**: Proposed\n- **Date**: {{date}}\n- **Author**: {{author}}\n- **Space**: {{space}}\n\n## Context & Drivers\n\n## Considered Options\n| Option | Pros | Trade-offs |\n|---|---|---|\n| Option A | | |\n| Option B | | |\n\n## Decision Outcome\n\n## Consequences & Rollback',
      ja: '# ADR: {{title}}\n\n- **ステータス**：Proposed\n- **日付**：{{date}}\n- **作成者**：{{author}}\n\n## コンテキスト\n\n## 検討した選択肢\n\n## 決定事項\n\n## 影響とロールバック方針',
      ko: '# ADR: {{title}}\n\n- **상태**: Proposed\n- **날짜**: {{date}}\n- **작성자**: {{author}}\n\n## 맥락 및 제약\n\n## 대안 비교\n\n## 최종 결정\n\n## 영향 및 롤백 전략',
    },
    buildContent: (vars, lang) =>
      interpolateTemplateVars(pickLocalized(STARTER_TEMPLATES[2]!.previewMarkdown, lang), vars),
  },

  // =========================================================================
  // 4-6: STANDALONE FORMS (.kform)
  // =========================================================================
  {
    id: 'starter-form-nps',
    suite: 'form',
    category: {
      'zh-Hans': '客户调研',
      'zh-Hant': '客戶調研',
      en: 'Customer Research',
      ja: '顧客調査',
      ko: '고객 조사',
    },
    name: {
      'zh-Hans': '客户满意度 & NPS 问卷',
      'zh-Hant': '客戶滿意度 & NPS 問卷',
      en: 'Customer Satisfaction & NPS Survey',
      ja: '顧客満足度 & NPS アンケート',
      ko: '고객 만족도 & NPS 설문',
    },
    description: {
      'zh-Hans': '内置 0–10 NPS 推荐度、多维矩阵评分与条件跳转跟进逻辑。',
      'zh-Hant': '內建 0–10 NPS 推薦度、多維矩陣評分與條件跳轉跟進邏輯。',
      en: 'Includes 0–10 NPS scale, matrix rating, and conditional follow-up logic for detractors.',
      ja: '0–10 NPS スケール・マトリックス評価・低評価時の条件分岐フォロー質問付き。',
      ko: '0–10 NPS 척도, 매트릭스 평가 및 조건부 후속 질문 로직이 포함되어 있습니다.',
    },
    tags: ['nps', 'csat', 'survey'],
    defaultFilename: '{{title}}.kform',
    previewMarkdown: {
      'zh-Hans': '包含 4 道题目 + 1 条条件逻辑：\n1. NPS 推荐度 (0–10, 必填)\n2. 产品维度评分矩阵 (1–5)\n3. 重点改进建议（NPS ≤ 6 自动展开）\n4. 联系邮箱（支持 ?prefill_email 预填）',
      'zh-Hant': '包含 4 道題目 + 1 條條件邏輯：\n1. NPS 推薦度 (0–10, 必填)\n2. 產品維度評分矩陣 (1–5)\n3. 重點改進建議（NPS ≤ 6 自動展開）',
      en: '4 questions + 1 conditional rule:\n1. NPS Scale (0–10, Required)\n2. Product Matrix Scale (1–5)\n3. Detractor follow-up (shown when NPS < 7)\n4. Contact Email (?prefill_email)',
      ja: '質問 4 件 + 条件分岐 1 件：\n1. NPS 推奨度 (0–10・必須)\n2. 製品評価マトリックス (1–5)\n3. 改善要望（NPS < 7 で表示）',
      ko: '질문 4개 + 조건부 로직 1개:\n1. NPS 추천 지수 (0–10, 필수)\n2. 제품 만족도 매트릭스 (1–5)\n3. 개선 의견 (NPS < 7 시 표시)',
    },
    buildContent: (vars) => JSON.stringify({ version: 1, title: vars.title }, null, 2),
    buildFormDef: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      const qNps = makeId('q')
      const qMatrix = makeId('q')
      const qFollowup = makeId('q')
      const qEmail = makeId('q')
      return {
        title: vars.title,
        mode: 'survey',
        headerConfig: {
          coverSource: 'gradient',
          coverValue: COVER_GRADIENT_PRESETS[0]!.gradient,
          accentHex: COVER_GRADIENT_PRESETS[0]!.accent,
          intro: isZh
            ? `感谢使用 ${vars.space}，您的反馈将直接指导下一阶段产品迭代。`
            : `Thank you for using ${vars.space}. Your honest feedback shapes our roadmap.`,
        },
        pages: [{ pageId: 'page_1', title: isZh ? '满意度调研' : 'Satisfaction Survey', orderIndex: 0 }],
        questions: [
          {
            questionId: qNps,
            pageId: 'page_1',
            orderIndex: 0,
            type: 'nps',
            title: isZh ? '您有多大可能向同事或同行推荐本产品？' : 'How likely are you to recommend us to a colleague?',
            required: true,
            validation: { minValue: 0, maxValue: 10 },
          },
          {
            questionId: qMatrix,
            pageId: 'page_1',
            orderIndex: 1,
            type: 'matrix_scale',
            title: isZh ? '请为以下体验维度打分 (1-5)' : 'Rate your experience across key areas (1-5)',
            required: true,
            options: buildMatrixOptions(
              isZh ? ['响应速度', '交互易用性', '检索准确度'] : ['Performance', 'Ease of Use', 'Search Accuracy'],
              ['1', '2', '3', '4', '5'],
            ),
          },
          {
            questionId: qFollowup,
            pageId: 'page_1',
            orderIndex: 2,
            type: 'long_text',
            title: isZh ? '很抱歉未能达到预期，最需要优先改进的地方是？' : 'What friction held your score back the most?',
            required: false,
          },
          {
            questionId: qEmail,
            pageId: 'page_1',
            orderIndex: 3,
            type: 'email',
            title: isZh ? '如需回访，请留下您的工作邮箱' : 'Work email (optional for follow-up)',
            required: false,
            defaultPrefillKey: 'email',
          },
        ],
        logicRules: [
          {
            ruleId: makeId('rule'),
            matchMode: 'all',
            conditions: [{ questionId: qNps, operator: 'lt', value: 7 }],
            actions: [{ type: 'show_question', targetId: qFollowup }],
          },
        ],
      }
    },
  },
  {
    id: 'starter-form-bug-intake',
    suite: 'form',
    category: {
      'zh-Hans': '研发工单',
      'zh-Hant': '研發工單',
      en: 'Intake',
      ja: '受付・チケット',
      ko: '이슈 접수',
    },
    name: {
      'zh-Hans': '研发缺陷 / IT 工单提报单',
      'zh-Hant': '研發缺陷 / IT 工單提報單',
      en: 'Bug & IT Support Intake Form',
      ja: '不具合・IT サポート受付フォーム',
      ko: '버그 및 IT 지원 접수 폼',
    },
    description: {
      'zh-Hans': '含级联模块分类、严重级别、复现步骤与附件上传的标准化收集单。',
      'zh-Hant': '含級聯模組分類、嚴重級別、重現步驟與附件上傳的標準化收集單。',
      en: 'Structured intake with severity selector, cascading module picker, and log attachments.',
      ja: '重要度・階層モジュール選択・再現手順・ログ添付を備えた受付フォーム。',
      ko: '심각도 선택, 계층형 모듈 선택, 재현 절차 및 파일 첨부를 포함한 접수 양식.',
    },
    tags: ['intake', 'bug', 'it'],
    defaultFilename: '{{title}}.kform',
    previewMarkdown: {
      'zh-Hans': '包含 5 道字段：\n1. 问题标题（必填）\n2. 严重级别（P0–P3）\n3. 所属端 / 模块级联选择\n4. 复现步骤详述\n5. 截图 / 日志附件上传',
      'zh-Hant': '包含 5 道欄位：\n1. 問題標題（必填）\n2. 嚴重級別（P0–P3）\n3. 所屬端 / 模組級聯選擇\n4. 重現步驟詳述',
      en: '5 structured intake fields:\n1. Issue Summary (Required)\n2. Severity (P0–P3)\n3. Surface / Module Cascade\n4. Reproduction Steps\n5. Screenshots & Logs',
      ja: '5 項目：\n1. 件名（必須）\n2. 重要度（P0–P3）\n3. 対象モジュール階層選択\n4. 再現手順\n5. ファイル添付',
      ko: '5개 필드:\n1. 이슈 요약 (필수)\n2. 심각도 (P0–P3)\n3. 모듈 계층 선택\n4. 재현 절차\n5. 스크린샷/로그 첨부',
    },
    buildContent: (vars) => JSON.stringify({ version: 1, title: vars.title }, null, 2),
    buildFormDef: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return {
        title: vars.title,
        mode: 'intake',
        headerConfig: {
          coverSource: 'gradient',
          coverValue: COVER_GRADIENT_PRESETS[1]!.gradient,
          accentHex: COVER_GRADIENT_PRESETS[1]!.accent,
          intro: isZh
            ? '请尽可能完整填写复现路径并附带日志截图，值班工程师将尽快响应。'
            : 'Provide clear reproduction steps and logs so our triage team can resolve fast.',
        },
        pages: [{ pageId: 'page_1', title: isZh ? '工单提报' : 'Ticket Details', orderIndex: 0 }],
        questions: [
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 0,
            type: 'short_text',
            title: isZh ? '问题简述' : 'Issue Summary',
            required: true,
            defaultPrefillKey: 'summary',
          },
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 1,
            type: 'single_choice',
            title: isZh ? '影响与严重级别' : 'Severity Level',
            required: true,
            options: [
              { optionId: makeId('opt'), label: 'P0 - Service Outage' },
              { optionId: makeId('opt'), label: 'P1 - Core Flow Blocked' },
              { optionId: makeId('opt'), label: 'P2 - Partial Degradation' },
              { optionId: makeId('opt'), label: 'P3 - Cosmetic / Minor' },
            ],
          },
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 2,
            type: 'cascade',
            title: isZh ? '所属系统 / 模块' : 'System / Module',
            required: true,
            options: [
              { optionId: makeId('cas'), label: 'Web / Cloud Docs' },
              { optionId: makeId('cas'), label: 'Web / Bitable & Forms' },
              { optionId: makeId('cas'), label: 'Desktop / Windows Sync' },
              { optionId: makeId('cas'), label: 'Backend / Auth & Storage' },
            ],
          },
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 3,
            type: 'long_text',
            title: isZh ? '复现步骤与预期结果' : 'Steps to Reproduce & Expected Result',
            required: true,
          },
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 4,
            type: 'attachment',
            title: isZh ? '截图或诊断日志' : 'Screenshots or Diagnostic Logs',
            required: false,
            validation: { maxFilesCount: 5, maxFileBytes: 20 * 1024 * 1024 },
          },
        ],
        logicRules: [],
      }
    },
  },
  {
    id: 'starter-form-event-rsvp',
    suite: 'form',
    category: {
      'zh-Hans': '活动组织',
      'zh-Hant': '活動組織',
      en: 'Events',
      ja: 'イベント',
      ko: '행사 관리',
    },
    name: {
      'zh-Hans': '活动报名与电子签名回执',
      'zh-Hant': '活動報名與電子簽名回執',
      en: 'Event Registration & RSVP',
      ja: 'イベント参加登録 & 署名フォーム',
      ko: '행사 참가 신청 및 서명 확인',
    },
    description: {
      'zh-Hans': '两页向导式报名表，涵盖联系方式、参会方式、餐饮偏好与手写确认签名。',
      'zh-Hant': '兩頁精靈式報名表，涵蓋聯絡方式、參會方式、餐飲偏好與手寫確認簽名。',
      en: 'Two-page registration wizard covering attendance mode, dietary needs, and signature.',
      ja: '2ページ構成のイベント参加登録フォーム（参加形式・食事希望・署名欄付き）。',
      ko: '2페이지 마법사 형식의 참가 신청서(참석 방식, 식단 선호, 전자 서명 포함).',
    },
    tags: ['event', 'rsvp', 'registration'],
    defaultFilename: '{{title}}.kform',
    previewMarkdown: {
      'zh-Hans': '两页结构：\n- 第 1 页：基本信息（姓名、邮箱、部门）\n- 第 2 页：参会方式、预计抵达时间与手写签名确认',
      'zh-Hant': '兩頁結構：\n- 第 1 頁：基本資訊（姓名、郵箱、部門）\n- 第 2 頁：參會方式、預計抵達時間與手寫簽名確認',
      en: 'Two-page flow:\n- Page 1: Attendee info (Name, Email, Team)\n- Page 2: Attendance mode, arrival time & signature confirmation',
      ja: '2ページ構成：\n- 1ページ目：基本情報\n- 2ページ目：参加形式・到着予定・手書き署名',
      ko: '2페이지 구성:\n- 1페이지: 기본 정보\n- 2페이지: 참석 방식, 도착 시간 및 전자 서명',
    },
    buildContent: (vars) => JSON.stringify({ version: 1, title: vars.title }, null, 2),
    buildFormDef: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return {
        title: vars.title,
        mode: 'intake',
        headerConfig: {
          coverSource: 'gradient',
          coverValue: COVER_GRADIENT_PRESETS[2]!.gradient,
          accentHex: COVER_GRADIENT_PRESETS[2]!.accent,
          intro: isZh
            ? `欢迎报名参加 ${vars.title}，请填妥信息以便我们为您预留席位。`
            : `Register for ${vars.title}. Complete both steps to reserve your seat.`,
        },
        pages: [
          { pageId: 'page_1', title: isZh ? '参会人信息' : 'Attendee Info', orderIndex: 0 },
          { pageId: 'page_2', title: isZh ? '行程与确认' : 'Logistics & Sign-off', orderIndex: 1 },
        ],
        questions: [
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 0,
            type: 'short_text',
            title: isZh ? '姓名' : 'Full Name',
            required: true,
            defaultPrefillKey: 'name',
          },
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 1,
            type: 'email',
            title: isZh ? '邮箱' : 'Email Address',
            required: true,
            defaultPrefillKey: 'email',
          },
          {
            questionId: makeId('q'),
            pageId: 'page_1',
            orderIndex: 2,
            type: 'person_dept',
            title: isZh ? '所属团队 / 部门' : 'Team / Department',
            required: false,
            options: [
              { optionId: makeId('opt'), label: isZh ? '产品部' : 'Product' },
              { optionId: makeId('opt'), label: isZh ? '研发部' : 'Engineering' },
              { optionId: makeId('opt'), label: isZh ? '市场部' : 'Marketing' },
            ],
          },
          {
            questionId: makeId('q'),
            pageId: 'page_2',
            orderIndex: 3,
            type: 'single_choice',
            title: isZh ? '参会方式' : 'Attendance Mode',
            required: true,
            options: [
              { optionId: makeId('opt'), label: isZh ? '现场参会' : 'In-person' },
              { optionId: makeId('opt'), label: isZh ? '线上直播' : 'Online Stream' },
            ],
          },
          {
            questionId: makeId('q'),
            pageId: 'page_2',
            orderIndex: 4,
            type: 'datetime',
            title: isZh ? '预计抵达时间' : 'Expected Arrival Time',
            required: false,
          },
          {
            questionId: makeId('q'),
            pageId: 'page_2',
            orderIndex: 5,
            type: 'signature',
            title: isZh ? '参会确认签名' : 'Confirmation Signature',
            required: true,
          },
        ],
        logicRules: [],
      }
    },
  },

  // =========================================================================
  // 7-9: BITABLE (.kbase)
  // =========================================================================
  {
    id: 'starter-bitable-roadmap',
    suite: 'bitable',
    category: {
      'zh-Hans': '项目管理',
      'zh-Hant': '專案管理',
      en: 'Project Ops',
      ja: 'プロジェクト管理',
      ko: '프로젝트 관리',
    },
    name: {
      'zh-Hans': '产品路线图与迭代追踪',
      'zh-Hant': '產品路線圖與迭代追蹤',
      en: 'Product Roadmap & Sprint Tracker',
      ja: '製品ロードマップ & スプリント管理',
      ko: '제품 로드맵 및 스프린트 트래커',
    },
    description: {
      'zh-Hans': '含优先级、状态、目标日期、进度条与示例数据的即用多维表格。',
      'zh-Hant': '含優先級、狀態、目標日期、進度條與範例資料的即用多維表格。',
      en: 'Ready-to-use base with status, priority, target date, progress, and sample initiatives.',
      ja: 'ステータス・優先度・期限・進捗率・サンプルレコード付きの多維テーブル。',
      ko: '상태, 우선순위, 목표일, 진행률 및 샘플 데이터가 사전 구성된 다차원 표.',
    },
    tags: ['roadmap', 'sprint', 'kanban'],
    defaultFilename: '{{title}}.kbase',
    previewMarkdown: {
      'zh-Hans': '数据表字段：\n- 需求名称 (文本)\n- 状态 (规划中 / 开发中 / 已上线)\n- 优先级 (P0 / P1 / P2)\n- 目标日期 (日期)\n- 完成进度 (0–100)',
      'zh-Hant': '資料表欄位：\n- 需求名稱 (文字)\n- 狀態 (規劃中 / 開發中 / 已上線)\n- 優先級 (P0 / P1 / P2)\n- 目標日期 (日期)',
      en: 'Fields provisioned:\n- Initiative (Text)\n- Status (Planned / In Progress / Shipped)\n- Priority (P0 / P1 / P2)\n- Target Date (Date)\n- Progress (%)',
      ja: 'フィールド構成：\n- 施策名 (テキスト)\n- ステータス\n- 優先度\n- 目標日\n- 進捗率',
      ko: '필드 구성:\n- 과제명 (텍스트)\n- 상태\n- 우선순위\n- 목표일\n- 진행률',
    },
    buildContent: (vars) => JSON.stringify({ version: 1, name: vars.title, tables: [] }, null, 2),
    buildBitableSeed: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return {
        tableName: vars.title || (isZh ? '产品路线图' : 'Product Roadmap'),
        description: isZh ? `${vars.space} 季度路线图` : `Quarterly roadmap for ${vars.space}`,
        fields: [
          {
            name: isZh ? '状态' : 'Status',
            type: 'single_select',
            config: {
              options: isZh ? ['规划中', '研发中', '测试验收', '已发布'] : ['Planned', 'In Progress', 'QA', 'Shipped'],
            },
          },
          {
            name: isZh ? '优先级' : 'Priority',
            type: 'single_select',
            config: { options: ['P0', 'P1', 'P2'] },
          },
          { name: isZh ? '目标发布日' : 'Target Date', type: 'date' },
          { name: isZh ? '完成度' : 'Progress', type: 'progress' },
        ],
        sampleRows: [
          {
            __primary: isZh ? '统一协作工作台 v2' : 'Unified Workspace v2',
            [isZh ? '状态' : 'Status']: isZh ? '研发中' : 'In Progress',
            [isZh ? '优先级' : 'Priority']: 'P0',
            [isZh ? '目标发布日' : 'Target Date']: vars.date,
            [isZh ? '完成度' : 'Progress']: 65,
          },
          {
            __primary: isZh ? '移动端离线缓存同步' : 'Mobile Offline Sync',
            [isZh ? '状态' : 'Status']: isZh ? '规划中' : 'Planned',
            [isZh ? '优先级' : 'Priority']: 'P1',
            [isZh ? '目标发布日' : 'Target Date']: vars.date,
            [isZh ? '完成度' : 'Progress']: 20,
          },
        ],
      }
    },
  },
  {
    id: 'starter-bitable-crm',
    suite: 'bitable',
    category: {
      'zh-Hans': '销售客户',
      'zh-Hant': '銷售客戶',
      en: 'Sales CRM',
      ja: '営業 CRM',
      ko: '영업 CRM',
    },
    name: {
      'zh-Hans': 'CRM 商机与客户漏斗',
      'zh-Hant': 'CRM 商機與客戶漏斗',
      en: 'CRM Sales Pipeline',
      ja: 'CRM 商談パイプライン',
      ko: 'CRM 영업 파이프라인',
    },
    description: {
      'zh-Hans': '跟踪线索阶段、预计合同额、联系人邮箱与下次跟进日期。',
      'zh-Hant': '追蹤線索階段、預計合約額、聯絡人郵箱與下次跟進日期。',
      en: 'Track deal stage, expected ARR, contact email, and next follow-up date.',
      ja: '商談フェーズ・見込み金額・連絡先メール・次回フォロー日を一元管理。',
      ko: '거래 단계, 예상 금액, 담당자 이메일 및 다음 팔로업 일정을 관리합니다.',
    },
    tags: ['crm', 'sales', 'deals'],
    defaultFilename: '{{title}}.kbase',
    previewMarkdown: {
      'zh-Hans': '数据表字段：\n- 客户 / 商机名称\n- 阶段 (初步接触 / 方案演示 / 商务谈判 / 赢单)\n- 预计金额\n- 联系人邮箱\n- 下次跟进日期',
      'zh-Hant': '資料表欄位：\n- 客戶 / 商機名稱\n- 階段\n- 預計金額\n- 聯絡人郵箱',
      en: 'Fields provisioned:\n- Account / Deal\n- Stage (Lead / Demo / Proposal / Won)\n- Deal Value\n- Contact Email\n- Next Follow-up',
      ja: 'フィールド構成：\n- 顧客名\n- ステージ\n- 予想金額\n- メール\n- 次回フォロー日',
      ko: '필드 구성:\n- 고객/거래명\n- 단계\n- 예상 금액\n- 이메일\n- 다음 팔로업',
    },
    buildContent: (vars) => JSON.stringify({ version: 1, name: vars.title, tables: [] }, null, 2),
    buildBitableSeed: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return {
        tableName: vars.title || (isZh ? '商机漏斗' : 'Sales Pipeline'),
        description: isZh ? '客户跟进与合同预测' : 'Active deals & forecast',
        fields: [
          {
            name: isZh ? '商机阶段' : 'Stage',
            type: 'single_select',
            config: {
              options: isZh ? ['线索初筛', '方案演示', '商务报价', '已签约'] : ['Lead', 'Demo', 'Proposal', 'Closed Won'],
            },
          },
          { name: isZh ? '预计金额' : 'Deal Value', type: 'number' },
          { name: isZh ? '联系邮箱' : 'Contact Email', type: 'email' },
          { name: isZh ? '下次跟进' : 'Next Follow-up', type: 'date' },
        ],
        sampleRows: [
          {
            __primary: 'Acme Cloud Corp',
            [isZh ? '商机阶段' : 'Stage']: isZh ? '方案演示' : 'Demo',
            [isZh ? '预计金额' : 'Deal Value']: 48000,
            [isZh ? '联系邮箱' : 'Contact Email']: 'ops@acme.example',
            [isZh ? '下次跟进' : 'Next Follow-up']: vars.date,
          },
        ],
      }
    },
  },
  {
    id: 'starter-bitable-bugs',
    suite: 'bitable',
    category: {
      'zh-Hans': '质量保障',
      'zh-Hant': '品質保障',
      en: 'QA & Triage',
      ja: '品質保証',
      ko: '품질 관리',
    },
    name: {
      'zh-Hans': '缺陷分级与版本修复追踪表',
      'zh-Hant': '缺陷分級與版本修復追蹤表',
      en: 'Bug Triage & Release Matrix',
      ja: '不具合トリアージ管理表',
      ko: '버그 트리아지 및 릴리스 매트릭스',
    },
    description: {
      'zh-Hans': '结构化跟踪缺陷严重度、复现环境、状态流转与验证复核。',
      'zh-Hant': '結構化追蹤缺陷嚴重度、重現環境、狀態流轉與驗證複核。',
      en: 'Track severity, environment, fix status, and QA verification sign-off.',
      ja: '重大度・再現環境・修正ステータス・QA 確認フラグを一覧管理。',
      ko: '심각도, 환경, 수정 상태 및 QA 검증 여부를 체계적으로 추적합니다.',
    },
    tags: ['qa', 'bugs', 'release'],
    defaultFilename: '{{title}}.kbase',
    previewMarkdown: {
      'zh-Hans': '数据表字段：\n- 缺陷标题\n- 严重度 (P0 / P1 / P2 / P3)\n- 状态 (待确认 / 修复中 / 已验证)\n- QA 复核通过 (复选框)',
      'zh-Hant': '資料表欄位：\n- 缺陷標題\n- 嚴重度\n- 狀態\n- QA 複核通過',
      en: 'Fields provisioned:\n- Bug Title\n- Severity (P0–P3)\n- Status (Open / Fixing / Verified)\n- QA Verified (Checkbox)',
      ja: 'フィールド構成：\n- 不具合件名\n- 重大度\n- ステータス\n- QA 確認済み',
      ko: '필드 구성:\n- 버그 제목\n- 심각도\n- 상태\n- QA 검증 완료',
    },
    buildContent: (vars) => JSON.stringify({ version: 1, name: vars.title, tables: [] }, null, 2),
    buildBitableSeed: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return {
        tableName: vars.title || (isZh ? '缺陷追踪表' : 'Bug Triage'),
        description: isZh ? '版本质量追踪' : 'Release defect tracking',
        fields: [
          {
            name: isZh ? '严重级别' : 'Severity',
            type: 'single_select',
            config: { options: ['P0', 'P1', 'P2', 'P3'] },
          },
          {
            name: isZh ? '处理状态' : 'Status',
            type: 'single_select',
            config: {
              options: isZh ? ['待分派', '修复中', '待回归', '已关闭'] : ['Open', 'In Progress', 'Ready for QA', 'Closed'],
            },
          },
          { name: isZh ? 'QA 已验证' : 'QA Verified', type: 'checkbox' },
        ],
        sampleRows: [
          {
            __primary: isZh ? '长文档导出 PDF 页眉错位' : 'PDF export header alignment on long docs',
            [isZh ? '严重级别' : 'Severity']: 'P2',
            [isZh ? '处理状态' : 'Status']: isZh ? '修复中' : 'In Progress',
            [isZh ? 'QA 已验证' : 'QA Verified']: false,
          },
        ],
      }
    },
  },

  // =========================================================================
  // 10-12: SPREADSHEET (.ksheet)
  // =========================================================================
  {
    id: 'starter-sheet-budget',
    suite: 'sheet',
    category: {
      'zh-Hans': '财务预算',
      'zh-Hant': '財務預算',
      en: 'Finance',
      ja: '財務・予算',
      ko: '재무 예산',
    },
    name: {
      'zh-Hans': '季度部门预算与支出核算表',
      'zh-Hant': '季度部門預算與支出核算表',
      en: 'Quarterly Budget & Expense Tracker',
      ja: '四半期予算・支出管理シート',
      ko: '분기별 예산 및 지출 추적표',
    },
    description: {
      'zh-Hans': '预置预算额度、实际支出、差异计算公式与汇总行的电子表格。',
      'zh-Hant': '預置預算額度、實際支出、差異計算公式與彙總列的試算表。',
      en: 'Pre-built budget workbook with planned, actual, variance formulas, and totals.',
      ja: '予算・実績・差異の数式と合計行を備えたスプレッドシート。',
      ko: '계획 예산, 실제 지출, 차이 수식 및 합계 행이 미리 구성된 시트입니다.',
    },
    tags: ['budget', 'finance', 'sheet'],
    defaultFilename: '{{title}}.ksheet',
    previewMarkdown: {
      'zh-Hans': '电子表格列结构：\n| 费用科目 | 预算 (¥) | 实际支出 (¥) | 结余 (=B-C) |\n| 云基础设施 | 25000 | 21400 | 3600 |\n| 研发软件订阅 | 12000 | 11200 | 800 |',
      'zh-Hant': '試算表欄結構：\n| 費用科目 | 預算 | 實際支出 | 結餘 (=B-C) |',
      en: 'Sheet columns:\n| Category | Budget | Actual | Variance (=B-C) |\n| Cloud Infra | 25000 | 21400 | 3600 |\n| SaaS Licenses | 12000 | 11200 | 800 |',
      ja: 'シート構成：\n| 費目 | 予算 | 実績 | 差異 (=B-C) |',
      ko: '시트 열 구성:\n| 항목 | 예산 | 실제 지출 | 잔액 (=B-C) |',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return JSON.stringify(
        {
          version: 1,
          id: makeId('wb'),
          name: vars.title,
          sheets: [
            {
              id: 'sheet-budget',
              name: isZh ? '季度预算' : 'Quarterly Budget',
              cellData: {
                0: {
                  0: { v: isZh ? '费用科目' : 'Category' },
                  1: { v: isZh ? '季度预算' : 'Budget' },
                  2: { v: isZh ? '实际支出' : 'Actual' },
                  3: { v: isZh ? '剩余结余' : 'Variance' },
                },
                1: {
                  0: { v: isZh ? '云主机与对象存储' : 'Cloud Infrastructure' },
                  1: { v: 25000 },
                  2: { v: 21400 },
                  3: { f: '=B2-C2', v: 3600 },
                },
                2: {
                  0: { v: isZh ? '协作与开发工具订阅' : 'SaaS & Dev Tools' },
                  1: { v: 12000 },
                  2: { v: 11200 },
                  3: { f: '=B3-C3', v: 800 },
                },
                3: {
                  0: { v: isZh ? '市场与活动预算' : 'Marketing & Events' },
                  1: { v: 18000 },
                  2: { v: 14500 },
                  3: { f: '=B4-C4', v: 3500 },
                },
                4: {
                  0: { v: isZh ? '合计' : 'Total' },
                  1: { f: '=SUM(B2:B4)', v: 55000 },
                  2: { f: '=SUM(C2:C4)', v: 47100 },
                  3: { f: '=SUM(D2:D4)', v: 7900 },
                },
              },
            },
          ],
        },
        null,
        2,
      )
    },
  },
  {
    id: 'starter-sheet-okr',
    suite: 'sheet',
    category: {
      'zh-Hans': '目标管理',
      'zh-Hant': '目標管理',
      en: 'OKR & KPI',
      ja: 'OKR・KPI',
      ko: 'OKR 및 KPI',
    },
    name: {
      'zh-Hans': '团队 OKR 与关键指标记分卡',
      'zh-Hant': '團隊 OKR 與關鍵指標記分卡',
      en: 'Team OKR & KPI Scorecard',
      ja: 'チーム OKR & KPI スコアカード',
      ko: '팀 OKR 및 KPI 스코어카드',
    },
    description: {
      'zh-Hans': '自动汇总目标达成率与权重得分，适合月度复盘与季度考评。',
      'zh-Hant': '自動彙總目標達成率與權重得分，適合月度覆盤與季度考評。',
      en: 'Calculate weighted OKR attainment automatically for monthly & quarterly reviews.',
      ja: '目標達成率と重み付けスコアを自動集計するレビュー用シート。',
      ko: '목표 달성률과 가중 점수를 자동 집계하는 월간·분기 리뷰 시트.',
    },
    tags: ['okr', 'kpi', 'scorecard'],
    defaultFilename: '{{title}}.ksheet',
    previewMarkdown: {
      'zh-Hans': '电子表格列结构：\n| 目标 / KR | 负责人 | 目标值 | 当前值 | 达成率 |',
      'zh-Hant': '試算表欄結構：\n| 目標 / KR | 負責人 | 目標值 | 當前值 | 達成率 |',
      en: 'Sheet columns:\n| Objective / KR | Owner | Target | Current | Attainment |',
      ja: 'シート構成：\n| Objective / KR | 担当 | 目標 | 実績 | 達成率 |',
      ko: '시트 열 구성:\n| 목표 / KR | 담당자 | 목표치 | 현재치 | 달성률 |',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return JSON.stringify(
        {
          version: 1,
          id: makeId('wb'),
          name: vars.title,
          sheets: [
            {
              id: 'sheet-okr',
              name: 'OKR Scorecard',
              cellData: {
                0: {
                  0: { v: isZh ? '关键结果 (KR)' : 'Key Result' },
                  1: { v: isZh ? '负责人' : 'Owner' },
                  2: { v: isZh ? '目标值' : 'Target' },
                  3: { v: isZh ? '当前值' : 'Current' },
                  4: { v: isZh ? '达成率' : 'Attainment' },
                },
                1: {
                  0: { v: isZh ? '核心接口 P95 延迟低于 120ms' : 'API P95 Latency < 120ms' },
                  1: { v: vars.author },
                  2: { v: 100 },
                  3: { v: 88 },
                  4: { f: '=D2/C2', v: 0.88 },
                },
                2: {
                  0: { v: isZh ? '团队周活跃协作率达到 85%' : 'Weekly Active Collaboration 85%' },
                  1: { v: vars.author },
                  2: { v: 85 },
                  3: { v: 74 },
                  4: { f: '=D3/C3', v: 0.87 },
                },
              },
            },
          ],
        },
        null,
        2,
      )
    },
  },
  {
    id: 'starter-sheet-capacity',
    suite: 'sheet',
    category: {
      'zh-Hans': '资源排期',
      'zh-Hant': '資源排期',
      en: 'Resource Plan',
      ja: 'リソース計画',
      ko: '리소스 계획',
    },
    name: {
      'zh-Hans': '项目人力排期与工时负荷表',
      'zh-Hant': '專案人力排期與工時負荷表',
      en: 'Sprint Capacity & Allocation Plan',
      ja: 'スプリント工数・キャパシティ表',
      ko: '스프린트 인력 배치 및 공수 계획표',
    },
    description: {
      'zh-Hans': '按成员规划双周迭代可用人日与分配负载，提前预警超负荷风险。',
      'zh-Hant': '按成員規劃雙週迭代可用人日與分配負載，提前預警超負荷風險。',
      en: 'Plan bi-weekly sprint days per engineer and spot overload risks early.',
      ja: 'メンバーごとの稼働人日と割当工数を可視化し、過負荷を事前検知。',
      ko: '구성원별 가용 인일과 할당량을 계산해 과부하를 사전에 파악합니다.',
    },
    tags: ['capacity', 'sprint', 'resource'],
    defaultFilename: '{{title}}.ksheet',
    previewMarkdown: {
      'zh-Hans': '电子表格列结构：\n| 成员 | 角色 | 可用人日 | 已分配人日 | 剩余缓冲 |',
      'zh-Hant': '試算表欄結構：\n| 成員 | 角色 | 可用人日 | 已分配人日 | 剩餘緩衝 |',
      en: 'Sheet columns:\n| Member | Role | Available Days | Allocated | Buffer |',
      ja: 'シート構成：\n| メンバー | 役割 | 稼働可能日 | 割当日 | 余裕 |',
      ko: '시트 열 구성:\n| 구성원 | 역할 | 가용 일수 | 할당 일수 | 여유 |',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      return JSON.stringify(
        {
          version: 1,
          id: makeId('wb'),
          name: vars.title,
          sheets: [
            {
              id: 'sheet-capacity',
              name: isZh ? '人力负荷' : 'Capacity',
              cellData: {
                0: {
                  0: { v: isZh ? '成员' : 'Member' },
                  1: { v: isZh ? '角色' : 'Role' },
                  2: { v: isZh ? '可用人日' : 'Available Days' },
                  3: { v: isZh ? '已分配' : 'Allocated' },
                  4: { v: isZh ? '剩余缓冲' : 'Buffer' },
                },
                1: {
                  0: { v: vars.author },
                  1: { v: isZh ? '核心研发' : 'Core Engineer' },
                  2: { v: 10 },
                  3: { v: 8 },
                  4: { f: '=C2-D2', v: 2 },
                },
              },
            },
          ],
        },
        null,
        2,
      )
    },
  },

  // =========================================================================
  // 13-15: EXCALIDRAW WHITEBOARD (.kboard)
  // =========================================================================
  {
    id: 'starter-board-arch',
    suite: 'whiteboard',
    category: {
      'zh-Hans': '系统架构',
      'zh-Hant': '系統架構',
      en: 'Architecture',
      ja: 'システム構成',
      ko: '시스템 아키텍처',
    },
    name: {
      'zh-Hans': '系统分层架构图画布',
      'zh-Hant': '系統分層架構圖畫布',
      en: 'System Architecture Diagram',
      ja: 'システム階層アーキテクチャ図',
      ko: '시스템 계층 아키텍처 다이어그램',
    },
    description: {
      'zh-Hans': '预置客户端、API 网关、核心业务层与多存储引擎拓扑图块，开箱即可延展。',
      'zh-Hant': '預置用戶端、API 閘道、核心業務層與多儲存引擎拓撲圖塊，開箱即可延展。',
      en: 'Pre-arranged client, API gateway, domain services, and storage layer diagram blocks.',
      ja: 'クライアント・API ゲートウェイ・サービス・ストレージ層の構成ブロック付き。',
      ko: '클라이언트, API 게이트웨이, 서비스, 스토리지 계층 블록이 미리 배치되어 있습니다.',
    },
    tags: ['architecture', 'diagram', 'whiteboard'],
    defaultFilename: '{{title}}.kboard',
    previewMarkdown: {
      'zh-Hans': '画板包含预置架构分层图块：\n- Web / Desktop Clients\n- API Gateway & Auth\n- Modular Domain Services\n- Datastore & CAS Storage',
      'zh-Hant': '畫板包含預置架構分層圖塊：\n- Web / Desktop Clients\n- API Gateway & Auth\n- Modular Domain Services',
      en: 'Pre-built architectural diagram layers:\n- Web / Desktop Clients\n- API Gateway & Auth\n- Domain Services\n- Datastore & CAS Object Storage',
      ja: '初期配置ブロック：\n- Web / Desktop\n- API Gateway\n- ドメイン層\n- ストレージ層',
      ko: '사전 배치 블록:\n- Web / Desktop\n- API Gateway\n- 도메인 서비스\n- 스토리지 계층',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      const elements = [
        ...makeBoardRect('b_client', 80, 60, 220, 72, '#dbeafe', '#2563eb', isZh ? 'Web / 桌面客户端' : 'Web & Desktop Clients'),
        ...makeBoardRect('b_gw', 380, 60, 220, 72, '#ede9fe', '#7c3aed', isZh ? 'API 网关 & 鉴权' : 'API Gateway & Auth'),
        ...makeBoardRect('b_svc', 380, 200, 220, 76, '#fce7f3', '#db2777', vars.title || (isZh ? '核心业务服务层' : 'Core Domain Services')),
        ...makeBoardRect('b_db', 220, 340, 220, 72, '#d1fae5', '#059669', isZh ? '结构化数据库' : 'Datastore (SQL/Doc)'),
        ...makeBoardRect('b_cas', 500, 340, 220, 72, '#fef3c7', '#d97706', isZh ? '对象存储 (CAS)' : 'CAS Object Storage'),
      ]
      return JSON.stringify(
        {
          type: 'excalidraw',
          version: 2,
          source: 'kanri-template',
          elements,
          appState: { viewBackgroundColor: '#ffffff' },
          files: {},
        },
        null,
        2,
      )
    },
  },
  {
    id: 'starter-board-retro',
    suite: 'whiteboard',
    category: {
      'zh-Hans': '敏捷复盘',
      'zh-Hant': '敏捷覆盤',
      en: 'Agile Retro',
      ja: '振り返り',
      ko: '애자일 회고',
    },
    name: {
      'zh-Hans': 'Sprint 迭代复盘四象限白板',
      'zh-Hant': 'Sprint 迭代覆盤四象限白板',
      en: 'Sprint Retrospective 4-Column Board',
      ja: 'スプリント振り返り 4 カラムボード',
      ko: '스프린트 회고 4컬럼 보드',
    },
    description: {
      'zh-Hans': 'Keep / Problem / Try / Shout-outs 四列便利贴布局，适合远程同步复盘。',
      'zh-Hant': 'Keep / Problem / Try / Shout-outs 四列便利貼佈局，適合遠端同步覆盤。',
      en: 'Four structured sticky columns: Went Well, Friction, Action Experiments, and Kudos.',
      ja: 'Keep・Problem・Try・Kudos の 4 列レイアウトでチーム振り返りを効率化。',
      ko: 'Keep / Problem / Try / Kudos 4개 컬럼으로 구성된 팀 회고 보드.',
    },
    tags: ['retro', 'agile', 'workshop'],
    defaultFilename: '{{title}}.kboard',
    previewMarkdown: {
      'zh-Hans': '四列便利贴看板：\n1. 做得好的 (Keep)\n2. 待改进项 (Problem)\n3. 下周期尝试 (Try)\n4. 团队致谢 (Kudos)',
      'zh-Hant': '四列便利貼看板：\n1. 做得好的 (Keep)\n2. 待改進項 (Problem)\n3. 下週期嘗試 (Try)\n4. 團隊致謝 (Kudos)',
      en: '4 sticky-note columns:\n1. Went Well (Keep)\n2. Needs Improvement (Problem)\n3. Try Next Sprint (Try)\n4. Team Kudos',
      ja: '4 列ボード：\n1. Keep\n2. Problem\n3. Try\n4. Kudos',
      ko: '4컬럼 보드:\n1. Keep\n2. Problem\n3. Try\n4. Kudos',
    },
    buildContent: (_vars, lang) => {
      const isZh = lang.startsWith('zh')
      const elements = [
        ...makeBoardRect('r_keep', 40, 50, 220, 64, '#d1fae5', '#059669', isZh ? '做得好的 (Keep)' : 'Went Well (Keep)'),
        ...makeBoardRect('r_prob', 290, 50, 220, 64, '#ffe4e6', '#e11d48', isZh ? '遇到的问题 (Problem)' : 'Friction (Problem)'),
        ...makeBoardRect('r_try', 540, 50, 220, 64, '#dbeafe', '#2563eb', isZh ? '下期改进 (Try)' : 'Experiments (Try)'),
        ...makeBoardRect('r_kudos', 790, 50, 220, 64, '#fef3c7', '#d97706', isZh ? '团队点赞 (Kudos)' : 'Kudos'),
        ...makeBoardRect('r_note1', 40, 140, 220, 100, '#ecfdf5', '#10b981', isZh ? '双击贴入你的便签...' : 'Double-click to add sticky...'),
        ...makeBoardRect('r_note2', 290, 140, 220, 100, '#fff1f2', '#f43f5e', isZh ? '记录本周期卡点...' : 'Log blockers here...'),
      ]
      return JSON.stringify(
        {
          type: 'excalidraw',
          version: 2,
          source: 'kanri-template',
          elements,
          appState: { viewBackgroundColor: '#ffffff' },
          files: {},
        },
        null,
        2,
      )
    },
  },
  {
    id: 'starter-board-journey',
    suite: 'whiteboard',
    category: {
      'zh-Hans': '体验设计',
      'zh-Hant': '體驗設計',
      en: 'UX Design',
      ja: 'UX デザイン',
      ko: 'UX 디자인',
    },
    name: {
      'zh-Hans': '用户旅程地图与交互草图板',
      'zh-Hant': '使用者旅程地圖與互動草圖板',
      en: 'User Journey & Flow Canvas',
      ja: 'ユーザージャーニーマップ',
      ko: '사용자 여정 지도 캔버스',
    },
    description: {
      'zh-Hans': '按认知、首次体验、核心留存与推荐传播四阶段拆解用户触点。',
      'zh-Hant': '按認知、首次體驗、核心留存與推薦傳播四階段拆解使用者觸點。',
      en: 'Map Discover, Onboard, Core Loop, and Advocacy stages visually.',
      ja: '認知・オンボーディング・定着・推奨の 4 ステップを可視化。',
      ko: '발견, 온보딩, 핵심 경험, 추천의 4단계 사용자 접점을 시각화합니다.',
    },
    tags: ['ux', 'journey', 'wireframe'],
    defaultFilename: '{{title}}.kboard',
    previewMarkdown: {
      'zh-Hans': '四阶段用户旅程：\n发现认知 → 首次上手 → 核心协作 → 分享推荐',
      'zh-Hant': '四階段使用者旅程：\n發現認知 → 首次上手 → 核心協作 → 分享推薦',
      en: '4 user journey phases:\nDiscover → Onboarding → Core Workflow → Advocacy',
      ja: '4 段階ジャーニー：\n認知 → 導入 → 定着 → 共有',
      ko: '4단계 여정:\n발견 → 온보딩 → 핵심 사용 → 추천',
    },
    buildContent: (_vars, lang) => {
      const isZh = lang.startsWith('zh')
      const elements = [
        ...makeBoardRect('j_1', 60, 80, 200, 70, '#e0f2fe', '#0284c7', isZh ? '1. 发现与认知' : '1. Discover'),
        ...makeBoardRect('j_2', 300, 80, 200, 70, '#ede9fe', '#7c3aed', isZh ? '2. 首次上手' : '2. Onboarding'),
        ...makeBoardRect('j_3', 540, 80, 200, 70, '#dcfce7', '#16a34a', isZh ? '3. 核心协作闭环' : '3. Core Loop'),
        ...makeBoardRect('j_4', 780, 80, 200, 70, '#fce7f3', '#db2777', isZh ? '4. 口碑推荐' : '4. Advocacy'),
      ]
      return JSON.stringify(
        {
          type: 'excalidraw',
          version: 2,
          source: 'kanri-template',
          elements,
          appState: { viewBackgroundColor: '#ffffff' },
          files: {},
        },
        null,
        2,
      )
    },
  },

  // =========================================================================
  // 16-18: BIDIRECTIONAL MINDNOTES (.kmind)
  // =========================================================================
  {
    id: 'starter-mind-launch',
    suite: 'mindnote',
    category: {
      'zh-Hans': '产品发布',
      'zh-Hant': '產品發佈',
      en: 'Launch Plan',
      ja: 'リリース計画',
      ko: '출시 전략',
    },
    name: {
      'zh-Hans': '产品发布全景脑图',
      'zh-Hant': '產品發佈全景心智圖',
      en: 'Product Launch Brainstorm',
      ja: 'プロダクトリリース全体マップ',
      ko: '제품 출시 종합 브레인스토밍',
    },
    description: {
      'zh-Hans': '围绕研发就绪、文档宣发、客户灰度与上线监控展开的双向思维笔记。',
      'zh-Hant': '圍繞研發就緒、文件宣發、客戶灰度與上線監控展開的雙向思維筆記。',
      en: 'Bidirectional launch map covering engineering readiness, docs, GTM, and monitoring.',
      ja: '開発完了・ドキュメント・マーケティング・監視体制を整理するマインドマップ。',
      ko: '개발 완료, 문서화, 마케팅 및 모니터링을 아우르는 양방향 마인드노트.',
    },
    tags: ['launch', 'gtm', 'mindmap'],
    defaultFilename: '{{title}}.kmind',
    previewMarkdown: {
      'zh-Hans': '主题分支：\n- 研发与质量验收\n- 文档与更新日志\n- 市场宣发与灰度发布\n- 上线值守与指标监控',
      'zh-Hant': '主題分支：\n- 研發與品質驗收\n- 文件與更新日誌\n- 市場宣發與灰度發佈',
      en: 'Branches:\n- Engineering & QA Readiness\n- Docs & Release Notes\n- Rollout & Comms\n- Live Telemetry & On-call',
      ja: '主要ブランチ：\n- 開発・QA 完了\n- ドキュメント整備\n- 段階ロールアウト\n- 監視体制',
      ko: '주요 브랜치:\n- 개발 및 QA 완료\n- 문서 및 릴리스 노트\n- 단계적 배포\n- 모니터링',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      const doc: MindDocument = {
        version: 1,
        layout: 'mindmap',
        root: {
          id: 'root',
          text: vars.title,
          color: '#3370ff',
          children: [
            {
              id: makeId('mn'),
              text: isZh ? '研发与质量就绪' : 'Engineering & QA',
              color: '#059669',
              children: [
                { id: makeId('mn'), text: isZh ? '核心回归用例全绿' : 'Regression suite green', todo: 'unchecked', children: [] },
                { id: makeId('mn'), text: isZh ? '灰度回滚预案演练' : 'Rollback drill verified', todo: 'unchecked', children: [] },
              ],
            },
            {
              id: makeId('mn'),
              text: isZh ? '文档与宣发物料' : 'Docs & GTM',
              color: '#7c3aed',
              children: [
                { id: makeId('mn'), text: isZh ? '发布日志 (Changelog)' : 'Publish Changelog', todo: 'unchecked', children: [] },
                { id: makeId('mn'), text: isZh ? '用户引导演示图' : 'Walkthrough visuals', todo: 'unchecked', children: [] },
              ],
            },
            {
              id: makeId('mn'),
              text: isZh ? '发布监控与反馈' : 'Monitoring & Feedback',
              color: '#e8567f',
              children: [
                { id: makeId('mn'), text: isZh ? '错误率与延迟告警阈值' : 'Error & latency alerts', todo: 'unchecked', children: [] },
                { id: makeId('mn'), text: isZh ? '首周用户反馈收集表' : 'Week-1 feedback form', todo: 'unchecked', children: [] },
              ],
            },
          ],
        },
      }
      return JSON.stringify(doc, null, 2)
    },
  },
  {
    id: 'starter-mind-okr',
    suite: 'mindnote',
    category: {
      'zh-Hans': '战略拆解',
      'zh-Hant': '戰略拆解',
      en: 'Strategy',
      ja: '戦略立案',
      ko: '전략 기획',
    },
    name: {
      'zh-Hans': '年度 OKR 战略拆解树',
      'zh-Hant': '年度 OKR 戰略拆解樹',
      en: 'Annual OKR Strategy Tree',
      ja: '年間 OKR 戦略ツリー',
      ko: '연간 OKR 전략 분해 트리',
    },
    description: {
      'zh-Hans': '向右逻辑树视图清晰对齐公司愿景、核心 O 与可量化 KR。',
      'zh-Hant': '向右邏輯樹檢視清晰對齊公司願景、核心 O 與可量化 KR。',
      en: 'Align company vision, Objectives, and measurable Key Results in a logic tree.',
      ja: 'ビジョンから O・KR までを右ロジックツリーで明確に構造化。',
      ko: '비전, 목표(O), 핵심 결과(KR)를 논리 트리로 명확하게 정렬합니다.',
    },
    tags: ['okr', 'strategy', 'goals'],
    defaultFilename: '{{title}}.kmind',
    previewMarkdown: {
      'zh-Hans': '逻辑树结构：\n年度愿景 → O1 产品体验跃升 / O2 商业增长突破 / O3 工程效能升级',
      'zh-Hant': '邏輯樹結構：\n年度願景 → O1 產品體驗躍升 / O2 商業增長突破',
      en: 'Logic Tree:\nAnnual Vision → O1 Product Craft / O2 Growth / O3 Engineering Velocity',
      ja: 'ロジックツリー：\n年間ビジョン → O1 体験向上 / O2 成長 / O3 開発生産性',
      ko: '논리 트리:\n연간 비전 → O1 제품 완성도 / O2 성장 / O3 개발 생산성',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      const doc: MindDocument = {
        version: 1,
        layout: 'right',
        root: {
          id: 'root',
          text: vars.title,
          color: '#7c3aed',
          children: [
            {
              id: makeId('mn'),
              text: isZh ? 'O1: 打造极致协作体验' : 'O1: World-class Workspace Craft',
              color: '#3370ff',
              children: [
                { id: makeId('mn'), text: isZh ? 'KR1: 核心页面 LCP < 1.2s' : 'KR1: Core LCP < 1.2s', todo: 'unchecked', children: [] },
                { id: makeId('mn'), text: isZh ? 'KR2: 客户 NPS 达到 60+' : 'KR2: Customer NPS >= 60', todo: 'unchecked', children: [] },
              ],
            },
            {
              id: makeId('mn'),
              text: isZh ? 'O2: 提升跨团队知识复用率' : 'O2: Accelerate Knowledge Reuse',
              color: '#059669',
              children: [
                { id: makeId('mn'), text: isZh ? 'KR1: 模板复用占比 > 40%' : 'KR1: Template adoption > 40%', todo: 'unchecked', children: [] },
                { id: makeId('mn'), text: isZh ? 'KR2: 搜索首条命中率 > 80%' : 'KR2: Search top-1 hit > 80%', todo: 'unchecked', children: [] },
              ],
            },
          ],
        },
      }
      return JSON.stringify(doc, null, 2)
    },
  },
  {
    id: 'starter-mind-rca',
    suite: 'mindnote',
    category: {
      'zh-Hans': '故障复盘',
      'zh-Hant': '故障覆盤',
      en: 'Postmortem',
      ja: '障害分析',
      ko: '장애 회고',
    },
    name: {
      'zh-Hans': '故障根因分析 (5 Whys) 导图',
      'zh-Hant': '故障根因分析 (5 Whys) 心智圖',
      en: 'Incident Root-Cause Analysis (5 Whys)',
      ja: 'インシデント根本原因分析 (5 Whys)',
      ko: '장애 근본 원인 분석 (5 Whys)',
    },
    description: {
      'zh-Hans': '用大纲速记时间线与 5-Whys 链路，一键转存为正式复盘云文档。',
      'zh-Hant': '用大綱速記時間線與 5-Whys 鏈路，一鍵轉存為正式覆盤雲文件。',
      en: 'Map incident symptoms, 5-Whys causal chain, and permanent guards, then export to a Cloud Doc.',
      ja: '現象・5 Whys 因果連鎖・恒久対策を整理し、ワンクリックで文書化。',
      ko: '증상, 5-Whys 인과 관계 및 재발 방지 대책을 정리하고 문서로 바로 변환합니다.',
    },
    tags: ['rca', 'postmortem', 'sre'],
    defaultFilename: '{{title}}.kmind',
    previewMarkdown: {
      'zh-Hans': '根因分析结构：\n故障现象 → 直接触发原因 → 5 Whys 追问 → 永久防线与改进任务',
      'zh-Hant': '根因分析結構：\n故障現象 → 直接觸發原因 → 5 Whys 追問 → 永久防線',
      en: 'RCA Tree:\nIncident Symptom → Immediate Trigger → 5-Whys Chain → Permanent Guards',
      ja: 'RCA ツリー：\n事象 → トリガー → 5 Whys → 再発防止策',
      ko: 'RCA 트리:\n증상 → 직접 원인 → 5 Whys → 영구 가드',
    },
    buildContent: (vars, lang) => {
      const isZh = lang.startsWith('zh')
      const doc: MindDocument = {
        version: 1,
        layout: 'org',
        root: {
          id: 'root',
          text: vars.title,
          color: '#e8567f',
          children: [
            {
              id: makeId('mn'),
              text: isZh ? '现象与影响面' : 'Symptom & Blast Radius',
              color: '#d97706',
              children: [
                { id: makeId('mn'), text: isZh ? '持续时长与受影响请求占比' : 'Duration & affected traffic %', children: [] },
              ],
            },
            {
              id: makeId('mn'),
              text: isZh ? '5-Whys 因果链路' : '5-Whys Causal Chain',
              color: '#3370ff',
              children: [
                {
                  id: makeId('mn'),
                  text: isZh ? 'Why 1: 直接触发条件' : 'Why 1: Immediate trigger',
                  children: [
                    { id: makeId('mn'), text: isZh ? 'Why 2: 缺少前置校验或熔断' : 'Why 2: Missing guard or circuit breaker', children: [] },
                  ],
                },
              ],
            },
            {
              id: makeId('mn'),
              text: isZh ? '永久防线 (Action Items)' : 'Permanent Guards',
              color: '#059669',
              children: [
                { id: makeId('mn'), text: isZh ? '补充自动化回归测试' : 'Add automated regression test', todo: 'unchecked', children: [] },
                { id: makeId('mn'), text: isZh ? '补充症状告警与降级开关' : 'Add symptom alert & kill switch', todo: 'unchecked', children: [] },
              ],
            },
          ],
        },
      }
      return JSON.stringify(doc, null, 2)
    },
  },
]
