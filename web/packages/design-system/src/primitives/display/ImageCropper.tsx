import { Check, RefreshCcw, RotateCw } from 'lucide-react'
import {
  useCallback,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
  type WheelEvent,
} from 'react'
import { Button } from '../actions/Button.tsx'
import { SoftIconButton } from '../actions/SoftIconButton.tsx'
import {
  useDesignSystemMessages,
  usePointerDragCapture,
} from '../control-contract.ts'
import { Segmented } from '../navigation/Segmented.tsx'
import { Slider } from '../selection/Slider.tsx'

export type CropAspectPresetId = '1:1' | '16:9' | '3:1' | 'free'

export interface CropNormalizedRect {
  /** Normalized `[0, 1]` left offset within stage */
  readonly x: number
  /** Normalized `[0, 1]` top offset within stage */
  readonly y: number
  /** Normalized `(0, 1]` width within stage */
  readonly width: number
  /** Normalized `(0, 1]` height within stage */
  readonly height: number
}

export interface ImageCropResult {
  readonly aspectPreset: CropAspectPresetId
  readonly cropRect: CropNormalizedRect
  readonly zoom: number
  readonly rotationDeg: number
  readonly circular: boolean
  readonly previewDataUrl: string | null
  readonly blob: Blob | null
}

export interface ImageCropperProps {
  /** Optional external image URL/Blob URL; when omitted, renders a clean sample anime scene artwork. */
  readonly src?: string | null
  readonly children?: ReactNode
  readonly defaultAspectPreset?: CropAspectPresetId
  readonly circularMask?: boolean
  readonly showControls?: boolean
  readonly onCropChange?: (rect: CropNormalizedRect) => void
  readonly onCropConfirm?: (result: ImageCropResult) => void
  readonly testId?: string
}

type HandleDirection = 'move' | 'nw' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w'

const HANDLE_DIRS: readonly Exclude<HandleDirection, 'move'>[] = [
  'nw',
  'n',
  'ne',
  'e',
  'se',
  's',
  'sw',
  'w',
]

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v))
}

function defaultRectForPreset(preset: CropAspectPresetId, stageAspect = 16 / 9): CropNormalizedRect {
  if (preset === '1:1') {
    const h = 0.72
    const w = clamp(h / stageAspect, 0.24, 0.78)
    return { x: (1 - w) / 2, y: (1 - h) / 2, width: w, height: h }
  }
  if (preset === '3:1') {
    const w = 0.84
    const h = clamp((w * stageAspect) / 3, 0.24, 0.56)
    return { x: (1 - w) / 2, y: (1 - h) / 2, width: w, height: h }
  }
  if (preset === '16:9') {
    const w = 0.76
    const h = clamp((w * stageAspect) / (16 / 9), 0.3, 0.76)
    return { x: (1 - w) / 2, y: (1 - h) / 2, width: w, height: h }
  }
  return { x: 0.14, y: 0.14, width: 0.72, height: 0.72 }
}

/**
 * KIRAKIRA `/dev/components` item #96-inspired interactive ImageCropper:
 * - Pure CSS checkerboard backdrop (zero PaintWorklet `data:video/mp2t` MIME errors!).
 * - 8 circular sakura-accent resize handles with white inner rings & rule-of-thirds composition grid.
 * - Supports `1:1` (avatar), `16:9` (video cover), `3:1` (profile banner), and `free` aspect presets,
 *   wheel/slider zoom (`1x–3x`), `90°` rotation, keyboard arrow nudging, and `<canvas>` export.
 */
export function ImageCropper({
  src,
  children,
  defaultAspectPreset = '16:9',
  circularMask = false,
  showControls = true,
  onCropChange,
  onCropConfirm,
  testId = 'image-cropper',
}: ImageCropperProps) {
  const messages = useDesignSystemMessages()
  const stageRef = useRef<HTMLDivElement>(null)
  const imgRef = useRef<HTMLImageElement>(null)

  const [preset, setPreset] = useState<CropAspectPresetId>(defaultAspectPreset)
  const [rect, setRect] = useState<CropNormalizedRect>(() => defaultRectForPreset(defaultAspectPreset))
  const [zoom, setZoom] = useState(100)
  const [rotation, setRotation] = useState(0)

  const dragRef = useRef<{
    dir: HandleDirection
    startX: number
    startY: number
    stageW: number
    stageH: number
    startRect: CropNormalizedRect
  } | null>(null)

  const targetRatio = useMemo<number | null>(() => {
    if (preset === '1:1') return 1
    if (preset === '16:9') return 16 / 9
    if (preset === '3:1') return 3
    return null
  }, [preset])

  const commitRect = useCallback(
    (next: CropNormalizedRect) => {
      setRect(next)
      onCropChange?.(next)
    },
    [onCropChange],
  )

  const handleSelectPreset = (next: CropAspectPresetId) => {
    setPreset(next)
    const box = stageRef.current?.getBoundingClientRect()
    const stageAspect = box && box.height > 0 ? box.width / box.height : 16 / 9
    commitRect(defaultRectForPreset(next, stageAspect))
  }

  const dragCapture = usePointerDragCapture(() => {
    dragRef.current = null
  })

  const startDrag = (dir: HandleDirection) => (e: ReactPointerEvent<HTMLElement>) => {
    if (e.button !== 0 && e.pointerType === 'mouse') return
    e.preventDefault()
    e.stopPropagation()
    const stage = stageRef.current
    if (!stage) return
    const box = stage.getBoundingClientRect()
    if (box.width <= 0 || box.height <= 0) return
    dragCapture.acquire(e.currentTarget, e.pointerId)
    dragRef.current = {
      dir,
      startX: e.clientX,
      startY: e.clientY,
      stageW: box.width,
      stageH: box.height,
      startRect: rect,
    }
  }

  const handlePointerMove = (e: ReactPointerEvent<HTMLElement>) => {
    const d = dragRef.current
    if (!d) return
    const dx = (e.clientX - d.startX) / d.stageW
    const dy = (e.clientY - d.startY) / d.stageH
    const s = d.startRect
    const minSize = 0.16

    if (d.dir === 'move') {
      commitRect({
        ...s,
        x: clamp(s.x + dx, 0, 1 - s.width),
        y: clamp(s.y + dy, 0, 1 - s.height),
      })
      return
    }

    let left = s.x
    let top = s.y
    let right = s.x + s.width
    let bottom = s.y + s.height

    if (d.dir.includes('w')) left = clamp(s.x + dx, 0, right - minSize)
    if (d.dir.includes('e')) right = clamp(s.x + s.width + dx, left + minSize, 1)
    if (d.dir.includes('n')) top = clamp(s.y + dy, 0, bottom - minSize)
    if (d.dir.includes('s')) bottom = clamp(s.y + s.height + dy, top + minSize, 1)

    let width = right - left
    let height = bottom - top

    if (targetRatio !== null && d.stageH > 0) {
      const stageAspect = d.stageW / d.stageH
      const normRatio = targetRatio / stageAspect // desired width / height in normalized [0..1] coords
      if (d.dir === 'n' || d.dir === 's') {
        width = clamp(height * normRatio, minSize, 1 - left)
        height = width / normRatio
      } else {
        height = clamp(width / normRatio, minSize, 1 - top)
        width = height * normRatio
      }
      if (d.dir.includes('w')) left = clamp(right - width, 0, 1 - width)
      if (d.dir.includes('n')) top = clamp(bottom - height, 0, 1 - height)
    }

    commitRect({
      x: clamp(left, 0, 1 - width),
      y: clamp(top, 0, 1 - height),
      width: clamp(width, minSize, 1),
      height: clamp(height, minSize, 1),
    })
  }

  const endDrag = (e?: ReactPointerEvent<HTMLElement>) => {
    if (e) {
      dragCapture.release(e.currentTarget, e.pointerId)
    } else {
      dragCapture.release()
    }
    dragRef.current = null
  }

  const handleBoxKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 0.05 : 0.02
    if (e.key === 'ArrowLeft') {
      e.preventDefault()
      commitRect({ ...rect, x: clamp(rect.x - step, 0, 1 - rect.width) })
    } else if (e.key === 'ArrowRight') {
      e.preventDefault()
      commitRect({ ...rect, x: clamp(rect.x + step, 0, 1 - rect.width) })
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      commitRect({ ...rect, y: clamp(rect.y - step, 0, 1 - rect.height) })
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      commitRect({ ...rect, y: clamp(rect.y + step, 0, 1 - rect.height) })
    }
  }

  const handleWheel = (e: WheelEvent<HTMLDivElement>) => {
    e.preventDefault()
    setZoom(prev => clamp(prev + (e.deltaY < 0 ? 10 : -10), 100, 300))
  }

  const exportCroppedPreview = async () => {
    const isCircle = circularMask || preset === '1:1'
    let previewDataUrl: string | null = null
    let blob: Blob | null = null

    if (typeof document !== 'undefined') {
      try {
        const outW = preset === '1:1' ? 320 : preset === '3:1' ? 600 : 480
        const outH = preset === '1:1' ? 320 : preset === '3:1' ? 200 : 270
        const canvas = document.createElement('canvas')
        canvas.width = outW
        canvas.height = outH
        const ctx = canvas.getContext('2d')
        if (ctx) {
          ctx.save()
          if (isCircle && circularMask) {
            ctx.beginPath()
            ctx.arc(outW / 2, outH / 2, Math.min(outW, outH) / 2, 0, Math.PI * 2)
            ctx.clip()
          }
          if (imgRef.current && imgRef.current.complete && imgRef.current.naturalWidth > 0) {
            const nw = imgRef.current.naturalWidth
            const nh = imgRef.current.naturalHeight
            ctx.translate(outW / 2, outH / 2)
            ctx.rotate((rotation * Math.PI) / 180)
            ctx.scale(zoom / 100, zoom / 100)
            ctx.drawImage(
              imgRef.current,
              rect.x * nw,
              rect.y * nh,
              rect.width * nw,
              rect.height * nh,
              -outW / 2,
              -outH / 2,
              outW,
              outH,
            )
          } else {
            // Deterministic procedural vector preview fallback when cropping synthetic SVG scenes
            const grad = ctx.createLinearGradient(0, 0, outW, outH)
            grad.addColorStop(0, '#ffd6e4')
            grad.addColorStop(0.5, '#f06e8e')
            grad.addColorStop(1, '#7aa7f7')
            ctx.fillStyle = grad
            ctx.fillRect(0, 0, outW, outH)
            ctx.fillStyle = 'rgba(255, 255, 255, 0.88)'
            ctx.font = '700 18px sans-serif'
            ctx.fillText(`${preset} · ${zoom}% · ${rotation}°`, 18, outH - 20)
          }
          ctx.restore()
          previewDataUrl = canvas.toDataURL('image/png')
          if (typeof canvas.toBlob === 'function') {
            blob = await new Promise<Blob | null>(resolve => canvas.toBlob(b => resolve(b), 'image/png'))
          }
        }
      } catch {
        // Canvas taint or headless test environment without 2D context
      }
    }

    onCropConfirm?.({
      aspectPreset: preset,
      cropRect: rect,
      zoom: zoom / 100,
      rotationDeg: rotation,
      circular: circularMask,
      previewDataUrl,
      blob,
    })
  }

  return (
    <div className="dkf-cropper" data-testid={testId}>
      <div
        ref={stageRef}
        data-testid={`${testId}-stage`}
        className="dkf-cropper__stage"
        onWheel={handleWheel}
      >
        <div
          className="dkf-cropper__art"
          style={{
            transform: `scale(${(zoom / 100).toFixed(2)}) rotate(${rotation}deg)`,
          }}
        >
          {src ? (
            <img ref={imgRef} src={src} alt={messages.cropSourceAlt} className="dkf-cropper__img" />
          ) : (
            children
          )}
        </div>

        <div
          role="application"
          tabIndex={0}
          aria-label={messages.cropBoxLabel}
          data-testid={`${testId}-box`}
          data-circular={circularMask && preset === '1:1' ? 'true' : undefined}
          className="dkf-cropper__box"
          style={{
            left: `${(rect.x * 100).toFixed(2)}%`,
            top: `${(rect.y * 100).toFixed(2)}%`,
            width: `${(rect.width * 100).toFixed(2)}%`,
            height: `${(rect.height * 100).toFixed(2)}%`,
          }}
          onPointerDown={startDrag('move')}
          onPointerMove={handlePointerMove}
          onPointerUp={endDrag}
          onPointerCancel={endDrag}
          onLostPointerCapture={endDrag}
          onKeyDown={handleBoxKeyDown}
        >
          <span aria-hidden="true" className="dkf-cropper__grid-v1" />
          <span aria-hidden="true" className="dkf-cropper__grid-v2" />
          <span aria-hidden="true" className="dkf-cropper__grid-h1" />
          <span aria-hidden="true" className="dkf-cropper__grid-h2" />

          {HANDLE_DIRS.map(dir => (
            <span
              key={dir}
              data-dir={dir}
              data-testid={`${testId}-handle-${dir}`}
              className={`dkf-cropper__handle dkf-cropper__handle--${dir}`}
              onPointerDown={startDrag(dir)}
              onPointerMove={handlePointerMove}
              onPointerUp={endDrag}
              onPointerCancel={endDrag}
              onLostPointerCapture={endDrag}
            />
          ))}
        </div>
      </div>

      {showControls ? (
        <div className="dkf-cropper__toolbar">
          <Segmented
            variant="soft"
            size="sm"
            ariaLabel={messages.cropAspectLabel}
            value={preset}
            onValueChange={handleSelectPreset}
            testId={`${testId}-aspect`}
            options={[
              { id: '1:1', label: messages.cropAspectAvatar },
              { id: '16:9', label: messages.cropAspectCover },
              { id: '3:1', label: messages.cropAspectBanner },
              { id: 'free', label: messages.cropAspectFree },
            ]}
          />

          <div style={{ flex: '1 1 140px', minWidth: '120px', maxWidth: '210px' }}>
            <Slider
              value={zoom}
              min={100}
              max={300}
              step={5}
              resetValue={100}
              formatValue={v => `${v}%`}
              ariaLabel={messages.cropZoomLabel}
              testId={`${testId}-zoom`}
              onValueChange={setZoom}
            />
          </div>

          <div style={{ display: 'inline-flex', alignItems: 'center', gap: '6px' }}>
            <SoftIconButton
              size="sm"
              label={messages.cropRotate}
              data-testid={`${testId}-rotate`}
              onClick={() => setRotation(prev => (prev + 90) % 360)}
            >
              <RotateCw size={15} />
            </SoftIconButton>
            <SoftIconButton
              size="sm"
              label={messages.cropReset}
              data-testid={`${testId}-reset`}
              onClick={() => {
                setZoom(100)
                setRotation(0)
                handleSelectPreset(defaultAspectPreset)
              }}
            >
              <RefreshCcw size={15} />
            </SoftIconButton>
            {onCropConfirm ? (
              <Button
                size="sm"
                variant="primary"
                shape="capsule"
                leadingIcon={<Check size={14} />}
                testId={`${testId}-confirm`}
                onClick={() => {
                  void exportCroppedPreview()
                }}
              >
                {messages.cropConfirm}
              </Button>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  )
}
