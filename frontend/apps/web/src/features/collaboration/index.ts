import './i18n'

export { NodeCollaborationShell, type NodeCollaborationShellProps } from './NodeCollaborationShell'
export { CommentsPanel, type CommentsPanelProps } from './CommentsPanel'
export { HistoryAndDiffPanel, type HistoryAndDiffPanelProps } from './HistoryAndDiffPanel'
export {
  DiffViewerModal,
  DiffContent,
  computeDiffLinesFromText,
  type DiffViewerModalProps,
  type DiffContentProps,
} from './DiffViewerModal'
export { ApprovalsPanel, type ApprovalsPanelProps } from './ApprovalsPanel'
export { SubmitApprovalModal, type SubmitApprovalModalProps } from './SubmitApprovalModal'
export {
  BacklinksAndPropertiesPanel,
  type BacklinksAndPropertiesPanelProps,
} from './BacklinksAndPropertiesPanel'
export { NodeAiCopilotPanel, type NodeAiCopilotPanelProps } from './NodeAiCopilotPanel'
export { AclPermissionsDrawer, type AclPermissionsDrawerProps } from './AclPermissionsDrawer'
export { AccessRequestGateView, type AccessRequestGateViewProps } from './AccessRequestGateView'
export { ShareModal, type ShareModalProps } from './ShareModal'
export {
  PublicShareLandingView,
  type PublicShareLandingViewProps,
  type SharePreviewRenderContext,
} from './PublicShareLandingView'
export { DocumentMetadataBar, type DocumentMetadataBarProps } from './DocumentMetadataBar'
export { LockBadgeBar, type LockBadgeBarProps } from './LockBadgeBar'
export {
  RetentionBadges,
  useSpaceRetentionStatus,
  type RetentionBadgesProps,
} from './RetentionBadges'
export { WatermarkShield, type WatermarkShieldProps } from './WatermarkShield'
export { EmployeePicker, type EmployeePickerProps } from './EmployeePicker'
export { FolderPickerDialog, type FolderPickerDialogProps } from './FolderPickerDialog'
export { ensureCollaborationI18n } from './i18n'
export * from './types'
