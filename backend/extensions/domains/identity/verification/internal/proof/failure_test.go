package proof

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/api"
	settings "github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/verification/internal/store/factor"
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

func (r *proofRepository) AccountByEmail(_ context.Context, lower string) (api.FactorAccount, error) {
	return api.FactorAccount{UUID: "user", EmailLower: lower, Type: "email"}, nil
}
func (r *proofRepository) Session(context.Context, string, string) (api.FactorAccount, error) {
	return api.FactorAccount{UUID: "user", Type: "totp"}, nil
}
func (r *proofRepository) ClaimEmail(context.Context, bool, string, string, time.Time, int, time.Duration) (api.EmailChallenge, error) {
	return api.EmailChallenge{Code: r.code, AccountID: "user"}, r.claim
}
func (r *proofRepository) ConsumeEmail(context.Context, bool, api.EmailChallenge) error {
	r.consumes++
	return r.consume
}
func (r *proofRepository) ClaimTOTP(context.Context, string, string, time.Time, int, time.Duration) (api.TOTPDevice, error) {
	return api.TOTPDevice{Secret: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}, r.claim
}
func (r *proofRepository) CompleteTOTPLogin(context.Context, api.FactorAccount, string, api.VerifiedTOTP, func() time.Time) error {
	r.consumes++
	return r.consume
}

func TestProofFailureRetainsCategoryWithoutFormattingCause(t *testing.T) {
	const safe = "verification proof could not be accepted"
	stale := store.Matched(0, nil)
	for _, tc := range []struct {
		name           string
		claim, consume error
		want           transport.Result
	}{
		{"query no match", datastore.ErrNotFound, nil, transport.BusinessFailure},
		{"stale write", nil, stale, transport.BusinessFailure},
		{"provider refused", refusing{}, nil, transport.BusinessFailure},
		{"driver fault", unprintable{}, nil, transport.DependencyFailure},
		{"broken matcher", invalidMatcher{}, nil, transport.DependencyFailure},
		{"unavailable", nil, datastore.ErrUnavailable, transport.DependencyFailure},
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
					t.Fatalf("public error or category differed, want category %d, got %d (%v)", tc.want, transport.Failure(err), err)
				}
				if tc.name == "broken matcher" {
					match := err.(interface{ Is(error) bool })
					if match.Is(context.DeadlineExceeded) {
						t.Fatal("broken external matcher fabricated timeout")
					}
				}
				if tc.name == "unavailable" && !errors.Is(err, datastore.ErrUnavailable) {
					t.Fatal("datastore unavailable error lost")
				}
			}
			if (tc.claim != nil && repo.consumes != 0) || (tc.claim == nil && repo.consumes != 2) {
				t.Fatal("unexpected number of conditional writes", repo.consumes)
			}
		})
	}
}
