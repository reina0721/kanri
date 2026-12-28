'use client'

import './i18n'

export {
  CloudDocEditorView,
  type CloudDocEditorViewProps,
} from './components/CloudDocEditorView'

export {
  RichDocMiniEditor,
  type RichDocMiniEditorProps,
} from './components/RichDocMiniEditor'

export {
  DocumentReactionsBar,
  type DocumentReactionsBarProps,
} from './components/DocumentReactionsBar'

export {
  TrackChangesDrawer,
  type TrackChangesDrawerProps,
} from './components/TrackChangesDrawer'

export {
  ConflictMergeModal,
  type ConflictMergeModalProps,
} from './components/ConflictMergeModal'

export {
  PresentationModeOverlay,
  type PresentationModeOverlayProps,
} from './components/PresentationModeOverlay'

export {
  WikiReadCanvas,
  type WikiReadCanvasProps,
} from './components/WikiReadCanvas'

export {
  MiniTocRail,
  type MiniTocRailProps,
} from './components/MiniTocRail'

export {
  KanriYjsProvider,
  pickCollabUserColor,
  type CollabConnectionStatus,
  type CollabPeerState,
  type CollabStatusSnapshot,
  type CollabViewportHint,
  type KanriYjsProviderOptions,
} from './utils/yjsProvider'

export { ensureCloudDocsI18n } from './i18n'
