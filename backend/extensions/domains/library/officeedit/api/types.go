// Package api exposes the domain contract for external online Office editing
// orchestration, session lifecycle, callback writeback, and admin diagnostics.
package api

import (
	"context"
	"errors"

	"github.com/reina0721/kanri/backend/contracts/infra/doceditor"
)

var (
	ErrNotFound     = errors.New("office edit target node not found")
	ErrForbidden    = errors.New("permission denied")
	ErrInvalidInput = errors.New("invalid office edit input")
	ErrUnavailable  = errors.New("office edit store unavailable")
)

const (
	SessionModeEdit             = "edit"
	SessionModeReadOnlyFallback = "readonly_fallback"
)

// Actor identifies the authenticated caller opening an Office editing session.
type Actor struct {
	AccountID   string
	DisplayName string
	Locale      string
	SuperAdmin  bool
}

// CreateSessionOutcome describes either an active external edit session or a
// structured read-only fallback decision for smooth degradation.
type CreateSessionOutcome struct {
	Mode            string
	FallbackReason  string
	FallbackDetail  string
	Retryable       bool
	SessionID       string
	ProviderID      string
	ScriptURL       string
	DocumentKey     string
	EditorConfig    map[string]any
	LockAcquired    bool
	LockKind        string
	LockedBy        string
	BaseVersionNo   int64
	ExpiresAt       int64
}

// CallbackOutcome reports whether an externally signed editor callback was accepted.
type CallbackOutcome struct {
	Accepted bool
	Action   string
}

// AdminStatus reports runtime configuration, active session count, and provider health.
type AdminStatus struct {
	Enabled         bool
	Provider        string
	EditableFormats []string
	MaxFileSizeMB   int
	AutoLockMode    string
	ConflictPolicy  string
	ActiveSessions  int64
	Health          doceditor.HealthSnapshot
}

// PublicEditorInfo is an unnamed struct alias exposed via officeedit.public-info@1
// so site/runtimeconfig projects online editor availability without cross-leaf imports.
type PublicEditorInfo = struct {
	Enabled         bool
	EditableFormats []string
	MaxFileSizeMB   int
}

// PublicInfoReader is exposed as officeedit.public-info@1.
type PublicInfoReader interface {
	GetPublicOfficeEditorInfo(ctx context.Context) (PublicEditorInfo, error)
}

// Service is the domain contract ("officeedit.service@1").
type Service interface {
	CreateSession(ctx context.Context, spaceID, nodeID, requestOrigin string, actor Actor) (CreateSessionOutcome, error)
	HandleCallback(ctx context.Context, providerID, sessionToken string, req doceditor.CallbackHTTPRequest) CallbackOutcome
	AdminStatus(ctx context.Context) (AdminStatus, error)
	AdminProbe(ctx context.Context) (doceditor.ProbeResult, error)
	GetPublicOfficeEditorInfo(ctx context.Context) (PublicEditorInfo, error)
}
