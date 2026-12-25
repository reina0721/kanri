import type { SpaceNode } from '@kanri/contracts-sdk'
import { create } from 'zustand'

export type DrawerState =
  | { type: null }
  | { type: 'acl'; spaceId: string; node?: SpaceNode | null }
  | {
      type: 'history'
      spaceId: string
      node?: SpaceNode | null
      initialTab?: 'versions' | 'activity' | 'sync'
    }
  | { type: 'share'; spaceId: string; node: SpaceNode }
  | {
      type: 'approvals'
      spaceId?: string | null
      initialTab?: 'pending_my_review' | 'submitted' | 'space'
    }
  | {
      type: 'comments'
      spaceId: string
      node: SpaceNode
      initialQuote?: string | null
      initialVersionNo?: number | null
      highlightCommentId?: string | null
    }
  | { type: 'notifications' }
  | { type: 'ai'; spaceId?: string | null }
  | { type: 'feedback'; initialTab?: 'submit' | 'mine'; feedbackId?: string | null }

interface DrawersStore {
  active: DrawerState
  openAcl: (spaceId: string, node?: SpaceNode | null) => void
  openHistory: (
    spaceId: string,
    node?: SpaceNode | null,
    initialTab?: 'versions' | 'activity' | 'sync',
  ) => void
  openShare: (spaceId: string, node: SpaceNode) => void
  openApprovals: (
    spaceId?: string | null,
    initialTab?: 'pending_my_review' | 'submitted' | 'space',
  ) => void
  openComments: (
    spaceId: string,
    node: SpaceNode,
    options?: {
      initialQuote?: string | null
      initialVersionNo?: number | null
      highlightCommentId?: string | null
    },
  ) => void
  openNotifications: () => void
  openAi: (spaceId?: string | null) => void
  openFeedback: (initialTab?: 'submit' | 'mine', feedbackId?: string | null) => void
  close: () => void
}

export const useDrawersStore = create<DrawersStore>((set) => ({
  active: { type: null },
  openAcl: (spaceId, node = null) => set({ active: { type: 'acl', spaceId, node } }),
  openHistory: (spaceId, node = null, initialTab) =>
    set({ active: { type: 'history', spaceId, node, initialTab } }),
  openShare: (spaceId, node) => set({ active: { type: 'share', spaceId, node } }),
  openApprovals: (spaceId = null, initialTab = 'pending_my_review') =>
    set({ active: { type: 'approvals', spaceId, initialTab } }),
  openComments: (spaceId, node, options) =>
    set({
      active: {
        type: 'comments',
        spaceId,
        node,
        initialQuote: options?.initialQuote ?? null,
        initialVersionNo: options?.initialVersionNo ?? null,
        highlightCommentId: options?.highlightCommentId ?? null,
      },
    }),
  openNotifications: () => set({ active: { type: 'notifications' } }),
  openAi: (spaceId = null) => set({ active: { type: 'ai', spaceId } }),
  openFeedback: (initialTab = 'submit', feedbackId = null) =>
    set({ active: { type: 'feedback', initialTab, feedbackId } }),
  close: () => set({ active: { type: null } }),
}))
