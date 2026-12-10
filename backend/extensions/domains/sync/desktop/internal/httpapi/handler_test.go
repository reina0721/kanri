package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/sync/desktop/api"
)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

type stubGuard struct{ p access.Principal }

func (g stubGuard) Optional(fn func(http.ResponseWriter, *http.Request, *access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { cp := g.p; fn(w, r, &cp) }
}
func (g stubGuard) RequireSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, g.p) }
}
func (g stubGuard) RequireActiveSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, g.p) }
}
func (g stubGuard) RequirePermission(_ string, fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, g.p) }
}

type stubResponder struct{}

func (stubResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (stubResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (stubResponder) NoContent(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
func (stubResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": spec.Code, "message": spec.Message}})
}
func (stubResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}
func (stubResponder) Locale(*http.Request) string { return "en" }

type routeRecorder struct{ routes []transport.Route }

func (r *routeRecorder) AddRoute(rt transport.Route) error {
	r.routes = append(r.routes, rt)
	return nil
}

type stubStore struct {
	clients map[string]api.SyncClient
	plans   map[string]api.SyncPlanRecord
	batches map[string]api.SyncBatchRecord
}

func newStubStore() *stubStore {
	return &stubStore{
		clients: make(map[string]api.SyncClient),
		plans:   make(map[string]api.SyncPlanRecord),
		batches: make(map[string]api.SyncBatchRecord),
	}
}

func (s *stubStore) RegisterClient(_ context.Context, in api.RegisterClientInput) (api.SyncClient, error) {
	id := in.ClientID
	if id == "" {
		id = "cli_test_1"
	}
	c := api.SyncClient{
		ClientID:   id,
		AccountID:  in.AccountID,
		DeviceName: in.DeviceName,
		Platform:   "windows",
		AppVersion: "1.0.0",
		SpaceIDs:   in.SpaceIDs,
		Cursors:    map[string]api.SpaceCursor{},
		CreatedAt:  in.Now,
		LastSeenAt: in.Now,
	}
	s.clients[id] = c
	return c, nil
}
func (s *stubStore) ListClientsForAccount(_ context.Context, accountID string, _ bool) ([]api.SyncClient, error) {
	var out []api.SyncClient
	for _, c := range s.clients {
		if c.AccountID == accountID {
			out = append(out, c)
		}
	}
	return out, nil
}
func (s *stubStore) AdminListClients(_ context.Context, _ string, _ bool, _, _ int) ([]api.SyncClient, int64, error) {
	var out []api.SyncClient
	for _, c := range s.clients {
		out = append(out, c)
	}
	return out, int64(len(out)), nil
}
func (s *stubStore) CountClients(_ context.Context) (int64, error) { return int64(len(s.clients)), nil }
func (s *stubStore) VerifyActiveClient(_ context.Context, clientID, accountID string, _ int64) error {
	c, ok := s.clients[clientID]
	if !ok {
		return api.ErrNotFound
	}
	if c.AccountID != accountID {
		return api.ErrForbidden
	}
	if c.RevokedAt != nil {
		return api.ErrClientRevoked
	}
	return nil
}
func (s *stubStore) UpdateClientCursor(_ context.Context, clientID, accountID, spaceID string, rev, epoch, now int64) (api.SyncClient, error) {
	c, ok := s.clients[clientID]
	if !ok {
		return api.SyncClient{}, api.ErrNotFound
	}
	if c.AccountID != accountID {
		return api.SyncClient{}, api.ErrForbidden
	}
	c.Cursors[spaceID] = api.SpaceCursor{LastRevision: rev, LastACLEpoch: epoch, UpdatedAt: now}
	s.clients[clientID] = c
	return c, nil
}
func (s *stubStore) RevokeClient(_ context.Context, clientID, caller string, allowAny bool, now int64) error {
	c, ok := s.clients[clientID]
	if !ok || (!allowAny && c.AccountID != caller) {
		return api.ErrNotFound
	}
	c.RevokedAt = &now
	s.clients[clientID] = c
	return nil
}
func (s *stubStore) RevokeAllClientsForAccount(_ context.Context, _ string, _ int64) error { return nil }
func (s *stubStore) SavePlan(_ context.Context, plan api.SyncPlanRecord) (api.SyncPlanRecord, error) {
	plan.PlanID = "pln_1"
	s.plans[plan.PlanID] = plan
	return plan, nil
}
func (s *stubStore) GetPlan(_ context.Context, spaceID, planID, accountID string, now int64) (api.SyncPlanRecord, error) {
	p, ok := s.plans[planID]
	if !ok || p.SpaceID != spaceID {
		return api.SyncPlanRecord{}, api.ErrNotFound
	}
	if p.AccountID != accountID {
		return api.SyncPlanRecord{}, api.ErrForbidden
	}
	if p.CommittedAt != nil || p.ExpiresAt <= now {
		return api.SyncPlanRecord{}, api.ErrPlanExpired
	}
	return p, nil
}
func (s *stubStore) MarkPlanCommitted(_ context.Context, planID string, now int64) error {
	p := s.plans[planID]
	p.CommittedAt = &now
	s.plans[planID] = p
	return nil
}
func (s *stubStore) RecordBatch(_ context.Context, batch api.SyncBatchRecord) (api.SyncBatchRecord, error) {
	batch.BatchID = "bat_1"
	s.batches[batch.BatchID] = batch
	return batch, nil
}
func (s *stubStore) ListBatches(_ context.Context, _ string, _, _ int) ([]api.SyncBatchRecord, int64, error) {
	var out []api.SyncBatchRecord
	for _, b := range s.batches {
		out = append(out, b)
	}
	return out, int64(len(out)), nil
}
func (s *stubStore) GetBatch(_ context.Context, spaceID, batchID string) (api.SyncBatchRecord, error) {
	b, ok := s.batches[batchID]
	if !ok || b.SpaceID != spaceID {
		return api.SyncBatchRecord{}, api.ErrNotFound
	}
	return b, nil
}
func (s *stubStore) MarkBatchRolledBack(_ context.Context, _, batchID string, rollbackRevNo, now int64) error {
	b := s.batches[batchID]
	b.RolledBackAt = &now
	b.RollbackRevisionNo = &rollbackRevNo
	s.batches[batchID] = b
	return nil
}
func (s *stubStore) RequestRemoteWipe(_ context.Context, clientID, _ string, _ bool, now int64) error {
	c, ok := s.clients[clientID]
	if !ok {
		return api.ErrNotFound
	}
	c.RemoteWipePending = true
	c.RemoteWipeRequestedAt = &now
	s.clients[clientID] = c
	return nil
}
func (s *stubStore) RecordClientLastIP(_ context.Context, _, _ string, _ int64) {}
func (s *stubStore) CreateOfflineSession(_ context.Context, in api.CreateOfflineSessionInput) (api.OfflineSession, error) {
	return api.OfflineSession{SessionID: "off_1", ClientID: in.ClientID, AccountID: in.AccountID, SpaceID: in.SpaceID, ACLEpoch: in.ACLEpoch, CreatedAt: in.Now, ExpiresAt: in.Now + 86400000}, nil
}
func (s *stubStore) ListOfflineSessions(_ context.Context, _ string) ([]api.OfflineSession, error) {
	return nil, nil
}
func (s *stubStore) GetOfflineSession(_ context.Context, sessionID, accountID string) (api.OfflineSession, error) {
	return api.OfflineSession{SessionID: sessionID, AccountID: accountID}, nil
}
func (s *stubStore) HeartbeatOfflineSession(_ context.Context, sessionID, _ string, currentACLEpoch, _ int64) (api.OfflineHeartbeatResult, error) {
	return api.OfflineHeartbeatResult{SessionID: sessionID, Active: true, CurrentACLEpoch: currentACLEpoch}, nil
}
func (s *stubStore) DeleteOfflineSession(_ context.Context, _, _ string) error { return nil }

type stubEngine struct{ commitErr error }

func (e stubEngine) GetSyncManifest(_ context.Context, spaceID, _ string, _ bool, _ string, _ int) (api.SyncManifestPage, error) {
	return api.SyncManifestPage{SpaceID: spaceID, HeadRevision: 5, ACLEpoch: 2, Items: []api.SyncManifestItem{}}, nil
}
func (e stubEngine) GetSyncChanges(_ context.Context, spaceID, _ string, _ bool, since, _ int64, _ int) (api.SyncChangesResult, error) {
	return api.SyncChangesResult{SpaceID: spaceID, FromRevision: since, HeadRevision: 5, ACLEpoch: 2}, nil
}
func (e stubEngine) PlanSyncPush(_ context.Context, in api.SyncPlanInput) (api.SyncPlanResult, error) {
	return api.SyncPlanResult{
		SpaceID:       in.SpaceID,
		HeadRevision:  5,
		ACLEpoch:      2,
		AcceptedOps:   in.Operations,
		MissingHashes: []string{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
	}, nil
}
func (e stubEngine) CommitSyncPush(_ context.Context, in api.SyncCommitInput) (api.SyncCommitResult, error) {
	if e.commitErr != nil {
		return api.SyncCommitResult{
			SpaceID:   in.SpaceID,
			Conflicts: []api.SyncConflict{{Op: "upsert_file", Path: "a.md", Reason: "remote_modified"}},
		}, e.commitErr
	}
	return api.SyncCommitResult{
		SpaceID:    in.SpaceID,
		RevisionNo: 6,
		ACLEpoch:   2,
		AddedCount: len(in.Operations),
	}, nil
}
func (e stubEngine) RollbackSyncRevision(_ context.Context, _ string, _ int64, _ string, _ bool, _ int64) (int64, error) {
	return 7, nil
}

type stubBlobs struct{}

func (stubBlobs) CreateUploadSession(_ context.Context, in api.CreateUploadInput) (api.UploadSessionOut, error) {
	return api.UploadSessionOut{
		UploadID: "upl_1",
		Mode:     "single",
		UploadGrant: &api.PresignedGrant{
			URL:       "/api/v1/storage/direct/tok",
			Method:    "PUT",
			ExpiresAt: in.Now + 60000,
		},
		ExpiresAt: in.Now + 60000,
	}, nil
}

func TestSyncHandlerRouteCountAndLifecycle(t *testing.T) {
	st := newStubStore()
	h := Handlers{
		Store:     st,
		Engine:    stubEngine{},
		Blobs:     stubBlobs{},
		Guard:     stubGuard{p: access.Principal{AccountID: "acc_1", AuthMethod: access.AuthPAT, ScopeList: "sync:pull sync:push history:restore"}},
		Responder: stubResponder{},
		Clock:     fixedClock{t: time.Unix(1700000000, 0)},
	}
	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	if got := len(rr.routes); got != 17 {
		t.Fatalf("expected 17 routes, got %d", got)
	}

	mux := http.NewServeMux()
	for _, r := range rr.routes {
		mux.Handle(r.Method+" "+r.Path, r.Handle)
	}

	// 1. Register client
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/clients/register", bytes.NewBufferString(`{"deviceName":"Alice-Win11","platform":"windows"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("register status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 2. Plan push -> receives uploadGrant & planId
	planBody := `{"clientId":"cli_test_1","baseRevision":5,"operations":[{"op":"upsert_file","path":"docs/a.md","blobHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","sizeBytes":128,"mimeType":"text/markdown"}]}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp_1/sync/plan", bytes.NewBufferString(planBody))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("plan status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var planResp struct {
		Data struct {
			PlanID       string `json:"planId"`
			UploadGrants []struct {
				UploadID string `json:"uploadId"`
			} `json:"uploadGrants"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &planResp); err != nil {
		t.Fatal(err)
	}
	if planResp.Data.PlanID != "pln_1" || len(planResp.Data.UploadGrants) != 1 {
		t.Fatalf("unexpected plan response: %+v", planResp.Data)
	}

	// 3. Commit using planId
	req = httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp_1/sync/commit", bytes.NewBufferString(`{"planId":"pln_1","summary":"Initial desktop push"}`))
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("commit status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 4. Rollback batch
	req = httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp_1/sync/batches/bat_1/rollback", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rollback status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// 5. Revoked client cannot sync
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/sync/clients/cli_test_1", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/spaces/sp_1/sync/manifest", nil)
	req.Header.Set("X-Kanri-Client-ID", "cli_test_1")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked client, got %d", rec.Code)
	}
}

func TestSyncCommitConflictReturns409(t *testing.T) {
	h := Handlers{
		Store:     newStubStore(),
		Engine:    stubEngine{commitErr: errors.New("conflict: sync_conflicts_detected")},
		Blobs:     stubBlobs{},
		Guard:     stubGuard{p: access.Principal{AccountID: "acc_1", AuthMethod: access.AuthPAT, ScopeList: "sync:push"}},
		Responder: stubResponder{},
		Clock:     fixedClock{t: time.Unix(1700000000, 0)},
	}
	var rr routeRecorder
	if err := h.Register(&rr); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, r := range rr.routes {
		mux.Handle(r.Method+" "+r.Path, r.Handle)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spaces/sp_1/sync/commit", bytes.NewBufferString(`{"operations":[{"op":"upsert_file","path":"a.md","blobHash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","sizeBytes":10}]}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d (%s)", rec.Code, rec.Body.String())
	}
}
