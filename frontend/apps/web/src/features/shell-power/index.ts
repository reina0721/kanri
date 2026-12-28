export { registerShellPowerI18n } from './i18n'

export {
  SYSTEM_ROUTE_LABEL_KEYS,
  normalizeWorkspacePath,
  isWorkspaceTrackablePath,
  parseWorkspaceRoute,
  resolveTabDisplayTitle,
  type SystemRouteId,
  type WorkspaceTabKind,
  type ParsedWorkspaceRoute,
} from './routeMeta'

export {
  HOME_TAB_ID,
  useWorkspaceTabsStore,
  type WorkspaceTab,
  type VisitRouteMeta,
  type SplitMeta,
  type SplitPaneFocus,
  type WorkspaceTabsState,
} from './tabsStore'

export { useWorkspaceTabsSync } from './useWorkspaceTabsSync'
export { WorkspaceRouteIcon } from './routeIcon'

export {
  shouldOpenInSplitFromClick,
  extractWorkspaceHrefFromAnchor,
  handleAltClickLink,
  useAltClickSplitInterceptor,
} from './altClick'

export {
  WorkspaceTabStrip,
  type WorkspaceTabStripProps,
} from './WorkspaceTabStrip'

export {
  SplitSecondaryPane,
  type SplitSecondaryPaneProps,
} from './SplitSecondaryPane'

export {
  SplitWorkspaceContainer,
  type SplitWorkspaceContainerProps,
} from './SplitWorkspaceContainer'

export {
  WorkspaceTabAndSplitHost,
  type WorkspaceTabAndSplitHostProps,
} from './WorkspaceTabAndSplitHost'

export {
  KeyboardShortcutsModal,
  KeyboardShortcutsDialog,
  useKeyboardShortcutsModalStore,
  isEditableEventTarget,
  type KeyboardShortcutsModalProps,
  type ShortcutCategory,
  type ShortcutItem,
} from './KeyboardShortcutsModal'

export {
  EmployeeProfileCard,
  type EmployeeProfileCardProps,
} from './EmployeeProfileCard'

export {
  fetchEmployeeProfile,
  prefetchEmployeeProfile,
  getCachedEmployeeProfile,
  cacheEmployeeProfile,
  type EmployeeDirectoryProfile,
  type EmployeeLookupInput,
} from './employeeProfileApi'

export {
  SIDE_PEEK_DEFAULT_WIDTH,
  SIDE_PEEK_MIN_WIDTH,
  SIDE_PEEK_MAX_WIDTH,
  useSidePeekStore,
  isSidePeekEnabled,
  openInSidePeekIfEnabled,
  type SidePeekNodeTarget,
  type SidePeekRouteTarget,
  type SidePeekTarget,
  type NonNullSidePeekTarget,
  type SidePeekState,
  type SidePeekSiteConfigLike,
  type OpenInSidePeekOptions,
} from './sidePeekStore'
