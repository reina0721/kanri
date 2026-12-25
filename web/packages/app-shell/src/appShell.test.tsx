import { describe, expect, it, beforeEach } from 'vitest'
import {
  ACTIVE_ENGINE_CAP,
  inferSuiteKind,
  stripCloudSuffix,
  useWorkspaceTabsStore,
} from './tabsStore.ts'

describe('@kanri/app-shell workspace tabs, split view, and memory engine cap', () => {
  beforeEach(() => {
    useWorkspaceTabsStore.setState({
      tabs: [],
      primaryTabId: null,
      splitTabId: null,
      splitRatio: 0.5,
      sidePeek: null,
    })
  })

  it('strips cloud-native suffixes cleanly while preserving natural titles', () => {
    expect(stripCloudSuffix('Architecture Spec.kdoc')).toBe('Architecture Spec')
    expect(stripCloudSuffix('Q4 Survey.kform')).toBe('Q4 Survey')
    expect(stripCloudSuffix('Roadmap.kbase')).toBe('Roadmap')
    expect(stripCloudSuffix('Budget.ksheet')).toBe('Budget')
    expect(stripCloudSuffix('System Map.kboard')).toBe('System Map')
    expect(stripCloudSuffix('Feature Tree.kmind')).toBe('Feature Tree')
    expect(inferSuiteKind('Survey.kform')).toBe('form')
    expect(inferSuiteKind('Feature Tree.kmind')).toBe('mindnote')
  })

  it('caps active mounted heavy engine instances to ACTIVE_ENGINE_CAP even with 12 open tabs', () => {
    const store = useWorkspaceTabsStore.getState()
    for (let i = 1; i <= 12; i++) {
      store.openTab(
        {
          id: `sp1:n${i}`,
          spaceId: 'sp1',
          nodeId: `n${i}`,
          title: `Doc ${i}.kdoc`,
          suiteKind: 'doc',
          routePath: `/s/sp1/n/n${i}`,
        },
        'new-tab',
      )
    }
    expect(useWorkspaceTabsStore.getState().tabs).toHaveLength(12)
    store.setSplitTab('sp1:n3')
    const mounted = useWorkspaceTabsStore.getState().getMountedTabIds()
    expect(mounted.length).toBeLessThanOrEqual(ACTIVE_ENGINE_CAP)
    expect(mounted).toEqual(['sp1:n12', 'sp1:n3'])
  })

  it('supports Side Peek pinning to Split View and promoting to full tab', () => {
    const store = useWorkspaceTabsStore.getState()
    store.openTab({ id: 'sp1:n1', title: 'Main.kdoc', suiteKind: 'doc', routePath: '/s/sp1/n/n1' }, 'new-tab')
    store.openSidePeek({
      title: 'Survey',
      routePath: '/s/sp1/n/n2',
      spaceId: 'sp1',
      nodeId: 'n2',
      suiteKind: 'form',
    })
    store.pinSidePeekToSplit()
    expect(useWorkspaceTabsStore.getState().sidePeek).toBeNull()
    expect(useWorkspaceTabsStore.getState().splitTabId).toBe('sp1:n2')
  })
})
