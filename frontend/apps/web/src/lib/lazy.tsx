import {
  lazy,
  Suspense,
  type ComponentType,
  type ReactElement,
} from 'react'

export interface LazyClientOptions {
  loading?: ComponentType
}

type LazyLoader<P> = () => Promise<ComponentType<P> | { default: ComponentType<P> }>

/**
 * Drop-in client-only lazy component wrapper powered by React.lazy + Suspense.
 * Accepts loaders resolving either a default-exported module or a bare component.
 */
export function lazyClient<P extends object = Record<string, never>>(
  loader: LazyLoader<P>,
  options?: LazyClientOptions,
): ComponentType<P> {
  const LazyComponent = lazy(async () => {
    const mod = await loader()
    if (typeof mod === 'function' || (typeof mod === 'object' && mod !== null && '$$typeof' in mod)) {
      return { default: mod as ComponentType<P> }
    }
    return { default: (mod as { default: ComponentType<P> }).default }
  })

  const Loading = options?.loading

  function LazyClientWrapper(props: P): ReactElement {
    return (
      <Suspense fallback={Loading ? <Loading /> : null}>
        <LazyComponent {...props} />
      </Suspense>
    )
  }

  LazyClientWrapper.displayName = 'LazyClientWrapper'
  return LazyClientWrapper
}
