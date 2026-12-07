package proof

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/factor"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type unprintable struct{}

func (unprintable) Error() string { panic("the private cause was formatted") }

type refusing struct{ unprintable }

func (refusing) BusinessRejected() bool { return true }

type invalidMatcher struct{ unprintable }

func (invalidMatcher) Is(error) bool { panic("provider matched an error") }

type proofRepository struct {
	FactorRepository
	claim, consume error
	code           string
	consumes       int
}

func (r *proofRepository) ClaimEmail(context.Context, bool, string, string, time.Time, int, time.Duration) (api.EmailChallenge, error) {
	return api.EmailChallenge{Code: r.code}, r.claim
}
func (r *proofRepository) ConsumeEmail(context.Context, bool, api.EmailChallenge) error {
	r.consumes++
	return r.consume
}
func (r *proofRepository) ClaimTOTP(context.Context, string, string, time.Time, int, time.Duration) (api.TOTPDevice, error) {
	return api.TOTPDevice{Secret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}, r.claim
}
func (r *proofRepository) CompleteTOTPLogin(context.Context, string, string, api.VerifiedTOTP, func() time.Time) error {
	r.consumes++
	return r.consume
}

func TestProofFailureRetainsCategoryWithoutFormattingCause(t *testing.T) {
	const safe = "verification proof could not be accepted"
	stale := store.Matched(&mongo.UpdateResult{}, nil)
	txn := mongo.CommandError{Message: "synthetic-private-error", Labels: []string{"TransientTransactionError"}}
	for _, tc := range []struct {
		name           string
		claim, consume error
		want           transport.Result
	}{
		{"query no match", mongo.ErrNoDocuments, nil, transport.BusinessFailure},
		{"stale write", nil, stale, transport.BusinessFailure},
		{"provider refused", refusing{}, nil, transport.BusinessFailure},
		{"driver fault", unprintable{}, nil, transport.DependencyFailure},
		{"broken matcher", invalidMatcher{}, nil, transport.DependencyFailure},
		{"transaction label", nil, txn, transport.DependencyFailure},
		{"driver timeout", nil, mongo.CommandError{Code: 50, Labels: []string{"ExceededTimeLimitError"}}, transport.TimedOut},
		{"deadline", nil, context.DeadlineExceeded, transport.TimedOut},
		{"canceled", context.Canceled, nil, transport.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &proofRepository{code: "287082", claim: factor.OperationError(tc.claim), consume: factor.OperationError(tc.consume)}
			service := New(repo, settings.Verification{})
			service.Now = func() time.Time { return time.Unix(59, 0) }
			for _, err := range []error{
				service.VerifyEmail(t.Context(), "a@example.test", repo.code, "login"),
				service.VerifyLoginTOTP(t.Context(), "user", "session", repo.code),
			} {
				if err == nil || err.Error() != safe || transport.Failure(err) != tc.want {
					t.Fatalf("public error or category differed, want category %d", tc.want)
				}
				if tc.name == "broken matcher" {
					match := err.(interface{ Is(error) bool })
					if match.Is(context.DeadlineExceeded) {
						t.Fatal("broken external matcher fabricated timeout")
					}
				}
				if tc.name == "driver timeout" {
					var raw mongo.CommandError
					if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &raw) || !raw.HasErrorLabel("ExceededTimeLimitError") || raw.Code != 50 {
						t.Fatal("driver time limit lost its label or code")
					}
				}
				if tc.name == "transaction label" {
					var driver mongo.CommandError
					if !errors.As(err, &driver) || !driver.HasErrorLabel("TransientTransactionError") {
						t.Fatal("retry label no longer reachable")
					}
				}
			}
			if (tc.claim != nil && repo.consumes != 0) || (tc.claim == nil && repo.consumes != 2) {
				t.Fatal("unexpected number of conditional writes", repo.consumes)
			}
		})
	}
}
