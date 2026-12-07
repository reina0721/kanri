package registration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

type registrationAuditFixture struct {
	api.CredentialStore
	inside             bool
	attempts           int
	result             error
	events             []audit.Event
	eventInTransaction bool
	attempted          string
	sessions           int
}

func (f *registrationAuditFixture) Record(_ context.Context, e audit.Event) error {
	f.events = append(f.events, e)
	f.eventInTransaction = f.eventInTransaction || f.inside
	return audit.ErrUnconfirmed
}
func (*registrationAuditFixture) For(string) datastore.Handle                { return nil }
func (*registrationAuditFixture) StoreByID(string) (datastore.Store, bool)   { return nil, false }
func (*registrationAuditFixture) SameStore(...string) bool                   { return true }
func (f *registrationAuditFixture) WithinCoLocatedTx(ctx context.Context, _ []string, op func(context.Context) error) error {
	f.inside = true
	defer func() { f.inside = false }()
	for range 2 {
		f.attempts++
		if err := op(ctx); err != nil {
			return err
		}
	}
	return f.result
}
func (*registrationAuditFixture) NextUID(context.Context) (int64, error) { return 42, nil }
func (*registrationAuditFixture) EmailExists(context.Context, string) (bool, error) {
	return false, nil
}
func (f *registrationAuditFixture) InsertAccount(_ context.Context, a api.Credentials) error {
	f.attempted = a.UUID
	return nil
}
func (f *registrationAuditFixture) CreateSession(context.Context, string, int64, string, string, int64, int64) (string, error) {
	f.sessions++
	return "0194a1b2-0000-7000-8000-000000000002", nil
}
func (*registrationAuditFixture) Available(context.Context, string) (bool, error) { return true, nil }
func (*registrationAuditFixture) Claim(context.Context, string, int64, string, int64) (bool, error) {
	return true, nil
}
func (*registrationAuditFixture) NormalizeUsername(string) string { return "sample" }
func (*registrationAuditFixture) Seed(context.Context, string, int64, string, *string, int64) error {
	return nil
}
func (*registrationAuditFixture) VerifyEmail(context.Context, string, string, string) error {
	return nil
}

func TestRegistrationAuditsOnceAfterTransactionResult(t *testing.T) {
	pw, _ := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	for _, tc := range []struct {
		name string
		err  error
		want audit.Outcome
	}{
		{"committed", nil, audit.Succeeded},
		{"uncertain", datastore.ErrCommitUnconfirmed, audit.Unconfirmed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &registrationAuditFixture{result: tc.err}
			s := Accounts{Store: f, Invitations: f, Profiles: f, Proofs: f, Router: f, Audit: f, Passwords: pw}
			in := api.RegistrationInput{Email: "private@example.test", Password: "private", VerificationCode: "000001"}
			r := s.Register(t.Context(), in)
			if (r.State == api.AccountRegistered) != (tc.err == nil) || f.attempts != 2 || len(f.events) != 1 || f.eventInTransaction {
				t.Fatalf("audit changed outcome state=%v attempts=%d events=%d", r.State, f.attempts, len(f.events))
			}
			e := f.events[0]
			if e.Action.String() != "accounts.register" || e.Outcome != tc.want || e.Actor != (audit.Reference{}) || f.attempted == "" || e.Object != audit.Ref("account", f.attempted) {
				t.Fatal("incorrect registration fact", e)
			}
		})
	}
}

func TestBusyRegistrationLeavesOneUseProofUntouched(t *testing.T) {
	p, err := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1, MaxInFlight: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, release, err := p.ReserveHash(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	f := new(registrationAuditFixture)
	s := Accounts{Store: f, Invitations: f, Profiles: f, Passwords: p}
	r := s.Register(t.Context(), api.RegistrationInput{Email: "known@example.test", Username: "name", Password: "proof", VerificationCode: "000001"})
	if r.State != api.HashReservationFailed || r.Cause == nil || f.attempts != 0 {
		t.Fatal("busy registration crossed proof boundary")
	}
}

func TestRegistrationRejectsOversizePassword(t *testing.T) {
	f := new(registrationAuditFixture)
	s := Accounts{Store: f, Invitations: f, Profiles: f}
	r := s.Register(t.Context(), api.RegistrationInput{
		Email:            "known@example.test",
		Username:         "name",
		Password:         strings.Repeat("x", credentials.MaxPasswordBytes+1),
		VerificationCode: "000001",
	})
	if r.State != api.RegistrationPasswordTooLong || f.attempts != 0 {
		t.Fatalf("expected RegistrationPasswordTooLong, got %+v", r)
	}
}

type registrationWall struct{ at time.Time }

func (w registrationWall) Now() time.Time { return w.at }

type records struct {
	*registrationAuditFixture
	rows []api.Credentials
}

func (f *records) InsertAccount(_ context.Context, r api.Credentials) error {
	f.rows = append(f.rows, r)
	return nil
}

func TestRegistrationSourcesRemainStableAcrossTransactionAttempts(t *testing.T) {
	pw, _ := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	f := &records{registrationAuditFixture: new(registrationAuditFixture)}
	wall := registrationWall{time.UnixMilli(789)}
	s := Accounts{Store: f, Invitations: f, Proofs: f, Profiles: f, Router: f, Clock: wall, Passwords: pw}
	r := s.Register(t.Context(), api.RegistrationInput{Email: "user@example.test", Password: "proof", VerificationCode: "000001"})
	if r.State != api.AccountRegistered || len(f.rows) != 2 {
		t.Fatalf("did not exercise transaction retry: state=%v rows=%d", r.State, len(f.rows))
	}
	if f.rows[0].UUID != f.rows[1].UUID || f.rows[0].Token != f.rows[1].Token || f.rows[0].Created != 789 {
		t.Fatal("transaction retried with different UUIDv7 credentials or wall time")
	}
}

type failingProof struct {
	cause  error
	cancel context.CancelFunc
}

func (f failingProof) VerifyEmail(ctx context.Context, _, _, _ string) error {
	if f.cancel != nil {
		f.cancel()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return f.cause
}

type refusedProof struct{}

func (refusedProof) Error() string          { panic("provider detail must remain private") }
func (refusedProof) BusinessRejected() bool { return true }

func TestRegistrationKeepsProofCauseAndAuditDecision(t *testing.T) {
	pw, _ := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	databaseErr := errors.New("unavailable")
	for _, tc := range []struct {
		name   string
		cause  error
		cancel bool
		want   audit.Outcome
	}{
		{"refused", refusedProof{}, false, audit.Denied},
		{"dependency", databaseErr, false, audit.Failed},
		{"canceled", context.Canceled, true, audit.Failed},
		{"deadline", context.DeadlineExceeded, false, audit.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var cancelProof context.CancelFunc
			if tc.cancel {
				cancelProof = cancel
			}
			fixture := new(registrationAuditFixture)
			s := Accounts{Store: fixture, Invitations: fixture, Profiles: fixture, Audit: fixture, Passwords: pw, Proofs: failingProof{cause: tc.cause, cancel: cancelProof}}
			r := s.Register(ctx, api.RegistrationInput{Email: "user@example.test", VerificationCode: "000001", Password: "proof"})
			if r.State != api.RegistrationProofFailed || !errors.Is(r.Cause, tc.cause) || r.UID != nil || r.Token != "" || fixture.attempts != 0 || len(fixture.events) != 1 || fixture.events[0].Outcome != tc.want {
				t.Fatal("registration published credentials or lost verification / audit classification")
			}
		})
	}
}
