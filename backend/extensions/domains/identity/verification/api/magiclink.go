package api

import (
	"context"
	"time"
)

// MagicLinkTokenRecord represents one stored single-use email magic-link token entry.
type MagicLinkTokenRecord struct {
	TokenHash      string
	AccountID      string
	EmailLowerCase string
	CreatedAt      time.Time
	ExpiresAt      time.Time
}

// MagicLinkStorage is the neutral persistence port for magic-login-tokens.
type MagicLinkStorage interface {
	InsertMagicLink(ctx context.Context, record MagicLinkTokenRecord) error
	DeleteUnusedMagicLink(ctx context.Context, tokenHash string) error
	ConsumeMagicLink(ctx context.Context, tokenHash string, now time.Time) (MagicLinkResult, bool, error)
}

// MagicLinkResult describes the verified target of a single-use email magic login link.
// Declared as an unnamed struct alias so sibling leaves bind statically without
// importing verification/api.
type MagicLinkResult = struct {
	AccountID      string
	EmailLowerCase string
}

// MagicLinkVerifier atomically verifies and consumes a raw email magic-link token.
type MagicLinkVerifier interface {
	ConsumeMagicLink(ctx context.Context, rawToken string) (MagicLinkResult, bool, error)
}

// LoginAlertInput describes an anomalous login security notification to email to the account owner.
// Declared as an unnamed struct alias so sibling leaves bind statically without
// importing verification/api.
type LoginAlertInput = struct {
	RecipientEmail string
	Locale         string
	MaskedIP       string
	Region         string
	UserAgent      string
	OccurredAt     string
}

// SecurityAlerter delivers localized account security alerts over the mail pipeline.
type SecurityAlerter interface {
	SendLoginAlert(ctx context.Context, in LoginAlertInput) error
}
