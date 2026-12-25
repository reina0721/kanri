import { AlertTriangle, Compass, ShieldAlert, Sparkles, WifiOff } from 'lucide-react'
import type { ReactNode } from 'react'
import { ShadingIcon, type ShadingIconPreset } from '../display/ShadingIcon.tsx'

export type StatusStageCode = 233 | 403 | 404 | 500 | 502 | 503 | 'offline'

export interface StatusStageProps {
  readonly code?: StatusStageCode
  readonly title: string
  readonly description?: string
  readonly action?: ReactNode
  readonly secondaryAction?: ReactNode
  readonly testId?: string
}

function resolveWatermarkPreset(code: StatusStageCode): ShadingIconPreset {
  if (code === 233) return 'star'
  if (code === 403) return 'settings'
  if (code === 500 || code === 502 || code === 503) return 'flame'
  if (code === 'offline') return 'sparkles'
  return 'compass'
}

/**
 * KIRAKIRA HTTP error & offline StatusStage (`233 / 403 / 404 / 500 / 502 / 503 / offline`):
 * - Pure borderless (`border: 0`) recovery stage with KIRAKIRA `ShadingIcon` 16-step elastic
 *   corner watermark designed to live inside `CommunityAppShell`.
 */
export function StatusStage({
  code = 404,
  title,
  description,
  action,
  secondaryAction,
  testId = 'status-stage',
}: StatusStageProps) {
  const codeLabel = code === 'offline' ? 'OFFLINE' : String(code)

  return (
    <section data-testid={testId} data-status={String(code)} className="dkf-status-stage">
      <ShadingIcon preset={resolveWatermarkPreset(code)} position="bottom-right" size={148} motion="elastic-steps" />
      <div className="dkf-status-stage__badge" aria-hidden="true">
        <span className="dkf-status-stage__icon">
          {code === 233 ? (
            <Sparkles size={26} />
          ) : code === 403 ? (
            <ShieldAlert size={26} />
          ) : code === 500 || code === 502 || code === 503 ? (
            <AlertTriangle size={26} />
          ) : code === 'offline' ? (
            <WifiOff size={26} />
          ) : (
            <Compass size={26} />
          )}
        </span>
        <span className="dkf-status-stage__code dkf-tabular">{codeLabel}</span>
      </div>

      <h1 className="dkf-status-stage__title">{title}</h1>
      {description ? <p className="dkf-status-stage__desc">{description}</p> : null}

      {action || secondaryAction ? (
        <div className="dkf-status-stage__actions">
          {action}
          {secondaryAction}
        </div>
      ) : null}
    </section>
  )
}
