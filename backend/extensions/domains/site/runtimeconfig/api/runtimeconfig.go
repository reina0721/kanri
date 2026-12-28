// Package api declares the public, storage-neutral contracts for dynamic runtime
// configuration namespaces, immutable revision history, and runtime feature flags.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
)

var (
	ErrNotFound         = errors.New("runtimeconfig: record not found")
	ErrAlreadyExists    = errors.New("runtimeconfig: record already exists")
	ErrRevisionNotFound = errors.New("runtimeconfig: revision not found")
	ErrInvalidInput     = errors.New("runtimeconfig: invalid input")
	ErrUnavailable      = errors.New("runtimeconfig: store unavailable")
)

// NamespaceRecord stores the active configuration document for a namespace.
type NamespaceRecord struct {
	Namespace      string
	Version        int64
	Values         map[string]any
	RawJSON        []byte
	UpdatedBy      string
	ChangeNote     string
	UpdatedAtMilli int64
}

// NamespaceSnapshot contains the records returned by one primary read.
type NamespaceSnapshot map[string]NamespaceRecord

// NamespaceBatchReader reads several committed namespaces in one operation.
type NamespaceBatchReader interface {
	GetNamespaces(ctx context.Context, namespaces []string) (NamespaceSnapshot, error)
}

// SiteConfigProvider returns the public site configuration payload for BFF aggregation.
type SiteConfigProvider interface {
	BuildSiteConfig(ctx context.Context) (any, error)
}

func (s NamespaceSnapshot) GetRaw(_ context.Context, namespace string) ([]byte, int64, bool, error) {
	rec, found := s[namespace]
	if !found {
		return nil, 0, false, nil
	}
	if len(rec.RawJSON) != 0 {
		return rec.RawJSON, rec.Version, true, nil
	}
	raw, err := json.Marshal(rec.Values)
	return raw, rec.Version, true, err
}

// NamespaceRevision stores one immutable historical snapshot of a namespace.
type NamespaceRevision struct {
	Namespace      string
	Version        int64
	Values         map[string]any
	RawJSON        []byte
	ActorAccountID string
	ChangeNote     string
	Action         string // "update" or "rollback"
	RestoredFrom   int64
	CreatedAtMilli int64
}

// FeatureFlag describes a runtime feature flag with rollout, targeting, and kill-switch.
type FeatureFlag struct {
	Key            string
	Description    string
	Enabled        bool
	KillSwitch     bool
	RolloutPercent int
	AllowRoles     []string
	DenyRoles      []string
	AllowUIDs      []int64
	DenyUIDs       []int64
	Variant        string
	Version        int64
	UpdatedBy      string
	CreatedAtMilli int64
	UpdatedAtMilli int64
}

// FeatureFlagRevision stores an immutable historical snapshot of a feature flag.
type FeatureFlagRevision struct {
	Key            string
	Version        int64
	Snapshot       FeatureFlag
	ActorAccountID string
	Action         string // "create", "update", "kill_switch", "delete"
	Reason         string
	CreatedAtMilli int64
}

// CreateFlagInput supplies the initial fields for a new feature flag.
type CreateFlagInput struct {
	Key            string
	Description    string
	Enabled        bool
	KillSwitch     bool
	RolloutPercent int
	AllowRoles     []string
	DenyRoles      []string
	AllowUIDs      []int64
	DenyUIDs       []int64
	Variant        string
	ActorAccountID string
	Reason         string
}

// PatchFlagInput applies partial updates to an existing feature flag.
type PatchFlagInput struct {
	Description    *string
	Enabled        *bool
	KillSwitch     *bool
	RolloutPercent *int
	AllowRoles     *[]string
	DenyRoles      *[]string
	AllowUIDs      *[]int64
	DenyUIDs       *[]int64
	Variant        *string
	ActorAccountID string
	Reason         string
}

// SecurityHeadersPolicy holds runtime-editable HTTP security response headers.
type SecurityHeadersPolicy struct {
	Enabled           bool
	HSTS              string
	FrameOptions      string
	ReferrerPolicy    string
	PermissionsPolicy string
}

type securityHeadersJSON struct {
	Enabled           bool   `json:"enabled"`
	HSTS              string `json:"hsts"`
	FrameOptions      string `json:"frameOptions"`
	ReferrerPolicy    string `json:"referrerPolicy"`
	PermissionsPolicy string `json:"permissionsPolicy"`
}

// DefaultSecurityHeadersPolicy returns the hardened default security headers policy.
func DefaultSecurityHeadersPolicy() SecurityHeadersPolicy {
	return SecurityHeadersPolicy{
		Enabled:           true,
		HSTS:              "max-age=31536000; includeSubDomains",
		FrameOptions:      "DENY",
		ReferrerPolicy:    "strict-origin-when-cross-origin",
		PermissionsPolicy: "camera=(), microphone=(), geolocation=()",
	}
}

// LoadSecurityHeaders loads the active "security.headers" namespace overlaid on defaults.
func LoadSecurityHeaders(ctx context.Context, reader runtimecfg.Reader) (SecurityHeadersPolicy, int64, error) {
	def := DefaultSecurityHeadersPolicy()
	loaded, ver, err := runtimecfg.Load(ctx, reader, "security.headers", securityHeadersJSON{
		Enabled:           def.Enabled,
		HSTS:              def.HSTS,
		FrameOptions:      def.FrameOptions,
		ReferrerPolicy:    def.ReferrerPolicy,
		PermissionsPolicy: def.PermissionsPolicy,
	})
	if err != nil {
		return def, ver, err
	}
	return SecurityHeadersPolicy{
		Enabled:           loaded.Enabled,
		HSTS:              loaded.HSTS,
		FrameOptions:      loaded.FrameOptions,
		ReferrerPolicy:    loaded.ReferrerPolicy,
		PermissionsPolicy: loaded.PermissionsPolicy,
	}, ver, nil
}

// SiteBrandingPolicy holds console-editable site identity, announcements, and public URL settings.
type SiteBrandingPolicy struct {
	SiteName                string
	SiteTagline             string
	LogoURL                 string
	FaviconURL              string
	PublicBaseURL           string
	DefaultLocale           string
	CustomFooterText        string
	SupportEmail            string
	AnnouncementEnabled     bool
	AnnouncementText        string
	AnnouncementTitle       string
	AnnouncementLevel       string
	AnnouncementLinkURL     string
	AnnouncementLinkLabel   string
	AnnouncementStartsAt    string
	AnnouncementEndsAt      string
	AnnouncementDismissible bool
	AnnouncementSurfaces    []string
}

type siteBrandingJSON struct {
	SiteName                string   `json:"siteName"`
	SiteTagline             string   `json:"siteTagline"`
	LogoURL                 string   `json:"logoUrl"`
	FaviconURL              string   `json:"faviconUrl"`
	PublicBaseURL           string   `json:"publicBaseUrl"`
	DefaultLocale           string   `json:"defaultLocale"`
	CustomFooterText        string   `json:"customFooterText"`
	SupportEmail            string   `json:"supportEmail"`
	AnnouncementEnabled     bool     `json:"announcementEnabled"`
	AnnouncementText        string   `json:"announcementText"`
	AnnouncementTitle       string   `json:"announcementTitle"`
	AnnouncementLevel       string   `json:"announcementLevel"`
	AnnouncementLinkURL     string   `json:"announcementLinkUrl"`
	AnnouncementLinkLabel   string   `json:"announcementLinkLabel"`
	AnnouncementStartsAt    string   `json:"announcementStartsAt"`
	AnnouncementEndsAt      string   `json:"announcementEndsAt"`
	AnnouncementDismissible bool     `json:"announcementDismissible"`
	AnnouncementSurfaces    []string `json:"announcementSurfaces"`
}

// DefaultSiteBrandingPolicy returns clean defaults for namespace "site.branding".
func DefaultSiteBrandingPolicy() SiteBrandingPolicy {
	return SiteBrandingPolicy{
		SiteName:                "Kanri",
		DefaultLocale:           "en",
		AnnouncementLevel:       "info",
		AnnouncementDismissible: true,
		AnnouncementSurfaces:    []string{"web", "console", "desktop"},
	}
}

// LoadSiteBranding loads namespace "site.branding" overlaid onto defaults.
func LoadSiteBranding(ctx context.Context, reader runtimecfg.Reader) (SiteBrandingPolicy, int64, error) {
	def := DefaultSiteBrandingPolicy()
	loaded, ver, err := runtimecfg.Load(ctx, reader, "site.branding", siteBrandingJSON{
		SiteName:                def.SiteName,
		SiteTagline:             def.SiteTagline,
		LogoURL:                 def.LogoURL,
		FaviconURL:              def.FaviconURL,
		PublicBaseURL:           def.PublicBaseURL,
		DefaultLocale:           def.DefaultLocale,
		CustomFooterText:        def.CustomFooterText,
		SupportEmail:            def.SupportEmail,
		AnnouncementEnabled:     def.AnnouncementEnabled,
		AnnouncementText:        def.AnnouncementText,
		AnnouncementTitle:       def.AnnouncementTitle,
		AnnouncementLevel:       def.AnnouncementLevel,
		AnnouncementLinkURL:     def.AnnouncementLinkURL,
		AnnouncementLinkLabel:   def.AnnouncementLinkLabel,
		AnnouncementStartsAt:    def.AnnouncementStartsAt,
		AnnouncementEndsAt:      def.AnnouncementEndsAt,
		AnnouncementDismissible: def.AnnouncementDismissible,
		AnnouncementSurfaces:    def.AnnouncementSurfaces,
	})
	if err != nil {
		return def, ver, err
	}
	level := loaded.AnnouncementLevel
	if level != "info" && level != "warning" && level != "critical" {
		level = "info"
	}
	surfaces := loaded.AnnouncementSurfaces
	if len(surfaces) == 0 {
		surfaces = def.AnnouncementSurfaces
	}
	return SiteBrandingPolicy{
		SiteName:                loaded.SiteName,
		SiteTagline:             loaded.SiteTagline,
		LogoURL:                 loaded.LogoURL,
		FaviconURL:              loaded.FaviconURL,
		PublicBaseURL:           loaded.PublicBaseURL,
		DefaultLocale:           loaded.DefaultLocale,
		CustomFooterText:        loaded.CustomFooterText,
		SupportEmail:            loaded.SupportEmail,
		AnnouncementEnabled:     loaded.AnnouncementEnabled,
		AnnouncementText:        loaded.AnnouncementText,
		AnnouncementTitle:       loaded.AnnouncementTitle,
		AnnouncementLevel:       level,
		AnnouncementLinkURL:     loaded.AnnouncementLinkURL,
		AnnouncementLinkLabel:   loaded.AnnouncementLinkLabel,
		AnnouncementStartsAt:    loaded.AnnouncementStartsAt,
		AnnouncementEndsAt:      loaded.AnnouncementEndsAt,
		AnnouncementDismissible: loaded.AnnouncementDismissible,
		AnnouncementSurfaces:    surfaces,
	}, ver, nil
}

type SharePolicy = struct {
	AllowPublicShares, AllowShareAttachments bool
	ViewTTL                                  time.Duration
}

type SharePolicyReader interface {
	SharePolicy(context.Context) (SharePolicy, error)
}

// SitePortalPolicy holds console-editable web user portal runtime defaults and feature switches.
type SitePortalPolicy struct {
	ConsoleURL                 string
	UploadMultipartThresholdMB int
	UploadChunkSizeMB          int
	UploadConcurrency          int
	UploadHashConcurrency      int
	UploadMaxTransientRetries  int
	AvatarMaxSizeMB            int
	AvatarAllowedMIMETypes     []string
	DirectorySearchEnabled     bool
	DirectoryShowEmail         bool
	AllowPublicShares           bool
	AllowShareAttachments       bool
	AllowTokenRevealAfterCreate bool
	ShareViewTTLMinutes         int
	ShareDefaultExpiryDays     int
	RealtimeEnabled            bool
	RealtimeAutoRefresh        bool
	RealtimeBaseURL            string
	DefaultPageSize            int
	SearchDebounceMs           int
	EditorPasteUploadEnabled   bool
	EditorDropUploadEnabled    bool
	EditorMaxConcurrentUploads             int
	EditorMaxFilesPerBatch                 int
	EditorAttachmentSubfolder              string
	EditorConflictPolicy                   string
	EditorAutoSaveDebounceMs               int
	EditorAutoSaveMaxWaitMs                int
	EditorMaxTransientSaveRetries          int
	WorkspaceEnabledSuites                 []string
	WorkspaceDefaultHomeModules            []string
	WorkspaceZeroModalCreation             bool
	WorkspaceDefaultDocWidth               string
	WorkspaceSidePeekEnabled               bool
	WorkspaceAutoCollapseTreeOnFocusRoutes bool
	WorkspaceTabStripMode                  string
}

type sitePortalJSON struct {
	ConsoleURL                             string   `json:"consoleUrl"`
	UploadMultipartThresholdMB             int      `json:"uploadMultipartThresholdMb"`
	UploadChunkSizeMB                      int      `json:"uploadChunkSizeMb"`
	UploadConcurrency                      int      `json:"uploadConcurrency"`
	UploadHashConcurrency                  int      `json:"uploadHashConcurrency"`
	UploadMaxTransientRetries              int      `json:"uploadMaxTransientRetries"`
	AvatarMaxSizeMB                        int      `json:"avatarMaxSizeMb"`
	AvatarAllowedMIMETypes                 []string `json:"avatarAllowedMimeTypes"`
	DirectorySearchEnabled                 bool     `json:"directorySearchEnabled"`
	DirectoryShowEmail                     bool     `json:"directoryShowEmail"`
	AllowPublicShares                      bool     `json:"allowPublicShares"`
	AllowShareAttachments                  bool     `json:"allowShareAttachments"`
	AllowTokenRevealAfterCreate            bool     `json:"allowTokenRevealAfterCreate"`
	ShareViewTTLMinutes                    int      `json:"shareViewTtlMinutes"`
	ShareDefaultExpiryDays                 int      `json:"shareDefaultExpiryDays"`
	RealtimeEnabled                        bool     `json:"realtimeEnabled"`
	RealtimeAutoRefresh                    bool     `json:"realtimeAutoRefresh"`
	RealtimeBaseURL                        string   `json:"realtimeBaseUrl"`
	DefaultPageSize                        int      `json:"defaultPageSize"`
	SearchDebounceMs                       int      `json:"searchDebounceMs"`
	EditorPasteUploadEnabled               bool     `json:"editorPasteUploadEnabled"`
	EditorDropUploadEnabled                bool     `json:"editorDropUploadEnabled"`
	EditorMaxConcurrentUploads             int      `json:"editorMaxConcurrentUploads"`
	EditorMaxFilesPerBatch                 int      `json:"editorMaxFilesPerBatch"`
	EditorAttachmentSubfolder              string   `json:"editorAttachmentSubfolder"`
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
}

// DefaultSitePortalPolicy returns clean defaults for namespace "site.portal".
func DefaultSitePortalPolicy() SitePortalPolicy {
	return SitePortalPolicy{
		ConsoleURL:                             "",
		UploadMultipartThresholdMB:             16,
		UploadChunkSizeMB:                      8,
		UploadConcurrency:                      3,
		UploadHashConcurrency:                  4,
		UploadMaxTransientRetries:              3,
		AvatarMaxSizeMB:                        5,
		AvatarAllowedMIMETypes:                 []string{"image/jpeg", "image/png", "image/webp", "image/gif"},
		DirectorySearchEnabled:                 true,
		DirectoryShowEmail:                     true,
		AllowPublicShares:                      true,
		AllowShareAttachments:                  true,
		AllowTokenRevealAfterCreate:            true,
		ShareViewTTLMinutes:                    30,
		ShareDefaultExpiryDays:                 7,
		RealtimeEnabled:                        true,
		RealtimeAutoRefresh:                    false,
		RealtimeBaseURL:                        "",
		DefaultPageSize:                        50,
		SearchDebounceMs:                       250,
		EditorPasteUploadEnabled:               true,
		EditorDropUploadEnabled:                true,
		EditorMaxConcurrentUploads:             3,
		EditorMaxFilesPerBatch:                 20,
		EditorAttachmentSubfolder:              "",
		EditorConflictPolicy:                   "auto_merge_clean",
		EditorAutoSaveDebounceMs:               1500,
		EditorAutoSaveMaxWaitMs:                10000,
		EditorMaxTransientSaveRetries:          2,
		WorkspaceEnabledSuites:                 []string{"doc", "sheet", "bitable", "form", "whiteboard", "mindnote"},
		WorkspaceDefaultHomeModules:            []string{"quick_launch", "spaces", "bookmarks", "recent", "reviews", "activity"},
		WorkspaceZeroModalCreation:             true,
		WorkspaceDefaultDocWidth:               "reading",
		WorkspaceSidePeekEnabled:               true,
		WorkspaceAutoCollapseTreeOnFocusRoutes: true,
		WorkspaceTabStripMode:                  "hidden",
	}
}

func sanitizeEditorSubfolder(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 64 || s == "." || s == ".." {
		return ""
	}
	if strings.ContainsAny(s, `/\:*?"<>|`) || strings.Contains(s, "..") {
		return ""
	}
	return s
}

func filterAllowedUnique(values, allowed, fallback []string) []string {
	out := make([]string, 0, len(values))
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" || !slices.Contains(allowed, v) || slices.Contains(out, v) {
			continue
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return slices.Clone(fallback)
	}
	return out
}

// LoadSitePortal loads namespace "site.portal" overlaid onto defaults.
func LoadSitePortal(ctx context.Context, reader runtimecfg.Reader) (SitePortalPolicy, int64, error) {
	def := DefaultSitePortalPolicy()
	loaded, ver, err := runtimecfg.Load(ctx, reader, "site.portal", sitePortalJSON{
		ConsoleURL:                             def.ConsoleURL,
		UploadMultipartThresholdMB:             def.UploadMultipartThresholdMB,
		UploadChunkSizeMB:                      def.UploadChunkSizeMB,
		UploadConcurrency:                      def.UploadConcurrency,
		UploadHashConcurrency:                  def.UploadHashConcurrency,
		UploadMaxTransientRetries:              def.UploadMaxTransientRetries,
		AvatarMaxSizeMB:                        def.AvatarMaxSizeMB,
		AvatarAllowedMIMETypes:                 append([]string(nil), def.AvatarAllowedMIMETypes...),
		DirectorySearchEnabled:                 def.DirectorySearchEnabled,
		DirectoryShowEmail:                     def.DirectoryShowEmail,
		AllowPublicShares:                      def.AllowPublicShares,
		AllowShareAttachments:                  def.AllowShareAttachments,
		AllowTokenRevealAfterCreate:            def.AllowTokenRevealAfterCreate,
		ShareViewTTLMinutes:                    def.ShareViewTTLMinutes,
		ShareDefaultExpiryDays:                 def.ShareDefaultExpiryDays,
		RealtimeEnabled:                        def.RealtimeEnabled,
		RealtimeAutoRefresh:                    def.RealtimeAutoRefresh,
		RealtimeBaseURL:                        def.RealtimeBaseURL,
		DefaultPageSize:                        def.DefaultPageSize,
		SearchDebounceMs:                       def.SearchDebounceMs,
		EditorPasteUploadEnabled:               def.EditorPasteUploadEnabled,
		EditorDropUploadEnabled:                def.EditorDropUploadEnabled,
		EditorMaxConcurrentUploads:             def.EditorMaxConcurrentUploads,
		EditorMaxFilesPerBatch:                 def.EditorMaxFilesPerBatch,
		EditorAttachmentSubfolder:              def.EditorAttachmentSubfolder,
		EditorConflictPolicy:                   def.EditorConflictPolicy,
		EditorAutoSaveDebounceMs:               def.EditorAutoSaveDebounceMs,
		EditorAutoSaveMaxWaitMs:                def.EditorAutoSaveMaxWaitMs,
		EditorMaxTransientSaveRetries:          def.EditorMaxTransientSaveRetries,
		WorkspaceEnabledSuites:                 slices.Clone(def.WorkspaceEnabledSuites),
		WorkspaceDefaultHomeModules:            slices.Clone(def.WorkspaceDefaultHomeModules),
		WorkspaceZeroModalCreation:             def.WorkspaceZeroModalCreation,
		WorkspaceDefaultDocWidth:               def.WorkspaceDefaultDocWidth,
		WorkspaceSidePeekEnabled:               def.WorkspaceSidePeekEnabled,
		WorkspaceAutoCollapseTreeOnFocusRoutes: def.WorkspaceAutoCollapseTreeOnFocusRoutes,
		WorkspaceTabStripMode:                  def.WorkspaceTabStripMode,
	})
	if err != nil {
		return def, ver, err
	}
	mimes := loaded.AvatarAllowedMIMETypes
	if len(mimes) == 0 {
		mimes = append([]string(nil), def.AvatarAllowedMIMETypes...)
	}
	maxConc := loaded.EditorMaxConcurrentUploads
	if maxConc < 1 || maxConc > 10 {
		maxConc = def.EditorMaxConcurrentUploads
	}
	maxBatch := loaded.EditorMaxFilesPerBatch
	if maxBatch < 1 || maxBatch > 100 {
		maxBatch = def.EditorMaxFilesPerBatch
	}
	hashConc := loaded.UploadHashConcurrency
	if hashConc < 1 || hashConc > 8 {
		hashConc = def.UploadHashConcurrency
	}
	maxRetries := loaded.UploadMaxTransientRetries
	if maxRetries < 0 || maxRetries > 5 {
		maxRetries = def.UploadMaxTransientRetries
	}
	suites := filterAllowedUnique(loaded.WorkspaceEnabledSuites, def.WorkspaceEnabledSuites, def.WorkspaceEnabledSuites)
	homeModules := filterAllowedUnique(loaded.WorkspaceDefaultHomeModules, def.WorkspaceDefaultHomeModules, def.WorkspaceDefaultHomeModules)
	docWidth := strings.TrimSpace(loaded.WorkspaceDefaultDocWidth)
	if docWidth != "reading" && docWidth != "wide" && docWidth != "full" {
		docWidth = def.WorkspaceDefaultDocWidth
	}
	tabStripMode := strings.TrimSpace(loaded.WorkspaceTabStripMode)
	if tabStripMode != "hidden" && tabStripMode != "compact" {
		tabStripMode = def.WorkspaceTabStripMode
	}
	conflictPolicy := strings.TrimSpace(loaded.EditorConflictPolicy)
	if conflictPolicy != "auto_merge_clean" && conflictPolicy != "prompt_always" && conflictPolicy != "auto_branch_copy" {
		conflictPolicy = def.EditorConflictPolicy
	}
	autoSaveDebounceMs := loaded.EditorAutoSaveDebounceMs
	if autoSaveDebounceMs < 400 || autoSaveDebounceMs > 10000 {
		autoSaveDebounceMs = def.EditorAutoSaveDebounceMs
	}
	autoSaveMaxWaitMs := loaded.EditorAutoSaveMaxWaitMs
	if autoSaveMaxWaitMs < 2000 || autoSaveMaxWaitMs > 60000 {
		autoSaveMaxWaitMs = def.EditorAutoSaveMaxWaitMs
	}
	maxSaveRetries := loaded.EditorMaxTransientSaveRetries
	if maxSaveRetries < 0 || maxSaveRetries > 5 {
		maxSaveRetries = def.EditorMaxTransientSaveRetries
	}
	return SitePortalPolicy{
		ConsoleURL:                             loaded.ConsoleURL,
		UploadMultipartThresholdMB:             loaded.UploadMultipartThresholdMB,
		UploadChunkSizeMB:                      loaded.UploadChunkSizeMB,
		UploadConcurrency:                      loaded.UploadConcurrency,
		UploadHashConcurrency:                  hashConc,
		UploadMaxTransientRetries:              maxRetries,
		AvatarMaxSizeMB:                        loaded.AvatarMaxSizeMB,
		AvatarAllowedMIMETypes:                 mimes,
		DirectorySearchEnabled:                 loaded.DirectorySearchEnabled,
		DirectoryShowEmail:                     loaded.DirectoryShowEmail,
		AllowPublicShares:                      loaded.AllowPublicShares,
		AllowShareAttachments:                  loaded.AllowShareAttachments,
		AllowTokenRevealAfterCreate:            loaded.AllowTokenRevealAfterCreate,
		ShareViewTTLMinutes:                    loaded.ShareViewTTLMinutes,
		ShareDefaultExpiryDays:                 loaded.ShareDefaultExpiryDays,
		RealtimeEnabled:                        loaded.RealtimeEnabled,
		RealtimeAutoRefresh:                    loaded.RealtimeAutoRefresh,
		RealtimeBaseURL:                        loaded.RealtimeBaseURL,
		DefaultPageSize:                        loaded.DefaultPageSize,
		SearchDebounceMs:                       loaded.SearchDebounceMs,
		EditorPasteUploadEnabled:               loaded.EditorPasteUploadEnabled,
		EditorDropUploadEnabled:                loaded.EditorDropUploadEnabled,
		EditorMaxConcurrentUploads:             maxConc,
		EditorMaxFilesPerBatch:                 maxBatch,
		EditorAttachmentSubfolder:              sanitizeEditorSubfolder(loaded.EditorAttachmentSubfolder),
		EditorConflictPolicy:                   conflictPolicy,
		EditorAutoSaveDebounceMs:               autoSaveDebounceMs,
		EditorAutoSaveMaxWaitMs:                autoSaveMaxWaitMs,
		EditorMaxTransientSaveRetries:          maxSaveRetries,
		WorkspaceEnabledSuites:                 suites,
		WorkspaceDefaultHomeModules:            homeModules,
		WorkspaceZeroModalCreation:             loaded.WorkspaceZeroModalCreation,
		WorkspaceDefaultDocWidth:               docWidth,
		WorkspaceSidePeekEnabled:               loaded.WorkspaceSidePeekEnabled,
		WorkspaceAutoCollapseTreeOnFocusRoutes: loaded.WorkspaceAutoCollapseTreeOnFocusRoutes,
		WorkspaceTabStripMode:                  tabStripMode,
	}, ver, nil
}

// MailDeliveryPolicy holds console-editable outbound mail transport settings (namespace "mail.delivery").
type MailDeliveryPolicy struct {
	Enabled        bool
	Host           string
	Port           int
	TLSMode        string
	Username       string
	Password       string
	FromAddress    string
	FromName       string
	TimeoutSeconds int
}

type mailDeliveryJSON struct {
	Enabled        bool   `json:"enabled"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	TLSMode        string `json:"tlsMode"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	FromAddress    string `json:"fromAddress"`
	FromName       string `json:"fromName"`
	TimeoutSeconds int    `json:"timeoutSeconds"`
}

// DefaultMailDeliveryPolicy returns safe defaults for namespace "mail.delivery".
func DefaultMailDeliveryPolicy() MailDeliveryPolicy {
	return MailDeliveryPolicy{
		Enabled:        false,
		Port:           587,
		TLSMode:        "mandatory",
		TimeoutSeconds: 15,
	}
}

// LoadMailDelivery loads namespace "mail.delivery" overlaid onto defaults.
func LoadMailDelivery(ctx context.Context, reader runtimecfg.Reader) (MailDeliveryPolicy, int64, bool, error) {
	def := DefaultMailDeliveryPolicy()
	if reader == nil {
		return def, 0, false, nil
	}
	raw, ver, found, err := reader.GetRaw(ctx, "mail.delivery")
	if err != nil || !found || len(raw) == 0 {
		return def, ver, false, err
	}
	cur := mailDeliveryJSON{
		Enabled:        def.Enabled,
		Host:           def.Host,
		Port:           def.Port,
		TLSMode:        def.TLSMode,
		Username:       def.Username,
		Password:       def.Password,
		FromAddress:    def.FromAddress,
		FromName:       def.FromName,
		TimeoutSeconds: def.TimeoutSeconds,
	}
	if err := json.Unmarshal(raw, &cur); err != nil {
		return def, ver, false, err
	}
	return MailDeliveryPolicy{
		Enabled:        cur.Enabled,
		Host:           cur.Host,
		Port:           cur.Port,
		TLSMode:        cur.TLSMode,
		Username:       cur.Username,
		Password:       cur.Password,
		FromAddress:    cur.FromAddress,
		FromName:       cur.FromName,
		TimeoutSeconds: cur.TimeoutSeconds,
	}, ver, true, nil
}

// FlagSearcher optionally extends Store with server-side search filtering over feature flags.
type FlagSearcher interface {
	SearchFlags(ctx context.Context, query string, page, pageSize int) ([]FeatureFlag, int64, error)
}

// Store is the full administrative and runtime contract provided as "runtimecfg.store@1".
type Store interface {
	runtimecfg.Reader
	runtimecfg.FlagEvaluator

	GetNamespace(ctx context.Context, namespace string) (NamespaceRecord, bool, error)
	PutNamespace(ctx context.Context, namespace string, values map[string]any, actorAccountID, changeNote string) (NamespaceRecord, error)
	ListNamespaceRevisions(ctx context.Context, namespace string, page, pageSize int) ([]NamespaceRevision, int64, error)
	RollbackNamespace(ctx context.Context, namespace string, targetVersion int64, actorAccountID, changeNote string) (NamespaceRecord, error)

	ListFlags(ctx context.Context, page, pageSize int) ([]FeatureFlag, int64, error)
	GetFlag(ctx context.Context, key string) (FeatureFlag, bool, error)
	CreateFlag(ctx context.Context, in CreateFlagInput) (FeatureFlag, error)
	UpdateFlag(ctx context.Context, key string, in PatchFlagInput) (FeatureFlag, error)
	DeleteFlag(ctx context.Context, key, actorAccountID, reason string) error
	SetKillSwitch(ctx context.Context, key string, active bool, actorAccountID, reason string) (FeatureFlag, error)
}

// CloneValues returns a shallow-safe deep copy of a JSON-compatible map.
func CloneValues(src map[string]any) map[string]any {
	if len(src) == 0 {
		return map[string]any{}
	}
	raw, err := json.Marshal(src)
	if err != nil {
		out := make(map[string]any, len(src))
		for k, v := range src {
			out[k] = v
		}
		return out
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}
