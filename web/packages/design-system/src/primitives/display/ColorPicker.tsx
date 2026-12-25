import {
  useEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react'
import { rippleProps } from '../../motion/ripple.ts'
import {
  PRESET_THEME_PALETTES,
  formatHexWithAlpha,
  hexToHsv,
  hexToRgbBytes,
  hexWithAlpha,
  hslToHsv,
  hsvToHex,
  hsvToHsl,
  parseHexWithAlpha,
  rgbBytesToHex,
  type HsvColor,
} from '../../tokens/palette.ts'
import {
  useDesignSystemMessages,
  usePointerDragCapture,
} from '../control-contract.ts'
import { NumberField } from '../forms/NumberField.tsx'
import { TextField } from '../forms/TextField.tsx'
import { Segmented } from '../navigation/Segmented.tsx'

export type ColorPickerModel = 'hsb' | 'hsl' | 'rgb'

export interface ColorPickerProps {
  readonly value: string
  readonly onValueChange: (hex: string) => void
  /**
   * Fired on discrete commit points (`pointerup`, keyboard release, preset click, channel edit,
   * or HEX blur/Enter) so callers can persist preferences without writing storage on every drag frame.
   */
  readonly onValueCommit?: (hex: string) => void
  readonly defaultModel?: ColorPickerModel
  readonly enableAlpha?: boolean
  readonly showPresets?: boolean
  readonly showChannels?: boolean
  readonly hexPlaceholder?: string
  readonly testId?: string
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v))
}

function clamp01(v: number): number {
  return clamp(v, 0, 1)
}

/**
 * KIRAKIRA-Cerasus-inspired multi-space 2D optical ColorPicker (`HSB | HSL | RGB`):
 * - Interactive Saturation/Brightness spectrum plane with glowing dual-ring thumb & full 2D keyboard control.
 * - `Segmented` color-space switcher (`HSB / HSL / RGB`) + 3 synchronized numeric channel inputs (`NumberField`).
 * - Rainbow Hue slider rail + optional checkerboard Alpha rail (both with full keyboard arrow/Home/End support).
 * - Optional 7 character palette quick-pick dots + `#` HEX TextField with 3-digit shorthand normalization.
 * - Separates live `onValueChange` preview from `onValueCommit` persistence, and uses zero `<input type="color">`.
 */
export function ColorPicker({
  value,
  onValueChange,
  onValueCommit,
  defaultModel = 'hsb',
  enableAlpha = false,
  showPresets = false,
  showChannels = true,
  hexPlaceholder = 'F06E8E',
  testId = 'dkf-color-picker',
}: ColorPickerProps) {
  const messages = useDesignSystemMessages()
  const parsed = parseHexWithAlpha(value)
  const [model, setModel] = useState<ColorPickerModel>(defaultModel)
  const [hsv, setHsv] = useState<HsvColor>(() => hexToHsv(parsed.hex))
  const [alpha, setAlpha] = useState<number>(() => (enableAlpha ? parsed.alpha : 1))
  const [hexDraft, setHexDraft] = useState<string>(() =>
    (enableAlpha ? formatHexWithAlpha(parsed.hex, parsed.alpha) : parsed.hex).slice(1).toUpperCase(),
  )

  const planeRef = useRef<HTMLDivElement>(null)
  const hueRef = useRef<HTMLDivElement>(null)
  const alphaRef = useRef<HTMLDivElement>(null)
  const latestOutRef = useRef<string>(
    enableAlpha ? formatHexWithAlpha(parsed.hex, parsed.alpha) : parsed.hex,
  )
  const internalEmitRef = useRef<string>(latestOutRef.current)
  const dragCapture = usePointerDragCapture(() => {
    onValueCommit?.(latestOutRef.current)
  })

  useEffect(() => {
    const incoming = enableAlpha ? formatHexWithAlpha(parsed.hex, parsed.alpha) : parsed.hex
    if (incoming !== internalEmitRef.current) {
      internalEmitRef.current = incoming
      latestOutRef.current = incoming
      setHsv(hexToHsv(parsed.hex))
      setAlpha(enableAlpha ? parsed.alpha : 1)
      setHexDraft(incoming.slice(1).toUpperCase())
    }
  }, [enableAlpha, parsed.alpha, parsed.hex])

  const emitColor = (nextHsv: HsvColor, nextAlpha: number, shouldCommit: boolean) => {
    setHsv(nextHsv)
    setAlpha(nextAlpha)
    const baseHex = hsvToHex(nextHsv)
    const out = enableAlpha ? formatHexWithAlpha(baseHex, nextAlpha) : baseHex
    internalEmitRef.current = out
    latestOutRef.current = out
    setHexDraft(out.slice(1).toUpperCase())
    onValueChange(out)
    if (shouldCommit) {
      onValueCommit?.(out)
    }
  }

  const updateFromPlaneEvent = (clientX: number, clientY: number, commit = false) => {
    const el = planeRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) return
    const s = clamp01((clientX - rect.left) / rect.width)
    const v = clamp01(1 - (clientY - rect.top) / rect.height)
    emitColor({ h: hsv.h, s, v }, alpha, commit)
  }

  const updateFromHueEvent = (clientX: number, commit = false) => {
    const el = hueRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0) return
    const ratio = clamp01((clientX - rect.left) / rect.width)
    emitColor({ h: Math.min(359.9, ratio * 360), s: hsv.s, v: hsv.v }, alpha, commit)
  }

  const updateFromAlphaEvent = (clientX: number, commit = false) => {
    const el = alphaRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0) return
    const nextAlpha = Math.round(clamp01((clientX - rect.left) / rect.width) * 100) / 100
    emitColor(hsv, nextAlpha, commit)
  }

  const handlePlaneKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 0.1 : 0.02
    if (e.key === 'ArrowRight') {
      e.preventDefault()
      emitColor({ ...hsv, s: clamp01(hsv.s + step) }, alpha, true)
    } else if (e.key === 'ArrowLeft') {
      e.preventDefault()
      emitColor({ ...hsv, s: clamp01(hsv.s - step) }, alpha, true)
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      emitColor({ ...hsv, v: clamp01(hsv.v + step) }, alpha, true)
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      emitColor({ ...hsv, v: clamp01(hsv.v - step) }, alpha, true)
    }
  }

  const handleHueKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 15 : 3
    if (e.key === 'ArrowRight' || e.key === 'ArrowUp') {
      e.preventDefault()
      emitColor({ ...hsv, h: (hsv.h + step) % 360 }, alpha, true)
    } else if (e.key === 'ArrowLeft' || e.key === 'ArrowDown') {
      e.preventDefault()
      emitColor({ ...hsv, h: (hsv.h - step + 360) % 360 }, alpha, true)
    } else if (e.key === 'Home') {
      e.preventDefault()
      emitColor({ ...hsv, h: 0 }, alpha, true)
    } else if (e.key === 'End') {
      e.preventDefault()
      emitColor({ ...hsv, h: 359 }, alpha, true)
    }
  }

  const handleAlphaKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.shiftKey ? 0.1 : 0.02
    if (e.key === 'ArrowRight' || e.key === 'ArrowUp') {
      e.preventDefault()
      emitColor(hsv, Math.round(clamp01(alpha + step) * 100) / 100, true)
    } else if (e.key === 'ArrowLeft' || e.key === 'ArrowDown') {
      e.preventDefault()
      emitColor(hsv, Math.round(clamp01(alpha - step) * 100) / 100, true)
    } else if (e.key === 'Home') {
      e.preventDefault()
      emitColor(hsv, 0, true)
    } else if (e.key === 'End') {
      e.preventDefault()
      emitColor(hsv, 1, true)
    }
  }

  const pureHueHex = hsvToHex({ h: hsv.h, s: 1, v: 1 })
  const activeHex = hsvToHex(hsv)
  const activeRgba = hexWithAlpha(activeHex, enableAlpha ? alpha : 1)
  const maxHexChars = enableAlpha ? 8 : 6

  const activeRgb = hexToRgbBytes(activeHex)
  const activeHsl = hsvToHsl(hsv)

  const commitHexDraft = () => {
    const cleaned = hexDraft.trim().toLowerCase()
    if (
      cleaned.length === 3 ||
      (enableAlpha && cleaned.length === 4) ||
      cleaned.length === 6 ||
      (enableAlpha && cleaned.length === 8)
    ) {
      const p = parseHexWithAlpha(`#${cleaned}`)
      const nextAlpha = enableAlpha ? p.alpha : 1
      emitColor(hexToHsv(p.hex), nextAlpha, true)
    } else {
      setHexDraft(latestOutRef.current.slice(1).toUpperCase())
    }
  }

  return (
    <div className="dkf-color-picker" data-testid={testId}>
      <div
        ref={planeRef}
        role="slider"
        tabIndex={0}
        aria-label={messages.colorPlaneLabel}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(hsv.s * 100)}
        aria-valuetext={`${activeHex} (S ${Math.round(hsv.s * 100)}%, B ${Math.round(hsv.v * 100)}%)`}
        data-testid="color-picker-plane"
        className="dkf-color-picker__plane"
        style={{ backgroundColor: pureHueHex }}
        onPointerDown={(event: ReactPointerEvent<HTMLDivElement>) => {
          event.preventDefault()
          dragCapture.acquire(event.currentTarget, event.pointerId)
          updateFromPlaneEvent(event.clientX, event.clientY, false)
        }}
        onPointerMove={(event: ReactPointerEvent<HTMLDivElement>) => {
          if (!dragCapture.isCaptured(event.currentTarget, event.pointerId)) return
          updateFromPlaneEvent(event.clientX, event.clientY, false)
        }}
        onPointerUp={(event: ReactPointerEvent<HTMLDivElement>) => {
          dragCapture.release(event.currentTarget, event.pointerId)
          onValueCommit?.(latestOutRef.current)
        }}
        onPointerCancel={(event: ReactPointerEvent<HTMLDivElement>) => {
          dragCapture.release(event.currentTarget, event.pointerId)
          onValueCommit?.(latestOutRef.current)
        }}
        onLostPointerCapture={(event: ReactPointerEvent<HTMLDivElement>) => {
          if (!dragCapture.isCaptured(event.currentTarget, event.pointerId)) return
          dragCapture.release(event.currentTarget, event.pointerId)
          onValueCommit?.(latestOutRef.current)
        }}
        onKeyDown={handlePlaneKeyDown}
      >
        <span className="dkf-color-picker__plane-surface" aria-hidden="true">
          <span className="dkf-color-picker__plane-white" />
          <span className="dkf-color-picker__plane-black" />
        </span>
        <div
          className="dkf-color-picker__thumb"
          style={{
            left: `${hsv.s * 100}%`,
            top: `${(1 - hsv.v) * 100}%`,
          }}
        >
          <span className="dkf-color-picker__thumb-inner" style={{ backgroundColor: activeHex }} />
        </div>
      </div>

      <div
        ref={hueRef}
        role="slider"
        tabIndex={0}
        aria-label={messages.colorHueLabel}
        aria-valuemin={0}
        aria-valuemax={360}
        aria-valuenow={Math.round(hsv.h)}
        data-testid="color-picker-hue"
        className="dkf-color-picker__hue-rail"
        onPointerDown={(event: ReactPointerEvent<HTMLDivElement>) => {
          event.preventDefault()
          dragCapture.acquire(event.currentTarget, event.pointerId)
          updateFromHueEvent(event.clientX, false)
        }}
        onPointerMove={(event: ReactPointerEvent<HTMLDivElement>) => {
          if (!dragCapture.isCaptured(event.currentTarget, event.pointerId)) return
          updateFromHueEvent(event.clientX, false)
        }}
        onPointerUp={(event: ReactPointerEvent<HTMLDivElement>) => {
          dragCapture.release(event.currentTarget, event.pointerId)
          onValueCommit?.(latestOutRef.current)
        }}
        onPointerCancel={(event: ReactPointerEvent<HTMLDivElement>) => {
          dragCapture.release(event.currentTarget, event.pointerId)
          onValueCommit?.(latestOutRef.current)
        }}
        onLostPointerCapture={(event: ReactPointerEvent<HTMLDivElement>) => {
          if (!dragCapture.isCaptured(event.currentTarget, event.pointerId)) return
          dragCapture.release(event.currentTarget, event.pointerId)
          onValueCommit?.(latestOutRef.current)
        }}
        onKeyDown={handleHueKeyDown}
      >
        <div
          className="dkf-color-picker__hue-thumb"
          style={{ left: `${(hsv.h / 360) * 100}%` }}
        >
          <span className="dkf-color-picker__thumb-inner" style={{ backgroundColor: pureHueHex }} />
        </div>
      </div>

      {enableAlpha ? (
        <div
          ref={alphaRef}
          role="slider"
          tabIndex={0}
          aria-label={messages.colorOpacityLabel}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(alpha * 100)}
          data-testid="color-picker-alpha"
          className="dkf-color-picker__alpha-rail"
          onPointerDown={(event: ReactPointerEvent<HTMLDivElement>) => {
            event.preventDefault()
            dragCapture.acquire(event.currentTarget, event.pointerId)
            updateFromAlphaEvent(event.clientX, false)
          }}
          onPointerMove={(event: ReactPointerEvent<HTMLDivElement>) => {
            if (!dragCapture.isCaptured(event.currentTarget, event.pointerId)) return
            updateFromAlphaEvent(event.clientX, false)
          }}
          onPointerUp={(event: ReactPointerEvent<HTMLDivElement>) => {
            dragCapture.release(event.currentTarget, event.pointerId)
            onValueCommit?.(latestOutRef.current)
          }}
          onPointerCancel={(event: ReactPointerEvent<HTMLDivElement>) => {
            dragCapture.release(event.currentTarget, event.pointerId)
            onValueCommit?.(latestOutRef.current)
          }}
          onLostPointerCapture={(event: ReactPointerEvent<HTMLDivElement>) => {
            if (!dragCapture.isCaptured(event.currentTarget, event.pointerId)) return
            dragCapture.release(event.currentTarget, event.pointerId)
            onValueCommit?.(latestOutRef.current)
          }}
          onKeyDown={handleAlphaKeyDown}
        >
          <div
            className="dkf-color-picker__alpha-gradient"
            style={{
              background: `linear-gradient(to right, ${hexWithAlpha(activeHex, 0)}, ${activeHex})`,
            }}
          />
          <div
            className="dkf-color-picker__hue-thumb"
            style={{ left: `${alpha * 100}%` }}
          >
            <span className="dkf-color-picker__thumb-inner" style={{ backgroundColor: activeRgba }} />
          </div>
        </div>
      ) : null}

      {showChannels ? (
        <div className="dkf-color-picker__channels" data-testid="color-picker-channels">
          <Segmented
            variant="surface"
            size="sm"
            fullWidth
            ariaLabel={messages.colorModelLabel}
            value={model}
            onValueChange={setModel}
            testId="color-picker-model"
            options={[
              { id: 'hsb', label: 'HSB' },
              { id: 'hsl', label: 'HSL' },
              { id: 'rgb', label: 'RGB' },
            ]}
          />

          {model === 'rgb' ? (
            <div className="dkf-color-picker__channel-grid">
              <NumberField
                compact
                size="sm"
                prefix="R"
                ariaLabel={messages.colorRedLabel}
                min={0}
                max={255}
                value={activeRgb.r}
                testId="color-picker-ch-r"
                onValueChange={next => {
                  const hex = rgbBytesToHex({ ...activeRgb, r: clamp(next ?? 0, 0, 255) })
                  emitColor(hexToHsv(hex), alpha, true)
                }}
              />
              <NumberField
                compact
                size="sm"
                prefix="G"
                ariaLabel={messages.colorGreenLabel}
                min={0}
                max={255}
                value={activeRgb.g}
                testId="color-picker-ch-g"
                onValueChange={next => {
                  const hex = rgbBytesToHex({ ...activeRgb, g: clamp(next ?? 0, 0, 255) })
                  emitColor(hexToHsv(hex), alpha, true)
                }}
              />
              <NumberField
                compact
                size="sm"
                prefix="B"
                ariaLabel={messages.colorBlueLabel}
                min={0}
                max={255}
                value={activeRgb.b}
                testId="color-picker-ch-b"
                onValueChange={next => {
                  const hex = rgbBytesToHex({ ...activeRgb, b: clamp(next ?? 0, 0, 255) })
                  emitColor(hexToHsv(hex), alpha, true)
                }}
              />
            </div>
          ) : model === 'hsl' ? (
            <div className="dkf-color-picker__channel-grid">
              <NumberField
                compact
                size="sm"
                prefix="H"
                ariaLabel={messages.colorHueDegLabel}
                min={0}
                max={360}
                value={Math.round(activeHsl.h)}
                testId="color-picker-ch-h"
                onValueChange={next => {
                  const h = clamp(next ?? 0, 0, 360) % 360
                  emitColor(hslToHsv({ ...activeHsl, h }), alpha, true)
                }}
              />
              <NumberField
                compact
                size="sm"
                prefix="S"
                ariaLabel={messages.colorSaturationLabel}
                min={0}
                max={100}
                value={Math.round(activeHsl.s * 100)}
                testId="color-picker-ch-s"
                onValueChange={next => {
                  const s = clamp(next ?? 0, 0, 100) / 100
                  emitColor(hslToHsv({ ...activeHsl, s }), alpha, true)
                }}
              />
              <NumberField
                compact
                size="sm"
                prefix="L"
                ariaLabel={messages.colorLightnessLabel}
                min={0}
                max={100}
                value={Math.round(activeHsl.l * 100)}
                testId="color-picker-ch-l"
                onValueChange={next => {
                  const l = clamp(next ?? 0, 0, 100) / 100
                  emitColor(hslToHsv({ ...activeHsl, l }), alpha, true)
                }}
              />
            </div>
          ) : (
            <div className="dkf-color-picker__channel-grid">
              <NumberField
                compact
                size="sm"
                prefix="H"
                ariaLabel={messages.colorHueDegLabel}
                min={0}
                max={360}
                value={Math.round(hsv.h)}
                testId="color-picker-ch-h"
                onValueChange={next => {
                  const h = clamp(next ?? 0, 0, 360) % 360
                  emitColor({ ...hsv, h }, alpha, true)
                }}
              />
              <NumberField
                compact
                size="sm"
                prefix="S"
                ariaLabel={messages.colorSaturationLabel}
                min={0}
                max={100}
                value={Math.round(hsv.s * 100)}
                testId="color-picker-ch-s"
                onValueChange={next => {
                  const s = clamp(next ?? 0, 0, 100) / 100
                  emitColor({ ...hsv, s }, alpha, true)
                }}
              />
              <NumberField
                compact
                size="sm"
                prefix="B"
                ariaLabel={messages.colorBrightnessLabel}
                min={0}
                max={100}
                value={Math.round(hsv.v * 100)}
                testId="color-picker-ch-v"
                onValueChange={next => {
                  const v = clamp(next ?? 0, 0, 100) / 100
                  emitColor({ ...hsv, v }, alpha, true)
                }}
              />
            </div>
          )}
        </div>
      ) : null}

      {showPresets ? (
        <div className="dkf-color-picker__presets">
          {PRESET_THEME_PALETTES.map(preset => (
            <button
              {...rippleProps({ centered: true, tone: 'on-accent' })}
              key={preset.id}
              type="button"
              aria-label={preset.subtitle}
              data-testid={`color-picker-preset-${preset.id}`}
              className="dkf-color-picker__preset-dot"
              style={{
                backgroundColor: preset.hex,
                boxShadow:
                  activeHex.toLowerCase() === preset.hex.toLowerCase()
                    ? `0 0 0 2px var(--dkf-bg), 0 0 0 4px ${preset.hex}`
                    : undefined,
              }}
              onClick={() => emitColor(hexToHsv(preset.hex), alpha, true)}
            />
          ))}
        </div>
      ) : null}

      <div className="dkf-color-picker__footer">
        <span
          aria-hidden="true"
          className="dkf-color-picker__swatch"
          style={{ backgroundColor: activeRgba }}
        />
        <div style={{ flex: 1 }}>
          <TextField
            size="sm"
            value={hexDraft}
            prefix="#"
            maxLength={maxHexChars}
            suffix={enableAlpha ? `${Math.round(alpha * 100)}%` : undefined}
            placeholder={hexPlaceholder}
            aria-label={messages.colorHexLabel}
            data-testid="color-picker-hex-input"
            onSubmitEnter={commitHexDraft}
            onBlur={commitHexDraft}
            onValueChange={raw => {
              const filtered = raw.replace(/[^0-9a-fA-F]/g, '').slice(0, maxHexChars).toUpperCase()
              setHexDraft(filtered)
              if (filtered.length === 6 || (enableAlpha && filtered.length === 8)) {
                const p = parseHexWithAlpha(`#${filtered.toLowerCase()}`)
                const nextOut = enableAlpha ? formatHexWithAlpha(p.hex, p.alpha) : p.hex
                internalEmitRef.current = nextOut
                latestOutRef.current = nextOut
                setHsv(hexToHsv(p.hex))
                if (enableAlpha) setAlpha(p.alpha)
                onValueChange(nextOut)
                onValueCommit?.(nextOut)
              }
            }}
          />
        </div>
      </div>
    </div>
  )
}
