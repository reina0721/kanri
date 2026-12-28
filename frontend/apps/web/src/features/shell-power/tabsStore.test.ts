import { beforeEach, describe, expect, it } from 'vitest'
import {
  HOME_TAB_ID,
  MAX_NAV_STACK,
  MAX_UNPINNED_TABS,
  useWorkspaceTabsStore,
} from './tabsStore'

function resetStoreAndStorage() {
  window.localStorage.clear()
  useWorkspaceTabsStore.setState({
    activeAccountId: null,
    tabs: [
      {
        id: HOME_TAB_ID,
        href: '/',
        canonicalPath: '/',
        kind: 'system',
        systemRouteId: 'home',
        title: '',
        pinned: true,
        lastVisitedAt: 0,
      },
    ],
    activeTabId: HOME_TAB_ID,
    hydrated: false,
    navStack: [],
    navIndex: -1,
    navigatingHistory: false,
    splitHref: null,
    splitTitle: null,
    splitSpaceId: undefined,
    splitSpaceName: undefined,
    splitNodeId: undefined,
    splitNodeName: undefined,
    splitNodeKind: undefined,
    splitMimeType: undefined,
    splitRatio: 50,
    splitFocusPane: 'left',
  })
}

describe('useWorkspaceTabsStore', () => {
  beforeEach(() => {
    resetStoreAndStorage()
  })

  describe('account-scoped persistence', () => {
    it('isolates persisted tabs by accountId and never leaks tabs across account switches', () => {
      const store = useWorkspaceTabsStore.getState()

      store.setActiveAccount('acct-alice')
      store.visitRoute('/s/sp-1/node-alpha', { title: 'Alice Doc' })
      store.visitRoute('/inbox', { title: 'Inbox' })

      expect(window.localStorage.getItem('kanri-workspace-tabs-v3:acct-alice')).toContain('node-alpha')
      expect(window.localStorage.getItem('kanri-workspace-tabs-v3:acct-bob')).toBeNull()

      // Switching to Bob must immediately clear Alice's tabs and load Bob's clean state
      useWorkspaceTabsStore.getState().setActiveAccount('acct-bob')
      const bobState = useWorkspaceTabsStore.getState()
      expect(bobState.activeAccountId).toBe('acct-bob')
      expect(bobState.tabs.map((t) => t.id)).toEqual([HOME_TAB_ID])

      bobState.visitRoute('/s/sp-2/node-beta', { title: 'Bob Doc' })
      expect(window.localStorage.getItem('kanri-workspace-tabs-v3:acct-bob')).toContain('node-beta')
      expect(window.localStorage.getItem('kanri-workspace-tabs-v3:acct-bob')).not.toContain('node-alpha')

      // Switching back to Alice restores Alice's tabs without Bob's tabs
      useWorkspaceTabsStore.getState().setActiveAccount('acct-alice')
      const aliceRestored = useWorkspaceTabsStore.getState()
      expect(aliceRestored.tabs.some((t) => t.nodeId === 'node-alpha')).toBe(true)
      expect(aliceRestored.tabs.some((t) => t.nodeId === 'node-beta')).toBe(false)

      // Signing out clears in-memory tabs while preserving persisted per-account storage
      useWorkspaceTabsStore.getState().setActiveAccount(null)
      expect(useWorkspaceTabsStore.getState().tabs.map((t) => t.id)).toEqual([HOME_TAB_ID])
      expect(window.localStorage.getItem('kanri-workspace-tabs-v3:acct-alice')).toContain('node-alpha')
    })
  })

  describe('12-tab unpinned LRU cap', () => {
    it('caps unpinned tabs to 12 and evicts the oldest unpinned inactive tabs first', () => {
      const store = useWorkspaceTabsStore.getState()
      store.setActiveAccount('acct-lru')

      // Pin one extra tab to verify pinned tabs do not reduce the 12 unpinned slots
      const pinnedTab = store.visitRoute('/s/sp-1/pinned-doc', { title: 'Pinned' })!
      useWorkspaceTabsStore.getState().togglePinTab(pinnedTab.id)

      // Visit 15 unpinned nodes sequentially (node-1 .. node-15)
      for (let i = 1; i <= 15; i += 1) {
        useWorkspaceTabsStore.getState().visitRoute(`/s/sp-1/node-${i}`, { title: `Doc ${i}` })
      }

      const state = useWorkspaceTabsStore.getState()
      const unpinned = state.tabs.filter((t) => !t.pinned)
      expect(unpinned).toHaveLength(MAX_UNPINNED_TABS)
      expect(MAX_UNPINNED_TABS).toBe(12)

      // Oldest 3 unpinned tabs (node-1, node-2, node-3) should be evicted; node-4..node-15 retained
      const retainedNodeIds = unpinned.map((t) => t.nodeId)
      expect(retainedNodeIds).not.toContain('node-1')
      expect(retainedNodeIds).not.toContain('node-2')
      expect(retainedNodeIds).not.toContain('node-3')
      expect(retainedNodeIds[0]).toBe('node-4')
      expect(retainedNodeIds[retainedNodeIds.length - 1]).toBe('node-15')

      // Pinned tab and Home tab remain intact
      expect(state.tabs.some((t) => t.id === HOME_TAB_ID)).toBe(true)
      expect(state.tabs.some((t) => t.nodeId === 'pinned-doc' && t.pinned)).toBe(true)

      // Revisiting node-4 refreshes its recency so node-5 is evicted on next open instead of node-4
      useWorkspaceTabsStore.getState().visitRoute('/s/sp-1/node-4', { title: 'Doc 4' })
      useWorkspaceTabsStore.getState().visitRoute('/s/sp-1/node-16', { title: 'Doc 16' })
      const afterRefreshIds = useWorkspaceTabsStore
        .getState()
        .tabs.filter((t) => !t.pinned)
        .map((t) => t.nodeId)
      expect(afterRefreshIds).toContain('node-4')
      expect(afterRefreshIds).not.toContain('node-5')
      expect(afterRefreshIds).toContain('node-16')
    })
  })

  describe('bounded navigation history stack', () => {
    it('supports Back/Forward cursor transitions without duplicating history entries', () => {
      const s = useWorkspaceTabsStore.getState()
      expect(s.canGoBack()).toBe(false)
      expect(s.canGoForward()).toBe(false)

      s.recordNavigation('/')
      s.recordNavigation('/spaces')
      s.recordNavigation('/s/sp-1/doc-a')
      // Consecutive duplicate is ignored
      s.recordNavigation('/s/sp-1/doc-a')

      expect(useWorkspaceTabsStore.getState().navStack).toEqual(['/', '/spaces', '/s/sp-1/doc-a'])
      expect(useWorkspaceTabsStore.getState().navIndex).toBe(2)
      expect(useWorkspaceTabsStore.getState().canGoBack()).toBe(true)
      expect(useWorkspaceTabsStore.getState().canGoForward()).toBe(false)

      // Press Back -> '/spaces'; subsequent recordNavigation from router listener must NOT push a duplicate
      const backTarget = useWorkspaceTabsStore.getState().goBack()
      expect(backTarget).toBe('/spaces')
      expect(useWorkspaceTabsStore.getState().navIndex).toBe(1)
      expect(useWorkspaceTabsStore.getState().navigatingHistory).toBe(true)

      useWorkspaceTabsStore.getState().recordNavigation('/spaces')
      expect(useWorkspaceTabsStore.getState().navStack).toEqual(['/', '/spaces', '/s/sp-1/doc-a'])
      expect(useWorkspaceTabsStore.getState().navIndex).toBe(1)
      expect(useWorkspaceTabsStore.getState().navigatingHistory).toBe(false)
      expect(useWorkspaceTabsStore.getState().canGoBack()).toBe(true)
      expect(useWorkspaceTabsStore.getState().canGoForward()).toBe(true)

      // Press Forward -> '/s/sp-1/doc-a'
      const forwardTarget = useWorkspaceTabsStore.getState().goForward()
      expect(forwardTarget).toBe('/s/sp-1/doc-a')
      useWorkspaceTabsStore.getState().recordNavigation('/s/sp-1/doc-a')
      expect(useWorkspaceTabsStore.getState().navStack).toEqual(['/', '/spaces', '/s/sp-1/doc-a'])
      expect(useWorkspaceTabsStore.getState().navIndex).toBe(2)
      expect(useWorkspaceTabsStore.getState().canGoForward()).toBe(false)

      // Navigating to a brand-new route from the middle truncates forward history
      useWorkspaceTabsStore.getState().goBack()
      useWorkspaceTabsStore.getState().recordNavigation('/spaces')
      useWorkspaceTabsStore.getState().recordNavigation('/inbox')
      expect(useWorkspaceTabsStore.getState().navStack).toEqual(['/', '/spaces', '/inbox'])
      expect(useWorkspaceTabsStore.getState().navIndex).toBe(2)
      expect(useWorkspaceTabsStore.getState().canGoForward()).toBe(false)
    })

    it('caps navStack at 50 entries', () => {
      for (let i = 1; i <= 65; i += 1) {
        useWorkspaceTabsStore.getState().recordNavigation(`/s/sp-1/n-${i}`)
      }
      const state = useWorkspaceTabsStore.getState()
      expect(state.navStack).toHaveLength(MAX_NAV_STACK)
      expect(MAX_NAV_STACK).toBe(50)
      expect(state.navIndex).toBe(49)
      expect(state.navStack[0]).toBe('/s/sp-1/n-16')
      expect(state.navStack[49]).toBe('/s/sp-1/n-65')
    })
  })
})
