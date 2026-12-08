// Package api exposes end-to-end DLP (CIDR allowlists and step-up 2FA) contracts.
package api

import (
	"context"
	"errors"
)

var (
	ErrInvalidInput    = errors.New("invalid dlp input")
	ErrForbidden       = errors.New("dlp action forbidden")
	ErrCodeInvalid     = errors.New("step-up verification code invalid")
	ErrCodeExpired     = errors.New("step-up verification code expired")
	ErrTooManyAttempts = errors.New("too many failed step-up verification attempts")
	ErrMailUnavailable = errors.New("mail delivery unavailable")
	ErrUnavailable     = errors.New("dlp service unavailable")
)

const (
	ScopeAll       = "all"
	ScopeDownload  = "download"
	ScopeACLChange = "acl_change"

	MethodTOTP  = "totp"
	MethodEmail = "email"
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

type Store interface {
	Evaluator
	GetStatus(ctx context.Context, accountID, sessionID, clientIP string) (StatusView, error)
	SendStepUpEmailCode(ctx context.Context, accountID, sessionID string, now int64) (expiresAt int64, err error)
	VerifyStepUp(ctx context.Context, in VerifyStepUpInput) (StepUpStatus, error)
}
