package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

type stubAuthStore struct {
	*stubStore
	sessions map[string]api.AuthSession
}

func newStubAuthStore() *stubAuthStore {
	return &stubAuthStore{
		stubStore: newStubStore(),
		sessions:  make(map[string]api.AuthSession),
	}
}

func (s *stubAuthStore) InspectClientStatus(_ context.Context, clientID string) (api.ClientStatus, error) {
	c, ok := s.clients[clientID]
	if !ok {
		return api.ClientStatus{}, api.ErrNotFound
	}
	return api.ClientStatus{AccountID: c.AccountID, Revoked: c.RevokedAt != nil, RemoteWipePending: c.RemoteWipePending}, nil
}

func (s *stubAuthStore) CreateAuthSession(_ context.Context, sess api.AuthSession) (api.AuthSession, error) {
	sess.SessionID = "dau_test_1"
	s.sessions[sess.SessionID] = sess
	return sess, nil
}

func (s *stubAuthStore) GetAuthSession(_ context.Context, sessionID string, now int64) (api.AuthSession, error) {
	sess, ok := s.sessions[sessionID]
	if !ok {
		return api.AuthSession{}, api.ErrNotFound
	}
	if sess.ExpiresAt <= now {
		return api.AuthSession{}, api.ErrAuthSessionExpired
	}
	return sess, nil
}

func (s *stubAuthStore) ApproveAuthSession(_ context.Context, sessionID, accountID string, uid int64, codeHash string, now int64) (api.AuthSession, error) {
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Status != api.AuthSessionPending || sess.ExpiresAt <= now {
		return api.AuthSession{}, api.ErrAuthSessionExpired
	}
	sess.Status = api.AuthSessionApproved
	sess.AccountID = accountID
	sess.UID = uid
	sess.CodeHash = codeHash
	sess.ApprovedAt = &now
	s.sessions[sessionID] = sess
	return sess, nil
}

func (s *stubAuthStore) DenyAuthSession(_ context.Context, sessionID, accountID string, now int64) error {
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Status != api.AuthSessionPending || sess.ExpiresAt <= now {
		return api.ErrAuthSessionExpired
	}
	sess.Status = api.AuthSessionDenied
	sess.AccountID = accountID
	s.sessions[sessionID] = sess
	return nil
}

func (s *stubAuthStore) ConsumeAuthSession(_ context.Context, sessionID, codeHash string, now int64) (api.AuthSession, error) {
	sess, ok := s.sessions[sessionID]
	if !ok || sess.Status != api.AuthSessionApproved || sess.CodeHash != codeHash || sess.ConsumedAt != nil || sess.ExpiresAt <= now {
		return api.AuthSession{}, api.ErrAuthCodeInvalid
	}
	sess.Status = api.AuthSessionConsumed
	sess.ConsumedAt = &now
	s.sessions[sessionID] = sess
	return sess, nil
}

type stubPATIssuer struct {
	issued []api.PATIssueInput
}

func (p *stubPATIssuer) IssueForAccount(_ context.Context, in api.PATIssueInput) (api.PATIssued, error) {
	p.issued = append(p.issued, in)
	return api.PATIssued{
		TokenID:     "pat_desktop_1",
		TokenPrefix: "kr_pat_desk1",
		RawToken:    "kr_pat_desk1_secret_token_value",
		Scopes:      in.Scopes,
		ExpiresAt:   in.Now + 90*86400000,
	}, nil
}

type stubRealtime struct {
	events []struct {
		AccountID string
		Event     string
		Payload   string
	}
}

func (r *stubRealtime) PublishRoom(context.Context, string, string, []byte) error { return nil }
func (r *stubRealtime) PublishUser(_ context.Context, accountID, event string, payload []byte) error {
	r.events = append(r.events, struct {
		AccountID string
		Event     string
		Payload   string
	}{AccountID: accountID, Event: event, Payload: string(payload)})
	return nil
}

type stubProfiles struct{}

func (stubProfiles) BatchByAccountIDs(_ context.Context, ids []string) (map[string]api.ProfileCard, error) {
	out := map[string]api.ProfileCard{}
	for _, id := range ids {
		if id == "acc_colleague" {
			out[id] = api.ProfileCard{AccountID: id, Nickname: "Alice Zhang", Username: "alice"}
		}
	}
	return out, nil
}

type mapRuntimeCfg map[string]map[string]any

func (m mapRuntimeCfg) GetRaw(_ context.Context, ns string) ([]byte, int64, bool, error) {
	v, ok := m[ns]
	if !ok {
		return nil, 0, false, nil
	}
	raw, err := json.Marshal(v)
	return raw, 1, true, err
}

func TestDesktopPKCEAuthFlowAndNegativeControls(t *testing.T) {
	st := newStubAuthStore()
	issuer := &stubPATIssuer{}
	h := Handlers{
		Store:     st,
		Engine:    stubEngine{},
		Blobs:     stubBlobs{},
		PATIssuer: issuer,
		Guard:     stubGuard{p: access.Principal{AccountID: "acc_1", UID: 42, AuthMethod: access.AuthCookie}},
		Responder: stubResponder{},
		Clock:     fixedClock{t: time.Unix(1700000000, 0)},
	}
	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, rt := range rr.routes {
		mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	}

	verifier := strings.Repeat("a", 48)
	challenge := computeS256Challenge(verifier)

	// Negative control 1: non-loopback redirectUri MUST be rejected (open redirect protection).
	badBody := `{"deviceName":"Win11","redirectUri":"https://evil.example/callback","state":"0123456789abcdef","codeChallenge":"` + challenge + `","codeChallengeMethod":"S256"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/sessions", bytes.NewBufferString(badBody))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for non-loopback redirectUri, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Negative control 2: disallowed admin/acl scope MUST be rejected.
	badScope := `{"deviceName":"Win11","redirectUri":"http://127.0.0.1:45123/callback","state":"0123456789abcdef","codeChallenge":"` + challenge + `","codeChallengeMethod":"S256","scopes":["acl:manage"]}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/sessions", bytes.NewBufferString(badScope))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for disallowed scope, got %d", rec.Code)
	}

	// 1. Start valid PKCE session.
	okBody := `{"deviceName":"Alice-Win11","platform":"windows","osVersion":"10.0.26100","arch":"amd64","appVersion":"0.1.0","redirectUri":"http://127.0.0.1:45123/callback","state":"0123456789abcdef","codeChallenge":"` + challenge + `","codeChallengeMethod":"S256"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/sessions", bytes.NewBufferString(okBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Approve from browser session -> returns loopback redirectUrl + manualCode.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/sessions/dau_test_1/approve", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("approve failed: %d (%s)", rec.Code, rec.Body.String())
	}
	var approveResp struct {
		Data struct {
			RedirectURL string `json:"redirectUrl"`
			ManualCode  string `json:"manualCode"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &approveResp); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(approveResp.Data.RedirectURL)
	if err != nil || u.Query().Get("code") != approveResp.Data.ManualCode || u.Query().Get("state") != "0123456789abcdef" {
		t.Fatalf("unexpected redirectUrl: %q", approveResp.Data.RedirectURL)
	}
	if len(issuer.issued) != 0 {
		t.Fatalf("PAT must not be minted before PKCE exchange")
	}

	// Negative control 3: wrong PKCE verifier must be rejected AND must not burn the valid code.
	wrongEx := `{"sessionId":"dau_test_1","code":"` + approveResp.Data.ManualCode + `","codeVerifier":"` + strings.Repeat("b", 48) + `"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/exchange", bytes.NewBufferString(wrongEx))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong codeVerifier, got %d", rec.Code)
	}

	// 3. Correct PKCE exchange mints kr_pat_ once.
	goodEx := `{"sessionId":"dau_test_1","code":"` + approveResp.Data.ManualCode + `","codeVerifier":"` + verifier + `"}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/exchange", bytes.NewBufferString(goodEx))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("exchange failed: %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "kr_pat_desk1_secret_token_value") || len(issuer.issued) != 1 {
		t.Fatalf("expected single minted kr_pat_ token, body=%s issued=%d", rec.Body.String(), len(issuer.issued))
	}

	// Negative control 4: replaying the same authorization code must fail.
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/auth/exchange", bytes.NewBufferString(goodEx))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed code, got %d", rec.Code)
	}
}

func TestRemoteWipeBroadcastAndConflictAuthorEnrichment(t *testing.T) {
	st := newStubAuthStore()
	rt := &stubRealtime{}
	h := Handlers{
		Store:        st,
		Engine:       stubEngine{},
		Blobs:        stubBlobs{},
		ProfileCards: stubProfiles{},
		Realtime:     rt,
		Guard:        stubGuard{p: access.Principal{AccountID: "acc_1", AuthMethod: access.AuthPAT, ScopeList: "sync:pull sync:push"}},
		Responder:    stubResponder{},
		Clock:        fixedClock{t: time.Unix(1700000000, 0)},
		RuntimeCfg: mapRuntimeCfg{
			"sync.clients": {"remoteWipePolicy": "wipe_local_files"},
		},
	}
	_, _ = st.RegisterClient(t.Context(), api.RegisterClientInput{
		ClientID:   "cli_wipe_1",
		AccountID:  "acc_1",
		DeviceName: "Laptop",
		Now:        1700000000000,
	})

	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, route := range rr.routes {
		mux.Handle(route.Method+" "+route.Path, route.Handle)
	}

	// Trigger admin remote wipe -> broadcasts sync.client_revoked with wipePolicy to user:acc_1.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/sync/clients/cli_wipe_1/remote-wipe", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("remote wipe failed: %d", rec.Code)
	}
	if len(rt.events) != 1 || rt.events[0].AccountID != "acc_1" || rt.events[0].Event != "sync.client_revoked" || !strings.Contains(rt.events[0].Payload, `"wipe_local_files"`) {
		t.Fatalf("unexpected realtime revocation broadcast: %+v", rt.events)
	}

	// Verify conflict author enrichment.
	dtos := h.toConflictDTOs(t.Context(), []api.SyncConflict{{
		Op:              "upsert_file",
		Path:            "spec.md",
		Reason:          "remote_modified",
		RemoteNodeID:    "n_1",
		RemoteVersionNo: 4,
		RemoteSizeBytes: 2048,
		RemoteUpdatedAt: 1700000000000,
		RemoteUpdatedBy: "acc_colleague",
	}})
	if len(dtos) != 1 || dtos[0].RemoteUpdatedByName != "Alice Zhang" || dtos[0].RemoteSizeBytes != 2048 {
		t.Fatalf("unexpected enriched conflict DTO: %+v", dtos)
	}
}
