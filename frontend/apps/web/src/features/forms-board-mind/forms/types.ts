export type FormMode = 'survey' | 'intake'

export type QuestionType =
  | 'short_text'
  | 'long_text'
  | 'number'
  | 'email'
  | 'phone'
  | 'url'
  | 'single_choice'
  | 'multi_choice'
  | 'dropdown'
  | 'cascade'
  | 'rating'
  | 'nps'
  | 'matrix_single'
  | 'matrix_scale'
  | 'datetime'
  | 'person_dept'
  | 'attachment'
  | 'signature'
  | 'section_divider'

export interface FormHeaderConfig {
  coverSource?: string
  coverValue?: string
  focalY?: number
  logoHash?: string
  intro?: string
  accentHex?: string
}

export interface FormPage {
  pageId: string
  title: string
  description?: string
  orderIndex: number
}

export interface LinkedBitableConfig {
  nodeId?: string
  tableId?: string
  fieldMapping?: Record<string, string>
  autoSync: boolean
}

export interface QuestionOption {
  optionId: string
  label: string
  imageHash?: string
  isOther?: boolean
}

export interface QuestionValidation {
  minLength?: number
  maxLength?: number
  minValue?: number
  maxValue?: number
  pattern?: string
  minSelect?: number
  maxSelect?: number
  allowedMimes?: string[]
  maxFileBytes?: number
  maxFilesCount?: number
}

export interface FormQuestion {
  questionId: string
  formId?: string
  pageId: string
  orderIndex: number
  type: QuestionType
  title: string
  description?: string
  placeholder?: string
  required: boolean
  validation?: QuestionValidation
  options?: QuestionOption[]
  defaultPrefillKey?: string
}

export type LogicOperator = 'eq' | 'neq' | 'contains' | 'empty' | 'not_empty' | 'gt' | 'lt'

export interface LogicCondition {
  questionId: string
  operator: LogicOperator
  value?: unknown
}

export type LogicActionType =
  | 'show_question'
  | 'hide_question'
  | 'show_page'
  | 'jump_page'
  | 'jump_end'

export interface LogicAction {
  type: LogicActionType
  targetId: string
}

export interface FormLogicRule {
  ruleId: string
  formId?: string
  matchMode: 'all' | 'any'
  conditions: LogicCondition[]
  actions: LogicAction[]
}

export interface FormDefinition {
  formId: string
  spaceId: string
  nodeId: string
  title: string
  mode: FormMode
  schemaVersion: number
  headerConfig: FormHeaderConfig
  pages: FormPage[]
  linkedBitable?: LinkedBitableConfig | null
  questions: FormQuestion[]
  logicRules: FormLogicRule[]
  updatedAt?: number
}

export interface ThankYouConfig {
  title?: string
  message?: string
  redirectUrl?: string
}

export type FormPublishStatus = 'draft' | 'collecting' | 'paused' | 'closed'
export type FormAccessScope =
  | 'org_authenticated'
  | 'org_scoped_teams_roles'
  | 'public_anonymous'

export interface FormSharePolicy {
  formId: string
  spaceId: string
  nodeId: string
  shareToken: string
  status: FormPublishStatus
  accessScope: FormAccessScope
  hasPassword: boolean
  maxSubmissionsTotal: number
  maxSubmissionsPerUser: number
  opensAt?: number
  closesAt?: number
  allowSubmitterViewOwn: boolean
  allowSubmitterEditOwn: boolean
  recordSubmitterIdentity: boolean
  thankYouConfig: ThankYouConfig
  updatedAt?: number
}

export interface UpdateFormPolicyPayload {
  status?: FormPublishStatus
  accessScope?: FormAccessScope
  accessPassword?: string
  clearPassword?: boolean
  maxSubmissionsTotal?: number
  maxSubmissionsPerUser?: number
  opensAt?: number
  closesAt?: number
  allowSubmitterViewOwn?: boolean
  allowSubmitterEditOwn?: boolean
  recordSubmitterIdentity?: boolean
  thankYouConfig?: ThankYouConfig
}

export interface FormSubmission {
  submissionId: string
  formId: string
  spaceId: string
  nodeId: string
  submitterAccountId?: string
  answers: Record<string, unknown>
  durationSeconds: number
  version: number
  submittedAt: number
  updatedAt: number
}

export interface QuestionAnalytics {
  questionId: string
  title: string
  type: QuestionType
  answeredCount: number
  optionCounts?: Record<string, number>
  averageNumber?: number
  npsScore?: number
}

export interface FormAnalytics {
  formId: string
  totalSubmissions: number
  averageDurationSec: number
  questions: QuestionAnalytics[]
}

export type FormEffectiveState =
  | 'accepting'
  | 'draft'
  | 'scheduled'
  | 'paused'
  | 'expired'
  | 'closed'
  | 'quota_full'

export interface PublicFormView {
  formId: string
  title: string
  mode: FormMode
  status: FormPublishStatus
  accessScope: FormAccessScope
  requiresPassword: boolean
  isPreview?: boolean
  effectiveState?: FormEffectiveState
  opensAt?: number
  closesAt?: number
  allowSubmitterViewOwn?: boolean
  allowSubmitterEditOwn?: boolean
  headerConfig: FormHeaderConfig
  pages: FormPage[]
  questions: FormQuestion[]
  logicRules: FormLogicRule[]
  thankYouConfig: ThankYouConfig
}

export interface GuestUploadGrant {
  grantId: string
  formId: string
  questionId: string
  token: string
  allowedMimes?: string[]
  maxBytes: number
  expiresAt: number
}

export interface UploadedGuestAttachment {
  name?: string
  sizeBytes: number
  mimeType: string
  sha256: string
  grantToken?: string
}

export interface AttachmentAnswerItem {
  name: string
  sizeBytes: number
  mimeType: string
  sha256?: string
  grantToken?: string
}

export interface BitableFieldSchema {
  fieldId: string
  tableId: string
  name: string
  type: string
  primary?: boolean
  width?: number
  orderIndex?: number
  config?: Record<string, unknown>
}

export interface BitablePublicFormView {
  formToken: string
  viewId: string
  tableId: string
  title: string
  description?: string
  fields: BitableFieldSchema[]
  config?: Record<string, unknown>
}

export interface CoverGradientPreset {
  id: string
  label: string
  gradient: string
  accent: string
}

export const COVER_GRADIENT_PRESETS: CoverGradientPreset[] = [
  {
    id: 'sakura',
    label: 'Sakura',
    gradient: 'linear-gradient(135deg, #f06e8e 0%, #f59e0b 100%)',
    accent: '#e8567f',
  },
  {
    id: 'cobalt',
    label: 'Cobalt',
    gradient: 'linear-gradient(135deg, #3370ff 0%, #06b6d4 100%)',
    accent: '#3370ff',
  },
  {
    id: 'violet',
    label: 'Violet',
    gradient: 'linear-gradient(135deg, #7c3aed 0%, #ec4899 100%)',
    accent: '#7c3aed',
  },
  {
    id: 'emerald',
    label: 'Emerald',
    gradient: 'linear-gradient(135deg, #059669 0%, #14b8a6 100%)',
    accent: '#059669',
  },
  {
    id: 'slate',
    label: 'Graphite',
    gradient: 'linear-gradient(135deg, #334155 0%, #0f172a 100%)',
    accent: '#334155',
  },
]

export const ALL_QUESTION_TYPES: Array<{
  type: QuestionType
  group: 'input' | 'choice' | 'scale' | 'advanced'
}> = [
  { type: 'short_text', group: 'input' },
  { type: 'long_text', group: 'input' },
  { type: 'number', group: 'input' },
  { type: 'email', group: 'input' },
  { type: 'phone', group: 'input' },
  { type: 'url', group: 'input' },
  { type: 'single_choice', group: 'choice' },
  { type: 'multi_choice', group: 'choice' },
  { type: 'dropdown', group: 'choice' },
  { type: 'cascade', group: 'choice' },
  { type: 'rating', group: 'scale' },
  { type: 'nps', group: 'scale' },
  { type: 'matrix_single', group: 'scale' },
  { type: 'matrix_scale', group: 'scale' },
  { type: 'datetime', group: 'advanced' },
  { type: 'person_dept', group: 'advanced' },
  { type: 'attachment', group: 'advanced' },
  { type: 'signature', group: 'advanced' },
  { type: 'section_divider', group: 'advanced' },
]

export function makeId(prefix: string): string {
  const rand = Math.random().toString(36).slice(2, 8)
  return `${prefix}_${Date.now().toString(36)}${rand}`
}

export function extractMatrixAxes(question: FormQuestion): {
  rows: QuestionOption[]
  cols: QuestionOption[]
} {
  const opts = question.options ?? []
  const rows = opts.filter((o) => o.optionId.startsWith('row_'))
  const cols = opts.filter((o) => o.optionId.startsWith('col_'))
  return {
    rows:
      rows.length > 0
        ? rows
        : [
            { optionId: 'row_1', label: 'Speed' },
            { optionId: 'row_2', label: 'Quality' },
            { optionId: 'row_3', label: 'Support' },
          ],
    cols:
      cols.length > 0
        ? cols
        : question.type === 'matrix_scale'
          ? [
              { optionId: 'col_1', label: '1' },
              { optionId: 'col_2', label: '2' },
              { optionId: 'col_3', label: '3' },
              { optionId: 'col_4', label: '4' },
              { optionId: 'col_5', label: '5' },
            ]
          : [
              { optionId: 'col_1', label: 'Low' },
              { optionId: 'col_2', label: 'Medium' },
              { optionId: 'col_3', label: 'High' },
            ],
  }
}

export function buildMatrixOptions(rows: string[], cols: string[]): QuestionOption[] {
  const out: QuestionOption[] = []
  rows
    .map((r) => r.trim())
    .filter(Boolean)
    .forEach((label, idx) => {
      out.push({ optionId: `row_${idx + 1}`, label })
    })
  cols
    .map((c) => c.trim())
    .filter(Boolean)
    .forEach((label, idx) => {
      out.push({ optionId: `col_${idx + 1}`, label })
    })
  return out
}

export function createDefaultQuestion(
  type: QuestionType,
  pageId: string,
  orderIndex: number,
  defaultTitle: string,
): FormQuestion {
  const base: FormQuestion = {
    questionId: makeId('q'),
    pageId,
    orderIndex,
    type,
    title: defaultTitle,
    description: '',
    placeholder: '',
    required: false,
    validation: {},
    options: [],
  }

  switch (type) {
    case 'single_choice':
    case 'multi_choice':
    case 'dropdown':
      base.options = [
        { optionId: makeId('opt'), label: 'Option A' },
        { optionId: makeId('opt'), label: 'Option B' },
        { optionId: makeId('opt'), label: 'Option C' },
      ]
      break
    case 'cascade':
      base.options = [
        { optionId: makeId('cas'), label: 'Engineering / Frontend / Web' },
        { optionId: makeId('cas'), label: 'Engineering / Backend / Platform' },
        { optionId: makeId('cas'), label: 'Product / Design / Systems' },
        { optionId: makeId('cas'), label: 'Operations / Support / Enterprise' },
      ]
      break
    case 'rating':
      base.validation = { minValue: 1, maxValue: 5 }
      break
    case 'nps':
      base.validation = { minValue: 0, maxValue: 10 }
      break
    case 'matrix_single':
      base.options = buildMatrixOptions(['Reliability', 'Usability', 'Documentation'], [
        'Poor',
        'Fair',
        'Good',
        'Excellent',
      ])
      break
    case 'matrix_scale':
      base.options = buildMatrixOptions(['Ease of Use', 'Performance', 'Visual Clarity'], [
        '1',
        '2',
        '3',
        '4',
        '5',
      ])
      break
    case 'attachment':
      base.validation = { maxFilesCount: 3, maxFileBytes: 10 * 1024 * 1024 }
      break
    case 'person_dept':
      base.options = [
        { optionId: makeId('dept'), label: 'Engineering' },
        { optionId: makeId('dept'), label: 'Product' },
        { optionId: makeId('dept'), label: 'Design' },
      ]
      break
    default:
      break
  }

  return base
}
