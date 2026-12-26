import { createKanriClient, type KanriClient } from '@kanri/contracts-sdk'
import { DesignSystemProvider, type DesignSystemLinkRenderer } from '@kanri/design-system'
import type { HostPorts } from '@kanri/host-ports'
import type { SupportedLocale } from '@kanri/i18n'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import enDict from '../../locales/en.json'
import jaDict from '../../locales/ja.json'
import koDict from '../../locales/ko.json'
import zhHansDict from '../../locales/zh-Hans.json'
import zhHantDict from '../../locales/zh-Hant.json'
import { ActiveEngineBudget } from './engineBudget.ts'

export type SuiteKind = 'doc' | 'form' | 'bitable' | 'sheet' | 'whiteboard' | 'mindnote' | 'drive' | 'ai' | 'inbox' | 'tasks' | 'calendar' | 'templates' | 'settings' | 'home'

export interface WorkspaceTab {
  readonly id: string
  readonly title: string
  readonly href: string
  readonly suiteKind: SuiteKind
  readonly pinned?: boolean
  readonly offlineDraft?: boolean
  readonly spaceId?: string
  readonly nodeId?: string
}

export interface SidePeekState {
  readonly open: boolean
  readonly title: string
  readonly href: string
  readonly suiteKind: SuiteKind
  readonly spaceId?: string
  readonly nodeId?: string
  readonly recordId?: string
  readonly blockId?: string
}

export interface PageTreeNode {
  readonly nodeId: string
  readonly spaceId: string
  readonly parentId?: string
  readonly title: string
  readonly suiteKind: 'doc' | 'form' | 'bitable' | 'sheet' | 'whiteboard' | 'mindnote'
  readonly icon?: string
  readonly offlineDraft?: boolean
  readonly children?: readonly PageTreeNode[]
}

const SHELL_DICTS: Record<SupportedLocale, Record<string, string>> = {
  'zh-Hans': zhHansDict,
  'zh-Hant': zhHantDict,
  en: enDict,
  ja: jaDict,
  ko: koDict,
}

export interface AppShellContextValue {
  readonly ports: HostPorts
  readonly client: KanriClient
  readonly locale: SupportedLocale
  readonly setLocale: (next: SupportedLocale) => void
  readonly t: (key: string, params?: Record<string, string | number>) => string
  readonly networkStatus: 'online' | 'offline'
  readonly routeLoading: boolean
  readonly tabs: readonly WorkspaceTab[]
  readonly activeTabId: string
  readonly openTab: (tab: WorkspaceTab, options?: { inSplit?: boolean }) => void
  readonly closeTab: (tabId: string) => void
  readonly activateTab: (tabId: string) => void
  readonly togglePinTab: (tabId: string) => void
  readonly reorderTabs: (fromIndex: number, toIndex: number) => void
  readonly splitTabId: string | null
  readonly splitRatio: number
  readonly setSplitRatio: (ratio: number) => void
  readonly closeSplit: () => void
  readonly swapSplit: () => void
  readonly sidePeek: SidePeekState | null
  readonly openSidePeek: (state: Omit<SidePeekState, 'open'>) => void
  readonly closeSidePeek: () => void
  readonly engineBudget: ActiveEngineBudget
  readonly unreadInboxCount: number
  readonly setUnreadInboxCount: (count: number) => void
}

const AppShellContext = createContext<AppShellContextValue | null>(null)

export interface AppShellProviderProps {
  readonly ports: HostPorts
  readonly initialLocale?: SupportedLocale
  readonly renderLink?: DesignSystemLinkRenderer
  readonly routeLoading?: boolean
  readonly children: ReactNode
}

const TABS_STORAGE_KEY = 'workspace:tabs:v2'

export function AppShellProvider({
  ports,
  initialLocale = 'zh-Hans',
  renderLink,
  routeLoading = false,
  children,
}: AppShellProviderProps) {
  const [locale, setLocaleState] = useState<SupportedLocale>(initialLocale)
  const [networkStatus, setNetworkStatus] = useState<'online' | 'offline'>(() =>
    ports.navigation.isOnline() ? 'online' : 'offline',
  )
  const [tabs, setTabs] = useState<WorkspaceTab[]>(() => {
    const persisted = ports.storage.peekJSON?.<{ tabs?: WorkspaceTab[] }>(TABS_STORAGE_KEY)
    if (persisted?.tabs && persisted.tabs.length > 0) return persisted.tabs
    return [{ id: 'tab-home', title: SHELL_DICTS[initialLocale]['nav.home'] ?? 'Home', href: '/', suiteKind: 'home', pinned: true }]
  })
  const [activeTabId, setActiveTabId] = useState<string>(() => tabs[0]?.id ?? 'tab-home')
  const [splitTabId, setSplitTabId] = useState<string | null>(null)
  const [splitRatio, setSplitRatioState] = useState<number>(0.5)
  const [sidePeek, setSidePeek] = useState<SidePeekState | null>(null)
  const [unreadInboxCount, setUnreadInboxCount] = useState<number>(0)
  const [engineBudget] = useState(() => new ActiveEngineBudget())
  const [client] = useState(() => createKanriClient({ ports }))

  useEffect(() => {
    return ports.navigation.subscribeConnectivity(online => {
      setNetworkStatus(online ? 'online' : 'offline')
    })
  }, [ports.navigation])

  useEffect(() => {
    void ports.storage.setJSON(TABS_STORAGE_KEY, { tabs, activeTabId, splitTabId, splitRatio }).catch(() => {})
  }, [ports.storage, tabs, activeTabId, splitTabId, splitRatio])

  const setLocale = useCallback(
    (next: SupportedLocale) => {
      setLocaleState(next)
      if (typeof document !== 'undefined') {
        document.documentElement.lang = next
      }
      void ports.storage.setJSON('ui:locale:v1', next).catch(() => {})
    },
    [ports.storage],
  )

  const t = useCallback(
    (key: string, params?: Record<string, string | number>) => {
      const dict = SHELL_DICTS[locale] ?? SHELL_DICTS['zh-Hans']
      let template = dict[key] ?? SHELL_DICTS.en[key] ?? key
      if (params) {
        for (const [k, v] of Object.entries(params)) {
          template = template.replaceAll(`{${k}}`, String(v))
        }
      }
      return template
    },
    [locale],
  )

  const openTab = useCallback((tab: WorkspaceTab, options?: { inSplit?: boolean }) => {
    setTabs(prev => {
      const exists = prev.some(item => item.id === tab.id)
      if (exists) {
        return prev.map(item => (item.id === tab.id ? { ...item, ...tab } : item))
      }
      return [...prev, tab]
    })
    if (options?.inSplit) {
      setSplitTabId(tab.id)
    } else {
      setActiveTabId(tab.id)
    }
  }, [])

  const closeTab = useCallback(
    (tabId: string) => {
      engineBudget.hibernate(tabId)
      setTabs(prev => {
        const next = prev.filter(item => item.id !== tabId)
        if (next.length === 0) {
          return [{ id: 'tab-home', title: t('nav.home'), href: '/', suiteKind: 'home', pinned: true }]
        }
        if (activeTabId === tabId) {
          setActiveTabId(next[next.length - 1]?.id ?? 'tab-home')
        }
        return next
      })
      if (splitTabId === tabId) {
        setSplitTabId(null)
      }
    },
    [activeTabId, engineBudget, splitTabId, t],
  )

  const activateTab = useCallback((tabId: string) => {
    setActiveTabId(tabId)
  }, [])

  const togglePinTab = useCallback((tabId: string) => {
    setTabs(prev => {
      const updated = prev.map(item => (item.id === tabId ? { ...item, pinned: !item.pinned } : item))
      const pinned = updated.filter(item => item.pinned)
      const unpinned = updated.filter(item => !item.pinned)
      return [...pinned, ...unpinned]
    })
  }, [])

  const reorderTabs = useCallback((fromIndex: number, toIndex: number) => {
    setTabs(prev => {
      if (fromIndex < 0 || toIndex < 0 || fromIndex >= prev.length || toIndex >= prev.length) return prev
      const next = [...prev]
      const [moved] = next.splice(fromIndex, 1)
      if (moved) next.splice(toIndex, 0, moved)
      return next
    })
  }, [])

  const setSplitRatio = useCallback((ratio: number) => {
    setSplitRatioState(Math.min(0.75, Math.max(0.25, ratio)))
  }, [])

  const closeSplit = useCallback(() => {
    if (splitTabId) engineBudget.hibernate(splitTabId)
    setSplitTabId(null)
  }, [engineBudget, splitTabId])

  const swapSplit = useCallback(() => {
    if (!splitTabId) return
    const prevActive = activeTabId
    setActiveTabId(splitTabId)
    setSplitTabId(prevActive)
  }, [activeTabId, splitTabId])

  const openSidePeek = useCallback((state: Omit<SidePeekState, 'open'>) => {
    setSidePeek({ ...state, open: true })
  }, [])

  const closeSidePeek = useCallback(() => {
    setSidePeek(null)
  }, [])

  const value = useMemo<AppShellContextValue>(
    () => ({
      ports,
      client,
      locale,
      setLocale,
      t,
      networkStatus,
      routeLoading,
      tabs,
      activeTabId,
      openTab,
      closeTab,
      activateTab,
      togglePinTab,
      reorderTabs,
      splitTabId,
      splitRatio,
      setSplitRatio,
      closeSplit,
      swapSplit,
      sidePeek,
      openSidePeek,
      closeSidePeek,
      engineBudget,
      unreadInboxCount,
      setUnreadInboxCount,
    }),
    [
      ports,
      client,
      locale,
      setLocale,
      t,
      networkStatus,
      routeLoading,
      tabs,
      activeTabId,
      openTab,
      closeTab,
      activateTab,
      togglePinTab,
      reorderTabs,
      splitTabId,
      splitRatio,
      setSplitRatio,
      closeSplit,
      swapSplit,
      sidePeek,
      openSidePeek,
      closeSidePeek,
      engineBudget,
      unreadInboxCount,
    ],
  )

  return (
    <DesignSystemProvider ports={ports} locale={locale} renderLink={renderLink}>
      <AppShellContext.Provider value={value}>{children}</AppShellContext.Provider>
    </DesignSystemProvider>
  )
}

export function useAppShell(): AppShellContextValue {
  const ctx = useContext(AppShellContext)
  if (!ctx) {
    throw new Error('useAppShell must be used inside AppShellProvider')
  }
  return ctx
}
