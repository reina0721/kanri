import { Popover as BasePopover } from '@base-ui/react/popover'
import { Plus } from 'lucide-react'
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type ClipboardEvent,
  type KeyboardEvent,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  useDesignSystemMessages,
  useFieldControl,
  useImeGuard,
  useRetainedOverlayValue,
  useValidationShake,
  type ControlSize,
} from '../control-contract.ts'
import { Tag } from '../display/Tag.tsx'
import { ScrollArea } from '../navigation/ScrollArea.tsx'
import { InputShell } from './InputShell.tsx'

export interface TagInputProps {
  readonly id?: string
  readonly tags: readonly string[]
  readonly onTagsChange: (next: string[]) => void
  readonly suggestions?: readonly string[]
  readonly editableTags?: boolean
  readonly placeholder?: string
  readonly maxTags?: number
  readonly size?: ControlSize
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly removeTagLabel?: string
  readonly ariaLabel?: string
  readonly testId?: string
}

function normalizeTag(raw: string): string {
  return raw.trim().replace(/\s+/g, ' ')
}

/**
 * Multi-tag pill editor inspired by KIRAKIRA `TagsEditor.vue`:
 * - Integrated with `<Field>` and unified `InputShell` (`<Field label>` click-to-focus + error stripe + headshake).
 * - Renders suggestions in a `@base-ui/react/popover` Portal + Positioner (never clipped inside `Dialog`/`Drawer`!).
 * - Adds tags on `Enter` or `,` with full CJK IME protection and multi-delimiter clipboard batch paste.
 * - Shares unified `.dkf-option-item` hover glide and O(1) delegated ripples with `Select` & `Combobox`.
 */
export function TagInput({
  id: propId,
  tags,
  onTagsChange,
  suggestions,
  editableTags = false,
  placeholder,
  maxTags = 12,
  size = 'md',
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  removeTagLabel,
  ariaLabel,
  testId = 'tag-input',
}: TagInputProps) {
  const messages = useDesignSystemMessages()
  const resolvedAriaLabel = ariaLabel ?? messages.tagInputLabel
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid,
    disabled: propDisabled,
    required: propRequired,
  })
  const isDisabled = fieldCtrl.disabled
  const { shakeParity, triggerShake } = useValidationShake(shakeTrigger)

  const [draft, setDraft] = useState('')
  const [focused, setFocused] = useState(false)
  const [suggestionsDismissed, setSuggestionsDismissed] = useState(false)
  const [duplicateTag, setDuplicateTag] = useState<string | null>(null)
  const [freshTags, setFreshTags] = useState<readonly string[]>([])
  const [activeSuggestionIdx, setActiveSuggestionIdx] = useState(0)

  const anchorRef = useRef<HTMLDivElement | null>(null)
  const inputRef = useRef<HTMLInputElement | null>(null)
  const ime = useImeGuard()
  const duplicateTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const freshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  useEffect(() => {
    if (tags.length >= maxTags) {
      setFocused(false)
    }
  }, [maxTags, tags.length])

  useEffect(() => {
    return () => {
      if (duplicateTimerRef.current) clearTimeout(duplicateTimerRef.current)
      if (freshTimerRef.current) clearTimeout(freshTimerRef.current)
    }
  }, [])

  const flashDuplicate = (tag: string) => {
    setDuplicateTag(tag)
    triggerShake()
    if (duplicateTimerRef.current) clearTimeout(duplicateTimerRef.current)
    duplicateTimerRef.current = setTimeout(() => {
      setDuplicateTag(null)
    }, 650)
  }

  const filteredSuggestions = useMemo(() => {
    if (!suggestions || suggestions.length === 0 || tags.length >= maxTags) return []
    const q = draft.trim().toLowerCase()
    return suggestions
      .filter(s => !tags.includes(s) && (!q || s.toLowerCase().includes(q)))
      .slice(0, 16)
  }, [draft, maxTags, suggestions, tags])

  useEffect(() => {
    setActiveSuggestionIdx(0)
  }, [draft])

  const commitBatch = (candidates: readonly string[]) => {
    const next = [...tags]
    const added: string[] = []
    for (const raw of candidates) {
      const clean = normalizeTag(raw)
      if (!clean) continue
      if (next.includes(clean)) {
        flashDuplicate(clean)
        continue
      }
      if (next.length >= maxTags) {
        triggerShake()
        break
      }
      next.push(clean)
      added.push(clean)
    }
    if (added.length > 0) {
      setFreshTags(added)
      if (freshTimerRef.current) clearTimeout(freshTimerRef.current)
      freshTimerRef.current = setTimeout(() => {
        setFreshTags([])
        freshTimerRef.current = null
      }, 220)
      onTagsChange(next)
    }
    setDraft('')
  }

  const handlePaste = (event: ClipboardEvent<HTMLInputElement>) => {
    const text = event.clipboardData?.getData('text') ?? ''
    if (/[,\n\r，、;；]/.test(text)) {
      event.preventDefault()
      const parts = text.split(/[,\n\r，、;；]+/)
      commitBatch(parts)
    }
  }

  const showSuggestions = focused && !suggestionsDismissed && !isDisabled && filteredSuggestions.length > 0
  const { value: renderedSuggestions, clearRetained: clearRetainedSuggestions } =
    useRetainedOverlayValue(showSuggestions, filteredSuggestions)

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (ime.isImeEvent(event)) return

    if (showSuggestions) {
      if (event.key === 'ArrowDown') {
        event.preventDefault()
        setActiveSuggestionIdx(prev => (prev + 1) % filteredSuggestions.length)
        return
      }
      if (event.key === 'ArrowUp') {
        event.preventDefault()
        setActiveSuggestionIdx(
          prev => (prev - 1 + filteredSuggestions.length) % filteredSuggestions.length,
        )
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        event.nativeEvent.stopImmediatePropagation?.()
        setSuggestionsDismissed(true)
        return
      }
    }

    if (event.key === 'Enter' || event.key === ',') {
      event.preventDefault()
      if (draft.trim().length > 0) {
        commitBatch([draft])
      } else if (showSuggestions && filteredSuggestions[activeSuggestionIdx]) {
        commitBatch([filteredSuggestions[activeSuggestionIdx]!])
      }
    } else if (event.key === 'Backspace' && draft.length === 0 && tags.length > 0) {
      event.preventDefault()
      onTagsChange(tags.slice(0, -1))
    }
  }

  return (
    <div className="dkf-tag-input-wrap">
      <InputShell
        ref={anchorRef}
        baseClass="dkf-tag-input"
        size={size}
        invalid={fieldCtrl.invalid}
        disabled={isDisabled}
        shakeParity={shakeParity}
        testId={testId}
        onClick={e => {
          if (!isDisabled && e.target === e.currentTarget) {
            inputRef.current?.focus()
          }
        }}
      >
        {tags.map((tag, idx) => (
          <span
            key={`${tag}-${idx}`}
            className="dkf-tag-input__chip"
            data-fresh={freshTags.includes(tag) ? 'true' : undefined}
          >
            <Tag
              duplicate={duplicateTag === tag}
              editable={editableTags && !isDisabled}
              onEditCommit={
                editableTags
                  ? nextVal => {
                      if (tags.includes(nextVal) && nextVal !== tag) {
                        flashDuplicate(nextVal)
                        return
                      }
                      onTagsChange(tags.map((t, i) => (i === idx ? nextVal : t)))
                    }
                  : undefined
              }
              removable={!isDisabled}
              removeLabel={`${removeTagLabel ?? messages.removeTag} ${tag}`}
              onRemove={() => onTagsChange(tags.filter((_, i) => i !== idx))}
            >
              {tag}
            </Tag>
          </span>
        ))}
        {tags.length < maxTags ? (
          <input
            ref={node => {
              inputRef.current = node
              fieldCtrl.bindFocusTarget(node)
            }}
            id={fieldCtrl.id}
            type="text"
            value={draft}
            disabled={isDisabled}
            required={fieldCtrl.required && tags.length === 0 ? true : undefined}
            placeholder={tags.length === 0 ? (placeholder ?? messages.tagPlaceholder) : ''}
            aria-label={resolvedAriaLabel}
            aria-invalid={fieldCtrl.invalid || undefined}
            aria-required={fieldCtrl.required || undefined}
            aria-describedby={fieldCtrl.ariaDescribedBy}
            data-testid={`${testId}-entry`}
            className="dkf-tag-input__entry"
            onFocus={() => {
              setFocused(true)
              setSuggestionsDismissed(false)
            }}
            onChange={e => {
              setDraft(e.target.value)
              setSuggestionsDismissed(false)
            }}
            onPaste={handlePaste}
            onCompositionEnd={ime.onCompositionEnd}
            onKeyDown={handleKeyDown}
            onBlur={() => {
              setFocused(false)
              if (draft.trim()) commitBatch([draft])
            }}
          />
        ) : null}
      </InputShell>

      <BasePopover.Root
        open={showSuggestions}
        modal={false}
        onOpenChange={next => {
          if (!next) setSuggestionsDismissed(true)
        }}
        onOpenChangeComplete={next => {
          if (!next) clearRetainedSuggestions()
        }}
      >
        <BasePopover.Portal>
          <BasePopover.Positioner
            anchor={anchorRef}
            side="bottom"
            align="start"
            sideOffset={6}
            collisionPadding={16}
            style={{ zIndex: 'var(--dkf-z-popover)' }}
          >
            <BasePopover.Popup
              initialFocus={false}
              finalFocus={false}
              role="listbox"
              aria-label={messages.addTag}
              data-testid={`${testId}-suggestions`}
              className="dkf-acrylic dkf-acrylic--radius-md dkf-select-popup"
            >
              <ScrollArea maxHeight={256}>
                <div style={{ display: 'flex', flexDirection: 'column', gap: '2px' }}>
                  {renderedSuggestions.map((item, idx) => (
                    <button
                      {...rippleProps({ tone: 'tinted' })}
                      key={item}
                      type="button"
                      role="option"
                      aria-selected={idx === activeSuggestionIdx}
                      data-highlighted={idx === activeSuggestionIdx ? '' : undefined}
                      data-testid={`${testId}-suggest-${item}`}
                      className="dkf-option-item"
                      onMouseDown={e => {
                        // Keep input focused while committing suggestion
                        e.preventDefault()
                        commitBatch([item])
                      }}
                    >
                      <span className="dkf-option-item__lead" style={{ gap: '7px' }}>
                        <Plus size={13} style={{ color: 'var(--dkf-accent-text)' }} />
                        <span className="dkf-option-item__label">{item}</span>
                      </span>
                    </button>
                  ))}
                </div>
              </ScrollArea>
            </BasePopover.Popup>
          </BasePopover.Positioner>
        </BasePopover.Portal>
      </BasePopover.Root>
    </div>
  )
}
