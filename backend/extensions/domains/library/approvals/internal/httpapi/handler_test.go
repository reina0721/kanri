package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/api"
	"github.com/reina0721/kanri/backend/extensions/domains/library/approvals/internal/store"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakeGuard struct {
	mu        sync.Mutex
	principal access.Principal
}

func (g *fakeGuard) set(p access.Principal) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.principal = p
}

func (g *fakeGuard) current() access.Principal {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.principal
}

func (g *fakeGuard) RequireSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.current()) }
}

func (g *fakeGuard) RequireActiveSession(next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.current()) }
}

func (g *fakeGuard) RequirePermission(_ string, next func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { next(w, r, g.current()) }
}

type fakeResponder struct{}

func (fakeResponder) OK(w http.ResponseWriter, _ *http.Request, data any, meta ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	var m *transport.Meta
	if len(meta) > 0 {
		m = meta[0]
	}
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data, Meta: m})
}

func (fakeResponder) Created(w http.ResponseWriter, _ *http.Request, data any, _ ...*transport.Meta) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(transport.Envelope[any]{Data: data})
}

func (fakeResponder) NoContent(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

func (fakeResponder) Error(w http.ResponseWriter, _ *http.Request, spec transport.ErrorSpec) {
	w.Header().Set("Content-Type", "application/json")
	if spec.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(spec.RetryAfter))
	}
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

func (fakeResponder) Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return false
	}
	return true
}

type muxRoutes struct {
	mux         *http.ServeMux
	permissions map[string]string
}

func newMuxRoutes() *muxRoutes {
	return &muxRoutes{
		mux:         http.NewServeMux(),
		permissions: map[string]string{},
	}
}

func (m *muxRoutes) AddRoute(rt transport.Route) error {
	m.permissions[rt.ID] = rt.Permission
	m.mux.Handle(rt.Method+" "+rt.Path, rt.Handle)
	return nil
}

type testACL struct {
	caps     map[string][]string
	managers map[string][]string
}

func (a testACL) Evaluate(_ context.Context, in store.ACLEvaluateInput) (store.ACLDecision, error) {
	return store.ACLDecision{Capabilities: a.caps[in.AccountID]}, nil
}

func (a testACL) ListSpaceManagers(_ context.Context, spaceID string) ([]string, error) {
	return a.managers[spaceID], nil
}

type testMeta struct {
	spaces map[string]string
	nodes  map[string]store.NodeDetail
}

func (m testMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (store.NodeDetail, error) {
	if d, ok := m.nodes[spaceID+":"+nodeID]; ok {
		return d, nil
	}
	return store.NodeDetail{Exists: false}, nil
}

func (m testMeta) GetSpaceBrief(_ context.Context, spaceID string) (store.SpaceBrief, error) {
	if nm, ok := m.spaces[spaceID]; ok {
		return store.SpaceBrief{Exists: true, SpaceID: spaceID, Name: nm}, nil
	}
	return store.SpaceBrief{Exists: false}, nil
}

func (m testMeta) BatchNodeDetails(_ context.Context, spaceID string, nodeIDs []string) (map[string]store.NodeDetail, error) {
	out := make(map[string]store.NodeDetail, len(nodeIDs))
	for _, nid := range nodeIDs {
		if d, ok := m.nodes[spaceID+":"+nid]; ok {
			out[nid] = d
		}
	}
	return out, nil
}

type testBlobs struct {
	mu       sync.Mutex
	contents map[string]string
}

func (b *testBlobs) GetBlob(_ context.Context, sha string) (store.BlobInfo, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.contents[sha]
	if !ok {
		return store.BlobInfo{}, false, nil
	}
	return store.BlobInfo{SHA256: sha, SizeBytes: int64(len(c)), MIMEType: "text/markdown"}, true, nil
}

func (b *testBlobs) PutBytes(_ context.Context, data []byte, mt, _ string, now int64) (store.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.contents == nil {
		b.contents = map[string]string{}
	}
	sha := "blob-" + strconv.Itoa(len(b.contents)+1)
	b.contents[sha] = string(data)
	return store.BlobInfo{SHA256: sha, SizeBytes: int64(len(data)), MIMEType: mt, CreatedAt: now}, nil
}

func (b *testBlobs) ReadBounded(_ context.Context, sha string, _ int64) ([]byte, store.BlobInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, ok := b.contents[sha]
	if !ok {
		return nil, store.BlobInfo{}, api.ErrBlobMissing
	}
	return []byte(c), store.BlobInfo{SHA256: sha, SizeBytes: int64(len(c))}, nil
}

type testVersionWriter struct{}

func (testVersionWriter) CommitFileVersion(_ context.Context, in store.CommitFileInput) (store.CommitFileResult, error) {
	return store.CommitFileResult{SpaceID: in.SpaceID, NodeID: in.NodeID, VersionNo: 2, RevisionNo: 1}, nil
}

type testNotify struct {
	mu    sync.Mutex
	items []store.NotifyInput
}

func (n *testNotify) Dispatch(_ context.Context, in store.NotifyInput) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items = append(n.items, in)
	return nil
}

type testRawCfg string

func (r testRawCfg) GetRaw(context.Context, string) ([]byte, int64, bool, error) {
	return []byte(r), 1, true, nil
}

func TestHTTPAdminApprovalsQueueDiffDelegateAndRemind(t *testing.T) {
	db := memstore.New("approvals-http")
	clk := &fakeClock{now: time.UnixMilli(1_700_000_000_000).UTC()}
	notify := &testNotify{}
	blobs := &testBlobs{contents: map[string]string{
		"old-1": "alpha\nbeta\n",
	}}
	meta := testMeta{
		spaces: map[string]string{
			"sp1": "Platform Engineering",
			"sp2": "Security Compliance",
		},
		nodes: map[string]store.NodeDetail{
			"sp1:n1": {Exists: true, SpaceID: "sp1", NodeID: "n1", Name: "Runbook.md", BlobHash: "old-1", CurrentVersionNo: 1},
			"sp2:n2": {Exists: true, SpaceID: "sp2", NodeID: "n2", Name: "ISO27001.md", CurrentVersionNo: 1},
		},
	}
	acl := testACL{
		caps: map[string][]string{
			"author":    {"browse", "edit"},
			"rev1":      {"browse"},
			"rev2":      {"browse"},
			"delegate1": {"browse"},
			"mgr1":      {"browse", "manage_acl"},
			"outsider":  {},
		},
		managers: map[string][]string{
			"sp1": {"mgr1"},
		},
	}
	st := store.New(store.Deps{
		Handle:        memstore.NewRouter(db, nil).For(store.OwnerID),
		ACL:           acl,
		Metadata:      meta,
		Blobs:         blobs,
		VersionWriter: testVersionWriter{},
		Notifications: notify,
		RuntimeCfg:    testRawCfg(`{"enabled":true,"allowStageDelegation":false,"remindCooldownMinutes":20}`),
		Clock:         clk,
	})

	guard := &fakeGuard{}
	routes := newMuxRoutes()
	h := Handlers{
		Store:     st,
		Guard:     guard,
		Responder: fakeResponder{},
		Clock:     clk,
	}
	if err := h.Register(routes); err != nil {
		t.Fatalf("Register: %v", err)
	}

	// Verify static RBAC permissions on all admin routes.
	wantPerms := map[string]string{
		"GET /api/v1/admin/approvals":                     "admin.spaces.read",
		"GET /api/v1/admin/approvals/summary":             "admin.spaces.read",
		"GET /api/v1/admin/approvals/{requestId}/diff":    "admin.spaces.read",
		"POST /api/v1/admin/approvals/{requestId}/delegate": "admin.spaces.write",
		"POST /api/v1/admin/approvals/{requestId}/remind": "admin.spaces.write",
	}
	for id, want := range wantPerms {
		if got := routes.permissions[id]; got != want {
			t.Fatalf("route %q permission = %q, want %q", id, got, want)
		}
	}

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		routes.mux.ServeHTTP(rec, req)
		return rec
	}

	// Submit two approvals across two spaces.
	draft1 := "alpha\nbeta-v2\ngamma\n"
	draft2 := "compliance text\n"
	req1, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp1", NodeID: "n1", InlineText: &draft1, Title: "Runbook Update",
		Stages: []api.StageSpec{{Name: "Ops Review", ReviewerAccountIDs: []string{"rev1"}, RequiredApprovals: 1, SLAHours: 1}},
		Actor:  api.Actor{AccountID: "author"}, Now: clk.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	req2, err := st.Submit(t.Context(), api.SubmitInput{
		SpaceID: "sp2", NodeID: "n2", InlineText: &draft2, Title: "ISO Policy",
		Stages: []api.StageSpec{{Name: "Sec Review", ReviewerAccountIDs: []string{"rev2"}, RequiredApprovals: 1, SLAHours: 24}},
		Actor:  api.Actor{AccountID: "author"}, Now: clk.Now().UnixMilli() + 1000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Advance clock by 2h and escalate req1 so req1 is overdue & escalated, req2 is fresh pending.
	clk.Advance(2 * time.Hour)
	if _, err := st.RunEscalationSweep(t.Context(), clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}

	// 1. GET /api/v1/admin/approvals: returns {items, summary} + meta.page + hydrated spaceName & nodeName.
	guard.set(access.Principal{AccountID: "sysadmin"})
	rec := doJSON(http.MethodGet, "/api/v1/admin/approvals?overdueOnly=true&escalatedOnly=true&spaceId=sp1&status=pending", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/admin/approvals status=%d body=%s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data struct {
			Items   []map[string]any `json:"items"`
			Summary map[string]any   `json:"summary"`
		} `json:"data"`
		Meta struct {
			Page struct {
				Total int64 `json:"total"`
			} `json:"page"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode admin list: %v", err)
	}
	if listResp.Meta.Page.Total != 1 || len(listResp.Data.Items) != 1 {
		t.Fatalf("expected 1 filtered item, got total=%d len=%d body=%s", listResp.Meta.Page.Total, len(listResp.Data.Items), rec.Body.String())
	}
	item0 := listResp.Data.Items[0]
	if item0["requestId"] != req1.RequestID || item0["spaceName"] != "Platform Engineering" || item0["nodeName"] != "Runbook.md" {
		t.Fatalf("unexpected hydrated item: %+v", item0)
	}
	if listResp.Data.Summary["pendingCount"] != float64(2) || listResp.Data.Summary["escalatedPendingCount"] != float64(1) || listResp.Data.Summary["overduePendingCount"] != float64(1) {
		t.Fatalf("unexpected summary: %+v", listResp.Data.Summary)
	}

	// Negative control: invalid boolean query param -> 422 approvals.invalid_input.
	badRec := doJSON(http.MethodGet, "/api/v1/admin/approvals?overdueOnly=maybe", nil)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid overdueOnly status=%d, want 422", badRec.Code)
	}

	// 2. GET /api/v1/admin/approvals/{requestId}/diff -> 200 line diff, 404 unknown.
	diffRec := doJSON(http.MethodGet, "/api/v1/admin/approvals/"+req1.RequestID+"/diff", nil)
	if diffRec.Code != http.StatusOK {
		t.Fatalf("GET admin diff status=%d body=%s", diffRec.Code, diffRec.Body.String())
	}
	var diffEnv struct {
		Data struct {
			RequestID string           `json:"requestId"`
			Lines     []map[string]any `json:"lines"`
		} `json:"data"`
	}
	if err := json.Unmarshal(diffRec.Body.Bytes(), &diffEnv); err != nil {
		t.Fatal(err)
	}
	if diffEnv.Data.RequestID != req1.RequestID || len(diffEnv.Data.Lines) == 0 {
		t.Fatalf("unexpected admin diff payload: %+v", diffEnv.Data)
	}
	if missRec := doJSON(http.MethodGet, "/api/v1/admin/approvals/does-not-exist/diff", nil); missRec.Code != http.StatusNotFound {
		t.Fatalf("missing admin diff status=%d, want 404", missRec.Code)
	}

	// 3. Delegation negative control (allowStageDelegation=false -> 403 approvals.delegation_disabled) vs admin delegate (200).
	guard.set(access.Principal{AccountID: "rev2"})
	userDelRec := doJSON(http.MethodPost, "/api/v1/spaces/sp2/approvals/"+req2.RequestID+"/delegate", map[string]any{
		"toAccountId": "delegate1",
		"reason":      "OOO",
	})
	if userDelRec.Code != http.StatusForbidden {
		t.Fatalf("user delegate when disabled status=%d, want 403 body=%s", userDelRec.Code, userDelRec.Body.String())
	}
	var errEnv transport.ErrorEnvelope
	if err := json.Unmarshal(userDelRec.Body.Bytes(), &errEnv); err != nil {
		t.Fatal(err)
	}
	if errEnv.Error.Code != "approvals.delegation_disabled" {
		t.Fatalf("user delegate error code = %q, want approvals.delegation_disabled", errEnv.Error.Code)
	}

	guard.set(access.Principal{AccountID: "sysadmin"})
	adminDelRec := doJSON(http.MethodPost, "/api/v1/admin/approvals/"+req2.RequestID+"/delegate", map[string]any{
		"fromAccountId": "rev2",
		"toAccountId":   "delegate1",
		"reason":        "Admin reassignment",
	})
	if adminDelRec.Code != http.StatusOK {
		t.Fatalf("admin delegate status=%d body=%s", adminDelRec.Code, adminDelRec.Body.String())
	}
	var delOK struct {
		Data struct {
			ReviewerAccountIDs []string `json:"reviewerAccountIds"`
		} `json:"data"`
	}
	if err := json.Unmarshal(adminDelRec.Body.Bytes(), &delOK); err != nil {
		t.Fatal(err)
	}
	if len(delOK.Data.ReviewerAccountIDs) != 1 || delOK.Data.ReviewerAccountIDs[0] != "delegate1" {
		t.Fatalf("expected delegate1 after admin delegate, got %+v", delOK.Data.ReviewerAccountIDs)
	}

	// 4. Remind + cooldown 429 negative control + admin remind after cooldown.
	notify.mu.Lock()
	notify.items = nil
	notify.mu.Unlock()

	// Unauthorized user cannot remind via space endpoint.
	guard.set(access.Principal{AccountID: "outsider"})
	if forbRec := doJSON(http.MethodPost, "/api/v1/spaces/sp2/approvals/"+req2.RequestID+"/remind", nil); forbRec.Code != http.StatusForbidden {
		t.Fatalf("outsider remind status=%d, want 403", forbRec.Code)
	}

	// Submitter reminds -> 200, remindCount=1, approval.reminded dispatched to delegate1.
	guard.set(access.Principal{AccountID: "author"})
	rem1Rec := doJSON(http.MethodPost, "/api/v1/spaces/sp2/approvals/"+req2.RequestID+"/remind", map[string]any{"note": "Urgent review"})
	if rem1Rec.Code != http.StatusOK {
		t.Fatalf("submitter remind status=%d body=%s", rem1Rec.Code, rem1Rec.Body.String())
	}
	var remEnv struct {
		Data struct {
			RemindCount    int     `json:"remindCount"`
			LastRemindedAt *string `json:"lastRemindedAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rem1Rec.Body.Bytes(), &remEnv); err != nil {
		t.Fatal(err)
	}
	if remEnv.Data.RemindCount != 1 || remEnv.Data.LastRemindedAt == nil || *remEnv.Data.LastRemindedAt == "" {
		t.Fatalf("unexpected remind response: %+v", remEnv.Data)
	}
	if len(notify.items) != 1 || notify.items[0].Kind != "approval.reminded" || notify.items[0].RecipientAccountID != "delegate1" {
		t.Fatalf("expected approval.reminded to delegate1, got %+v", notify.items)
	}

	// Cooldown negative control: reminding 5 minutes later (cooldown=20m) -> 429 approvals.remind_cooldown + Retry-After header!
	clk.Advance(5 * time.Minute)
	coolRec := doJSON(http.MethodPost, "/api/v1/spaces/sp2/approvals/"+req2.RequestID+"/remind", nil)
	if coolRec.Code != http.StatusTooManyRequests {
		t.Fatalf("remind within cooldown status=%d, want 429 body=%s", coolRec.Code, coolRec.Body.String())
	}
	if coolRec.Header().Get("Retry-After") != "900" {
		t.Fatalf("Retry-After header = %q, want 900", coolRec.Header().Get("Retry-After"))
	}
	var coolErrEnv transport.ErrorEnvelope
	if err := json.Unmarshal(coolRec.Body.Bytes(), &coolErrEnv); err != nil {
		t.Fatal(err)
	}
	if coolErrEnv.Error.Code != "approvals.remind_cooldown" {
		t.Fatalf("cooldown error code = %q, want approvals.remind_cooldown", coolErrEnv.Error.Code)
	}

	// Advance another 15 minutes (total 20m) -> admin remind succeeds with remindCount=2!
	clk.Advance(15 * time.Minute)
	guard.set(access.Principal{AccountID: "sysadmin"})
	adminRemRec := doJSON(http.MethodPost, "/api/v1/admin/approvals/"+req2.RequestID+"/remind", map[string]any{"note": "Admin ping"})
	if adminRemRec.Code != http.StatusOK {
		t.Fatalf("admin remind after cooldown status=%d body=%s", adminRemRec.Code, adminRemRec.Body.String())
	}
	if err := json.Unmarshal(adminRemRec.Body.Bytes(), &remEnv); err != nil {
		t.Fatal(err)
	}
	if remEnv.Data.RemindCount != 2 {
		t.Fatalf("expected remindCount=2 after admin remind, got %d", remEnv.Data.RemindCount)
	}
	if len(notify.items) != 2 || notify.items[1].Kind != "approval.reminded" {
		t.Fatalf("expected 2nd approval.reminded notification, got %+v", notify.items)
	}
}

func TestHTTPRouteManifestOpenAPIParity(t *testing.T) {
	routes := newMuxRoutes()
	h := Handlers{
		Guard:     &fakeGuard{},
		Responder: fakeResponder{},
	}
	if err := h.Register(routes); err != nil {
		t.Fatalf("Register: %v", err)
	}
	registered := make([]string, 0, len(routes.permissions))
	for id := range routes.permissions {
		registered = append(registered, id)
	}
	slices.Sort(registered)

	// Parse extension.json transport.http.routes contribution IDs.
	rawManifest, err := os.ReadFile(filepath.Join("..", "..", "extension.json"))
	if err != nil {
		t.Fatalf("read extension.json: %v", err)
	}
	var manifest struct {
		Units []struct {
			Contributes []struct {
				Slot string   `json:"slot"`
				IDs  []string `json:"ids"`
			} `json:"contributes"`
		} `json:"units"`
	}
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		t.Fatalf("parse extension.json: %v", err)
	}
	var declared []string
	for _, u := range manifest.Units {
		for _, c := range u.Contributes {
			if c.Slot == "transport.http.routes" {
				declared = append(declared, c.IDs...)
			}
		}
	}
	slices.Sort(declared)
	if !slices.Equal(registered, declared) {
		t.Fatalf("route mismatch between handler.go and extension.json:\nregistered=%v\ndeclared=%v", registered, declared)
	}

	// Parse openapi.yaml paths and methods for 1:1 parity.
	rawOpenAPI, err := os.ReadFile(filepath.Join("..", "..", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	var specRoutes []string
	var curPath string
	for _, line := range strings.Split(string(rawOpenAPI), "\n") {
		trimmed := strings.TrimRight(line, "\r")
		if strings.HasPrefix(trimmed, "  /") && strings.HasSuffix(trimmed, ":") {
			curPath = strings.TrimSuffix(strings.TrimSpace(trimmed), ":")
			continue
		}
		if curPath != "" && strings.HasPrefix(trimmed, "    ") && !strings.HasPrefix(trimmed, "      ") && strings.HasSuffix(trimmed, ":") {
			method := strings.ToUpper(strings.TrimSuffix(strings.TrimSpace(trimmed), ":"))
			switch method {
			case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
				specRoutes = append(specRoutes, method+" "+curPath)
			}
		}
	}
	slices.Sort(specRoutes)
	if !slices.Equal(registered, specRoutes) {
		t.Fatalf("route mismatch between handler.go and openapi.yaml:\nregistered=%v\nopenapi=%v", registered, specRoutes)
	}
}
