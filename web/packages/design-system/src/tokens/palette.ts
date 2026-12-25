import type { TranslationKey } from '@kanri/i18n'

export interface ThemePalettePreset {
  readonly id: 'pink' | 'blue' | 'purple' | 'green' | 'amber' | 'cyan' | 'coral'
  readonly hex: string
  readonly subtitle: string
  readonly labelKey: TranslationKey
}

export const DEFAULT_SEED_HEX = '#f06e8e'
export const DEFAULT_PALETTE_ID = 'pink'
export const LIGHT_CANVAS_HEX = '#ffffff'
export const DARK_CANVAS_HEX = '#141416'

export const PRESET_THEME_PALETTES: readonly ThemePalettePreset[] = [
  { id: 'pink', hex: '#f06e8e', subtitle: '保登心愛', labelKey: 'appearance.palette.pink' },
  { id: 'blue', hex: '#4581e1', subtitle: '香風智乃', labelKey: 'appearance.palette.blue' },
  { id: 'purple', hex: '#9b5de5', subtitle: '天々座理世', labelKey: 'appearance.palette.purple' },
  { id: 'green', hex: '#3eb489', subtitle: '宇治松千夜', labelKey: 'appearance.palette.green' },
  { id: 'amber', hex: '#f59e0b', subtitle: '桐間紗路', labelKey: 'appearance.palette.amber' },
  { id: 'cyan', hex: '#199bb6', subtitle: '条河麻耶', labelKey: 'appearance.palette.cyan' },
  { id: 'coral', hex: '#ef476f', subtitle: '奈津恵', labelKey: 'appearance.palette.coral' },
] as const

export interface HsvColor {
  /** Hue in degrees [0, 360) */
  readonly h: number
  /** Saturation in [0, 1] */
  readonly s: number
  /** Value / Brightness in [0, 1] */
  readonly v: number
}

export interface HslColor {
  /** Hue in degrees [0, 360) */
  readonly h: number
  /** Saturation in [0, 1] */
  readonly s: number
  /** Lightness in [0, 1] */
  readonly l: number
}

export interface RgbByteColor {
  /** Red channel in integers [0, 255] */
  readonly r: number
  /** Green channel in integers [0, 255] */
  readonly g: number
  /** Blue channel in integers [0, 255] */
  readonly b: number
}

export interface ParsedHexAlpha {
  readonly hex: string
  readonly alpha: number
}

type RgbUnit = readonly [number, number, number]

function clamp(val: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, val))
}

export function normalizeHexColor(raw?: string | null, fallback = DEFAULT_SEED_HEX): string {
  if (!raw) return fallback.toLowerCase()
  const cleaned = raw.trim().replace(/^#/, '').toLowerCase()
  if (/^[0-9a-f]{8}$/.test(cleaned)) return `#${cleaned.slice(0, 6)}`
  if (/^[0-9a-f]{6}$/.test(cleaned)) return `#${cleaned}`
  if (/^[0-9a-f]{4}$/.test(cleaned)) {
    const [r, g, b] = cleaned
    return `#${r}${r}${g}${g}${b}${b}`
  }
  if (/^[0-9a-f]{3}$/.test(cleaned)) {
    const [r, g, b] = cleaned
    return `#${r}${r}${g}${g}${b}${b}`
  }
  const preset = PRESET_THEME_PALETTES.find(p => p.id === cleaned)
  return preset ? preset.hex : fallback.toLowerCase()
}

export function parseHexWithAlpha(raw?: string | null, fallback = DEFAULT_SEED_HEX): ParsedHexAlpha {
  if (!raw) return { hex: fallback.toLowerCase(), alpha: 1 }
  const cleaned = raw.trim().replace(/^#/, '').toLowerCase()
  if (/^[0-9a-f]{8}$/.test(cleaned)) {
    const alphaByte = Number.parseInt(cleaned.slice(6, 8), 16)
    return {
      hex: `#${cleaned.slice(0, 6)}`,
      alpha: Math.round((alphaByte / 255) * 100) / 100,
    }
  }
  if (/^[0-9a-f]{4}$/.test(cleaned)) {
    const [r, g, b, a] = cleaned
    const alphaByte = Number.parseInt(`${a}${a}`, 16)
    return {
      hex: `#${r}${r}${g}${g}${b}${b}`,
      alpha: Math.round((alphaByte / 255) * 100) / 100,
    }
  }
  return { hex: normalizeHexColor(raw, fallback), alpha: 1 }
}

export function formatHexWithAlpha(hex: string, alpha: number): string {
  const base = normalizeHexColor(hex)
  const clamped = clamp(alpha, 0, 1)
  if (clamped >= 0.999) return base
  const alphaHex = Math.round(clamped * 255)
    .toString(16)
    .padStart(2, '0')
  return `${base}${alphaHex}`
}

export function hexToRgbUnit(hex: string): RgbUnit {
  const clean = normalizeHexColor(hex).slice(1)
  return [
    Number.parseInt(clean.slice(0, 2), 16) / 255,
    Number.parseInt(clean.slice(2, 4), 16) / 255,
    Number.parseInt(clean.slice(4, 6), 16) / 255,
  ]
}

export function hexToRgbBytes(hex: string): RgbByteColor {
  const clean = normalizeHexColor(hex).slice(1)
  return {
    r: Number.parseInt(clean.slice(0, 2), 16),
    g: Number.parseInt(clean.slice(2, 4), 16),
    b: Number.parseInt(clean.slice(4, 6), 16),
  }
}

export function rgbBytesToHex(rgb: RgbByteColor): string {
  const toByte = (v: number) =>
    Math.round(clamp(v, 0, 255))
      .toString(16)
      .padStart(2, '0')
  return `#${toByte(rgb.r)}${toByte(rgb.g)}${toByte(rgb.b)}`
}

function toHexByte(unit: number): string {
  return Math.round(clamp(unit, 0, 1) * 255)
    .toString(16)
    .padStart(2, '0')
}

export function rgbUnitToHex([r, g, b]: RgbUnit): string {
  return `#${toHexByte(r)}${toHexByte(g)}${toHexByte(b)}`
}

export function hexWithAlpha(hex: string, alpha: number): string {
  const [r, g, b] = hexToRgbUnit(hex)
  const ri = Math.round(r * 255)
  const gi = Math.round(g * 255)
  const bi = Math.round(b * 255)
  return `rgb(${ri} ${gi} ${bi} / ${Number(clamp(alpha, 0, 1).toFixed(3))})`
}

export function hexToHsv(hex: string): HsvColor {
  const [r, g, b] = hexToRgbUnit(hex)
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const d = max - min
  let h = 0
  if (d > 1e-6) {
    if (max === r) h = ((g - b) / d + (g < b ? 6 : 0)) * 60
    else if (max === g) h = ((b - r) / d + 2) * 60
    else h = ((r - g) / d + 4) * 60
  }
  const s = max === 0 ? 0 : d / max
  return { h: h % 360, s, v: max }
}

export function hsvToHex(hsv: HsvColor): string {
  const h = ((hsv.h % 360) + 360) % 360
  const s = clamp(hsv.s, 0, 1)
  const v = clamp(hsv.v, 0, 1)
  const c = v * s
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1))
  const m = v - c
  let rp: number
  let gp: number
  let bp: number
  if (h < 60) [rp, gp, bp] = [c, x, 0]
  else if (h < 120) [rp, gp, bp] = [x, c, 0]
  else if (h < 180) [rp, gp, bp] = [0, c, x]
  else if (h < 240) [rp, gp, bp] = [0, x, c]
  else if (h < 300) [rp, gp, bp] = [x, 0, c]
  else [rp, gp, bp] = [c, 0, x]
  return rgbUnitToHex([rp + m, gp + m, bp + m])
}

export function hsvToHsl(hsv: HsvColor): HslColor {
  const h = ((hsv.h % 360) + 360) % 360
  const s = clamp(hsv.s, 0, 1)
  const v = clamp(hsv.v, 0, 1)
  const l = v * (1 - s / 2)
  const sl = l === 0 || l === 1 ? 0 : (v - l) / Math.min(l, 1 - l)
  return { h, s: clamp(sl, 0, 1), l: clamp(l, 0, 1) }
}

export function hslToHsv(hsl: HslColor): HsvColor {
  const h = ((hsl.h % 360) + 360) % 360
  const s = clamp(hsl.s, 0, 1)
  const l = clamp(hsl.l, 0, 1)
  const v = l + s * Math.min(l, 1 - l)
  const sv = v === 0 ? 0 : 2 * (1 - l / v)
  return { h, s: clamp(sv, 0, 1), v: clamp(v, 0, 1) }
}

export function hexToHsl(hex: string): HslColor {
  return hsvToHsl(hexToHsv(hex))
}

export function hslToHex(hsl: HslColor): string {
  return hsvToHex(hslToHsv(hsl))
}

function srgbToLinear(c: number): number {
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

function linearToSrgb(c: number): number {
  const v = clamp(c, 0, 1)
  return v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055
}

export function relativeLuminance(hex: string): number {
  const [r, g, b] = hexToRgbUnit(hex)
  return 0.2126 * srgbToLinear(r) + 0.7152 * srgbToLinear(g) + 0.0722 * srgbToLinear(b)
}

export function contrastRatio(hexA: string, hexB: string): number {
  const la = relativeLuminance(hexA)
  const lb = relativeLuminance(hexB)
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

function hexToOklab(hex: string): readonly [number, number, number] {
  const [r, g, b] = hexToRgbUnit(hex)
  const lr = srgbToLinear(r)
  const lg = srgbToLinear(g)
  const lb = srgbToLinear(b)
  const l = Math.cbrt(0.4122214708 * lr + 0.5363325363 * lg + 0.0514459929 * lb)
  const m = Math.cbrt(0.2119034982 * lr + 0.6806995451 * lg + 0.1073969566 * lb)
  const s = Math.cbrt(0.0883024619 * lr + 0.2817188376 * lg + 0.6299787005 * lb)
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ]
}

function oklabToHex([L, a, b]: readonly [number, number, number]): string {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
  const r = 4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s
  const g = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s
  const bl = -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s
  return rgbUnitToHex([linearToSrgb(r), linearToSrgb(g), linearToSrgb(bl)])
}

/**
 * Perceptual OKLab color mixing matching CSS `color-mix(in oklab, hexA, hexB weightB%)`.
 */
export function mixOklabHex(hexA: string, hexB: string, weightB: number): string {
  const w = clamp(weightB, 0, 1)
  const [l1, a1, b1] = hexToOklab(hexA)
  const [l2, a2, b2] = hexToOklab(hexB)
  return oklabToHex([
    l1 * (1 - w) + l2 * w,
    a1 * (1 - w) + a2 * w,
    b1 * (1 - w) + b2 * w,
  ])
}

export interface DerivedThemePalette {
  readonly accentHex: string
  readonly onAccentHex: string
  readonly accentHoverHex: string
  readonly accentPressedHex: string
  readonly accentTextHex: string
  readonly canvasHex: string
  readonly cssVariables: Readonly<Record<string, string>>
}

export interface OklabRampStep {
  readonly step: number
  readonly hex: string
  readonly onHex: string
  readonly luminance: number
}

/**
 * Generates a 10-step perceptual OKLab shade ramp (`5 .. 90`) around a seed color,
 * mirroring KIRAKIRA `/dev/test-color` for real-time optical & contrast diagnostics.
 */
export function deriveOklabColorRamp(seedHex: string, isDark: boolean): readonly OklabRampStep[] {
  const normalized = normalizeHexColor(seedHex)
  const steps = [5, 10, 20, 30, 40, 50, 60, 70, 80, 90] as const
  const lightAnchor = isDark ? '#141416' : '#ffffff'
  const deepAnchor = isDark ? '#ffffff' : '#141416'

  return steps.map(step => {
    let hex: string
    if (step === 50) {
      hex = normalized
    } else if (step < 50) {
      const weight = (50 - step) / 52
      hex = mixOklabHex(normalized, lightAnchor, weight)
    } else {
      const weight = (step - 50) / 52
      hex = mixOklabHex(normalized, deepAnchor, weight)
    }
    const luminance = relativeLuminance(hex)
    const darkContrast = contrastRatio(hex, '#18181b')
    const lightContrast = contrastRatio(hex, '#ffffff')
    return {
      step,
      hex,
      onHex: darkContrast >= lightContrast ? '#18181b' : '#ffffff',
      luminance,
    }
  })
}

function buildSemanticToneVars(prefix: string, seed: string, isDark: boolean): Record<string, string> {
  const lum = relativeLuminance(seed)
  const onHex = lum > 0.42 ? '#18181b' : '#ffffff'
  const hoverHex = mixOklabHex(seed, '#ffffff', isDark ? 0.14 : 0.16)
  const pressedHex = mixOklabHex(seed, '#000000', 0.06)
  const disabledHex = mixOklabHex(seed, isDark ? '#1e1f23' : '#ffffff', isDark ? 0.56 : 0.6)
  const textHex =
    !isDark && lum > 0.38
      ? mixOklabHex(seed, '#1f2328', 0.28)
      : isDark
        ? mixOklabHex(seed, '#ffffff', 0.18)
        : seed
  return {
    [`--dkf-${prefix}`]: seed,
    [`--dkf-on-${prefix}`]: onHex,
    [`--dkf-${prefix}-hover`]: hoverHex,
    [`--dkf-${prefix}-pressed`]: pressedHex,
    [`--dkf-${prefix}-disabled`]: disabledHex,
    [`--dkf-${prefix}-text`]: textHex,
    [`--dkf-${prefix}-soft`]: hexWithAlpha(seed, isDark ? 0.16 : 0.11),
    [`--dkf-${prefix}-soft-hover`]: hexWithAlpha(seed, isDark ? 0.24 : 0.17),
    [`--dkf-ripple-${prefix}`]: hexWithAlpha(pressedHex, isDark ? 0.28 : 0.22),
    [`--dkf-shadow-${prefix}`]: `0 4px 12px -2px ${hexWithAlpha(seed, 0.34)}`,
    [`--dkf-shadow-${prefix}-hover`]: `0 8px 20px -3px ${hexWithAlpha(seed, isDark ? 0.48 : 0.44)}`,
    [`--dkf-glow-${prefix}`]: `0 6px 22px -4px ${hexWithAlpha(seed, isDark ? 0.46 : 0.36)}, 0 2px 8px ${hexWithAlpha(seed, 0.14)}`,
  }
}

/**
 * Derives KIRAKIRA-Cerasus-inspired clean-white / clean-obsidian theme tokens:
 * - Light canvas is ALWAYS pure #ffffff (zero muddy tinted wash across the page).
 * - Accent keeps its vivid high-lightness pastel soul (#f06e8e stays #f06e8e, never crushed to liver brown),
 *   brightening on hover via OKLab white mixing (`white 18%`).
 * - Extreme custom colors (e.g. pure #ffffff or #ffff00) automatically flip `onAccentHex` to dark ink
 *   and ensure `accentTextHex` remains legible on the canvas.
 */
export function deriveThemePalette(seedHex: string, isDark: boolean): DerivedThemePalette {
  const normalized = normalizeHexColor(seedHex)
  const seedLum = relativeLuminance(normalized)

  let accentHex = normalized
  if (isDark && seedLum < 0.03) {
    accentHex = mixOklabHex(normalized, '#ffffff', 0.52)
  } else if (!isDark && seedLum > 0.97) {
    accentHex = '#596069'
  }

  const accentLum = relativeLuminance(accentHex)
  const onAccentHex = accentLum > 0.42 ? '#18181b' : '#ffffff'
  const accentHoverHex = mixOklabHex(accentHex, '#ffffff', isDark ? 0.14 : 0.18)
  const accentPressedHex = mixOklabHex(accentHex, '#000000', 0.045)
  const accentDisabledHex = mixOklabHex(accentHex, isDark ? '#1e1f23' : '#ffffff', isDark ? 0.56 : 0.6)

  const canvasHex = isDark ? '#141416' : '#ffffff'

  let accentTextHex = accentHex
  if (!isDark && accentLum > 0.52) {
    accentTextHex = mixOklabHex(accentHex, '#1f2328', 0.36)
  } else if (isDark && accentLum < 0.12) {
    accentTextHex = mixOklabHex(accentHex, '#ffffff', 0.36)
  }

  const iconHex = mixOklabHex(accentHex, isDark ? '#d8dce2' : '#64686e', 0.93)
  const shadowBaseHex = mixOklabHex(accentHex, '#b3b3b3', 0.8)

  const semanticVars = {
    ...buildSemanticToneVars('success', '#10b981', isDark),
    ...buildSemanticToneVars('warning', '#f59e0b', isDark),
    ...buildSemanticToneVars('danger', '#ef4444', isDark),
  }

  if (!isDark) {
    return {
      accentHex,
      onAccentHex,
      accentHoverHex,
      accentPressedHex,
      accentTextHex,
      canvasHex,
      cssVariables: {
        '--dkf-bg': '#ffffff',
        '--dkf-surface-elevated': '#ffffff',
        '--dkf-surface-subtle': '#f8f9fa',
        '--dkf-inset-bg': 'rgb(0 0 0 / 0.034)',
        '--dkf-hover-overlay': 'rgb(0 0 0 / 0.045)',
        '--dkf-divider': 'rgb(0 0 0 / 0.06)',
        '--dkf-shimmer-base': '#f3f4f6',
        '--dkf-shimmer-peak': '#e8eaee',
        '--dkf-text-1': '#1f2328',
        '--dkf-text-2': '#596069',
        '--dkf-text-3': '#8a919a',
        '--dkf-icon-color': iconHex,
        '--dkf-accent': accentHex,
        '--dkf-on-accent': onAccentHex,
        '--dkf-accent-hover': accentHoverHex,
        '--dkf-accent-pressed': accentPressedHex,
        '--dkf-accent-disabled': accentDisabledHex,
        '--dkf-accent-text': accentTextHex,
        '--dkf-accent-soft': hexWithAlpha(accentHex, 0.1),
        '--dkf-accent-soft-hover': hexWithAlpha(accentHex, 0.16),
        '--dkf-accent-ring': hexWithAlpha(accentHex, 0.32),
        ...semanticVars,
        '--dkf-ripple-neutral': 'rgb(0 0 0 / 0.11)',
        '--dkf-ripple-tinted': hexWithAlpha(accentPressedHex, 0.22),
        '--dkf-ripple-on-accent': accentLum > 0.42 ? 'rgb(0 0 0 / 0.18)' : 'rgb(255 255 255 / 0.30)',
        '--dkf-glow-accent': `0 6px 22px -4px ${hexWithAlpha(accentHex, 0.36)}, 0 2px 8px ${hexWithAlpha(accentHex, 0.14)}`,
        '--dkf-acrylic-bg-1': 'rgb(255 255 255 / 0.85)',
        '--dkf-acrylic-bg-2': 'rgb(255 255 255 / 0.70)',
        '--dkf-tray-sheet-bg': 'rgb(255 255 255 / 0.95)',
        '--dkf-tray-sheet-shadow': `0 8px 20px -10px ${hexWithAlpha(shadowBaseHex, 0.34)}, 0 1px 3px rgb(15 23 42 / 0.045)`,
        '--dkf-shadow-track-inset':
          'inset 0 1px 2.5px rgb(15 23 42 / 0.13), inset 0 0 0 0.5px rgb(15 23 42 / 0.04)',
        '--dkf-acrylic-fallback-1': '#ffffff',
        '--dkf-acrylic-fallback-2': '#ffffff',
        '--dkf-acrylic-specular-1':
          'inset 0 1px 0.5px rgb(255 255 255 / 0.92), inset 0 0 0 0.5px rgb(255 255 255 / 0.68)',
        '--dkf-acrylic-specular-2':
          'inset 0 1px 0.5px rgb(255 255 255 / 0.96), inset 0 0 0 0.5px rgb(255 255 255 / 0.76)',
        '--dkf-shadow-air': `0 6px 20px -4px ${hexWithAlpha(shadowBaseHex, 0.26)}, 0 2px 6px rgb(0 0 0 / 0.03)`,
        '--dkf-shadow-card-hover': `0 12px 28px -6px ${hexWithAlpha(shadowBaseHex, 0.34)}, 0 3px 10px -2px ${hexWithAlpha(shadowBaseHex, 0.14)}`,
        '--dkf-shadow-float': `0 10px 30px -6px ${hexWithAlpha(shadowBaseHex, 0.3)}, 0 2px 8px rgb(0 0 0 / 0.04)`,
        '--dkf-shadow-modal': `0 24px 56px -12px ${hexWithAlpha(shadowBaseHex, 0.4)}, 0 6px 18px -4px rgb(0 0 0 / 0.05)`,
        '--dkf-shadow-accent': `0 4px 12px -2px ${hexWithAlpha(accentHex, 0.34)}`,
        '--dkf-shadow-accent-hover': `0 8px 20px -3px ${hexWithAlpha(accentHex, 0.42)}`,
        '--dkf-shadow-colored-dock': `0 8px 24px -4px ${hexWithAlpha(accentHex, 0.45)}`,
        '--dkf-shadow-ball-off': `0 2px 5px ${hexWithAlpha(shadowBaseHex, 0.42)}, 0 0 2px rgb(0 0 0 / 0.08)`,
        '--dkf-shadow-ball-on': `0 2px 7px ${hexWithAlpha(accentHex, 0.48)}, 0 0 2px ${hexWithAlpha(accentHex, 0.32)}`,
      },
    }
  }

  return {
    accentHex,
    onAccentHex,
    accentHoverHex,
    accentPressedHex,
    accentTextHex,
    canvasHex,
    cssVariables: {
      '--dkf-bg': '#141416',
      '--dkf-surface-elevated': '#1e1f23',
      '--dkf-surface-subtle': '#191a1e',
      '--dkf-inset-bg': 'rgb(255 255 255 / 0.06)',
      '--dkf-hover-overlay': 'rgb(255 255 255 / 0.065)',
      '--dkf-divider': 'rgb(255 255 255 / 0.075)',
      '--dkf-shimmer-base': '#1e1f24',
      '--dkf-shimmer-peak': '#282a31',
      '--dkf-text-1': '#f4f5f7',
      '--dkf-text-2': '#b8bec6',
      '--dkf-text-3': '#7d848d',
      '--dkf-icon-color': iconHex,
      '--dkf-accent': accentHex,
      '--dkf-on-accent': onAccentHex,
      '--dkf-accent-hover': accentHoverHex,
      '--dkf-accent-pressed': accentPressedHex,
      '--dkf-accent-disabled': accentDisabledHex,
      '--dkf-accent-text': accentTextHex,
      '--dkf-accent-soft': hexWithAlpha(accentHex, 0.16),
      '--dkf-accent-soft-hover': hexWithAlpha(accentHex, 0.24),
      '--dkf-accent-ring': hexWithAlpha(accentHex, 0.38),
      ...semanticVars,
      '--dkf-ripple-neutral': 'rgb(255 255 255 / 0.13)',
      '--dkf-ripple-tinted': hexWithAlpha(accentHex, 0.26),
      '--dkf-ripple-on-accent': accentLum > 0.42 ? 'rgb(0 0 0 / 0.20)' : 'rgb(255 255 255 / 0.28)',
      '--dkf-glow-accent': `0 8px 24px -4px ${hexWithAlpha(accentHex, 0.44)}, 0 2px 8px ${hexWithAlpha(accentHex, 0.18)}`,
      '--dkf-acrylic-bg-1': 'rgb(26 27 31 / 0.84)',
      '--dkf-acrylic-bg-2': 'rgb(24 25 30 / 0.72)',
      '--dkf-tray-sheet-bg': 'rgb(38 40 48 / 0.93)',
      '--dkf-tray-sheet-shadow':
        '0 10px 22px -10px rgb(0 0 0 / 0.52), 0 1px 0 rgb(255 255 255 / 0.055)',
      '--dkf-shadow-track-inset':
        'inset 0 1px 3px rgb(0 0 0 / 0.42), inset 0 0 0 0.5px rgb(255 255 255 / 0.04)',
      '--dkf-acrylic-fallback-1': '#1c1d21',
      '--dkf-acrylic-fallback-2': '#212227',
      '--dkf-acrylic-specular-1':
        'inset 0 1px 0.5px rgb(255 255 255 / 0.12), inset 0 0 0 0.5px rgb(255 255 255 / 0.06)',
      '--dkf-acrylic-specular-2':
        'inset 0 1px 0.5px rgb(255 255 255 / 0.15), inset 0 0 0 0.5px rgb(255 255 255 / 0.08)',
      '--dkf-shadow-air': '0 8px 22px -4px rgb(0 0 0 / 0.45)',
      '--dkf-shadow-card-hover': `0 14px 32px -6px rgb(0 0 0 / 0.58), 0 0 20px -6px ${hexWithAlpha(accentHex, 0.18)}`,
      '--dkf-shadow-float': '0 14px 36px -6px rgb(0 0 0 / 0.56)',
      '--dkf-shadow-modal': '0 28px 64px -12px rgb(0 0 0 / 0.72)',
      '--dkf-shadow-accent': `0 4px 14px -2px ${hexWithAlpha(accentHex, 0.36)}`,
      '--dkf-shadow-accent-hover': `0 8px 22px -3px ${hexWithAlpha(accentHex, 0.46)}`,
      '--dkf-shadow-colored-dock': `0 10px 28px -4px ${hexWithAlpha(accentHex, 0.42)}`,
      '--dkf-shadow-ball-off': '0 2px 5px rgb(0 0 0 / 0.45)',
      '--dkf-shadow-ball-on': `0 2px 8px ${hexWithAlpha(accentHex, 0.52)}`,
    },
  }
}

interface DualThemeStylesheetCache {
  readonly seedHex: string
  readonly styleEl: HTMLStyleElement
  readonly light: DerivedThemePalette
  readonly dark: DerivedThemePalette
}

const documentPaletteCache = new WeakMap<Document, DualThemeStylesheetCache>()

function serializeCssVariables(vars: Readonly<Record<string, string>>): string {
  return Object.entries(vars)
    .map(([k, v]) => `  ${k}: ${v};`)
    .join('\n')
}

function getOrSyncDualThemeCache(doc: Document, seedHex: string): DualThemeStylesheetCache {
  const normalized = normalizeHexColor(seedHex)
  const cached = documentPaletteCache.get(doc)
  if (cached && cached.seedHex === normalized && cached.styleEl.isConnected) {
    return cached
  }

  const light = deriveThemePalette(normalized, false)
  const dark = deriveThemePalette(normalized, true)
  const cssText = [
    `:root[data-seed][data-theme='light'] {\n  color-scheme: light;\n${serializeCssVariables(light.cssVariables)}\n}`,
    `:root[data-seed][data-theme='dark'] {\n  color-scheme: dark;\n${serializeCssVariables(dark.cssVariables)}\n}`,
  ].join('\n')

  let styleEl = cached?.styleEl
  if (!styleEl || !styleEl.isConnected) {
    const existing = doc.head.querySelector<HTMLStyleElement>('style[data-dkf-palette="true"]')
    if (existing) {
      styleEl = existing
    } else {
      styleEl = doc.createElement('style')
      styleEl.setAttribute('data-dkf-palette', 'true')
      doc.head.appendChild(styleEl)
    }
  }

  styleEl.setAttribute('data-dkf-palette-seed', normalized)
  styleEl.textContent = cssText
  const nextCache: DualThemeStylesheetCache = { seedHex: normalized, styleEl, light, dark }
  documentPaletteCache.set(doc, nextCache)
  return nextCache
}

export interface ClampedCoverAtmosphere {
  readonly accentHex: string
  readonly accentTextHex: string
  readonly softTintHex: string
  readonly glowRgba: string
  readonly veilRgba: string
  readonly usedFallback: boolean
}

/**
 * Pure SSR-safe OKLCH cover-color dual clamp for scoped hero/banner atmospheres:
 * - Light mode clamps lightness L in [0.58, 0.76], dark mode clamps L in [0.62, 0.78].
 * - Chroma C is clamped in [0.06, 0.16] so neon or dull covers remain crisp without muddying typography.
 * - Achromatic or near-neutral covers (C < 0.025) fall back cleanly to `fallbackSeedHex`.
 * - Intended exclusively for local container tokens (`--dkf-local-*`); never mutates global `--dkf-bg`.
 */
export function deriveClampedCoverAtmosphere(
  coverHex: string | null | undefined,
  options?: { readonly dark?: boolean; readonly fallbackSeedHex?: string },
): ClampedCoverAtmosphere {
  const isDark = Boolean(options?.dark)
  const fallbackHex = normalizeHexColor(options?.fallbackSeedHex, DEFAULT_SEED_HEX)
  const hasRaw = typeof coverHex === 'string' && coverHex.trim().length > 0
  const candidateHex = hasRaw ? normalizeHexColor(coverHex, fallbackHex) : fallbackHex

  const [rawL, rawA, rawB] = hexToOklab(candidateHex)
  const rawC = Math.hypot(rawA, rawB)
  const usedFallback = !hasRaw || rawC < 0.025

  const [srcL, srcA, srcB] = usedFallback ? hexToOklab(fallbackHex) : [rawL, rawA, rawB]
  const srcC = Math.hypot(srcA, srcB)
  const hue = srcC > 1e-6 ? Math.atan2(srcB, srcA) : 0

  const clampedL = isDark ? clamp(srcL, 0.62, 0.78) : clamp(srcL, 0.58, 0.76)
  const clampedC = clamp(srcC, 0.06, 0.16)
  const accentHex = oklabToHex([clampedL, clampedC * Math.cos(hue), clampedC * Math.sin(hue)])

  const accentTextHex = isDark
    ? mixOklabHex(accentHex, LIGHT_CANVAS_HEX, 0.24)
    : contrastRatio(accentHex, LIGHT_CANVAS_HEX) >= 4.5
      ? accentHex
      : mixOklabHex(accentHex, '#18181b', 0.34)

  const softTintHex = isDark
    ? mixOklabHex(accentHex, DARK_CANVAS_HEX, 0.82)
    : mixOklabHex(accentHex, LIGHT_CANVAS_HEX, 0.88)

  return {
    accentHex,
    accentTextHex,
    softTintHex,
    glowRgba: hexWithAlpha(accentHex, isDark ? 0.22 : 0.15),
    veilRgba: hexWithAlpha(accentHex, isDark ? 0.14 : 0.09),
    usedFallback,
  }
}

export function syncThemeColorMeta(doc: Document, isDark: boolean): void {
  const color = isDark ? DARK_CANVAS_HEX : LIGHT_CANVAS_HEX
  let meta = doc.head?.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
  if (!meta && doc.head) {
    meta = doc.createElement('meta')
    meta.name = 'theme-color'
    doc.head.appendChild(meta)
  }
  if (meta && meta.content !== color) {
    meta.content = color
  }
}

export function syncDualThemePaletteStylesheet(doc: Document, seedHex: string): string {
  return getOrSyncDualThemeCache(doc, seedHex).seedHex
}

export function applyDerivedThemeToElement(
  el: HTMLElement,
  seedHex: string,
  isDark: boolean,
): DerivedThemePalette {
  const normalized = normalizeHexColor(seedHex)
  const doc = el.ownerDocument

  if (doc && el === doc.documentElement) {
    const cache = getOrSyncDualThemeCache(doc, normalized)
    if (el.style.getPropertyValue('--dkf-accent')) {
      el.style.removeProperty('--dkf-accent')
    }
    el.dataset.seed = cache.seedHex
    el.dataset.theme = isDark ? 'dark' : 'light'
    syncThemeColorMeta(doc, isDark)
    return isDark ? cache.dark : cache.light
  }

  const derived = deriveThemePalette(normalized, isDark)
  el.dataset.theme = isDark ? 'dark' : 'light'
  el.dataset.seed = normalized
  for (const [k, v] of Object.entries(derived.cssVariables)) {
    el.style.setProperty(k, v)
  }
  return derived
}
