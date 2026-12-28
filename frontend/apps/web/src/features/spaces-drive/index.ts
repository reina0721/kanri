// Ensure 5-locale supplemental bundles are registered
export { ensureSpacesDriveI18n } from './i18n'

// Core Types & API
export * from './types'
export * from './api'

// Upload Engine, .kanriignore 4-layer Rules, Preflight & Virtualized Queue
export * from './upload/ignoreRules'
export * from './upload/fileDropPaste'
export * from './upload/uploadManager'
export { IgnoreRulesEditor, type IgnoreRulesEditorProps } from './upload/IgnoreRulesEditor'
export {
  UploadPreflightDialog,
  type UploadPreflightDialogProps,
  type UploadPreflightPayload,
} from './upload/UploadPreflightDialog'
export { UploadQueuePanel } from './upload/UploadQueuePanel'

// Workspace Components
export { ProgressBar } from './components/ProgressBar'
export { RetentionBadges, useSpaceRetentionStatus } from './components/RetentionBadges'
export { FolderPickerDialog, type FolderPickerDialogProps } from './components/FolderPickerDialog'
export {
  BatchTagsDialog,
  type BatchTagsDialogProps,
  type BatchTagsSubmission,
} from './components/BatchTagsDialog'
export {
  ImportWizardDialog,
  type ImportWizardDialogProps,
} from './components/ImportWizardDialog'
export {
  NewFromTemplateModal,
  type NewFromTemplateModalProps,
} from './components/NewFromTemplateModal'
export {
  ManageTemplatesDialog,
  SpaceTemplatesManager,
} from './components/ManageTemplatesDialog'
export {
  SpaceOverviewPortal,
  type SpaceOverviewPortalProps,
} from './components/SpaceOverviewPortal'

// Flagship Folder Workspace View
export {
  FolderWorkspaceView,
  type FolderWorkspaceViewProps,
} from './FolderWorkspaceView'

// Governance, Trash & Hub Views
export { SpacesDirectoryView } from './views/SpacesDirectoryView'
export { PersonalDriveView } from './views/PersonalDriveView'
export { SpaceOverviewView } from './views/SpaceOverviewView'
export { SpaceTrashView } from './views/SpaceTrashView'
export { SpaceSettingsView } from './views/SpaceSettingsView'
export { RecentFilesView } from './views/RecentFilesView'
export { SharesHubView } from './views/SharesHubView'
export { TagsBrowserView } from './views/TagsBrowserView'
