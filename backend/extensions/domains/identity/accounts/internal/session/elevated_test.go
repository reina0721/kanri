package session

import (
	"context"
	"testing"
	"time"

	"errors"
	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/api"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/accounts/internal/credentials"
)

type elevatedFakeClock struct{ t time.Time }

func (c elevatedFakeClock) Now() time.Time { return c.t }

type elevatedFakeStore struct {
	api.CredentialStore
	rec         api.Credentials
	lastToken   string
	lastExpires int64
	lastUA      string
}

func (f *elevatedFakeStore) ByAccountID(_ context.Context, _ string) (api.Credentials, error) {
	return f.rec, nil
}

type missingParent struct{ error }

func (missingParent) AccountAbsent() bool { return true }

func (f *elevatedFakeStore) CreateElevatedSession(_ context.Context, _ api.Credentials, parentSessionID, rawToken string, meta api.SessionMeta, _, expiresAt int64) (string, error) {
	if parentSessionID != "cookie-sess-1" {
		return "", missingParent{errors.New("inactive parent")}
	}
	ua := meta.UserAgent
	f.lastToken = rawToken
	f.lastExpires = expiresAt
	f.lastUA = ua
	return "sess-elev-001", nil
}

type elevatedAuditSink struct{ events []audit.Event }

func (a *elevatedAuditSink) Record(_ context.Context, ev audit.Event) error {
	a.events = append(a.events, ev)
	return nil
}

func TestIssueElevatedBearer(t *testing.T) {
	pw, err := credentials.NewPasswords(credentials.PasswordSettings{MemoryKiB: 1024, Time: 1, Threads: 1}, nil)
	if err != nil {
		t.Fatalf("new passwords: %v", err)
	}
	hash, err := pw.Hash(context.Background(), "SuperSecret123!")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	uid := int64(1)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	store := &elevatedFakeStore{
		rec: api.Credentials{
			UUID:     "0194f000-0000-7000-8000-000000000001",
			UID:      &uid,
			Email:    "admin@kanri.local",
			Password: hash,
		},
	}
	sink := &elevatedAuditSink{}
	svc := &Accounts{
		Clock:     elevatedFakeClock{t: now},
		Passwords: pw,
		Audit:     sink,
		Store:     store,
	}

	principal := access.Principal{
		AccountID:  store.rec.UUID,
		UID:        uid,
		SessionID:  "cookie-sess-1",
		AuthMethod: access.AuthCookie,
	}

	// 1. PAT principals must be rejected.
	patOut := svc.IssueElevatedBearer(context.Background(), access.Principal{
		AccountID:  store.rec.UUID,
		UID:        uid,
		AuthMethod: access.AuthPAT,
	}, "SuperSecret123!", api.SessionMeta{})
	if patOut.Status != ElevatedBearerInvalidInput {
		t.Fatalf("expected PAT principal rejected, got %v", patOut.Status)
	}

	// 2. Wrong password must be rejected.
	badOut := svc.IssueElevatedBearer(context.Background(), principal, "WrongPassword!", api.SessionMeta{})
	if badOut.Status != ElevatedBearerPasswordInvalid {
		t.Fatalf("expected invalid password status, got %v", badOut.Status)
	}

	expired := principal
	expired.SessionID = "revoked"
	if out := svc.IssueElevatedBearer(t.Context(), expired, "SuperSecret123!", api.SessionMeta{}); out.Status != ElevatedBearerSessionExpired || out.Token != "" {
		t.Fatalf("expired parent status %v", out.Status)
	}

	// 3. Valid password issues 15m Bearer session token and emits audit event.
	okOut := svc.IssueElevatedBearer(context.Background(), principal, "SuperSecret123!", api.SessionMeta{UserAgent: "Chrome"})
	if okOut.Status != ElevatedBearerIssued {
		t.Fatalf("expected issued status, got %v", okOut.Status)
	}
	if okOut.Token == "" || okOut.Token != store.lastToken {
		t.Fatalf("expected non-empty issued token matching store")
	}
	expectedExp := now.Add(ElevatedBearerTTL).UnixMilli()
	if okOut.ExpiresAt != expectedExp || store.lastExpires != expectedExp {
		t.Fatalf("expected expiresAt=%d, got %d (store=%d)", expectedExp, okOut.ExpiresAt, store.lastExpires)
	}
	if len(sink.events) == 0 || sink.events[len(sink.events)-1].Outcome != audit.Succeeded {
		t.Fatalf("expected succeeded audit event, got %+v", sink.events)
	}
}
