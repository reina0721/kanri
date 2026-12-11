package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/audit"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/access/dlp/internal/store"
)

type fixedClock struct{ t time.Time }

func (f fixedClock) Now() time.Time { return f.t }

type testGuard struct {
	principal access.Principal
}

func (g testGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g testGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}
func (g testGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.principal) }
}

type testResponder struct{}

func (testResponder) OK(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (testResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}
func (testResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
func (testResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(spec.Status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": spec})
}
func (testResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type routeCapture struct {
	routes map[string]transport.Route
}

func (c *routeCapture) AddRoute(rt transport.Route) error {
	if c.routes == nil {
		c.routes = map[string]transport.Route{}
	}
	c.routes[rt.ID] = rt
	return nil
}

type auditCapture struct {
	events []audit.Event
}

func (a *auditCapture) Record(_ context.Context, ev audit.Event) error {
	a.events = append(a.events, ev)
	return nil
}

type stubACLPolicy struct {
	lastFilter ProtectedNodePolicyFilter
	items      []ProtectedNodePolicy
	total      int64
}

func (s *stubACLPolicy) ListProtectedNodePolicies(_ context.Context, filter ProtectedNodePolicyFilter) ([]ProtectedNodePolicy, int64, error) {
	s.lastFilter = filter
	return s.items, s.total, nil
}

type stubSpacesMeta struct {
	spaceLookups int
	spaces       map[string]SpaceBrief
	nodes        map[string]SpaceNodeDetail
}

func (s *stubSpacesMeta) GetSpaceBrief(_ context.Context, spaceID string) (SpaceBrief, error) {
	s.spaceLookups++
	return s.spaces[spaceID], nil
}

func (s *stubSpacesMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (SpaceNodeDetail, error) {
	return s.nodes[spaceID+"/"+nodeID], nil
}

type staticCfg struct{ raw []byte }

func (c staticCfg) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	if len(c.raw) == 0 {
		return nil, 0, false, nil
	}
	return c.raw, 1, true, nil
}

func setupDLPHTTP(t *testing.T, cfgJSON string, aclPol ACLPolicyEvaluator, meta SpacesMetadataReader) (*routeCapture, *auditCapture) {
	t.Helper()
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	ms := memstore.New("dlp-http")
	for _, sc := range store.Schemas() {
		if err := ms.EnsureSchema(context.Background(), sc); err != nil {
			t.Fatal(err)
		}
	}
	st := store.New(memstore.NewRouter(ms, nil).For(store.OwnerID), staticCfg{raw: []byte(cfgJSON)}, nil, nil, nil, fixedClock{t: now})
	rc := &routeCapture{}
	ac := &auditCapture{}
	err := Handlers{
		Store:      st,
		Guard:      testGuard{principal: access.Principal{AccountID: "admin-1", SessionID: "sess-1"}},
		Responder:  testResponder{},
		Audit:      ac,
		Clock:      fixedClock{t: now},
		ACLPolicy:  aclPol,
		SpacesMeta: meta,
	}.Register(rc)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return rc, ac
}

func TestIPTesterEndpoint(t *testing.T) {
	rc, _ := setupDLPHTTP(t, `{
		"downloadAllowedCidrs": "10.0.0.0/8",
		"downloadDeniedCidrs": ["10.0.0.99/32"],
		"trustedInternalCidrs": "10.0.0.0/8"
	}`, nil, nil)

	// Active policy: denied overrides trusted+allowlist.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/dlp/ip-test", bytes.NewBufferString(`{"clientIp":"10.0.0.99","scope":"download"}`))
	rec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/dlp/ip-test"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data struct {
			Allowed     bool   `json:"allowed"`
			MatchedRule string `json:"matchedRule"`
			MatchKind   string `json:"matchKind"`
			Reason      string `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Allowed || env.Data.MatchKind != "denied" || env.Data.MatchedRule != "10.0.0.99/32" {
		t.Fatalf("unexpected ip-test response: %+v", env.Data)
	}

	// Draft override with nodeAllowedCidrs.
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/dlp/ip-test", bytes.NewBufferString(`{
		"clientIp": "203.0.113.42",
		"scope": "download",
		"allowedCidrs": ["203.0.113.0/24"],
		"deniedCidrs": [],
		"trustedInternalCidrs": [],
		"nodeAllowedCidrs": ["203.0.113.0/25"]
	}`))
	rec2 := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/dlp/ip-test"].Handle.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec2.Code, rec2.Body.String())
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if !env.Data.Allowed || env.Data.MatchKind != "node_allowlist" || env.Data.MatchedRule != "203.0.113.0/25" {
		t.Fatalf("unexpected draft ip-test response: %+v", env.Data)
	}
}

func TestProtectedNodesEndpointHydration(t *testing.T) {
	aclStub := &stubACLPolicy{
		items: []ProtectedNodePolicy{
			{SpaceID: "sp-1", NodeID: "n-1", InheritParent: false, RequireStepUp2FA: true, AllowedCIDRs: []string{"10.0.0.0/8"}, UpdatedAt: 1700000000000},
			{SpaceID: "sp-1", NodeID: "n-2", InheritParent: true, ApprovalRequired: true, AllowedCIDRs: []string{}, UpdatedAt: 1700000001000},
		},
		total: 2,
	}
	metaStub := &stubSpacesMeta{
		spaces: map[string]SpaceBrief{
			"sp-1": {Exists: true, SpaceID: "sp-1", Name: "Finance Vault"},
		},
		nodes: map[string]SpaceNodeDetail{
			"sp-1/n-1": {Exists: true, SpaceID: "sp-1", NodeID: "n-1", Name: "Q4 Audits", Kind: "folder"},
			"sp-1/n-2": {Exists: true, SpaceID: "sp-1", NodeID: "n-2", Name: "Board Deck.pdf", Kind: "file"},
		},
	}
	rc, _ := setupDLPHTTP(t, "", aclStub, metaStub)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/dlp/protected-nodes?spaceId=sp-1&filter=step_up&page=1&pageSize=20", nil)
	rec := httptest.NewRecorder()
	rc.routes["GET /api/v1/admin/dlp/protected-nodes"].Handle.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if aclStub.lastFilter.SpaceID != "sp-1" || aclStub.lastFilter.Filter != "step_up" || aclStub.lastFilter.PageSize != 20 {
		t.Fatalf("unexpected filter forwarded to acl: %+v", aclStub.lastFilter)
	}
	if metaStub.spaceLookups != 1 {
		t.Fatalf("expected deduplicated space lookup count=1, got %d", metaStub.spaceLookups)
	}
	var env struct {
		Data struct {
			Items []protectedNodeDTO `json:"items"`
			Total int64              `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Total != 2 || len(env.Data.Items) != 2 {
		t.Fatalf("unexpected items: %+v", env.Data)
	}
	if env.Data.Items[0].SpaceName != "Finance Vault" || env.Data.Items[0].NodeName != "Q4 Audits" {
		t.Fatalf("expected hydrated space/node names, got %+v", env.Data.Items[0])
	}

	// Invalid filter -> 422.
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/dlp/protected-nodes?filter=bogus", nil)
	badRec := httptest.NewRecorder()
	rc.routes["GET /api/v1/admin/dlp/protected-nodes"].Handle.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid filter, got %d", badRec.Code)
	}
}

func TestSensitivityLabelsHTTPLifecycleAndAudit(t *testing.T) {
	rc, ac := setupDLPHTTP(t, `{"sensitivityLabelsEnabled": true}`, nil, nil)

	// 1. Create enabled + disabled labels.
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/dlp/sensitivity-labels", bytes.NewBufferString(`{
		"key": "confidential",
		"name": "Confidential",
		"color": "#ef4444",
		"rank": 80,
		"forceWatermark": true,
		"forbidPublicShare": true,
		"allowedCidrs": ["10.0.0.0/8"]
	}`))
	createRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/dlp/sensitivity-labels"].Handle.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", createRec.Code, createRec.Body.String())
	}
	var createdEnv struct {
		Data sensitivityLabelDTO `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createdEnv); err != nil {
		t.Fatal(err)
	}
	labelID := createdEnv.Data.LabelID

	// Duplicate key -> 409.
	dupReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/dlp/sensitivity-labels", bytes.NewBufferString(`{"key":"confidential","name":"Dup"}`))
	dupRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/dlp/sensitivity-labels"].Handle.ServeHTTP(dupRec, dupReq)
	if dupRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate key, got %d", dupRec.Code)
	}

	// Create disabled label.
	disReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/dlp/sensitivity-labels", bytes.NewBufferString(`{"key":"draft_only","name":"Draft","enabled":false,"rank":10}`))
	disRec := httptest.NewRecorder()
	rc.routes["POST /api/v1/admin/dlp/sensitivity-labels"].Handle.ServeHTTP(disRec, disReq)
	if disRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for disabled label, got %d", disRec.Code)
	}

	// Admin list returns both; public picker list returns only enabled.
	admRec := httptest.NewRecorder()
	rc.routes["GET /api/v1/admin/dlp/sensitivity-labels"].Handle.ServeHTTP(admRec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/dlp/sensitivity-labels", nil))
	var listEnv struct {
		Data struct {
			Enabled bool                  `json:"enabled"`
			Items   []sensitivityLabelDTO `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(admRec.Body.Bytes(), &listEnv); err != nil || len(listEnv.Data.Items) != 2 {
		t.Fatalf("expected 2 admin labels, got %+v err=%v", listEnv.Data, err)
	}

	pubRec := httptest.NewRecorder()
	rc.routes["GET /api/v1/security/dlp/sensitivity-labels"].Handle.ServeHTTP(pubRec, httptest.NewRequest(http.MethodGet, "/api/v1/security/dlp/sensitivity-labels", nil))
	if err := json.Unmarshal(pubRec.Body.Bytes(), &listEnv); err != nil || !listEnv.Data.Enabled || len(listEnv.Data.Items) != 1 {
		t.Fatalf("expected 1 enabled public label, got %+v err=%v", listEnv.Data, err)
	}

	// Patch label.
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/dlp/sensitivity-labels/"+labelID, bytes.NewBufferString(`{"name":"Strictly Confidential","requireStepUp2FA":true}`))
	patchReq.SetPathValue("labelId", labelID)
	patchRec := httptest.NewRecorder()
	rc.routes["PATCH /api/v1/admin/dlp/sensitivity-labels/{labelId}"].Handle.ServeHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on patch, got %d: %s", patchRec.Code, patchRec.Body.String())
	}

	// Delete label.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/dlp/sensitivity-labels/"+labelID, nil)
	delReq.SetPathValue("labelId", labelID)
	delRec := httptest.NewRecorder()
	rc.routes["DELETE /api/v1/admin/dlp/sensitivity-labels/{labelId}"].Handle.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d", delRec.Code)
	}

	// Verify audit trail captured create (x2), update, delete.
	if len(ac.events) != 4 {
		t.Fatalf("expected 4 audit events, got %d: %+v", len(ac.events), ac.events)
	}
	if ac.events[0].Action.String() != "dlp.sensitivity_label.create" ||
		ac.events[2].Action.String() != "dlp.sensitivity_label.update" ||
		ac.events[3].Action.String() != "dlp.sensitivity_label.delete" {
		t.Fatalf("unexpected audit actions: %+v", ac.events)
	}
}
