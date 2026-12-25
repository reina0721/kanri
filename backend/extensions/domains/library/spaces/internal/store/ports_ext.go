package store

import (
	"context"
	"io"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/docpreview"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/infra/hotcache"
	"github.com/reina0721/kanri/backend/contracts/infra/jobs"
	"github.com/reina0721/kanri/backend/contracts/infra/realtime"
	"github.com/reina0721/kanri/backend/contracts/infra/runtimecfg"
	"github.com/reina0721/kanri/backend/contracts/infra/secrets"
)

// Structural cross-leaf ports (unnamed struct aliases, zero cross-leaf Go imports).

type EffectiveNodePolicy = struct {
	InheritParent    bool
	RequireStepUp2FA bool
	ApprovalRequired bool
	AllowedCIDRs     []string
}

type ACLPolicyEvaluator interface {
	EffectiveNodePolicy(ctx context.Context, spaceID, nodeID string, ancestorIDs []string) (EffectiveNodePolicy, error)
}

type DLPCheckIPResult = struct {
	Allowed bool
	Reason  string
}

type DLPStepUpStatus = struct {
	Verified  bool
	Method    string
	ExpiresAt int64
}

type DLPEvaluator interface {
	CheckDownloadIP(ctx context.Context, clientIP string, nodeAllowedCIDRs []string) DLPCheckIPResult
	CheckStepUp(ctx context.Context, accountID, sessionID, scope, targetID string) (DLPStepUpStatus, error)
	RequireStepUpOnSensitiveDownload(ctx context.Context) bool
}

type SensitivityPolicy = struct {
	LabelID           string
	Key               string
	Name              string
	Color             string
	Rank              int
	ForceWatermark    bool
	ForbidPublicShare bool
	ForbidAnyShare    bool
	RequireStepUp2FA  bool
	DisableDownload   bool
	AllowedCidrs      []string
}

type SensitivityResolver interface {
	ResolveEffectivePolicy(ctx context.Context, labelIDs []string) (SensitivityPolicy, error)
}

type TeamSummary = struct {
	TeamID          string
	Slug            string
	Name            string
	Kind            string
	ParentTeamID    string
	AncestorTeamIDs []string
	MemberCount     int64
}

type TeamMembershipEntry = struct {
	TeamID          string
	TeamName        string
	Role            string
	AncestorTeamIDs []string
}

type OrgCeilingEntry = struct {
	TeamID            string
	TeamName          string
	DeniedPermissions []string
}

type AccountOrgContext = struct {
	DirectTeams      []TeamMembershipEntry
	EffectiveTeamIDs []string
	ManagedTeamIDs   []string
	OrgCeilings      []OrgCeilingEntry
	ManagerAccountID string
	AncestorManagers []string
	PrimaryTeamID    string
	SubordinateIDs   []string
}

type TeamsMembership interface {
	BatchTeamSummaries(ctx context.Context, teamIDs []string) (map[string]TeamSummary, error)
}

type teamsOrgContextReader interface {
	ResolveAccountOrgContext(ctx context.Context, accountID string) (AccountOrgContext, error)
}

type teamsOwnedIDsReader interface {
	ResolveAccountOwnedTeamIDs(ctx context.Context, accountID string) ([]string, error)
}

type teamsOwnerCountReader interface {
	BatchTeamOwnerCounts(ctx context.Context, teamIDs []string) (map[string]int64, error)
}

type teamsAllSummariesReader interface {
	ListAllTeamSummaries(ctx context.Context) ([]TeamSummary, error)
}

type teamsValidator interface {
	ValidateTeamsExist(ctx context.Context, teamIDs []string) ([]string, error)
}

type TeamOwnerRef = struct {
	TeamID          string
	TeamName        string
	LeadAccountID   string
	OwnerAccountIDs []string
}

type teamsOwnerResolver interface {
	ResolveTeamOwners(ctx context.Context, teamID string, includeAncestors bool) ([]TeamOwnerRef, error)
}

type InitialTeamGrant = struct {
	TeamID          string
	PresetKey       string
	TeamRoleScope   string
	IncludeSubteams *bool
}

type SpaceGovernanceInitInput = struct {
	SpaceID            string
	StewardTeamIDs     []string
	MemberPreset       string
	PublicAccessPreset string
	SharedTeamGrants   []InitialTeamGrant
	ActorAccountID     string
	Now                int64
}

type SpaceGovernanceSummary = struct {
	DirectManagerUserIDs []string
	ManagerTeamIDs       []string
	ManagerRoleNames     []string
	TeamRuleTeamIDs      []string
	AllUsersPreset       string
	AllUsersCapabilities []string
	RuleCount            int
}

type aclDepartmentSpaceInitializer interface {
	InitDepartmentSpaceRules(ctx context.Context, spaceID, ownerTeamID, memberPresetOverride, actorAccountID string, now int64) error
}

type aclSpaceGovernanceInitializer interface {
	InitSpaceGovernanceRules(ctx context.Context, in SpaceGovernanceInitInput) error
	SyncSpaceStewardRules(ctx context.Context, spaceID string, oldStewardTeamIDs, newStewardTeamIDs []string, memberPreset, syncMode, actorAccountID string, now int64) error
}

type aclSpaceGovernanceSummaryReader interface {
	BatchSpaceGovernanceSummary(ctx context.Context, spaceIDs []string) (map[string]SpaceGovernanceSummary, error)
}

type LockCheckResult = struct {
	Allowed       bool
	LockedBy      string
	LockKind      string
	LockExpiresAt int64
}

type LocksChecker interface {
	CheckWriteAllowed(ctx context.Context, spaceID, nodeID, accountID string) (LockCheckResult, error)
}

type batchLocksChecker interface {
	CheckWriteAllowedBatch(ctx context.Context, spaceID string, nodeIDs []string, accountID string) (map[string]LockCheckResult, error)
}

type RetentionCheckInput = struct {
	SpaceID        string
	NodeID         string
	AncestorIDs    []string
	OwnerAccountID string
	NodeCreatedAt  int64
	Operation      string
	NewTrashDays   int
	ActorIsAdmin   bool
}

type RetentionCheckResult = struct {
	Allowed       bool
	BlockedBy     string
	HoldID        string
	PolicyID      string
	CaseNumber    string
	RetainUntilAt int64
	Reason        string
}

type RetentionGuard interface {
	CheckAllowed(ctx context.Context, in RetentionCheckInput) (RetentionCheckResult, error)
	PinBlob(ctx context.Context, blobHash, sourceType, sourceID, spaceID, nodeID string, retainUntil int64) error
}

type NotifyInput = struct {
	RecipientAccountID string
	Kind               string
	Title              string
	Body               string
	SpaceID            string
	NodeID             string
	ResourceID         string
	ActorAccountID     string
}

type NotificationsDispatcher interface {
	Dispatch(ctx context.Context, in NotifyInput) error
}

type blobOpener interface {
	OpenBlob(ctx context.Context, sha256 string) (io.ReadCloser, BlobInfo, error)
}

type FulltextHit = struct {
	SpaceID string
	NodeID  string
	Score   float64
	Snippet string
}

type FulltextSearchResult = struct {
	Hits  []FulltextHit
	Total int64
}

type SearchFilters = struct {
	Tags            []string
	MIMEPrefix      string
	UpdatedAfter    int64
	UpdatedBefore   int64
	UpdatedBy       string
	OwnerAccountID  string
	LifecycleStatus string
	ReviewDueBefore int64
	Properties      []string
	MinBytes        int64
	MaxBytes        int64
}

type FulltextSearchProvider interface {
	Search(ctx context.Context, query string, spaceIDs []string, kind string, accountID string, superAdmin bool, page, pageSize int) (FulltextSearchResult, error)
}

type fulltextFilteredProvider interface {
	SearchFiltered(ctx context.Context, query string, spaceIDs []string, kind string, filters SearchFilters, accountID string, superAdmin bool, page, pageSize int) (FulltextSearchResult, error)
}

type BlobGlobalPhysicalStats = struct {
	UniquePhysicalBytes int64
	BlobCount           int64
}

type blobPhysicalStatsProvider interface {
	GlobalPhysicalStats(ctx context.Context) (BlobGlobalPhysicalStats, error)
}

type blobGrantsWithCIDRs interface {
	IssueDownloadGrantWithCIDRs(ctx context.Context, in StreamGrantInput, allowedCIDRs []string) (PresignedGrant, error)
}

type pdfExportGrants interface {
	IssuePDFExportGrantWithCIDRs(ctx context.Context, in StreamGrantInput, allowedCIDRs []string) (PresignedGrant, error)
}

type rawPreviewGrants interface {
	IssueRawPreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
	IssueTieredPreviewGrant(ctx context.Context, in StreamGrantInput) (PresignedGrant, error)
}

type rasterSensitivityResolver interface {
	RequiresRasterPreview(ctx context.Context, labelIDs []string) (bool, error)
}

type PreviewBlobStatus = struct {
	SourceSHA256    string
	Status          string
	PageCount       int
	ConverterEngine string
	EngineVersion   string
	ErrorCode       string
	ErrorDetail     string
	UpdatedAt       int64
}

// SharePreviewService structurally matches preview.service@1 for share Office preview delegation
// without introducing cross-leaf Go imports.
type SharePreviewService interface {
	GetBlobPreviewStatus(ctx context.Context, sha256, filename, mimeType string) (PreviewBlobStatus, error)
	TriggerBlobRender(ctx context.Context, sha256, filename, mimeType string, force bool) (PreviewBlobStatus, error)
	GetBlobPreviewPage(ctx context.Context, sha256, filename, mimeType string, page int, watermarkText string, forceRaster bool, format string) (data []byte, contentType string, watermarked bool, err error)
	GetBlobSpreadsheetMeta(ctx context.Context, sha256, filename, mimeType string, hideHiddenSheets bool) (docpreview.SpreadsheetMeta, error)
	GetBlobSpreadsheetRows(ctx context.Context, sha256, filename, mimeType string, sheetIndex, offset, limit int, query string, filterCol int, hideHiddenSheets, hideFormulas bool) (docpreview.SpreadsheetRowsPage, error)
	GetBlobSlidesMeta(ctx context.Context, sha256, filename, mimeType string) (docpreview.SlidesMeta, error)
}

type PreviewDocumentStream = struct {
	Body          io.ReadCloser
	BlobSHA256    string
	ContentType   string
	TotalSize     int64
	ContentRange  string
	ContentLength int64
	Partial       bool
	CacheControl  string
}

type sharePreviewDocumentRangeOpener interface {
	OpenBlobPreviewDocumentRange(ctx context.Context, sha256, filename, mimeType string, allowPublicCache bool, rangeStart, rangeEnd *int64) (PreviewDocumentStream, error)
}

type batchACLEpochs interface {
	SpaceACLEpochs(ctx context.Context, spaceIDs []string) (map[string]int64, error)
}

type Extensions struct {
	SharePolicy      SharePolicyReader
	ShareGrants      ShareGrants
	ShareAccounts    ShareAccounts
	SharePermissions SharePermissions
	PolicyEval       ACLPolicyEvaluator
	DLP              DLPEvaluator
	Sensitivity      SensitivityResolver
	Teams            TeamsMembership
	RuntimeCfg       runtimecfg.Reader
	Events           domainevents.Dispatcher
	Locks            LocksChecker
	Search           FulltextSearchProvider
	Cache            hotcache.Factory
	Broker           realtime.Broker
	Retention        RetentionGuard
	PreviewConverter docpreview.Converter
	PreviewService   SharePreviewService
	DocEngine        docpreview.Engine
	Notifications    NotificationsDispatcher
	Enqueuer         jobs.Enqueuer
	Cipher           secrets.EnvelopeCipher
	LifecycleHooks   *NodeLifecycleHooks
}

func (s *Store) SetExtensions(ext Extensions) {
	if s == nil {
		return
	}
	s.sharePolicy = ext.SharePolicy
	s.shareGrants = ext.ShareGrants
	s.shareAccounts = ext.ShareAccounts
	s.sharePermissions = ext.SharePermissions
	s.policyEval = ext.PolicyEval
	s.dlp = ext.DLP
	s.sensitivity = ext.Sensitivity
	s.teams = ext.Teams
	s.runtimeCfg = ext.RuntimeCfg
	s.events = ext.Events
	s.locks = ext.Locks
	s.search = ext.Search
	s.broker = ext.Broker
	s.retention = ext.Retention
	s.previewConv = ext.PreviewConverter
	s.previewSvc = ext.PreviewService
	s.docEngine = ext.DocEngine
	s.notifications = ext.Notifications
	s.enqueuer = ext.Enqueuer
	s.cipher = ext.Cipher
	if ext.LifecycleHooks != nil {
		ext.LifecycleHooks.Seal()
		s.lifecycleHooks = ext.LifecycleHooks
	}
	if ext.Cache != nil && s.spaceCache == nil {
		if ns, err := ext.Cache.Namespace(hotcache.Spec{
			Name:       "spaces-meta",
			MaxEntries: 1024,
			DefaultTTL: 120 * time.Second,
		}); err == nil {
			s.spaceCache = ns
		}
	}
}
