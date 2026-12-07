package acceptance_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/store"
	"github.com/reina0721/kanri/backend/extensions/domains/identity/invitations/internal/testdata/memds"
)

func TestInvitationOriginChecksOnlyLockedIssuerAndRestoresPreimage(t *testing.T) {
	ctx := t.Context()
	st := memds.NewStore("shared")
	if err := store.Descriptor().Prepare(ctx, st); err != nil {
		t.Fatal(err)
	}
	router := memds.NewRouter(st)
	issuer := &testIssuer{created: time.Now().Add(-9 * 24 * time.Hour).UnixMilli()}
	repo, err := invitations.BindRepository(invitations.RepositoryInputs{Router: router, Issuer: issuer})
	if err != nil {
		t.Fatal(err)
	}
	const rawToken = "origin-test-session"
	mux := http.NewServeMux()
	if err := invitations.BindSources(invitations.HTTPInputs{
		Routes:     muxRoutes{mux: mux},
		Repository: repo,
		Decisions:  sessionGuard{validToken: rawToken, principal: access.Principal{AccountID: "member", UID: 9}},
		Responder:  jsonResponder{},
		Admission:  originPolicy{allowed: "https://issuer.example.test"},
	}); err != nil {
		t.Fatal(err)
	}
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(context.WithValue(r.Context(), originCtxKey{}, r.Header.Get("Origin")))
		mux.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(wrapped)
	defer srv.Close()

	for _, tc := range []struct {
		origin, token string
		wantStatus    int
		count         int64
	}{
		{"https://issuer.example.test", "stale", http.StatusUnauthorized, 0},
		{"https://different.example.test", rawToken, http.StatusForbidden, 0},
		{"https://issuer.example.test", rawToken, http.StatusCreated, 1},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/me/invitations", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", tc.origin)
		req.AddCookie(&http.Cookie{Name: "kanri_session", Value: tc.token})
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.wantStatus {
			t.Fatalf("origin=%s status=%d want %d", tc.origin, res.StatusCode, tc.wantStatus)
		}
		n, err := st.Collection("user-invitation-codes").Count(ctx, datastore.Eq("creatorUid", int64(9)))
		if err != nil || n != tc.count {
			t.Fatalf("invitation count %d want %d err=%v", n, tc.count, err)
		}
	}
}
