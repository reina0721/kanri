// Package control implements language- and transport-agnostic system update usecases.
package control

import (
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/release"
	"github.com/reina0721/kanri/backend/extensions/domains/site/systemupdate/api"
)

type Outcome uint8

const (
	OutcomeOK Outcome = iota
	OutcomeInvalidSource
	OutcomeInvalidVersion
	OutcomeSourceNotConfigured
	OutcomeHostNotManaged
	OutcomeOperationBusy
	OutcomeAlreadyOnVersion
	OutcomeActionDirectionMismatch
	OutcomeUpgradeBaseTooOld
	OutcomeRollbackBlockedBySchema
	OutcomeVersionNotFound
	OutcomeTargetMissing
	OutcomeBlockedAddress
	OutcomeUntrustedSignature
	OutcomeFeedExpired
	OutcomeInvalidContract
	OutcomeFeedUnavailable
	OutcomeServiceUnavailable
)

type SourceRecord = api.SourceRecord
type OperationRecord = api.OperationRecord
type Store = api.Store

type SourceView struct {
	Mode           string
	EffectiveURL   string
	CustomFeedURL  string
	Channel        string
	AuthMode       string
	SecretResource string
	HasCredentials bool
	TrustedKeyIDs  []string
	LastSequence   uint64
	UpdatedAt      *time.Time
}

type SaveSourceInput struct {
	Mode           string
	CustomFeedURL  string
	Channel        string
	AuthMode       string
	BearerToken    string `json:"-"`
	SecretResource string
}

type VerifySourceResult struct {
	Channel        string
	Sequence       uint64
	LatestVersion  string
	MatchedKeyID   string
	TargetPlatform string
	TargetPresent  bool
	ReleaseCount   int
}

type CandidateView struct {
	Version            string
	PublishedAt        time.Time
	Action             release.ActionKind
	Allowed            bool
	BlockReason        string
	MinUpgradeFrom     string
	MinRollbackVersion string
	MigrationNotice    string
	ReleaseNote        string
	TargetAvailable    bool
	LocallyCached      bool
}

type CheckResult struct {
	Channel        string
	Sequence       uint64
	LatestVersion  string
	ActiveVersion  string
	TargetPlatform string
	Releases       []CandidateView
}

type Result[T any] struct {
	Value              T
	Outcome            Outcome
	MinUpgradeFrom     string
	MinRollbackVersion string
	TargetPlatform     string
	Version            string
	Err                error
}
