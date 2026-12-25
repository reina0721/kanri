package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reina0721/kanri/backend/contracts/infra/access"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore"
	"github.com/reina0721/kanri/backend/contracts/infra/datastore/memstore"
	"github.com/reina0721/kanri/backend/contracts/transport"
	"github.com/reina0721/kanri/backend/extensions/domains/ai/mcp/internal/store"
)

type stubACL struct {
	allowSpace string
}

func (a stubACL) Evaluate(_ context.Context, in EvaluateInput) (Decision, error) {
	if in.SpaceID == a.allowSpace {
		return Decision{Capabilities: []string{"browse", "preview", "create", "edit"}}, nil
	}
	return Decision{}, nil
}

type stubMeta struct{}

func (stubMeta) GetNodeDetail(_ context.Context, spaceID, nodeID string) (NodeDetail, error) {
	return NodeDetail{Exists: true, SpaceID: spaceID, NodeID: nodeID, Name: "Spec.md", BlobHash: "sha_spec", CurrentVersionNo: 1}, nil
}

func (stubMeta) ListSpaceFileNodes(_ context.Context, spaceID, _ string, _ int) ([]NodeDetail, string, error) {
	return []NodeDetail{{Exists: true, SpaceID: spaceID, NodeID: "nd_1", Name: "Spec.md", PreviewKind: "markdown"}}, "", nil
}

func (stubMeta) ListActiveSpaceIDs(_ context.Context) ([]string, error) {
	return []string{"sp_allowed", "sp_secret"}, nil
}

type stubBlobs struct{}

func (stubBlobs) PutBytes(_ context.Context, data []byte, mimeType, _ string, _ int64) (BlobInfo, error) {
	return BlobInfo{SHA256: "sha_new", SizeBytes: int64(len(data)), MIMEType: mimeType}, nil
}

func (stubBlobs) ReadBounded(_ context.Context, _ string, _ int64) ([]byte, BlobInfo, error) {
	return []byte("# Hello MCP\nKanri doc content"), BlobInfo{SHA256: "sha_spec"}, nil
}

type stubRoutes struct {
	routes map[string]http.Handler
}

func (r *stubRoutes) AddRoute(rt transport.Route) error {
	if r.routes == nil {
		r.routes = map[string]http.Handler{}
	}
	r.routes[rt.Method+" "+rt.Path] = rt.Handle
	return nil
}

type stubGuard struct{ p access.Principal }

func (g stubGuard) RequireSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, g.p) }
}
func (g stubGuard) RequireActiveSession(fn func(http.ResponseWriter, *http.Request, access.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { fn(w, r, g.p) }
}

type staticHandle struct{ st datastore.Store }

func (h staticHandle) OwnerID() string                 { return "domains.mcp" }
func (h staticHandle) StoreID() string                 { return "mem" }
func (h staticHandle) Store() (datastore.Store, error) { return h.st, nil }
func (h staticHandle) OnSwitch(func()) func()          { return func() {} }

func TestMCPToolsListAndACLAndSpaceAllowlist(t *testing.T) {
	ms := memstore.New("mcp-test")
	st := store.New(staticHandle{st: ms}, nil)
	routes := &stubRoutes{}
	h := Handlers{
		Store:    st,
		Guard:    stubGuard{p: access.Principal{AccountID: "acc_1", AuthMethod: access.AuthPAT, ScopeList: "mcp:tools", AllowedSpaces: "sp_allowed"}},
		ACL:      stubACL{allowSpace: "sp_allowed"},
		Metadata: stubMeta{},
		Blobs:    stubBlobs{},
	}
	if err := h.Register(routes); err != nil {
		t.Fatalf("Register: %v", err)
	}
	mcpHandler := routes.routes["POST /api/v1/mcp"]

	// 1. tools/list
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	mcpHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("tools/list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "search_docs") || !strings.Contains(rec.Body.String(), "read_doc") {
		t.Fatalf("expected MCP tools in response, got: %s", rec.Body.String())
	}

	// 2. list_spaces respects ACL + PAT AllowedSpaces
	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]any{"name": "list_spaces", "arguments": map[string]any{}},
	})
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(callBody))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Accept", "application/json, text/event-stream")
	rec2 := httptest.NewRecorder()
	mcpHandler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "sp_allowed") || strings.Contains(rec2.Body.String(), "sp_secret") {
		t.Fatalf("unexpected list_spaces result: code=%d body=%s", rec2.Code, rec2.Body.String())
	}

	// 3. Call log persisted
	logs, err := st.ListMyCalls(context.Background(), "acc_1", 10)
	if err != nil || len(logs) != 1 || logs[0].ToolName != "list_spaces" {
		t.Fatalf("expected 1 persisted MCP call log, got err=%v logs=%+v", err, logs)
	}
}
