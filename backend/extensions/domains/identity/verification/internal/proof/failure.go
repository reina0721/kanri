package proof

import (
	"context"

	"github.com/reina0721/kanri/backend/contracts/infra/fault"
)

// Keep diagnostic text independent of provider details and client language.
// Consumers can retain the cause for cancellation and retry-label inspection.
type failure struct{ cause error }

func (*failure) Error() string   { return "verification proof could not be accepted" }
func (e *failure) Unwrap() error { return e.cause }

type rejection struct{ failure }

func (*rejection) BusinessRejected() bool { return true }

func (e *failure) Is(target error) bool {
	return target == context.DeadlineExceeded && fault.Is(e.cause, target)
}

var invalidFactor = &rejection{}

// FromStore hides the provider text while retaining the original error chain.
func FromStore(err error) error {
	if err == nil {
		return nil
	}
	if fault.Classify(err) == fault.Rejected {
		return &rejection{failure{cause: err}}
	}
	return &failure{cause: err}
}
