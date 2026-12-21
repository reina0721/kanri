// Package api exposes end-to-end DLP (CIDR allowlists and step-up 2FA) contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrInvalidInput    = errors.New("invalid dlp input")
	ErrForbidden       = errors.New("dlp action forbidden")
	ErrNotFound        = errors.New("dlp resource not found")
	ErrLabelKeyTaken   = errors.New("dlp sensitivity label key already exists")
	ErrCodeInvalid     = errors.New("step-up verification code invalid")
	ErrCodeExpired     = errors.New("step-up verification code expired")
	ErrTooManyAttempts = errors.New("too many failed step-up verification attempts")
	ErrRateLimited     = errors.New("step-up verification rate limited")
	ErrMailUnavailable = errors.New("mail delivery unavailable")
	ErrUnavailable     = errors.New("dlp service unavailable")
)

const (
	ScopeAll       = "all"
	ScopeDownload  = "download"
	ScopeACLChange = "acl_change"

	MethodTOTP    = "totp"
	MethodEmail   = "email"
	MethodPasskey = "passkey"
	MethodHello   = "windows_hello"

	IPScopeDownload = "download"
	IPScopeSync     = "sync"

	IPMatchDenied          = "denied"
	IPMatchTrusted         = "trusted"
	IPMatchNodeAllowlist   = "node_allowlist"
	IPMatchGlobalAllowlist = "global_allowlist"
	IPMatchDefaultAllow    = "default_allow"
	IPMatchNotInAllowlist  = "not_in_allowlist"
	IPMatchInvalidIP       = "invalid_ip"
)

// CheckIPResult is an unnamed struct alias returned across leaves by dlp.evaluator@1.
type CheckIPResult = struct {
	Allowed bool
	Reason  string
}

// StepUpStatus is an unnamed struct alias returned across leaves by dlp.evaluator@1.
type StepUpStatus = struct {
	Verified  bool
	Method    string
	ExpiresAt int64
}

// Evaluator is exposed as dlp.evaluator@1 for storage/blobs, library/spaces, access/acl, and sync/desktop.
type Evaluator interface {
	CheckDownloadIP(ctx context.Context, clientIP string, nodeAllowedCIDRs []string) CheckIPResult
	CheckSyncIP(ctx context.Context, clientIP string) CheckIPResult
	CheckStepUp(ctx context.Context, accountID, sessionID, scope, targetID string) (StepUpStatus, error)
	RequireStepUpOnACLChange(ctx context.Context) bool
	RequireStepUpOnSensitiveDownload(ctx context.Context) bool
}

// StatusView summarizes effective DLP status for the current session and IP.
type StatusView struct {
	ClientIP                         string
	DownloadIPAllowed                bool
	SyncIPAllowed                    bool
	RequireStepUpOnACLChange         bool
	RequireStepUpOnSensitiveDownload bool
	StepUpTTLMinutes                 int
	ActiveGrants                     []GrantInfo
}

type GrantInfo struct {
	Scope     string
	TargetID  string
	Method    string
	ExpiresAt int64
}

type VerifyStepUpInput struct {
	AccountID string
	SessionID string
	Method    string
	Code      string
	Scope     string
	TargetID  string
	Now       int64
}

type IPTestInput struct {
	ClientIP                     string
	Scope                        string
	NodeAllowedCIDRs             []string
	OverrideAllowedCIDRs         []string
	HasOverrideAllowed           bool
	OverrideDeniedCIDRs          []string
	HasOverrideDenied            bool
	OverrideTrustedInternalCIDRs []string
	HasOverrideTrusted           bool
}

type IPTestResult struct {
	Allowed     bool
	MatchedRule string
	MatchKind   string
	Reason      string
}

type SensitivityLabel struct {
	LabelID           string
	Key               string
	Name              string
	Description       string
	Color             string
	Rank              int
	Enabled           bool
	ForceWatermark     bool
	ForceRasterPreview bool
	ForbidPublicShare  bool
	ForbidAnyShare    bool
	RequireStepUp2FA  bool
	DisableDownload   bool
	AllowedCIDRs      []string
	CreatedBy         string
	CreatedAt         int64
	UpdatedAt         int64
}

type CreateSensitivityLabelInput struct {
	Key               string
	Name              string
	Description       string
	Color             string
	Rank              int
	Enabled           *bool
	ForceWatermark     bool
	ForceRasterPreview bool
	ForbidPublicShare  bool
	ForbidAnyShare    bool
	RequireStepUp2FA  bool
	DisableDownload   bool
	AllowedCIDRs      []string
	ActorAccountID    string
	Now               int64
}

type UpdateSensitivityLabelInput struct {
	LabelID           string
	Name              *string
	Description       *string
	Color             *string
	Rank              *int
	Enabled           *bool
	ForceWatermark     *bool
	ForceRasterPreview *bool
	ForbidPublicShare  *bool
	ForbidAnyShare    *bool
	RequireStepUp2FA  *bool
	DisableDownload   *bool
	AllowedCIDRs      []string
	HasAllowedCIDRs   bool
	Now               int64
}

// SensitivityPolicy is an unnamed struct alias returned across leaves by dlp.sensitivity@1.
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

// SensitivityResolver is exposed as dlp.sensitivity@1 for library/spaces and other leaves.
type SensitivityResolver interface {
	ResolveEffectivePolicy(ctx context.Context, labelIDs []string) (SensitivityPolicy, error)
}

// RasterPolicyResolver is an optional extension on dlp.sensitivity@1 reporting whether
// any matching enabled sensitivity label enforces high-security rasterized page preview.
type RasterPolicyResolver interface {
	RequiresRasterPreview(ctx context.Context, labelIDs []string) (bool, error)
}

type CustomContentRule struct {
	Name     string `json:"name"`
	Pattern  string `json:"pattern"`
	Severity string `json:"severity"` // "low" | "medium" | "high" | "critical"
	Action   string `json:"action"`   // "" (use global mode) | "alert" | "block" | "quarantine"
}

type ScanFinding struct {
	Rule     string
	Category string // "pii" | "secret" | "custom" | "keyword" | "malware"
	Severity string
	Snippet  string
}

type ScanEvent struct {
	EventID   string
	Scanner   string // "content_dlp" | "antivirus"
	SHA256    string
	Filename  string
	MIMEType  string
	SizeBytes int64
	ActorID   string
	Action    string // "allow" | "alert" | "block" | "quarantine"
	Summary   string
	Findings  []ScanFinding
	CreatedAt int64
}

// StepUpGrantResult is an unnamed struct alias exposed via dlp.stepup-grant@1.
type StepUpGrantResult = struct {
	Granted   bool
	ExpiresAt int64
	Method    string
}

// StepUpGranter is exposed as dlp.stepup-grant@1 for passkeys and biometric step-up leaves.
type StepUpGranter interface {
	IssueStepUpGrant(ctx context.Context, accountID, method string) (StepUpGrantResult, error)
}

// QuarantinedBlob mirrors blobs.quarantine@1 structurally (zero cross-leaf Go imports).
type QuarantinedBlob = struct {
	SHA256    string
	SizeBytes int64
	MIMEType  string
	Reason    string
	CreatedBy string
	CreatedAt int64
	UpdatedAt int64
}

type BlobQuarantineManager interface {
	ListQuarantinedBlobs(ctx context.Context, limit int) ([]QuarantinedBlob, error)
	ReleaseQuarantinedBlob(ctx context.Context, sha256 string, now int64) error
	PurgeQuarantinedBlob(ctx context.Context, sha256 string) error
}

type Store interface {
	Evaluator
	SensitivityResolver
	StepUpGranter
	GetStatus(ctx context.Context, accountID, sessionID, clientIP string) (StatusView, error)
	SendStepUpEmailCode(ctx context.Context, accountID, sessionID string, now int64) (expiresAt int64, err error)
	VerifyStepUp(ctx context.Context, in VerifyStepUpInput) (StepUpStatus, error)
	EvaluateIP(ctx context.Context, in IPTestInput) (IPTestResult, error)
	SensitivityLabelsEnabled(ctx context.Context) bool
	ListSensitivityLabels(ctx context.Context, enabledOnly bool) ([]SensitivityLabel, error)
	CreateSensitivityLabel(ctx context.Context, in CreateSensitivityLabelInput) (SensitivityLabel, error)
	UpdateSensitivityLabel(ctx context.Context, in UpdateSensitivityLabelInput) (SensitivityLabel, error)
	DeleteSensitivityLabel(ctx context.Context, labelID string) error
	RecordScanEvent(ctx context.Context, ev ScanEvent) error
	ListScanEvents(ctx context.Context, scannerFilter, actionFilter string, limit int) ([]ScanEvent, error)
}
