'use client'

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

export interface NodeShellHeaderSlotPayload {
  actions?: ReactNode
  status?: ReactNode
}

export interface NodeShellHeaderSlotActions {
  setStageSlot: (slot: NodeShellHeaderSlotPayload) => void
  clearStageSlot: () => void
}

export interface NodeShellHeaderSlotValue {
  stageActions: ReactNode
  stageStatus: ReactNode
}

export type NodeShellHeaderSlotContextValue = NodeShellHeaderSlotValue & NodeShellHeaderSlotActions

const NOOP_ACTIONS: NodeShellHeaderSlotActions = {
  setStageSlot: () => {},
  clearStageSlot: () => {},
}

const EMPTY_VALUE: NodeShellHeaderSlotValue = {
  stageActions: null,
  stageStatus: null,
}

const NodeShellHeaderSlotValueContext = createContext<NodeShellHeaderSlotValue>(EMPTY_VALUE)
const NodeShellHeaderSlotActionsContext = createContext<NodeShellHeaderSlotActions>(NOOP_ACTIONS)
const NodeShellHeaderSlotPresenceContext = createContext<boolean>(false)

const useIsomorphicLayoutEffect = typeof window !== 'undefined' ? useLayoutEffect : useEffect

/**
 * Provides a split value/actions context so active node stages (`CloudDocEditorView`,
 * `FilePreviewStage`, etc.) can project contextual controls and an optional inline
 * status pill into `NodeCollaborationShell`'s single 48px topbar without triggering
 * re-render storms in the registering stage component.
 */
export function NodeShellHeaderSlotProvider({ children }: { children: ReactNode }) {
  const [slot, setSlotState] = useState<NodeShellHeaderSlotValue>(EMPTY_VALUE)

  const setStageSlot = useCallback((next: NodeShellHeaderSlotPayload) => {
    const nextActions = next.actions ?? null
    const nextStatus = next.status ?? null
    setSlotState((prev) => {
      if (prev.stageActions === nextActions && prev.stageStatus === nextStatus) {
        return prev
      }
      return { stageActions: nextActions, stageStatus: nextStatus }
    })
  }, [])

  const clearStageSlot = useCallback(() => {
    setSlotState((prev) => {
      if (prev.stageActions === null && prev.stageStatus === null) {
        return prev
      }
      return EMPTY_VALUE
    })
  }, [])

  const actionsValue = useMemo<NodeShellHeaderSlotActions>(
    () => ({ setStageSlot, clearStageSlot }),
    [setStageSlot, clearStageSlot],
  )

  return (
    <NodeShellHeaderSlotPresenceContext.Provider value={true}>
      <NodeShellHeaderSlotActionsContext.Provider value={actionsValue}>
        <NodeShellHeaderSlotValueContext.Provider value={slot}>
          {children}
        </NodeShellHeaderSlotValueContext.Provider>
      </NodeShellHeaderSlotActionsContext.Provider>
    </NodeShellHeaderSlotPresenceContext.Provider>
  )
}

/**
 * Returns true when rendered inside a `NodeShellHeaderSlotProvider`
 * (e.g. `NodeCollaborationShell`'s unified 48px topbar).
 */
export function useHasNodeShellHeaderSlot(): boolean {
  return useContext(NodeShellHeaderSlotPresenceContext)
}

/**
 * Reads the current projected stage controls/status and stable mutators.
 * Intended for `NodeCollaborationShell`'s topbar renderer.
 */
export function useNodeShellHeaderSlot(): NodeShellHeaderSlotContextValue {
  const value = useContext(NodeShellHeaderSlotValueContext)
  const actions = useContext(NodeShellHeaderSlotActionsContext)
  return useMemo(
    () => ({
      stageActions: value.stageActions,
      stageStatus: value.stageStatus,
      setStageSlot: actions.setStageSlot,
      clearStageSlot: actions.clearStageSlot,
    }),
    [value.stageActions, value.stageStatus, actions.setStageSlot, actions.clearStageSlot],
  )
}

/**
 * Registers a node stage's contextual header actions and optional inline status pill
 * into the nearest `NodeShellHeaderSlotProvider`. Subscribes only to stable action
 * callbacks so updating the slot never re-renders the registering stage via context.
 */
export function useRegisterNodeShellHeaderSlot(actions: ReactNode, status?: ReactNode): void {
  const { setStageSlot, clearStageSlot } = useContext(NodeShellHeaderSlotActionsContext)

  useIsomorphicLayoutEffect(() => {
    setStageSlot({ actions, status })
  }, [setStageSlot, actions, status])

  useEffect(() => {
    return () => {
      clearStageSlot()
    }
  }, [clearStageSlot])
}
