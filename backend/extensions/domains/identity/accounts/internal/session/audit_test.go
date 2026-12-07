package session

import (
	"context"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/security"
)

type auditCapture struct{ events []audit.Event }

func (c *auditCapture) Record(_ context.Context, e audit.Event) error {
	c.events = append(c.events, e)
	return audit.ErrUnconfirmed
}

type fakeRevokeStore struct {
	api.CredentialStore
	revoked []string
}

func (f *fakeRevokeStore) RevokeSession(_ context.Context, sessionID string, _ int64) error {
	f.revoked = append(f.revoked, sessionID)
	return nil
}

func TestLogoutRevokesCurrentSessionAndEmitsAudit(t *testing.T) {
	capture := new(auditCapture)
	st := &fakeRevokeStore{}
	s := Accounts{Store: st, Audit: capture}
	reply := s.Logout(t.Context(), access.Principal{AccountID: "acct-1", UID: 10, SessionID: "sess-1"})
	if reply.State != security.LoggedOut || len(st.revoked) != 1 || st.revoked[0] != "sess-1" {
		t.Fatalf("unexpected logout result: %+v revoked=%v", reply, st.revoked)
	}
	if len(capture.events) != 1 || capture.events[0].Action.String() != "accounts.logout" || capture.events[0].Outcome != audit.Succeeded || capture.events[0].Actor != audit.UUID("acct-1") {
		t.Fatalf("unexpected audit event: %+v", capture.events)
	}
}

type interruptedLogout struct{ api.CredentialStore }

func (interruptedLogout) RevokeSession(context.Context, string, int64) error {
	panic("interrupted logout")
}

func TestInterruptedLogoutCannotClaimSessionWasUnchanged(t *testing.T) {
	capture := new(auditCapture)
	accounts := Accounts{Store: interruptedLogout{}, Audit: capture}
	defer func() {
		if recover() != "interrupted logout" {
			t.Fatal("original failure did not reach caller")
		}
		want := audit.Event{
			Action:  audit.Define("accounts.logout"),
			Actor:   audit.UUID("claimed-account"),
			Object:  audit.Ref("account", "claimed-account"),
			Outcome: audit.Unconfirmed,
		}
		if len(capture.events) != 1 || capture.events[0] != want {
			t.Fatal("logout attributed an unconfirmed mutation", capture.events)
		}
	}()
	accounts.Logout(t.Context(), access.Principal{AccountID: "claimed-account", SessionID: "sess-99"})
}
