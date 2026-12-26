import { FileUp, Image as ImageIcon, RefreshCw, X } from 'lucide-react'
import { useEffect, useRef, useState, type DragEvent } from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import { useDesignSystemMessages, useFieldControl, useValidationShake } from '../control-contract.ts'

export interface FileDropzoneProps {
  readonly id?: string
  readonly accept?: string
  readonly multiple?: boolean
  readonly maxSizeBytes?: number
  readonly hintText?: string
  readonly subHintText?: string
  readonly rechooseLabel?: string
  readonly removeLabel?: string
  readonly previewSrc?: string | null
  readonly fileName?: string | null
  readonly invalid?: boolean
  readonly shakeTrigger?: number
  readonly disabled?: boolean
  readonly required?: boolean
  readonly testId?: string
  readonly onFilesSelected?: (files: File[]) => void
  readonly onValidationError?: (reason: string) => void
  readonly onClear?: () => void
}

interface LocalPickedItem {
  readonly name: string
  readonly previewUrl: string | null
}

/**
 * Borderless recessed file & cover dropzone inspired by KIRAKIRA `FilePicker.vue`:
 * - Integrated with `<Field>`, O(1) delegated ripples, damped headshake on validation error,
 *   and standard `xs` SoftIconButton preview actions.
 */
export function FileDropzone({
  id: propId,
  accept = 'image/*',
  multiple = false,
  maxSizeBytes,
  hintText,
  subHintText,
  rechooseLabel,
  removeLabel,
  previewSrc: controlledPreview,
  fileName: controlledName,
  invalid: propInvalid,
  shakeTrigger = 0,
  disabled: propDisabled,
  required: propRequired,
  testId = 'file-dropzone',
  onFilesSelected,
  onValidationError,
  onClear,
}: FileDropzoneProps) {
  const messages = useDesignSystemMessages()
  const [sizeError, setSizeError] = useState<string | null>(null)
  const fieldCtrl = useFieldControl({
    id: propId,
    invalid: propInvalid || Boolean(sizeError),
    disabled: propDisabled,
    required: propRequired,
  })
  const { bindFocusTarget } = fieldCtrl
  const { shakeParity, triggerShake } = useValidationShake(shakeTrigger)
  const hostRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const rechooseBtnRef = useRef<HTMLButtonElement>(null)
  const [dragover, setDragover] = useState(false)
  const [localItems, setLocalItems] = useState<readonly LocalPickedItem[]>([])

  const hasControlled = Boolean(controlledName || controlledPreview)
  const isPicked = hasControlled || localItems.length > 0
  const isDisabled = fieldCtrl.disabled

  useEffect(() => {
    bindFocusTarget(isPicked ? rechooseBtnRef.current : hostRef.current)
  }, [bindFocusTarget, isPicked])

  useEffect(() => {
    return () => {
      for (const item of localItems) {
        if (item.previewUrl?.startsWith('blob:')) {
          URL.revokeObjectURL(item.previewUrl)
        }
      }
    }
  }, [localItems])

  const revokeItems = (items: readonly LocalPickedItem[]) => {
    for (const item of items) {
      if (item.previewUrl?.startsWith('blob:')) {
        URL.revokeObjectURL(item.previewUrl)
      }
    }
  }

  const acceptFiles = (list: FileList | null | undefined) => {
    if (!list || list.length === 0) return
    const files = multiple ? Array.from(list) : [list[0]!].filter(Boolean)
    if (files.length === 0) return

    if (typeof maxSizeBytes === 'number' && maxSizeBytes > 0) {
      const oversized = files.find(f => f.size > maxSizeBytes)
      if (oversized) {
        setSizeError(messages.fileTooLarge)
        triggerShake()
        onValidationError?.(messages.fileTooLarge)
        return
      }
    }

    setSizeError(null)
    const nextItems: LocalPickedItem[] = files.map(file => ({
      name: file.name,
      previewUrl:
        file.type.startsWith('image/') && typeof URL.createObjectURL === 'function'
          ? URL.createObjectURL(file)
          : null,
    }))

    setLocalItems(prev => {
      revokeItems(prev)
      return nextItems
    })
    onFilesSelected?.(files)
  }

  const handleClear = () => {
    setSizeError(null)
    setLocalItems(prev => {
      revokeItems(prev)
      return []
    })
    if (inputRef.current) inputRef.current.value = ''
    onClear?.()
  }

  const handleDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault()
    event.stopPropagation()
    setDragover(false)
    if (isDisabled) return
    acceptFiles(event.dataTransfer?.files)
  }

  const displayItems: readonly LocalPickedItem[] = hasControlled
    ? [{ name: controlledName ?? messages.selectedFileLabel, previewUrl: controlledPreview ?? null }]
    : localItems

  return (
    <div
      {...rippleProps({ disabled: isDisabled || isPicked, tone: 'tinted' })}
      ref={hostRef}
      id={!isPicked ? fieldCtrl.id : undefined}
      role={isPicked ? undefined : 'button'}
      tabIndex={isPicked || isDisabled ? undefined : 0}
      aria-invalid={fieldCtrl.invalid || undefined}
      aria-required={fieldCtrl.required || undefined}
      aria-describedby={fieldCtrl.ariaDescribedBy}
      data-testid={testId}
      data-dragover={dragover ? 'true' : undefined}
      data-picked={isPicked ? 'true' : undefined}
      data-invalid={fieldCtrl.invalid ? 'true' : undefined}
      data-disabled={isDisabled ? 'true' : undefined}
      data-dkf-shake={shakeParity}
      className="dkf-dropzone"
      style={isDisabled ? { opacity: 0.52, pointerEvents: 'none' } : undefined}
      onClick={() => {
        if (!isPicked && !isDisabled) inputRef.current?.click()
      }}
      onKeyDown={e => {
        if (!isPicked && !isDisabled && (e.key === 'Enter' || e.key === ' ')) {
          e.preventDefault()
          inputRef.current?.click()
        }
      }}
      onDragOver={e => {
        e.preventDefault()
        if (!isDisabled) setDragover(true)
      }}
      onDragLeave={e => {
        e.preventDefault()
        setDragover(false)
      }}
      onDrop={handleDrop}
    >
      <input
        ref={inputRef}
        hidden
        type="file"
        accept={accept}
        multiple={multiple}
        disabled={isDisabled}
        required={fieldCtrl.required || undefined}
        onChange={e => acceptFiles(e.target.files)}
      />

      {!isPicked ? (
        <>
          <span
            aria-hidden="true"
            style={{
              width: '38px',
              height: '38px',
              borderRadius: '12px',
              display: 'grid',
              placeItems: 'center',
              backgroundColor: 'var(--dkf-accent-soft)',
              color: 'var(--dkf-accent-text)',
            }}
          >
            <FileUp size={19} />
          </span>
          <div style={{ fontSize: '13.5px', fontWeight: 600, color: 'var(--dkf-text-1)' }}>
            {hintText ?? messages.dropFileHint}
          </div>
          {sizeError ? (
            <div style={{ fontSize: '12px', fontWeight: 600, color: 'var(--dkf-danger-text)' }}>
              {sizeError}
            </div>
          ) : subHintText ? (
            <div style={{ fontSize: '12px', color: 'var(--dkf-text-3)' }}>{subHintText}</div>
          ) : null}
        </>
      ) : (
        <div className="dkf-dropzone__preview">
          <div className="dkf-dropzone__toolbar">
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: '7px', minWidth: 0 }}>
              <ImageIcon size={15} style={{ color: 'var(--dkf-accent-text)', flexShrink: 0 }} />
              <span style={{ overflow: 'clip', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                {displayItems.length > 1
                  ? `${displayItems[0]?.name} (+${displayItems.length - 1})`
                  : (displayItems[0]?.name ?? messages.selectedFileLabel)}
              </span>
            </span>
            <span style={{ display: 'inline-flex', gap: '2px', flexShrink: 0 }}>
              <SoftIconButton
                ref={rechooseBtnRef}
                id={fieldCtrl.id}
                size="xs"
                label={rechooseLabel ?? messages.rechooseFile}
                onClick={() => inputRef.current?.click()}
              >
                <RefreshCw size={13} />
              </SoftIconButton>
              <SoftIconButton
                size="xs"
                label={removeLabel ?? messages.removeFile}
                onClick={handleClear}
              >
                <X size={14} />
              </SoftIconButton>
            </span>
          </div>
          {displayItems.some(i => i.previewUrl) ? (
            displayItems.length > 1 ? (
              <div className="dkf-dropzone__grid">
                {displayItems.map((item, idx) =>
                  item.previewUrl ? (
                    <img
                      key={`${item.name}-${idx}`}
                      src={item.previewUrl}
                      alt={item.name}
                      className="dkf-dropzone__grid-img"
                    />
                  ) : null,
                )}
              </div>
            ) : displayItems[0]?.previewUrl ? (
              <img
                src={displayItems[0].previewUrl}
                alt={displayItems[0].name}
                className="dkf-dropzone__img"
              />
            ) : null
          ) : null}
        </div>
      )}
      <span className="dkf-field__stripe" aria-hidden="true" />
    </div>
  )
}
