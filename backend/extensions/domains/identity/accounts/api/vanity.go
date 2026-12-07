package api

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

// VanityUID provides an atomic public UID swap for vanity UID vault redemption
// and official grants while keeping the immutable accountId primary key unchanged.
type VanityUID interface {
	SwapUID(ctx context.Context, accountID string, newUID int64) (oldUID int64, err error)
}

// UIDConflictReason reports that a target public UID is already held by another account.
type UIDConflictReason interface {
	error
	UIDConflict() bool
}

// InvalidUIDReason reports that an account ID or target UID failed structural bounds.
type InvalidUIDReason interface {
	error
	InvalidUID() bool
}

// IsUIDConflict reports whether err signals a public UID uniqueness conflict.
func IsUIDConflict(err error) bool {
	reason, ok := fault.As[UIDConflictReason](err)
	return ok && reason.UIDConflict()
}

// IsInvalidUID reports whether err signals an invalid account ID or UID argument.
func IsInvalidUID(err error) bool {
	reason, ok := fault.As[InvalidUIDReason](err)
	return ok && reason.InvalidUID()
}
