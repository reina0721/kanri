package credentials

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/transaction"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
)

type recoveryFixture struct {
	api.CredentialStore
	Proofs
	proofErr, writeErr error
	writes             int
	revocations        int
	events             []audit.Event
}

func (f *recoveryFixture) ByEmail(context.Context, string) (api.Credentials, error) {
	return api.Credentials{UUID: "stored-account"}, nil
}
func (f *recoveryFixture) VerifyEmail(context.Context, string, string, string) error {
	return f.proofErr
}
func (f *recoveryFixture) SetPassword(context.Context, api.Credentials, string, string, string, int64) error {
	f.writes++
	return f.writeErr
}
func (f *recoveryFixture) RevokeAllSessions(context.Context, string, string, int64) error {
	f.revocations++
	return nil
}
func (f *recoveryFixture) Record(_ context.Context, e audit.Event) error {
	f.events = append(f.events, e)
	return audit.ErrUnconfirmed
}

type invalidRecovery struct{}

func (invalidRecovery) Error() string          { panic("formatted private proof") }
func (invalidRecovery) BusinessRejected() bool { return true }

func TestRecoveryAuditAuthenticatesOnlyAfterProof(t *testing.T) {
	light, _ := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	for _, tc := range []struct {
		name         string
		proof, write error
		want         audit.Outcome
		writes       int
		revocations  int
	}{
		{"bad proof", invalidRecovery{}, nil, audit.Denied, 0, 0},
		{"commit uncertain", nil, transaction.ErrCommitUnconfirmed, audit.Unconfirmed, 1, 0},
		{"confirmed", nil, nil, audit.Succeeded, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &recoveryFixture{proofErr: tc.proof, writeErr: tc.write}
			s := Accounts{Store: f, Proofs: f, Audit: f, Passwords: light}
			r := s.RecoverPassword(t.Context(), security.PasswordRecovery{Email: "target@example.test", New: "sensitive", Code: "000001"})
			if f.writes != tc.writes || f.revocations != tc.revocations || len(f.events) != 1 || r.Committed() != (tc.want == audit.Succeeded) {
				t.Fatalf("unexpected outcome writes=%d rev=%d events=%d committed=%v", f.writes, f.revocations, len(f.events), r.Committed())
			}
			e := f.events[0]
			wantActor, wantObject := audit.Reference{}, audit.Reference{}
			if tc.proof == nil {
				wantActor = audit.UUID("stored-account")
				wantObject = audit.Ref("account", "stored-account")
			}
			if e.Action.String() != "accounts.password.recover" || e.Actor != wantActor || e.Object != wantObject || e.Outcome != tc.want {
				t.Fatal("incorrect recovery fact", e)
			}
		})
	}
}

type interruptedRecovery struct{ *recoveryFixture }

func (interruptedRecovery) SetPassword(context.Context, api.Credentials, string, string, string, int64) error {
	panic("write interrupted")
}

func TestInterruptedPasswordWriteHasNoConfirmedOutcome(t *testing.T) {
	light, _ := NewPasswords(PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	f := &recoveryFixture{}
	s := Accounts{Store: interruptedRecovery{f}, Proofs: f, Audit: f, Passwords: light}
	defer func() {
		if recover() != "write interrupted" {
			t.Fatal("original failure did not reach caller")
		}
		want := audit.Event{Action: audit.Define("accounts.password.recover"), Actor: audit.UUID("stored-account"), Object: audit.Ref("account", "stored-account"), Outcome: audit.Unconfirmed}
		if len(f.events) != 1 || f.events[0] != want {
			t.Fatal("recovery recorded a definite write outcome", f.events)
		}
	}()
	s.RecoverPassword(t.Context(), security.PasswordRecovery{Email: "account@example.test", New: "new-password", Code: "123456"})
}
