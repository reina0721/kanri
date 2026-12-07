// Package api declares the public, storage-neutral contracts for dynamic runtime
// configuration namespaces, immutable revision history, and runtime feature flags.
package api

import (
	"context"
	"encoding/json"
	"errors"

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
