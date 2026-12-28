// Package httpapi implements the HTTP transport handlers for domains.runtimeconfig.
package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	netmail "net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/admission"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/clock"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/api"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/locales"
	"github.com/reina0721/kanri/backend/extensions/domains/site/runtimeconfig/internal/schemas"
)

const (
	PermConfigRead  = "admin.runtimeconfig.read"
	PermConfigWrite = "admin.runtimeconfig.write"
	PermFlagsRead   = "admin.featureflags.read"
	PermFlagsWrite  = "admin.featureflags.write"

	maxEvaluateKeys = 50
	maxNoteRunes    = 300
	maxDescRunes    = 500
	maxVariantRunes = 64
)

// Guard structurally matches sessionguard.decisions@1.
type Guard interface {
	Optional(func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc
	RequirePermission(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
	RequireBearerOnly(string, func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc
}

// MailMessage structurally matches integrations/maildelivery.Message.
type MailMessage = struct{ Recipient, Subject, Text, HTML string }

// MailReceipt structurally matches integrations/maildelivery.Receipt.
type MailReceipt = struct{ Stage string }

// MailSender structurally matches mail.delivery 2.1.
type MailSender interface {
	Deliver(context.Context, MailMessage) (MailReceipt, error)
	Ready(context.Context) (bool, error)
}

// RoleLookup structurally matches rbac.user-roles@1.
type RoleLookup interface {
	RoleNamesByAccount(ctx context.Context, accountID string) ([]string, error)
}

// RegistrationPolicyReader structurally matches accounts.registration-policy@1.
type RegistrationPolicyReader interface {
	GetRegistrationMode(ctx context.Context) (string, error)
}

// PublicSSOProvider structurally matches federation.public-info@1.
type PublicSSOProvider = struct {
	ProviderID string
	Kind       string
	Preset     string
	Name       string
}

type PublicIdentityInfo = struct {
	SSOEnabled    bool
	ForceSSOLogin bool
	LDAPEnabled   bool
	Providers     []PublicSSOProvider
}

type FederationInfoReader interface {
	GetPublicIdentityInfo(ctx context.Context) (PublicIdentityInfo, error)
}

type PublicPasskeyInfo = struct {
	Enabled          bool
	UserVerification string
}

type PasskeysInfoReader interface {
	GetPublicPasskeyInfo(ctx context.Context) (PublicPasskeyInfo, error)
}

type PublicAIInfo = struct {
	Enabled               bool
	SemanticSearchEnabled bool
	RagEnabled            bool
	EditorAssistEnabled   bool
}

type AIInfoReader interface {
	GetPublicAIInfo(ctx context.Context) (PublicAIInfo, error)
}

// Handlers binds all HTTP routes owned by domains.runtimeconfig.
type Handlers struct {
	Store              api.Store
	Schemas            *schemas.Schemas
	Guard              Guard
	Responder          transport.Responder
	Audit              audit.Recorder
	Admission          admission.Policy
	Clock              clock.Source
	Mail               MailSender
	Roles              RoleLookup
	RegistrationPolicy RegistrationPolicyReader
	FederationInfo     FederationInfoReader
	PasskeysInfo       PasskeysInfoReader
	AIInfo             AIInfoReader
}

type namespaceViewDTO struct {
	Namespace       string                `json:"namespace"`
	Version         int64                 `json:"version"`
	Values          map[string]any        `json:"values"`
	Defaults        map[string]any        `json:"defaults"`
	Schema          runtimecfg.SchemaSpec `json:"schema"`
	RequiresRestart bool                  `json:"requiresRestart,omitempty"`
	UpdatedBy       string                `json:"updatedBy,omitempty"`
	ChangeNote      string                `json:"changeNote,omitempty"`
	UpdatedAt       string                `json:"updatedAt,omitempty"`
}

type sitePortalDTO struct {
	ConsoleURL                 string   `json:"consoleUrl,omitempty"`
	UploadMultipartThresholdMB int      `json:"uploadMultipartThresholdMb"`
	UploadChunkSizeMB          int      `json:"uploadChunkSizeMb"`
	UploadConcurrency          int      `json:"uploadConcurrency"`
	UploadHashConcurrency      int      `json:"uploadHashConcurrency"`
	UploadMaxTransientRetries  int      `json:"uploadMaxTransientRetries"`
	AvatarMaxSizeMB            int      `json:"avatarMaxSizeMb"`
	AvatarAllowedMIMETypes     []string `json:"avatarAllowedMimeTypes"`
	DirectorySearchEnabled     bool     `json:"directorySearchEnabled"`
	DirectoryShowEmail         bool     `json:"directoryShowEmail"`
	AllowPublicShares           bool     `json:"allowPublicShares"`
	AllowShareAttachments       bool     `json:"allowShareAttachments"`
	AllowTokenRevealAfterCreate bool     `json:"allowTokenRevealAfterCreate"`
	ShareViewTTLMinutes         int      `json:"shareViewTtlMinutes"`
	ShareDefaultExpiryDays     int      `json:"shareDefaultExpiryDays"`
	RealtimeEnabled            bool     `json:"realtimeEnabled"`
	RealtimeAutoRefresh        bool     `json:"realtimeAutoRefresh"`
	RealtimeBaseURL            string   `json:"realtimeBaseUrl,omitempty"`
	DefaultPageSize             int      `json:"defaultPageSize"`
	SearchDebounceMs            int      `json:"searchDebounceMs"`
	EditorPasteUploadEnabled    bool     `json:"editorPasteUploadEnabled"`
	EditorDropUploadEnabled     bool     `json:"editorDropUploadEnabled"`
	EditorMaxConcurrentUploads  int      `json:"editorMaxConcurrentUploads"`
	EditorMaxFilesPerBatch      int      `json:"editorMaxFilesPerBatch"`
	EditorAttachmentSubfolder              string   `json:"editorAttachmentSubfolder,omitempty"`
	EditorConflictPolicy                   string   `json:"editorConflictPolicy"`
	EditorAutoSaveDebounceMs               int      `json:"editorAutoSaveDebounceMs"`
	EditorAutoSaveMaxWaitMs                int      `json:"editorAutoSaveMaxWaitMs"`
	EditorMaxTransientSaveRetries          int      `json:"editorMaxTransientSaveRetries"`
	WorkspaceEnabledSuites                 []string `json:"workspaceEnabledSuites"`
	WorkspaceDefaultHomeModules            []string `json:"workspaceDefaultHomeModules"`
	WorkspaceZeroModalCreation             bool     `json:"workspaceZeroModalCreation"`
	WorkspaceDefaultDocWidth               string   `json:"workspaceDefaultDocWidth"`
	WorkspaceSidePeekEnabled               bool     `json:"workspaceSidePeekEnabled"`
	WorkspaceAutoCollapseTreeOnFocusRoutes bool     `json:"workspaceAutoCollapseTreeOnFocusRoutes"`
	WorkspaceTabStripMode                  string   `json:"workspaceTabStripMode"`
	CommentsAllowAttachments               bool     `json:"commentsAllowAttachments"`
	CommentsMaxAttachments      int      `json:"commentsMaxAttachments"`
	CommentsMaxAttachmentSizeMB int      `json:"commentsMaxAttachmentSizeMb"`
	CommentsAllowedMIMETypes    []string `json:"commentsAllowedMimeTypes"`
}

type siteSSOProviderDTO struct {
	ProviderID string `json:"providerId"`
	Kind       string `json:"kind"`
	Preset     string `json:"preset,omitempty"`
	Name       string `json:"name"`
}

type siteAuthPolicyDTO struct {
	MailDeliveryEnabled      bool                 `json:"mailDeliveryEnabled"`
	AllowMagicLinkLogin      bool                 `json:"allowMagicLinkLogin"`
	AllowPasswordReset       bool                 `json:"allowPasswordReset"`
	RegistrationMode         string               `json:"registrationMode"`
	PasswordMinLength        int                  `json:"passwordMinLength"`
	PasswordRequireUppercase bool                 `json:"passwordRequireUppercase"`
	PasswordRequireLowercase bool                 `json:"passwordRequireLowercase"`
	PasswordRequireDigit                   bool                 `json:"passwordRequireDigit"`
	PasswordRequireSymbol                  bool                 `json:"passwordRequireSymbol"`
	RequireMfaForAllUsers                  bool                 `json:"requireMfaForAllUsers"`
	RequireEmailVerificationOnPasswordChange bool               `json:"requireEmailVerificationOnPasswordChange"`
	RequireMfaOnPasswordChange             bool                 `json:"requireMfaOnPasswordChange"`
	SSOEnabled                             bool                 `json:"ssoEnabled"`
	ForceSSOLogin            bool                 `json:"forceSsoLogin"`
	LDAPEnabled              bool                 `json:"ldapEnabled"`
	SSOProviders             []siteSSOProviderDTO `json:"ssoProviders"`
	PasskeysEnabled          bool                 `json:"passkeysEnabled"`
}

type siteAIPolicyDTO struct {
	Enabled               bool `json:"enabled"`
	SemanticSearchEnabled bool `json:"semanticSearchEnabled"`
	RagEnabled            bool `json:"ragEnabled"`
	EditorAssistEnabled   bool `json:"editorAssistEnabled"`
}

type siteStoragePolicyDTO struct {
	GlobalMaxFileBytes int64 `json:"globalMaxFileBytes"`
}

type sitePATPolicyDTO struct {
	Enabled          bool `json:"enabled"`
	MaxTokensPerUser int  `json:"maxTokensPerUser"`
	MaxExpiryDays    int  `json:"maxExpiryDays"`
}

type sitePreviewPolicyDTO struct {
	Enabled                       bool     `json:"enabled"`
	WatermarkEnabled              bool     `json:"watermarkEnabled"`
	WatermarkDeliveryMode         string   `json:"watermarkDeliveryMode"`
	WatermarkOpacity              float64  `json:"watermarkOpacity"`
	WatermarkRotation             float64  `json:"watermarkRotation"`
	WatermarkFontSize             int      `json:"watermarkFontSize"`
	MaxPages                      int      `json:"maxPages"`
	PollTimeoutSeconds            int      `json:"pollTimeoutSeconds"`
	ZipPreviewMaxMB               int      `json:"zipPreviewMaxMb"`
	CSVPreviewMaxRows             int      `json:"csvPreviewMaxRows"`
	SecureRasterMode              string   `json:"secureRasterMode"`
	OfficeClientViewerMode        string   `json:"officeClientViewerMode"`
	OfficeClientMaxFileMB         int      `json:"officeClientMaxFileMb"`
	OfficeClientPrefer            bool     `json:"officeClientPrefer"`
	OfficeServerRenderEnabled     bool     `json:"officeServerRenderEnabled"`
	DefaultSpreadsheetView        string   `json:"defaultSpreadsheetView"`
	DefaultPresentationView       string   `json:"defaultPresentationView"`
	SpreadsheetMaxFileMB          int      `json:"spreadsheetMaxFileMb"`
	SpreadsheetMaxRowsPerSheet    int      `json:"spreadsheetMaxRowsPerSheet"`
	SpreadsheetMaxCols            int      `json:"spreadsheetMaxCols"`
	SpreadsheetPageSize           int      `json:"spreadsheetPageSize"`
	HideHiddenSheetsOnPreviewOnly bool     `json:"hideHiddenSheetsOnPreviewOnly"`
	HideFormulasOnPreviewOnly     bool     `json:"hideFormulasOnPreviewOnly"`
	EnabledFormats                []string `json:"enabledFormats"`
	DisabledFormats               []string `json:"disabledFormats"`
	EmailBlockRemoteImages        bool     `json:"emailBlockRemoteImages"`
	StreamGrantTTLSeconds         int      `json:"streamGrantTtlSeconds"`
	MaxInlineTextBytes            int64    `json:"maxInlineTextBytes"`
}

type siteRealtimePolicyDTO struct {
	HeartbeatSeconds int `json:"heartbeatSeconds"`
}

type siteSyncPolicyDTO struct {
	DesktopSyncEnabled        bool     `json:"desktopSyncEnabled"`
	AllowBrowserAuth          bool     `json:"allowBrowserAuth"`
	AuthSessionTTLSeconds     int      `json:"authSessionTtlSeconds"`
	DesktopTokenExpiryDays    int      `json:"desktopTokenExpiryDays"`
	DefaultSyncMode           string   `json:"defaultSyncMode"`
	AllowAutoSync             bool     `json:"allowAutoSync"`
	AutoSyncDebounceMs        int      `json:"autoSyncDebounceMs"`
	FullScanIntervalMinutes   int      `json:"fullScanIntervalMinutes"`
	PollFallbackSeconds       int      `json:"pollFallbackSeconds"`
	IgnoredFilenamePatterns   []string `json:"ignoredFilenamePatterns"`
	AllowSelectiveSubtreePull bool     `json:"allowSelectiveSubtreePull"`
	RequireRegisteredClientID bool     `json:"requireRegisteredClientId"`
	MultipartThresholdMB      int      `json:"multipartThresholdMb"`
	MultipartChunkSizeMB      int      `json:"multipartChunkSizeMb"`
	MaxConcurrentUploads      int      `json:"maxConcurrentUploads"`
	MaxConcurrentDownloads    int      `json:"maxConcurrentDownloads"`
	MaxUploadRateKbps         int      `json:"maxUploadRateKbps"`
	MaxDownloadRateKbps       int      `json:"maxDownloadRateKbps"`
	MaxOpsPerBatch            int      `json:"maxOpsPerBatch"`
	PlanTTLMinutes            int      `json:"planTtlMinutes"`
	RemoteWipePolicy          string   `json:"remoteWipePolicy"`
	DesktopMinAppVersion      string   `json:"desktopMinAppVersion,omitempty"`
	DesktopUpdateChannel      string   `json:"desktopUpdateChannel"`
	DesktopUpdateFeedURL      string   `json:"desktopUpdateFeedUrl,omitempty"`
	DesktopDownloadURL        string   `json:"desktopDownloadUrl,omitempty"`
	AllowWindowsServiceMode   bool     `json:"allowWindowsServiceMode"`
	AllowExplorerIntegration  bool     `json:"allowExplorerIntegration"`
	AllowOnDemandHydration    bool     `json:"allowOnDemandHydration"`
	DefaultHydrationMode      string   `json:"defaultHydrationMode"`
	AllowMultiAccount         bool     `json:"allowMultiAccount"`
	AllowWindowsHelloUnlock   bool     `json:"allowWindowsHelloUnlock"`
	WindowsHelloCacheMinutes  int      `json:"windowsHelloCacheMinutes"`
}

type siteFeedbackPolicyDTO struct {
	Enabled                     bool     `json:"enabled"`
	AllowAttachments            bool     `json:"allowAttachments"`
	MaxAttachmentsPerSubmission int      `json:"maxAttachmentsPerSubmission"`
	MaxAttachmentsPerReply      int      `json:"maxAttachmentsPerReply"`
	MaxAttachmentSizeMB         int      `json:"maxAttachmentSizeMb"`
	AllowedAttachmentMIMETypes  []string `json:"allowedAttachmentMimeTypes"`
	MaxTitleLength              int      `json:"maxTitleLength"`
	MaxDescriptionLength        int      `json:"maxDescriptionLength"`
	AllowUserReplies            bool     `json:"allowUserReplies"`
	AllowContextCapture         bool     `json:"allowContextCapture"`
	Categories                  []string `json:"categories"`
}

type siteFeaturesPolicyDTO struct {
	FulltextSearchEnabled     bool `json:"fulltextSearchEnabled"`
	CommentsEnabled           bool `json:"commentsEnabled"`
	FeedbackEnabled           bool `json:"feedbackEnabled"`
	ApprovalsEnabled          bool `json:"approvalsEnabled"`
	LocksEnabled              bool `json:"locksEnabled"`
	CollabEnabled             bool `json:"collabEnabled"`
	NotificationsEnabled      bool `json:"notificationsEnabled"`
	ImportEnabled             bool `json:"importEnabled"`
	SensitivityLabelsEnabled  bool `json:"sensitivityLabelsEnabled"`
	WebPushConfigured         bool `json:"webPushConfigured"`
	MobileOfflineCacheEnabled bool `json:"mobileOfflineCacheEnabled"`
}

type siteAnnouncementDTO struct {
	Enabled     bool     `json:"enabled"`
	Level       string   `json:"level"`
	Title       string   `json:"title,omitempty"`
	Message     string   `json:"message,omitempty"`
	LinkURL     string   `json:"linkUrl,omitempty"`
	LinkLabel   string   `json:"linkLabel,omitempty"`
	StartsAt    string   `json:"startsAt,omitempty"`
	EndsAt      string   `json:"endsAt,omitempty"`
	Dismissible bool     `json:"dismissible"`
	Surfaces    []string `json:"surfaces,omitempty"`
}

type siteConfigDTO struct {
	AnnouncementEnabled bool                  `json:"announcementEnabled"`
	AnnouncementText    string                `json:"announcementText,omitempty"`
	Announcement        *siteAnnouncementDTO  `json:"announcement,omitempty"`
	SiteName            string                `json:"siteName"`
	SiteTagline         string                `json:"siteTagline,omitempty"`
	LogoURL             string                `json:"logoUrl,omitempty"`
	FaviconURL          string                `json:"faviconUrl,omitempty"`
	PublicBaseURL       string                `json:"publicBaseUrl,omitempty"`
	DefaultLocale       string                `json:"defaultLocale"`
	CustomFooterText    string                `json:"customFooterText,omitempty"`
	SupportEmail        string                `json:"supportEmail,omitempty"`
	Portal              sitePortalDTO         `json:"portal"`
	Auth                siteAuthPolicyDTO     `json:"auth"`
	Storage             siteStoragePolicyDTO  `json:"storage"`
	PATs                sitePATPolicyDTO      `json:"pats"`
	Preview             sitePreviewPolicyDTO  `json:"preview"`
	Realtime            siteRealtimePolicyDTO `json:"realtime"`
	Sync                siteSyncPolicyDTO     `json:"sync"`
	AI                  siteAIPolicyDTO       `json:"ai"`
	Feedback            siteFeedbackPolicyDTO `json:"feedback"`
	Features            siteFeaturesPolicyDTO `json:"features"`
}

type mailTestRequest struct {
	Recipient string `json:"recipient"`
}

type mailTestResultDTO struct {
	Accepted  bool   `json:"accepted"`
	Stage     string `json:"stage"`
	Recipient string `json:"recipient"`
}

type namespaceRevisionDTO struct {
	Namespace      string         `json:"namespace"`
	Version        int64          `json:"version"`
	Values         map[string]any `json:"values"`
	ActorAccountID string         `json:"actorAccountId,omitempty"`
	ChangeNote     string         `json:"changeNote,omitempty"`
	Action         string         `json:"action"`
	RestoredFrom   int64          `json:"restoredFrom,omitempty"`
	CreatedAt      string         `json:"createdAt"`
}

type putNamespaceRequest struct {
	Values     map[string]any `json:"values"`
	ChangeNote string         `json:"changeNote"`
}

type rollbackNamespaceRequest struct {
	TargetVersion int64  `json:"targetVersion"`
	ChangeNote    string `json:"changeNote"`
}

type createFlagRequest struct {
	Key            string   `json:"key"`
	Description    string   `json:"description"`
	Enabled        bool     `json:"enabled"`
	KillSwitch     bool     `json:"killSwitch"`
	RolloutPercent int      `json:"rolloutPercent"`
	AllowRoles     []string `json:"allowRoles"`
	DenyRoles      []string `json:"denyRoles"`
	AllowUIDs      []int64  `json:"allowUids"`
	DenyUIDs       []int64  `json:"denyUids"`
	Variant        string   `json:"variant"`
	Reason         string   `json:"reason"`
}

type patchFlagRequest struct {
	Description    *string   `json:"description"`
	Enabled        *bool     `json:"enabled"`
	KillSwitch     *bool     `json:"killSwitch"`
	RolloutPercent *int      `json:"rolloutPercent"`
	AllowRoles     *[]string `json:"allowRoles"`
	DenyRoles      *[]string `json:"denyRoles"`
	AllowUIDs      *[]int64  `json:"allowUids"`
	DenyUIDs       *[]int64  `json:"denyUids"`
	Variant        *string   `json:"variant"`
	Reason         string    `json:"reason"`
}

type killSwitchRequest struct {
	Active bool   `json:"active"`
	Reason string `json:"reason"`
}

type flagDTO struct {
	Key            string   `json:"key"`
	Description    string   `json:"description,omitempty"`
	Enabled        bool     `json:"enabled"`
	KillSwitch     bool     `json:"killSwitch"`
	RolloutPercent int      `json:"rolloutPercent"`
	AllowRoles     []string `json:"allowRoles,omitempty"`
	DenyRoles      []string `json:"denyRoles,omitempty"`
	AllowUIDs      []int64  `json:"allowUids,omitempty"`
	DenyUIDs       []int64  `json:"denyUids,omitempty"`
	Variant        string   `json:"variant,omitempty"`
	Version        int64    `json:"version"`
	UpdatedBy      string   `json:"updatedBy,omitempty"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

type evaluateFlagsPayload struct {
	Flags map[string]runtimecfg.FlagResult `json:"flags"`
}

// Register contributes all 13 runtimeconfig, site branding, mail test, and feature-flag HTTP routes.
func (h Handlers) Register(routes transport.Routes) error {
	defs := []transport.Route{
		{
			ID:             "GET /api/v1/site/config",
			Method:         http.MethodGet,
			Path:           "/api/v1/site/config",
			OperationOwner: "runtimeconfig",
			OperationName:  "GET /api/v1/site/config",
			Handle: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				h.getSiteConfig(w, r, nil)
			}),
		},
		{
			ID:             "POST /api/v1/admin/mail/test",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/mail/test",
			OperationOwner: "runtimeconfig",
			OperationName:  "POST /api/v1/admin/mail/test",
			Permission:     PermConfigWrite,
			Handle:         h.Guard.RequireBearerOnly(PermConfigWrite, h.testMailDelivery),
		},
		{
			ID:             "GET /api/v1/admin/runtime-config/schemas",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/runtime-config/schemas",
			OperationOwner: "runtimeconfig",
			OperationName:  "GET /api/v1/admin/runtime-config/schemas",
			Permission:     PermConfigRead,
			Handle:         h.Guard.RequirePermission(PermConfigRead, h.listSchemas),
		},
		{
			ID:             "GET /api/v1/admin/runtime-config/{namespace}",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/runtime-config/{namespace}",
			OperationOwner: "runtimeconfig",
			OperationName:  "GET /api/v1/admin/runtime-config/{namespace}",
			Permission:     PermConfigRead,
			Handle:         h.requireNamespacePermission(false, h.getNamespace),
		},
		{
			ID:             "PUT /api/v1/admin/runtime-config/{namespace}",
			Method:         http.MethodPut,
			Path:           "/api/v1/admin/runtime-config/{namespace}",
			OperationOwner: "runtimeconfig",
			OperationName:  "PUT /api/v1/admin/runtime-config/{namespace}",
			Permission:     PermConfigWrite,
			Handle:         h.requireNamespacePermission(true, h.putNamespace),
		},
		{
			ID:             "GET /api/v1/admin/runtime-config/{namespace}/revisions",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/runtime-config/{namespace}/revisions",
			OperationOwner: "runtimeconfig",
			OperationName:  "GET /api/v1/admin/runtime-config/{namespace}/revisions",
			Permission:     PermConfigRead,
			Handle:         h.requireNamespacePermission(false, h.listRevisions),
		},
		{
			ID:             "POST /api/v1/admin/runtime-config/{namespace}/rollback",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/runtime-config/{namespace}/rollback",
			OperationOwner: "runtimeconfig",
			OperationName:  "POST /api/v1/admin/runtime-config/{namespace}/rollback",
			Permission:     PermConfigWrite,
			Handle:         h.requireNamespacePermission(true, h.rollbackNamespace),
		},
		{
			ID:             "GET /api/v1/admin/feature-flags",
			Method:         http.MethodGet,
			Path:           "/api/v1/admin/feature-flags",
			OperationOwner: "runtimeconfig",
			OperationName:  "GET /api/v1/admin/feature-flags",
			Permission:     PermFlagsRead,
			Handle:         h.Guard.RequirePermission(PermFlagsRead, h.listFlags),
		},
		{
			ID:             "POST /api/v1/admin/feature-flags",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/feature-flags",
			OperationOwner: "runtimeconfig",
			OperationName:  "POST /api/v1/admin/feature-flags",
			Permission:     PermFlagsWrite,
			Handle:         h.Guard.RequirePermission(PermFlagsWrite, h.createFlag),
		},
		{
			ID:             "PATCH /api/v1/admin/feature-flags/{key}",
			Method:         http.MethodPatch,
			Path:           "/api/v1/admin/feature-flags/{key}",
			OperationOwner: "runtimeconfig",
			OperationName:  "PATCH /api/v1/admin/feature-flags/{key}",
			Permission:     PermFlagsWrite,
			Handle:         h.Guard.RequirePermission(PermFlagsWrite, h.patchFlag),
		},
		{
			ID:             "DELETE /api/v1/admin/feature-flags/{key}",
			Method:         http.MethodDelete,
			Path:           "/api/v1/admin/feature-flags/{key}",
			OperationOwner: "runtimeconfig",
			OperationName:  "DELETE /api/v1/admin/feature-flags/{key}",
			Permission:     PermFlagsWrite,
			Handle:         h.Guard.RequirePermission(PermFlagsWrite, h.deleteFlag),
		},
		{
			ID:             "POST /api/v1/admin/feature-flags/{key}/kill-switch",
			Method:         http.MethodPost,
			Path:           "/api/v1/admin/feature-flags/{key}/kill-switch",
			OperationOwner: "runtimeconfig",
			OperationName:  "POST /api/v1/admin/feature-flags/{key}/kill-switch",
			Permission:     PermFlagsWrite,
			Handle:         h.Guard.RequirePermission(PermFlagsWrite, h.setKillSwitch),
		},
		{
			ID:             "GET /api/v1/feature-flags/evaluate",
			Method:         http.MethodGet,
			Path:           "/api/v1/feature-flags/evaluate",
			OperationOwner: "runtimeconfig",
			OperationName:  "GET /api/v1/feature-flags/evaluate",
			Handle:         h.Guard.Optional(h.evaluateFlags),
		},
	}

	for _, rt := range defs {
		if err := routes.AddRoute(rt); err != nil {
			return err
		}
	}
	return nil
}

// delegatedNamespacePermission maps domain-owned runtimecfg namespaces to their
// delegated read/write RBAC permission code. Global admin.runtimeconfig.read/write
// remains a superset for all namespaces.
func delegatedNamespacePermission(ns string, write bool) (string, bool) {
	var readPerm, writePerm string
	switch ns {
	case "security.dlp":
		readPerm, writePerm = "admin.dlp.read", "admin.dlp.write"
	case "ai.assistant":
		readPerm, writePerm = "admin.ai.read", "admin.ai.write"
	case "identity.federation":
		readPerm, writePerm = "admin.identity.read", "admin.identity.write"
	case "security.rbac":
		readPerm, writePerm = "admin.rbac.read", "admin.rbac.write"
	case "security.retention":
		readPerm, writePerm = "admin.retention.read", "admin.retention.write"
	case "sync.clients":
		readPerm, writePerm = "admin.sync.read", "admin.sync.write"
	case "collab.feedback":
		readPerm, writePerm = "admin.feedback.read", "admin.feedback.write"
	default:
		return "", false
	}
	if write {
		return writePerm, true
	}
	return readPerm, true
}

type authProbeWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newAuthProbeWriter() *authProbeWriter {
	return &authProbeWriter{header: make(http.Header)}
}

func (p *authProbeWriter) Header() http.Header         { return p.header }
func (p *authProbeWriter) WriteHeader(code int)        { p.status = code }
func (p *authProbeWriter) Write(b []byte) (int, error) { return p.body.Write(b) }

func (p *authProbeWriter) flushTo(w http.ResponseWriter) {
	dst := w.Header()
	for k, vals := range p.header {
		dst[k] = append([]string(nil), vals...)
	}
	if p.status != 0 {
		w.WriteHeader(p.status)
	}
	if p.body.Len() > 0 {
		_, _ = w.Write(p.body.Bytes())
	}
}

func (h Handlers) requireNamespacePermission(write bool, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	globalPerm := PermConfigRead
	if write {
		globalPerm = PermConfigWrite
	}
	return func(w http.ResponseWriter, r *http.Request) {
		ns := strings.TrimSpace(r.PathValue("namespace"))
		delegatedPerm, hasDelegated := delegatedNamespacePermission(ns, write)
		if !hasDelegated {
			h.Guard.RequirePermission(globalPerm, next)(w, r)
			return
		}
		probe := newAuthProbeWriter()
		allowed := false
		h.Guard.RequirePermission(globalPerm, func(_ http.ResponseWriter, req *http.Request, p access.Principal) {
			allowed = true
			next(w, req, p)
		})(probe, r)
		if allowed {
			return
		}
		if probe.status == http.StatusForbidden {
			h.Guard.RequirePermission(delegatedPerm, next)(w, r)
			return
		}
		probe.flushTo(w)
	}
}

func (h Handlers) writeErr(w http.ResponseWriter, r *http.Request, status int, code string, params map[string]any, details ...transport.FieldError) {
	transport.WriteError(h.Responder, w, r, locales.Catalog(), status, code, params, details...)
}

func (h Handlers) admit(w http.ResponseWriter, r *http.Request, class admission.Class, subject admission.Subject) (func(), bool) {
	release, allowed, retryAfter := admission.BeginWithRetry(r.Context(), h.Admission, class, subject)
	if !allowed {
		transport.WriteRetryAfterError(h.Responder, w, r, locales.Catalog(), http.StatusTooManyRequests, retryAfter, "runtimeconfig.rate_limited", nil)
		return nil, false
	}
	return release, true
}

func (h Handlers) listSchemas(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	schemas := h.Schemas.Snapshot()
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, schemas)
}

func (h Handlers) getNamespace(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ns := strings.TrimSpace(r.PathValue("namespace"))
	if !schemas.ValidNamespace(ns) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_namespace", nil)
		return
	}
	spec, ok := h.Schemas.Lookup(ns)
	if !ok {
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.namespace_not_found", nil)
		return
	}
	rec, found, err := h.Store.GetNamespace(r.Context(), ns)
	if err != nil {
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
		return
	}
	defaults := schemas.DefaultValues(spec)
	effective := api.CloneValues(defaults)
	if found {
		for k, v := range rec.Values {
			effective[k] = v
		}
	}
	view := namespaceViewDTO{
		Namespace:  ns,
		Version:    rec.Version,
		Values:     schemas.RedactSensitive(spec, effective),
		Defaults:   schemas.RedactSensitive(spec, defaults),
		Schema:     spec,
		UpdatedBy:  rec.UpdatedBy,
		ChangeNote: rec.ChangeNote,
	}
	if rec.UpdatedAtMilli > 0 {
		view.UpdatedAt = time.UnixMilli(rec.UpdatedAtMilli).UTC().Format(time.RFC3339)
	}
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, view)
}

func (h Handlers) putNamespace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	ns := strings.TrimSpace(r.PathValue("namespace"))
	if !schemas.ValidNamespace(ns) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_namespace", nil)
		return
	}
	spec, foundSpec := h.Schemas.Lookup(ns)
	if !foundSpec {
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.namespace_not_found", nil)
		return
	}
	var body putNamespaceRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(body.ChangeNote)) > maxNoteRunes {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_values", nil, transport.FieldError{
			Field:   "changeNote",
			Code:    "validation.max_length",
			Params:  map[string]any{"max": maxNoteRunes},
			Message: "changeNote exceeds maximum length",
		})
		return
	}

	var existing map[string]any
	if cur, hasCur, err := h.Store.GetNamespace(r.Context(), ns); err == nil && hasCur {
		existing = cur.Values
	} else if err != nil {
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
		return
	}

	normalized, issues := schemas.ValidateValues(spec, body.Values, existing)
	if len(issues) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_values", nil, toFieldErrors(issues)...)
		return
	}

	saved, err := h.Store.PutNamespace(r.Context(), ns, normalized, p.AccountID, body.ChangeNote)
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.namespace.update"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("runtimeconfig_namespace", ns),
		Outcome: audit.Succeeded,
	}
	if err != nil {
		ev.Outcome = audit.WriteFailure(err)
		// Audit emission is non-fatal when reporting persistence failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
		return
	}
	// Audit emission is non-fatal after the namespace revision commit succeeds.
	_ = audit.Emit(r.Context(), h.Audit, ev)

	defaults := schemas.DefaultValues(spec)
	effective := api.CloneValues(defaults)
	for k, v := range saved.Values {
		effective[k] = v
	}
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, namespaceViewDTO{
		Namespace:       ns,
		Version:         saved.Version,
		Values:          schemas.RedactSensitive(spec, effective),
		Defaults:        schemas.RedactSensitive(spec, defaults),
		Schema:          spec,
		RequiresRestart: schemas.RequiresRestart(spec, normalized),
		UpdatedBy:       saved.UpdatedBy,
		ChangeNote:      saved.ChangeNote,
		UpdatedAt:       time.UnixMilli(saved.UpdatedAtMilli).UTC().Format(time.RFC3339),
	})
}

func (h Handlers) listRevisions(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	ns := strings.TrimSpace(r.PathValue("namespace"))
	if !schemas.ValidNamespace(ns) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_namespace", nil)
		return
	}
	spec, foundSpec := h.Schemas.Lookup(ns)
	if !foundSpec {
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.namespace_not_found", nil)
		return
	}
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_pagination", nil, errs...)
		return
	}
	rows, total, err := h.Store.ListNamespaceRevisions(r.Context(), ns, pg.Page, pg.PageSize)
	if err != nil {
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
		return
	}
	items := make([]namespaceRevisionDTO, 0, len(rows))
	for _, rev := range rows {
		items = append(items, namespaceRevisionDTO{
			Namespace:      rev.Namespace,
			Version:        rev.Version,
			Values:         schemas.RedactSensitive(spec, rev.Values),
			ActorAccountID: rev.ActorAccountID,
			ChangeNote:     rev.ChangeNote,
			Action:         rev.Action,
			RestoredFrom:   rev.RestoredFrom,
			CreatedAt:      time.UnixMilli(rev.CreatedAtMilli).UTC().Format(time.RFC3339),
		})
	}
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, items, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pg.Page,
			PageSize: pg.PageSize,
			Total:    total,
			HasMore:  int64(pg.Page*pg.PageSize) < total,
		},
	})
}

func (h Handlers) rollbackNamespace(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	ns := strings.TrimSpace(r.PathValue("namespace"))
	if !schemas.ValidNamespace(ns) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_namespace", nil)
		return
	}
	spec, foundSpec := h.Schemas.Lookup(ns)
	if !foundSpec {
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.namespace_not_found", nil)
		return
	}
	var body rollbackNamespaceRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	if body.TargetVersion < 1 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_rollback", nil, transport.FieldError{
			Field:   "targetVersion",
			Code:    "validation.out_of_range",
			Params:  map[string]any{"min": 1},
			Message: "targetVersion must be at least 1",
		})
		return
	}
	saved, err := h.Store.RollbackNamespace(r.Context(), ns, body.TargetVersion, p.AccountID, body.ChangeNote)
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.namespace.rollback"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("runtimeconfig_namespace", ns),
		Outcome: audit.Succeeded,
	}
	switch {
	case err == nil:
		// Audit emission is non-fatal after the namespace rollback commit succeeds.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		defaults := schemas.DefaultValues(spec)
		effective := api.CloneValues(defaults)
		for k, v := range saved.Values {
			effective[k] = v
		}
		transport.ReportResult(r.Context(), transport.Succeeded)
		h.Responder.OK(w, r, namespaceViewDTO{
			Namespace:       ns,
			Version:         saved.Version,
			Values:          schemas.RedactSensitive(spec, effective),
			Defaults:        schemas.RedactSensitive(spec, defaults),
			Schema:          spec,
			RequiresRestart: schemas.RequiresRestart(spec, saved.Values),
			UpdatedBy:       saved.UpdatedBy,
			ChangeNote:      saved.ChangeNote,
			UpdatedAt:       time.UnixMilli(saved.UpdatedAtMilli).UTC().Format(time.RFC3339),
		})
	case errors.Is(err, api.ErrRevisionNotFound):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for rejected rollback targets.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.revision_not_found", nil)
	default:
		ev.Outcome = audit.WriteFailure(err)
		// Audit emission is non-fatal when reporting rollback persistence failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
	}
}

type publicPolicy map[string]any

func (p publicPolicy) enabled(key string) bool {
	enabled, _ := p[key].(bool)
	return enabled
}

func (p publicPolicy) enabledDefault(key string, fallback bool) bool {
	if p == nil {
		return false
	}
	if raw, ok := p[key]; ok {
		if enabled, isBool := raw.(bool); isBool {
			return enabled
		}
	}
	return fallback
}

func (p publicPolicy) str(key string) string {
	s, _ := p[key].(string)
	return s
}

func (p publicPolicy) strDefault(key, fallback string) string {
	if s := strings.TrimSpace(p.str(key)); s != "" {
		return s
	}
	return fallback
}

func (p publicPolicy) formatList(key string) []string {
	raw := p.str(key)
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "."))
		if ext != "" && !slices.Contains(out, ext) {
			out = append(out, ext)
		}
	}
	return out
}

func (p publicPolicy) csvList(key string, fallback []string) []string {
	raw := strings.TrimSpace(p.str(key))
	if raw == "" {
		if fallback == nil {
			return []string{}
		}
		return slices.Clone(fallback)
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if item := strings.TrimSpace(part); item != "" && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}

func (p publicPolicy) strList(key string, fallback []string) []string {
	if p == nil {
		if fallback == nil {
			return []string{}
		}
		return slices.Clone(fallback)
	}
	raw, exists := p[key]
	if !exists || raw == nil {
		if fallback == nil {
			return []string{}
		}
		return slices.Clone(fallback)
	}
	out := []string{}
	switch typed := raw.(type) {
	case []string:
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" && !slices.Contains(out, trimmed) {
				out = append(out, trimmed)
			}
		}
	case []any:
		for _, entry := range typed {
			if s, ok := entry.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" && !slices.Contains(out, trimmed) {
					out = append(out, trimmed)
				}
			}
		}
	case string:
		return p.csvList(key, fallback)
	}
	if len(out) == 0 && fallback != nil {
		return slices.Clone(fallback)
	}
	return out
}

func (p publicPolicy) integerDefault(key string, fallback int64) int64 {
	if v := p.integer(key); v > 0 {
		return v
	}
	return fallback
}

func (p publicPolicy) integer(key string) int64 {
	switch value := p[key].(type) {
	case int64:
		return value
	case int:
		return int64(value)
	case int32:
		return int64(value)
	case float64:
		return int64(value)
	case float32:
		return int64(value)
	}
	return 0
}

func (p publicPolicy) number(key string) float64 {
	switch value := p[key].(type) {
	case float64:
		return value
	case float32:
		return float64(value)
	default:
		return float64(p.integer(key))
	}
}

func (h Handlers) readNamespaces(ctx context.Context, namespaces []string) (api.NamespaceSnapshot, error) {
	if batch, ok := h.Store.(api.NamespaceBatchReader); ok {
		return batch.GetNamespaces(ctx, namespaces)
	}
	records := make(api.NamespaceSnapshot, len(namespaces))
	for _, name := range namespaces {
		rec, found, err := h.Store.GetNamespace(ctx, name)
		if err != nil {
			return nil, err
		}
		if found {
			records[name] = rec
		}
	}
	return records, nil
}

func (h Handlers) publicPolicies(ctx context.Context) (map[string]publicPolicy, api.NamespaceSnapshot, error) {
	policies := make(map[string]publicPolicy)
	namespaces := []string{"site.branding", "site.portal"}
	for _, namespace := range []string{
		"security.login", "storage.quotas", "pats", "preview.renderer", "realtime.gateway",
		"search.engine", "collab.comments", "collab.feedback", "collab.engine",
		"library.approvals", "library.locks", "library.collab",
		"library.spaces", "security.dlp", "notifications", "push.delivery", "sync.clients",
	} {
		schema, registered := h.Schemas.Lookup(namespace)
		if !registered {
			continue
		}
		namespaces = append(namespaces, namespace)
		policies[namespace] = schemas.DefaultValues(schema)
	}
	records, err := h.readNamespaces(ctx, namespaces)
	if err != nil {
		return nil, nil, err
	}
	for namespace, values := range policies {
		for field := range values {
			if value, ok := records[namespace].Values[field]; ok {
				values[field] = value
			}
		}
	}
	return policies, records, nil
}

func resolveLocksEnabled(policies map[string]publicPolicy) bool {
	if lockPol, ok := policies["library.locks"]; ok {
		if _, hasLocksEnabled := lockPol["locksEnabled"]; hasLocksEnabled {
			return lockPol.enabled("locksEnabled")
		}
		return lockPol.enabled("enabled")
	}
	return policies["library.collab"].enabled("locksEnabled")
}

// BuildSiteConfig assembles the public site configuration payload from cached runtime namespaces.
func (h Handlers) BuildSiteConfig(ctx context.Context) (any, error) {
	policies, records, err := h.publicPolicies(ctx)
	if err != nil {
		return nil, err
	}
	cfg, _, err := api.LoadSiteBranding(ctx, records)
	if err != nil {
		return nil, err
	}
	portal, _, err := api.LoadSitePortal(ctx, records)
	if err != nil {
		return nil, err
	}
	mailReady := false
	if h.Mail != nil {
		ready, err := h.Mail.Ready(ctx)
		mailReady = err == nil && ready
	}
	regMode := "invite_only"
	if h.RegistrationPolicy != nil {
		mode, modeErr := h.RegistrationPolicy.GetRegistrationMode(ctx)
		if modeErr != nil {
			return nil, modeErr
		}
		if trimmed := strings.TrimSpace(mode); trimmed != "" {
			regMode = trimmed
		}
	}
	_, hasSpaces := policies["library.spaces"]
	_, hasDLP := policies["security.dlp"]
	_, hasSync := policies["sync.clients"]
	_, hasComments := policies["collab.comments"]
	_, hasFeedback := policies["collab.feedback"]
	defaultAttachmentMimes := []string{
		"image/png", "image/jpeg", "image/webp", "image/gif",
		"application/pdf", "text/plain", "text/markdown", "application/zip",
	}
	defaultFeedbackCategories := []string{"bug", "feature", "ux", "performance", "security", "other"}
	commentsAllowAtt := false
	commentsMaxAtt := 0
	commentsMaxAttMB := 0
	commentsAllowedMimes := []string{}
	if hasComments {
		cmPol := policies["collab.comments"]
		commentsAllowAtt = cmPol.enabledDefault("allowAttachments", true)
		commentsMaxAtt = int(cmPol.integerDefault("maxAttachmentsPerComment", 5))
		commentsMaxAttMB = int(cmPol.integerDefault("maxAttachmentSizeMb", 10))
		commentsAllowedMimes = cmPol.strList("allowedAttachmentMimeTypes", defaultAttachmentMimes)
	}
	feedbackDTO := siteFeedbackPolicyDTO{
		AllowedAttachmentMIMETypes: []string{},
		Categories:                 []string{},
	}
	if hasFeedback {
		fbPol := policies["collab.feedback"]
		feedbackDTO = siteFeedbackPolicyDTO{
			Enabled:                     fbPol.enabledDefault("enabled", true),
			AllowAttachments:            fbPol.enabledDefault("allowAttachments", true),
			MaxAttachmentsPerSubmission: int(fbPol.integerDefault("maxAttachmentsPerSubmission", 5)),
			MaxAttachmentsPerReply:      int(fbPol.integerDefault("maxAttachmentsPerReply", 5)),
			MaxAttachmentSizeMB:         int(fbPol.integerDefault("maxAttachmentSizeMb", 10)),
			AllowedAttachmentMIMETypes:  fbPol.strList("allowedAttachmentMimeTypes", defaultAttachmentMimes),
			MaxTitleLength:              int(fbPol.integerDefault("maxTitleLength", 200)),
			MaxDescriptionLength:        int(fbPol.integerDefault("maxDescriptionLength", 10000)),
			AllowUserReplies:            fbPol.enabledDefault("allowUserReplies", true),
			AllowContextCapture:         fbPol.enabledDefault("allowContextCapture", true),
			Categories:                  fbPol.strList("categories", defaultFeedbackCategories),
		}
	}
	var syncDTO siteSyncPolicyDTO
	if hasSync {
		syncPol := policies["sync.clients"]
		syncDTO = siteSyncPolicyDTO{
			DesktopSyncEnabled:        syncPol.enabledDefault("desktopSyncEnabled", true),
			AllowBrowserAuth:          syncPol.enabledDefault("allowBrowserAuth", true),
			AuthSessionTTLSeconds:     int(syncPol.integerDefault("authSessionTtlSeconds", 300)),
			DesktopTokenExpiryDays:    int(syncPol.integerDefault("desktopTokenExpiryDays", 90)),
			DefaultSyncMode:           syncPol.strDefault("defaultSyncMode", "manual"),
			AllowAutoSync:             syncPol.enabledDefault("allowAutoSync", true),
			AutoSyncDebounceMs:        int(syncPol.integerDefault("autoSyncDebounceMs", 3000)),
			FullScanIntervalMinutes:   int(syncPol.integerDefault("fullScanIntervalMinutes", 15)),
			PollFallbackSeconds:       int(syncPol.integerDefault("pollFallbackSeconds", 30)),
			IgnoredFilenamePatterns:   syncPol.csvList("ignoredFilenamePatterns", []string{".DS_Store", "Thumbs.db", "desktop.ini", "._*", "~$*", "*.tmp"}),
			AllowSelectiveSubtreePull: syncPol.enabledDefault("allowSelectiveSubtreePull", true),
			RequireRegisteredClientID: syncPol.enabledDefault("requireRegisteredClientId", false),
			MultipartThresholdMB:      int(syncPol.integerDefault("multipartThresholdMb", 16)),
			MultipartChunkSizeMB:      int(syncPol.integerDefault("multipartChunkSizeMb", 8)),
			MaxConcurrentUploads:      int(syncPol.integerDefault("maxConcurrentUploads", 4)),
			MaxConcurrentDownloads:    int(syncPol.integerDefault("maxConcurrentDownloads", 4)),
			MaxUploadRateKbps:         int(syncPol.integer("maxUploadRateKbps")),
			MaxDownloadRateKbps:       int(syncPol.integer("maxDownloadRateKbps")),
			MaxOpsPerBatch:            int(syncPol.integerDefault("maxOpsPerBatch", 2000)),
			PlanTTLMinutes:            int(syncPol.integerDefault("planTtlMinutes", 60)),
			RemoteWipePolicy:          syncPol.strDefault("remoteWipePolicy", "prompt"),
			DesktopMinAppVersion:      strings.TrimSpace(syncPol.str("desktopMinAppVersion")),
			DesktopUpdateChannel:      syncPol.strDefault("desktopUpdateChannel", "stable"),
			DesktopUpdateFeedURL: func() string {
				if custom := strings.TrimSpace(syncPol.str("desktopUpdateFeedUrl")); custom != "" {
					return custom
				}
				if syncPol.strDefault("desktopUpdateSourceMode", "github_releases") == "github_releases" &&
					syncPol.strDefault("desktopUpdateChannel", "stable") != "disabled" {
					return "/api/v1/sync/desktop/update-feed"
				}
				return ""
			}(),
			DesktopDownloadURL:        strings.TrimSpace(syncPol.str("desktopDownloadUrl")),
			AllowWindowsServiceMode:   syncPol.enabledDefault("allowWindowsServiceMode", true),
			AllowExplorerIntegration:  syncPol.enabledDefault("allowExplorerIntegration", true),
			AllowOnDemandHydration:    syncPol.enabledDefault("allowOnDemandHydration", true),
			DefaultHydrationMode:      syncPol.strDefault("defaultHydrationMode", "full"),
			AllowMultiAccount:         syncPol.enabledDefault("allowMultiAccount", true),
			AllowWindowsHelloUnlock:   syncPol.enabledDefault("allowWindowsHelloUnlock", true),
			WindowsHelloCacheMinutes:  int(syncPol.integerDefault("windowsHelloCacheMinutes", 15)),
		}
	} else {
		syncDTO.AuthSessionTTLSeconds = 300
		syncDTO.DesktopTokenExpiryDays = 90
		syncDTO.PlanTTLMinutes = 60
		syncDTO.IgnoredFilenamePatterns = []string{}
		syncDTO.DefaultHydrationMode = "full"
		syncDTO.WindowsHelloCacheMinutes = 15
	}
	ssoProviders := []siteSSOProviderDTO{}
	ssoEnabled, forceSSO, ldapEnabled := false, false, false
	if h.FederationInfo != nil {
		if fed, ferr := h.FederationInfo.GetPublicIdentityInfo(ctx); ferr == nil {
			ssoEnabled = fed.SSOEnabled
			forceSSO = fed.ForceSSOLogin
			ldapEnabled = fed.LDAPEnabled
			for _, p := range fed.Providers {
				ssoProviders = append(ssoProviders, siteSSOProviderDTO{
					ProviderID: p.ProviderID,
					Kind:       p.Kind,
					Preset:     p.Preset,
					Name:       p.Name,
				})
			}
		}
	}
	passkeysEnabled := false
	if h.PasskeysInfo != nil {
		if pk, pkErr := h.PasskeysInfo.GetPublicPasskeyInfo(ctx); pkErr == nil {
			passkeysEnabled = pk.Enabled
		}
	}
	var aiDTO siteAIPolicyDTO
	if h.AIInfo != nil {
		if aiInfo, aErr := h.AIInfo.GetPublicAIInfo(ctx); aErr == nil {
			aiDTO = siteAIPolicyDTO{
				Enabled:               aiInfo.Enabled,
				SemanticSearchEnabled: aiInfo.SemanticSearchEnabled,
				RagEnabled:            aiInfo.RagEnabled,
				EditorAssistEnabled:   aiInfo.EditorAssistEnabled,
			}
		}
	}
	now := clock.Now(h.Clock).UTC()
	annActive := cfg.AnnouncementEnabled && (strings.TrimSpace(cfg.AnnouncementText) != "" || strings.TrimSpace(cfg.AnnouncementTitle) != "")
	if annActive && strings.TrimSpace(cfg.AnnouncementStartsAt) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(cfg.AnnouncementStartsAt)); err == nil && now.Before(ts) {
			annActive = false
		}
	}
	if annActive && strings.TrimSpace(cfg.AnnouncementEndsAt) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(cfg.AnnouncementEndsAt)); err == nil && now.After(ts) {
			annActive = false
		}
	}
	var annDTO *siteAnnouncementDTO
	if annActive {
		annDTO = &siteAnnouncementDTO{
			Enabled:     true,
			Level:       cfg.AnnouncementLevel,
			Title:       strings.TrimSpace(cfg.AnnouncementTitle),
			Message:     strings.TrimSpace(cfg.AnnouncementText),
			LinkURL:     strings.TrimSpace(cfg.AnnouncementLinkURL),
			LinkLabel:   strings.TrimSpace(cfg.AnnouncementLinkLabel),
			StartsAt:    strings.TrimSpace(cfg.AnnouncementStartsAt),
			EndsAt:      strings.TrimSpace(cfg.AnnouncementEndsAt),
			Dismissible: cfg.AnnouncementDismissible,
			Surfaces:    cfg.AnnouncementSurfaces,
		}
	}
	return siteConfigDTO{
		SiteName:            cfg.SiteName,
		SiteTagline:         cfg.SiteTagline,
		LogoURL:             cfg.LogoURL,
		FaviconURL:          cfg.FaviconURL,
		PublicBaseURL:       cfg.PublicBaseURL,
		DefaultLocale:       cfg.DefaultLocale,
		CustomFooterText:    cfg.CustomFooterText,
		SupportEmail:        cfg.SupportEmail,
		AnnouncementEnabled: annActive,
		AnnouncementText:    cfg.AnnouncementText,
		Announcement:        annDTO,
		Portal: sitePortalDTO{
			ConsoleURL:                 portal.ConsoleURL,
			UploadMultipartThresholdMB: portal.UploadMultipartThresholdMB,
			UploadChunkSizeMB:          portal.UploadChunkSizeMB,
			UploadConcurrency:          portal.UploadConcurrency,
			UploadHashConcurrency:      portal.UploadHashConcurrency,
			UploadMaxTransientRetries:  portal.UploadMaxTransientRetries,
			AvatarMaxSizeMB:            portal.AvatarMaxSizeMB,
			AvatarAllowedMIMETypes:     portal.AvatarAllowedMIMETypes,
			DirectorySearchEnabled:     portal.DirectorySearchEnabled,
			DirectoryShowEmail:         portal.DirectoryShowEmail,
			AllowPublicShares:           portal.AllowPublicShares,
			AllowShareAttachments:       portal.AllowShareAttachments,
			AllowTokenRevealAfterCreate: portal.AllowTokenRevealAfterCreate,
			ShareViewTTLMinutes:         portal.ShareViewTTLMinutes,
			ShareDefaultExpiryDays:     portal.ShareDefaultExpiryDays,
			RealtimeEnabled:            portal.RealtimeEnabled,
			RealtimeAutoRefresh:        portal.RealtimeAutoRefresh,
			RealtimeBaseURL:            portal.RealtimeBaseURL,
			DefaultPageSize:             portal.DefaultPageSize,
			SearchDebounceMs:            portal.SearchDebounceMs,
			EditorPasteUploadEnabled:    portal.EditorPasteUploadEnabled,
			EditorDropUploadEnabled:     portal.EditorDropUploadEnabled,
			EditorMaxConcurrentUploads:  portal.EditorMaxConcurrentUploads,
			EditorMaxFilesPerBatch:      portal.EditorMaxFilesPerBatch,
			EditorAttachmentSubfolder:              portal.EditorAttachmentSubfolder,
			EditorConflictPolicy:                   portal.EditorConflictPolicy,
			EditorAutoSaveDebounceMs:               portal.EditorAutoSaveDebounceMs,
			EditorAutoSaveMaxWaitMs:                portal.EditorAutoSaveMaxWaitMs,
			EditorMaxTransientSaveRetries:          portal.EditorMaxTransientSaveRetries,
			WorkspaceEnabledSuites:                 portal.WorkspaceEnabledSuites,
			WorkspaceDefaultHomeModules:            portal.WorkspaceDefaultHomeModules,
			WorkspaceZeroModalCreation:             portal.WorkspaceZeroModalCreation,
			WorkspaceDefaultDocWidth:               portal.WorkspaceDefaultDocWidth,
			WorkspaceSidePeekEnabled:               portal.WorkspaceSidePeekEnabled,
			WorkspaceAutoCollapseTreeOnFocusRoutes: portal.WorkspaceAutoCollapseTreeOnFocusRoutes,
			WorkspaceTabStripMode:                  portal.WorkspaceTabStripMode,
			CommentsAllowAttachments:               commentsAllowAtt,
			CommentsMaxAttachments:      commentsMaxAtt,
			CommentsMaxAttachmentSizeMB: commentsMaxAttMB,
			CommentsAllowedMIMETypes:    commentsAllowedMimes,
		},
		Auth: siteAuthPolicyDTO{
			MailDeliveryEnabled:      mailReady,
			AllowMagicLinkLogin:      mailReady && policies["security.login"].enabled("allowMagicLinkLogin"),
			AllowPasswordReset:       mailReady && policies["security.login"].enabled("allowSelfPasswordReset"),
			RegistrationMode:         regMode,
			PasswordMinLength:        int(policies["security.login"].integer("passwordMinLength")),
			PasswordRequireUppercase: policies["security.login"].enabled("passwordRequireUppercase"),
			PasswordRequireLowercase: policies["security.login"].enabled("passwordRequireLowercase"),
			PasswordRequireDigit:                     policies["security.login"].enabled("passwordRequireDigit"),
			PasswordRequireSymbol:                    policies["security.login"].enabled("passwordRequireSymbol"),
			RequireMfaForAllUsers:                    policies["security.login"].enabled("requireMfaForAllUsers"),
			RequireEmailVerificationOnPasswordChange: policies["security.login"].enabled("requireEmailVerificationOnPasswordChange"),
			RequireMfaOnPasswordChange:               policies["security.login"].enabled("requireMfaOnPasswordChange"),
			SSOEnabled:                               ssoEnabled,
			ForceSSOLogin:            forceSSO,
			LDAPEnabled:              ldapEnabled,
			SSOProviders:             ssoProviders,
			PasskeysEnabled:          passkeysEnabled,
		},
		Storage: siteStoragePolicyDTO{
			GlobalMaxFileBytes: policies["storage.quotas"].integer("globalMaxFileBytes"),
		},
		PATs: sitePATPolicyDTO{
			Enabled:          policies["pats"].enabled("enabled"),
			MaxTokensPerUser: int(policies["pats"].integer("maxTokensPerUser")),
			MaxExpiryDays:    int(policies["pats"].integer("maxExpiryDays")),
		},
		Preview: sitePreviewPolicyDTO{
			Enabled:                       policies["preview.renderer"].enabled("enabled"),
			WatermarkEnabled:              policies["preview.renderer"].enabled("watermarkEnabled"),
			WatermarkDeliveryMode:         policies["preview.renderer"].strDefault("watermarkDeliveryMode", "tiered"),
			WatermarkOpacity:              policies["preview.renderer"].number("watermarkOpacity"),
			WatermarkRotation:             policies["preview.renderer"].number("watermarkRotation"),
			WatermarkFontSize:             int(policies["preview.renderer"].integer("watermarkFontSize")),
			MaxPages:                      int(policies["preview.renderer"].integer("maxPages")),
			PollTimeoutSeconds:            int(policies["preview.renderer"].integerDefault("pollTimeoutSeconds", 120)),
			ZipPreviewMaxMB:               int(policies["preview.renderer"].integerDefault("zipPreviewMaxMb", 50)),
			CSVPreviewMaxRows:             int(policies["preview.renderer"].integerDefault("csvPreviewMaxRows", 500)),
			SecureRasterMode:              policies["preview.renderer"].strDefault("secureRasterMode", "off"),
			OfficeClientViewerMode:        policies["preview.renderer"].strDefault("officeClientViewerMode", "always_with_overlay"),
			OfficeClientMaxFileMB:         int(policies["preview.renderer"].integerDefault("officeClientMaxFileMb", 25)),
			OfficeClientPrefer:            policies["preview.renderer"].enabledDefault("officeClientPrefer", true) || strings.EqualFold(policies["preview.renderer"].strDefault("conversionStrategy", "client_only"), "client_only"),
			OfficeServerRenderEnabled:     policies["preview.renderer"].enabled("enabled") && !strings.EqualFold(policies["preview.renderer"].strDefault("conversionStrategy", "client_only"), "client_only"),
			DefaultSpreadsheetView:        policies["preview.renderer"].strDefault("defaultSpreadsheetView", "grid"),
			DefaultPresentationView:       policies["preview.renderer"].strDefault("defaultPresentationView", "slides"),
			SpreadsheetMaxFileMB:          int(policies["preview.renderer"].integerDefault("spreadsheetMaxFileMb", 30)),
			SpreadsheetMaxRowsPerSheet:    int(policies["preview.renderer"].integerDefault("spreadsheetMaxRowsPerSheet", 10000)),
			SpreadsheetMaxCols:            int(policies["preview.renderer"].integerDefault("spreadsheetMaxCols", 200)),
			SpreadsheetPageSize:           int(policies["preview.renderer"].integerDefault("spreadsheetPageSize", 200)),
			HideHiddenSheetsOnPreviewOnly: policies["preview.renderer"].enabledDefault("hideHiddenSheetsOnPreviewOnly", true),
			HideFormulasOnPreviewOnly:     policies["preview.renderer"].enabledDefault("hideFormulasOnPreviewOnly", true),
			EnabledFormats:                policies["preview.renderer"].formatList("enabledFormats"),
			DisabledFormats:               policies["preview.renderer"].formatList("disabledFormats"),
			EmailBlockRemoteImages:        policies["preview.renderer"].enabledDefault("emailBlockRemoteImages", true),
			StreamGrantTTLSeconds:         int(policies["storage.quotas"].integerDefault("streamGrantTtlSeconds", 300)),
			MaxInlineTextBytes:            policies["library.spaces"].integerDefault("maxInlineTextBytes", 4<<20),
		},
		Realtime: siteRealtimePolicyDTO{
			HeartbeatSeconds: int(policies["realtime.gateway"].integer("heartbeatSeconds")),
		},
		Sync:     syncDTO,
		AI:       aiDTO,
		Feedback: feedbackDTO,
		Features: siteFeaturesPolicyDTO{
			FulltextSearchEnabled:     policies["search.engine"].enabled("enabled"),
			CommentsEnabled:           policies["collab.comments"].enabled("enabled"),
			FeedbackEnabled:           feedbackDTO.Enabled,
			ApprovalsEnabled:          policies["library.approvals"].enabled("enabled"),
			LocksEnabled:              resolveLocksEnabled(policies),
			CollabEnabled:             policies["collab.engine"].enabled("enabled"),
			NotificationsEnabled:      policies["notifications"].enabled("inAppEnabled"),
			ImportEnabled:             hasSpaces && policies["library.spaces"].enabledDefault("importEnabled", true),
			SensitivityLabelsEnabled:  hasDLP && policies["security.dlp"].enabledDefault("sensitivityLabelsEnabled", true),
			WebPushConfigured:         strings.TrimSpace(policies["push.delivery"].str("vapidPublicKey")) != "",
			MobileOfflineCacheEnabled: policies["sync.clients"].enabled("allowMobileOfflineCache"),
		},
	}, nil
}

func (h Handlers) getSiteConfig(w http.ResponseWriter, r *http.Request, _ *access.Principal) {
	ctx := r.Context()
	dto, err := h.BuildSiteConfig(ctx)
	if err != nil {
		transport.ReportResult(ctx, transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
		return
	}
	transport.ReportResult(ctx, transport.Succeeded)
	w.Header().Set("Cache-Control", "public, max-age=30")
	h.Responder.OK(w, r, dto)
}

func (h Handlers) testMailDelivery(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Mail, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	if h.Mail == nil {
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.mail_unavailable", nil)
		return
	}
	var body mailTestRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	recipient := strings.TrimSpace(body.Recipient)
	addr, err := netmail.ParseAddress(recipient)
	if err != nil || strings.TrimSpace(addr.Address) == "" {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_recipient", nil)
		return
	}
	branding, _, _ := api.LoadSiteBranding(r.Context(), h.Store)
	siteName := strings.TrimSpace(branding.SiteName)
	if siteName == "" {
		siteName = "Kanri"
	}
	receipt, err := h.Mail.Deliver(r.Context(), MailMessage{
		Recipient: addr.Address,
		Subject:   siteName + " - Mail Delivery Test",
		Text:      "This is a connectivity test message from " + siteName + ".",
		HTML:      "<p>This is a connectivity test message from <strong>" + siteName + "</strong>.</p>",
	})
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.mail.test"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("runtimeconfig_namespace", "mail.delivery"),
		Outcome: audit.Succeeded,
	}
	if err != nil {
		ev.Outcome = audit.Failed
		// Audit emission is non-fatal when reporting mail probe failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.mail_test_failed", map[string]any{"stage": receipt.Stage})
		return
	}
	// Audit emission is non-fatal after successful mail probe delivery.
	_ = audit.Emit(r.Context(), h.Audit, ev)
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, mailTestResultDTO{
		Accepted:  receipt.Stage == "accepted",
		Stage:     receipt.Stage,
		Recipient: addr.Address,
	})
}

func (h Handlers) listFlags(w http.ResponseWriter, r *http.Request, _ access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	pg, errs := transport.ParseOffsetPage(r.URL.Query(), 20, 100, nil, "", "")
	if len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_pagination", nil, errs...)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var (
		rows  []api.FeatureFlag
		total int64
		err   error
	)
	if q != "" {
		if searcher, ok := h.Store.(api.FlagSearcher); ok {
			rows, total, err = searcher.SearchFlags(r.Context(), q, pg.Page, pg.PageSize)
		} else {
			rows, total, err = h.Store.ListFlags(r.Context(), pg.Page, pg.PageSize)
		}
	} else {
		rows, total, err = h.Store.ListFlags(r.Context(), pg.Page, pg.PageSize)
	}
	if err != nil {
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
		return
	}
	items := make([]flagDTO, 0, len(rows))
	for _, f := range rows {
		items = append(items, projectFlag(f))
	}
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, items, &transport.Meta{
		Page: &transport.PageMeta{
			Page:     pg.Page,
			PageSize: pg.PageSize,
			Total:    total,
			HasMore:  int64(pg.Page*pg.PageSize) < total,
		},
	})
}

func (h Handlers) createFlag(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	var body createFlagRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	key := strings.TrimSpace(body.Key)
	if errs := validateFlagFields(key, body.RolloutPercent, body.Description, body.Variant); len(errs) > 0 {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil, errs...)
		return
	}

	flag, err := h.Store.CreateFlag(r.Context(), api.CreateFlagInput{
		Key:            key,
		Description:    body.Description,
		Enabled:        body.Enabled,
		KillSwitch:     body.KillSwitch,
		RolloutPercent: body.RolloutPercent,
		AllowRoles:     body.AllowRoles,
		DenyRoles:      body.DenyRoles,
		AllowUIDs:      body.AllowUIDs,
		DenyUIDs:       body.DenyUIDs,
		Variant:        body.Variant,
		ActorAccountID: p.AccountID,
		Reason:         body.Reason,
	})
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.flag.create"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feature_flag", key),
		Outcome: audit.Succeeded,
	}
	switch {
	case err == nil:
		// Audit emission is non-fatal after the feature flag creation commits.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Succeeded)
		h.Responder.Created(w, r, projectFlag(flag))
	case errors.Is(err, api.ErrAlreadyExists):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for duplicate flag rejections.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusConflict, "runtimeconfig.flag_already_exists", nil)
	case errors.Is(err, api.ErrInvalidInput):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for invalid flag rejections.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil)
	default:
		ev.Outcome = audit.WriteFailure(err)
		// Audit emission is non-fatal on flag storage failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
	}
}

func (h Handlers) patchFlag(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	key := strings.TrimSpace(r.PathValue("key"))
	if !schemas.ValidFlagKey(key) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil)
		return
	}
	var body patchFlagRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	if body.RolloutPercent != nil && (*body.RolloutPercent < 0 || *body.RolloutPercent > 100) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil, transport.FieldError{
			Field:   "rolloutPercent",
			Code:    "validation.out_of_range",
			Params:  map[string]any{"min": 0, "max": 100},
			Message: "rolloutPercent must be between 0 and 100",
		})
		return
	}
	if body.Description != nil && utf8.RuneCountInString(strings.TrimSpace(*body.Description)) > maxDescRunes {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil, transport.FieldError{
			Field:   "description",
			Code:    "validation.max_length",
			Params:  map[string]any{"max": maxDescRunes},
			Message: "description exceeds maximum length",
		})
		return
	}
	if body.Variant != nil && utf8.RuneCountInString(strings.TrimSpace(*body.Variant)) > maxVariantRunes {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil, transport.FieldError{
			Field:   "variant",
			Code:    "validation.max_length",
			Params:  map[string]any{"max": maxVariantRunes},
			Message: "variant exceeds maximum length",
		})
		return
	}

	updated, err := h.Store.UpdateFlag(r.Context(), key, api.PatchFlagInput{
		Description:    body.Description,
		Enabled:        body.Enabled,
		KillSwitch:     body.KillSwitch,
		RolloutPercent: body.RolloutPercent,
		AllowRoles:     body.AllowRoles,
		DenyRoles:      body.DenyRoles,
		AllowUIDs:      body.AllowUIDs,
		DenyUIDs:       body.DenyUIDs,
		Variant:        body.Variant,
		ActorAccountID: p.AccountID,
		Reason:         body.Reason,
	})
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.flag.update"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feature_flag", key),
		Outcome: audit.Succeeded,
	}
	switch {
	case err == nil:
		// Audit emission is non-fatal after the feature flag update commits.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Succeeded)
		h.Responder.OK(w, r, projectFlag(updated))
	case errors.Is(err, api.ErrNotFound):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for missing flag updates.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.flag_not_found", nil)
	case errors.Is(err, api.ErrInvalidInput):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for invalid flag updates.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil)
	default:
		ev.Outcome = audit.WriteFailure(err)
		// Audit emission is non-fatal on flag storage failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
	}
}

func (h Handlers) deleteFlag(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	key := strings.TrimSpace(r.PathValue("key"))
	if !schemas.ValidFlagKey(key) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil)
		return
	}
	err := h.Store.DeleteFlag(r.Context(), key, p.AccountID, "")
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.flag.delete"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feature_flag", key),
		Outcome: audit.Succeeded,
	}
	switch {
	case err == nil:
		// Audit emission is non-fatal after the feature flag deletion commits.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Succeeded)
		h.Responder.NoContent(w, r)
	case errors.Is(err, api.ErrNotFound):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for missing flag deletions.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.flag_not_found", nil)
	default:
		ev.Outcome = audit.WriteFailure(err)
		// Audit emission is non-fatal on flag deletion storage failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
	}
}

func (h Handlers) setKillSwitch(w http.ResponseWriter, r *http.Request, p access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	release, ok := h.admit(w, r, admission.Guarded, admission.VerifiedUUID(p.AccountID))
	if !ok {
		return
	}
	defer release()

	key := strings.TrimSpace(r.PathValue("key"))
	if !schemas.ValidFlagKey(key) {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.invalid_flag", nil)
		return
	}
	var body killSwitchRequest
	if !h.Responder.Decode(w, r, &body) {
		return
	}
	updated, err := h.Store.SetKillSwitch(r.Context(), key, body.Active, p.AccountID, body.Reason)
	ev := audit.Event{
		Action:  audit.Define("runtimeconfig.flag.kill_switch"),
		Actor:   audit.UUID(p.AccountID),
		Object:  audit.Ref("feature_flag", key),
		Outcome: audit.Succeeded,
	}
	switch {
	case err == nil:
		// Audit emission is non-fatal after the kill-switch toggle commits.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Succeeded)
		h.Responder.OK(w, r, projectFlag(updated))
	case errors.Is(err, api.ErrNotFound):
		ev.Outcome = audit.Denied
		// Audit emission is non-fatal for missing flag kill-switch attempts.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		h.writeErr(w, r, http.StatusNotFound, "runtimeconfig.flag_not_found", nil)
	default:
		ev.Outcome = audit.WriteFailure(err)
		// Audit emission is non-fatal on kill-switch storage failures.
		_ = audit.Emit(r.Context(), h.Audit, ev)
		transport.ReportResult(r.Context(), transport.Failure(err))
		h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
	}
}

func (h Handlers) evaluateFlags(w http.ResponseWriter, r *http.Request, principal *access.Principal) {
	w.Header().Set("Cache-Control", "no-store")
	var subj admission.Subject
	if principal != nil && principal.AccountID != "" {
		subj = admission.VerifiedUUID(principal.AccountID)
	}
	release, ok := h.admit(w, r, admission.Lookup, subj)
	if !ok {
		return
	}
	defer release()

	rawKeys := strings.TrimSpace(r.URL.Query().Get("keys"))
	keys := parseKeyList(rawKeys)
	if len(keys) > maxEvaluateKeys {
		h.writeErr(w, r, http.StatusUnprocessableEntity, "runtimeconfig.too_many_keys", map[string]any{"max": maxEvaluateKeys})
		return
	}

	flagSubj := runtimecfg.FlagSubject{Anonymous: true}
	if principal != nil {
		flagSubj = runtimecfg.FlagSubject{
			AccountID: principal.AccountID,
			UID:       principal.UID,
			Anonymous: principal.AccountID == "" && principal.UID <= 0,
		}
		if principal.AccountID != "" && h.Roles != nil {
			roles, roleErr := h.Roles.RoleNamesByAccount(r.Context(), principal.AccountID)
			if roleErr != nil {
				transport.ReportResult(r.Context(), transport.Failure(roleErr))
				h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
				return
			}
			flagSubj.Roles = roles
		}
	}

	results := make(map[string]runtimecfg.FlagResult, len(keys))
	for _, key := range keys {
		res, err := h.Store.Evaluate(r.Context(), key, flagSubj)
		if err != nil {
			transport.ReportResult(r.Context(), transport.Failure(err))
			h.writeErr(w, r, http.StatusServiceUnavailable, "runtimeconfig.service_unavailable", nil)
			return
		}
		results[key] = res
	}
	transport.ReportResult(r.Context(), transport.Succeeded)
	h.Responder.OK(w, r, evaluateFlagsPayload{Flags: results})
}

func parseKeyList(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		k := strings.TrimSpace(part)
		if k == "" || slices.Contains(out, k) {
			continue
		}
		out = append(out, k)
	}
	return out
}

func validateFlagFields(key string, rollout int, desc, variant string) []transport.FieldError {
	var errs []transport.FieldError
	if !schemas.ValidFlagKey(key) {
		errs = append(errs, transport.FieldError{
			Field:   "key",
			Code:    "validation.invalid_format",
			Message: "flag key must be a lowercase identifier",
		})
	}
	if rollout < 0 || rollout > 100 {
		errs = append(errs, transport.FieldError{
			Field:   "rolloutPercent",
			Code:    "validation.out_of_range",
			Params:  map[string]any{"min": 0, "max": 100},
			Message: "rolloutPercent must be between 0 and 100",
		})
	}
	if utf8.RuneCountInString(strings.TrimSpace(desc)) > maxDescRunes {
		errs = append(errs, transport.FieldError{
			Field:   "description",
			Code:    "validation.max_length",
			Params:  map[string]any{"max": maxDescRunes},
			Message: "description exceeds maximum length",
		})
	}
	if utf8.RuneCountInString(strings.TrimSpace(variant)) > maxVariantRunes {
		errs = append(errs, transport.FieldError{
			Field:   "variant",
			Code:    "validation.max_length",
			Params:  map[string]any{"max": maxVariantRunes},
			Message: "variant exceeds maximum length",
		})
	}
	return errs
}

func toFieldErrors(issues []schemas.ValidationIssue) []transport.FieldError {
	out := make([]transport.FieldError, 0, len(issues))
	for _, issue := range issues {
		out = append(out, transport.FieldError{
			Field:   issue.Field,
			Code:    issue.Code,
			Params:  issue.Params,
			Message: issue.Code,
		})
	}
	return out
}

func projectFlag(f api.FeatureFlag) flagDTO {
	return flagDTO{
		Key:            f.Key,
		Description:    f.Description,
		Enabled:        f.Enabled,
		KillSwitch:     f.KillSwitch,
		RolloutPercent: f.RolloutPercent,
		AllowRoles:     f.AllowRoles,
		DenyRoles:      f.DenyRoles,
		AllowUIDs:      f.AllowUIDs,
		DenyUIDs:       f.DenyUIDs,
		Variant:        f.Variant,
		Version:        f.Version,
		UpdatedBy:      f.UpdatedBy,
		CreatedAt:      time.UnixMilli(f.CreatedAtMilli).UTC().Format(time.RFC3339),
		UpdatedAt:      time.UnixMilli(f.UpdatedAtMilli).UTC().Format(time.RFC3339),
	}
}
