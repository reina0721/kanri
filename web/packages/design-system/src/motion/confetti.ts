import { PRESET_THEME_PALETTES } from '../tokens/palette.ts'

export interface ConfettiBurstOptions {
  /** Normalized X coordinate in [0, 1] or viewport clientX in px when > 1. */
  readonly originX?: number
  /** Normalized Y coordinate in [0, 1] or viewport clientY in px when > 1. */
  readonly originY?: number
  /** Particle count (defaults to 44). */
  readonly count?: number
}

interface ConfettiParticle {
  x: number
  y: number
  vx: number
  vy: number
  sizeW: number
  sizeH: number
  color: string
  rotation: number
  vRot: number
  tiltPhase: number
  vTilt: number
  opacity: number
  circle: boolean
}

const CONFETTI_COLORS = PRESET_THEME_PALETTES.map(p => p.hex)

function isReducedMotionPreferred(): boolean {
  if (typeof document === 'undefined' || typeof window === 'undefined') return true
  if (document.documentElement.dataset.reducedMotion === 'true') return true
  if (typeof window.matchMedia === 'function') {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  }
  return false
}

/**
 * Zero-dependency pastel-vivid confetti micro-delight engine (inspired by KIRAKIRA `showConfetti`):
 * - Spawns a temporary `pointer-events: none` full-viewport `<canvas>` and deterministically removes
 *   both the canvas node and RAF loop once particles settle (~1.3s).
 * - Immediately returns `false` with zero side effects when `reducedMotion` is enabled.
 */
export function fireConfetti(options: ConfettiBurstOptions = {}): boolean {
  if (isReducedMotionPreferred()) return false

  const width = window.innerWidth
  const height = window.innerHeight
  if (width <= 0 || height <= 0) return false

  const canvas = document.createElement('canvas')
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    return false
  }

  const dpr = Math.min(window.devicePixelRatio || 1, 2)
  canvas.width = Math.round(width * dpr)
  canvas.height = Math.round(height * dpr)
  canvas.dataset.testid = 'dkf-confetti-canvas'
  canvas.setAttribute('aria-hidden', 'true')
  Object.assign(canvas.style, {
    position: 'fixed',
    inset: '0',
    width: `${width}px`,
    height: `${height}px`,
    pointerEvents: 'none',
    zIndex: '140',
  })
  document.body.appendChild(canvas)
  ctx.scale(dpr, dpr)

  const rawX = options.originX ?? 0.5
  const rawY = options.originY ?? 0.58
  const startX = rawX <= 1 ? rawX * width : rawX
  const startY = rawY <= 1 ? rawY * height : rawY
  const count = Math.max(12, Math.min(90, options.count ?? 44))

  const particles: ConfettiParticle[] = Array.from({ length: count }, (_, idx) => {
    const spread = (Math.random() - 0.5) * Math.PI * 0.92
    const speed = 7 + Math.random() * 9.5
    return {
      x: startX + (Math.random() - 0.5) * 18,
      y: startY + (Math.random() - 0.5) * 12,
      vx: Math.sin(spread) * speed,
      vy: -Math.cos(spread) * speed - 2.4,
      sizeW: 6 + Math.random() * 5,
      sizeH: 4 + Math.random() * 4,
      color: CONFETTI_COLORS[idx % CONFETTI_COLORS.length] ?? '#f06e8e',
      rotation: Math.random() * Math.PI * 2,
      vRot: (Math.random() - 0.5) * 0.22,
      tiltPhase: Math.random() * Math.PI * 2,
      vTilt: 0.14 + Math.random() * 0.16,
      opacity: 1,
      circle: idx % 4 === 0,
    }
  })

  let rafId = 0
  let frame = 0
  const maxFrames = 90

  const cleanup = () => {
    if (rafId) cancelAnimationFrame(rafId)
    canvas.remove()
  }

  const tick = () => {
    frame += 1
    ctx.clearRect(0, 0, width, height)
    let alive = 0

    for (const p of particles) {
      p.x += p.vx
      p.y += p.vy
      p.vx *= 0.978
      p.vy = p.vy * 0.985 + 0.34
      p.rotation += p.vRot
      p.tiltPhase += p.vTilt
      if (frame > 48) {
        p.opacity = Math.max(0, p.opacity - 0.026)
      }
      if (p.opacity <= 0.01 || p.y > height + 30) continue
      alive += 1

      ctx.save()
      ctx.globalAlpha = p.opacity
      ctx.translate(p.x, p.y)
      ctx.rotate(p.rotation)
      ctx.fillStyle = p.color
      if (p.circle) {
        ctx.beginPath()
        ctx.arc(0, 0, p.sizeH * 0.7, 0, Math.PI * 2)
        ctx.fill()
      } else {
        const scaleY = Math.max(0.22, Math.abs(Math.cos(p.tiltPhase)))
        ctx.scale(1, scaleY)
        ctx.beginPath()
        ctx.roundRect(-p.sizeW / 2, -p.sizeH / 2, p.sizeW, p.sizeH, 1.8)
        ctx.fill()
      }
      ctx.restore()
    }

    if (alive > 0 && frame < maxFrames) {
      rafId = requestAnimationFrame(tick)
    } else {
      cleanup()
    }
  }

  const onVisChange = () => {
    if (document.hidden) {
      document.removeEventListener('visibilitychange', onVisChange)
      cleanup()
    }
  }
  document.addEventListener('visibilitychange', onVisChange, { once: true })

  rafId = requestAnimationFrame(tick)
  return true
}
