import {
  AtSign,
  Bold,
  Clock,
  EyeOff,
  Italic,
  Send,
  Smile,
  Strikethrough,
} from 'lucide-react'
import { useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Button } from '../actions/Button.tsx'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  useFieldControl,
  useImeGuard,
  useValidationShake,
} from '../control-contract.ts'
import { Spoiler } from '../display/Spoiler.tsx'
import { Tag } from '../display/Tag.tsx'
import { PillSwitcher } from '../navigation/PillSwitcher.tsx'
import { EmojiKaomojiPicker } from '../overlays/EmojiKaomojiPicker.tsx'
import { Flyout } from '../overlays/Popover.tsx'
import { Tooltip } from '../overlays/Tooltip.tsx'
import { Combobox, type ComboboxOption } from '../selection/Combobox.tsx'
import { TimecodePicker, formatTimecode, parseTimecode } from './DateTimePicker.tsx'
import { Textarea } from './Textarea.tsx'

export interface RichCommentBoxProps {
  readonly id?: string
  readonly value: string
  readonly onValueChange: (next: string) => void
  readonly onSubmit?: (value: string) => void | Promise<void>
  readonly onTimecodeClick?: (seconds: number) => void
  readonly mentionOptions?: readonly ComboboxOption[]
  readonly placeholder?: string
  readonly submitLabel?: string
  readonly maxLength?: number
  readonly defaultTimecodeSeconds?: number
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly testId?: string
}

/**
 * Parses lightweight community comment markup (`||spoiler||`, `**bold**`, `*italic*`,
 * `~~strike~~`, `@mention`, and `MM:SS` / `HH:MM:SS` jump timestamps) into safe React nodes
 * without `dangerouslySetInnerHTML`.
 */
export function renderRichCommentPreview(
  source: string,
  onTimecodeClick?: (seconds: number) => void,
): ReactNode[] {
  const tokenRegex =
    /\|\|([^|]+)\|\||\*\*([^*]+)\*\*|~~([^~]+)~~|\*([^*]+)\*|(@[\p{L}\p{N}_-]+)|\b(\d{1,2}:\d{2}(?::\d{2})?)\b/gu
  const nodes: ReactNode[] = []
  let lastIndex = 0
  let keySeq = 0

  for (const match of source.matchAll(tokenRegex)) {
    const idx = match.index ?? 0
    if (idx > lastIndex) {
      nodes.push(source.slice(lastIndex, idx))
    }

    if (match[1] !== undefined) {
      nodes.push(<Spoiler key={`sp-${keySeq++}`}>{match[1]}</Spoiler>)
    } else if (match[2] !== undefined) {
      nodes.push(<strong key={`b-${keySeq++}`}>{match[2]}</strong>)
    } else if (match[3] !== undefined) {
      nodes.push(<del key={`s-${keySeq++}`}>{match[3]}</del>)
    } else if (match[4] !== undefined) {
      nodes.push(<em key={`i-${keySeq++}`}>{match[4]}</em>)
    } else if (match[5] !== undefined) {
      nodes.push(
        <span key={`m-${keySeq++}`} className="dkf-rich-comment__mention">
          {match[5]}
        </span>,
      )
    } else if (match[6] !== undefined) {
      const tc = match[6]
      const secs = parseTimecode(tc)
      nodes.push(
        <Tag
          key={`tc-${keySeq++}`}
          checked
          onCheckedChange={() => onTimecodeClick?.(secs)}
        >
          {tc}
        </Tag>,
      )
    }

    lastIndex = idx + match[0].length
  }

  if (lastIndex < source.length) {
    nodes.push(source.slice(lastIndex))
  }
  return nodes
}

/**
 * KIRAKIRA `/dev/test-rich-text-editor` & community comment composer:
 * - Borderless recessed container combining `Write / Preview` mode switch, formatting quick-actions
 *   (`Bold Ctrl+B`, `Italic Ctrl+I`, `Strikethrough`, `Spoiler ||...||`, `@Mention` Combobox flyout,
 *   `TimecodePicker` timestamp jump insertion, `EmojiKaomojiPicker`), and `Ctrl+Enter` submit.
 */
export function RichCommentBox({
  id: propId,
  value,
  onValueChange,
  onSubmit,
  onTimecodeClick,
  mentionOptions = [],
  placeholder,
  submitLabel,
  maxLength = 500,
  defaultTimecodeSeconds = 135,
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  testId = 'rich-comment-box',
}: RichCommentBoxProps) {
  const messages = useDesignSystemMessages()
  const ime = useImeGuard()
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const { shakeParity } = useValidationShake(shakeTrigger)
  const isDisabled = fieldCtrl.disabled

  const textareaRef = useRef<HTMLTextAreaElement | null>(null)
  const writeStageRef = useRef<HTMLDivElement | null>(null)
  const [mode, setMode] = useState<'write' | 'preview'>('write')
  const [lockedPreviewMinH, setLockedPreviewMinH] = useState<number | null>(null)
  const [mentionOpen, setMentionOpen] = useState(false)
  const [timecodeOpen, setTimecodeOpen] = useState(false)
  const [jumpSeconds, setJumpSeconds] = useState(defaultTimecodeSeconds)

  const handleModeChange = (nextMode: 'write' | 'preview') => {
    if (nextMode === 'preview' && mode === 'write') {
      const stageEl = writeStageRef.current
      if (stageEl) {
        const measured = Math.max(
          Math.round(stageEl.getBoundingClientRect().height),
          stageEl.offsetHeight,
        )
        if (measured > 0) {
          setLockedPreviewMinH(measured)
        }
      }
    }
    setMode(nextMode)
  }

  const wrapSelection = (before: string, after: string = before, fallbackText = messages.commentDefaultText) => {
    const el = textareaRef.current
    if (!el) {
      onValueChange(`${value}${before}${fallbackText}${after}`)
      return
    }
    const start = el.selectionStart ?? value.length
    const end = el.selectionEnd ?? value.length
    const selected = value.slice(start, end) || fallbackText
    const next = `${value.slice(0, start)}${before}${selected}${after}${value.slice(end)}`
    onValueChange(next)
    requestAnimationFrame(() => {
      el.focus()
      const cursorStart = start + before.length
      el.setSelectionRange(cursorStart, cursorStart + selected.length)
    })
  }

  const insertToken = (token: string) => {
    const el = textareaRef.current
    if (!el) {
      onValueChange(`${value}${token}`)
      return
    }
    const start = el.selectionStart ?? value.length
    const end = el.selectionEnd ?? value.length
    const next = `${value.slice(0, start)}${token}${value.slice(end)}`
    onValueChange(next)
    requestAnimationFrame(() => {
      el.focus()
      const pos = start + token.length
      el.setSelectionRange(pos, pos)
    })
  }

  const handleEditorKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (isDisabled || ime.isImeEvent(e)) return
    if (e.ctrlKey || e.metaKey) {
      const k = e.key.toLowerCase()
      if (k === 'b') {
        e.preventDefault()
        wrapSelection('**', '**', messages.commentBoldText)
      } else if (k === 'i') {
        e.preventDefault()
        wrapSelection('*', '*', messages.commentItalicText)
      } else if (e.shiftKey && k === 'x') {
        e.preventDefault()
        wrapSelection('~~', '~~', messages.commentStrikeText)
      }
    }
  }

  const previewNodes = useMemo(
    () => renderRichCommentPreview(value, onTimecodeClick),
    [onTimecodeClick, value],
  )

  const handleTriggerSubmit = async () => {
    if (isDisabled || !value.trim() || !onSubmit) return
    await onSubmit(value.trim())
  }

  return (
    <div
      data-testid={testId}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      className="dkf-rich-comment"
    >
      <div className="dkf-rich-comment__top">
        <PillSwitcher<'write' | 'preview'>
          size="sm"
          tone="soft"
          ariaLabel={messages.commentModeLabel}
          value={mode}
          onValueChange={handleModeChange}
          disabled={isDisabled}
          testId={`${testId}-mode`}
          options={[
            { id: 'write', label: messages.writeTab },
            { id: 'preview', label: messages.previewTab },
          ]}
        />

        {mode === 'write' ? (
          <div className="dkf-rich-comment__format-bar">
            <Tooltip content={`${messages.bold} (Ctrl+B)`}>
              <SoftIconButton
                size="sm"
                label={messages.bold}
                disabled={isDisabled}
                testId={`${testId}-bold`}
                onClick={() => wrapSelection('**', '**', messages.commentBoldText)}
              >
                <Bold size={14} />
              </SoftIconButton>
            </Tooltip>

            <Tooltip content={`${messages.italic} (Ctrl+I)`}>
              <SoftIconButton
                size="sm"
                label={messages.italic}
                disabled={isDisabled}
                testId={`${testId}-italic`}
                onClick={() => wrapSelection('*', '*', messages.commentItalicText)}
              >
                <Italic size={14} />
              </SoftIconButton>
            </Tooltip>

            <Tooltip content={messages.strikethrough}>
              <SoftIconButton
                size="sm"
                label={messages.strikethrough}
                disabled={isDisabled}
                testId={`${testId}-strike`}
                onClick={() => wrapSelection('~~', '~~', messages.commentStrikeText)}
              >
                <Strikethrough size={14} />
              </SoftIconButton>
            </Tooltip>

            <Tooltip content={messages.spoiler}>
              <SoftIconButton
                size="sm"
                label={messages.spoiler}
                disabled={isDisabled}
                testId={`${testId}-spoiler`}
                onClick={() => wrapSelection('||', '||', messages.commentSpoilerText)}
              >
                <EyeOff size={14} />
              </SoftIconButton>
            </Tooltip>

            {mentionOptions.length > 0 ? (
              <Flyout
                open={mentionOpen}
                onOpenChange={setMentionOpen}
                side="auto"
                align="start"
                trigger={
                  <SoftIconButton
                    size="sm"
                    label={messages.mention}
                    disabled={isDisabled}
                    testId={`${testId}-mention`}
                  >
                    <AtSign size={14} />
                  </SoftIconButton>
                }
              >
                <div style={{ width: '240px' }}>
                  <Combobox
                    size="sm"
                    items={mentionOptions}
                    value={null}
                    ariaLabel={messages.mention}
                    testId={`${testId}-mention-combobox`}
                    onValueChange={val => {
                      if (!val) return
                      const opt = mentionOptions.find(o => o.value === val)
                      const token = opt ? `${opt.label.startsWith('@') ? opt.label : `@${opt.label}`} ` : `@${val} `
                      insertToken(token)
                      setMentionOpen(false)
                    }}
                  />
                </div>
              </Flyout>
            ) : null}

            <Flyout
              open={timecodeOpen}
              onOpenChange={setTimecodeOpen}
              side="auto"
              align="end"
              trigger={
                <SoftIconButton
                  size="sm"
                  label={messages.timecode}
                  disabled={isDisabled}
                  testId={`${testId}-timecode`}
                >
                  <Clock size={14} />
                </SoftIconButton>
              }
            >
              <div style={{ display: 'flex', flexDirection: 'column', gap: '8px' }}>
                <TimecodePicker
                  size="sm"
                  includeHours={false}
                  valueSeconds={jumpSeconds}
                  onValueSecondsChange={setJumpSeconds}
                  testId={`${testId}-timecode-picker`}
                />
                <Button
                  size="sm"
                  variant="primary"
                  shape="capsule"
                  testId={`${testId}-insert-timecode`}
                  onClick={() => {
                    insertToken(` ${formatTimecode(jumpSeconds, false)} `)
                    setTimecodeOpen(false)
                  }}
                >
                  {messages.timecode}
                </Button>
              </div>
            </Flyout>

            <EmojiKaomojiPicker
              onSelect={token => insertToken(token)}
              trigger={
                <SoftIconButton
                  size="sm"
                  label={messages.kaomojiTab}
                  disabled={isDisabled}
                  testId={`${testId}-kaomoji`}
                >
                  <Smile size={14} />
                </SoftIconButton>
              }
            />
          </div>
        ) : null}
      </div>

      {mode === 'write' ? (
        <div ref={writeStageRef} className="dkf-rich-comment__write-stage">
          <Textarea
            ref={textareaRef}
            id={fieldCtrl.id}
            value={value}
            onValueChange={onValueChange}
            placeholder={placeholder ?? messages.commentPlaceholder}
            maxLength={maxLength}
            minRows={3}
            maxRows={7}
            invalid={fieldCtrl.invalid}
            shakeTrigger={shakeTrigger}
            disabled={isDisabled}
            required={fieldCtrl.required}
            onCompositionEnd={ime.onCompositionEnd}
            onKeyDown={handleEditorKeyDown}
            onSubmitShortcut={() => {
              void handleTriggerSubmit()
            }}
            testId={`${testId}-textarea`}
            toolbar={
              onSubmit ? (
                <Button
                  size="sm"
                  variant="primary"
                  shape="capsule"
                  disabled={isDisabled || value.trim().length === 0}
                  leadingIcon={<Send size={13} />}
                  testId={`${testId}-submit`}
                  onAsyncClick={handleTriggerSubmit}
                >
                  {submitLabel ?? messages.confirm}
                </Button>
              ) : undefined
            }
          />
        </div>
      ) : (
        <div
          className="dkf-rich-comment__preview"
          data-testid={`${testId}-preview`}
          data-invalid={fieldCtrl.invalid ? 'true' : undefined}
          data-dkf-shake={shakeParity}
          aria-invalid={fieldCtrl.invalid || undefined}
          style={lockedPreviewMinH ? { minHeight: `${lockedPreviewMinH}px` } : undefined}
        >
          <div className="dkf-rich-comment__preview-body">
            {value.trim().length > 0 ? previewNodes : (
              <span style={{ color: 'var(--dkf-text-3)' }}>{placeholder}</span>
            )}
          </div>
          {onSubmit ? (
            <div style={{ display: 'flex', justifyContent: 'flex-end', paddingTop: '8px' }}>
              <Button
                size="sm"
                variant="primary"
                shape="capsule"
                disabled={isDisabled || value.trim().length === 0}
                leadingIcon={<Send size={13} />}
                testId={`${testId}-submit`}
                onAsyncClick={handleTriggerSubmit}
              >
                {submitLabel ?? messages.confirm}
              </Button>
            </div>
          ) : null}
          <span className="dkf-field__stripe" aria-hidden="true" />
        </div>
      )}
    </div>
  )
}
