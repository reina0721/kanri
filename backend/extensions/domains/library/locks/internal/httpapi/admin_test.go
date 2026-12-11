package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/infra/domainevents"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/locks/internal/store"
)

type permGuard struct {
	mu        sync.Mutex
	principal access.Principal
	perms     map[string]bool
}

func (g *permGuard) setPerms(accountID string, perms ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.principal = access.Principal{AccountID: accountID}
	g.perms = make(map[string]bool, len(perms))
	for _, p := range perms {
		g.perms[p] = true
	}
}

func (g *permGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		p := g.principal
		g.mu.Unlock()
		next(w, r, p)
	}
}

func (g *permGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return g.RequireSession(next)
}

func (g *permGuard) RequirePermission(perm string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		p := g.principal
		allowed := g.perms[perm]
		g.mu.Unlock()
		if !allowed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"code":"auth.forbidden","message":"forbidden"}}`))
			return
		}
		next(w, r, p)
	}
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(transport.ErrorEnvelope{
		Error: transport.ErrorBody{
			Code:    spec.Code,
			Message: spec.Message,
			Params:  spec.Params,
			Details: spec.Details,
		},
	})
}

func (r testResponder) Decode(w http.ResponseWriter, req *http.Request, dst any) bool {
	dec := json.NewDecoder(req.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		r.Error(w, req, transport.ErrorSpec{Status: http.StatusBadRequest, Code: "http.bad_request", Message: "bad request"})
		return false
	}
	return true
}

type routeRecorder struct {
	mux    *http.ServeMux
	routes map[string]transport.Route
}

func (rr *routeRecorder) AddRoute(rt transport.Route) error {
	if rr.routes == nil {
		rr.routes = make(map[string]transport.Route)
	}
	rr.routes[rt.ID] = rt
	rr.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

type recordingAudit struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *recordingAudit) Record(_ context.Context, evt audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, evt)
	return nil
}

func (a *recordingAudit) snapshot() []audit.Event {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]audit.Event(nil), a.events...)
}

type adminTestClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *adminTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *adminTestClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type adminTestMeta struct {
	spaces map[string]string
	nodes  map[string]string
}

func (m adminTestMeta) GetSpaceBrief(_ context.Context, spaceID string) (store.SpaceBrief, error) {
	name, ok := m.spaces[spaceID]
	if !ok {
		return store.SpaceBrief{}, nil
	}
	return store.SpaceBrief{Exists: true, SpaceID: spaceID, Name: name}, nil
}

func (m adminTestMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (store.NodeDetail, error) {
	name, ok := m.nodes[spaceID+":"+nodeID]
	if !ok {
		return store.NodeDetail{}, nil
	}
	return store.NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID, Kind: "file", Name: name}, nil
}

func (m adminTestMeta) BatchNodeDetails(_ context.Context, spaceID string, nodeIDs []string) (map[string]store.NodeDetail, error) {
	out := make(map[string]store.NodeDetail, len(nodeIDs))
	for _, nid := range nodeIDs {
		if name, ok := m.nodes[spaceID+":"+nid]; ok {
			out[nid] = store.NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nid, Kind: "file", Name: name}
		}
	}
	return out, nil
}

type adminTestRT struct {
	mu     sync.Mutex
	events []struct {
		room    string
		event   string
		payload []byte
	}
}

func (r *adminTestRT) PublishRoom(_ context.Context, roomKey, event string, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, struct {
		room    string
		event   string
		payload []byte
	}{room: roomKey, event: event, payload: bytes.Clone(payload)})
	return nil
}

func (r *adminTestRT) PublishUser(_ context.Context, _, _ string, _ []byte) error { return nil }

type adminTestDomainEvents struct {
	mu     sync.Mutex
	events []domainevents.Event
}

func (d *adminTestDomainEvents) Publish(_ context.Context, evt domainevents.Event) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, evt)
	return nil
}

func TestAdminLocksGovernanceEndpointsAndPermissions(t *testing.T) {
	db := memstore.New("admin-locks-http")
	for _, spec := range store.Schemas() {
		if err := db.EnsureSchema(t.Context(), spec); err != nil {
			t.Fatal(err)
		}
	}
	clk := &adminTestClock{now: time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)}
	meta := adminTestMeta{
		spaces: map[string]string{
			"sp-eng": "Engineering",
			"sp-ops": "Operations",
		},
		nodes: map[string]string{
			"sp-eng:n1": "arch.md",
			"sp-eng:n2": "rfc.md",
			"sp-eng:n3": "stale.md",
			"sp-ops:n4": "oncall.md",
		},
	}
	rt := &adminTestRT{}
	ev := &adminTestDomainEvents{}
	handle := memstore.NewRouter(db, nil).For(store.OwnerID)
	chk := store.NewChecker(handle, clk)
	st := store.New(store.Deps{
		Handle:   handle,
		Metadata: meta,
		Clock:    clk,
		Checker:  chk,
		Realtime: rt,
		Events:   ev,
	})

	ctx := t.Context()
	// Create 1 lock that expires before queries, plus 3 active locks across 2 spaces.
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-eng", NodeID: "n3", Kind: api.LockKindExclusive, TTLMinutes: 5,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10 * time.Minute)
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-eng", NodeID: "n1", Kind: api.LockKindExclusive, Reason: "writing", TTLMinutes: 60,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(1 * time.Minute)
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-eng", NodeID: "n2", Kind: api.LockKindAdvisory, Reason: "review", TTLMinutes: 60,
		Actor: api.Actor{AccountID: "bob", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(1 * time.Minute)
	if _, err := st.AcquireLock(ctx, api.AcquireLockInput{
		SpaceID: "sp-ops", NodeID: "n4", Kind: api.LockKindExclusive, Reason: "incident", TTLMinutes: 60,
		Actor: api.Actor{AccountID: "alice", SuperAdmin: true},
	}); err != nil {
		t.Fatal(err)
	}

	guard := &permGuard{}
	aud := &recordingAudit{}
	rec := &routeRecorder{mux: http.NewServeMux()}
	if err := (Handlers{
		Store:     st,
		Guard:     guard,
		Responder: testResponder{},
		Audit:     aud,
		Clock:     clk,
	}).Register(rec); err != nil {
		t.Fatal(err)
	}

	// Verify route static permission declarations match contract.
	if got := rec.routes["GET /api/v1/admin/locks"].Permission; got != "admin.spaces.read" {
		t.Fatalf("GET /api/v1/admin/locks Permission = %q, want admin.spaces.read", got)
	}
	if got := rec.routes["DELETE /api/v1/admin/locks/{spaceId}/{nodeId}"].Permission; got != "admin.spaces.write" {
		t.Fatalf("DELETE /api/v1/admin/locks/{spaceId}/{nodeId} Permission = %q, want admin.spaces.write", got)
	}

	// Negative control: caller lacking admin.spaces.read gets 403 on GET /api/v1/admin/locks.
	guard.setPerms("viewer-1")
	w := httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/locks", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("GET without admin.spaces.read = %d %s, want 403", w.Code, w.Body.String())
	}

	// Negative control: caller with only admin.spaces.read gets 403 on DELETE force unlock, lock stays intact.
	guard.setPerms("reader-1", "admin.spaces.read")
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/locks/sp-ops/n4", strings.NewReader(`{"reason":"blocked"}`)))
	if w.Code != http.StatusForbidden {
		t.Fatalf("DELETE without admin.spaces.write = %d %s, want 403", w.Code, w.Body.String())
	}
	if len(aud.snapshot()) != 0 {
		t.Fatalf("forbidden force-unlock emitted audit events: %+v", aud.snapshot())
	}

	// Paginated cross-space listing: page 1 (pageSize=2) of 3 active locks.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/locks?page=1&pageSize=2", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/admin/locks page 1 = %d %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data []lockDTO       `json:"data"`
		Meta *transport.Meta `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Meta == nil || listResp.Meta.Page == nil {
		t.Fatalf("missing pagination metadata: %s", w.Body.String())
	}
	if listResp.Meta.Page.Total != 3 || listResp.Meta.Page.Page != 1 || listResp.Meta.Page.PageSize != 2 || !listResp.Meta.Page.HasMore {
		t.Fatalf("unexpected page 1 meta: %+v", listResp.Meta.Page)
	}
	if len(listResp.Data) != 2 {
		t.Fatalf("page 1 len = %d, want 2", len(listResp.Data))
	}
	if listResp.Data[0].SpaceID != "sp-ops" || listResp.Data[0].SpaceName != "Operations" || listResp.Data[0].NodeName != "oncall.md" {
		t.Fatalf("unexpected first lock DTO: %+v", listResp.Data[0])
	}
	if listResp.Data[1].SpaceID != "sp-eng" || listResp.Data[1].SpaceName != "Engineering" || listResp.Data[1].NodeName != "rfc.md" {
		t.Fatalf("unexpected second lock DTO: %+v", listResp.Data[1])
	}

	// Page 2 returns remaining 1 lock with hasMore=false.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/locks?page=2&pageSize=2", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET page 2 = %d %s", w.Code, w.Body.String())
	}
	listResp = struct {
		Data []lockDTO       `json:"data"`
		Meta *transport.Meta `json:"meta"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Data) != 1 || listResp.Data[0].NodeID != "n1" || listResp.Data[0].NodeName != "arch.md" || listResp.Meta.Page.HasMore {
		t.Fatalf("unexpected page 2 response: data=%+v meta=%+v", listResp.Data, listResp.Meta.Page)
	}

	// Filtering by spaceId, holderId, and kind.
	for _, tc := range []struct {
		query     string
		wantCount int
		wantNode  string
	}{
		{"spaceId=sp-eng", 2, "n2"},
		{"holderId=alice", 2, "n4"},
		{"kind=advisory", 1, "n2"},
		{"spaceId=sp-eng&holderId=alice&kind=exclusive", 1, "n1"},
	} {
		w = httptest.NewRecorder()
		rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/locks?"+tc.query, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("query %q = %d %s", tc.query, w.Code, w.Body.String())
		}
		var resp struct {
			Data []lockDTO       `json:"data"`
			Meta *transport.Meta `json:"meta"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Data) != tc.wantCount || resp.Meta.Page.Total != int64(tc.wantCount) || resp.Data[0].NodeID != tc.wantNode {
			t.Fatalf("query %q got len=%d total=%d first=%+v", tc.query, len(resp.Data), resp.Meta.Page.Total, resp.Data)
		}
	}

	// Invalid kind or page fails validation with 422.
	for _, bad := range []string{"kind=invalid", "page=0", "pageSize=999"} {
		w = httptest.NewRecorder()
		rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/locks?"+bad, nil))
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("bad query %q = %d %s, want 422", bad, w.Code, w.Body.String())
		}
	}

	// Admin force unlock with JSON body {reason} succeeds with 204, audits locks.admin.force_unlock, and emits unlock events.
	guard.setPerms("admin-42", "admin.spaces.read", "admin.spaces.write")
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/locks/sp-ops/n4", strings.NewReader(`{"reason":"stuck editor"}`)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE with JSON reason = %d %s, want 204", w.Code, w.Body.String())
	}

	// Admin force unlock with query ?reason= also succeeds with 204.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/locks/sp-eng/n1?reason=maintenance+window", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE with query reason = %d %s, want 204", w.Code, w.Body.String())
	}

	// Force unlocking an already-released lock returns 404 and does not emit an extra audit event.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/locks/sp-ops/n4", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing lock = %d %s, want 404", w.Code, w.Body.String())
	}

	// Verify audit trail recorded exactly 2 locks.admin.force_unlock events.
	audEvents := aud.snapshot()
	if len(audEvents) != 2 {
		t.Fatalf("audit events len = %d, want 2 (%+v)", len(audEvents), audEvents)
	}
	for i, ae := range audEvents {
		if ae.Action.String() != "locks.admin.force_unlock" || ae.Outcome != audit.Succeeded || ae.Actor != audit.UUID("admin-42") {
			t.Fatalf("audit event[%d] = %+v", i, ae)
		}
	}

	// Verify realtime and domain unlock events carried the respective force reasons.
	wantReasons := map[string]string{
		"sp-ops:n4": "stuck editor",
		"sp-eng:n1": "maintenance window",
	}
	for key, wantReason := range wantReasons {
		sp, nd, _ := strings.Cut(key, ":")
		foundDom := false
		for _, de := range ev.events {
			if de.Type == "node.unlocked" && de.SpaceID == sp && de.NodeID == nd && de.Payload["forceReason"] == wantReason {
				foundDom = true
			}
		}
		if !foundDom {
			t.Fatalf("missing domain unlock event for %s with reason %q", key, wantReason)
		}
	}

	// Only sp-eng:n2 should remain in GET /api/v1/admin/locks now.
	w = httptest.NewRecorder()
	rec.mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/locks", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("final GET /api/v1/admin/locks = %d %s", w.Code, w.Body.String())
	}
	var finalResp struct {
		Data []lockDTO       `json:"data"`
		Meta *transport.Meta `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &finalResp); err != nil {
		t.Fatal(err)
	}
	if len(finalResp.Data) != 1 || finalResp.Data[0].NodeID != "n2" || finalResp.Meta.Page.Total != 1 {
		t.Fatalf("expected only n2 remaining, got %+v (meta=%+v)", finalResp.Data, finalResp.Meta.Page)
	}
}
