package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/signin"
)

type recordedAccount struct {
	api.CredentialStore
	credential api.Credentials
	sessions   int
}

func (s *recordedAccount) ByEmail(context.Context, string) (api.Credentials, error) {
	return s.credential, nil
}
func (s *recordedAccount) CreateSession(context.Context, string, int64, string, string, int64, int64) (string, error) {
	s.sessions++
	return "0194a1b2-0000-7000-8000-000000000001", nil
}

func TestLoginRequiresPromisedFactorBeforeIssuingCredentials(t *testing.T) {
	pw, err := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := pw.Hash(t.Context(), "correct")
	if err != nil {
		t.Fatal(err)
	}
	uid := int64(1)
	hint := "remember"
	for _, factor := range []string{"totp", "email"} {
		st := &recordedAccount{credential: api.Credentials{UUID: "account", UID: &uid, Email: "account@example.test", Password: hash, PasswordHint: &hint, Token: "live", Factor: factor}}
		s := Accounts{Passwords: pw, Store: st}
		failed := s.Login(t.Context(), signin.Input{Email: "account@example.test", Password: "bad"})
		if failed.Decision != signin.PasswordMismatch || failed.Email != "account@example.test" || failed.Token != "" || st.sessions != 0 {
			t.Fatal(failed)
		}
		challenged := s.Login(t.Context(), signin.Input{Email: "account@example.test", Password: "correct"})
		if challenged.Decision != map[string]signin.Decision{"totp": signin.TOTPRequired, "email": signin.EmailCodeRequired}[factor] || challenged.Factor != factor || challenged.Token != "" || st.sessions != 0 {
			t.Fatal(challenged)
		}
	}
}

func TestLoginIssuesPerDeviceSessionAndRejectsOversizePassword(t *testing.T) {
	pw, err := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := pw.Hash(t.Context(), "proof")
	if err != nil {
		t.Fatal(err)
	}
	uid := int64(1)
	st := &recordedAccount{credential: api.Credentials{UUID: "known", UID: &uid, Email: "known@example.test", Password: hash, Factor: "none"}}
	s := Accounts{Passwords: pw, Store: st}
	oversize := s.Login(t.Context(), signin.Input{Email: "known@example.test", Password: strings.Repeat("x", credentials.MaxPasswordBytes+1)})
	if oversize.Decision != signin.PasswordTooLong || st.sessions != 0 {
		t.Fatalf("expected PasswordTooLong, got %+v", oversize)
	}
	r := s.Login(t.Context(), signin.Input{Email: "known@example.test", Password: "proof"})
	if r.Decision != signin.Authenticated || r.Token == "" || r.SessionID == "" || r.AccountID != "known" || st.sessions != 1 {
		t.Fatalf("unexpected login result: %+v", r)
	}
}

type terminatingProof struct{ cancel context.CancelFunc }

func (p terminatingProof) VerifyEmail(ctx context.Context, _, _, _ string) error {
	p.cancel()
	return ctx.Err()
}
func (p terminatingProof) VerifyLoginTOTP(ctx context.Context, _, _, _ string) error {
	p.cancel()
	return ctx.Err()
}

func TestLoginPropagatesCanceledProofWithoutSession(t *testing.T) {
	pw, err := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := pw.Hash(t.Context(), "proof")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		factor   string
		decision signin.Decision
	}{{"email", signin.EmailProofFailed}, {"totp", signin.TOTPFailed}} {
		t.Run(tc.factor, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			uid := int64(7)
			st := &recordedAccount{credential: api.Credentials{UID: &uid, UUID: "account", Token: "session", EmailLower: "user@example.test", Password: hash, Factor: tc.factor}}
			s := Accounts{Passwords: pw, Store: st, Proofs: terminatingProof{cancel}}
			got := s.Login(ctx, signin.Input{Email: "User@example.test", Password: "proof", OTP: "123456", Code: "123456"})
			if got.Decision != tc.decision || !errors.Is(got.Cause, context.Canceled) || got.Token != "" || got.AccountID != "" || got.UID != nil || st.sessions != 0 {
				t.Fatal("canceled proof issued credentials or lost the provider cause")
			}
		})
	}
}
