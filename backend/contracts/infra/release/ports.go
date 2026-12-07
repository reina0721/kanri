package release

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrorKind categorizes release feed and host generation failures without leaking internal messages.
type ErrorKind uint8

const (
	ErrInvalidEndpoint ErrorKind = iota + 1
	ErrBlockedAddress
	ErrUpstreamUnavailable
	ErrArtifactNotFound
	ErrUntrustedSignature
	ErrExpiredFeed
	ErrReplaySequence
	ErrInvalidContract
	ErrTargetPlatformMissing
	ErrHostNotManaged
	ErrOperationBusy
	ErrReleaseNotStaged
)

// Error wraps a classified release error kind with internal diagnostic detail for logs only.
type Error struct {
	Kind   ErrorKind
	Detail string
}

func (e *Error) Error() string {
	return e.Detail
}

func NewError(kind ErrorKind, detail string) *Error {
	return &Error{Kind: kind, Detail: detail}
}

func ClassifyError(err error) (ErrorKind, bool) {
	var re *Error
	if errors.As(err, &re) && re != nil {
		return re.Kind, true
	}
	return 0, false
}

// AuthKind identifies optional credential attachment for private update feeds.
type AuthKind string

const (
	AuthNone   AuthKind = "none"
	AuthBearer AuthKind = "bearer"
)

// Endpoint describes a resolved update feed target for a single check or download operation.
type Endpoint struct {
	BaseURL     string
	Channel     string
	Auth        AuthKind
	BearerToken string `json:"-"`
	MinSequence uint64
}

// VerifiedChannel holds a cryptographically verified ChannelIndex and its raw bytes.
type VerifiedChannel struct {
	Index        ChannelIndex
	ChannelURL   string
	RawJSON      []byte
	RawSig       []byte
	MatchedKeyID string
}

// VerifiedManifest holds a cryptographically verified ReleaseManifest and its raw bytes.
type VerifiedManifest struct {
	Manifest     ReleaseManifest
	ManifestURL  string
	RawJSON      []byte
	RawSig       []byte
	MatchedKeyID string
}

// FeedClient fetches and verifies remote Update Feed v1 metadata and bundles.
type FeedClient interface {
	TrustedKeyIDs() []string
	DefaultBaseURL() string
	FetchChannel(ctx context.Context, ep Endpoint) (VerifiedChannel, error)
	FetchManifest(ctx context.Context, ep Endpoint, channelURL string, ref TargetRef, expectedVersion string, target TargetPlatform) (VerifiedManifest, error)
	DownloadBundle(ctx context.Context, ep Endpoint, manifestURL string, archive ArchiveSpec, dst io.Writer) error
}

// HostMode indicates whether the current deployment supports binary generation switching.
type HostMode string

const (
	ModeDisabled HostMode = "disabled"
	ModeAdvisory HostMode = "advisory"
	ModeManaged  HostMode = "managed"
)

// LifecyclePhase represents the current state of the host generation switcher.
type LifecyclePhase string

const (
	PhaseIdle            LifecyclePhase = "idle"
	PhaseStaging         LifecyclePhase = "staging"
	PhasePendingSwitch   LifecyclePhase = "pending_switch"
	PhaseVerifyingHealth LifecyclePhase = "verifying_health"
	PhaseSucceeded       LifecyclePhase = "succeeded"
	PhaseRolledBack      LifecyclePhase = "rolled_back"
	PhaseFailed          LifecyclePhase = "failed"
)

// HostStatus snapshots the current host runtime mode, active generation, and rollback history.
type HostStatus struct {
	Mode               HostMode       `json:"mode"`
	Stamp              Stamp          `json:"stamp"`
	ActiveVersion      string         `json:"activeVersion"`
	ActiveMinRollback  string         `json:"activeMinRollback,omitempty"`
	PreviousVersion    string         `json:"previousVersion,omitempty"`
	Phase              LifecyclePhase `json:"phase"`
	PendingVersion     string         `json:"pendingVersion,omitempty"`
	PendingOperationID string         `json:"pendingOperationId,omitempty"`
	LastTransitionAt   *time.Time     `json:"lastTransitionAt,omitempty"`
	LastRolledBackFrom string         `json:"lastRolledBackFrom,omitempty"`
	LastFailureReason  string         `json:"lastFailureReason,omitempty"`
	CachedVersions     []string       `json:"cachedVersions"`
}

// StageCommit supplies the verified manifest and signature set for staging a release bundle.
type StageCommit struct {
	Manifest    ReleaseManifest
	RawManifest []byte
	RawSig      []byte
}

// SwitchIntent requests the host supervisor to switch generations cleanly.
type SwitchIntent struct {
	OperationID   string     `json:"operationId"`
	Action        ActionKind `json:"action"`
	TargetVersion string     `json:"targetVersion"`
	RequestedAt   time.Time  `json:"requestedAt"`
}

// HostAgent manages local release generations and coordinates with the host supervisor.
type HostAgent interface {
	Status(ctx context.Context) (HostStatus, error)
	HasCachedRelease(ctx context.Context, version string) (ReleaseManifest, bool, error)
	StageBundle(ctx context.Context, commit StageCommit, stream func(dst io.Writer) error) error
	RequestSwitch(ctx context.Context, intent SwitchIntent) error
}
