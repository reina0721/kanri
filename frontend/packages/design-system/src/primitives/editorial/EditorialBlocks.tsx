import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Download,
  FileText,
  Info,
  Lock,
  Quote,
  ShieldAlert,
  SlidersHorizontal,
  Sparkles,
} from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Button } from '../actions/Button.tsx'
import { CopyButton } from '../actions/CopyButton.tsx'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { RollingNumber } from '../choreography/RollingNumber.tsx'
import { Badge } from '../display/Badge.tsx'
import { TextField } from '../forms/TextField.tsx'
import { Segmented } from '../navigation/Segmented.tsx'
import { Dialog } from '../overlays/Dialog.tsx'
import { Popover } from '../overlays/Popover.tsx'
import type {
  ReaderFontSize,
  ReaderLineHeight,
  ReaderMeasure,
  ReaderTypographyPrefs,
  RichDocumentAccessGate,
  RichDocumentAttachmentItem,
  RichDocumentCalloutKind,
} from './types.ts'

export function parseHighlightLineSet(spec?: string): ReadonlySet<number> {
  const out = new Set<number>()
  if (!spec || !spec.trim()) return out
  for (const part of spec.split(',')) {
    const trimmed = part.trim()
    if (!trimmed) continue
    const range = /^(\d+)\s*-\s*(\d+)$/.exec(trimmed)
    if (range?.[1] && range[2]) {
      const start = Math.max(1, Number(range[1]))
      const end = Math.min(start + 500, Number(range[2]))
      for (let ln = start; ln <= end; ln += 1) out.add(ln)
    } else {
      const single = Number(trimmed)
      if (Number.isInteger(single) && single > 0) out.add(single)
    }
  }
  return out
}

export interface CodeBlockCardProps {
  readonly code: string
  readonly language?: string
  readonly filename?: string
  readonly highlightLines?: string
  readonly copyLabel?: string
  readonly copiedLabel?: string
  readonly testId?: string
}

/**
 * Borderless Technical Code Card with `filename` tab, `language` badge, `tabular-nums`
 * gutter line numbers, `highlightLines` soft accent tinting, and zero-CLS `CopyButton`.
 */
export function CodeBlockCard({
  code,
  language,
  filename,
  highlightLines,
  copyLabel,
  copiedLabel,
  testId,
}: CodeBlockCardProps) {
  const lines = useMemo(() => code.replace(/\r\n/g, '\n').split('\n'), [code])
  const highlighted = useMemo(() => parseHighlightLineSet(highlightLines), [highlightLines])

  return (
    <div className="dkf-code-card" data-testid={testId}>
      <div className="dkf-code-card__head">
        <div className="dkf-code-card__meta">
          {language ? <span className="dkf-code-card__lang">{language}</span> : null}
          {filename ? <span className="dkf-code-card__file">{filename}</span> : null}
        </div>
        <CopyButton size="sm" value={code} label={copyLabel} copiedLabel={copiedLabel} />
      </div>
      <div className="dkf-code-card__body" role="region" tabIndex={0} aria-label={filename || language || 'code'}>
        {lines.map((lineText, idx) => {
          const lineNo = idx + 1
          const isHl = highlighted.has(lineNo)
          return (
            <div
              key={lineNo}
              className="dkf-code-card__line"
              data-highlighted={isHl ? 'true' : undefined}
            >
              <span className="dkf-code-card__ln dkf-tabular" aria-hidden="true">
                {lineNo}
              </span>
              <span className="dkf-code-card__text">{lineText || ' '}</span>
            </div>
          )
        })}
      </div>
    </div>
  )
}

export interface CalloutSurfaceProps {
  readonly kind?: RichDocumentCalloutKind
  readonly title?: string
  readonly children: ReactNode
  readonly testId?: string
}

const CALLOUT_DEFAULT_TITLES: Readonly<Record<RichDocumentCalloutKind, string>> = {
  note: '说明',
  tip: '技巧',
  important: '重点',
  warning: '注意',
  caution: '警示',
}

function renderCalloutIcon(kind: RichDocumentCalloutKind): ReactNode {
  switch (kind) {
    case 'tip':
      return <CheckCircle2 size={16} aria-hidden="true" />
    case 'important':
      return <Sparkles size={16} aria-hidden="true" />
    case 'warning':
      return <AlertTriangle size={16} aria-hidden="true" />
    case 'caution':
      return <ShieldAlert size={16} aria-hidden="true" />
    case 'note':
    default:
      return <Info size={16} aria-hidden="true" />
  }
}

export function CalloutSurface({
  kind = 'note',
  title,
  children,
  testId,
}: CalloutSurfaceProps) {
  return (
    <aside
      className={`dkf-callout dkf-callout--${kind}`}
      data-callout-kind={kind}
      data-testid={testId}
    >
      <div className="dkf-callout__head">
        <span className="dkf-callout__icon">{renderCalloutIcon(kind)}</span>
        <span className="dkf-callout__title">{title?.trim() || CALLOUT_DEFAULT_TITLES[kind]}</span>
      </div>
      <div className="dkf-callout__body">{children}</div>
    </aside>
  )
}

function formatHumanBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`
}

export interface AttachmentVaultCardProps {
  readonly attachment: RichDocumentAttachmentItem
  readonly locked?: boolean
  readonly downloadLabel?: string
  readonly lockedLabel?: string
  readonly downloadsSuffix?: string
  readonly onDownload?: (attachment: RichDocumentAttachmentItem) => void | Promise<void>
  readonly testId?: string
}

/**
 * Controlled Magic-Byte Verified Non-Image Attachment Card:
 * - Displays filename, MIME badge, byte size, truncated SHA-256 digest with one-click full copy,
 *   `RollingNumber` download counter, and entitlement-aware download trigger.
 */
export function AttachmentVaultCard({
  attachment,
  locked = false,
  downloadLabel = '下载附件',
  lockedLabel = '解锁全文后可下载',
  downloadsSuffix = '次下载',
  onDownload,
  testId,
}: AttachmentVaultCardProps) {
  const shortSha = attachment.sha256 ? `${attachment.sha256.slice(0, 12)}…` : '—'

  return (
    <div className="dkf-attachment-card" data-testid={testId}>
      <div className="dkf-attachment-card__icon" aria-hidden="true">
        <FileText size={20} />
      </div>
      <div className="dkf-attachment-card__info">
        <div className="dkf-attachment-card__name">{attachment.filename}</div>
        {attachment.description ? (
          <div className="dkf-attachment-card__desc">{attachment.description}</div>
        ) : null}
        <div className="dkf-attachment-card__meta dkf-tabular">
          <Badge tone="neutral">{attachment.mimeType}</Badge>
          <span>{formatHumanBytes(attachment.sizeBytes)}</span>
          <span>·</span>
          <span>
            <RollingNumber value={attachment.downloadCount} /> {downloadsSuffix}
          </span>
          {attachment.sha256 ? (
            <span className="dkf-attachment-card__sha">
              <span>SHA-256: {shortSha}</span>
              <CopyButton size="sm" value={attachment.sha256} label="SHA-256" copiedLabel="SHA-256" />
            </span>
          ) : null}
        </div>
      </div>
      <div className="dkf-attachment-card__action">
        {locked ? (
          <Button size="sm" variant="secondary" shape="capsule" disabled leadingIcon={<Lock size={13} />}>
            {lockedLabel}
          </Button>
        ) : (
          <Button
            size="sm"
            variant="primary"
            shape="capsule"
            leadingIcon={<Download size={14} />}
            onAsyncClick={async () => {
              await onDownload?.(attachment)
            }}
            testId={testId ? `${testId}-download` : undefined}
          >
            {downloadLabel}
          </Button>
        )}
      </div>
    </div>
  )
}

export interface PaywallGateCardProps {
  readonly gate: RichDocumentAccessGate
  readonly title?: string
  readonly description?: string
  readonly actionLabel?: string
  readonly passwordPlaceholder?: string
  readonly passwordSubmitLabel?: string
  readonly invalidPasswordMessage?: string
  readonly onUnlockPassword?: (password: string) => Promise<boolean | void>
  readonly onPrimaryAction?: () => void | Promise<void>
  readonly testId?: string
}

const DEFAULT_GATE_TITLES: Readonly<Record<RichDocumentAccessGate['gateKind'], string>> = {
  followers_only: '关注创作者后继续阅读全文',
  circle_members_only: '加入所属圈子后解锁完整讨论与附件',
  sponsors_only: '充电赞助专属试读分界',
  vip_only: '大会员专属深度专栏内容',
  paid: '付费专栏试读结束',
  password: '输入访问口令解锁完整正文',
}

/**
 * Non-Blocking Trial-Preview Truncation Gate Card:
 * - Renders beneath server-truncated preview blocks (`paywall_divider` / `30%` cap) with an optical
 *   canvas fade veil, hidden block/word/attachment counts, and inline password or entitlement CTA.
 */
export function PaywallGateCard({
  gate,
  title,
  description,
  actionLabel = '立即解锁全文',
  passwordPlaceholder = '输入创作者设置的访问口令⋯⋯',
  passwordSubmitLabel = '验证口令并解锁',
  invalidPasswordMessage = '口令不正确，请核对后重试',
  onUnlockPassword,
  onPrimaryAction,
  testId = 'article-paywall-gate',
}: PaywallGateCardProps) {
  const [password, setPassword] = useState('')
  const [shakeCount, setShakeCount] = useState(0)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  const summaryStats = [
    gate.hiddenBlockCount > 0 ? `剩余 ${gate.hiddenBlockCount} 个章节块` : null,
    gate.hiddenWordCount > 0 ? `约 ${gate.hiddenWordCount.toLocaleString('en-US')} 字` : null,
    gate.hiddenAttachmentCount > 0 ? `${gate.hiddenAttachmentCount} 份受控附件` : null,
  ]
    .filter(Boolean)
    .join(' · ')

  const handlePasswordUnlock = async () => {
    if (!password.trim()) {
      setShakeCount(c => c + 1)
      return
    }
    setErrorMsg(null)
    const ok = await onUnlockPassword?.(password.trim())
    if (ok === false) {
      setErrorMsg(invalidPasswordMessage)
      setShakeCount(c => c + 1)
    }
  }

  return (
    <section className="dkf-paywall-gate" data-testid={testId}>
      <div className="dkf-paywall-gate__veil" aria-hidden="true" />
      <div className="dkf-paywall-gate__card">
        <div className="dkf-paywall-gate__badge">
          <Lock size={14} aria-hidden="true" />
          <span>{title ?? DEFAULT_GATE_TITLES[gate.gateKind]}</span>
        </div>

        <p className="dkf-paywall-gate__desc">
          {description ??
            (summaryStats
              ? `上方为公开试读片段，解锁后可继续阅读${summaryStats}。`
              : '上方为公开试读片段，满足访问条件后即可阅读完整正文与附件。')}
        </p>

        {gate.gateKind === 'password' ? (
          <div className="dkf-paywall-gate__pwd-row">
            <div className="dkf-paywall-gate__pwd-input">
              <TextField
                type="password"
                value={password}
                onValueChange={val => {
                  setPassword(val)
                  if (errorMsg) setErrorMsg(null)
                }}
                placeholder={passwordPlaceholder}
                invalid={Boolean(errorMsg)}
                shakeTrigger={shakeCount}
                testId={`${testId}-password-input`}
                onKeyDown={e => {
                  if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    void handlePasswordUnlock()
                  }
                }}
              />
            </div>
            <Button
              variant="primary"
              shape="capsule"
              leadingIcon={<Lock size={14} />}
              testId={`${testId}-password-submit`}
              onAsyncClick={handlePasswordUnlock}
            >
              {passwordSubmitLabel}
            </Button>
          </div>
        ) : onPrimaryAction ? (
          <Button
            variant="primary"
            shape="capsule"
            leadingIcon={<Sparkles size={14} />}
            testId={`${testId}-cta`}
            onAsyncClick={async () => {
              await onPrimaryAction()
            }}
          >
            {actionLabel}
          </Button>
        ) : null}

        {errorMsg ? (
          <div className="dkf-paywall-gate__err" role="alert">
            <AlertCircle size={14} aria-hidden="true" />
            <span>{errorMsg}</span>
          </div>
        ) : null}
      </div>
    </section>
  )
}

export interface ReaderTypographyPopoverProps {
  readonly value: ReaderTypographyPrefs
  readonly onChange: (next: ReaderTypographyPrefs) => void
  readonly triggerLabel?: string
  readonly fontSizeLabel?: string
  readonly lineHeightLabel?: string
  readonly measureLabel?: string
  readonly testId?: string
}

export function ReaderTypographyPopover({
  value,
  onChange,
  triggerLabel = '阅读排版偏好',
  fontSizeLabel = '字号',
  lineHeightLabel = '行距',
  measureLabel = '版心宽度',
  testId = 'reader-typography-popover',
}: ReaderTypographyPopoverProps) {
  return (
    <Popover
      align="end"
      testId={testId}
      trigger={
        <SoftIconButton
          size="sm"
          label={triggerLabel}
          data-testid={`${testId}-trigger`}
        >
          <SlidersHorizontal size={16} />
        </SoftIconButton>
      }
    >
      <div className="dkf-reader-prefs">
        <div className="dkf-reader-prefs__group">
          <span className="dkf-reader-prefs__label">{fontSizeLabel}</span>
          <Segmented<ReaderFontSize>
            size="sm"
            ariaLabel={fontSizeLabel}
            value={value.fontSize}
            onValueChange={fontSize => onChange({ ...value, fontSize })}
            testId={`${testId}-fontsize`}
            options={[
              { id: 'sm', label: '紧凑' },
              { id: 'md', label: '标准' },
              { id: 'lg', label: '舒展' },
            ]}
          />
        </div>

        <div className="dkf-reader-prefs__group">
          <span className="dkf-reader-prefs__label">{lineHeightLabel}</span>
          <Segmented<ReaderLineHeight>
            size="sm"
            ariaLabel={lineHeightLabel}
            value={value.lineHeight}
            onValueChange={lineHeight => onChange({ ...value, lineHeight })}
            testId={`${testId}-lineheight`}
            options={[
              { id: 'compact', label: '1.65' },
              { id: 'relaxed', label: '1.85' },
              { id: 'airy', label: '2.05' },
            ]}
          />
        </div>

        <div className="dkf-reader-prefs__group">
          <span className="dkf-reader-prefs__label">{measureLabel}</span>
          <Segmented<ReaderMeasure>
            size="sm"
            ariaLabel={measureLabel}
            value={value.measure}
            onValueChange={measure => onChange({ ...value, measure })}
            testId={`${testId}-measure`}
            options={[
              { id: 'standard', label: '74ch 沉浸' },
              { id: 'wide', label: '96ch 宽屏' },
            ]}
          />
        </div>
      </div>
    </Popover>
  )
}

export interface QuoteSharePosterModalProps {
  readonly open: boolean
  readonly onOpenChange: (open: boolean) => void
  readonly quoteText: string
  readonly articleTitle: string
  readonly authorName: string
  readonly circleName?: string
  readonly publicCode?: string
  readonly shareUrl: string
  readonly modalTitle?: string
  readonly copyQuoteLabel?: string
  readonly testId?: string
}

/**
 * Luminous Golden-Quote Share Card Modal (`金句摘录分享卡`):
 * - Formats a reader's highlighted passage with article title, author, optional Circle venue,
 *   and `cv<articleNo>` / `DA1...` canonical citation for one-click copy.
 */
export function QuoteSharePosterModal({
  open,
  onOpenChange,
  quoteText,
  articleTitle,
  authorName,
  circleName,
  publicCode,
  shareUrl,
  modalTitle = '金句摘录分享卡',
  copyQuoteLabel = '复制摘录与短链',
  testId = 'quote-share-poster-modal',
}: QuoteSharePosterModalProps) {
  const formattedCopy = useMemo(() => {
    const citeParts = [authorName, circleName, publicCode].filter(Boolean).join(' · ')
    return `「${quoteText.trim()}」\n——《${articleTitle}》（${citeParts}）\n${shareUrl}`
  }, [articleTitle, authorName, circleName, publicCode, quoteText, shareUrl])

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={modalTitle}
      testId={testId}
    >
      <div className="dkf-quote-poster">
        <div className="dkf-quote-poster__card" data-testid={`${testId}-card`}>
          <Quote size={24} className="dkf-quote-poster__mark" aria-hidden="true" />
          <blockquote className="dkf-quote-poster__quote">{quoteText}</blockquote>
          <div className="dkf-quote-poster__cite">
            <div className="dkf-quote-poster__title">{articleTitle}</div>
            <div className="dkf-quote-poster__meta">
              <span>@{authorName}</span>
              {circleName ? <span>· {circleName}</span> : null}
              {publicCode ? <span className="dkf-tabular">· {publicCode}</span> : null}
            </div>
          </div>
        </div>
        <div className="dkf-quote-poster__actions">
          <CopyButton value={formattedCopy} label={copyQuoteLabel} />
        </div>
      </div>
    </Dialog>
  )
}
