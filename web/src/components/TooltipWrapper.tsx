import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@kanri/design-system/office'
import { useIsMobile } from '@/lib/useIsMobile'
import clsx from 'clsx'
import { cloneElement, isValidElement, type ReactElement, type ReactNode } from 'react'

type Props = {
  label: string
  children: ReactNode
  parentClassName?: string
  side?: 'left' | 'right' | 'top' | 'bottom'
  align?: 'start' | 'center' | 'end'
  asChild?: boolean
}

function withAccessibleLabel(children: ReactNode, label: string): ReactNode {
  if (!label || !isValidElement(children)) return children
  const props = children.props as Record<string, unknown>
  if (props['aria-label'] || props['aria-labelledby']) return children
  return cloneElement(children as ReactElement<Record<string, unknown>>, {
    'aria-label': label,
  })
}

export function TooltipWrapper({
  label,
  children,
  side,
  align,
  parentClassName,
  asChild = false,
}: Props) {
  const tooltipSide = side || 'top'
  const tooltipAlign = align || 'start'
  const isMobile = useIsMobile()
  const labeledChildren = withAccessibleLabel(children, label)

  if (isMobile) {
    return asChild ? (
      <>{labeledChildren}</>
    ) : (
      <div className={clsx('flex', parentClassName)}>{labeledChildren}</div>
    )
  }

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        {asChild ? (
          labeledChildren
        ) : (
          <div className={clsx('flex', parentClassName)}>{labeledChildren}</div>
        )}
      </TooltipTrigger>
      <TooltipContent
        side={tooltipSide}
        align={tooltipAlign}
        className={clsx(
          'tooltip-wrapper__content',
          'z-30 rounded-sm border px-2 py-1 text-xs shadow-sm',
          'bg-tooltip border-tooltip-border text-tooltip-text',
        )}
      >
        {label}
      </TooltipContent>
    </Tooltip>
  )
}
