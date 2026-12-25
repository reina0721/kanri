import { isDynamicImportChunkError } from '@kanri/host-ports'
import { Component, type ErrorInfo, type ReactNode } from 'react'
import { useDesignSystemMessages } from '../control-contract.ts'
import { ErrorState } from './EmptyState.tsx'

export interface SectionErrorBoundaryProps {
  /** Optional dependency keys; changing any key resets a caught section error automatically. */
  readonly resetKeys?: readonly unknown[]
  readonly title?: string
  readonly description?: string
  readonly retryLabel?: string
  readonly compact?: boolean
  readonly onReset?: () => void
  readonly onError?: (error: Error, info: ErrorInfo) => void
  /**
   * Optional handler invoked when a dynamic import version-skew chunk error reaches this boundary.
   * Return `true` if a seamless reload was initiated.
   */
  readonly onChunkError?: (error: Error) => boolean | void
  readonly fallback?: (context: {
    readonly error: Error
    readonly isChunkError: boolean
    readonly reset: () => void
  }) => ReactNode
  readonly testId?: string
  readonly children: ReactNode
}

interface BoundaryState {
  readonly error: Error | null
}

function keysChanged(prev?: readonly unknown[], next?: readonly unknown[]): boolean {
  if (!prev && !next) return false
  if (!prev || !next || prev.length !== next.length) return true
  for (let i = 0; i < prev.length; i += 1) {
    if (!Object.is(prev[i], next[i])) return true
  }
  return false
}

class SectionErrorBoundaryInner extends Component<
  SectionErrorBoundaryProps & {
    readonly defaultTitle: string
    readonly defaultDescription: string
    readonly defaultRetryLabel: string
    readonly defaultChunkTitle: string
    readonly defaultChunkDesc: string
    readonly defaultReloadLabel: string
  },
  BoundaryState
> {
  override state: BoundaryState = { error: null }

  static getDerivedStateFromError(error: unknown): BoundaryState {
    return {
      error: error instanceof Error ? error : new Error(String(error)),
    }
  }

  override componentDidCatch(error: Error, info: ErrorInfo): void {
    this.props.onError?.(error, info)
    if (isDynamicImportChunkError(error)) {
      this.props.onChunkError?.(error)
    }
  }

  override componentDidUpdate(prevProps: SectionErrorBoundaryProps, prevState: BoundaryState): void {
    if (prevState.error && this.state.error && keysChanged(prevProps.resetKeys, this.props.resetKeys)) {
      this.setState({ error: null })
    }
  }

  private readonly handleReset = () => {
    this.props.onReset?.()
    this.setState({ error: null })
  }

  override render(): ReactNode {
    const { error } = this.state
    if (!error) {
      return this.props.children
    }

    const isChunk = isDynamicImportChunkError(error)
    if (this.props.fallback) {
      return this.props.fallback({ error, isChunkError: isChunk, reset: this.handleReset })
    }

    return (
      <ErrorState
        compact={this.props.compact}
        testId={this.props.testId ?? 'section-error-boundary'}
        title={this.props.title ?? (isChunk ? this.props.defaultChunkTitle : this.props.defaultTitle)}
        description={
          this.props.description ??
          (isChunk ? this.props.defaultChunkDesc : this.props.defaultDescription)
        }
        retryLabel={
          this.props.retryLabel ??
          (isChunk ? this.props.defaultReloadLabel : this.props.defaultRetryLabel)
        }
        onRetry={() => {
          if (isChunk && this.props.onChunkError?.(error)) {
            return
          }
          this.handleReset()
        }}
      />
    )
  }
}

/**
 * Local widget & section fault-isolation boundary:
 * - Contains unexpected render/lifecycle errors inside a borderless `ErrorState` card so the
 *   surrounding community shell, TopBar, and floating capsule Dock remain 100% interactive.
 * - Automatically recognizes post-deploy `ChunkLoadError` version drift and delegates to `onChunkError`.
 */
export function SectionErrorBoundary(props: SectionErrorBoundaryProps) {
  const messages = useDesignSystemMessages()
  return (
    <SectionErrorBoundaryInner
      {...props}
      defaultTitle={messages.errorSectionTitle}
      defaultDescription={messages.errorSectionDesc}
      defaultRetryLabel={messages.retry}
      defaultChunkTitle={messages.errorVersionSkewTitle}
      defaultChunkDesc={messages.errorVersionSkewDesc}
      defaultReloadLabel={messages.errorReloadApp}
    />
  )
}
